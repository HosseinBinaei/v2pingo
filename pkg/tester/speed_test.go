package tester

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"v2pingo/pkg/types"
)

func TestResolveSpeedURLs(t *testing.T) {
	cases := []struct {
		name             string
		target           string
		explicitDown     string
		explicitUp       string
		downloadBytes    int64
		wantDown, wantUp string
	}{
		{"cloudflare root auto", "https://cloudflare.com", "", "", 4096, "https://speed.cloudflare.com/__down?bytes=4096", "https://speed.cloudflare.com/__up"},
		{"cloudflare subdomain auto", "https://cp.cloudflare.com/generate_204", "", "", 1024, "https://speed.cloudflare.com/__down?bytes=1024", "https://speed.cloudflare.com/__up"},
		{"other target auto skipped", "https://example.com", "", "", 1024, "", ""},
		{"explicit overrides for custom target", "https://example.com", "https://down.example/d", "https://up.example/u", 1024, "https://down.example/d", "https://up.example/u"},
		{"explicit trims and wins for cloudflare", "https://cloudflare.com", "  https://down.example/d  ", "  https://up.example/u  ", 1024, "https://down.example/d", "https://up.example/u"},
		{"cloudflare partial explicit fills other", "https://cloudflare.com", "https://down.example/d", "", 2048, "https://down.example/d", "https://speed.cloudflare.com/__up"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			down, up := ResolveSpeedURLs(tc.target, tc.explicitDown, tc.explicitUp, tc.downloadBytes)
			if down != tc.wantDown || up != tc.wantUp {
				t.Fatalf("ResolveSpeedURLs(%q, %q, %q, %d) = (%q, %q), want (%q, %q)",
					tc.target, tc.explicitDown, tc.explicitUp, tc.downloadBytes, down, up, tc.wantDown, tc.wantUp)
			}
		})
	}
}

func TestParseByteSizeAndLimits(t *testing.T) {
	valid := []struct {
		in   string
		want int64
	}{
		{"1024", 1024},
		{"1KB", 1024},
		{"256 KB", 256 << 10},
		{"1MB", 1 << 20},
		{"2MiB", 2 << 20},
		{"512b", 512},
	}
	for _, tc := range valid {
		got, err := ParseByteSize(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ParseByteSize(%q) = (%d, %v), want (%d, nil)", tc.in, got, err, tc.want)
		}
	}
	for _, in := range []string{"", "0", "-1KB", "abc", "1.5MB", "999999999999999999999MB"} {
		if got, err := ParseByteSize(in); err == nil {
			t.Errorf("ParseByteSize(%q) = %d, want error", in, got)
		}
	}

	if err := ValidateDownloadBytes(1); err != nil {
		t.Errorf("1 download byte must be valid: %v", err)
	}
	if err := ValidateDownloadBytes(MaxSpeedDownloadBytes); err != nil {
		t.Errorf("max download bytes must be valid: %v", err)
	}
	if err := ValidateDownloadBytes(MaxSpeedDownloadBytes + 1); err == nil {
		t.Error("download bytes above max must be rejected")
	}
	if err := ValidateDownloadBytes(0); err == nil {
		t.Error("zero download bytes must be rejected")
	}
	if err := ValidateUploadBytes(MaxSpeedUploadBytes); err != nil {
		t.Errorf("max upload bytes must be valid: %v", err)
	}
	if err := ValidateUploadBytes(MaxSpeedUploadBytes + 1); err == nil {
		t.Error("upload bytes above max must be rejected")
	}
	if got := FormatByteSize(1 << 20); got != "1MB" {
		t.Errorf("FormatByteSize(1MB) = %q", got)
	}
	if got := FormatByteSize(256 << 10); got != "256KB" {
		t.Errorf("FormatByteSize(256KB) = %q", got)
	}
	if got := FormatByteSize(123); got != "123B" {
		t.Errorf("FormatByteSize(123) = %q", got)
	}
	if got := SizeSlug(1 << 20); got != "1m" {
		t.Errorf("SizeSlug(1MB) = %q", got)
	}
	if got := SizeSlug(256 << 10); got != "256k" {
		t.Errorf("SizeSlug(256KB) = %q", got)
	}
	if got := SizeSlug(123); got != "123b" {
		t.Errorf("SizeSlug(123) = %q", got)
	}
}

