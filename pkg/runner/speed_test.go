package runner_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box/option"

	"v2pingo/pkg/runner"
	"v2pingo/pkg/types"
)

func directSpeedConfig(index int, rawLink string) types.ProxyConfig {
	return types.ProxyConfig{
		Index:    index,
		Protocol: "vless",
		Host:     "127.0.0.1",
		Port:     443,
		RawLink:  rawLink,
		Options: option.Outbound{
			Type: "direct",
			Tag:  "proxy",
		},
	}
}

func TestSpeedOutputFileNames(t *testing.T) {
	base := filepath.Join("results", "results_20261218_120000.md")
	if got := runner.SpeedResultsFile(base, 1<<20, 256<<10); got != base+".speed-1m-256k.md" {
		t.Errorf("unexpected speed results path %q", got)
	}
	if got := runner.SpeedDetailsFile(base, 1<<20, 256<<10); got != base+".speed-1m-256k.details.md" {
		t.Errorf("unexpected speed details path %q", got)
	}
}

func TestReadResultLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "results.md")
	if err := os.WriteFile(path, []byte("vless://a#1\n\n  ss://b#2  \n"), 0644); err != nil {
		t.Fatal(err)
	}
	links, err := runner.ReadResultLinks(path)
	if err != nil {
		t.Fatalf("ReadResultLinks: %v", err)
	}
	if len(links) != 2 || links[0] != "vless://a#1" || links[1] != "ss://b#2" {
		t.Fatalf("unexpected links %v", links)
	}
}

func TestRunSpeedConfigsWritesSanitizedReports(t *testing.T) {
	const downBytes = 4 * 1024
	const upBytes = 2 * 1024
	var upHits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, downBytes))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if atomic.AddInt32(&upHits, 1) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	base := filepath.Join(dir, "results_20261218_120000.md")
	resultsFile := runner.SpeedResultsFile(base, downBytes, upBytes)
	detailsFile := runner.SpeedDetailsFile(base, downBytes, upBytes)
	configs := []types.ProxyConfig{
		directSpeedConfig(1, "vless://secret-one@192.0.2.1:443#one"),
		directSpeedConfig(2, "socks5://secret-two@192.0.2.2:1080#two"),
	}

	var mu sync.Mutex
	var callbackResults []types.SpeedResult
	summary, err := runner.RunSpeedConfigs(context.Background(), configs, runner.SpeedConfig{
		DownloadURL:   srv.URL + "/down",
		UploadURL:     srv.URL + "/up",
		DownloadBytes: downBytes,
		UploadBytes:   upBytes,
		Timeout:       2 * time.Second,
		Concurrency:   1,
		ResultsFile:   resultsFile,
		DetailsFile:   detailsFile,
	}, func(res types.SpeedResult) {
		mu.Lock()
		callbackResults = append(callbackResults, res)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("RunSpeedConfigs returned error: %v", err)
	}
	mu.Lock()
	gotCallbacks := len(callbackResults)
	mu.Unlock()
	if gotCallbacks != 2 {
		t.Fatalf("expected 2 result callbacks, got %d", gotCallbacks)
	}
	if summary.Tested != 2 || summary.Succeeded != 1 || summary.Failed != 1 {
		t.Fatalf("unexpected summary counters: %+v", summary)
	}
	if summary.DownloadBytes != downBytes || summary.UploadBytes != upBytes || summary.Elapsed <= 0 {
		t.Fatalf("unexpected summary payload/elapsed: %+v", summary)
	}
	if summary.ResultsFile != resultsFile || summary.DetailsFile != detailsFile {
		t.Fatalf("summary paths mismatch: %+v", summary)
	}

	raw, err := os.ReadFile(resultsFile)
	if err != nil {
		t.Fatalf("expected speed results file: %v", err)
	}
	if got, want := string(raw), "socks5://secret-two@192.0.2.2:1080#two\n"; got != want {
		t.Fatalf("speed results file = %q, want only the both-directions-success raw link %q", got, want)
	}

	details, err := os.ReadFile(detailsFile)
	if err != nil {
		t.Fatalf("expected speed details file: %v", err)
	}
	detailsText := string(details)
	for _, want := range []string{
		"# v2pingo speed test report",
		"Download URL: " + srv.URL + "/down",
		"Download payload: 4096 bytes",
		"Upload URL: " + srv.URL + "/up",
		"Upload payload: 2048 bytes",
		"| 1 | vless | 127.0.0.1:443 | partial |",
		"| 2 | vless | 127.0.0.1:443 | ok |",
		"HTTP 500",
	} {
		if !strings.Contains(detailsText, want) {
			t.Errorf("details report missing %q:\n%s", want, detailsText)
		}
	}
	for _, leak := range []string{"secret-one", "secret-two", "vless://", "socks5://"} {
		if strings.Contains(detailsText, leak) {
			t.Errorf("details report leaked %q:\n%s", leak, detailsText)
		}
	}
}

