package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"v2pingo/pkg/subscription"
	"v2pingo/pkg/tester"
)

// goExecutable returns the Go tool used to build the integration test binary.
func goExecutable() string {
	if path, err := exec.LookPath("go"); err == nil {
		return path
	}
	return `C:\Program Files\Go\bin\go.exe`
}

func TestStringSliceFlag(t *testing.T) {
	var s stringSliceFlag
	if s.String() != "" {
		t.Errorf("expected empty string, got %s", s.String())
	}

	err := s.Set("http://sub1.com, http://sub2.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(s) != 2 {
		t.Fatalf("expected 2 elements, got %d", len(s))
	}
	if s[0] != "http://sub1.com" || s[1] != "http://sub2.com" {
		t.Errorf("unexpected elements: %v", s)
	}

	err = s.Set("http://sub3.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(s) != 3 {
		t.Fatalf("expected 3 elements, got %d", len(s))
	}
	if s.String() != "http://sub1.com,http://sub2.com,http://sub3.com" {
		t.Errorf("unexpected string representation: %s", s.String())
	}
}

func TestCLIIntegration(t *testing.T) {
	// Create mock server for subscription endpoint
	mockSubContent := "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:1080?type=tcp#TestVLESS\n"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(mockSubContent))
	}))
	defer ts.Close()

	// Build temporary binary
	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "v2pingo_test.exe")

	buildCmd := exec.Command(goExecutable(), "build", "-o", binPath, ".")
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("failed to build test binary: %v\nOutput: %s", err, string(buildOut))
	}

	// Run binary with flags
	cmd := exec.Command(binPath,
		"-default-subs=false",
		"-sub", ts.URL,
		"-c", "2",
		"-timeout", "1s",
		"-v",
		// Keep the integration test offline: no paste.rs upload attempt.
		"-paste=false",
		// -cache=false disables the cache, so the test writes nothing to the repository.
		"-cache=false",
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
	}

	outStr := string(out)
	if !strings.Contains(outStr, "Fetching subscriptions from 1 sources...") {
		t.Errorf("output missing fetching line: %s", outStr)
	}
	if !strings.Contains(outStr, "Extracted 1 raw proxy share links.") {
		t.Errorf("output missing extracted links line: %s", outStr)
	}
	if !strings.Contains(outStr, "TEST SUMMARY") {
		t.Errorf("output missing TEST SUMMARY: %s", outStr)
	}
	if !strings.Contains(outStr, "Healthy links appended to") {
		t.Errorf("output missing appended results line: %s", outStr)
	}
}

// serveSOCKS5 accepts CONNECT requests on ln and forwards them to the requested
// address. It is a minimal no-auth SOCKS5 server that gives the paste
// integration test a genuinely working proxy without touching the network.
func serveSOCKS5(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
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
			if _, err := c.Write([]byte{5, 0}); err != nil { // no authentication required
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
				_, _ = c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0}) // connection refused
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
		}(conn)
	}
}

// TestCLIIntegrationPastesResults exercises the full requested flow against a
// mock paste service: once a healthy config is saved to the results file, the
// program asks whether to publish it, an affirmative answer uploads the file,
// and the returned link is printed.
func TestCLIIntegrationPastesResults(t *testing.T) {
	var mu sync.Mutex
	var pastedBody string
	var pasteHits int
	pasteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		pastedBody = string(body)
		pasteHits++
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintln(w, "https://paste.rs/xyz789")
	}))
	defer pasteSrv.Close()

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start the local SOCKS5 proxy: %v", err)
	}
	defer ln.Close()
	go serveSOCKS5(ln)

	proxyLink := "socks5://" + ln.Addr().String() + "#local"
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, proxyLink)
	}))
	defer subSrv.Close()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "v2pingo_paste_test.exe")
	buildCmd := exec.Command(goExecutable(), "build", "-o", binPath, ".")
	if buildOut, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build test binary: %v\nOutput: %s", err, string(buildOut))
	}

	cmd := exec.Command(binPath,
		"-default-subs=false",
		"-sub", subSrv.URL,
		"-url", targetSrv.URL,
		"-c", "1",
		"-timeout", "10s",
		"-paste-url", pasteSrv.URL,
	)
	// Isolate the results/ directory so the test does not pollute the repo.
	cmd.Dir = tmpDir
	// Answer the paste confirmation prompt with an explicit yes.
	cmd.Stdin = strings.NewReader("y\n")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
	}
	outStr := string(out)

	if !strings.Contains(outStr, "Upload results to "+pasteSrv.URL+"? [y/N]: ") {
		t.Errorf("expected the paste confirmation prompt naming the custom endpoint, got:\n%s", outStr)
	}
	if !strings.Contains(outStr, "Paste link: https://paste.rs/xyz789") {
		t.Errorf("expected the paste link to be printed, got:\n%s", outStr)
	}
	mu.Lock()
	defer mu.Unlock()
	if pasteHits != 1 {
		t.Errorf("expected exactly one paste upload, got %d", pasteHits)
	}
	if !strings.Contains(pastedBody, proxyLink) {
		t.Errorf("expected the uploaded body to contain the healthy config %q, got: %q", proxyLink, pastedBody)
	}
}

