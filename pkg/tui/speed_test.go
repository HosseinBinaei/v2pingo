package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"v2pingo/pkg/paste"
	"v2pingo/pkg/tester"
	"v2pingo/pkg/types"
)

func savedSpeedModel(opts Options, target string, links []string) Model {
	m := NewModel([]string{"https://a.com/s"}, target, 20, 15*time.Second)
	m.cfg = FormConfig{
		Subs:      []string{"https://a.com/s"},
		TargetURL: target,
		Workers:   20,
		Timeout:   15 * time.Second,
	}
	m.opts = opts
	m.screen = ScreenRunning
	msg := DoneMsg{
		Tested:    4,
		Success:   2,
		Failed:    2,
		SavedFile: "results/x.md",
		Elapsed:   time.Second,
	}
	if links != nil {
		msg.Links = links
	}
	next, _ := m.Update(msg)
	return next.(Model)
}

func defaultSpeedLinks() []string {
	return []string{"vless://a#1", "ss://b#2"}
}

func speedInputModel(t *testing.T, opts Options, target string) Model {
	t.Helper()
	if !opts.SpeedTest {
		opts.SpeedTest = true
	}
	m := savedSpeedModel(opts, target, defaultSpeedLinks())
	next, _ := m.Update(key("y"))
	got := next.(Model)
	if got.screen != ScreenSpeedInput {
		t.Fatalf("expected speed size input screen, got screen=%v notice=%q", got.screen, got.speedNotice)
	}
	return got
}

func TestModel_SpeedOfferComesAfterPasteDecision(t *testing.T) {
	t.Run("paste disabled offers immediately", func(t *testing.T) {
		m := savedSpeedModel(Options{AskPaste: false, SpeedTest: true}, "https://cloudflare.com", defaultSpeedLinks())
		if m.doneStage != DoneStageSpeedOffer || m.pastePrompt {
			t.Fatalf("expected speed offer without paste prompt, got stage=%v pastePrompt=%v", m.doneStage, m.pastePrompt)
		}
		if view := m.View(); !strings.Contains(view, speedOfferPrompt) {
			t.Fatalf("expected speed offer prompt in done view, got:\n%s", view)
		}
	})

	t.Run("paste skipped then offer", func(t *testing.T) {
		m := savedSpeedModel(Options{AskPaste: true, SpeedTest: true}, "https://cloudflare.com", defaultSpeedLinks())
		if m.doneStage != DoneStagePastePrompt || !m.pastePrompt {
			t.Fatalf("expected pending paste prompt first, got stage=%v pastePrompt=%v", m.doneStage, m.pastePrompt)
		}
		if view := m.View(); strings.Contains(view, speedOfferPrompt) {
			t.Fatalf("speed offer must not appear before the paste prompt is resolved:\n%s", view)
		}
		next, cmd := m.Update(key("n"))
		got := next.(Model)
		if cmd != nil {
			t.Fatal("skipping paste must not emit a command")
		}
		if got.pastePrompt || got.doneStage != DoneStageSpeedOffer {
			t.Fatalf("declining paste must advance to speed offer, got stage=%v pastePrompt=%v", got.doneStage, got.pastePrompt)
		}
		if !strings.Contains(got.notice, "paste upload skipped") {
			t.Fatalf("expected paste skip notice preserved, got %q", got.notice)
		}
		if view := got.View(); !strings.Contains(view, speedOfferPrompt) {
			t.Fatalf("expected speed offer prompt after paste skip, got:\n%s", view)
		}
	})

	t.Run("paste uploaded then offer", func(t *testing.T) {
		m := savedSpeedModel(Options{AskPaste: true, SpeedTest: true}, "https://cloudflare.com", defaultSpeedLinks())
		uploading, cmd := m.Update(key("y"))
		if cmd == nil || uploading.(Model).doneStage != DoneStagePasteUploading {
			t.Fatalf("y on paste prompt must start upload, got stage=%v cmd=%v", uploading.(Model).doneStage, cmd != nil)
		}
		next, _ := uploading.(Model).Update(PasteDoneMsg{Link: "https://paste.rs/abc"})
		got := next.(Model)
		if got.doneStage != DoneStageSpeedOffer {
			t.Fatalf("expected speed offer after paste upload completes, got stage=%v", got.doneStage)
		}
		view := got.View()
		for _, want := range []string{"https://paste.rs/abc", speedOfferPrompt} {
			if !strings.Contains(view, want) {
				t.Errorf("done view missing %q:\n%s", want, view)
			}
		}
	})

	t.Run("paste failure retry then offer", func(t *testing.T) {
		m := savedSpeedModel(Options{AskPaste: true, SpeedTest: true}, "https://cloudflare.com", defaultSpeedLinks())
		uploading, _ := m.Update(key("y"))
		failed, _ := uploading.(Model).Update(PasteDoneMsg{Err: errTestBoom{}})
		res := failed.(Model)
		if res.doneStage != DoneStagePasteRetry || !res.pastePrompt || !res.pasteRetry {
			t.Fatalf("failed paste must show retry prompt, got stage=%v prompt=%v retry=%v", res.doneStage, res.pastePrompt, res.pasteRetry)
		}
		if view := res.View(); strings.Contains(view, speedOfferPrompt) {
			t.Fatalf("speed offer must wait until retry decision:\n%s", view)
		}
		declined, cmd := res.Update(key("n"))
		if cmd != nil {
			t.Fatal("declining retry must not emit a command")
		}
		got := declined.(Model)
		if got.doneStage != DoneStageSpeedOffer || got.pastePrompt || got.pasteRetry {
			t.Fatalf("declining retry must advance to speed offer, got stage=%v prompt=%v retry=%v", got.doneStage, got.pastePrompt, got.pasteRetry)
		}
		if !strings.Contains(got.notice, "boom") {
			t.Fatalf("expected failure notice preserved, got %q", got.notice)
		}
		if !strings.Contains(got.View(), speedOfferPrompt) {
			t.Fatalf("expected speed offer in view:\n%s", got.View())
		}
	})
}

