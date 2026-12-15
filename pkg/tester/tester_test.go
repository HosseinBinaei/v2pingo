package tester

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"

	"v2pingo/pkg/types"
)

func TestCreateBoxContext(t *testing.T) {
	ctx := context.Background()
	boxCtx := CreateBoxContext(ctx)
	if boxCtx == nil {
		t.Fatal("expected non-nil context")
	}
}

// TestDefaultTargetURL locks the verification target every run uses unless
// -url overrides it: an HTTPS URL that answers plain GETs worldwide.
func TestDefaultTargetURL(t *testing.T) {
	if DefaultTargetURL != "https://cloudflare.com" {
		t.Errorf("DefaultTargetURL = %q, want %q", DefaultTargetURL, "https://cloudflare.com")
	}
}

func TestTestProxyDirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello proxy"))
	}))
	defer srv.Close()

	cfg := types.ProxyConfig{
		Index:    1,
		Protocol: "direct",
		Host:     "127.0.0.1",
		Port:     80,
		Options: option.Outbound{
			Type: "direct",
			Tag:  "proxy",
		},
	}

	ctx := context.Background()
	res := TestProxy(ctx, cfg, srv.URL, 5*time.Second)

	if !res.Success {
		t.Fatalf("expected success, got error: %v", res.Error)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", res.StatusCode)
	}
	if res.Attempts != DefaultAttempts || res.Successes != DefaultAttempts {
		t.Fatalf("expected %d/%d probes, got %d/%d", DefaultAttempts, DefaultAttempts, res.Successes, res.Attempts)
	}
	if res.P50Latency <= 0 || res.P95Latency < res.P50Latency {
		t.Fatalf("expected populated latency metrics, got p50=%v p95=%v", res.P50Latency, res.P95Latency)
	}
}

func directTestConfig() types.ProxyConfig {
	return types.ProxyConfig{
		Index:    1,
		Protocol: "direct",
		Options: option.Outbound{
			Type: "direct",
			Tag:  "proxy",
		},
	}
}

func TestTestProxyRejectsNon2xxAsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "blocked", http.StatusNotFound)
	}))
	defer srv.Close()

	res := TestProxy(context.Background(), directTestConfig(), srv.URL, 5*time.Second)
	if res.Success {
		t.Fatalf("a 404 response must not count as success: %+v", res)
	}
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d", res.StatusCode)
	}
	if res.Successes != 0 || res.Attempts != DefaultAttempts {
		t.Fatalf("expected 0/%d successes, got %d/%d", DefaultAttempts, res.Successes, res.Attempts)
	}
	if res.FailureKind != "http-status" {
		t.Fatalf("expected failure kind http-status, got %q", res.FailureKind)
	}
	if res.Error == nil || !strings.Contains(res.Error.Error(), "404") {
		t.Fatalf("expected an error mentioning 404, got %v", res.Error)
	}
}

func TestTestProxyClassifiesFlakyBySuccessRate(t *testing.T) {
	var requests int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&requests, 1) == 1 {
			http.Error(w, "temporary failure", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	opts := DefaultTestOptions(srv.URL, 5*time.Second)
	opts.Attempts = 3
	opts.MinSuccessRate = 0.8
	res := TestProxyWithOptions(context.Background(), directTestConfig(), opts)
	if res.Success {
		t.Fatalf("2/3 successful probes must be flaky below 80%%: %+v", res)
	}
	if res.Quality != types.QualityFlaky {
		t.Fatalf("expected quality flaky, got %q", res.Quality)
	}
	if res.Successes != 2 || res.Attempts != 3 {
		t.Fatalf("expected 2/3 successful probes, got %d/%d", res.Successes, res.Attempts)
	}
	if res.Error == nil || !strings.Contains(res.Error.Error(), "flaky") {
		t.Fatalf("expected flaky error, got %v", res.Error)
	}

	atomic.StoreInt32(&requests, 0)
	opts.MinSuccessRate = 0.6
	res = TestProxyWithOptions(context.Background(), directTestConfig(), opts)
	if !res.Success || res.Quality != types.QualityHealthy {
		t.Fatalf("2/3 successful probes must be healthy at a 60%% threshold: %+v", res)
	}
}

func TestTestProxyDefaultAcceptsMajoritySuccess(t *testing.T) {
	var requests int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&requests, 1) == 1 {
			http.Error(w, "temporary failure", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	res := TestProxy(context.Background(), directTestConfig(), srv.URL, 5*time.Second)
	if !res.Success || res.Quality != types.QualityHealthy {
		t.Fatalf("2/3 successful probes must be healthy with the default majority threshold: %+v", res)
	}
	if res.Successes != 2 || res.Attempts != DefaultAttempts {
		t.Fatalf("expected 2/%d successes, got %d/%d", DefaultAttempts, res.Successes, res.Attempts)
	}
	if atomic.LoadInt32(&requests) != DefaultAttempts {
		t.Fatalf("expected %d probes, got %d", DefaultAttempts, atomic.LoadInt32(&requests))
	}
}

func TestTestProxySpeedMeasurement(t *testing.T) {
	const downBytes = 32 * 1024
	const upBytes = 16 * 1024
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, downBytes))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	opts := DefaultTestOptions(srv.URL, 5*time.Second)
	opts.Attempts = 1
	opts.SpeedTest = true
	opts.SpeedTimeout = 2 * time.Second
	opts.SpeedDownloadURL = srv.URL + "/down"
	opts.SpeedUploadURL = srv.URL + "/up"
	opts.SpeedDownloadBytes = downBytes
	opts.SpeedUploadBytes = upBytes

	res := TestProxyWithOptions(context.Background(), directTestConfig(), opts)
	if !res.Success {
		t.Fatalf("expected success, got: %v", res.Error)
	}
	if !res.SpeedTested {
		t.Fatal("expected speed test to run")
	}
	if res.DownloadBytes != downBytes || res.DownloadSpeedBps <= 0 || res.DownloadError != "" {
		t.Fatalf("unexpected download metrics: bytes=%d bps=%v err=%q", res.DownloadBytes, res.DownloadSpeedBps, res.DownloadError)
	}
	if res.UploadBytes != upBytes || res.UploadSpeedBps <= 0 || res.UploadError != "" {
		t.Fatalf("unexpected upload metrics: bytes=%d bps=%v err=%q", res.UploadBytes, res.UploadSpeedBps, res.UploadError)
	}
}

