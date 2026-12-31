package runner

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"v2pingo/pkg/parser"
	"v2pingo/pkg/reporter"
	"v2pingo/pkg/tester"
	"v2pingo/pkg/types"
)

// DefaultBatchSize bounds how many proxy configs are ever materialized in RAM
// at once. Raw subscription strings stay sliced in windows; only one batch of
// parsed ProxyConfig values exists at a time.
const DefaultBatchSize = 5000

// BatchConfig tunes a batched run. ResultsFile receives healthy links batch by
// batch (append mode); DetailsFile receives the sanitized metrics report;
// CheckpointFile stores the completed-batch count so an interrupted run resumes
// where it left off instead of starting over.
type BatchConfig struct {
	TargetURL      string
	Concurrency    int
	Timeout        time.Duration
	Attempts       int
	MinSuccessRate float64

	BatchSize      int
	ResultsFile    string
	DetailsFile    string
	CheckpointFile string

	// OnProbe, when set, receives every finished health probe (live progress)
	// forwarded from the tester.
	OnProbe func(tester.ProbeEvent)
}

// DefaultResultsFile mirrors the reporter naming scheme for batched runs.
func DefaultResultsFile() string {
	return filepath.Join("results", fmt.Sprintf("results_%s.md", time.Now().Format("20060102_150405")))
}

func normalizeBatchSize(n int) int {
	if n <= 0 {
		return DefaultBatchSize
	}
	return n
}

func loadCheckpoint(path string) int {
	if path == "" {
		return 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// loadSavedLinks returns the raw links already present in the results file so a
// resumed run never appends the same link twice. A missing file is an empty set.
func loadSavedLinks(path string) (map[string]bool, error) {
	saved := make(map[string]bool)
	if path == "" {
		return saved, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return saved, nil
		}
		return nil, fmt.Errorf("failed to open results file %s: %w", path, err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			saved[line] = true
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read results file %s: %w", path, err)
	}
	return saved, nil
}

func saveCheckpoint(path string, completed int) error {
	if path == "" {
		return nil
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(strconv.Itoa(completed)), 0644)
}

func openDetailsFile(path, targetURL string) (*os.File, *bufio.Writer, error) {
	if path == "" {
		return nil, nil, nil
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, nil, fmt.Errorf("failed to create details directory: %w", err)
		}
	}
	needsHeader := true
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		needsHeader = false
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open details file %s: %w", path, err)
	}
	w := bufio.NewWriter(f)
	if needsHeader {
		if _, err := w.WriteString(reporter.DetailHeader(targetURL)); err != nil {
			_ = f.Close()
			return nil, nil, fmt.Errorf("failed to write details header %s: %w", path, err)
		}
	}
	return f, w, nil
}

// RunBatches processes rawLinks in fixed-size partitions: parse at most one
// batch of configs into RAM, test it with the two-phase pool (cheap TCP
// precheck inside tester.RunPoolWithOptions, then end-to-end HTTP probes),
// append that batch's healthy links to ResultsFile, stream sanitized metrics
// to DetailsFile, record the checkpoint, and move to the next batch. A rerun
// with the same CheckpointFile skips already completed batches without
// duplicating appended results.
func RunBatches(ctx context.Context, rawLinks []string, cfg BatchConfig, onResult func(types.TestResult)) error {
	batchSize := normalizeBatchSize(cfg.BatchSize)
	resultsFile := cfg.ResultsFile
	if resultsFile == "" {
		resultsFile = DefaultResultsFile()
	}
	detailsFile := cfg.DetailsFile
	if detailsFile == "" {
		detailsFile = resultsFile + ".details.md"
	}

	totalBatches := (len(rawLinks) + batchSize - 1) / batchSize
	completed := loadCheckpoint(cfg.CheckpointFile)
	if completed >= totalBatches {
		return nil
	}

	// Links already in the results file (from a cancelled batch or an earlier
	// run) are never appended a second time when a batch is re-tested.
	savedLinks, err := loadSavedLinks(resultsFile)
	if err != nil {
		return err
	}

	testOpts := tester.TestOptions{
		TargetURL:      cfg.TargetURL,
		Timeout:        cfg.Timeout,
		Attempts:       cfg.Attempts,
		MinSuccessRate: cfg.MinSuccessRate,
	}

	seen := make(map[string]bool)
	nextIndex := 1

	// Replay dedupe state for skipped batches without materializing them,
	// so global duplicate suppression and indices stay consistent on resume.
	for b := 0; b < completed; b++ {
		end := (b + 1) * batchSize
		if end > len(rawLinks) {
			end = len(rawLinks)
		}
		_, nextIndex = parser.DeduplicateAppend(rawLinks[b*batchSize:end], seen, nextIndex)
	}

	for b := completed; b < totalBatches; b++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := (b + 1) * batchSize
		if end > len(rawLinks) {
			end = len(rawLinks)
		}
		configs, next := parser.DeduplicateAppend(rawLinks[b*batchSize:end], seen, nextIndex)
		nextIndex = next

		if len(configs) > 0 {
			var batchLinks []string
			detailFile, detailWriter, err := openDetailsFile(detailsFile, cfg.TargetURL)
			if err != nil {
				return err
			}
			var detailErr error
			// Details rows keep config order regardless of concurrent completion.
			batchResults := make(map[int]types.TestResult, len(configs))
			batchOrder := make([]int, 0, len(configs))
			batchOpts := testOpts
			batchOpts.OnProbe = cfg.OnProbe
			tester.RunPoolWithOptions(ctx, configs, cfg.Concurrency, batchOpts, func(res types.TestResult) {
				if reporter.IsSavable(res) && !savedLinks[res.Config.RawLink] {
					savedLinks[res.Config.RawLink] = true
					batchLinks = append(batchLinks, res.Config.RawLink)
				}
				if _, seen := batchResults[res.Config.Index]; !seen {
					batchOrder = append(batchOrder, res.Config.Index)
				}
				batchResults[res.Config.Index] = res
				if onResult != nil {
					onResult(res)
				}
			})
			configs = nil
			// A cancelled batch is incomplete: its healthy links found so far are
			// still saved (a resumed run deduplicates them), but its details rows
			// and checkpoint wait for a run that completes the batch.
			cancelled := ctx.Err() != nil
			if detailWriter != nil && !cancelled && detailErr == nil {
				for _, idx := range batchOrder {
					if _, err := detailWriter.WriteString(reporter.DetailLine(batchResults[idx]) + "\n"); err != nil {
						detailErr = err
						break
					}
				}
			}
			if detailWriter != nil {
				if cancelled {
					// Nothing buffered for this batch may reach the details file.
					_ = detailFile.Close()
				} else {
					if err := detailWriter.Flush(); err != nil && detailErr == nil {
						detailErr = err
					}
					if err := detailFile.Close(); err != nil && detailErr == nil {
						detailErr = err
					}
				}
			}
			if !cancelled && detailErr != nil {
				return fmt.Errorf("failed to write details file %s: %w", detailsFile, detailErr)
			}
			if err := reporter.AppendLinks(resultsFile, batchLinks); err != nil {
				return err
			}
			if cancelled {
				return ctx.Err()
			}
		}

		if err := saveCheckpoint(cfg.CheckpointFile, b+1); err != nil {
			return err
		}
	}
	return nil
}
