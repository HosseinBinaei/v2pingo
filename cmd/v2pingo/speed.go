package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"v2pingo/pkg/reporter"
	"v2pingo/pkg/runner"
	"v2pingo/pkg/tester"
	"v2pingo/pkg/types"
)

const speedTestOfferPrompt = "Run a download/upload speed test on the saved healthy links? [y/N]: "

const downloadSizePrompt = "Download size [%s]: "
const uploadSizePrompt = "Upload size [%s]: "

// promptSpeedTest offers the optional post-run download/upload test after the
// paste decision has been handled. Answering no/EOF keeps the run unchanged; a
// yes asks for both payload sizes, validates them, resolves the destinations
// under the speed URL policy, and tests both directions through every healthy
// link saved in resultsFile without repeating health probes. Invalid size
// input is re-prompted; EOF aborts cleanly.
func promptSpeedTest(ctx context.Context, reader *bufio.Reader, resultsFile, targetURL, explicitDownURL, explicitUpURL string, defaultDown, defaultUp int64, speedTimeout time.Duration, workers int, pasteEnabled bool, pasteEndpoint string) {
	links, err := runner.ReadResultLinks(resultsFile)
	if err != nil || len(links) == 0 {
		return
	}
	if !askYesNo(reader, speedTestOfferPrompt) {
		fmt.Println("Skipped speed test.")
		return
	}
	downBytes, ok := askByteSize(reader, downloadSizePrompt, defaultDown, tester.ValidateDownloadBytes)
	if !ok {
		fmt.Println("Skipped speed test.")
		return
	}
	upBytes, ok := askByteSize(reader, uploadSizePrompt, defaultUp, tester.ValidateUploadBytes)
	if !ok {
		fmt.Println("Skipped speed test.")
		return
	}
	downURL, upURL := tester.ResolveSpeedURLs(targetURL, explicitDownURL, explicitUpURL, downBytes)
	if downURL == "" || upURL == "" {
		var missing []string
		var flags []string
		if downURL == "" {
			missing = append(missing, "download URL")
			flags = append(flags, "-speed-down-url")
		}
		if upURL == "" {
			missing = append(missing, "upload URL")
			flags = append(flags, "-speed-up-url")
		}
		fmt.Printf("Speed test unavailable for target %s: no %s (set %s for non-Cloudflare targets).\n",
			targetURL, strings.Join(missing, " or "), strings.Join(flags, " / "))
		return
	}
	runCLISpeedTest(ctx, links, resultsFile, downURL, upURL, downBytes, upBytes, speedTimeout, workers, reader, pasteEnabled, pasteEndpoint)
}

// askByteSize prints prompt with the default size and reads one free-form
// size (bytes, KB/KiB, MB/MiB). Invalid answers re-prompt; EOF with no usable
// answer returns ok=false.
func askByteSize(reader *bufio.Reader, promptFormat string, defaultBytes int64, validate func(int64) error) (int64, bool) {
	prompt := fmt.Sprintf(promptFormat, tester.FormatByteSize(defaultBytes))
	for {
		fmt.Print(prompt)
		line, err := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if err != nil && trimmed == "" {
			fmt.Println()
			return 0, false
		}
		n := defaultBytes
		if trimmed != "" {
			parsed, parseErr := tester.ParseByteSize(trimmed)
			if parseErr != nil {
				fmt.Printf("Invalid size: %v.\n", parseErr)
				if err != nil {
					fmt.Println()
					return 0, false
				}
				continue
			}
			n = parsed
		}
		if validateErr := validate(n); validateErr != nil {
			fmt.Printf("Invalid size: %v.\n", validateErr)
			if err != nil {
				fmt.Println()
				return 0, false
			}
			continue
		}
		return n, true
	}
}

// runCLISpeedTest executes the download/upload test across links, printing
// sanitized live rows plus a final summary and output paths.
func runCLISpeedTest(ctx context.Context, links []string, baseResultsFile, downURL, upURL string, downBytes, upBytes int64, speedTimeout time.Duration, workers int, reader *bufio.Reader, pasteEnabled bool, pasteEndpoint string) {
	resultsFile := runner.SpeedResultsFile(baseResultsFile, downBytes, upBytes)
	detailsFile := runner.SpeedDetailsFile(baseResultsFile, downBytes, upBytes)
	fmt.Printf("Running speed test (down %s, up %s) on %d saved link(s) via %s and %s...\n",
		tester.FormatByteSize(downBytes), tester.FormatByteSize(upBytes), len(links), downURL, upURL)
	summary, err := runner.RunSpeedTests(ctx, links, runner.SpeedConfig{
		DownloadURL:   downURL,
		UploadURL:     upURL,
		DownloadBytes: downBytes,
		UploadBytes:   upBytes,
		Timeout:       speedTimeout,
		Concurrency:   workers,
		ResultsFile:   resultsFile,
		DetailsFile:   detailsFile,
	}, func(res types.SpeedResult) {
		if res.Success {
			fmt.Printf("[✓ SPEED] [%s] %s - ↓ %s (%d B), ↑ %s (%d B)\n",
				res.Config.Protocol,
				res.Config.Target(),
				reporter.FormatSpeed(res.DownloadSpeedBps),
				res.DownloadBytes,
				reporter.FormatSpeed(res.UploadSpeedBps),
				res.UploadBytes,
			)
			return
		}
		var parts []string
		if res.DownloadSuccess {
			parts = append(parts, fmt.Sprintf("download %s", reporter.FormatSpeed(res.DownloadSpeedBps)))
		} else {
			reason := res.DownloadError
			if reason == "" {
				reason = "failed"
			}
			parts = append(parts, "download: "+reason)
		}
		if res.UploadSuccess {
			parts = append(parts, fmt.Sprintf("upload %s", reporter.FormatSpeed(res.UploadSpeedBps)))
		} else {
			reason := res.UploadError
			if reason == "" {
				reason = "failed"
			}
			parts = append(parts, "upload: "+reason)
		}
		fmt.Printf("[✗ SPEED] [%s] %s - %s\n", res.Config.Protocol, res.Config.Target(), strings.Join(parts, "; "))
	})
	switch {
	case errors.Is(err, context.Canceled):
		fmt.Printf("Speed test stopped: %d/%d succeeded; partial results saved.\n", summary.Succeeded, summary.Tested)
	case err != nil:
		fmt.Fprintf(os.Stderr, "Speed test error: %v\n", err)
	default:
		fmt.Printf("Speed test complete: %d/%d succeeded, %d failed (down %s, up %s, %s).\n",
			summary.Succeeded, summary.Tested, summary.Failed,
			tester.FormatByteSize(summary.DownloadBytes), tester.FormatByteSize(summary.UploadBytes),
			summary.Elapsed.Round(time.Millisecond))
	}
	if summary.ResultsFile != "" {
		fmt.Printf("Speed results: %s\n", summary.ResultsFile)
	}
	if summary.DetailsFile != "" {
		fmt.Printf("Speed details: %s\n", summary.DetailsFile)
	}
	// After the speed test finishes, offer the same optional paste upload for
	// its results file as the main run does for its saved results.
	if pasteEnabled && summary.ResultsFile != "" && summary.Succeeded > 0 {
		promptPasteFile(reader, summary.ResultsFile, pasteEndpoint)
	}
}
