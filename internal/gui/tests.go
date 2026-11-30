package gui

import (
	"context"
	"slices"
	"strings"

	"github.com/NONERUN/zapman/internal/gui/backend"
	"github.com/NONERUN/zapman/internal/spec"
)

// setupDialog is the state of the Run Tests dialog.
type setupDialog struct {
	engine spec.Engine
	names  []string
	picked string
}

// setupChoice is the result of the Run Tests dialog.
type setupChoice struct {
	typ   backend.TestType
	names []string
}

// SetupView is the state of the Run Tests dialog.
type SetupView struct {
	Engine string
	// Names are the strategies that the engine can build.
	Names []string
	// Checked are the names that are checked at the start.
	Checked []string
}

// testsState is the state of the tests window.
type testsState struct {
	cancel    context.CancelFunc
	running   bool
	cancelled bool
	phase     string
	view      TestsView
	// recheck are the strategies of a standard test with OK results and no
	// errors: the candidates for the DPI test.
	recheck []string
}

// TestsView is the state of the tests window.
type TestsView struct {
	Status string
	// Value and Max are the progress bar. Max 0 shows a bar with no value.
	Value int
	Max   int
	// Step, StepValue and StepMax are the stage of the strategy that runs
	// and its bar. StepMax 0 hides the bar.
	Step      string
	StepValue int
	StepMax   int
	// Head is the log of the setup, before the first strategy.
	Head string
	Tabs []StrategyTab
	// Wait tells to show the "waiting for the first strategy" text.
	Wait    bool
	Summary Table
	Best    string
	// Done tells that the tests ended. The button is Close, not Cancel.
	Done bool
	// Recheck is the number of the candidates for the DPI test. It is not 0
	// only when a standard test ended.
	Recheck int
}

// testsFlow runs the tests, as Invoke-GuiTestsFromMain does: the setup
// dialog and the tests window. The tests use the engine e.
func (a *App) testsFlow(e spec.Engine) {
	choice, err := a.testsSetup(e)
	if err != nil {
		a.shell.Error(a.errText(err))
		return
	}
	if choice == nil {
		return
	}
	// RunTests removes the service and puts it back, and starts the Run of
	// before the tests again. A suspend here stops that Run first, and then
	// RunTests does not start it again.
	if a.hasService() {
		a.logLine(a.t("TestsNeedNoService"))
	}
	c := *choice
	for {
		cancelled, recheck := a.testsRun(c)
		if cancelled {
			a.logLine(a.t("TestsCancelled"))
		} else {
			a.logLine(a.t("TestsFinished"))
		}
		if len(recheck) == 0 {
			return
		}
		c = setupChoice{typ: backend.TestDPI, names: recheck}
	}
}

// testsSetup shows the Run Tests dialog, as Show-GuiTestsSetup does. It
// gives nil when the user cancels.
func (a *App) testsSetup(e spec.Engine) (*setupChoice, error) {
	if err := a.be.CheckEngine(a.ctx, e); err != nil {
		if e == spec.Winws2 {
			return nil, backend.Msg("EngineNoWinws2")
		}
		return nil, backend.Msg("EngineNoWinws")
	}
	a.mu.Lock()
	var names []string
	for _, s := range a.strategies {
		if s.Supports(e) {
			names = append(names, s.Name)
		}
	}
	picked := a.status.Running
	if picked == "" {
		picked = a.status.Installed
	}
	a.setup = setupDialog{engine: e, names: names, picked: picked}
	a.mu.Unlock()
	if len(names) == 0 {
		return nil, backend.Msg("EngineNoFlags", string(e))
	}
	res := a.showDialog(WinTestsSetup, "TestsSetupTitle")
	c, ok := res.(setupChoice)
	if !ok {
		return nil, nil
	}
	if len(c.names) == 0 {
		return nil, backend.Msg("TestsNeedOne")
	}
	return &c, nil
}

// SetupView gives the state of the Run Tests dialog.
func (a *App) SetupView() SetupView {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := SetupView{Engine: string(a.setup.engine), Names: slices.Clone(a.setup.names)}
	if slices.Contains(v.Names, a.setup.picked) {
		v.Checked = []string{a.setup.picked}
	} else if len(v.Names) > 0 {
		v.Checked = []string{v.Names[0]}
	}
	return v
}

// TestsStart closes the Run Tests dialog with the test type ("standard" or
// "dpi") and the checked names.
func (a *App) TestsStart(typ string, names []string) {
	t := backend.TestStandard
	if typ == string(backend.TestDPI) {
		t = backend.TestDPI
	}
	a.mu.Lock()
	var keep []string
	for _, n := range names {
		if slices.Contains(a.setup.names, n) && !slices.Contains(keep, n) {
			keep = append(keep, n)
		}
	}
	a.mu.Unlock()
	a.closeDialog(WinTestsSetup, setupChoice{typ: t, names: keep})
}

