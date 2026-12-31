// Package mobile is the gomobile-bindable facade over v2pingo's core. It
// fetches subscription sources, previews the available config types, tests the
// selected configs and exposes JSON snapshots so a mobile UI can poll it.
//
// Every exported symbol uses only types gomobile can bind: strings, ints and
// errors. Complex data crosses the boundary as JSON strings.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"v2pingo/pkg/parser"
	"v2pingo/pkg/reporter"
	"v2pingo/pkg/runner"
	"v2pingo/pkg/subscription"
	"v2pingo/pkg/tester"
	"v2pingo/pkg/types"
)

const (
	defaultConcurrency    = 32
	defaultTimeoutSeconds = 30
	defaultBatchSize      = 1000
	// previewTimeout covers the sequential download of every source in the
	// bundled sub-input.txt list on a mobile connection.
	previewTimeout = 120 * time.Second
)

// Run phases reported in the Progress JSON.
const (
	phaseIdle      = "idle"
	phasePreparing = "preparing"
	phaseTesting   = "testing"
	phaseDone      = "done"
	phaseCanceled  = "canceled"
	phaseError     = "error"
)

// sessionConfig is the JSON document accepted by NewSession.
type sessionConfig struct {
	Subscriptions  []string `json:"subscriptions"`
	RawLinks       []string `json:"rawLinks"`
	TargetURL      string   `json:"targetUrl"`
	Concurrency    int      `json:"concurrency"`
	TimeoutSeconds int      `json:"timeoutSeconds"`
	Attempts       int      `json:"attempts"`
	MinSuccessRate float64  `json:"minSuccessRate"`
	BatchSize      int      `json:"batchSize"`
	DataDir        string   `json:"dataDir"`
	Refresh        bool     `json:"refresh"`
}

// normalize fills defaults, clamps the ranges and validates the config. Lines
// that are http(s) URLs in RawLinks are moved to Subscriptions so a caller can
// pass a pasted mixed list in either field.
func (c *sessionConfig) normalize() error {
	c.DataDir = strings.TrimSpace(c.DataDir)
	if c.DataDir == "" {
		return errors.New("dataDir is required")
	}
	c.TargetURL = strings.TrimSpace(c.TargetURL)
	if c.TargetURL == "" {
		c.TargetURL = tester.DefaultTargetURL
	}
	u, err := url.Parse(c.TargetURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid target URL %q", c.TargetURL)
	}

	subs := make([]string, 0, len(c.Subscriptions)+len(c.RawLinks))
	for _, raw := range c.Subscriptions {
		if line := strings.TrimSpace(raw); line != "" {
			subs = append(subs, line)
		}
	}
	links := make([]string, 0, len(c.RawLinks))
	for _, raw := range c.RawLinks {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			subs = append(subs, line)
			continue
		}
		links = append(links, line)
	}
	c.Subscriptions = subs
	c.RawLinks = links
	if len(c.Subscriptions) == 0 && len(c.RawLinks) == 0 {
		return errors.New("no subscriptions or links provided")
	}

	if c.Concurrency <= 0 {
		c.Concurrency = defaultConcurrency
	}
	if c.Concurrency > tester.MaxConcurrency {
		c.Concurrency = tester.MaxConcurrency
	}
	if c.TimeoutSeconds <= 0 {
		c.TimeoutSeconds = defaultTimeoutSeconds
	}
	if c.Attempts <= 0 {
		c.Attempts = tester.DefaultAttempts
	}
	if c.Attempts > tester.MaxAttempts {
		c.Attempts = tester.MaxAttempts
	}
	if c.MinSuccessRate <= 0 {
		c.MinSuccessRate = tester.DefaultMinSuccessRate
	}
	if c.MinSuccessRate > 1 {
		c.MinSuccessRate = 1
	}
	if c.BatchSize <= 0 {
		c.BatchSize = defaultBatchSize
	}
	return nil
}

// Session runs one configuration of sources and reports progress. Methods are
// safe to call from any goroutine. Progress and Results never block on network
// work; Preview and Start are the only calls that touch the network.
type Session struct {
	cfg        sessionConfig
	cacheDir   string
	resultsDir string

	mu          sync.Mutex
	phase       string
	total       int
	tested      int
	healthy     int
	flaky       int
	dead        int
	coreErrors  int
	unreachable int
	results     []resultItem
	warnings    []string
	errMsg      string
	startedAt   time.Time
	finishedAt  time.Time
	resultsFile string
	detailsFile string
	runCancel   context.CancelFunc
	running     bool
	closed      bool
	previewed   bool
}