// TestCLIIntegrationPasteDeclined verifies that any answer other than y/yes
// keeps the results local: no upload, no link.
func TestCLIIntegrationPasteDeclined(t *testing.T) {
	var mu sync.Mutex
	pasteHits := 0
	pasteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		pasteHits++
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintln(w, "https://paste.rs/should-not-happen")
	}))
	defer pasteSrv.Close()

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start the local SOCKS5 proxy: %v", err)
	}
	defer ln.Close()
	go serveSOCKS5(ln)

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "socks5://"+ln.Addr().String()+"#local")
	}))
	defer subSrv.Close()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "v2pingo_paste_decline_test.exe")
	buildCmd := exec.Command(goExecutable(), "build", "-o", binPath, ".")
	if buildOut, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build test binary: %v\nOutput: %s", err, string(buildOut))
	}

	cmd := exec.Command(binPath,
		"-default-subs=false",
		"-sub", subSrv.URL,
		"-url", targetSrv.URL,
		"-c", "1",
		"-timeout", "10s",
		"-paste-url", pasteSrv.URL,
	)
	cmd.Dir = tmpDir
	cmd.Stdin = strings.NewReader("n\n")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
	}
	outStr := string(out)

	if strings.Contains(outStr, "Paste link:") {
		t.Errorf("declined run must not print a paste link, got:\n%s", outStr)
	}
	if !strings.Contains(outStr, "Skipped paste upload.") {
		t.Errorf("expected a skipped-upload notice, got:\n%s", outStr)
	}
	mu.Lock()
	defer mu.Unlock()
	if pasteHits != 0 {
		t.Errorf("declined run must not upload anything, got %d upload(s)", pasteHits)
	}
}

// localProxyEnv starts a loopback SOCKS5 proxy plus a subscription server that
// offers it, so a CLI test can run the whole flow without touching the network.
// It returns the subscription URL and the target URL the tested node must reach.
func localProxyEnv(t *testing.T) (subURL, targetURL string) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start the local SOCKS5 proxy: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go serveSOCKS5(ln)

	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(targetSrv.Close)

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "socks5://"+ln.Addr().String()+"#local")
	}))
	t.Cleanup(subSrv.Close)

	return subSrv.URL, targetSrv.URL
}

// pasteTestBinary builds the CLI once for a paste integration test and returns
// its path plus the isolated working directory the run must use.
func pasteTestBinary(t *testing.T, name string) string {
	t.Helper()
	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, name)
	buildCmd := exec.Command(goExecutable(), "build", "-o", binPath, ".")
	if buildOut, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build test binary: %v\nOutput: %s", err, string(buildOut))
	}
	return binPath
}

// TestCLIIntegrationPasteRetryAfterFailure verifies that a failed upload is
// reported and, when the user answers yes to the retry question, the upload is
// attempted again and the link is printed.
func TestCLIIntegrationPasteRetryAfterFailure(t *testing.T) {
	var mu sync.Mutex
	hits := 0
	pasteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		attempt := hits
		mu.Unlock()
		if attempt == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprintln(w, "boom")
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintln(w, "https://paste.rs/retry123")
	}))
	defer pasteSrv.Close()

	subURL, targetURL := localProxyEnv(t)
	binPath := pasteTestBinary(t, "v2pingo_paste_retry_test.exe")

	cmd := exec.Command(binPath,
		"-default-subs=false",
		"-sub", subURL,
		"-url", targetURL,
		"-c", "1",
		"-timeout", "10s",
		"-paste-url", pasteSrv.URL,
	)
	cmd.Dir = filepath.Dir(binPath)
	// yes to the initial prompt, then yes to the retry prompt.
	cmd.Stdin = strings.NewReader("y\ny\n")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
	}
	outStr := string(out)

	if !strings.Contains(outStr, "failed to upload results file") {
		t.Errorf("expected the first upload failure to be reported, got:\n%s", outStr)
	}
	if !strings.Contains(outStr, "Retry uploading") {
		t.Errorf("expected the retry question after the failure, got:\n%s", outStr)
	}
	if !strings.Contains(outStr, "Paste link: https://paste.rs/retry123") {
		t.Errorf("expected the link from the successful retry, got:\n%s", outStr)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits != 2 {
		t.Errorf("expected exactly two upload attempts (one failed, one retried), got %d", hits)
	}
}

