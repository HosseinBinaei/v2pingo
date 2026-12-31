package runner_test

import (
	"bufio"
	"context"
	"errors"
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

	"v2pingo/pkg/runner"
	"v2pingo/pkg/types"
)

// Batching: raw links must be processed in 5k-style partitions with only one
// batch in RAM at a time, successes appended incrementally after each batch.
func TestRunBatches_PartitionsAndAppends(t *testing.T) {
	dir := t.TempDir()
	resultsFile := filepath.Join(dir, "results.md")
	checkpointFile := filepath.Join(dir, "checkpoint.txt")

	// Parseable but unroutable (TEST-NET-1): phase-1 TCP precheck fails fast,
	// so no box is built and the test needs no network.
	rawLinks := []string{
		"vless://12345678-1234-1234-1234-123456789012@192.0.2.1:443?security=none#n1",
		"vless://12345678-1234-1234-1234-123456789012@192.0.2.1:443?security=none#n1",
		"vless://12345678-1234-1234-1234-123456789012@192.0.2.2:443?security=none#n2",
		"vless://12345678-1234-1234-1234-123456789012@192.0.2.3:443?security=none#n3",
		"vless://12345678-1234-1234-1234-123456789012@192.0.2.4:443?security=none#n4",
	}

	var got int
	err := runner.RunBatches(context.Background(), rawLinks, runner.BatchConfig{
		TargetURL:      "http://127.0.0.1:9/",
		Concurrency:    2,
		Timeout:        3 * time.Second,
		BatchSize:      2,
		ResultsFile:    resultsFile,
		CheckpointFile: checkpointFile,
	}, func(res types.TestResult) {
		got++
	})
	if err != nil {
		t.Fatalf("RunBatches returned error: %v", err)
	}
	// 5 raw links, 1 duplicate -> 4 unique configs tested in 2+2+1 batches.
	if got != 4 {
		t.Fatalf("expected 4 results (deduped), got %d", got)
	}
	data, err := os.ReadFile(checkpointFile)
	if err != nil {
		t.Fatalf("expected checkpoint file: %v", err)
	}
	if strings.TrimSpace(string(data)) != "3" {
		t.Fatalf("expected checkpoint=3 completed batches, got %q", string(data))
	}
	details, err := os.ReadFile(resultsFile + ".details.md")
	if err != nil {
		t.Fatalf("expected details sidecar: %v", err)
	}
	detailsText := string(details)
	if !strings.Contains(detailsText, "| # | Protocol |") || !strings.Contains(detailsText, "192.0.2.1:443") {
		t.Fatalf("details sidecar missing header or rows: %q", detailsText)
	}
	if strings.Contains(detailsText, "12345678-1234-1234-1234-123456789012") {
		t.Fatalf("details sidecar must not contain credentials/share links")
	}
}

// startTestSOCKS5 starts a minimal no-auth SOCKS5 proxy that forwards CONNECT
// requests, so batch tests can exercise successful runs without the network.
func startTestSOCKS5(t *testing.T) string {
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
			go serveTestSOCKS5(conn)
		}
	}()
	return ln.Addr().String()
}

