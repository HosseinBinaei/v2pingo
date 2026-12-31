package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"v2pingo/pkg/parser"
	"v2pingo/pkg/paste"
	"v2pingo/pkg/subscription"
	"v2pingo/pkg/tester"
	"v2pingo/pkg/types"
)

// Screen is the visible TUI page.
type Screen int

const (
	ScreenForm Screen = iota
	ScreenTypeFilter
	ScreenRunning
	ScreenDone
	ScreenSpeedInput
	ScreenSpeedRunning
)

// DoneStage tracks the post-run prompts shown on the done screen. The paste
// decision always comes first; only once it is resolved (uploaded, skipped or
// given up after a failure) does the optional speed-test offer appear.
type DoneStage int

const (
	DoneStageIdle DoneStage = iota
	DoneStagePastePrompt
	DoneStagePasteRetry
	DoneStagePasteUploading
	DoneStageSpeedOffer
)

// speedOfferPrompt is the question shown on the done screen when offering the
// optional post-run download/upload speed test.
const speedOfferPrompt = "Run a download/upload speed test on the saved healthy links? [y/N]"

// formLabels names the four form fields, in focus order.
var formLabels = []string{
	"Extra subscription URL",
	"Target URL",
	"Workers (1-200)",
	"Timeout",
}

// ResultMsg carries one finished proxy test into the BubbleTea loop.
type ResultMsg struct{ Res types.TestResult }

// ProbeMsg carries one finished health probe so the running view can show
// live per-probe progress while a configuration is still being tested.
type ProbeMsg struct{ Event tester.ProbeEvent }

// logEntry is one pre-rendered live result row.
type logEntry struct {
	key  int
	line string
}

// DoneMsg ends the run with final counters and the saved-file path; the done
// screen uses them to decide whether to offer the paste upload question.
type DoneMsg struct {
	Tested    int
	Success   int
	Failed    int
	Links     []string
	SavedFile string
	Elapsed   time.Duration
	Notice    string
}

// TotalMsg carries the deduped config count so the running view can show
// "Testing x/total" while results stream in.
type TotalMsg struct{ Total int }

// NoticeMsg carries a non-fatal problem from the background run — a
// subscription source that failed to download, a cache file that could not be
// written — onto the running screen. The background goroutine must never print
// such messages itself: a console write behind the UI's back corrupts the
// rendered frame.
type NoticeMsg struct{ Text string }

// UpdateNoticeMsg carries the single-line "a newer release exists" notice from
// the background probe (empty when the run is current or the probe failed).
// Like every message it is rendered through the loop, so the frame is never
// corrupted by the check.
type UpdateNoticeMsg struct{ Text string }

// TypesFoundMsg carries the per-type counts of the fetched links plus the raw
// links themselves so the model can hand them to the run once the user has
// confirmed the type selection.
type TypesFoundMsg struct {
	Counts []parser.TypeCount
	Links  []string
}

// FetchSourcesMsg triggers the background fetch goroutine.
type FetchSourcesMsg struct{ Cfg FormConfig }

// StartTestsMsg triggers the background filter+test goroutine; Types holds the
// canonical names selected on the type-filter screen (or from -types) and an
// empty value tests everything.
type StartTestsMsg struct {
	Cfg   FormConfig
	Types []string
}

// StartSpeedMsg triggers the background speed-test goroutine on the done
// screen's saved healthy links with the chosen payload sizes and destinations.
type StartSpeedMsg struct {
	DownloadURL   string
	UploadURL     string
	DownloadBytes int64
	UploadBytes   int64
	Timeout       time.Duration
}

// SpeedTotalMsg carries the number of links entering the speed test.
type SpeedTotalMsg struct{ Total int }

// SpeedResultMsg carries one finished speed test into the BubbleTea loop.
type SpeedResultMsg struct{ Res types.SpeedResult }

// SpeedDoneMsg ends the speed test and returns the UI to the done screen with
// a persistent summary box. Notice is a fatal/non-fatal error text; Canceled
// marks a user-stopped run whose partial results were saved.
type SpeedDoneMsg struct {
	Tested        int
	Success       int
	Failed        int
	DownloadBytes int64
	UploadBytes   int64
	ResultsFile   string
	DetailsFile   string
	Elapsed       time.Duration
	Notice        string
	Canceled      bool
}

// Model is the single BubbleTea model for form, running, and done screens.
type Model struct {
	screen         Screen
	doneStage      DoneStage
	inputs         []textinput.Model
	focus          int
	formErr        string
	subs           []string
	cfg            FormConfig
	rawLinks       []string
	typeCounts     []parser.TypeCount
	typeChecked    []bool
	typeCursor     int
	typeLoading    bool
	typeErr        string
	total          int
	tested         int
	succeeded      int
	failed         int
	links          []string
	recent         []logEntry
	probeRecent    []string
	savedFile      string
	pasteLink      string
	pasteFile      string
	pasteForSpeed  bool
	speedPasteLink string
	pastePrompt    bool
	pasteRetry     bool
	pasteErr       string
	pasteUploading bool
	stopping       bool
	elapsed        time.Duration
	notice         string
	warning        string
	updateNotice   string
	opts           Options
	start          time.Time
	spinner        spinner.Model
	width          int
	height         int

	// Post-run optional speed test state.
	speedInputs    []textinput.Model
	speedFocus     int
	speedInputErr  string
	speedDownBytes int64
	speedUpBytes   int64
	speedDownURL   string
	speedUpURL     string
	speedTotal     int
	speedTested    int
	speedSucceeded int
	speedFailed    int
	speedRecent    []string
	speedStart     time.Time
	speedElapsed   time.Duration
	speedStopping  bool
	speedSummary   *SpeedDoneMsg
	speedNotice    string
}

// NewModel builds the form screen. subs are the preloaded subscription lines
// (from sub-input.txt); target/workers/timeout are the CLI flag defaults.
func NewModel(subs []string, target string, workers int, timeout time.Duration) Model {
	m := Model{screen: ScreenForm, subs: subs}
	fields := []struct {
		placeholder string
		value       string
	}{
		{"extra sub URL (optional)", ""},
		{"target URL", target},
		{"workers 1-200", fmt.Sprintf("%d", workers)},
		{"timeout, e.g. 30s", timeout.String()},
	}
	for i, f := range fields {
		ti := textinput.New()
		ti.Placeholder = f.placeholder
		ti.SetValue(f.value)
		ti.Width = 48
		if i == 0 {
			ti.Focus()
		}
		m.inputs = append(m.inputs, ti)
	}
	m.spinner = spinner.New()
	m.spinner.Spinner = spinner.Dot
	return m
}