// TestCLIIntegrationPasteRetryDeclined verifies that declining the retry
// question ends the run: the failure is reported, no further attempt is made,
// and no link is printed.
func TestCLIIntegrationPasteRetryDeclined(t *testing.T) {
	var mu sync.Mutex
	hits := 0
	pasteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprintln(w, "boom")
	}))
	defer pasteSrv.Close()

	subURL, targetURL := localProxyEnv(t)
	binPath := pasteTestBinary(t, "v2pingo_paste_retry_decline_test.exe")

	cmd := exec.Command(binPath,
		"-default-subs=false",
		"-sub", subURL,
		"-url", targetURL,
		"-c", "1",
		"-timeout", "10s",
		"-paste-url", pasteSrv.URL,
	)
	cmd.Dir = filepath.Dir(binPath)
	// yes to the initial prompt, no to the retry question.
	cmd.Stdin = strings.NewReader("y\nn\n")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
	}
	outStr := string(out)

	if !strings.Contains(outStr, "Retry uploading") {
		t.Errorf("expected the retry question after the failure, got:\n%s", outStr)
	}
	if !strings.Contains(outStr, "Giving up on paste upload") {
		t.Errorf("expected the give-up notice, got:\n%s", outStr)
	}
	if strings.Contains(outStr, "Paste link:") {
		t.Errorf("declined retry must not print a paste link, got:\n%s", outStr)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits != 1 {
		t.Errorf("declined retry must not upload again, got %d attempt(s)", hits)
	}
}

// TestResolveFetchMode covers the cache question: a disabled cache and an empty
// cache directory download the sources, an explicit y refreshes them from their
// source links, and every other answer reuses the cached files.
func TestResolveFetchMode(t *testing.T) {
	if mode := resolveFetchMode(bufio.NewReader(strings.NewReader("y\n")), ""); mode != subscription.FetchNetwork {
		t.Errorf("a disabled cache must download the sources, got mode %v", mode)
	}

	empty := t.TempDir()
	if mode := resolveFetchMode(bufio.NewReader(strings.NewReader("y\n")), empty); mode != subscription.FetchNetwork {
		t.Errorf("an empty cache must be filled from the network, got mode %v", mode)
	}

	cacheDir := t.TempDir()
	url := "https://example.com/one.txt"
	if err := os.WriteFile(filepath.Join(cacheDir, subscription.CacheFileName(url)), []byte("vless://a@1.1.1.1:443#a"), 0644); err != nil {
		t.Fatalf("failed to write a cached source: %v", err)
	}

	if mode := resolveFetchMode(bufio.NewReader(strings.NewReader("y\n")), cacheDir); mode != subscription.FetchNetwork {
		t.Errorf("answering yes must refresh the sources from their links, got mode %v", mode)
	}
	for _, answer := range []string{"", "n\n", "x\n", "\n"} {
		if mode := resolveFetchMode(bufio.NewReader(strings.NewReader(answer)), cacheDir); mode != subscription.FetchCache {
			t.Errorf("answer %q must reuse the cached files, got mode %v", answer, mode)
		}
	}
}

// TestResolveCacheDir covers -cache/-cache-dir wiring: disabling the cache yields
// no directory at all, so nothing is read from or written to disk.
func TestResolveCacheDir(t *testing.T) {
	if got := resolveCacheDir("cache", false); got != "" {
		t.Errorf("disabled cache must resolve to no directory, got %q", got)
	}
	existing := t.TempDir()
	if got := resolveCacheDir(existing, true); got != existing {
		t.Errorf("resolveCacheDir(%q) = %q, want %q", existing, got, existing)
	}
	if got := resolveCacheDir("", true); got != subscription.DefaultCacheDir {
		t.Errorf("an empty -cache-dir must fall back to %q, got %q", subscription.DefaultCacheDir, got)
	}
}