// NewSession parses and validates configJSON and prepares the data directory.
func NewSession(configJSON string) (*Session, error) {
	var cfg sessionConfig
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	if err := cfg.normalize(); err != nil {
		return nil, err
	}
	resultsDir := filepath.Join(cfg.DataDir, "results")
	if err := os.MkdirAll(resultsDir, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create results directory: %w", err)
	}
	return &Session{
		cfg:        cfg,
		cacheDir:   filepath.Join(cfg.DataDir, "cache"),
		resultsDir: resultsDir,
		phase:      phaseIdle,
	}, nil
}

type previewType struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

type previewResult struct {
	TotalLinks int           `json:"totalLinks"`
	Types      []previewType `json:"types"`
	Warnings   []string      `json:"warnings"`
}

// Preview fetches the subscription sources (from the network or the cache,
// depending on the refresh setting) and returns the config types they contain
// as JSON: {"totalLinks":N,"types":[{"type":"vless","count":N}],"warnings":[]}.
// The downloaded payloads are cached, so a following Start does not download
// them again.
func (s *Session) Preview() (result string, err error) {
	defer func() {
		if r := recover(); r != nil {
			result = ""
			err = fmt.Errorf("internal error while fetching sources: %v", r)
		}
	}()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", errors.New("session is closed")
	}
	if s.running {
		s.mu.Unlock()
		return "", errors.New("a run is already in progress")
	}
	refresh := s.cfg.Refresh
	s.mu.Unlock()

	// An empty cache means there is nothing to reuse, so fetch right away
	// instead of asking FetchCache to warn about every missing source.
	mode := subscription.FetchCache
	if refresh || subscription.InspectCache(s.cacheDir).Files == 0 {
		mode = subscription.FetchNetwork
	}
	ctx, cancel := context.WithTimeout(context.Background(), previewTimeout)
	defer cancel()

	var warnings []string
	links := s.fetch(ctx, mode, func(format string, args ...any) {
		warnings = append(warnings, fmt.Sprintf(format, args...))
	})

	s.mu.Lock()
	s.previewed = true
	s.mu.Unlock()

	counts := parser.CountByType(links)
	out := previewResult{
		TotalLinks: len(links),
		Types:      make([]previewType, 0, len(counts)),
		Warnings:   append([]string{}, warnings...),
	}
	for _, c := range counts {
		out.Types = append(out.Types, previewType{Type: c.Type, Count: c.Count})
	}
	data, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Start begins testing in the background. typesJSON is a JSON array of config