// Update routes messages and keys to the active screen.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case tea.KeyMsg:
		// The done screen may be waiting for a y/N answer; resolve it first so
		// ordinary keys never fall through to navigation while it is pending.
		if m.screen == ScreenDone {
			if m.pastePrompt || m.doneStage == DoneStagePastePrompt || m.doneStage == DoneStagePasteRetry {
				return m.resolvePastePrompt(msg)
			}
			if m.doneStage == DoneStageSpeedOffer {
				return m.resolveSpeedOffer(msg)
			}
		}
		if m.screen == ScreenSpeedInput {
			return m.updateSpeedInputKeys(msg)
		}
		if m.screen == ScreenSpeedRunning {
			return m.updateSpeedRunningKeys(msg)
		}
		if m.screen == ScreenTypeFilter {
			return m.updateTypeFilterKeys(msg)
		}
		switch msg.Type {
		case tea.KeyCtrlC:
			if m.screen == ScreenRunning {
				return m.cancelRun()
			}
			return m, tea.Quit
		case tea.KeyTab:
			if m.screen == ScreenForm {
				m.inputs[m.focus].Blur()
				m.focus = (m.focus + 1) % len(m.inputs)
				m.inputs[m.focus].Focus()
			}
			return m, nil
		case tea.KeyEnter:
			if m.screen == ScreenForm {
				cfg, errMsg := ValidateForm(m.subs, m.inputs[0].Value(), m.inputs[1].Value(), m.inputs[2].Value(), m.inputs[3].Value())
				if errMsg != "" {
					m.formErr = errMsg
					return m, nil
				}
				m.formErr = ""
				m.cfg = cfg
				m.screen = ScreenTypeFilter
				m.typeLoading = true
				m.typeCounts, m.typeChecked, m.typeCursor, m.typeErr = nil, nil, 0, ""
				m.rawLinks = nil
				m.start = time.Now()
				m.warning = "" // a fresh run starts with a clean warning line
				return m, func() tea.Msg { return FetchSourcesMsg{Cfg: cfg} }
			}
			if m.screen == ScreenDone {
				if m.doneStage != DoneStageIdle {
					// A paste upload or a prompt is still pending: Enter must
					// not discard that state by starting a new run.
					return m, nil
				}
				m.screen = ScreenForm
				m.setDoneStage(DoneStageIdle)
				m.resetSpeedState()
				return m, nil
			}
			return m, nil
		}
		var cmd tea.Cmd
		if m.screen == ScreenForm {
			m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
		}
		if msg.String() == "q" && m.screen == ScreenRunning {
			return m.cancelRun()
		}
		if msg.String() == "q" && m.screen == ScreenDone {
			return m, tea.Quit
		}
		return m, cmd
	case FetchSourcesMsg:
		if bound != nil {
			startFetch(bound, msg.Cfg, m.opts)
		}
		return m, nil
	case TypesFoundMsg:
		m.typeLoading = false
		m.typeCounts = msg.Counts
		m.typeChecked = make([]bool, len(msg.Counts))
		for i := range m.typeChecked {
			m.typeChecked[i] = true
		}
		m.typeCursor = 0
		m.typeErr = ""
		m.rawLinks = msg.Links
		return m, nil
	case StartTestsMsg:
		if m.stopping {
			// The user interrupted between Enter and this message: the run
			// must never start, and the done screen still needs its single
			// DoneMsg to become reachable.
			return m, func() tea.Msg {
				return DoneMsg{Elapsed: time.Since(m.start), Notice: "run never started"}
			}
		}
		if bound != nil {
			startTests(bound, msg.Cfg, m.opts, m.rawLinks, msg.Types)
		}
		m.probeRecent = nil
		return m, nil
	case StartSpeedMsg:
		if m.speedStopping {
			downBytes, upBytes := msg.DownloadBytes, msg.UploadBytes
			return m, func() tea.Msg {
				return SpeedDoneMsg{
					DownloadBytes: downBytes,
					UploadBytes:   upBytes,
					Notice:        "speed test never started",
					Canceled:      true,
				}
			}
		}
		if bound != nil {
			links := append([]string(nil), m.links...)
			startSpeedTests(bound, links, m.savedFile, msg, m.cfg.Workers)
		}
		return m, nil
	case TotalMsg:
		m.total = msg.Total
		if m.screen == ScreenTypeFilter {
			// The -types path skips the selector: the first test message
			// is what moves the UI to the running screen.
			m.screen = ScreenRunning
			m.start = time.Now()
		}
		return m, nil
	case NoticeMsg:
		m.warning = msg.Text
		return m, nil
	case UpdateNoticeMsg:
		m.updateNotice = msg.Text
		return m, nil
	case ResultMsg:
		m.tested++
		if msg.Res.Success {
			m.succeeded++
			if msg.Res.StatusCode >= 200 && msg.Res.StatusCode < 300 && msg.Res.Config.RawLink != "" {
				m.links = append(m.links, msg.Res.Config.RawLink)
				m.recent = append(m.recent, logEntry{key: msg.Res.Config.Index, line: m.resultLine(msg.Res)})
				if len(m.recent) > 8 {
					m.recent = m.recent[len(m.recent)-8:]
				}
			}
			return m, nil
		}
		m.failed++
		return m, nil
	case ProbeMsg:
		m.probeRecent = append(m.probeRecent, m.probeLine(msg.Event))
		if len(m.probeRecent) > 6 {
			m.probeRecent = m.probeRecent[len(m.probeRecent)-6:]
		}
		return m, nil
	case DoneMsg:
		m.screen = ScreenDone
		m.stopping = false
		m.tested, m.succeeded, m.failed = msg.Tested, msg.Success, msg.Failed
		m.links, m.savedFile, m.elapsed = msg.Links, msg.SavedFile, msg.Elapsed
		m.notice = msg.Notice
		m.pasteLink = ""
		m.pasteErr = ""
		m.pasteFile = ""
		m.pasteForSpeed = false
		m.probeRecent = nil
		m.resetSpeedState()
		hasSavedLinks := msg.SavedFile != "" && len(msg.Links) > 0
		// Only ask when the run actually wrote a results file with healthy
		// links; an interrupted partial DoneMsg carries no saved file.
		switch {
		case m.opts.AskPaste && hasSavedLinks:
			m.setDoneStage(DoneStagePastePrompt)
		case hasSavedLinks && m.opts.SpeedTest:
			m.setDoneStage(DoneStageSpeedOffer)
		default:
			m.setDoneStage(DoneStageIdle)
		}
		return m, nil
	case PasteDoneMsg:
		if msg.Err != nil {
			// The upload failed: surface the reason and ask whether to try
			// again instead of silently dropping the shareable link.
			m.pasteErr = msg.Err.Error()
			m.setDoneStage(DoneStagePasteRetry)
			return m, nil
		}
		m.pasteErr = ""
		if m.pasteForSpeed {
			// The speed-test results paste is settled; return to the speed
			// summary without re-offering the speed test itself.
			m.speedPasteLink = msg.Link
			m.pasteForSpeed = false
			m.pasteFile = ""
			if msg.Link == "" {
				m.speedNotice = "nothing to upload"
			}
			m.setDoneStage(DoneStageIdle)
			return m, nil
		}
		m.pasteLink = msg.Link
		if msg.Link == "" {
			m.notice = "nothing to upload"
		}
		// Paste is resolved; now (and only now) offer the speed test.
		m.offerSpeedTest()
		return m, nil
	case SpeedTotalMsg:
		m.speedTotal = msg.Total
		return m, nil
	case SpeedResultMsg:
		m.speedTested++
		if msg.Res.Success {
			m.speedSucceeded++
		} else {
			m.speedFailed++
		}
		m.speedRecent = append(m.speedRecent, m.speedResultLine(msg.Res))
		if len(m.speedRecent) > 8 {
			m.speedRecent = m.speedRecent[len(m.speedRecent)-8:]
		}
		return m, nil
	case SpeedDoneMsg:
		m.screen = ScreenDone
		m.speedStopping = false
		m.speedTested = msg.Tested
		m.speedSucceeded = msg.Success
		m.speedFailed = msg.Failed
		m.speedElapsed = msg.Elapsed
		summary := msg
		m.speedSummary = &summary
		m.speedPasteLink = ""
		m.pasteForSpeed = false
		m.pasteFile = ""
		// Mirror the main-run behavior: offer to publish the speed-test
		// results only when the user enabled paste and at least one link
		// succeeded in both directions.
		if m.opts.AskPaste && msg.ResultsFile != "" && msg.Success > 0 {
			m.pasteForSpeed = true
			m.pasteFile = msg.ResultsFile
			m.setDoneStage(DoneStagePastePrompt)
			return m, nil
		}
		m.setDoneStage(DoneStageIdle)
		return m, nil
	}
	return m, nil
}