func TestRunSpeedConfigsNoSuccessStillCreatesOutputs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = io.Copy(io.Discard, r.Body)
		}
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()

	dir := t.TempDir()
	resultsFile := filepath.Join(dir, "out.md.speed-1m-256k.md")
	detailsFile := filepath.Join(dir, "out.md.speed-1m-256k.details.md")
	summary, err := runner.RunSpeedConfigs(context.Background(), []types.ProxyConfig{
		directSpeedConfig(1, "vless://secret@192.0.2.1:443#one"),
	}, runner.SpeedConfig{
		DownloadURL:   srv.URL + "/down",
		UploadURL:     srv.URL + "/up",
		DownloadBytes: 1024,
		UploadBytes:   512,
		Timeout:       time.Second,
		Concurrency:   1,
		ResultsFile:   resultsFile,
		DetailsFile:   detailsFile,
	}, nil)
	if err != nil {
		t.Fatalf("RunSpeedConfigs: %v", err)
	}
	if summary.Succeeded != 0 || summary.Failed != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	raw, err := os.ReadFile(resultsFile)
	if err != nil {
		t.Fatalf("expected empty results file: %v", err)
	}
	if len(raw) != 0 {
		t.Fatalf("failed speed test must not save any link, got %q", raw)
	}
	if _, err := os.Stat(detailsFile); err != nil {
		t.Fatalf("expected details file: %v", err)
	}
}

func TestRunSpeedConfigsCancellationSavesPartialResults(t *testing.T) {
	var hits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) <= 2 {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(make([]byte, 1024))
			return
		}
		<-r.Context().Done()
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if atomic.AddInt32(&hits, 1) <= 2 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dir := t.TempDir()
	base := filepath.Join(dir, "base.md")
	resultsFile := runner.SpeedResultsFile(base, 1024, 512)
	detailsFile := runner.SpeedDetailsFile(base, 1024, 512)
	configs := []types.ProxyConfig{
		directSpeedConfig(1, "vless://secret-first@192.0.2.1:443#first"),
		directSpeedConfig(2, "vless://secret-second@192.0.2.2:443#second"),
		directSpeedConfig(3, "vless://secret-third@192.0.2.3:443#third"),
	}
	summary, err := runner.RunSpeedConfigs(ctx, configs, runner.SpeedConfig{
		DownloadURL:   srv.URL + "/down",
		UploadURL:     srv.URL + "/up",
		DownloadBytes: 1024,
		UploadBytes:   512,
		Timeout:       5 * time.Second,
		Concurrency:   1,
		ResultsFile:   resultsFile,
		DetailsFile:   detailsFile,
	}, func(res types.SpeedResult) {
		if res.Success {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if summary.Succeeded != 1 || summary.Tested >= 3 {
		t.Fatalf("expected one success and partial progress, got %+v", summary)
	}
	raw, readErr := os.ReadFile(resultsFile)
	if readErr != nil {
		t.Fatalf("expected partial results file: %v", readErr)
	}
	if !strings.Contains(string(raw), "vless://secret-first@192.0.2.1:443#first") {
		t.Fatalf("partial results must keep the successful link, got %q", raw)
	}
	if strings.Contains(string(raw), "secret-second") || strings.Contains(string(raw), "secret-third") {
		t.Fatalf("partial results must only keep successful links, got %q", raw)
	}
	if _, statErr := os.Stat(detailsFile); statErr != nil {
		t.Fatalf("expected partial details file: %v", statErr)
	}
}

func TestRunSpeedConfigsRequiresBothURLs(t *testing.T) {
	dir := t.TempDir()
	_, err := runner.RunSpeedConfigs(context.Background(), []types.ProxyConfig{
		directSpeedConfig(1, "vless://secret@192.0.2.1:443#one"),
	}, runner.SpeedConfig{
		UploadURL:   "https://up.example/u",
		ResultsFile: filepath.Join(dir, "out.md"),
		DetailsFile: filepath.Join(dir, "out.details.md"),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "download URL") {
		t.Fatalf("expected missing download URL error, got %v", err)
	}
}