// TestCLIIntegrationSubscriptionCache covers the source cache end to end: the
// first run downloads the sources and caches them, a later run reuses the cached
// copy without contacting the source, and answering yes re-downloads the source
// links and replaces the cached payload.
func TestCLIIntegrationSubscriptionCache(t *testing.T) {
	var mu sync.Mutex
	payload := "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:1080?type=tcp#CachedOne\n"
	hits := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		body := payload
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	defer ts.Close()

	tmpDir := t.TempDir()
	binPath := pasteTestBinary(t, "v2pingo_cache_test.exe")
	cachedFile := filepath.Join(tmpDir, "cache", subscription.CacheFileName(ts.URL))

	run := func(stdin string) string {
		t.Helper()
		cmd := exec.Command(binPath,
			"-default-subs=false",
			"-sub", ts.URL,
			"-c", "1",
			"-timeout", "1s",
			"-paste=false",
		)
		cmd.Dir = tmpDir
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
		}
		return string(out)
	}
	hitsNow := func() int {
		mu.Lock()
		defer mu.Unlock()
		return hits
	}
	cachedBody := func() string {
		t.Helper()
		body, err := os.ReadFile(cachedFile)
		if err != nil {
			t.Fatalf("expected a cached source at %s: %v", cachedFile, err)
		}
		return string(body)
	}

	// First run: nothing is cached yet, so the source is downloaded and stored.
	out := run("")
	if !strings.Contains(out, "No cached subscriptions") {
		t.Fatalf("expected the first run to report an empty cache, got:\n%s", out)
	}
	if !strings.Contains(cachedBody(), "CachedOne") {
		t.Fatalf("expected the downloaded payload to be cached, got %q", cachedBody())
	}
	firstHits := hitsNow()
	if firstHits != 1 {
		t.Fatalf("expected exactly one source download on the first run, got %d", firstHits)
	}

	// Second run: the cached copy is reused, so the source is never contacted and
	// the newer payload the server would serve is ignored.
	mu.Lock()
	payload = "vless://11111111-1111-1111-1111-111111111111@127.0.0.1:1080?type=tcp#FreshTwo\n"
	mu.Unlock()
	out = run("n\n")
	if !strings.Contains(out, subscription.CachePrompt) {
		t.Fatalf("expected the cache question when a cache exists, got:\n%s", out)
	}
	if !strings.Contains(out, "Cache: 1 file(s)") {
		t.Fatalf("expected the cached files to be announced, got:\n%s", out)
	}
	if got := hitsNow(); got != firstHits {
		t.Fatalf("reusing the cache must not contact the source, hits %d -> %d", firstHits, got)
	}
	if !strings.Contains(cachedBody(), "CachedOne") {
		t.Fatalf("reusing the cache must not rewrite the cached payload, got %q", cachedBody())
	}

	// Third run: answering yes downloads fresh copies and replaces the cache.
	out = run("y\n")
	if !strings.Contains(out, "Extracted 1 raw proxy share links.") {
		t.Fatalf("expected the refreshed run to extract the new link, got:\n%s", out)
	}
	if got := hitsNow(); got != firstHits+1 {
		t.Fatalf("answering yes must download the source again, hits %d -> %d", firstHits, got)
	}
	if !strings.Contains(cachedBody(), "FreshTwo") {
		t.Fatalf("expected the cache to be replaced by the fresh payload, got %q", cachedBody())
	}
}