// resolvePastePrompt answers the done-screen question. Only an explicit yes
// uploads the results file; every other key keeps the run local, and q/Ctrl+C
// still quit the program. The same state machine answers the retry question
// shown after a failed upload: y tries again, anything else gives up.
func (m Model) resolvePastePrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	}
	yes := strings.EqualFold(msg.String(), "y")
	retrying := m.pasteRetry || m.doneStage == DoneStagePasteRetry
	if !yes {
		if retrying {
			m.notice = "paste upload failed: " + m.pasteErr
		} else {
			m.notice = "paste upload skipped"
		}
		if m.pasteForSpeed {
			if retrying {
				m.speedNotice = "paste upload failed: " + m.pasteErr
			} else {
				m.notice = "paste upload skipped"
			}
			m.pasteForSpeed = false
			m.pasteFile = ""
			m.setDoneStage(DoneStageIdle)
			return m, nil
		}
		m.offerSpeedTest()
		return m, nil
	}
	m.notice = ""
	path := m.savedFile
	if m.pasteFile != "" {
		path = m.pasteFile
	}
	m.setDoneStage(DoneStagePasteUploading)
	return m, uploadResults(path, m.opts.PasteEndpoint)
}

// setDoneStage updates the post-run prompt stage and keeps the legacy paste
// booleans in sync for callers and tests that inspect them directly.
func (m *Model) setDoneStage(stage DoneStage) {
	m.doneStage = stage
	m.pastePrompt = stage == DoneStagePastePrompt || stage == DoneStagePasteRetry
	m.pasteRetry = stage == DoneStagePasteRetry
	m.pasteUploading = stage == DoneStagePasteUploading
}

// targetURL returns the target of the current run. In real runs it comes from
// the validated form config; direct DoneMsg tests may only have populated the
// form's prefilled target input.
func (m Model) targetURL() string {
	if trimmed := strings.TrimSpace(m.cfg.TargetURL); trimmed != "" {
		return trimmed
	}
	if len(m.inputs) > 1 {
		return strings.TrimSpace(m.inputs[1].Value())
	}
	return ""
}

// offerSpeedTest moves to the speed-test yes/no question once the paste
// decision is complete, but only when speed testing is enabled and the run
// actually saved healthy links.
func (m *Model) offerSpeedTest() {
	if m.opts.SpeedTest && m.savedFile != "" && len(m.links) > 0 {
		m.setDoneStage(DoneStageSpeedOffer)
		return
	}
	m.setDoneStage(DoneStageIdle)
}

// resolveSpeedOffer answers the done-screen speed-test offer. Only y/yes
// opens the payload-size form; every other key (including Enter) skips the
// test without starting a new run. q/Ctrl+C still quit the program.
func (m Model) resolveSpeedOffer(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	}
	if !strings.EqualFold(msg.String(), "y") {
		m.setDoneStage(DoneStageIdle)
		return m, nil
	}
	targetURL := m.targetURL()
	downURL, upURL := tester.ResolveSpeedURLs(targetURL, m.opts.SpeedDownURL, m.opts.SpeedUpURL, tester.DefaultSpeedDownloadBytes)
	if downURL == "" || upURL == "" {
		m.setDoneStage(DoneStageIdle)
		m.speedNotice = speedUnavailableNotice(targetURL, downURL, upURL)
		return m, nil
	}
	m.speedNotice = ""
	m.initSpeedInputs()
	m.setDoneStage(DoneStageIdle)
	m.screen = ScreenSpeedInput
	return m, nil
}

func speedUnavailableNotice(targetURL, downURL, upURL string) string {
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
	return fmt.Sprintf("speed test unavailable for target %s: no %s (set %s for non-Cloudflare targets)",
		targetURL, strings.Join(missing, " or "), strings.Join(flags, " / "))
}

// initSpeedInputs pre-fills the two payload size fields with the configured
// defaults (or the package defaults when unset).
func (m *Model) initSpeedInputs() {
	down := m.opts.SpeedDownloadBytes
	if tester.ValidateDownloadBytes(down) != nil {
		down = tester.DefaultSpeedDownloadBytes
	}
	up := m.opts.SpeedUploadBytes
	if tester.ValidateUploadBytes(up) != nil {
		up = tester.DefaultSpeedUploadBytes
	}
	defaults := []struct {
		placeholder string
		value       string
	}{
		{"download size, e.g. 1MB", tester.FormatByteSize(down)},
		{"upload size, e.g. 256KB", tester.FormatByteSize(up)},
	}
	m.speedInputs = make([]textinput.Model, len(defaults))
	for i, d := range defaults {
		ti := textinput.New()
		ti.Placeholder = d.placeholder
		ti.SetValue(d.value)
		ti.Width = 24
		if i == 0 {
			ti.Focus()
		}
		m.speedInputs[i] = ti
	}
	m.speedFocus = 0
	m.speedInputErr = ""
}

