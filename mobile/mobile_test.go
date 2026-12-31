package mobile_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"v2pingo/mobile"
)

// startSOCKS5 starts a minimal no-auth SOCKS5 proxy that forwards CONNECT
// requests, so the facade tests run without touching the network.
func startSOCKS5(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start test SOCKS5 proxy: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSOCKS5(conn)
		}
	}()
	return ln.Addr().String()
}

func serveSOCKS5(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	header := make([]byte, 2)
	if _, err := io.ReadFull(br, header); err != nil || header[0] != 5 {
		return
	}
	methods := make([]byte, int(header[1]))
	if _, err := io.ReadFull(br, methods); err != nil {
		return
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return
	}
	req := make([]byte, 4)
	if _, err := io.ReadFull(br, req); err != nil || req[0] != 5 || req[1] != 1 {
		return
	}
	var host string
	switch req[3] {
	case 1:
		b := make([]byte, 4)
		if _, err := io.ReadFull(br, b); err != nil {
			return
		}
		host = net.IP(b).String()
	case 3:
		n := make([]byte, 1)
		if _, err := io.ReadFull(br, n); err != nil {
			return
		}
		b := make([]byte, int(n[0]))
		if _, err := io.ReadFull(br, b); err != nil {
			return
		}
		host = string(b)
	case 4:
		b := make([]byte, 16)
		if _, err := io.ReadFull(br, b); err != nil {
			return
		}
		host = net.IP(b).String()
	default:
		return
	}
	portBytes := make([]byte, 2)
	if _, err := io.ReadFull(br, portBytes); err != nil {
		return
	}
	port := int(portBytes[0])<<8 | int(portBytes[1])
	upstream, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 5*time.Second)
	if err != nil {
		_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer upstream.Close()
	if _, err := c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(upstream, br); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, upstream); done <- struct{}{} }()
	<-done
}

// startHangingListener accepts TCP connections (so the phase-1 precheck
// passes) but never answers, so a config using it runs until its timeout.
func startHangingListener(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start hanging listener: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(io.Discard, c)
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("failed to marshal JSON: %v", err)
	}
	return string(data)
}

type previewJSON struct {
	TotalLinks int `json:"totalLinks"`
	Types      []struct {
		Type  string `json:"type"`
		Count int    `json:"count"`
	} `json:"types"`
	Warnings []string `json:"warnings"`
}

type progressJSON struct {
	Phase       string   `json:"phase"`
	Total       int      `json:"total"`
	Tested      int      `json:"tested"`
	Healthy     int      `json:"healthy"`
	Flaky       int      `json:"flaky"`
	Dead        int      `json:"dead"`
	CoreErrors  int      `json:"coreErrors"`
	Unreachable int      `json:"unreachable"`
	ResultCount int      `json:"resultCount"`
	ElapsedMs   int64    `json:"elapsedMs"`
	Warnings    []string `json:"warnings"`
	Error       string   `json:"error"`
	ResultsFile string   `json:"resultsFile"`
	DetailsFile string   `json:"detailsFile"`
}

type resultsJSON struct {
	Total int `json:"total"`
	Items []struct {
		Index       int     `json:"index"`
		Protocol    string  `json:"protocol"`
		Host        string  `json:"host"`
		Port        int     `json:"port"`
		Endpoint    string  `json:"endpoint"`
		RawLink     string  `json:"rawLink"`
		Quality     string  `json:"quality"`
		SuccessRate float64 `json:"successRate"`
		StatusCode  int     `json:"statusCode"`
		LatencyMs   int64   `json:"latencyMs"`
		Attempts    int     `json:"attempts"`
		Successes   int     `json:"successes"`
	} `json:"items"`
}

