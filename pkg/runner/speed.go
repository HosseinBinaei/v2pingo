package runner

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"v2pingo/pkg/parser"
	"v2pingo/pkg/reporter"
	"v2pingo/pkg/tester"
	"v2pingo/pkg/types"
)

// SpeedConfig tunes a post-run download/upload test over already saved healthy
// links. ResultsFile receives the raw links whose test succeeded in both
// directions; DetailsFile gets the sanitized per-link throughput report.
type SpeedConfig struct {
	DownloadURL   string
	UploadURL     string
	DownloadBytes int64
	UploadBytes   int64
	Timeout       time.Duration
	Concurrency   int
	ResultsFile   string
	DetailsFile   string
}

// SpeedSummary reports the outcome and output paths of a speed test.
type SpeedSummary struct {
	Tested        int
	Succeeded     int
	Failed        int
	DownloadBytes int64
	UploadBytes   int64
	Elapsed       time.Duration
	ResultsFile   string
	DetailsFile   string
}

// SpeedResultsFile returns the raw-success-links file for a post-run speed
// test of baseResultsFile with the given download and upload sizes.
func SpeedResultsFile(baseResultsFile string, downloadBytes, uploadBytes int64) string {
	if strings.TrimSpace(baseResultsFile) == "" {
		baseResultsFile = DefaultResultsFile()
	}
	return baseResultsFile + ".speed-" + tester.SizeSlug(downloadBytes) + "-" + tester.SizeSlug(uploadBytes) + ".md"
}

// SpeedDetailsFile returns the sanitized details report path paired with
// SpeedResultsFile.
func SpeedDetailsFile(baseResultsFile string, downloadBytes, uploadBytes int64) string {
	if strings.TrimSpace(baseResultsFile) == "" {
		baseResultsFile = DefaultResultsFile()
	}
	return baseResultsFile + ".speed-" + tester.SizeSlug(downloadBytes) + "-" + tester.SizeSlug(uploadBytes) + ".details.md"
}

// ReadResultLinks reads the non-empty raw proxy links saved in a results file.
func ReadResultLinks(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	var links []string
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			links = append(links, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return links, nil
}

// RunSpeedTests parses and deduplicates raw links, then runs a download/upload
// test over them. It is the convenience wrapper for callers reading results
// files.
func RunSpeedTests(ctx context.Context, rawLinks []string, cfg SpeedConfig, onResult func(types.SpeedResult)) (SpeedSummary, error) {
	return RunSpeedConfigs(ctx, parser.DeduplicateConfigs(rawLinks), cfg, onResult)
}

// RunSpeedConfigs measures download and upload throughput through each already
// parsed config, appends every raw link whose test succeeded in both
// directions to cfg.ResultsFile, writes a sanitized details table for all
// results, and reports partial progress if ctx is cancelled. It does not run
// health probes again.
func RunSpeedConfigs(ctx context.Context, configs []types.ProxyConfig, cfg SpeedConfig, onResult func(types.SpeedResult)) (SpeedSummary, error) {
	start := time.Now()
	if cfg.DownloadBytes <= 0 {
		cfg.DownloadBytes = tester.DefaultSpeedDownloadBytes
	}
	if cfg.UploadBytes <= 0 {
		cfg.UploadBytes = tester.DefaultSpeedUploadBytes
	}
	summary := SpeedSummary{
		DownloadBytes: cfg.DownloadBytes,
		UploadBytes:   cfg.UploadBytes,
		ResultsFile:   cfg.ResultsFile,
		DetailsFile:   cfg.DetailsFile,
	}
	if strings.TrimSpace(summary.ResultsFile) == "" {
		summary.ResultsFile = SpeedResultsFile(DefaultResultsFile(), cfg.DownloadBytes, cfg.UploadBytes)
	}
	if strings.TrimSpace(summary.DetailsFile) == "" {
		summary.DetailsFile = summary.ResultsFile + ".details.md"
	}
	if strings.TrimSpace(cfg.DownloadURL) == "" {
		return summary, fmt.Errorf("download URL is empty")
	}
	if strings.TrimSpace(cfg.UploadURL) == "" {
		return summary, fmt.Errorf("upload URL is empty")
	}
	if len(configs) == 0 {
		return summary, ctx.Err()
	}
	if dir := filepath.Dir(summary.DetailsFile); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return summary, fmt.Errorf("failed to create speed details directory: %w", err)
		}
	}
	detailFile, err := os.OpenFile(summary.DetailsFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return summary, fmt.Errorf("failed to open speed details file %s: %w", summary.DetailsFile, err)
	}
	detailWriter := bufio.NewWriter(detailFile)
	if _, err := detailWriter.WriteString(reporter.SpeedDetailHeader(cfg.DownloadURL, cfg.UploadURL, cfg.DownloadBytes, cfg.UploadBytes)); err != nil {
		_ = detailFile.Close()
		return summary, fmt.Errorf("failed to write speed details header %s: %w", summary.DetailsFile, err)
	}

	var successLinks []string
	var detailErr error
	tester.RunSpeedPool(ctx, configs, cfg.Concurrency, tester.SpeedOptions{
		DownloadURL:   cfg.DownloadURL,
		UploadURL:     cfg.UploadURL,
		DownloadBytes: cfg.DownloadBytes,
		UploadBytes:   cfg.UploadBytes,
		Timeout:       cfg.Timeout,
	}, func(res types.SpeedResult) {
		summary.Tested++
		if res.Success {
			summary.Succeeded++
			if res.Config.RawLink != "" {
				successLinks = append(successLinks, res.Config.RawLink)
			}
		} else {
			summary.Failed++
		}
		if detailErr == nil {
			if _, err := detailWriter.WriteString(reporter.SpeedDetailLine(res) + "\n"); err != nil {
				detailErr = err
			}
		}
		if onResult != nil {
			onResult(res)
		}
	})

	var errs []string
	if detailWriter != nil {
		if err := detailWriter.Flush(); err != nil {
			errs = append(errs, fmt.Sprintf("failed to flush speed details file %s: %v", summary.DetailsFile, err))
		}
	}
	if err := detailFile.Close(); err != nil {
		errs = append(errs, fmt.Sprintf("failed to close speed details file %s: %v", summary.DetailsFile, err))
	}
	if detailErr != nil {
		errs = append(errs, fmt.Sprintf("failed to write speed details file %s: %v", summary.DetailsFile, detailErr))
	}
	if len(successLinks) > 0 {
		if err := reporter.AppendLinks(summary.ResultsFile, successLinks); err != nil {
			errs = append(errs, err.Error())
		}
	} else if err := createEmptyFile(summary.ResultsFile); err != nil {
		errs = append(errs, err.Error())
	}
	summary.Elapsed = time.Since(start)

	if len(errs) > 0 {
		return summary, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	if err := ctx.Err(); err != nil {
		return summary, err
	}
	return summary, nil
}

func createEmptyFile(path string) error {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("failed to create results directory: %w", err)
		}
	}
	if err := os.WriteFile(path, nil, 0644); err != nil {
		return fmt.Errorf("failed to create results file %s: %w", path, err)
	}
	return nil
}
