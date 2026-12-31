package tester

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"v2pingo/pkg/types"
)

const (
	// DefaultSpeedTimeout is the timeout for each speed measurement.
	DefaultSpeedTimeout = 8 * time.Second
	// DefaultSpeedDownloadBytes is the maximum download size measured per node.
	DefaultSpeedDownloadBytes int64 = 1 << 20
	// DefaultSpeedUploadBytes is the upload payload size per node.
	DefaultSpeedUploadBytes int64 = 256 << 10
	// MaxSpeedDownloadBytes bounds a speed-test download payload.
	MaxSpeedDownloadBytes int64 = 64 << 20
	// MaxSpeedUploadBytes bounds a speed-test upload payload.
	MaxSpeedUploadBytes int64 = 16 << 20
)

// SpeedOptions controls one post-run download/upload throughput test against
// a proxy config. Zero sizes and timeout fall back to the package defaults.
type SpeedOptions struct {
	DownloadURL   string
	UploadURL     string
	DownloadBytes int64
	UploadBytes   int64
	Timeout       time.Duration
}

func (o SpeedOptions) normalized() SpeedOptions {
	if o.DownloadBytes <= 0 {
		o.DownloadBytes = DefaultSpeedDownloadBytes
	}
	if o.DownloadBytes > MaxSpeedDownloadBytes {
		o.DownloadBytes = MaxSpeedDownloadBytes
	}
	if o.UploadBytes <= 0 {
		o.UploadBytes = DefaultSpeedUploadBytes
	}
	if o.UploadBytes > MaxSpeedUploadBytes {
		o.UploadBytes = MaxSpeedUploadBytes
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultSpeedTimeout
	}
	return o
}

// ValidateDownloadBytes rejects a download payload outside the supported
// range before any test starts.
func ValidateDownloadBytes(n int64) error {
	if n <= 0 {
		return fmt.Errorf("download size must be positive")
	}
	if n > MaxSpeedDownloadBytes {
		return fmt.Errorf("download size must be at most %s", FormatByteSize(MaxSpeedDownloadBytes))
	}
	return nil
}

// ValidateUploadBytes rejects an upload payload outside the supported range.
func ValidateUploadBytes(n int64) error {
	if n <= 0 {
		return fmt.Errorf("upload size must be positive")
	}
	if n > MaxSpeedUploadBytes {
		return fmt.Errorf("upload size must be at most %s", FormatByteSize(MaxSpeedUploadBytes))
	}
	return nil
}

// ParseByteSize parses a positive byte count with an optional B/KB/MB suffix
// (powers of 1024; Ki/KiB/MiB aliases accepted too).
func ParseByteSize(input string) (int64, error) {
	s := strings.ToUpper(strings.TrimSpace(input))
	if s == "" {
		return 0, fmt.Errorf("size is empty")
	}
	units := []struct {
		suffix string
		mult   int64
	}{
		{"KIB", 1 << 10},
		{"MIB", 1 << 20},
		{"KB", 1 << 10},
		{"MB", 1 << 20},
		{"K", 1 << 10},
		{"M", 1 << 20},
		{"B", 1},
	}
	mult := int64(1)
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, u.suffix))
			mult = u.mult
			break
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid size %q", input)
	}
	if n > math.MaxInt64/mult {
		return 0, fmt.Errorf("size %q is too large", input)
	}
	return n * mult, nil
}

// FormatByteSize renders a byte count in the compact KB/MB form used by
// prompts and labels.
func FormatByteSize(n int64) string {
	switch {
	case n > 0 && n%(1<<20) == 0:
		return fmt.Sprintf("%dMB", n>>20)
	case n > 0 && n%(1<<10) == 0:
		return fmt.Sprintf("%dKB", n>>10)
	default:
		return fmt.Sprintf("%dB", n)
	}
}

// SizeSlug returns the filesystem-safe suffix for a payload size.
func SizeSlug(n int64) string {
	switch {
	case n > 0 && n%(1<<20) == 0:
		return fmt.Sprintf("%dm", n>>20)
	case n > 0 && n%(1<<10) == 0:
		return fmt.Sprintf("%dk", n>>10)
	default:
		return fmt.Sprintf("%db", n)
	}
}