func TestCLIIntegrationSubscriptionFile(t *testing.T) {
	// Create mock server for subscription endpoint
	mockSubContent := "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:1080?type=tcp#FileVLESS\n"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(mockSubContent))
	}))
	defer ts.Close()

	tmpDir := t.TempDir()
	subFile := filepath.Join(tmpDir, "sub-input.txt")
	// Comments, blank lines and duplicate URLs must not add extra subscriptions.
	content := "# subscriptions from file\n\n" + ts.URL + "\n" + ts.URL + "\n"
	if err := os.WriteFile(subFile, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write subscription file: %v", err)
	}

	binPath := filepath.Join(tmpDir, "v2pingo_subfile_test.exe")
	buildCmd := exec.Command(goExecutable(), "build", "-o", binPath, ".")
	buildOut, err := buildCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("failed to build test binary: %v\nOutput: %s", err, string(buildOut))
	}

	cmd := exec.Command(binPath, "-sub-file", subFile, "-c", "2", "-timeout", "1s", "-paste=false", "-cache=false")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
	}

	outStr := string(out)
	if !strings.Contains(outStr, "Loaded 1 subscription URL(s) from "+subFile) {
		t.Errorf("output missing loaded subscription file line: %s", outStr)
	}
	if !strings.Contains(outStr, "Fetching subscriptions from 1 sources...") {
		t.Errorf("output missing fetching line: %s", outStr)
	}
	if !strings.Contains(outStr, "Extracted 1 raw proxy share links.") {
		t.Errorf("output missing extracted links line: %s", outStr)
	}
	if !strings.Contains(outStr, "TEST SUMMARY") {
		t.Errorf("output missing TEST SUMMARY: %s", outStr)
	}
}

// TestCLIDefaultTargetURL verifies the -url flag ships the cloudflare.com
// default: -h prints every flag with its default value, so the usage text
// shows exactly what a plain run without -url would test against. (-h exits
// with status 2, so its error is expected and ignored.)
func TestCLIDefaultTargetURL(t *testing.T) {
	binPath := pasteTestBinary(t, "v2pingo_default_url_test.exe")

	out, _ := exec.Command(binPath, "-h").CombinedOutput()
	outStr := string(out)
	if !strings.Contains(outStr, "-url") {
		t.Fatalf("usage output is missing the -url flag:\n%s", outStr)
	}
	if !strings.Contains(outStr, fmt.Sprintf("(default %q)", "https://cloudflare.com")) {
		t.Errorf("expected -url to default to %q, got:\n%s", "https://cloudflare.com", outStr)
	}
}

func TestResolveResultsFiles(t *testing.T) {
	resultsFile, checkpointFile, err := resolveResultsFiles("")
	if err != nil {
		t.Fatalf("fresh run must not fail: %v", err)
	}
	if filepath.Dir(resultsFile) != "results" || !strings.HasPrefix(filepath.Base(resultsFile), "results_") || !strings.HasSuffix(resultsFile, ".md") {
		t.Errorf("unexpected default results file %q", resultsFile)
	}
	if checkpointFile != resultsFile+".checkpoint" {
		t.Errorf("checkpoint file = %q, want %q", checkpointFile, resultsFile+".checkpoint")
	}

	existing := filepath.Join(t.TempDir(), "results_custom.md")
	if err := os.WriteFile(existing, []byte("vless://x\n"), 0644); err != nil {
		t.Fatalf("failed to write results file: %v", err)
	}
	gotResults, gotCheckpoint, err := resolveResultsFiles(existing)
	if err != nil {
		t.Fatalf("resuming an existing results file must not fail: %v", err)
	}
	if gotResults != existing || gotCheckpoint != existing+".checkpoint" {
		t.Errorf("resume paths = (%q, %q), want (%q, %q)", gotResults, gotCheckpoint, existing, existing+".checkpoint")
	}

	if _, _, err := resolveResultsFiles(filepath.Join(t.TempDir(), "missing.md")); err == nil {
		t.Fatal("expected an error for a missing resume results file")
	}
}