type errTestBoom struct{}

func (errTestBoom) Error() string { return "boom" }

func TestModel_NoSpeedOfferWithoutSavedHealthyLinksOrWhenDisabled(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		msg  DoneMsg
	}{
		{"no saved file", Options{SpeedTest: true}, DoneMsg{SavedFile: "", Links: defaultSpeedLinks()}},
		{"no links", Options{SpeedTest: true}, DoneMsg{SavedFile: "results/x.md", Links: nil}},
		{"no valid configs", Options{SpeedTest: true}, DoneMsg{Notice: "No valid configs"}},
		{"speed disabled", Options{SpeedTest: false}, DoneMsg{SavedFile: "results/x.md", Links: defaultSpeedLinks()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := NewModel([]string{"https://a.com/s"}, "https://cloudflare.com", 20, 15*time.Second)
			m.opts = tc.opts
			m.screen = ScreenRunning
			next, _ := m.Update(tc.msg)
			got := next.(Model)
			if got.doneStage != DoneStageIdle {
				t.Fatalf("case %q must not offer speed test, got stage=%v", tc.name, got.doneStage)
			}
			if view := got.View(); strings.Contains(view, speedOfferPrompt) || strings.Contains(view, "SPEED TEST") {
				t.Fatalf("case %q must not render speed panel:\n%s", tc.name, view)
			}
		})
	}
}

func TestModel_SpeedOfferKeysAndEnterGuard(t *testing.T) {
	for _, answer := range []string{"n", "N", "x", " ", "enter"} {
		m := savedSpeedModel(Options{AskPaste: false, SpeedTest: true}, "https://cloudflare.com", defaultSpeedLinks())
		next, cmd := m.Update(key(answer))
		got := next.(Model)
		if cmd != nil {
			t.Errorf("answer %q must not emit a command", answer)
		}
		if got.screen != ScreenDone || got.doneStage != DoneStageIdle {
			t.Errorf("answer %q must stay on done and clear offer, got screen=%v stage=%v", answer, got.screen, got.doneStage)
		}
		if got.speedSummary != nil || got.speedNotice != "" {
			t.Errorf("answer %q must not start or complete a speed test", answer)
		}
		if view := got.View(); strings.Contains(view, speedOfferPrompt) {
			t.Errorf("answer %q must hide speed offer:\n%s", answer, view)
		}
		// Enter only starts a new run after the offer has been answered.
		again, _ := got.Update(key("enter"))
		if again.(Model).screen != ScreenForm {
			t.Errorf("answer %q then Enter must open a new run form, got %v", answer, again.(Model).screen)
		}
	}

	for _, quitKey := range []string{"q", "ctrl+c"} {
		m := savedSpeedModel(Options{AskPaste: false, SpeedTest: true}, "https://cloudflare.com", defaultSpeedLinks())
		_, cmd := m.Update(key(quitKey))
		if cmd == nil {
			t.Fatalf("%s must quit while speed offer is pending", quitKey)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("%s must return tea.QuitMsg, got %T", quitKey, cmd())
		}
	}
}