// ResolveSpeedURLs resolves the download and upload destinations. Explicit
// overrides win; otherwise only Cloudflare targets auto-select the Cloudflare
// speed endpoints (the download URL carries the requested payload size).
func ResolveSpeedURLs(targetURL, explicitDownloadURL, explicitUploadURL string, downloadBytes int64) (downloadURL, uploadURL string) {
	downloadURL = strings.TrimSpace(explicitDownloadURL)
	uploadURL = strings.TrimSpace(explicitUploadURL)
	if downloadURL == "" || uploadURL == "" {
		autoDown, autoUp := autoSpeedURLs(targetURL, downloadBytes)
		if downloadURL == "" {
			downloadURL = autoDown
		}
		if uploadURL == "" {
			uploadURL = autoUp
		}
	}
	return downloadURL, uploadURL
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

// TestSpeed builds one in-process sing-box instance for cfg and measures
// download then upload throughput through it. A failure in one direction does
// not prevent measuring the other; Success requires both directions.
func TestSpeed(parent context.Context, cfg types.ProxyConfig, rawOpts SpeedOptions) types.SpeedResult {
	opts := rawOpts.normalized()
	res := types.SpeedResult{Config: cfg}

	downloadURL := strings.TrimSpace(opts.DownloadURL)
	uploadURL := strings.TrimSpace(opts.UploadURL)
	if downloadURL == "" {
		res.DownloadError = "download URL is empty"
	}
	if uploadURL == "" {
		res.UploadError = "upload URL is empty"
	}
	if downloadURL == "" && uploadURL == "" {
		return res
	}

	client, cleanup, err := newProxyHTTPClient(parent, cfg, opts.Timeout)
	if err != nil {
		if downloadURL != "" {
			res.DownloadError = err.Error()
		}
		if uploadURL != "" {
			res.UploadError = err.Error()
		}
		return res
	}
	defer cleanup()

	if downloadURL != "" {
		start := time.Now()
		bps, n, err := measureDownload(parent, client, downloadURL, opts.DownloadBytes, opts.Timeout)
		res.DownloadDuration = time.Since(start)
		res.DownloadSpeedBps = bps
		res.DownloadBytes = n
		switch {
		case err != nil:
			res.DownloadError = err.Error()
		case bps <= 0:
			res.DownloadError = "download speed is zero"
		default:
			res.DownloadSuccess = true
		}
	}
	if uploadURL != "" {
		start := time.Now()
		bps, n, err := measureUpload(parent, client, uploadURL, opts.UploadBytes, opts.Timeout)
		res.UploadDuration = time.Since(start)
		res.UploadSpeedBps = bps
		res.UploadBytes = n
		switch {
		case err != nil:
			res.UploadError = err.Error()
		case bps <= 0:
			res.UploadError = "upload speed is zero"
		default:
			res.UploadSuccess = true
		}
	}
	res.Success = res.DownloadSuccess && res.UploadSuccess
	return res
}

// RunSpeedPool runs configs through a bounded worker pool, calling TestSpeed
// for each and delivering results sequentially to onResult. Queued configs
// stop when ctx is cancelled; in-flight measurements return their result and
// are still delivered so callers can save a complete partial report.
func RunSpeedPool(ctx context.Context, configs []types.ProxyConfig, concurrency int, rawOpts SpeedOptions, onResult func(types.SpeedResult)) {
	if len(configs) == 0 {
		return
	}
	opts := rawOpts.normalized()
	if concurrency <= 0 || concurrency > MaxConcurrency {
		concurrency = MaxConcurrency
	}
	workerCount := concurrency
	if workerCount > len(configs) {
		workerCount = len(configs)
	}

	jobs := make(chan types.ProxyConfig)
	results := make(chan types.SpeedResult, workerCount)

	var wg sync.WaitGroup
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
					results <- TestSpeed(ctx, cfg, opts)
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, cfg := range configs {
			select {
			case <-ctx.Done():
				return
			case jobs <- cfg:
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	for res := range results {
		if onResult != nil {
			onResult(res)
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