// type names ("vless", "vmess", ...); an empty array, empty string or null
// tests every type. The returned error only reports immediate problems; the
// run itself reports its outcome through Progress.
func (s *Session) Start(typesJSON string) error {
	selected, err := parseTypes(typesJSON)
	if err != nil {
		return err
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("session is closed")
	}
	if s.running {
		s.mu.Unlock()
		return errors.New("a run is already in progress")
	}
	cfg := s.cfg
	// Preview already downloaded (or refreshed) the sources, so Start reads the
	// cache unless a refresh was requested before any preview or the cache is
	// still empty.
	mode := subscription.FetchCache
	if (cfg.Refresh && !s.previewed) || subscription.InspectCache(s.cacheDir).Files == 0 {
		mode = subscription.FetchNetwork
	}

	started := time.Now()
	resultsFile := filepath.Join(s.resultsDir, "results_"+started.Format("20060102_150405")+".md")
	detailsFile := resultsFile + ".details.md"
	checkpointFile := resultsFile + ".checkpoint"

	s.running = true
	s.phase = phasePreparing
	s.total, s.tested, s.healthy, s.flaky, s.dead, s.coreErrors, s.unreachable = 0, 0, 0, 0, 0, 0, 0
	s.results = nil
	s.warnings = []string{}
	s.errMsg = ""
	s.startedAt = started
	s.finishedAt = time.Time{}
	s.resultsFile = resultsFile
	s.detailsFile = detailsFile
	ctx, cancel := context.WithCancel(context.Background())
	s.runCancel = cancel
	s.mu.Unlock()

	go func() {
		defer cancel()
		// A panic in any background step must end the run with an error
		// instead of taking the whole app process down.
		defer func() {
			if r := recover(); r != nil {
				s.mu.Lock()
				if s.running {
					s.finishLocked(phaseError, fmt.Sprintf("internal error: %v", r))
				}
				s.mu.Unlock()
			}
		}()

		var warnings []string
		links := s.fetch(ctx, mode, func(format string, args ...any) {
			warnings = append(warnings, fmt.Sprintf(format, args...))
		})

		s.mu.Lock()
		s.warnings = append(s.warnings, warnings...)
		if ctx.Err() != nil {
			s.finishLocked(phaseCanceled, "")
			s.mu.Unlock()
			return
		}
		filtered := parser.FilterByTypes(links, selected)
		total := countConfigs(filtered, cfg.BatchSize)
		if total == 0 {
			s.finishLocked(phaseError, "no testable configs match the selected types")
			s.mu.Unlock()
			return
		}
		s.total = total
		s.phase = phaseTesting
		s.mu.Unlock()

		runErr := runner.RunBatches(ctx, filtered, runner.BatchConfig{
			TargetURL:      cfg.TargetURL,
			Concurrency:    cfg.Concurrency,
			Timeout:        time.Duration(cfg.TimeoutSeconds) * time.Second,
			Attempts:       cfg.Attempts,
			MinSuccessRate: cfg.MinSuccessRate,
			BatchSize:      cfg.BatchSize,
			ResultsFile:    resultsFile,
			DetailsFile:    detailsFile,
			CheckpointFile: checkpointFile,
		}, s.recordResult)

		s.mu.Lock()
		switch {
		case runErr == nil && ctx.Err() == nil:
			s.finishLocked(phaseDone, "")
		case runErr == nil || errors.Is(runErr, context.Canceled):
			// A cancelled run may finish the current batch normally and
			// return a nil error; the caller still asked to stop.
			s.finishLocked(phaseCanceled, "")
		default:
			s.finishLocked(phaseError, runErr.Error())
		}
		s.mu.Unlock()
	}()
	return nil
}

// finishLocked marks the run as finished; the caller must hold s.mu.
func (s *Session) finishLocked(phase, errMsg string) {
	s.phase = phase
	s.errMsg = errMsg
	s.finishedAt = time.Now()
	s.running = false
	s.runCancel = nil
}

// fetch downloads (or reads from the cache) the subscription sources and
// appends the raw links from the configuration. Warnings are reported through
// warn, which is only called from the calling goroutine.
func (s *Session) fetch(ctx context.Context, mode subscription.FetchMode, warn func(format string, args ...any)) []string {
	var fetched []string
	if len(s.cfg.Subscriptions) > 0 {
		client := &http.Client{Timeout: 20 * time.Second}
		fetched = subscription.FetchSubscriptionsWithWarn(ctx, s.cfg.Subscriptions, client, s.cacheDir, mode, warn)
	}
	links := make([]string, 0, len(fetched)+len(s.cfg.RawLinks))
	links = append(links, fetched...)
	links = append(links, s.cfg.RawLinks...)
	return filterAppLinks(links)
}