func waitForPhase(t *testing.T, s *mobile.Session, want ...string) progressJSON {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var last progressJSON
	for time.Now().Before(deadline) {
		if err := json.Unmarshal([]byte(s.Progress()), &last); err != nil {
			t.Fatalf("invalid progress JSON: %v", err)
		}
		for _, phase := range want {
			if last.Phase == phase {
				return last
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for phase %v; last progress: %+v", want, last)
	return last
}

func parseResults(t *testing.T, raw string) resultsJSON {
	t.Helper()
	var page resultsJSON
	if err := json.Unmarshal([]byte(raw), &page); err != nil {
		t.Fatalf("invalid results JSON %q: %v", raw, err)
	}
	return page
}

func TestPreviewStartAndResults(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	proxyA := startSOCKS5(t)
	proxyB := startSOCKS5(t)
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "socks5://%s#a\nsocks5://%s#b\n", proxyA, proxyB)
	}))
	defer subSrv.Close()

	dataDir := t.TempDir()
	s, err := mobile.NewSession(mustJSON(t, map[string]any{
		"subscriptions":  []string{subSrv.URL},
		"targetUrl":      target.URL,
		"concurrency":    2,
		"timeoutSeconds": 5,
		"attempts":       1,
		"batchSize":      10,
		"dataDir":        dataDir,
	}))
	if err != nil {
		t.Fatalf("NewSession error: %v", err)
	}
	defer s.Close()

	if page := parseResults(t, s.Results(0)); page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("expected empty results before a run, got %+v", page)
	}

	rawPreview, err := s.Preview()
	if err != nil {
		t.Fatalf("Preview error: %v", err)
	}
	var preview previewJSON
	if err := json.Unmarshal([]byte(rawPreview), &preview); err != nil {
		t.Fatalf("invalid preview JSON %q: %v", rawPreview, err)
	}
	if preview.TotalLinks != 2 {
		t.Fatalf("preview totalLinks = %d, want 2", preview.TotalLinks)
	}
	if len(preview.Types) != 1 || preview.Types[0].Type != "socks" || preview.Types[0].Count != 2 {
		t.Fatalf("preview types = %+v, want one socks entry with count 2", preview.Types)
	}
	if len(preview.Warnings) != 0 {
		t.Fatalf("preview warnings = %v, want none", preview.Warnings)
	}
	cacheEntries, err := os.ReadDir(filepath.Join(dataDir, "cache"))
	if err != nil || len(cacheEntries) != 1 {
		t.Fatalf("expected the subscription to be cached, entries=%d err=%v", len(cacheEntries), err)
	}

	if err := s.Start(`["socks"]`); err != nil {
		t.Fatalf("Start error: %v", err)
	}
	progress := waitForPhase(t, s, "done", "canceled", "error")
	if progress.Phase != "done" {
		t.Fatalf("phase = %q (error %q), want done", progress.Phase, progress.Error)
	}
	if progress.Total != 2 || progress.Tested != 2 || progress.Healthy != 2 || progress.ResultCount != 2 {
		t.Fatalf("unexpected final progress: %+v", progress)
	}
	if progress.ResultsFile == "" || progress.DetailsFile == "" {
		t.Fatalf("expected output paths in progress: %+v", progress)
	}
	saved, err := os.ReadFile(progress.ResultsFile)
	if err != nil {
		t.Fatalf("failed to read saved results: %v", err)
	}
	for _, link := range []string{"socks5://" + proxyA, "socks5://" + proxyB} {
		if !strings.Contains(string(saved), link) {
			t.Errorf("saved results file missing %q:\n%s", link, string(saved))
		}
	}

	page := parseResults(t, s.Results(0))
	if page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("Results(0) = %+v, want 2 items", page)
	}
	item := page.Items[0]
	if item.Protocol != "socks" || item.Host != "127.0.0.1" || item.Port == 0 || item.Endpoint == "" {
		t.Errorf("unexpected item identity: %+v", item)
	}
	if item.Quality != "healthy" || item.StatusCode != 200 || item.Attempts != 1 || item.Successes != 1 || item.SuccessRate != 1 {
		t.Errorf("unexpected item metrics: %+v", item)
	}
	if item.RawLink != "socks5://"+proxyA+"#a" && item.RawLink != "socks5://"+proxyB+"#b" {
		t.Errorf("unexpected raw link %q", item.RawLink)
	}
	if tail := parseResults(t, s.Results(1)); tail.Total != 2 || len(tail.Items) != 1 {
		t.Errorf("Results(1) = %+v, want one item", tail)
	}
	if empty := parseResults(t, s.Results(2)); empty.Total != 2 || len(empty.Items) != 0 {
		t.Errorf("Results(2) = %+v, want no items", empty)
	}

	links := strings.Split(strings.TrimSpace(s.HealthyLinks()), "\n")
	if len(links) != 2 {
		t.Fatalf("HealthyLinks() returned %d links, want 2: %q", len(links), s.HealthyLinks())
	}
	for _, link := range links {
		if !strings.HasPrefix(link, "socks5://127.0.0.1:") {
			t.Errorf("unexpected healthy link %q", link)
		}
	}
}

