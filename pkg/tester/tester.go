package tester

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport/local"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/socks"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"
	"github.com/sagernet/sing-box/protocol/wireguard"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"v2pingo/pkg/types"
)

// DefaultTargetURL is the end-to-end verification target used unless the -url
// flag overrides it: a plain HTTPS GET against it must succeed for a proxy
// config to count as healthy. It is a captive-portal style 204 endpoint, so
// there is no redirect and no body to download; a site homepage would double
// the round trips (redirect + second TLS handshake) and inflate every latency.
// The host is still a cloudflare.com subdomain, so the speed test keeps
// selecting the Cloudflare speed endpoints automatically.
const DefaultTargetURL = "https://cp.cloudflare.com/generate_204"

const (
	// DefaultAttempts is the number of independent HTTP probes run against each
	// configuration. Multiple probes make success rate, p95 and jitter visible
	// instead of letting a single lucky or unlucky request decide the result.
	DefaultAttempts = 3
	// MaxAttempts bounds the probe count per configuration.
	MaxAttempts = 10
	// MaxConcurrency is the documented upper bound (and the default) for the
	// number of configs tested at the same time.
	MaxConcurrency = 200
	// DefaultMinSuccessRate is the minimum share of HTTP 2xx probes required
	// for a node to count as healthy (and therefore be saved). With the default
	// three probes, 0.5 requires a majority (2/3) so one dropped probe on a
	// lossy path does not discard an otherwise usable node.
	DefaultMinSuccessRate = 0.5
	// DefaultTimeout is the total health-probe budget per configuration.
	// Splitting 30s across three probes leaves ~10s for the first probe, enough
	// for high-loss paths where a successful TLS/HTTP round trip takes several
	// seconds.
	DefaultTimeout = 30 * time.Second
	// retryProbeTimeout caps every probe after the first one. A node whose
	// first probe already failed rarely needs another full first-probe slot,
	// so retries are kept short and the worst case stays well below the
	// per-config budget instead of spending it on every probe.
	retryProbeTimeout = 4 * time.Second
)

// ProbeEvent reports one finished HTTP probe so callers can show live
// progress while a configuration is still being tested.
type ProbeEvent struct {
	Config     types.ProxyConfig
	Attempt    int // 1-based probe number
	Attempts   int // configured probe count
	Success    bool
	Latency    time.Duration
	StatusCode int
	Error      error
}

// TestOptions controls a proxy health/speed test. Zero values are normalized
// to the package defaults.
type TestOptions struct {
	TargetURL string
	// OnProbe, when set, is called for every finished health probe. It is
	// called sequentially from the goroutine running the test.
	OnProbe func(ProbeEvent)
	// Timeout is the total budget for the health probes of one configuration.
	Timeout time.Duration
	// Attempts is the number of HTTP probes (1..MaxAttempts).
	Attempts int
	// MinSuccessRate is the minimum fraction of 2xx probes (0..1) required for
	// Success=true and for saving the link.
	MinSuccessRate float64
}

// DefaultTestOptions returns options with the standard multi-probe defaults.
func DefaultTestOptions(targetURL string, timeout time.Duration) TestOptions {
	return TestOptions{
		TargetURL:      targetURL,
		Timeout:        timeout,
		Attempts:       DefaultAttempts,
		MinSuccessRate: DefaultMinSuccessRate,
	}
}