func TestModel_SpeedOfferTargetResolution(t *testing.T) {
	t.Run("cloudflare target auto endpoints with default sizes", func(t *testing.T) {
		m := speedInputModel(t, Options{}, "https://cloudflare.com")
		view := m.View()
		for _, want := range []string{"SPEED TEST", "1MB", "256KB", "https://cloudflare.com", "Download size", "Upload size"} {
			if !strings.Contains(view, want) {
				t.Errorf("speed input view missing %q:\n%s", want, view)
			}
		}
		started, cmd := m.Update(key("enter"))
		got := started.(Model)
		if got.screen != ScreenSpeedRunning || cmd == nil {
			t.Fatalf("Enter must start speed test, got screen=%v cmd=%v", got.screen, cmd != nil)
		}
		msg, ok := cmd().(StartSpeedMsg)
		if !ok {
			t.Fatalf("expected StartSpeedMsg, got %T", cmd())
		}
		wantDown := "https://speed.cloudflare.com/__down?bytes=1048576"
		if msg.DownloadURL != wantDown || msg.UploadURL != "https://speed.cloudflare.com/__up" {
			t.Fatalf("unexpected Cloudflare speed URLs: %+v", msg)
		}
		if msg.DownloadBytes != 1<<20 || msg.UploadBytes != 256<<10 {
			t.Fatalf("unexpected default payload sizes: %+v", msg)
		}
	})

	t.Run("custom sizes are used in cloudflare download URL", func(t *testing.T) {
		m := speedInputModel(t, Options{}, "https://cp.cloudflare.com/generate_204")
		m.speedInputs[0].SetValue("2MB")
		m.speedInputs[1].SetValue("512KB")
		started, cmd := m.Update(key("enter"))
		if started.(Model).screen != ScreenSpeedRunning || cmd == nil {
			t.Fatalf("expected speed test start, got screen=%v cmd=%v", started.(Model).screen, cmd != nil)
		}
		msg := cmd().(StartSpeedMsg)
		if msg.DownloadURL != "https://speed.cloudflare.com/__down?bytes=2097152" || msg.UploadURL != "https://speed.cloudflare.com/__up" {
			t.Fatalf("unexpected auto URLs for chosen sizes: %+v", msg)
		}
		if msg.DownloadBytes != 2<<20 || msg.UploadBytes != 512<<10 {
			t.Fatalf("unexpected chosen sizes: %+v", msg)
		}
	})

	t.Run("explicit overrides on custom target", func(t *testing.T) {
		m := speedInputModel(t, Options{
			SpeedDownURL: "https://down.example/d",
			SpeedUpURL:   "https://up.example/u",
		}, "https://example.com")
		started, cmd := m.Update(key("enter"))
		if started.(Model).screen != ScreenSpeedRunning || cmd == nil {
			t.Fatalf("explicit speed URLs must start test, got screen=%v cmd=%v", started.(Model).screen, cmd != nil)
		}
		msg := cmd().(StartSpeedMsg)
		if msg.DownloadURL != "https://down.example/d" || msg.UploadURL != "https://up.example/u" {
			t.Fatalf("explicit overrides must win, got %+v", msg)
		}
	})

	t.Run("custom target without overrides shows clear notice", func(t *testing.T) {
		m := savedSpeedModel(Options{SpeedTest: true}, "https://example.com", defaultSpeedLinks())
		next, cmd := m.Update(key("y"))
		got := next.(Model)
		if cmd != nil {
			t.Fatal("unavailable speed test must not emit a command")
		}
		if got.screen != ScreenDone || got.doneStage != DoneStageIdle {
			t.Fatalf("unavailable speed test must stay on done, got screen=%v stage=%v", got.screen, got.doneStage)
		}
		for _, want := range []string{"-speed-down-url", "-speed-up-url"} {
			if !strings.Contains(got.speedNotice, want) {
				t.Fatalf("expected unavailable notice to mention %s, got %q", want, got.speedNotice)
			}
		}
		if view := got.View(); !strings.Contains(view, "-speed-down-url") || !strings.Contains(view, "-speed-up-url") {
			t.Fatalf("expected unavailable notice in done view:\n%s", view)
		}
	})

	t.Run("custom target with only upload override names missing download flag", func(t *testing.T) {
		m := savedSpeedModel(Options{SpeedTest: true, SpeedUpURL: "https://up.example/u"}, "https://example.com", defaultSpeedLinks())
		next, _ := m.Update(key("y"))
		got := next.(Model)
		if !strings.Contains(got.speedNotice, "-speed-down-url") {
			t.Fatalf("expected missing download URL notice, got %q", got.speedNotice)
		}
		if got.screen != ScreenDone {
			t.Fatalf("expected stay on done, got screen=%v", got.screen)
		}
	})
}