// parseTypes turns the types JSON into canonical type names. Empty, null or a
// blank string means "all types" (nil).
func parseTypes(typesJSON string) ([]string, error) {
	trimmed := strings.TrimSpace(typesJSON)
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var names []string
	if err := json.Unmarshal([]byte(trimmed), &names); err != nil {
		return nil, fmt.Errorf("invalid types list: %w", err)
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, name := range names {
		canonical, ok := parser.NormalizeTypeName(name)
		if !ok {
			return nil, fmt.Errorf("unknown config type %q", name)
		}
		if !seen[canonical] {
			seen[canonical] = true
			out = append(out, canonical)
		}
	}
	return out, nil
}

// countConfigs returns how many unique, parseable configs rawLinks holds after
// the same deduplication the batched runner applies, without keeping any of
// them in memory.
func countConfigs(rawLinks []string, batchSize int) int {
	seen := make(map[string]bool)
	count := 0
	nextIndex := 1
	for start := 0; start < len(rawLinks); start += batchSize {
		end := start + batchSize
		if end > len(rawLinks) {
			end = len(rawLinks)
		}
		configs, next := parser.DeduplicateAppend(rawLinks[start:end], seen, nextIndex)
		count += len(configs)
		nextIndex = next
	}
	return count
}

// recordResult is the runner callback: it updates the counters and keeps a
// lightweight record of every healthy (savable) config.
func (s *Session) recordResult(res types.TestResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tested++
	if res.Success {
		s.healthy++
		if reporter.IsSavable(res) {
			s.results = append(s.results, newResultItem(res))
		}
		return
	}
	switch res.Quality {
	case types.QualityFlaky:
		s.flaky++
	case types.QualityCoreError:
		s.coreErrors++
	case types.QualityUnreachable:
		s.unreachable++
	default:
		if res.CoreError {
			s.coreErrors++
		} else {
			s.dead++
		}
	}
}

// resultItem is the flat, JSON-friendly record of one healthy config.
type resultItem struct {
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
	P95Ms       int64   `json:"p95Ms"`
	MinMs       int64   `json:"minMs"`
	MaxMs       int64   `json:"maxMs"`
	TTFBMs      int64   `json:"ttfbMs"`
	JitterMs    int64   `json:"jitterMs"`
	Attempts    int     `json:"attempts"`
	Successes   int     `json:"successes"`
}

func durationMs(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	return int64(math.Round(float64(d) / float64(time.Millisecond)))
}

func newResultItem(res types.TestResult) resultItem {
	return resultItem{
		Index:       res.Config.Index,
		Protocol:    res.Config.Protocol,
		Host:        res.Config.Host,
		Port:        int(res.Config.Port),
		Endpoint:    res.Config.Target(),
		RawLink:     res.Config.RawLink,
		Quality:     res.Quality,
		SuccessRate: res.SuccessRate,
		StatusCode:  res.StatusCode,
		LatencyMs:   durationMs(res.Latency),
		P95Ms:       durationMs(res.P95Latency),
		MinMs:       durationMs(res.MinLatency),
		MaxMs:       durationMs(res.MaxLatency),
		TTFBMs:      durationMs(res.TTFB),
		JitterMs:    durationMs(res.Jitter),
		Attempts:    res.Attempts,
		Successes:   res.Successes,
	}
}

type progressSnapshot struct {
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

// Progress returns a JSON snapshot of the run: phase, counters, elapsed time,
// fetch warnings, error message and output paths.
func (s *Session) Progress() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := progressSnapshot{
		Phase:       s.phase,
		Total:       s.total,
		Tested:      s.tested,
		Healthy:     s.healthy,
		Flaky:       s.flaky,
		Dead:        s.dead,
		CoreErrors:  s.coreErrors,
		Unreachable: s.unreachable,
		ResultCount: len(s.results),
		Warnings:    append([]string{}, s.warnings...),
		Error:       s.errMsg,
		ResultsFile: s.resultsFile,
		DetailsFile: s.detailsFile,
	}
	if !s.startedAt.IsZero() {
		end := time.Now()
		if !s.finishedAt.IsZero() {
			end = s.finishedAt
		}
		snapshot.ElapsedMs = end.Sub(s.startedAt).Milliseconds()
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return "{}"
	}
	return string(data)
}

type resultsPage struct {
	Total int          `json:"total"`
	Items []resultItem `json:"items"`
}

// Results returns the healthy results from offset onward as JSON:
// {"total":N,"items":[...]}. Poll it whenever Progress reports a larger
// resultCount than the UI already holds.
func (s *Session) Results(offset int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	page := resultsPage{Total: len(s.results), Items: []resultItem{}}
	if offset < 0 {
		offset = 0
	}
	if offset < len(s.results) {
		page.Items = append(page.Items, s.results[offset:]...)
	}
	data, err := json.Marshal(page)
	if err != nil {
		return `{"total":0,"items":[]}`
	}
	return string(data)
}

// HealthyLinks returns the raw share links of the healthy results, one per
// line, ready to copy or export.
func (s *Session) HealthyLinks() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	for _, item := range s.results {
		if item.RawLink != "" {
			b.WriteString(item.RawLink)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// Cancel stops the running test. Already found healthy links stay in the
// results; the phase becomes "canceled" once the run has wound down.
func (s *Session) Cancel() {
	s.mu.Lock()
	cancel := s.runCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Close cancels any running test and makes the session unusable for new runs.
// Progress and Results stay readable.
func (s *Session) Close() {
	s.mu.Lock()
	s.closed = true
	cancel := s.runCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