func TestTestSpeedMeasuresDownloadAndUpload(t *testing.T) {
	const downBytes = 4096
	const upBytes = 2048
	var requests, upReceived, postRequests int32
	mux := http.NewServeMux()
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, downBytes))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		if r.Method == http.MethodPost {
			atomic.AddInt32(&postRequests, 1)
		}
		n, _ := io.Copy(io.Discard, r.Body)
		atomic.AddInt32(&upReceived, int32(n))
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	res := TestSpeed(context.Background(), directTestConfig(), SpeedOptions{
		DownloadURL:   srv.URL + "/down",
		UploadURL:     srv.URL + "/up",
		DownloadBytes: downBytes,
		UploadBytes:   upBytes,
		Timeout:       2 * time.Second,
	})
	if !res.Success || !res.DownloadSuccess || !res.UploadSuccess {
		t.Fatalf("expected successful download and upload, got %+v", res)
	}
	if res.DownloadBytes != downBytes || res.DownloadSpeedBps <= 0 || res.DownloadDuration <= 0 {
		t.Fatalf("unexpected download metrics: %+v", res)
	}
	if res.UploadBytes != upBytes || res.UploadSpeedBps <= 0 || res.UploadDuration <= 0 {
		t.Fatalf("unexpected upload metrics: %+v", res)
	}
	if res.DownloadError != "" || res.UploadError != "" {
		t.Fatalf("successful speed test must not record errors: %+v", res)
	}
	if got := atomic.LoadInt32(&requests); got != 2 {
		t.Fatalf("expected exactly one download and one upload request (no health probes), got %d", got)
	}
	if got := atomic.LoadInt32(&upReceived); got != upBytes {
		t.Fatalf("server received %d upload bytes, want %d", got, upBytes)
	}
	if got := atomic.LoadInt32(&postRequests); got != 1 {
		t.Fatalf("expected exactly one upload POST, got %d", got)
	}
}

func TestTestSpeedRunsBothDirectionsWhenOneFails(t *testing.T) {
	t.Run("download ok upload fails", func(t *testing.T) {
		const downBytes = 4096
		mux := http.NewServeMux()
		mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(make([]byte, downBytes))
		})
		mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			http.Error(w, "nope", http.StatusInternalServerError)
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		res := TestSpeed(context.Background(), directTestConfig(), SpeedOptions{
			DownloadURL:   srv.URL + "/down",
			UploadURL:     srv.URL + "/up",
			DownloadBytes: downBytes,
			UploadBytes:   2048,
			Timeout:       time.Second,
		})
		if res.Success {
			t.Fatal("speed test with a failed direction must not succeed")
		}
		if !res.DownloadSuccess || res.DownloadBytes != downBytes || res.DownloadSpeedBps <= 0 {
			t.Fatalf("download must still be measured, got %+v", res)
		}
		if res.UploadSuccess || !strings.Contains(res.UploadError, "500") {
			t.Fatalf("expected upload failure with HTTP 500, got %+v", res)
		}
	})

	t.Run("upload ok download fails", func(t *testing.T) {
		const upBytes = 2048
		mux := http.NewServeMux()
		mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "down", http.StatusBadGateway)
		})
		mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusNoContent)
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		res := TestSpeed(context.Background(), directTestConfig(), SpeedOptions{
			DownloadURL:   srv.URL + "/down",
			UploadURL:     srv.URL + "/up",
			DownloadBytes: 4096,
			UploadBytes:   upBytes,
			Timeout:       time.Second,
		})
		if res.Success {
			t.Fatal("speed test with a failed direction must not succeed")
		}
		if res.DownloadSuccess || !strings.Contains(res.DownloadError, "502") {
			t.Fatalf("expected download failure with HTTP 502, got %+v", res)
		}
		if !res.UploadSuccess || res.UploadBytes != upBytes || res.UploadSpeedBps <= 0 {
			t.Fatalf("upload must still be measured, got %+v", res)
		}
	})
}

func TestTestSpeedEmptyURLsFailClearly(t *testing.T) {
	res := TestSpeed(context.Background(), directTestConfig(), SpeedOptions{})
	if res.Success || res.DownloadSuccess || res.UploadSuccess {
		t.Fatalf("empty URLs must fail, got %+v", res)
	}
	if !strings.Contains(res.DownloadError, "empty") || !strings.Contains(res.UploadError, "empty") {
		t.Fatalf("expected clear empty URL errors, got down=%q up=%q", res.DownloadError, res.UploadError)
	}
}

func TestRunSpeedPoolDeliversEveryResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 1024))
	}))
	defer srv.Close()

	configs := []types.ProxyConfig{
		directTestConfig(),
		directTestConfig(),
		directTestConfig(),
	}
	configs[0].Index, configs[1].Index, configs[2].Index = 1, 2, 3

	var mu sync.Mutex
	got := 0
	RunSpeedPool(context.Background(), configs, 2, SpeedOptions{
		DownloadURL:   srv.URL + "/down",
		UploadURL:     srv.URL + "/up",
		DownloadBytes: 1024,
		UploadBytes:   512,
		Timeout:       time.Second,
	}, func(res types.SpeedResult) {
		if !res.Success {
			t.Errorf("expected speed success, got %+v", res)
		}
		mu.Lock()
		got++
		mu.Unlock()
	})
	if got != len(configs) {
		t.Fatalf("expected %d callbacks, got %d", len(configs), got)
	}
}