func TestModel_SpeedInputValidationKeysAndDefaults(t *testing.T) {
	t.Run("invalid download size re-prompts", func(t *testing.T) {
		m := speedInputModel(t, Options{}, "https://cloudflare.com")
		m.speedInputs[0].SetValue("bogus")
		next, cmd := m.Update(key("enter"))
		got := next.(Model)
		if cmd != nil || got.screen != ScreenSpeedInput || got.speedInputErr == "" {
			t.Fatalf("invalid download size must stay with error, got screen=%v err=%q cmd=%v", got.screen, got.speedInputErr, cmd != nil)
		}
		if view := got.View(); !strings.Contains(view, "invalid download size") {
			t.Fatalf("expected validation error in view:\n%s", view)
		}
	})

	t.Run("download above max rejected", func(t *testing.T) {
		m := speedInputModel(t, Options{}, "https://cloudflare.com")
		m.speedInputs[0].SetValue("65MB")
		next, cmd := m.Update(key("enter"))
		got := next.(Model)
		if cmd != nil || got.screen != ScreenSpeedInput || !strings.Contains(got.speedInputErr, "at most 64MB") {
			t.Fatalf("oversized download must be rejected, got screen=%v err=%q cmd=%v", got.screen, got.speedInputErr, cmd != nil)
		}
	})

	t.Run("upload validation uses upload cap", func(t *testing.T) {
		m := speedInputModel(t, Options{}, "https://cloudflare.com")
		m.speedInputs[1].SetValue("17MB")
		next, cmd := m.Update(key("enter"))
		got := next.(Model)
		if cmd != nil || got.screen != ScreenSpeedInput || !strings.Contains(got.speedInputErr, "at most 16MB") {
			t.Fatalf("oversized upload must be rejected, got screen=%v err=%q cmd=%v", got.screen, got.speedInputErr, cmd != nil)
		}
	})

	t.Run("blank inputs use defaults", func(t *testing.T) {
		m := speedInputModel(t, Options{}, "https://cloudflare.com")
		m.speedInputs[0].SetValue("")
		m.speedInputs[1].SetValue("")
		started, cmd := m.Update(key("enter"))
		if started.(Model).screen != ScreenSpeedRunning || cmd == nil {
			t.Fatalf("blank inputs must use defaults and start, got screen=%v cmd=%v", started.(Model).screen, cmd != nil)
		}
		msg := cmd().(StartSpeedMsg)
		if msg.DownloadBytes != tester.DefaultSpeedDownloadBytes || msg.UploadBytes != tester.DefaultSpeedUploadBytes {
			t.Fatalf("blank inputs must use default sizes, got %+v", msg)
		}
	})

	t.Run("tab switches focus and esc returns to done", func(t *testing.T) {
		m := speedInputModel(t, Options{}, "https://cloudflare.com")
		tabbed, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
		if got := tabbed.(Model); got.speedFocus != 1 || got.screen != ScreenSpeedInput {
			t.Fatalf("Tab must focus upload input, got focus=%d screen=%v", got.speedFocus, got.screen)
		}
		back, _ := tabbed.(Model).Update(tea.KeyMsg{Type: tea.KeyTab})
		if got := back.(Model); got.speedFocus != 0 {
			t.Fatalf("Tab must wrap focus back to download input, got %d", got.speedFocus)
		}
		escaped, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if cmd != nil || escaped.(Model).screen != ScreenDone || escaped.(Model).doneStage != DoneStageIdle {
			t.Fatalf("Esc must return to done idle, got screen=%v stage=%v cmd=%v", escaped.(Model).screen, escaped.(Model).doneStage, cmd != nil)
		}
	})

	t.Run("ctrl+c quits input screen", func(t *testing.T) {
		m := speedInputModel(t, Options{}, "https://cloudflare.com")
		_, cmd := m.Update(key("ctrl+c"))
		if cmd == nil {
			t.Fatal("Ctrl+C must quit")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("Ctrl+C must return tea.QuitMsg, got %T", cmd())
		}
	})
}