// Start without a Preview must still work (it downloads missing sources), and
// Cancel must keep the healthy results found before the cancellation.
func TestCancelKeepsHealthyResults(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	proxy := startSOCKS5(t)
	hanging := startHangingListener(t)
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "socks5://%s#fast\nsocks5://%s#hanging\n", proxy, hanging)
	}))
	defer subSrv.Close()

	s, err := mobile.NewSession(mustJSON(t, map[string]any{
		"subscriptions":  []string{subSrv.URL},
		"targetUrl":      target.URL,
		"concurrency":    1,
		"timeoutSeconds": 5,
		"attempts":       1,
		"batchSize":      10,
		"dataDir":        t.TempDir(),
	}))
	if err != nil {
		t.Fatalf("NewSession error: %v", err)
	}
	defer s.Close()

	if err := s.Start(""); err != nil {
		t.Fatalf("Start error: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		var progress progressJSON
		if err := json.Unmarshal([]byte(s.Progress()), &progress); err != nil {
			t.Fatalf("invalid progress JSON: %v", err)
		}
		if progress.Phase == "error" || progress.Phase == "done" {
			t.Fatalf("run ended before cancellation: %+v", progress)
		}
		if progress.Healthy >= 1 {
			s.Cancel()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for the first healthy result: %+v", progress)
		}
		time.Sleep(10 * time.Millisecond)
	}
	progress := waitForPhase(t, s, "canceled", "done", "error")
	if progress.Phase != "canceled" {
		t.Fatalf("phase = %q (error %q), want canceled", progress.Phase, progress.Error)
	}
	if progress.Healthy < 1 || progress.ResultCount < 1 {
		t.Fatalf("cancelled run lost its healthy result: %+v", progress)
	}
	page := parseResults(t, s.Results(0))
	if page.Total < 1 || len(page.Items) < 1 || page.Items[0].RawLink != "socks5://"+proxy+"#fast" {
		t.Fatalf("unexpected results after cancel: %+v", page)
	}
	if saved, err := os.ReadFile(progress.ResultsFile); err != nil || !strings.Contains(string(saved), "socks5://"+proxy) {
		t.Fatalf("cancelled run must keep the healthy link in the results file (err %v): %q", err, string(saved))
	}
}

// A session configured with pasted raw links only works without any network
// fetch, and a failing config is counted as unreachable rather than healthy.
func TestRawLinksWithoutPreview(t *testing.T) {
	s, err := mobile.NewSession(mustJSON(t, map[string]any{
		"rawLinks":       []string{"socks5://127.0.0.1:1#dead"},
		"targetUrl":      "http://127.0.0.1:9/",
		"concurrency":    1,
		"timeoutSeconds": 1,
		"attempts":       1,
		"dataDir":        t.TempDir(),
	}))
	if err != nil {
		t.Fatalf("NewSession error: %v", err)
	}
	defer s.Close()

	rawPreview, err := s.Preview()
	if err != nil {
		t.Fatalf("Preview error: %v", err)
	}
	var preview previewJSON
	if err := json.Unmarshal([]byte(rawPreview), &preview); err != nil {
		t.Fatalf("invalid preview JSON %q: %v", rawPreview, err)
	}
	if preview.TotalLinks != 1 || len(preview.Types) != 1 || preview.Types[0].Type != "socks" {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	if err := s.Start(`["socks"]`); err != nil {
		t.Fatalf("Start error: %v", err)
	}
	progress := waitForPhase(t, s, "done", "canceled", "error")
	if progress.Phase != "done" || progress.Tested != 1 || progress.Healthy != 0 || progress.Unreachable != 1 {
		t.Fatalf("unexpected progress for unreachable link: %+v", progress)
	}
	if page := parseResults(t, s.Results(0)); page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("unreachable link must not produce results: %+v", page)
	}
}

func TestStartRejectsBadInput(t *testing.T) {
	s, err := mobile.NewSession(mustJSON(t, map[string]any{
		"rawLinks": []string{"socks5://127.0.0.1:1#dead"},
		"dataDir":  t.TempDir(),
	}))
	if err != nil {
		t.Fatalf("NewSession error: %v", err)
	}
	defer s.Close()

	if err := s.Start(`["bogus"]`); err == nil {
		t.Fatal("expected Start to reject an unknown config type")
	}
	if err := s.Start(`not-json`); err == nil {
		t.Fatal("expected Start to reject an invalid types list")
	}

	// No config of the selected type: the run ends in the error phase.
	if err := s.Start(`["vless"]`); err != nil {
		t.Fatalf("Start error: %v", err)
	}
	progress := waitForPhase(t, s, "error", "done", "canceled")
	if progress.Phase != "error" || !strings.Contains(progress.Error, "no testable configs") {
		t.Fatalf("unexpected progress: %+v", progress)
	}
}

func TestNewSessionValidation(t *testing.T) {
	validDir := t.TempDir()
	cases := []struct {
		name string
		cfg  string
	}{
		{"invalid json", `{`},
		{"missing data dir", `{"rawLinks":["socks5://127.0.0.1:1080"]}`},
		{"no sources", mustJSON(t, map[string]any{"dataDir": validDir})},
		{"invalid target url", mustJSON(t, map[string]any{"dataDir": validDir, "rawLinks": []string{"socks5://127.0.0.1:1080"}, "targetUrl": "not-a-url"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mobile.NewSession(tc.cfg); err == nil {
				t.Fatalf("expected NewSession(%s) to fail", tc.cfg)
			}
		})
	}

	// Mixed input: http(s) lines in rawLinks move to subscriptions, and the
	// ranges are clamped to the documented bounds.
	s, err := mobile.NewSession(mustJSON(t, map[string]any{
		"dataDir":     validDir,
		"rawLinks":    []string{"https://example.com/sub.txt", "socks5://127.0.0.1:1080#x"},
		"concurrency": 999,
		"attempts":    99,
	}))
	if err != nil {
		t.Fatalf("NewSession error: %v", err)
	}
	defer s.Close()
}