// TestCLIIntegrationResume verifies that -resume reuses the given results file
// and its checkpoint: a run whose checkpoint already covers every batch tests
// nothing, appends nothing and creates no fresh results file.
func TestCLIIntegrationResume(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:1080?type=tcp#TestVLESS\n")
	}))
	defer ts.Close()

	binPath := pasteTestBinary(t, "v2pingo_resume_test.exe")

	tmpDir := t.TempDir()
	resumeFile := filepath.Join(tmpDir, "results_20260101_000000.md")
	if err := os.WriteFile(resumeFile, []byte("vless://existing@127.0.0.1:1080#kept\n"), 0644); err != nil {
		t.Fatalf("failed to write resume results file: %v", err)
	}
	if err := os.WriteFile(resumeFile+".checkpoint", []byte("1"), 0644); err != nil {
		t.Fatalf("failed to write checkpoint file: %v", err)
	}

	cmd := exec.Command(binPath,
		"-default-subs=false",
		"-sub", ts.URL,
		"-resume", resumeFile,
		"-c", "2",
		"-timeout", "1s",
		"-paste=false",
		"-cache=false",
	)
	cmd.Dir = tmpDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
	}
	outStr := string(out)
	if !strings.Contains(outStr, "Healthy links appended to "+resumeFile) {
		t.Errorf("output does not report the resumed results file: %s", outStr)
	}
	if !strings.Contains(outStr, "Tested:        0") {
		t.Errorf("resumed run must test nothing when the checkpoint is complete: %s", outStr)
	}
	data, err := os.ReadFile(resumeFile)
	if err != nil {
		t.Fatalf("failed to read resume results file: %v", err)
	}
	if string(data) != "vless://existing@127.0.0.1:1080#kept\n" {
		t.Errorf("resume results file must stay untouched, got %q", string(data))
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "results")); !os.IsNotExist(err) {
		t.Errorf("resumed run must not create a fresh results directory, stat err: %v", err)
	}

	// A missing resume file must fail before any fetch happens.
	missing := filepath.Join(tmpDir, "nope.md")
	out, err = exec.Command(binPath, "-default-subs=false", "-resume", missing, "-paste=false", "-cache=false").CombinedOutput()
	if err == nil {
		t.Fatalf("expected -resume with a missing file to fail:\n%s", string(out))
	}
	if !strings.Contains(string(out), "resume results file") {
		t.Errorf("expected a resume error message, got:\n%s", string(out))
	}
}

func TestParseTypesFlag(t *testing.T) {
	if got, err := parseTypesFlag(""); err != nil || got != nil {
		t.Errorf("empty flag must disable filtering, got (%v, %v)", got, err)
	}
	if got, err := parseTypesFlag("   "); err != nil || got != nil {
		t.Errorf("blank flag must disable filtering, got (%v, %v)", got, err)
	}
	got, err := parseTypesFlag("socks")
	if err != nil || len(got) != 1 || got[0] != "socks" {
		t.Errorf("single type: got (%v, %v)", got, err)
	}
	got, err = parseTypesFlag("ss, Socks5")
	if err != nil || len(got) != 2 || got[0] != "shadowsocks" || got[1] != "socks" {
		t.Errorf("aliases must resolve canonically: got (%v, %v)", got, err)
	}
	got, err = parseTypesFlag("vmess,vmess , hy2")
	if err != nil || len(got) != 2 || got[0] != "vmess" || got[1] != "hysteria2" {
		t.Errorf("duplicates must collapse: got (%v, %v)", got, err)
	}
	if got, err := parseTypesFlag("vmess,bogus"); err == nil || got != nil {
		t.Errorf("unknown type must fail with the valid names listed, got (%v, %v)", got, err)
	}
}

// TestCLIIntegrationTypeFilter covers -types in the CLI path: the mixed source
// keeps only the selected type and says so.
func TestCLIIntegrationTypeFilter(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "vless://00000000-0000-0000-0000-000000000000@127.0.0.1:1080?type=tcp#V\nsocks5://127.0.0.1:1080#S\n")
	}))
	defer ts.Close()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "v2pingo_types_test.exe")
	buildCmd := exec.Command(goExecutable(), "build", "-o", binPath, ".")
	if buildOut, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build test binary: %v\nOutput: %s", err, string(buildOut))
	}

	cmd := exec.Command(binPath,
		"-default-subs=false",
		"-sub", ts.URL,
		"-c", "1",
		"-timeout", "1s",
		"-v",
		"-paste=false",
		"-cache=false",
		"-types", "socks",
	)
	cmd.Dir = tmpDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("binary execution failed: %v\nOutput: %s", err, string(out))
	}
	outStr := string(out)
	if !strings.Contains(outStr, "Extracted 2 raw proxy share links.") {
		t.Errorf("output missing extracted line: %s", outStr)
	}
	if !strings.Contains(outStr, "Type filter socks: kept 1 of 2 links.") {
		t.Errorf("output missing type filter line: %s", outStr)
	}
	if !strings.Contains(outStr, "TEST SUMMARY") {
		t.Errorf("output missing TEST SUMMARY: %s", outStr)
	}
}

// TestStartUpdateCheckDisabled covers the dev-build short-circuit: without a
// comparable release version the probe never starts and the channel is nil.
func TestStartUpdateCheckDisabled(t *testing.T) {
	for _, current := range []string{"dev", "", "  "} {
		if ch := startUpdateCheck(current); ch != nil {
			t.Errorf("startUpdateCheck(%q) must be disabled, got a channel", current)
		}
	}
}