func serveTestSOCKS5(c net.Conn) {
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

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// Cancelling a batch mid-flight must not mark it as completed: healthy links
// found before the cancel are kept (a resumed run deduplicates them), but the
// batch's details rows and checkpoint wait for a run that finishes it.
func TestRunBatches_CancelledBatchIsNotMarkedComplete(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	rawLinks := []string{
		"socks5://" + startTestSOCKS5(t) + "#a",
		"socks5://" + startTestSOCKS5(t) + "#b",
	}
	dir := t.TempDir()
	resultsFile := filepath.Join(dir, "results.md")
	checkpointFile := filepath.Join(dir, "results.md.checkpoint")
	cfg := runner.BatchConfig{
		TargetURL:      target.URL,
		Concurrency:    1,
		Timeout:        5 * time.Second,
		Attempts:       1,
		BatchSize:      2,
		ResultsFile:    resultsFile,
		CheckpointFile: checkpointFile,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got int
	err := runner.RunBatches(ctx, rawLinks, cfg, func(res types.TestResult) {
		got++
		if got == 1 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from a cancelled run, got %v", err)
	}
	if data, statErr := os.ReadFile(checkpointFile); statErr == nil && strings.TrimSpace(string(data)) != "" {
		t.Fatalf("cancelled batch must not advance the checkpoint, got %q", string(data))
	}
	if details, statErr := os.ReadFile(resultsFile + ".details.md"); statErr == nil && strings.Contains(string(details), "| 1 | socks |") {
		t.Fatalf("cancelled batch must not be written to the details report:\n%s", string(details))
	}
	first, readErr := os.ReadFile(resultsFile)
	if readErr != nil {
		t.Fatalf("expected the healthy link found before the cancel to be saved: %v", readErr)
	}
	if lines := nonEmptyLines(string(first)); len(lines) == 0 || lines[0] != rawLinks[0] {
		t.Fatalf("cancelled batch must keep the healthy links found before the cancel, got %q", string(first))
	}

	// Resuming with a fresh context re-tests the whole batch: both healthy links
	// end up in the results file exactly once and the batch is checkpointed.
	if err := runner.RunBatches(context.Background(), rawLinks, cfg, nil); err != nil {
		t.Fatalf("resume run failed: %v", err)
	}
	if data, statErr := os.ReadFile(checkpointFile); statErr != nil || strings.TrimSpace(string(data)) != "1" {
		t.Fatalf("checkpoint after resume = %q (err %v), want \"1\"", string(data), statErr)
	}
	finalLinks, err := os.ReadFile(resultsFile)
	if err != nil {
		t.Fatalf("failed to read resumed results file: %v", err)
	}
	lines := nonEmptyLines(string(finalLinks))
	if len(lines) != 2 || lines[0] != rawLinks[0] || lines[1] != rawLinks[1] {
		t.Fatalf("resumed results file = %q, want each healthy link exactly once", string(finalLinks))
	}
	details, err := os.ReadFile(resultsFile + ".details.md")
	if err != nil {
		t.Fatalf("failed to read details after resume: %v", err)
	}
	detailsText := string(details)
	if strings.Count(detailsText, "| 1 | socks |") != 1 || strings.Count(detailsText, "| 2 | socks |") != 1 {
		t.Fatalf("details report must hold one row per config after resume:\n%s", detailsText)
	}
}

// Resume: a second run with the same checkpoint must skip completed batches
// and must not duplicate appended results.
func TestRunBatches_ResumeSkipsCompleted(t *testing.T) {
	dir := t.TempDir()
	resultsFile := filepath.Join(dir, "results.md")
	checkpointFile := filepath.Join(dir, "checkpoint.txt")

	rawLinks := []string{
		"vless://12345678-1234-1234-1234-123456789012@192.0.2.1:443?security=none#n1",
		"vless://12345678-1234-1234-1234-123456789012@192.0.2.2:443?security=none#n2",
	}

	cfg := runner.BatchConfig{
		TargetURL:      "http://127.0.0.1:9/",
		Concurrency:    2,
		Timeout:        3 * time.Second,
		BatchSize:      2,
		ResultsFile:    resultsFile,
		CheckpointFile: checkpointFile,
	}
	var first int
	if err := runner.RunBatches(context.Background(), rawLinks, cfg, func(res types.TestResult) { first++ }); err != nil {
		t.Fatalf("first run: %v", err)
	}
	var second int
	if err := runner.RunBatches(context.Background(), rawLinks, cfg, func(res types.TestResult) { second++ }); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if second != 0 {
		t.Fatalf("expected resumed run to test 0 configs, got %d", second)
	}
}