func TestAutoSpeedURLsOnlyForCloudflareTargets(t *testing.T) {
	down, up := autoSpeedURLs("https://cloudflare.com", DefaultSpeedDownloadBytes)
	if !strings.Contains(down, "speed.cloudflare.com/__down?bytes=") || !strings.Contains(up, "speed.cloudflare.com/__up") {
		t.Fatalf("expected Cloudflare speed endpoints, got down=%q up=%q", down, up)
	}
	if down, up := autoSpeedURLs("https://example.com", DefaultSpeedDownloadBytes); down != "" || up != "" {
		t.Fatalf("non-Cloudflare target must not auto-enable speed URLs, got down=%q up=%q", down, up)
	}
}

func TestRunPool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	configs := []types.ProxyConfig{
		{
			Index:    1,
			Protocol: "direct",
			Options: option.Outbound{
				Type: "direct",
				Tag:  "proxy",
			},
		},
		{
			Index:    2,
			Protocol: "direct",
			Options: option.Outbound{
				Type: "direct",
				Tag:  "proxy",
			},
		},
	}

	var mu sync.Mutex
	var results []types.TestResult

	ctx := context.Background()
	RunPool(ctx, configs, srv.URL, 2, 5*time.Second, func(res types.TestResult) {
		mu.Lock()
		results = append(results, res)
		mu.Unlock()
	})

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	for _, r := range results {
		if !r.Success {
			t.Errorf("expected proxy test success for index %d, got error: %v", r.Config.Index, r.Error)
		}
	}
}

// randomWireGuardKey returns a valid 32 byte WireGuard key in base64.
func randomWireGuardKey(t *testing.T) string {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("failed to generate a WireGuard key: %v", err)
	}
	return base64.StdEncoding.EncodeToString(key)
}

// TestTestProxyWireGuardEndpoint verifies that endpoint based nodes (WireGuard) are
// accepted by the in-process box and reach the dial stage instead of failing with
// a configuration error.
func TestTestProxyWireGuardEndpoint(t *testing.T) {
	cfg := types.ProxyConfig{
		Index:    1,
		Protocol: "wireguard",
		Host:     "127.0.0.1",
		Port:     2408,
		Endpoint: &option.Endpoint{
			Type: "wireguard",
			Tag:  "proxy",
			Options: &option.WireGuardEndpointOptions{
				MTU:        1408,
				Address:    badoption.Listable[netip.Prefix]{netip.MustParsePrefix("10.0.0.2/32")},
				PrivateKey: randomWireGuardKey(t),
				Peers: []option.WireGuardPeer{
					{
						Address:    "127.0.0.1",
						Port:       2408,
						PublicKey:  randomWireGuardKey(t),
						AllowedIPs: badoption.Listable[netip.Prefix]{netip.MustParsePrefix("0.0.0.0/0")},
					},
				},
			},
		},
	}

	// The peer address is a black hole, so the handshake never completes and the
	// test has to fail through the dial timeout instead of a schema error.
	res := TestProxy(context.Background(), cfg, "http://10.0.0.1:80/", 2*time.Second)

	if res.Success {
		t.Fatal("expected the WireGuard test to fail without a reachable peer")
	}
	if res.Error == nil {
		t.Fatal("expected an error result")
	}

	for _, configError := range []string{
		"missing allowed ips",
		"invalid reserved value",
		"not ready yet",
		"not found in box",
		"unknown endpoint type",
		"missing endpoint registry",
	} {
		if strings.Contains(res.Error.Error(), configError) {
			t.Errorf("unexpected endpoint configuration error: %v", res.Error)
		}
	}
}

// TestResolveDialerUnknownTag verifies the descriptive error path when a node does
// not expose the expected tag.
func TestResolveDialerUnknownTag(t *testing.T) {
	ctx := CreateBoxContext(context.Background())

	b, err := box.New(box.Options{
		Context: ctx,
		Options: option.Options{
			Log:       &option.LogOptions{Disabled: true, Level: "panic"},
			Outbounds: []option.Outbound{{Type: "direct", Tag: "proxy"}},
		},
	})
	if err != nil {
		t.Fatalf("failed to create box: %v", err)
	}
	defer b.Close()

	if err := b.Start(); err != nil {
		t.Fatalf("failed to start box: %v", err)
	}

	if _, err := resolveDialer(b, types.ProxyConfig{Options: option.Outbound{Tag: "missing"}}); err == nil {
		t.Error("expected an error for a missing outbound tag")
	}

	dialer, err := resolveDialer(b, types.ProxyConfig{Options: option.Outbound{Tag: "proxy"}})
	if err != nil {
		t.Fatalf("expected the direct outbound to resolve, got: %v", err)
	}
	if dialer == nil {
		t.Error("expected a non-nil dialer")
	}
}
