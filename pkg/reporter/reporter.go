package reporter

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"v2pingo/pkg/types"
)

type Reporter struct {
	mu                   sync.Mutex
	totalConfigs         int
	verbose              bool
	testedCount          int
	successCount         int
	failCount            int
	flakyCount           int
	deadCount            int
	coreErrorCount       int
	unreachableCount     int
	lastReportedProgress int
	progressActive       bool
	successfulLinks      []string
	out                  io.Writer
}

func NewReporter(totalConfigs int, verbose bool) *Reporter {
	return &Reporter{
		totalConfigs: totalConfigs,
		verbose:      verbose,
		out:          os.Stdout,
	}
}

// IsSavable reports whether a result qualifies for the results file,
// mirroring the architecture rule: successful HTTP 2xx with a raw link.
// Flaky nodes are marked Success=false by the tester and are therefore excluded.
func IsSavable(res types.TestResult) bool {
	return res.Success && res.Is2xx() && res.Config.RawLink != ""
}

// FormatSpeed formats a bytes-per-second measurement as Mbps.
func FormatSpeed(bps float64) string {
	if bps <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.2f Mbps", bps*8/1e6)
}

// AppendLinks appends raw proxy links to the results file, creating the
// parent directory on demand. It is the incremental-write primitive behind
// batched runs: each completed batch flushes only its own healthy links.
func AppendLinks(filename string, links []string) error {
	if len(links) == 0 {
		return nil
	}
	if dir := filepath.Dir(filename); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("failed to create results directory: %w", err)
		}
	}
	f, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open results file %s: %w", filename, err)
	}
	defer f.Close()
	for _, link := range links {
		if _, err := f.WriteString(link + "\n"); err != nil {
			return fmt.Errorf("failed to append results to file %s: %w", filename, err)
		}
	}
	return nil
}

// DetailHeader returns the Markdown header for the detailed report sidecar.
// It intentionally never includes proxy share links (credentials stay only in
// the raw results file).
func DetailHeader(targetURL string) string {
	return fmt.Sprintf("# v2pingo detailed report\n\nTarget: %s\nGenerated: %s\n\n"+
		"| # | Protocol | Endpoint | Quality | 2xx/Probes | Rate | HTTP | p50 | p95 | Max | Min | TTFB | Jitter | Error |\n"+
		"|---:|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|\n",
		targetURL, time.Now().Format(time.RFC3339))
}

// SpeedDetailHeader returns the Markdown header for a post-run speed-test
// details sidecar. Like the main report it never contains proxy share links.
func SpeedDetailHeader(downloadURL, uploadURL string, downloadBytes, uploadBytes int64) string {
	return fmt.Sprintf("# v2pingo speed test report\n\nDownload URL: %s\nDownload payload: %d bytes\nUpload URL: %s\nUpload payload: %d bytes\nGenerated: %s\n\n"+
		"| # | Protocol | Endpoint | Result | Down bytes | Down speed | Down time | Up bytes | Up speed | Up time | Error |\n"+
		"|---:|---|---|---|---:|---:|---:|---:|---:|---:|---|\n",
		cleanHeaderURL(downloadURL), downloadBytes, cleanHeaderURL(uploadURL), uploadBytes, time.Now().Format(time.RFC3339))
}

// SpeedDetailLine renders one sanitized Markdown table row for a speed-test
// result: protocol and endpoint only, never the raw share link or credentials.
func SpeedDetailLine(res types.SpeedResult) string {
	result := "failed"
	switch {
	case res.Success:
		result = "ok"
	case res.DownloadSuccess || res.UploadSuccess:
		result = "partial"
	}
	var errs []string
	if res.DownloadError != "" {
		errs = append(errs, "download: "+res.DownloadError)
	}
	if res.UploadError != "" {
		errs = append(errs, "upload: "+res.UploadError)
	}
	errText := "-"
	if len(errs) > 0 {
		errText = tableCell(strings.Join(errs, "; "))
	}
	return fmt.Sprintf("| %d | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |",
		res.Config.Index,
		tableCell(res.Config.Protocol),
		tableCell(res.Config.Target()),
		result,
		formatBytesCell(res.DownloadBytes),
		FormatSpeed(res.DownloadSpeedBps),
		formatDetailDuration(res.DownloadDuration),
		formatBytesCell(res.UploadBytes),
		FormatSpeed(res.UploadSpeedBps),
		formatDetailDuration(res.UploadDuration),
		errText,
	)
}

