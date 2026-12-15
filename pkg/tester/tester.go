package tester

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"v2pingo/pkg/types"
)

// DefaultTargetURL is the end-to-end verification target used unless the -url
// flag overrides it: a plain HTTPS GET against it must succeed for a proxy
// config to count as healthy.
const DefaultTargetURL = "https://cloudflare.com"

const (
	// DefaultAttempts is the number of independent HTTP probes run against each
	// configuration. Multiple probes make success rate, p95 and jitter visible
	// instead of letting a single lucky or unlucky request decide the result.
	DefaultAttempts = 3
	// MaxAttempts bounds the probe count per configuration.
	MaxAttempts = 10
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
	// DefaultSpeedTimeout is the timeout for each speed measurement.
	DefaultSpeedTimeout = 8 * time.Second
	// DefaultSpeedDownloadBytes is the maximum download size measured per node.
	DefaultSpeedDownloadBytes int64 = 1 << 20
	// DefaultSpeedUploadBytes is the upload payload size per node.
	DefaultSpeedUploadBytes int64 = 256 << 10
	// maxSpeedBytes guards against accidentally allocating/counting huge payloads.
	maxSpeedDownloadBytes int64 = 64 << 20
	maxSpeedUploadBytes   int64 = 16 << 20
)

// TestOptions controls a proxy health/speed test. Zero values are normalized
// to the package defaults.
type TestOptions struct {
	TargetURL string
	// Timeout is the total budget for the health probes of one configuration.
	Timeout time.Duration
	// Attempts is the number of HTTP probes (1..MaxAttempts).
	Attempts int
	// MinSuccessRate is the minimum fraction of 2xx probes (0..1) required for
	// Success=true and for saving the link.
	MinSuccessRate float64

	// SpeedTest enables optional download/upload throughput measurements for
	// healthy nodes. When SpeedDownloadURL/SpeedUploadURL are empty and
	// TargetURL is a Cloudflare host, the Cloudflare speed endpoints are used.
	SpeedTest          bool
	SpeedTimeout       time.Duration
	SpeedDownloadURL   string
	SpeedUploadURL     string
	SpeedDownloadBytes int64
	SpeedUploadBytes   int64
}