func (o TestOptions) normalized() TestOptions {
	if strings.TrimSpace(o.TargetURL) == "" {
		o.TargetURL = DefaultTargetURL
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.Attempts <= 0 {
		o.Attempts = DefaultAttempts
	}
	if o.Attempts > MaxAttempts {
		o.Attempts = MaxAttempts
	}
	if o.MinSuccessRate <= 0 {
		o.MinSuccessRate = DefaultMinSuccessRate
	}
	if o.MinSuccessRate > 1 {
		o.MinSuccessRate = 1
	}
	return o
}

// CreateBoxContext registers only the sing-box components v2pingo needs: the
// seven supported outbounds/endpoint and the local DNS transport required by
// the router. Unlike include.Context it leaves out TUN, ACME, Tailscale,
// OpenVPN and the other services, which keeps the binary (and the mobile
// library built from this package) much smaller.
func CreateBoxContext(ctx context.Context) context.Context {
	outboundRegistry := outbound.NewRegistry()
	direct.RegisterOutbound(outboundRegistry)
	socks.RegisterOutbound(outboundRegistry)
	shadowsocks.RegisterOutbound(outboundRegistry)
	vmess.RegisterOutbound(outboundRegistry)
	trojan.RegisterOutbound(outboundRegistry)
	vless.RegisterOutbound(outboundRegistry)
	hysteria2.RegisterOutbound(outboundRegistry)

	endpointRegistry := endpoint.NewRegistry()
	wireguard.RegisterEndpoint(endpointRegistry)

	dnsRegistry := dns.NewTransportRegistry()
	local.RegisterTransport(dnsRegistry)

	return box.Context(
		ctx,
		inbound.NewRegistry(),
		outboundRegistry,
		endpointRegistry,
		dnsRegistry,
		service.NewRegistry(),
		certificate.NewRegistry(),
	)
}

// HTTPStatusError marks an HTTP response whose status was outside 2xx. It is
// separated from transport errors so the failure can be classified accurately.
type HTTPStatusError struct {
	StatusCode int
}

func (e *HTTPStatusError) Error() string {
	text := http.StatusText(e.StatusCode)
	if text == "" {
		return fmt.Sprintf("HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("HTTP %d %s", e.StatusCode, text)
}

// TestProxy keeps the original single-config entry point. It runs the default
// multi-probe health check; throughput is measured separately on saved links.
func TestProxy(ctx context.Context, cfg types.ProxyConfig, targetURL string, timeout time.Duration) types.TestResult {
	opts := DefaultTestOptions(targetURL, timeout)
	return TestProxyWithOptions(ctx, cfg, opts)
}

// TestProxyWithOptions builds an in-process sing-box instance for cfg, runs
// the configured HTTP probes (strictly requiring 2xx), and computes latency
// percentiles/jitter.
func TestProxyWithOptions(parent context.Context, cfg types.ProxyConfig, rawOpts TestOptions) types.TestResult {
	opts := rawOpts.normalized()

	client, cleanup, err := newProxyHTTPClient(parent, cfg, opts.Timeout)
	if err != nil {
		return coreFailure(cfg, err)
	}
	defer cleanup()

	probeCtx, cancelProbes := context.WithTimeout(parent, opts.Timeout)
	defer cancelProbes()

	res := types.TestResult{
		Config:   cfg,
		Attempts: opts.Attempts,
		Quality:  types.QualityDead,
	}

	latencies := make([]time.Duration, 0, opts.Attempts)
	ttfbs := make([]time.Duration, 0, opts.Attempts)
	successes := 0
	probesRun := 0
	lastStatus := 0
	last2xxStatus := 0
	var lastErr error

	record := func(attempt int, out probeOutcome) {
		probesRun++
		if out.err != nil {
			lastErr = out.err
			lastStatus = out.status
		} else {
			successes++
			lastStatus = out.status
			last2xxStatus = out.status
			latencies = append(latencies, out.latency)
			ttfbs = append(ttfbs, out.ttfb)
		}
		if opts.OnProbe != nil {
			opts.OnProbe(ProbeEvent{
				Config:     cfg,
				Attempt:    attempt,
				Attempts:   opts.Attempts,
				Success:    out.err == nil && out.success,
				Latency:    out.latency,
				StatusCode: out.status,
				Error:      out.err,
			})
		}
	}

	needed := requiredSuccesses(opts.Attempts, opts.MinSuccessRate)

	// Probe 1 gets the full first-probe share of the budget: it carries the
	// handshake cost on high-loss paths.
	if probeCtx.Err() != nil {
		lastErr = probeCtx.Err()
	} else if attemptTimeout := remainingBudget(probeCtx, opts.Attempts); attemptTimeout > 0 {
		attemptCtx, cancelAttempt := context.WithTimeout(probeCtx, attemptTimeout)
		out := executeProbe(attemptCtx, client, opts.TargetURL)
		cancelAttempt()
		if out.reqErr != nil {
			return configFailure(cfg, opts.Attempts, out.reqErr)
		}
		record(1, out)
	} else {
		lastErr = context.DeadlineExceeded
	}

	if opts.Attempts > 1 && probeCtx.Err() == nil {
		if successes > 0 {
			// The node is alive: send the remaining probes in parallel so the
			// latency percentiles and jitter are collected without waiting for
			// three back-to-back round trips.
			type outcomeAt struct {
				attempt int
				out     probeOutcome
			}
			ch := make(chan outcomeAt, opts.Attempts-1)
			var wg sync.WaitGroup
			for attempt := 2; attempt <= opts.Attempts; attempt++ {
				timeout := retryProbeTimeout
				if deadline, ok := probeCtx.Deadline(); ok {
					if remaining := time.Until(deadline); remaining < timeout {
						timeout = remaining
					}
				}
				if timeout <= 0 {
					continue
				}
				wg.Add(1)
				go func(attempt int, timeout time.Duration) {
					defer wg.Done()
					out := probeOutcome{}
					defer func() {
						if r := recover(); r != nil {
							out = probeOutcome{err: fmt.Errorf("panic while probing: %v", r)}
						}
						ch <- outcomeAt{attempt: attempt, out: out}
					}()
					attemptCtx, cancelAttempt := context.WithTimeout(probeCtx, timeout)
					defer cancelAttempt()
					out = executeProbe(attemptCtx, client, opts.TargetURL)
				}(attempt, timeout)
			}
			wg.Wait()
			close(ch)
			for o := range ch {
				if o.out.reqErr != nil {
					return configFailure(cfg, opts.Attempts, o.out.reqErr)
				}
				record(o.attempt, o.out)
			}
		} else {
			// The first probe failed: retry one by one with the shorter cap and
			// stop as soon as the outcome cannot change any more (enough
			// successes reached, or at least two failures with too few probes
			// left to reach the required success count). A single failure is
			// kept on the wire so a node that still answers intermittently can
			// be reported as flaky instead of dead.
			for attempt := 2; attempt <= opts.Attempts; attempt++ {
				remainingIncluding := opts.Attempts - attempt + 1
				failures := attempt - 1 - successes
				if successes >= needed {
					break
				}
				if failures >= 2 && successes+remainingIncluding < needed {
					break
				}
				if probeCtx.Err() != nil {
					if lastErr == nil {
						lastErr = probeCtx.Err()
					}
					break
				}
				attemptTimeout := remainingBudget(probeCtx, remainingIncluding)
				if attemptTimeout > retryProbeTimeout {
					attemptTimeout = retryProbeTimeout
				}
				if attemptTimeout <= 0 {
					if lastErr == nil {
						lastErr = context.DeadlineExceeded
					}
					break
				}
				attemptCtx, cancelAttempt := context.WithTimeout(probeCtx, attemptTimeout)
				out := executeProbe(attemptCtx, client, opts.TargetURL)
				cancelAttempt()
				if out.reqErr != nil {
					return configFailure(cfg, opts.Attempts, out.reqErr)
				}
				record(attempt, out)
			}
		}
	}

	res.Successes = successes
	// Report only the probes that actually ran so an early stop does not
	// show a denominator for probes that never ran. Fall back to the
	// configured count when no probe could start.
	if probesRun > 0 {
		res.Attempts = probesRun
	}
	res.SuccessRate = float64(successes) / float64(res.Attempts)
	if lastStatus != 0 {
		res.StatusCode = lastStatus
	}
	if successes > 0 && last2xxStatus != 0 {
		res.StatusCode = last2xxStatus
	}
	if successes > 0 {
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		res.P50Latency = percentile(latencies, 50)
		res.P95Latency = percentile(latencies, 95)
		res.MinLatency = latencies[0]
		res.MaxLatency = latencies[len(latencies)-1]
		res.Latency = res.P50Latency
		res.Jitter = stddev(latencies)
		sort.Slice(ttfbs, func(i, j int) bool { return ttfbs[i] < ttfbs[j] })
		res.TTFB = percentile(ttfbs, 50)
	}
	if lastErr != nil {
		res.LastError = lastErr.Error()
	}

	// Success requires at least one HTTP 2xx probe AND a success rate meeting
	// the configured threshold. Nodes that answer intermittently are marked
	// flaky instead of silently being treated as healthy.
	if successes > 0 && res.SuccessRate+1e-9 >= opts.MinSuccessRate {
		res.Success = true
		res.Quality = types.QualityHealthy
		res.Error = nil
		res.FailureKind = ""
	} else if successes > 0 {
		res.Quality = types.QualityFlaky
		res.FailureKind = "flaky"
		if lastErr != nil {
			res.Error = fmt.Errorf("flaky: %d/%d HTTP 2xx probes succeeded (%.0f%%, required %.0f%%); last error: %w",
				successes, res.Attempts, res.SuccessRate*100, opts.MinSuccessRate*100, lastErr)
		} else {
			res.Error = fmt.Errorf("flaky: %d/%d HTTP 2xx probes succeeded (%.0f%%, required %.0f%%)",
				successes, res.Attempts, res.SuccessRate*100, opts.MinSuccessRate*100)
		}
	} else {
		res.Success = false
		res.Quality = types.QualityDead
		if lastErr != nil {
			res.FailureKind = classifyError(lastErr)
			res.Error = fmt.Errorf("0/%d HTTP 2xx probes succeeded: %w", res.Attempts, lastErr)
		} else {
			res.FailureKind = "timeout"
			res.Error = fmt.Errorf("0/%d HTTP 2xx probes succeeded", res.Attempts)
		}
	}

	return res
}

func coreFailure(cfg types.ProxyConfig, err error) types.TestResult {
	return types.TestResult{
		Config:      cfg,
		Success:     false,
		Error:       err,
		Quality:     types.QualityCoreError,
		FailureKind: "core",
		CoreError:   true,
		LastError:   err.Error(),
	}
}

// configFailure reports a request-construction error the same way the probe
// loop always did: the config was rejected before any network probe ran.
func configFailure(cfg types.ProxyConfig, attempts int, err error) types.TestResult {
	return types.TestResult{
		Config:      cfg,
		Success:     false,
		Error:       err,
		Attempts:    attempts,
		Quality:     types.QualityCoreError,
		FailureKind: "config",
		CoreError:   true,
		LastError:   err.Error(),
	}
}

// requiredSuccesses is the smallest number of successful probes that reaches
// the configured success-rate threshold for the configured attempt count.
func requiredSuccesses(attempts int, minRate float64) int {
	n := int(math.Ceil(minRate*float64(attempts) - 1e-9))
	if n < 1 {
		n = 1
	}
	if n > attempts {
		n = attempts
	}
	return n
}

// probeOutcome is the result of one HTTP health probe.
type probeOutcome struct {
	success bool
	status  int
	latency time.Duration
	ttfb    time.Duration
	err     error
	reqErr  error
}

// executeProbe performs one GET against targetURL through client. The
// reported latency is the time until the response headers arrive (TTFB): that
// is the proxy's round trip plus the target handshake, and it does not grow
// with the size or load speed of the target's page. The first 4 KiB of a 2xx
// body is still read to prove data flows, but transfer time is not part of the
// reported latency.
func executeProbe(ctx context.Context, client *http.Client, targetURL string) probeOutcome {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return probeOutcome{reqErr: err}
	}
	start := time.Now()
	resp, doErr := client.Do(req)
	if doErr != nil {
		return probeOutcome{err: doErr}
	}
	ttfb := time.Since(start)
	status := resp.StatusCode
	var bodyErr error
	if status >= 200 && status < 300 {
		_, bodyErr = io.CopyN(io.Discard, resp.Body, 4096)
		if errors.Is(bodyErr, io.EOF) {
			bodyErr = nil
		}
	}
	_ = resp.Body.Close()
	if status >= 200 && status < 300 && bodyErr == nil {
		return probeOutcome{success: true, status: status, latency: ttfb, ttfb: ttfb}
	}
	if bodyErr != nil {
		return probeOutcome{status: status, err: bodyErr}
	}
	return probeOutcome{status: status, err: &HTTPStatusError{StatusCode: status}}
}

// newProxyHTTPClient starts an in-process sing-box instance for cfg and
// returns an HTTP client whose transport dials through the configuration's
// outbound/endpoint. The cleanup function closes idle connections and the box
// and must always be called by the caller.
func newProxyHTTPClient(parent context.Context, cfg types.ProxyConfig, handshakeTimeout time.Duration) (*http.Client, func(), error) {
	boxCtx := CreateBoxContext(parent)
	boxOptions := option.Options{
		Log: &option.LogOptions{
			Disabled: true,
			Level:    "panic",
		},
	}
	// WireGuard is exposed by sing-box as an endpoint, every other supported
	// protocol is a regular outbound.
	if cfg.Endpoint != nil {
		boxOptions.Endpoints = []option.Endpoint{*cfg.Endpoint}
	} else {
		boxOptions.Outbounds = []option.Outbound{cfg.Options}
	}

	b, err := box.New(box.Options{
		Context: boxCtx,
		Options: boxOptions,
	})
	if err != nil {
		return nil, nil, err
	}
	if err := b.Start(); err != nil {
		_ = b.Close()
		return nil, nil, err
	}

	dialer, err := resolveDialer(b, cfg)
	if err != nil {
		_ = b.Close()
		return nil, nil, err
	}

	transport := &http.Transport{
		DialContext: func(dc context.Context, network, addr string) (conn net.Conn, err error) {
			// http.Transport dials on its own goroutines, where a panic in a
			// protocol implementation would take the whole process down.
			defer func() {
				if r := recover(); r != nil {
					conn = nil
					err = fmt.Errorf("panic while dialing through proxy: %v", r)
				}
			}()
			destination := M.ParseSocksaddr(addr)
			return dialer.DialContext(dc, network, destination)
		},
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: handshakeTimeout,
	}
	cleanup := func() {
		transport.CloseIdleConnections()
		_ = b.Close()
	}
	return &http.Client{Transport: transport}, cleanup, nil
}

// remainingBudget splits the remaining probe time fairly across the probes
// still left, so one hanging probe cannot starve the rest of the attempts and
// the total test still stays within the configured timeout.
func remainingBudget(ctx context.Context, remainingAttempts int) time.Duration {
	if remainingAttempts <= 0 {
		return 0
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return 0
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return 0
	}
	return remaining / time.Duration(remainingAttempts)
}

func percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func stddev(values []time.Duration) time.Duration {
	if len(values) < 2 {
		return 0
	}
	var sum float64
	for _, v := range values {
		sum += float64(v)
	}
	mean := sum / float64(len(values))
	var variance float64
	for _, v := range values {
		d := float64(v) - mean
		variance += d * d
	}
	variance /= float64(len(values))
	return time.Duration(math.Sqrt(variance))
}

func classifyError(err error) string {
	if err == nil {
		return ""
	}
	var statusErr *HTTPStatusError
	if errors.As(err, &statusErr) {
		return "http-status"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dns"
	}
	var recordErr tls.RecordHeaderError
	if errors.As(err, &recordErr) {
		return "tls"
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return "tls"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "tls:") || strings.Contains(msg, "x509:") || strings.Contains(msg, "certificate"):
		return "tls"
	case strings.Contains(msg, "no such host"):
		return "dns"
	case strings.Contains(msg, "connection refused"):
		return "connect"
	case strings.Contains(msg, "reset by peer") || strings.Contains(msg, "broken pipe") || strings.Contains(msg, "eof"):
		return "connect"
	default:
		return "network"
	}
}

// resolveDialer returns the in-process dialer of the tested node. Nodes backed by
// an endpoint (WireGuard) are resolved through the endpoint manager, every other
// node through the outbound manager.
func resolveDialer(b *box.Box, cfg types.ProxyConfig) (N.Dialer, error) {
	if cfg.Endpoint != nil {
		endpoint, ok := b.Endpoint().Get(cfg.Endpoint.Tag)
		if !ok {
			return nil, fmt.Errorf("endpoint %q not found in box", cfg.Endpoint.Tag)
		}
		return endpoint, nil
	}

	outbound, ok := b.Outbound().Outbound(cfg.Options.Tag)
	if !ok {
		return nil, fmt.Errorf("outbound %q not found in box", cfg.Options.Tag)
	}
	return outbound, nil
}

// RunPool keeps the original pool signature using the default multi-probe
// health options.
func RunPool(ctx context.Context, configs []types.ProxyConfig, targetURL string, concurrency int, timeout time.Duration, onResult func(types.TestResult)) {
	opts := DefaultTestOptions(targetURL, timeout)
	RunPoolWithOptions(ctx, configs, concurrency, opts, onResult)
}

// RunPoolWithOptions runs configs through the two-phase worker pool: cheap TCP
// precheck first, then health-only multi-probe HTTP tests. Throughput is
// measured separately over the saved healthy links.
func RunPoolWithOptions(ctx context.Context, configs []types.ProxyConfig, concurrency int, opts TestOptions, onResult func(types.TestResult)) {
	opts = opts.normalized()
	if concurrency <= 0 {
		concurrency = 200
	}

	jobs := make(chan types.ProxyConfig, len(configs))
	for _, cfg := range configs {
		jobs <- cfg
	}
	close(jobs)

	results := make(chan types.TestResult, len(configs))

	workerCount := concurrency
	if workerCount > len(configs) && len(configs) > 0 {
		workerCount = len(configs)
	}

	var wg sync.WaitGroup
	preTimeout := precheckTimeout(opts.Timeout)
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case cfg, ok := <-jobs:
					if !ok {
						return
					}
					res := safeTestConfig(ctx, cfg, opts, preTimeout)
					select {
					case <-ctx.Done():
						return
					case results <- res:
					}
				}
			}
		}()
	}

	go func() {
		wg.Wait()
		close(results)
	}()