func formatBytesCell(n int64) string {
	if n <= 0 {
		return "-"
	}
	return fmt.Sprintf("%d", n)
}

func cleanHeaderURL(value string) string {
	value = strings.ReplaceAll(value, "\r", " ")
	return strings.ReplaceAll(value, "\n", " ")
}

// DetailLine renders one sanitized Markdown table row for the detailed report.
func DetailLine(res types.TestResult) string {
	quality := res.Quality
	if quality == "" {
		if res.Success {
			quality = types.QualityHealthy
		} else {
			quality = types.QualityDead
		}
	}
	probes := "-"
	rate := "-"
	if res.Attempts > 0 {
		probes = fmt.Sprintf("%d/%d", res.Successes, res.Attempts)
		rate = fmt.Sprintf("%.0f%%", res.SuccessRate*100)
	}
	status := "-"
	if res.StatusCode != 0 {
		status = fmt.Sprintf("%d", res.StatusCode)
	}
	p50 := formatDetailDuration(res.P50Latency)
	if p50 == "-" && res.Latency > 0 {
		p50 = formatDetailDuration(res.Latency)
	}
	p95 := formatDetailDuration(res.P95Latency)
	maxLatency := formatDetailDuration(res.MaxLatency)
	minLatency := formatDetailDuration(res.MinLatency)
	ttfb := formatDetailDuration(res.TTFB)
	jitter := formatDetailDuration(res.Jitter)

	errText := ""
	if res.Error != nil {
		errText = res.Error.Error()
	}
	if errText == "" {
		errText = "-"
	}

	return fmt.Sprintf("| %d | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |",
		res.Config.Index,
		tableCell(res.Config.Protocol),
		tableCell(res.Config.Target()),
		tableCell(quality),
		probes,
		rate,
		status,
		p50,
		p95,
		maxLatency,
		minLatency,
		ttfb,
		jitter,
		tableCell(errText),
	)
}

func tableCell(value string) string {
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	value = strings.ReplaceAll(value, "|", "\\|")
	return value
}

func formatDetailDuration(d time.Duration) string {
	if d <= 0 {
		return "-"
	}
	return d.Round(time.Millisecond).String()
}

func formatProbeMetrics(res types.TestResult) string {
	if res.Attempts <= 1 {
		return ""
	}
	return fmt.Sprintf(" [%d/%d probes (%.0f%%), p95 %v, jitter %v]",
		res.Successes, res.Attempts, res.SuccessRate*100,
		res.P95Latency.Round(time.Millisecond), res.Jitter.Round(time.Millisecond))
}

func (r *Reporter) clearProgressLine() {
	if r.progressActive && r.out != nil {
		fmt.Fprint(r.out, "\r\033[K")
		r.progressActive = false
	}
}