// DefaultTestOptions returns options with the standard multi-probe defaults.
func DefaultTestOptions(targetURL string, timeout time.Duration) TestOptions {
	return TestOptions{
		TargetURL:          targetURL,
		Timeout:            timeout,
		Attempts:           DefaultAttempts,
		MinSuccessRate:     DefaultMinSuccessRate,
		SpeedTimeout:       DefaultSpeedTimeout,
		SpeedDownloadBytes: DefaultSpeedDownloadBytes,
		SpeedUploadBytes:   DefaultSpeedUploadBytes,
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
	if o.SpeedTimeout <= 0 {
		o.SpeedTimeout = DefaultSpeedTimeout
	}
	if o.SpeedDownloadBytes <= 0 {
		o.SpeedDownloadBytes = DefaultSpeedDownloadBytes
	}
	if o.SpeedDownloadBytes > maxSpeedDownloadBytes {
		o.SpeedDownloadBytes = maxSpeedDownloadBytes
	}
	if o.SpeedUploadBytes <= 0 {
		o.SpeedUploadBytes = DefaultSpeedUploadBytes
	}
	if o.SpeedUploadBytes > maxSpeedUploadBytes {
		o.SpeedUploadBytes = maxSpeedUploadBytes
	}
	if o.SpeedDownloadURL == "" || o.SpeedUploadURL == "" {
		autoDown, autoUp := autoSpeedURLs(o.TargetURL, o.SpeedDownloadBytes)
		if o.SpeedDownloadURL == "" {
			o.SpeedDownloadURL = autoDown
		}
		if o.SpeedUploadURL == "" {
			o.SpeedUploadURL = autoUp
		}
	}
	return o
}

func autoSpeedURLs(targetURL string, downloadBytes int64) (down, up string) {
	u, err := url.Parse(targetURL)
	if err != nil {
		return "", ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "cloudflare.com" || strings.HasSuffix(host, ".cloudflare.com") {
		return fmt.Sprintf("https://speed.cloudflare.com/__down?bytes=%d", downloadBytes),
			"https://speed.cloudflare.com/__up"
	}
	return "", ""
}

func CreateBoxContext(ctx context.Context) context.Context {
	return box.Context(
		ctx,
		include.InboundRegistry(),
		include.OutboundRegistry(),
		include.EndpointRegistry(),
		include.DNSTransportRegistry(),
		include.ServiceRegistry(),
		include.CertificateProviderRegistry(),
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
// multi-probe health check but leaves throughput measurement to callers that
// explicitly enable it through TestProxyWithOptions/RunPoolWithOptions.
func TestProxy(ctx context.Context, cfg types.ProxyConfig, targetURL string, timeout time.Duration) types.TestResult {
	opts := DefaultTestOptions(targetURL, timeout)
	opts.SpeedTest = false
	return TestProxyWithOptions(ctx, cfg, opts)
}

// TestProxyWithOptions builds an in-process sing-box instance for cfg, runs
// the configured HTTP probes (strictly requiring 2xx), computes latency
// percentiles/jitter, and optionally measures download/upload throughput.
func TestProxyWithOptions(parent context.Context, cfg types.ProxyConfig, rawOpts TestOptions) types.TestResult {
	opts := rawOpts.normalized()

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
		return coreFailure(cfg, err)
	}
	defer b.Close()

	if err := b.Start(); err != nil {
		return coreFailure(cfg, err)
	}

	dialer, err := resolveDialer(b, cfg)
	if err != nil {
		return coreFailure(cfg, err)
	}

	transport := &http.Transport{
		DialContext: func(dc context.Context, network, addr string) (net.Conn, error) {
			destination := M.ParseSocksaddr(addr)
			return dialer.DialContext(dc, network, destination)
		},
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: opts.Timeout,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{Transport: transport}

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
	lastStatus := 0
	last2xxStatus := 0
	var lastErr error

	for i := 0; i < opts.Attempts; i++ {
		remainingAttempts := opts.Attempts - i
		if probeCtx.Err() != nil {
			// Any probes that could not be started because the per-config
			// budget ran out count as failures in the success rate.
			if lastErr == nil {
				lastErr = probeCtx.Err()
			}
			break
		}
		attemptTimeout := remainingBudget(probeCtx, remainingAttempts)
		if attemptTimeout <= 0 {
			if lastErr == nil {
				lastErr = context.DeadlineExceeded
			}
			break
		}
		attemptCtx, cancelAttempt := context.WithTimeout(probeCtx, attemptTimeout)
		req, reqErr := http.NewRequestWithContext(attemptCtx, http.MethodGet, opts.TargetURL, nil)
		if reqErr != nil {
			cancelAttempt()
			return types.TestResult{
				Config:      cfg,
				Success:     false,
				Error:       reqErr,
				Attempts:    opts.Attempts,
				Quality:     types.QualityCoreError,
				FailureKind: "config",
				CoreError:   true,
				LastError:   reqErr.Error(),
			}
		}

		start := time.Now()
		resp, doErr := client.Do(req)
		if doErr != nil {
			cancelAttempt()
			lastErr = doErr
			lastStatus = 0
			continue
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
		latency := time.Since(start)
		cancelAttempt()

		lastStatus = status
		if status >= 200 && status < 300 && bodyErr == nil {
			successes++
			last2xxStatus = status
			latencies = append(latencies, latency)
			ttfbs = append(ttfbs, ttfb)
		} else if bodyErr != nil {
			lastErr = bodyErr
		} else {
			lastErr = &HTTPStatusError{StatusCode: status}
		}
	}

	res.Successes = successes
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

	if res.Success && opts.SpeedTest && parent.Err() == nil {
		runSpeedTest(parent, client, opts, &res)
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

func runSpeedTest(ctx context.Context, client *http.Client, opts TestOptions, res *types.TestResult) {
	if opts.SpeedDownloadURL == "" && opts.SpeedUploadURL == "" {
		return
	}
	res.SpeedTested = true
	if opts.SpeedDownloadURL != "" {
		bps, n, err := measureDownload(ctx, client, opts.SpeedDownloadURL, opts.SpeedDownloadBytes, opts.SpeedTimeout)
		res.DownloadSpeedBps = bps
		res.DownloadBytes = n
		if err != nil {
			res.DownloadError = err.Error()
		}
	}
	if opts.SpeedUploadURL != "" {
		bps, n, err := measureUpload(ctx, client, opts.SpeedUploadURL, opts.SpeedUploadBytes, opts.SpeedTimeout)
		res.UploadSpeedBps = bps
		res.UploadBytes = n
		if err != nil {
			res.UploadError = err.Error()
		}
	}
}

func measureDownload(parent context.Context, client *http.Client, rawURL string, maxBytes int64, timeout time.Duration) (float64, int64, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, 0, &HTTPStatusError{StatusCode: resp.StatusCode}
	}
	n, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBytes))
	elapsed := time.Since(start)
	var bps float64
	if n > 0 && elapsed > 0 {
		bps = float64(n) / elapsed.Seconds()
	}
	if readErr != nil {
		return bps, n, readErr
	}
	if n == 0 {
		return 0, 0, fmt.Errorf("speed download returned no data")
	}
	return bps, n, nil
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func measureUpload(parent context.Context, client *http.Client, rawURL string, uploadBytes int64, timeout time.Duration) (float64, int64, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if uploadBytes <= 0 {
		return 0, 0, fmt.Errorf("speed upload size must be positive")
	}
	payload := make([]byte, uploadBytes)
	cr := &countingReader{r: bytes.NewReader(payload)}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, cr)
	if err != nil {
		return 0, 0, err
	}
	req.ContentLength = uploadBytes
	req.Header.Set("Content-Type", "application/octet-stream")
	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return 0, cr.n, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, uploadBytes, &HTTPStatusError{StatusCode: resp.StatusCode}
	}
	if elapsed <= 0 {
		elapsed = time.Nanosecond
	}
	return float64(uploadBytes) / elapsed.Seconds(), uploadBytes, nil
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
// options (without throughput tests). New callers should use
// RunPoolWithOptions.
func RunPool(ctx context.Context, configs []types.ProxyConfig, targetURL string, concurrency int, timeout time.Duration, onResult func(types.TestResult)) {
	opts := DefaultTestOptions(targetURL, timeout)
	opts.SpeedTest = false
	RunPoolWithOptions(ctx, configs, concurrency, opts, onResult)
}

// RunPoolWithOptions runs configs through the two-phase worker pool: cheap TCP
// precheck first, then full multi-probe HTTP tests with optional speed tests.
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
					// Phase 1 (method A): cheap TCP dial without a box.
					// Dead nodes fail here and never pay box.New/Start + HTTP cost.
					if err := TCPPrecheck(ctx, cfg, preTimeout); err != nil {
						res := types.TestResult{
							Config:      cfg,
							Success:     false,
							Error:       err,
							Quality:     types.QualityUnreachable,
							FailureKind: "precheck",
							LastError:   err.Error(),
						}
						select {
						case <-ctx.Done():
							return
						case results <- res:
						}
						continue
					}
					res := TestProxyWithOptions(ctx, cfg, opts)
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

	for {
		select {
		case <-ctx.Done():
			return
		case res, ok := <-results:
			if !ok {
				return
			}
			if onResult != nil {
				onResult(res)
			}
		}
	}
}