// testsRun opens the tests window, runs the tests and waits until the user
// closes the window. It gives true when the user cancelled the tests. It
// gives the strategies for the DPI test when the user closed the window
// with TestsToDPI.
func (a *App) testsRun(c setupChoice) (cancelled bool, recheck []string) {
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()
	a.mu.Lock()
	a.tests = testsState{
		cancel: cancel, running: true, phase: "head",
		view: TestsView{Status: a.tLocked("TestsStarting"), Wait: true},
	}
	a.lastError = ""
	e := a.setup.engine
	a.mu.Unlock()
	d := a.openDialog(WinTests, "TestsTitle")
	if d == nil {
		return false, nil
	}
	err := a.be.RunTests(ctx, backend.TestRequest{Type: c.typ, Strategies: c.names, Engine: e}, testSink{a})
	a.mu.Lock()
	ts := &a.tests
	text := ""
	if err := withoutCancel(err); err != nil {
		text = a.errTextLocked(err)
		ts.view.Head += text + "\n"
		a.lastError = text
	}
	ts.running = false
	ts.view.Done = true
	// The tests ended: no strategy comes now, also after an error or a
	// cancel before the first strategy.
	ts.view.Wait = false
	if ts.view.Max < 1 {
		ts.view.Max = 1
	}
	ts.view.Value = ts.view.Max
	ts.view.Step = ""
	ts.view.StepValue = ts.view.StepMax
	cancelled = ts.cancelled
	if cancelled {
		ts.view.Status = a.tLocked("TestsCancelledShort")
	} else {
		ts.view.Status = a.tLocked("TestsFinishedLog")
	}
	if cancelled || err != nil || c.typ != backend.TestStandard {
		ts.recheck = nil
	}
	ts.view.Recheck = len(ts.recheck)
	a.mu.Unlock()
	if text != "" {
		a.logLine(text)
	}
	a.emit(EvTests)
	res := a.waitDialog(WinTests, d)
	a.refresh()
	recheck, _ = res.([]string)
	return cancelled, recheck
}

// TestsToDPI closes the tests window after a standard test and starts the
// DPI test of the candidates.
func (a *App) TestsToDPI() {
	a.mu.Lock()
	ts := &a.tests
	names := slices.Clone(ts.recheck)
	ok := !ts.running && ts.view.Recheck > 0
	a.mu.Unlock()
	if ok {
		a.closeDialog(WinTests, names)
	}
}

// testsCancel cancels the tests when they run. It gives false when they do
// not run.
func (a *App) testsCancel() bool {
	a.mu.Lock()
	ts := &a.tests
	if !ts.running {
		a.mu.Unlock()
		return false
	}
	ts.cancelled = true
	ts.view.Status = a.tLocked("TestsCancelling")
	cancel := ts.cancel
	a.mu.Unlock()
	cancel()
	a.emit(EvTests)
	return true
}

// TestsView gives the state of the tests window.
func (a *App) TestsView() TestsView {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := a.tests.view
	v.Tabs = slices.Clone(v.Tabs)
	return v
}

// testSink puts the output of the tests into the tests window, as
// Add-GuiTestLine, Add-GuiTestStrategyTab and Add-GuiTestSummary do.
type testSink struct{ a *App }

// Line adds a line to the log of the setup. After the first strategy, only
// the lines with [WARN] or [ERROR] go to this log: for example, a strategy
// or the engine that does not stop.
func (s testSink) Line(text string) {
	a := s.a
	a.mu.Lock()
	ts := &a.tests
	head := ts.phase == "head" || strings.Contains(text, "[WARN]") || strings.Contains(text, "[ERROR]")
	if head {
		ts.view.Head += strings.TrimRight(text, "\r\n") + "\n"
	}
	a.mu.Unlock()
	if head {
		a.emit(EvTests)
	}
}

// Progress sets the two bars. The first bar counts the strategies that
// ended, the second bar counts the steps of the strategy that runs.
func (s testSink) Progress(p backend.TestProgress) {
	a := s.a
	a.mu.Lock()
	ts := &a.tests
	ts.phase = "mid"
	ts.view.Max = max(p.Of, 1)
	ts.view.Value = min(max(p.N-1, 0), ts.view.Max)
	if p.Steps > 0 && p.Done >= p.Steps {
		ts.view.Value = min(max(p.N, 0), ts.view.Max)
	}
	ts.view.Status = a.tLocked("TestsProgress", p.N, p.Of, p.Strategy)
	ts.view.StepMax = max(p.Steps, 1)
	ts.view.StepValue = min(max(p.Done, 0), ts.view.StepMax)
	if p.Done < 1 {
		ts.view.Step = a.tLocked("TestsStepStart")
	} else {
		ts.view.Step = a.tLocked("TestsStepTargets", p.Done-1, max(p.Steps-1, 0))
	}
	a.mu.Unlock()
	a.emit(EvTests)
}

func (s testSink) Strategy(r backend.TestResult) {
	a := s.a
	a.mu.Lock()
	ts := &a.tests
	ts.view.Tabs = append(ts.view.Tabs, strategyTab(a.lang, r))
	ts.view.Wait = false
	ts.phase = "mid"
	a.mu.Unlock()
	a.emit(EvTests)
}

func (s testSink) Summary(sum backend.TestSummary) {
	a := s.a
	a.mu.Lock()
	ts := &a.tests
	ts.phase = "sum"
	ts.view.Best = ""
	if sum.Best != "" {
		ts.view.Best = a.tLocked("TestsBest", sum.Best)
	}
	ts.view.Summary = summaryTable(a.lang, sum)
	ts.recheck = nil
	if sum.Type == backend.TestStandard {
		for _, r := range sum.Rows {
			if r.OK > 0 && r.Err == 0 {
				ts.recheck = append(ts.recheck, r.Name)
			}
		}
	}
	a.mu.Unlock()
	a.emit(EvTests)
}