drain:
	for {
		select {
		case <-ctx.Done():
			break drain
		case res, ok := <-results:
			if !ok {
				break drain
			}
			if onResult != nil {
				onResult(res)
			}
		}
	}
}

// safeTestConfig runs precheck and the HTTP probes for one config, turning a
// panic from any protocol implementation into a regular failed result: one
// malformed node from a public subscription must never crash the app.
func safeTestConfig(ctx context.Context, cfg types.ProxyConfig, opts TestOptions, preTimeout time.Duration) (res types.TestResult) {
	defer func() {
		if r := recover(); r != nil {
			res = types.TestResult{
				Config:      cfg,
				Success:     false,
				Error:       fmt.Errorf("panic while testing config: %v", r),
				Quality:     types.QualityCoreError,
				FailureKind: "panic",
				CoreError:   true,
				LastError:   fmt.Sprintf("panic: %v", r),
			}
		}
	}()
	// Phase 1 (method A): cheap TCP dial without a box.
	// Dead nodes fail here and never pay box.New/Start + HTTP cost.
	if err := TCPPrecheck(ctx, cfg, preTimeout); err != nil {
		return types.TestResult{
			Config:      cfg,
			Success:     false,
			Error:       err,
			Quality:     types.QualityUnreachable,
			FailureKind: "precheck",
			LastError:   err.Error(),
		}
	}
	return TestProxyWithOptions(ctx, cfg, opts)
}