// updateSpeedInputKeys handles the two payload size inputs: Tab switches,
// Enter validates both sizes and starts the test, Esc returns to the done
// screen, Ctrl+C quits.
func (m Model) updateSpeedInputKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.screen = ScreenDone
		m.setDoneStage(DoneStageIdle)
		return m, nil
	case "tab", "shift+tab":
		if len(m.speedInputs) == 2 {
			m.speedInputs[m.speedFocus].Blur()
			m.speedFocus = (m.speedFocus + 1) % len(m.speedInputs)
			m.speedInputs[m.speedFocus].Focus()
		}
		m.speedInputErr = ""
		return m, nil
	case "enter":
		if len(m.speedInputs) != 2 {
			m.initSpeedInputs()
		}
		down, err := parseSpeedInput(m.speedInputs[0].Value(), "download", tester.ValidateDownloadBytes, tester.DefaultSpeedDownloadBytes)
		if err != nil {
			m.speedInputErr = err.Error()
			return m, nil
		}
		up, err := parseSpeedInput(m.speedInputs[1].Value(), "upload", tester.ValidateUploadBytes, tester.DefaultSpeedUploadBytes)
		if err != nil {
			m.speedInputErr = err.Error()
			return m, nil
		}
		m.speedInputErr = ""
		return m.startSpeedSelection(down, up)
	}
	if len(m.speedInputs) == 0 {
		m.initSpeedInputs()
	}
	var cmd tea.Cmd
	m.speedInputs[m.speedFocus], cmd = m.speedInputs[m.speedFocus].Update(msg)
	return m, cmd
}

func parseSpeedInput(input, label string, validate func(int64) error, defaultBytes int64) (int64, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return defaultBytes, nil
	}
	n, err := tester.ParseByteSize(trimmed)
	if err != nil {
		return 0, fmt.Errorf("invalid %s size: %v", label, err)
	}
	if err := validate(n); err != nil {
		return 0, fmt.Errorf("invalid %s size: %v", label, err)
	}
	return n, nil
}

// startSpeedSelection resolves the speed destinations for the chosen payload
// sizes, switches to the speed-running screen, and emits the StartSpeedMsg
// that launches the background goroutine.
func (m Model) startSpeedSelection(downBytes, upBytes int64) (tea.Model, tea.Cmd) {
	targetURL := m.targetURL()
	downURL, upURL := tester.ResolveSpeedURLs(targetURL, m.opts.SpeedDownURL, m.opts.SpeedUpURL, downBytes)
	if downURL == "" || upURL == "" {
		m.screen = ScreenDone
		m.setDoneStage(DoneStageIdle)
		m.speedNotice = speedUnavailableNotice(targetURL, downURL, upURL)
		return m, nil
	}
	m.speedDownBytes, m.speedUpBytes = downBytes, upBytes
	m.speedDownURL, m.speedUpURL = downURL, upURL
	m.speedTotal = len(m.links)
	m.speedTested, m.speedSucceeded, m.speedFailed = 0, 0, 0
	m.speedRecent = nil
	m.speedStart = time.Now()
	m.speedElapsed = 0
	m.speedStopping = false
	m.speedSummary = nil
	m.speedNotice = ""
	m.speedPasteLink = ""
	m.speedInputErr = ""
	m.screen = ScreenSpeedRunning
	return m, func() tea.Msg {
		return StartSpeedMsg{
			DownloadURL:   downURL,
			UploadURL:     upURL,
			DownloadBytes: downBytes,
			UploadBytes:   upBytes,
			Timeout:       m.opts.SpeedTimeout,
		}
	}
}

// updateSpeedRunningKeys lets q/Ctrl+C stop the speed test and save partial
// results; every other key is ignored while the speed pool runs.
func (m Model) updateSpeedRunningKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m.cancelSpeed()
	}
	return m, nil
}

// cancelSpeed stops the in-flight speed test exactly once and marks the
// stopping state; the background goroutine still sends the final SpeedDoneMsg.
func (m Model) cancelSpeed() (tea.Model, tea.Cmd) {
	if m.speedStopping {
		return m, nil
	}
	if boundSpeedCancel != nil {
		boundSpeedCancel()
	}
	m.speedStopping = true
	return m, nil
}

// resetSpeedState clears everything belonging to a previous speed test so a
// new run or a fresh done screen starts clean.
func (m *Model) resetSpeedState() {
	m.speedInputs = nil
	m.speedFocus = 0
	m.speedInputErr = ""
	m.speedDownBytes, m.speedUpBytes = 0, 0
	m.speedDownURL, m.speedUpURL = "", ""
	m.speedTotal = 0
	m.speedTested, m.speedSucceeded, m.speedFailed = 0, 0, 0
	m.speedRecent = nil
	m.speedStart = time.Time{}
	m.speedElapsed = 0
	m.speedStopping = false
	m.speedSummary = nil
	m.speedNotice = ""
	m.speedPasteLink = ""
}

// updateTypeFilterKeys handles the type-selection screen: Ctrl+C always quits,
// every other key is ignored while the sources are still being fetched, and
// once the list is up the arrows/space/a drive the checkboxes and Enter starts
// the filtered run.
func (m Model) updateTypeFilterKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyCtrlC {
		return m, tea.Quit
	}
	if m.typeLoading {
		return m, nil
	}
	switch msg.String() {
	case "up", "k":
		if m.typeCursor > 0 {
			m.typeCursor--
		}
	case "down", "j":
		if m.typeCursor < len(m.typeCounts)-1 {
			m.typeCursor++
		}
	case " ":
		if m.typeCursor < len(m.typeChecked) {
			next := make([]bool, len(m.typeChecked))
			copy(next, m.typeChecked)
			next[m.typeCursor] = !next[m.typeCursor]
			m.typeChecked = next
			m.typeErr = ""
		}
	case "a":
		m.typeChecked = invertTypes(m.typeChecked)
		m.typeErr = ""
	case "enter":
		selected := m.selectedTypes()
		if len(selected) == 0 {
			m.typeErr = "select at least one type (space toggles, a selects all)"
			return m, nil
		}
		m.typeErr = ""
		m.screen = ScreenRunning
		m.start = time.Now()
		m.warning = ""
		m.probeRecent = nil
		return m, func() tea.Msg { return StartTestsMsg{Cfg: m.cfg, Types: selected} }
	}
	return m, nil
}