func TestModel_SpeedRunningResultsSummaryAndNewRun(t *testing.T) {
	m := speedInputModel(t, Options{}, "https://cloudflare.com")
	started, _ := m.Update(key("enter"))
	running := started.(Model)

	next, _ := running.Update(SpeedTotalMsg{Total: 2})
	totaled := next.(Model)
	if totaled.speedTotal != 2 {
		t.Fatalf("expected speed total 2, got %d", totaled.speedTotal)
	}

	successRes := types.SpeedResult{
		Config:           types.ProxyConfig{Index: 1, Protocol: "vless", Host: "1.2.3.4", Port: 443, RawLink: "vless://secret@1.2.3.4:443#x"},
		Success:          true,
		DownloadSuccess:  true,
		DownloadBytes:    1 << 20,
		DownloadSpeedBps: 250000,
		DownloadDuration: 400 * time.Millisecond,
		UploadSuccess:    true,
		UploadBytes:      256 << 10,
		UploadSpeedBps:   100000,
		UploadDuration:   200 * time.Millisecond,
	}
	next, _ = totaled.Update(SpeedResultMsg{Res: successRes})
	partial := next.(Model)
	if partial.speedTested != 1 || partial.speedSucceeded != 1 || partial.speedFailed != 0 {
		t.Fatalf("unexpected counters after first speed result: %+v", partial)
	}
	view := partial.View()
	for _, want := range []string{"2.00 Mbps", "0.80 Mbps", "1.2.3.4:443", "1MB", "256KB"} {
		if !strings.Contains(view, want) {
			t.Errorf("live speed view missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "secret") || strings.Contains(view, "vless://") {
		t.Errorf("live speed view must not leak raw links/credentials:\n%s", view)
	}

	failRes := types.SpeedResult{
		Config:           types.ProxyConfig{Index: 2, Protocol: "ss", Host: "5.6.7.8", Port: 8388, RawLink: "ss://secret@5.6.7.8:8388#y"},
		DownloadSuccess:  true,
		DownloadBytes:    1024,
		DownloadSpeedBps: 125000,
		UploadError:      "upload: boom",
	}
	next, _ = partial.Update(SpeedResultMsg{Res: failRes})
	failedPartial := next.(Model)
	if failedPartial.speedTested != 2 || failedPartial.speedSucceeded != 1 || failedPartial.speedFailed != 1 {
		t.Fatalf("unexpected counters after second speed result: %+v", failedPartial)
	}
	if view := failedPartial.View(); !strings.Contains(view, "boom") || strings.Contains(view, "ss://secret") {
		t.Errorf("failed speed row must show error without raw link:\n%s", view)
	}

	doneMsg := SpeedDoneMsg{
		Tested:        2,
		Success:       1,
		Failed:        1,
		DownloadBytes: 1 << 20,
		UploadBytes:   256 << 10,
		ResultsFile:   "results/x.md.speed-1m-256k.md",
		DetailsFile:   "results/x.md.speed-1m-256k.details.md",
		Elapsed:       2 * time.Second,
	}
	next, _ = failedPartial.Update(doneMsg)
	done := next.(Model)
	if done.screen != ScreenDone || done.doneStage != DoneStageIdle || done.speedStopping {
		t.Fatalf("SpeedDoneMsg must return to idle done screen, got screen=%v stage=%v stopping=%v", done.screen, done.doneStage, done.speedStopping)
	}
	if done.speedSummary == nil {
		t.Fatal("expected speed summary to be stored")
	}
	if len(done.links) != len(defaultSpeedLinks()) {
		t.Fatalf("speed test must not modify saved links, got %v", done.links)
	}
	view = done.View()
	for _, want := range []string{
		"SPEED TEST",
		"1/2 succeeded",
		"1MB",
		"256KB",
		"results/x.md.speed-1m-256k.md",
		"results/x.md.speed-1m-256k.details.md",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("done view missing speed summary %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, speedOfferPrompt) {
		t.Fatalf("completed speed test must not re-offer itself:\n%s", view)
	}

	// Enter starts a fresh run and clears the previous speed summary state.
	next, _ = done.Update(key("enter"))
	fresh := next.(Model)
	if fresh.screen != ScreenForm || fresh.speedSummary != nil || fresh.speedElapsed != 0 || fresh.speedTested != 0 {
		t.Fatalf("new run must reset speed state, got screen=%v summary=%v elapsed=%v tested=%d", fresh.screen, fresh.speedSummary, fresh.speedElapsed, fresh.speedTested)
	}
}

func TestModel_SpeedRunningCancelAndStoppedSummary(t *testing.T) {
	cancelled := 0
	boundSpeedCancel = func() { cancelled++ }
	t.Cleanup(func() { boundSpeedCancel = nil })

	m := speedInputModel(t, Options{}, "https://cloudflare.com")
	started, _ := m.Update(key("enter"))
	running := started.(Model)

	next, cmd := running.Update(key("q"))
	stopping := next.(Model)
	if cmd != nil {
		t.Fatalf("cancelling speed test must not quit or emit a message, got cmd=%v", cmd != nil)
	}
	if stopping.screen != ScreenSpeedRunning || !stopping.speedStopping || cancelled != 1 {
		t.Fatalf("q must stop speed test once, got screen=%v stopping=%v cancelled=%d", stopping.screen, stopping.speedStopping, cancelled)
	}
	if view := stopping.View(); !strings.Contains(view, "STOPPING") || !strings.Contains(view, "stopping speed test") {
		t.Fatalf("expected stopping state in speed view:\n%s", view)
	}
	next, _ = stopping.Update(key("q"))
	next, _ = next.(Model).Update(key("ctrl+c"))
	if cancelled != 1 || !next.(Model).speedStopping {
		t.Fatalf("repeated cancel keys must be ignored, got cancelled=%d stopping=%v", cancelled, next.(Model).speedStopping)
	}

	next, _ = stopping.Update(SpeedDoneMsg{
		Tested:        1,
		Success:       1,
		Failed:        0,
		DownloadBytes: 1 << 20,
		UploadBytes:   256 << 10,
		ResultsFile:   "results/x.md.speed-1m-256k.md",
		DetailsFile:   "results/x.md.speed-1m-256k.details.md",
		Elapsed:       time.Second,
		Canceled:      true,
	})
	done := next.(Model)
	if done.screen != ScreenDone || done.speedStopping || done.speedSummary == nil || !done.speedSummary.Canceled {
		t.Fatalf("cancelled speed test must land on done with stopped summary, got screen=%v stopping=%v summary=%+v", done.screen, done.speedStopping, done.speedSummary)
	}
	if view := done.View(); !strings.Contains(view, "stopped") {
		t.Fatalf("expected stopped summary in done view:\n%s", view)
	}
}

func TestModel_SpeedOfferUsesPrefilledTargetWhenCfgUnset(t *testing.T) {
	m := NewModel([]string{"https://a.com/s"}, "https://cloudflare.com", 20, 15*time.Second)
	m.opts = Options{AskPaste: false, SpeedTest: true}
	m.screen = ScreenRunning
	next, _ := m.Update(DoneMsg{Tested: 1, Success: 1, SavedFile: "results/x.md", Links: defaultSpeedLinks()})
	offered := next.(Model)
	if offered.doneStage != DoneStageSpeedOffer {
		t.Fatalf("expected speed offer, got stage=%v", offered.doneStage)
	}
	selected, _ := offered.Update(key("y"))
	input := selected.(Model)
	if input.screen != ScreenSpeedInput {
		t.Fatalf("expected speed input screen, got screen=%v notice=%q", input.screen, input.speedNotice)
	}
	started, cmd := input.Update(key("enter"))
	if started.(Model).screen != ScreenSpeedRunning || cmd == nil {
		t.Fatalf("expected speed start, got screen=%v cmd=%v", started.(Model).screen, cmd != nil)
	}
	msg := cmd().(StartSpeedMsg)
	if msg.DownloadURL != "https://speed.cloudflare.com/__down?bytes=1048576" || msg.UploadURL != "https://speed.cloudflare.com/__up" {
		t.Fatalf("expected Cloudflare speed URLs from prefilled target, got %+v", msg)
	}
}

func TestModel_EnterIgnoredWhilePasteUploading(t *testing.T) {
	m := savedSpeedModel(Options{AskPaste: true, SpeedTest: true}, "https://cloudflare.com", defaultSpeedLinks())
	uploading, cmd := m.Update(key("y"))
	if cmd == nil {
		t.Fatal("expected paste upload command")
	}
	inFlight := uploading.(Model)
	if inFlight.doneStage != DoneStagePasteUploading || !inFlight.pasteUploading {
		t.Fatalf("expected paste uploading state, got stage=%v uploading=%v", inFlight.doneStage, inFlight.pasteUploading)
	}
	afterEnter, enterCmd := inFlight.Update(key("enter"))
	if enterCmd != nil || afterEnter.(Model).screen != ScreenDone {
		t.Fatalf("Enter during paste upload must not start a new run, got screen=%v cmd=%v", afterEnter.(Model).screen, enterCmd != nil)
	}
	done, _ := inFlight.Update(PasteDoneMsg{Link: "https://paste.rs/abc"})
	got := done.(Model)
	if got.doneStage != DoneStageSpeedOffer || !strings.Contains(got.View(), speedOfferPrompt) {
		t.Fatalf("expected speed offer after paste upload finishes, got stage=%v", got.doneStage)
	}
}

func TestModel_SpeedNeverStartedWhenCancelledBeforeStart(t *testing.T) {
	m := speedInputModel(t, Options{}, "https://cloudflare.com")
	started, cmd := m.Update(key("enter"))
	if cmd == nil {
		t.Fatal("expected StartSpeedMsg")
	}
	startMsg, ok := cmd().(StartSpeedMsg)
	if !ok {
		t.Fatalf("expected StartSpeedMsg, got %T", cmd())
	}
	running := started.(Model)
	running.speedStopping = true
	next, doneCmd := running.Update(StartSpeedMsg{
		DownloadURL:   startMsg.DownloadURL,
		UploadURL:     startMsg.UploadURL,
		DownloadBytes: startMsg.DownloadBytes,
		UploadBytes:   startMsg.UploadBytes,
	})
	if doneCmd == nil {
		t.Fatal("cancelled-before-start speed test must emit its final Done message")
	}
	msg, ok := doneCmd().(SpeedDoneMsg)
	if !ok {
		t.Fatalf("expected SpeedDoneMsg, got %T", doneCmd())
	}
	if msg.Notice != "speed test never started" || !msg.Canceled || msg.DownloadBytes != startMsg.DownloadBytes || msg.UploadBytes != startMsg.UploadBytes {
		t.Fatalf("unexpected never-started message %+v", msg)
	}
	applied, _ := next.(Model).Update(msg)
	done := applied.(Model)
	if done.screen != ScreenDone || done.speedSummary == nil || !strings.Contains(done.View(), "never started") {
		t.Fatalf("never-started speed test must show notice on done screen, got screen=%v summary=%+v view:\n%s", done.screen, done.speedSummary, done.View())
	}
}

// speedDoneModel drives a model through paste-skip, speed offer, size input
// and a finished speed test, returning the done model.
func speedDoneModel(t *testing.T, opts Options, msg SpeedDoneMsg) Model {
	t.Helper()
	if !opts.SpeedTest {
		opts.SpeedTest = true
	}
	m := savedSpeedModel(opts, "https://cloudflare.com", defaultSpeedLinks())
	if m.pastePrompt {
		next, _ := m.Update(key("n"))
		m = next.(Model)
	}
	offered, _ := m.Update(key("y"))
	started, _ := offered.(Model).Update(key("enter"))
	running := started.(Model)
	next, _ := running.Update(msg)
	return next.(Model)
}

func TestModel_SpeedDoneOffersPasteForSpeedResults(t *testing.T) {
	doneMsg := SpeedDoneMsg{
		Tested:        2,
		Success:       1,
		Failed:        1,
		DownloadBytes: 1 << 20,
		UploadBytes:   256 << 10,
		ResultsFile:   "results/x.md.speed-1m-256k.md",
		DetailsFile:   "results/x.md.speed-1m-256k.details.md",
		Elapsed:       time.Second,
	}
	done := speedDoneModel(t, Options{AskPaste: true, PasteEndpoint: "https://paste.example/"}, doneMsg)
	if done.screen != ScreenDone || done.doneStage != DoneStagePastePrompt || !done.pastePrompt {
		t.Fatalf("expected paste prompt for speed results, got screen=%v stage=%v prompt=%v", done.screen, done.doneStage, done.pastePrompt)
	}
	if !done.pasteForSpeed || done.pasteFile != doneMsg.ResultsFile {
		t.Fatalf("expected pending speed-results paste for %q, got forSpeed=%v file=%q", doneMsg.ResultsFile, done.pasteForSpeed, done.pasteFile)
	}
	if view := done.View(); !strings.Contains(view, paste.PromptFor("https://paste.example/")) {
		t.Fatalf("expected paste question for the custom endpoint in done view:\n%s", view)
	}

	uploading, cmd := done.Update(key("y"))
	if cmd == nil || !uploading.(Model).pasteUploading {
		t.Fatalf("y must start the speed-results paste, got cmd=%v uploading=%v", cmd != nil, uploading.(Model).pasteUploading)
	}
	next, _ := uploading.(Model).Update(PasteDoneMsg{Link: "https://paste.example/up1"})
	pasted := next.(Model)
	if pasted.doneStage != DoneStageIdle || pasted.pasteForSpeed {
		t.Fatalf("pasted speed results must return to idle, got stage=%v forSpeed=%v", pasted.doneStage, pasted.pasteForSpeed)
	}
	if pasted.speedPasteLink != "https://paste.example/up1" {
		t.Fatalf("expected speed paste link stored, got %q", pasted.speedPasteLink)
	}
	if pasted.pasteLink != "" {
		t.Fatalf("speed-results paste must not overwrite the main paste link, got %q", pasted.pasteLink)
	}
	view := pasted.View()
	if !strings.Contains(view, "https://paste.example/up1") {
		t.Fatalf("expected speed paste link in done view:\n%s", view)
	}
	if strings.Contains(view, speedOfferPrompt) {
		t.Fatalf("speed-results paste must not re-offer the speed test:\n%s", view)
	}
}

func TestModel_SpeedPasteDeclinedAndSkipped(t *testing.T) {
	doneMsg := SpeedDoneMsg{
		Tested:        1,
		Success:       1,
		DownloadBytes: 1 << 20,
		UploadBytes:   256 << 10,
		ResultsFile:   "results/x.md.speed-1m-256k.md",
		DetailsFile:   "results/x.md.speed-1m-256k.details.md",
	}
	done := speedDoneModel(t, Options{AskPaste: true}, doneMsg)
	next, cmd := done.Update(key("n"))
	declined := next.(Model)
	if cmd != nil || declined.doneStage != DoneStageIdle || declined.pasteForSpeed || declined.speedPasteLink != "" {
		t.Fatalf("declining speed-results paste must stay idle, got cmd=%v stage=%v forSpeed=%v link=%q", cmd != nil, declined.doneStage, declined.pasteForSpeed, declined.speedPasteLink)
	}
	if !strings.Contains(declined.notice, "skipped") {
		t.Fatalf("expected skipped notice, got %q", declined.notice)
	}

	failed := speedDoneModel(t, Options{AskPaste: true}, doneMsg)
	uploading, _ := failed.Update(key("y"))
	errored, _ := uploading.(Model).Update(PasteDoneMsg{Err: errTestBoom{}})
	res := errored.(Model)
	if res.doneStage != DoneStagePasteRetry || !res.pastePrompt || !res.pasteRetry {
		t.Fatalf("expected retry prompt after failed speed-results paste, got stage=%v prompt=%v retry=%v", res.doneStage, res.pastePrompt, res.pasteRetry)
	}
	givenUp, _ := res.Update(key("n"))
	got := givenUp.(Model)
	if got.doneStage != DoneStageIdle || got.pasteForSpeed || !strings.Contains(got.speedNotice, "boom") {
		t.Fatalf("giving up must return to idle with failure notice, got stage=%v forSpeed=%v notice=%q", got.doneStage, got.pasteForSpeed, got.speedNotice)
	}
}

func TestModel_NoSpeedPastePromptWithoutSuccessOrPaste(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		msg  SpeedDoneMsg
	}{
		{"paste disabled", Options{AskPaste: false, SpeedTest: true}, SpeedDoneMsg{Success: 1, ResultsFile: "results/x.md.speed-1m-256k.md"}},
		{"no success", Options{AskPaste: true, SpeedTest: true}, SpeedDoneMsg{Success: 0, ResultsFile: "results/x.md.speed-1m-256k.md"}},
		{"no results file", Options{AskPaste: true, SpeedTest: true}, SpeedDoneMsg{Success: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			done := speedDoneModel(t, tc.opts, tc.msg)
			if done.doneStage != DoneStageIdle || done.pastePrompt || done.pasteForSpeed {
				t.Fatalf("case %q must not offer paste, got stage=%v prompt=%v forSpeed=%v", tc.name, done.doneStage, done.pastePrompt, done.pasteForSpeed)
			}
		})
	}
}