func (r *Reporter) Record(res types.TestResult) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.testedCount++
	if res.Success {
		r.successCount++
		if IsSavable(res) {
			r.successfulLinks = append(r.successfulLinks, res.Config.RawLink)
		}
		if r.out != nil {
			r.clearProgressLine()
			fmt.Fprintf(r.out, "[✓ SUCCESS] [#%d] [%s] %s - %v (HTTP %d)%s\n",
				res.Config.Index,
				res.Config.Protocol,
				res.Config.Target(),
				res.Latency,
				res.StatusCode,
				formatProbeMetrics(res),
			)
		}
	} else {
		r.failCount++
		switch res.Quality {
		case types.QualityFlaky:
			r.flakyCount++
		case types.QualityCoreError:
			r.coreErrorCount++
		case types.QualityUnreachable:
			r.unreachableCount++
		default:
			if res.CoreError {
				r.coreErrorCount++
			} else {
				r.deadCount++
			}
		}
		if r.out != nil && (r.verbose || res.Quality == types.QualityFlaky) {
			errReason := "unknown"
			if res.Error != nil {
				errReason = res.Error.Error()
			}
			r.clearProgressLine()
			if res.Quality == types.QualityFlaky {
				fmt.Fprintf(r.out, "[~ FLAKY] [#%d] [%s] %s - %s\n",
					res.Config.Index,
					res.Config.Protocol,
					res.Config.Target(),
					errReason,
				)
			} else {
				fmt.Fprintf(r.out, "[✗ FAILED] [#%d] [%s] %s - %s\n",
					res.Config.Index,
					res.Config.Protocol,
					res.Config.Target(),
					errReason,
				)
			}
		}
	}

	if r.out != nil && (r.testedCount%100 == 0 || r.testedCount == r.totalConfigs) {
		r.printProgress()
	}
}

func (r *Reporter) printProgress() {
	if r.lastReportedProgress == r.testedCount && r.progressActive {
		return
	}
	r.lastReportedProgress = r.testedCount
	var pct float64
	if r.totalConfigs > 0 {
		pct = (float64(r.testedCount) / float64(r.totalConfigs)) * 100.0
	}
	fmt.Fprintf(r.out, "\rProgress: %.1f%% (%d/%d tested)", pct, r.testedCount, r.totalConfigs)
	r.progressActive = true
}

func (r *Reporter) SaveResults() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := r.out
	if out == nil {
		out = os.Stdout
	}

	r.clearProgressLine()

	// Ensure results directory exists
	resultsDir := "results"
	if err := os.MkdirAll(resultsDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create results directory: %w", err)
	}

	timestamp := time.Now().Format("20060102_150405")
	filename := filepath.Join(resultsDir, fmt.Sprintf("results_%s.md", timestamp))

	var sb strings.Builder
	for _, link := range r.successfulLinks {
		sb.WriteString(link)
		sb.WriteString("\n")
	}

	err := os.WriteFile(filename, []byte(sb.String()), 0644)
	if err != nil {
		return "", fmt.Errorf("failed to save results to file %s: %w", filename, err)
	}

	fmt.Fprintf(out, "Saved %d HTTP 2xx configuration(s) to %s\n", len(r.successfulLinks), filename)
	return filename, nil
}

func (r *Reporter) PrintSummary(duration time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := r.out
	if out == nil {
		out = os.Stdout
	}

	if r.testedCount != r.lastReportedProgress && r.testedCount > 0 {
		r.printProgress()
	}
	if r.progressActive {
		fmt.Fprintln(out)
		r.progressActive = false
	}

	// Format duration cleanly
	durStr := formatDuration(duration)

	fmt.Fprintln(out, "==================================================")
	fmt.Fprintln(out, "TEST SUMMARY")
	fmt.Fprintln(out, "==================================================")
	fmt.Fprintf(out, "Total configs: %d\n", r.totalConfigs)
	fmt.Fprintf(out, "Tested:        %d\n", r.testedCount)
	fmt.Fprintf(out, "Success:       %d\n", r.successCount)
	fmt.Fprintf(out, "Failed:        %d\n", r.failCount)
	fmt.Fprintf(out, "Duration:      %s\n", durStr)
	fmt.Fprintln(out, "==================================================")
	fmt.Fprintln(out, "Quality breakdown:")
	fmt.Fprintf(out, "  Healthy:       %d\n", r.successCount)
	fmt.Fprintf(out, "  Flaky:         %d\n", r.flakyCount)
	fmt.Fprintf(out, "  Dead:          %d\n", r.deadCount)
	fmt.Fprintf(out, "  Core errors:   %d\n", r.coreErrorCount)
	fmt.Fprintf(out, "  Unreachable:   %d\n", r.unreachableCount)
	fmt.Fprintf(out, "  Saved links:   %d\n", len(r.successfulLinks))
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60

	if h > 0 {
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
}