// invertTypes returns a new checked slice with every type flipped: all checked
// becomes none checked, and anything else becomes all checked.
func invertTypes(checked []bool) []bool {
	all := true
	for _, c := range checked {
		if !c {
			all = false
			break
		}
	}
	out := make([]bool, len(checked))
	for i := range out {
		out[i] = !all
	}
	return out
}

// selectedTypes lists the canonical type names whose checkbox is ticked.
func (m Model) selectedTypes() []string {
	var out []string
	for i, c := range m.typeCounts {
		if i < len(m.typeChecked) && m.typeChecked[i] {
			out = append(out, c.Type)
		}
	}
	return out
}

// cancelRun stops the in-flight run. It only cancels the context and flips the
// running screen into its "stopping" state; it deliberately emits no DoneMsg of
// its own. The one and only DoneMsg comes from the background goroutine once it
// has finished saving the partial healthy links, and it carries the SavedFile
// path that decides whether the paste question is offered. Fabricating a second
// DoneMsg here would race with the final one: whichever arrived last would
// overwrite pastePrompt, so an interrupt could leave the done screen without
// the paste question — or a q pressed during the gap could quit the program
// before the question was ever shown.
func (m Model) cancelRun() (tea.Model, tea.Cmd) {
	if m.stopping {
		return m, nil
	}
	if boundCancel != nil {
		boundCancel()
	}
	m.stopping = true
	return m, nil
}

// resultLine renders one live-log row. It deliberately shows only protocol,
// host:port, latency, status and summary metrics — never the share link — so
// credentials stay out of the terminal, matching the CLI reporter's sanitized
// output.
func (m Model) resultLine(res types.TestResult) string {
	line := okStyle.Render("✓ ") +
		valueStyle.Render(fmt.Sprintf("%-10s", res.Config.Protocol)) +
		dimStyle.Render(res.Config.Target()) + "  " +
		softStyle.Render(fmt.Sprintf("%6s", res.Latency.Round(time.Millisecond))) + "  " +
		okStyle.Render(fmt.Sprintf("HTTP %d", res.StatusCode))
	if res.Attempts > 1 {
		line += "  " + dimStyle.Render(fmt.Sprintf("%d/%d probes", res.Successes, res.Attempts))
	}
	return line
}

// probeLine renders one live probe event for the running dashboard, showing
// the probe number and its outcome so progress is visible before a config
// finishes all of its probes.
func (m Model) probeLine(ev tester.ProbeEvent) string {
	mark := okStyle.Render("✓ ")
	detail := softStyle.Render(ev.Latency.Round(time.Millisecond).String())
	if !ev.Success {
		mark = errStyle.Render("✗ ")
		reason := "failed"
		if ev.Error != nil {
			reason = ev.Error.Error()
		}
		detail = errStyle.Render(clip(reason, 48))
	}
	return mark + valueStyle.Render(fmt.Sprintf("%-10s", ev.Config.Protocol)) +
		dimStyle.Render(ev.Config.Target()) + "  " +
		dimStyle.Render(fmt.Sprintf("probe #%d", ev.Attempt)) + "  " + detail
}

// View renders the active screen.
func (m Model) View() string {
	switch m.screen {
	case ScreenTypeFilter:
		return m.viewTypeFilter()
	case ScreenRunning:
		return m.viewRunning()
	case ScreenDone:
		return m.viewDone()
	case ScreenSpeedInput:
		return m.viewSpeedInput()
	case ScreenSpeedRunning:
		return m.viewSpeedRunning()
	default:
		return m.viewForm()
	}
}

// Init starts the cursor blink, the dashboard spinner and the wait for the
// background update notice.
func (m Model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, m.spinner.Tick, m.waitUpdate())
}

// waitUpdate waits for the one-line update notice the probe left on the
// options channel and delivers it to the form screen. Waiting happens on the
// command's own goroutine, so the run is never delayed; with no probe running
// (a dev build or CLI mode) there is nothing to wait for.
func (m Model) waitUpdate() tea.Cmd {
	if m.opts.UpdateChan == nil {
		return nil
	}
	ch := m.opts.UpdateChan
	return func() tea.Msg {
		return UpdateNoticeMsg{Text: <-ch}
	}
}

// viewForm renders the configuration screen.
func (m Model) viewForm() string {
	w := m.frameWidth()
	content := innerWidth(w)

	lines := make([]string, 0, len(m.inputs)+2)
	for i := range m.inputs {
		in := m.inputs[i]
		in.Width = content - 27
		if in.Width < 10 {
			in.Width = 10
		}
		cursor := "  "
		if i == m.focus {
			cursor = accentStyle.Render("▸ ")
		}
		lines = append(lines, cursor+labelStyle.Render(fmt.Sprintf("%-24s", formLabels[i]))+in.View())
	}
	if m.formErr != "" {
		lines = append(lines, "", errStyle.Render("✖ "+m.formErr))
	}

	subs := fmt.Sprintf("%d subscription URL(s) preloaded", len(m.subs))
	if len(m.subs) == 0 {
		subs = "no subscription URL preloaded"
	}

	top := []string{m.header(w, accentStyle.Render("● SETUP"), "configure a new test run")}
	if m.updateNotice != "" {
		top = append(top, hintStyle.Render(clip(m.updateNotice, content)))
	}
	return strings.Join(append(top,
		box("Sources", w, 0, dimStyle.Render(clip(m.sourceLine(), content)), hintStyle.Render(clip(subs, content))),
		box("Parameters", w, 0, lines...),
		hintStyle.Render("Tab = next field · Enter = start run · Ctrl+C = quit"),
	), "\n")
}

// viewTypeFilter renders the type-selection screen: a loading state while the
// sources are fetched, then the checkbox list with real per-type counts.
func (m Model) viewTypeFilter() string {
	w := m.frameWidth()
	inner := innerWidth(w)

	var body []string
	if m.typeLoading {
		body = append(body, accentStyle.Render("▌ FETCHING ")+m.spinner.View(), "", dimStyle.Render("reading the subscription sources…"))
	} else {
		body = append(body, hintStyle.Render(clip("unselected types are never parsed or tested", inner)), "")
		for i, c := range m.typeCounts {
			cursor := "  "
			if i == m.typeCursor {
				cursor = accentStyle.Render("▸ ")
			}
			mark := "[ ]"
			if m.typeChecked[i] {
				mark = okStyle.Render("[x]")
			}
			body = append(body, cursor+mark+" "+valueStyle.Render(fmt.Sprintf("%-13s", c.Type))+dimStyle.Render(fmt.Sprintf("%8s configs", humanCount(c.Count))))
		}
		selected, total := 0, 0
		for i, c := range m.typeCounts {
			if m.typeChecked[i] {
				selected++
				total += c.Count
			}
		}
		body = append(body, "", labelStyle.Render(fmt.Sprintf("selected: %d type(s) · %s configs", selected, humanCount(total))))
		if m.typeErr != "" {
			body = append(body, "", errStyle.Render("✖ "+m.typeErr))
		}
	}

	lines := []string{
		m.header(w, accentStyle.Render("● TYPE FILTER"), "filter by config type · "+m.targetURL()),
		box("Config types", w, 0, body...),
	}
	if m.warning != "" {
		lines = append(lines, warnStyle.Render("⚠ "+clip(m.warning, inner-2)))
	}
	if m.typeLoading {
		lines = append(lines, hintStyle.Render("Ctrl+C = quit"))
	} else {
		lines = append(lines, hintStyle.Render("↑↓ = move · space = toggle · a = all · Enter = start run · Ctrl+C = quit"))
	}
	return strings.Join(lines, "\n")
}