// TestStartUpdateCheckDeliversNotice stubs the probe and verifies the channel
// carries exactly the probe's one-line notice. The stub channel is buffered so
// the test never depends on goroutine timing.
func TestStartUpdateCheckDeliversNotice(t *testing.T) {
	orig := noticeProbe
	defer func() { noticeProbe = orig }()
	noticeProbe = func(ctx context.Context, client *http.Client, current, endpoint string) string {
		if current != "v1.0.0" {
			t.Errorf("probe must run for the built version, got %q", current)
		}
		if endpoint != "" || client != nil {
			t.Errorf("probe must use the defaults, got endpoint %q client %v", endpoint, client)
		}
		return "Update available: v9.9.9 (you are running v1.0.0)"
	}

	ch := startUpdateCheck("v1.0.0")
	if ch == nil {
		t.Fatal("startUpdateCheck must return a channel for a release version")
	}
	select {
	case got := <-ch:
		if got != "Update available: v9.9.9 (you are running v1.0.0)" {
			t.Errorf("unexpected notice %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the notice never arrived on the channel")
	}
}

// TestVersionFlagIntegration verifies -version prints the injected version and
// exits immediately, before any subscription or testing machinery starts.
func TestVersionFlagIntegration(t *testing.T) {
	binPath := pasteTestBinary(t, "v2pingo_version_test.exe")

	out, err := exec.Command(binPath, "-version").CombinedOutput()
	if err != nil {
		t.Fatalf("-version must exit successfully, got %v\nOutput: %s", err, string(out))
	}
	if outStr := string(out); !strings.Contains(outStr, "v2pingo") {
		t.Errorf("expected the version banner, got:\n%s", outStr)
	}
}

// TestCLIRejectsOutOfRangeConcurrency pins the documented 1..200 range of the
// -c flag: out-of-range values must fail before any fetch or test work starts.
func TestCLIRejectsOutOfRangeConcurrency(t *testing.T) {
	binPath := pasteTestBinary(t, "v2pingo_concurrency_test.exe")

	for _, value := range []string{"0", "-1", strconv.Itoa(tester.MaxConcurrency + 1)} {
		cmd := exec.Command(binPath, "-default-subs=false", "-c", value, "-paste=false", "-cache=false")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("-c %s unexpectedly succeeded:\n%s", value, string(out))
		}
		if !strings.Contains(string(out), "concurrency must be between 1 and 200") {
			t.Errorf("-c %s: expected the concurrency range error, got:\n%s", value, string(out))
		}
	}
}

func TestValidateTestFlags(t *testing.T) {
	for _, concurrency := range []int{1, tester.MaxConcurrency} {
		if err := validateTestFlags(concurrency, 3, 0.8, 8*time.Second, 1<<20, 256<<10); err != nil {
			t.Fatalf("expected valid flags with concurrency %d, got: %v", concurrency, err)
		}
	}
	cases := []struct {
		name         string
		concurrency  int
		attempts     int
		minSuccess   float64
		speedTimeout time.Duration
		downBytes    int64
		upBytes      int64
	}{
		{"concurrency zero", 0, 3, 0.8, time.Second, 1, 1},
		{"concurrency negative", -1, 3, 0.8, time.Second, 1, 1},
		{"concurrency above max", tester.MaxConcurrency + 1, 3, 0.8, time.Second, 1, 1},
		{"attempts zero", 200, 0, 0.8, time.Second, 1, 1},
		{"attempts too many", 200, 11, 0.8, time.Second, 1, 1},
		{"min-success zero", 200, 3, 0, time.Second, 1, 1},
		{"min-success above one", 200, 3, 1.1, time.Second, 1, 1},
		{"speed timeout zero", 200, 3, 0.8, 0, 1, 1},
		{"download size zero", 200, 3, 0.8, time.Second, 0, 1},
		{"download size above max", 200, 3, 0.8, time.Second, tester.MaxSpeedDownloadBytes + 1, 1},
		{"upload size negative", 200, 3, 0.8, time.Second, 1, -1},
		{"upload size above max", 200, 3, 0.8, time.Second, 1, tester.MaxSpeedUploadBytes + 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateTestFlags(tc.concurrency, tc.attempts, tc.minSuccess, tc.speedTimeout, tc.downBytes, tc.upBytes); err == nil {
				t.Fatalf("expected error for case %q", tc.name)
			}
		})
	}
}