// viewRunning renders the live mission-control screen.
func (m Model) viewRunning() string {
	w := m.frameWidth()

	leftW, rightW, stacked := columnWidths(w)
	left := m.statusLines(innerWidth(leftW))
	right := m.progressLines(innerWidth(rightW))

	lines := []string{
		m.header(w, accentStyle.Render("● RUNNING"), "mission control · "+m.targetURL()),
		joinColumns(leftW, rightW, stacked, "Status", left, "Progress", right),
		m.metricRow(w),
		box("Live probes", w, 0, m.probeLines()...),
		box("Live results", w, 0, m.logLines()...),
	}
	if m.warning != "" {
		lines = append(lines, warnStyle.Render("⚠ "+clip(m.warning, innerWidth(w)-2)))
	}
	if m.stopping {
		lines = append(lines, hintStyle.Render("stopping — saving partial results, the summary follows…"))
	} else {
		lines = append(lines, hintStyle.Render("Ctrl+C / q = stop and save partial results"))
	}
	return strings.Join(lines, "\n")
}

// statusLines builds the left panel of the running dashboard.
func (m Model) statusLines(contentW int) []string {
	state := "▌ RUNNING "
	if m.stopping {
		state = "▌ STOPPING "
	}
	return []string{
		accentStyle.Render(state) + m.spinner.View(),
		"",
		accentStyle.Render(fmt.Sprintf("%d / %d", m.tested, m.total)) + "  " + labelStyle.Render("CONFIGS"),
		"",
		kv("TARGET", m.targetURL(), contentW),
		kv("WORKERS", fmt.Sprintf("%d", m.cfg.Workers), contentW),
		kv("TIMEOUT", m.cfg.Timeout.String(), contentW),
	}
}

// progressLines builds the right panel of the running dashboard.
func (m Model) progressLines(contentW int) []string {
	elapsed := m.elapsed
	if !m.start.IsZero() {
		elapsed = time.Since(m.start)
	}
	pct := 0.0
	if m.total > 0 {
		pct = float64(m.tested) / float64(m.total)
	}
	barW := contentW - 7
	if barW < 8 {
		barW = 8
	}
	return []string{
		progressBar(pct, barW) + "  " + accentStyle.Render(fmt.Sprintf("%3d%%", int(pct*100))),
		"",
		kv("SUCCESS", fmt.Sprintf("%d", m.succeeded), contentW),
		kv("FAILED", fmt.Sprintf("%d", m.failed), contentW),
		kv("ELAPSED", humanDuration(elapsed), contentW),
		kv("SAVED", fmt.Sprintf("%d", len(m.links)), contentW),
	}
}

// viewDone renders the completed-run dashboard.
func (m Model) viewDone() string {
	w := m.frameWidth()

	leftW, rightW, stacked := columnWidths(w)
	left := m.resultLines(innerWidth(leftW))
	right := m.breakdownLines(innerWidth(rightW))

	lines := []string{
		m.header(w, okStyle.Render("✔ COMPLETE"), "run finished · "+m.targetURL()),
		joinColumns(leftW, rightW, stacked, "Result", left, "Breakdown", right),
		m.metricRow(w),
		box("Share", w, 0, m.shareLines()...),
	}
	if m.speedBoxVisible() {
		lines = append(lines, box("Speed test", w, 0, m.speedLines()...))
	}
	lines = append(lines, hintStyle.Render(m.footerHint()))
	return strings.Join(lines, "\n")
}

// resultLines builds the left panel of the done dashboard.
func (m Model) resultLines(contentW int) []string {
	saved := "no results file (interrupted)"
	if m.savedFile != "" {
		saved = m.savedFile
	} else if m.notice != "" {
		saved = "none"
	}
	return []string{
		okStyle.Render("✔ COMPLETE"),
		"",
		okStyle.Render(fmt.Sprintf("%d / %d", m.succeeded, m.tested)) + "  " + labelStyle.Render("HEALTHY"),
		"",
		kv("TARGET", m.targetURL(), contentW),
		kv("SAVED", saved, contentW),
	}
}

// breakdownLines builds the right panel of the done dashboard.
func (m Model) breakdownLines(contentW int) []string {
	frac := m.successFraction()
	barW := contentW - 7
	if barW < 8 {
		barW = 8
	}
	return []string{
		progressBar(frac, barW) + "  " + okStyle.Render(fmt.Sprintf("%3d%%", int(frac*100))),
		"",
		kv("SUCCESS", fmt.Sprintf("%d", m.succeeded), contentW),
		kv("FAILED", fmt.Sprintf("%d", m.failed), contentW),
		kv("ELAPSED", humanDuration(m.elapsed), contentW),
		kv("LINKS", fmt.Sprintf("%d", len(m.links)), contentW),
	}
}

// metricCardsRow lays out four stat cards in one row, or a 2x2 grid on narrow
// terminals.
func metricCardsRow(w int, cards [4]struct {
	label string
	value string
	style lipgloss.Style
}) string {
	if w < twoColumnMin {
		cw := (w - 1) / 2
		row1 := lipgloss.JoinHorizontal(lipgloss.Top,
			metricCard(cards[0].label, cards[0].value, cw, cards[0].style), " ",
			metricCard(cards[1].label, cards[1].value, cw, cards[1].style))
		row2 := lipgloss.JoinHorizontal(lipgloss.Top,
			metricCard(cards[2].label, cards[2].value, cw, cards[2].style), " ",
			metricCard(cards[3].label, cards[3].value, cw, cards[3].style))
		return lipgloss.JoinVertical(lipgloss.Left, row1, row2)
	}
	cw := (w - 3) / 4
	return lipgloss.JoinHorizontal(lipgloss.Top,
		metricCard(cards[0].label, cards[0].value, cw, cards[0].style), " ",
		metricCard(cards[1].label, cards[1].value, cw, cards[1].style), " ",
		metricCard(cards[2].label, cards[2].value, cw, cards[2].style), " ",
		metricCard(cards[3].label, cards[3].value, cw, cards[3].style))
}

// metricRow renders the four stat cards shown on the running and done screens.
func (m Model) metricRow(w int) string {
	elapsed := m.elapsed
	if m.screen == ScreenRunning && !m.start.IsZero() {
		elapsed = time.Since(m.start)
	}
	return metricCardsRow(w, [4]struct {
		label string
		value string
		style lipgloss.Style
	}{
		{"Elapsed", humanDuration(elapsed), accentStyle},
		{"Workers", fmt.Sprintf("%d", m.cfg.Workers), accentStyle},
		{"Success", fmt.Sprintf("%d", m.succeeded), okStyle},
		{"Failed", fmt.Sprintf("%d", m.failed), errStyle},
	})
}

// speedMetricRow renders the speed-running stat cards: chosen download/upload
// payload sizes and the success/failure counters.
func (m Model) speedMetricRow(w int) string {
	return metricCardsRow(w, [4]struct {
		label string
		value string
		style lipgloss.Style
	}{
		{"Down", tester.FormatByteSize(m.speedDownBytes), accentStyle},
		{"Up", tester.FormatByteSize(m.speedUpBytes), accentStyle},
		{"Success", fmt.Sprintf("%d", m.speedSucceeded), okStyle},
		{"Failed", fmt.Sprintf("%d", m.speedFailed), errStyle},
	})
}

// logLines returns the live result rows, or a placeholder before the first one.
func (m Model) logLines() []string {
	if len(m.recent) == 0 {
		return []string{dimStyle.Render("waiting for the first healthy configuration…")}
	}
	out := make([]string, 0, len(m.recent))
	for _, entry := range m.recent {
		out = append(out, entry.line)
	}
	return out
}

// probeLines returns the recent live probe rows, or a placeholder before the
// first probe finishes.
func (m Model) probeLines() []string {
	if len(m.probeRecent) == 0 {
		return []string{dimStyle.Render("waiting for the first probe…")}
	}
	out := make([]string, 0, len(m.probeRecent))
	out = append(out, m.probeRecent...)
	return out
}

// speedBoxVisible reports whether the done screen should render the speed
// test panel: it is shown while the offer is pending, when a test was
// unavailable, and after a speed test produced a summary.
func (m Model) speedBoxVisible() bool {
	return m.doneStage == DoneStageSpeedOffer || m.speedNotice != "" || m.speedSummary != nil
}

// speedLines renders the done-screen speed test panel.
func (m Model) speedLines() []string {
	var lines []string
	if m.doneStage == DoneStageSpeedOffer {
		lines = append(lines, valueStyle.Render(speedOfferPrompt)+dimStyle.Render("(y = choose sizes and test · any other key = skip · q = quit)"))
	}
	if m.speedNotice != "" {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, warnStyle.Render("⚠ "+m.speedNotice))
	}
	if s := m.speedSummary; s != nil {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		switch {
		case s.Notice != "":
			lines = append(lines, errStyle.Render("✖ "+s.Notice))
		case s.Canceled:
			lines = append(lines, warnStyle.Render("■ speed test stopped — partial results saved"))
		default:
			lines = append(lines, okStyle.Render(fmt.Sprintf("✔ speed test complete: %d/%d succeeded", s.Success, s.Tested)))
		}
		contentW := innerWidth(m.frameWidth())
		lines = append(lines, kv("DOWN", tester.FormatByteSize(s.DownloadBytes), contentW))
		lines = append(lines, kv("UP", tester.FormatByteSize(s.UploadBytes), contentW))
		lines = append(lines, kv("FAILED", fmt.Sprintf("%d", s.Failed), contentW))
		lines = append(lines, kv("ELAPSED", humanDuration(s.Elapsed), contentW))
		if s.ResultsFile != "" {
			lines = append(lines, kv("RESULTS", s.ResultsFile, contentW))
		}
		if s.DetailsFile != "" {
			lines = append(lines, kv("DETAILS", s.DetailsFile, contentW))
		}
		if m.speedPasteLink != "" {
			lines = append(lines, kv("PASTE", m.speedPasteLink, contentW))
		}
	}
	return lines
}

// speedResultLine renders one sanitized live speed-result row.
func (m Model) speedResultLine(res types.SpeedResult) string {
	if res.Success {
		return okStyle.Render("✓ ") +
			valueStyle.Render(fmt.Sprintf("%-10s", res.Config.Protocol)) +
			dimStyle.Render(res.Config.Target()) + "  " +
			softStyle.Render(fmt.Sprintf("↓ %.2f Mbps  ↑ %.2f Mbps", res.DownloadSpeedBps*8/1e6, res.UploadSpeedBps*8/1e6)) + "  " +
			dimStyle.Render(fmt.Sprintf("%d B / %d B", res.DownloadBytes, res.UploadBytes))
	}
	var parts []string
	if res.DownloadSuccess {
		parts = append(parts, fmt.Sprintf("↓ %.2f Mbps", res.DownloadSpeedBps*8/1e6))
	} else {
		reason := res.DownloadError
		if reason == "" {
			reason = "failed"
		}
		parts = append(parts, "down: "+reason)
	}
	if res.UploadSuccess {
		parts = append(parts, fmt.Sprintf("↑ %.2f Mbps", res.UploadSpeedBps*8/1e6))
	} else {
		reason := res.UploadError
		if reason == "" {
			reason = "failed"
		}
		parts = append(parts, "up: "+reason)
	}
	return errStyle.Render("✖ ") +
		valueStyle.Render(fmt.Sprintf("%-10s", res.Config.Protocol)) +
		dimStyle.Render(res.Config.Target()) + "  " +
		errStyle.Render(strings.Join(parts, "; "))
}

// speedElapsedNow returns live elapsed time while running, or the stored
// elapsed duration otherwise.
func (m Model) speedElapsedNow() time.Duration {
	if m.screen == ScreenSpeedRunning && !m.speedStart.IsZero() {
		return time.Since(m.speedStart)
	}
	return m.speedElapsed
}

// viewSpeedInput renders the two payload size inputs for the post-run speed
// test.
func (m Model) viewSpeedInput() string {
	w := m.frameWidth()
	inner := innerWidth(w)

	downTarget := strings.TrimSpace(m.opts.SpeedDownURL)
	if downTarget == "" {
		downTarget = "auto (Cloudflare)"
	}
	upTarget := strings.TrimSpace(m.opts.SpeedUpURL)
	if upTarget == "" {
		upTarget = "auto (Cloudflare)"
	}

	var fields []string
	for i, label := range []string{"Download size", "Upload size"} {
		var view string
		if i < len(m.speedInputs) {
			view = m.speedInputs[i].View()
		}
		cursor := "  "
		if i == m.speedFocus {
			cursor = accentStyle.Render("▸ ")
		}
		fields = append(fields, cursor+labelStyle.Render(fmt.Sprintf("%-16s", label))+view)
	}
	fields = append(fields, "", hintStyle.Render(clip(fmt.Sprintf("max download %s · max upload %s · blank = default",
		tester.FormatByteSize(tester.MaxSpeedDownloadBytes), tester.FormatByteSize(tester.MaxSpeedUploadBytes)), inner)))
	if m.speedInputErr != "" {
		fields = append(fields, "", errStyle.Render("✖ "+clip(m.speedInputErr, inner-2)))
	}

	lines := []string{
		m.header(w, accentStyle.Render("● SPEED TEST"), "choose download/upload sizes · "+m.targetURL()),
		box("Destination", w, 0,
			kv("TARGET", m.targetURL(), inner),
			kv("DOWN URL", downTarget, inner),
			kv("UP URL", upTarget, inner),
			kv("LINKS", fmt.Sprintf("%d saved", len(m.links)), inner),
		),
		box("Payload sizes", w, 0, fields...),
		hintStyle.Render("Tab = switch field · Enter = start speed test · Esc = back · Ctrl+C = quit"),
	}
	return strings.Join(lines, "\n")
}

// viewSpeedRunning renders the live speed-test dashboard.
func (m Model) viewSpeedRunning() string {
	w := m.frameWidth()

	leftW, rightW, stacked := columnWidths(w)
	left := m.speedStatusLines(innerWidth(leftW))
	right := m.speedProgressLines(innerWidth(rightW))

	lines := []string{
		m.header(w, accentStyle.Render("● SPEED TEST"), "testing saved links · "+m.targetURL()),
		joinColumns(leftW, rightW, stacked, "Status", left, "Progress", right),
		m.speedMetricRow(w),
		box("Live speed results", w, 0, m.speedLogLines()...),
	}
	if m.speedStopping {
		lines = append(lines, hintStyle.Render("stopping speed test — saving partial results, the summary follows…"))
	} else {
		lines = append(lines, hintStyle.Render("q / Ctrl+C = stop speed test and save partial results"))
	}
	return strings.Join(lines, "\n")
}

// speedStatusLines builds the left panel of the speed-running dashboard.
func (m Model) speedStatusLines(contentW int) []string {
	state := "▌ SPEED TEST "
	if m.speedStopping {
		state = "▌ STOPPING "
	}
	return []string{
		accentStyle.Render(state) + m.spinner.View(),
		"",
		accentStyle.Render(fmt.Sprintf("%d / %d", m.speedTested, m.speedTotal)) + "  " + labelStyle.Render("LINKS"),
		"",
		kv("TARGET", m.targetURL(), contentW),
		kv("DOWN", m.speedDownURL, contentW),
		kv("UP", m.speedUpURL, contentW),
		kv("WORKERS", fmt.Sprintf("%d", m.cfg.Workers), contentW),
	}
}

// speedProgressLines builds the right panel of the speed-running dashboard.
func (m Model) speedProgressLines(contentW int) []string {
	pct := 0.0
	if m.speedTotal > 0 {
		pct = float64(m.speedTested) / float64(m.speedTotal)
	}
	barW := contentW - 7
	if barW < 8 {
		barW = 8
	}
	return []string{
		progressBar(pct, barW) + "  " + accentStyle.Render(fmt.Sprintf("%3d%%", int(pct*100))),
		"",
		kv("SUCCESS", fmt.Sprintf("%d", m.speedSucceeded), contentW),
		kv("FAILED", fmt.Sprintf("%d", m.speedFailed), contentW),
		kv("ELAPSED", humanDuration(m.speedElapsedNow()), contentW),
		kv("DOWN", tester.FormatByteSize(m.speedDownBytes), contentW),
		kv("UP", tester.FormatByteSize(m.speedUpBytes), contentW),
	}
}

// speedLogLines returns the live speed result rows with a placeholder before
// the first result arrives.
func (m Model) speedLogLines() []string {
	if len(m.speedRecent) == 0 {
		return []string{dimStyle.Render("waiting for the first speed result…")}
	}
	out := make([]string, 0, len(m.speedRecent))
	out = append(out, m.speedRecent...)
	return out
}

// shareLines renders the done-screen paste/notice panel. The exact prompt
// strings are preserved so the CLI and TUI stay in sync.
func (m Model) shareLines() []string {
	var lines []string
	switch {
	case m.pasteUploading:
		lines = append(lines, accentStyle.Render("↑ Uploading results..."))
	case m.pastePrompt && m.pasteRetry:
		lines = append(lines, errStyle.Render("✖ "+m.pasteErr))
		lines = append(lines, "", warnStyle.Render(paste.RetryPrompt)+dimStyle.Render("(y = retry · any other key = give up · q = quit)"))
	case m.pastePrompt:
		lines = append(lines, valueStyle.Render(paste.PromptFor(m.opts.PasteEndpoint))+dimStyle.Render("(y = upload · any other key = skip · q = quit)"))
	case m.pasteLink != "":
		lines = append(lines, okStyle.Render("✔ paste link: ")+valueStyle.Render(m.pasteLink))
	default:
		lines = append(lines, dimStyle.Render("result links stay on this machine"))
	}
	if m.notice != "" {
		lines = append(lines, "", dimStyle.Render(m.notice))
	}
	return lines
}

// successFraction is the share of tested configs that were healthy (0..1).
func (m Model) successFraction() float64 {
	if m.tested <= 0 {
		return 0
	}
	return float64(m.succeeded) / float64(m.tested)
}

// footerHint advertises the keys that are valid on the done screen.
func (m Model) footerHint() string {
	switch {
	case m.pastePrompt && m.pasteRetry:
		return "y = retry upload · any other key = give up · q = quit"
	case m.pastePrompt:
		return "y = upload · any other key = skip · q = quit"
	case m.doneStage == DoneStageSpeedOffer:
		return "y = choose sizes and test · any other key = skip · q = quit"
	default:
		return "Enter = new run · q = quit"
	}
}

// sourceLine tells the form where the subscription sources of the next run come
// from, so the question answered before the UI started stays visible.
func (m Model) sourceLine() string {
	if m.opts.FetchMode != subscription.FetchCache {
		return "sources: fresh download from the subscription URLs"
	}
	if m.opts.CacheDir == "" {
		return "sources: cached subscription files"
	}
	return "sources: cached files in " + m.opts.CacheDir
}
