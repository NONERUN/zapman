package gui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NONERUN/zapman/internal/gui/backend"
	"github.com/NONERUN/zapman/internal/gui/i18n"
	"github.com/NONERUN/zapman/internal/spec"
)

// fakeShell records the calls of App. The answers of Ask come from a
// queue; an empty queue gives false. onOpen runs in OpenWindow, as a click
// of the user in the new window. modal follows the windows and the message
// boxes as the shell of cmd/zapman does.
type fakeShell struct {
	mu      sync.Mutex
	opened  []string
	closed  []string
	hidden  []string
	asks    []string
	answers []bool
	infos   []string
	errors  []string
	tray    TrayView
	trayOn  bool
	icons   []Icon
	onOpen  map[string]func()

	modal Modal
	// mainBusy reads the Busy field of the main view. Emit of EvMain keeps
	// its value in lastBusy, as the page of the main window reads it.
	mainBusy func() bool
	lastBusy bool
}

func (s *fakeShell) OpenWindow(name, _ string) {
	s.modal.Open(name)
	s.mu.Lock()
	s.opened = append(s.opened, name)
	fn := s.onOpen[name]
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (s *fakeShell) CloseWindow(name string) {
	s.modal.Close(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = append(s.closed, name)
}

// box counts a message box as the shell does. It gives the function that
// closes it.
func (s *fakeShell) box() func() {
	s.modal.BoxOpen()
	return s.modal.BoxClose
}

// userClose does what the shell does when the user closes the window with
// the close button.
func (s *fakeShell) userClose(a *App, name string) bool {
	if !Closing(a, name) {
		return false
	}
	if name != WinMain {
		s.CloseWindow(name)
	}
	return true
}

func (s *fakeShell) HideWindow(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hidden = append(s.hidden, name)
}

func (s *fakeShell) SetTitle(string, string) {}

func (s *fakeShell) Emit(ev string) {
	if ev != EvMain {
		return
	}
	s.mu.Lock()
	fn := s.mainBusy
	s.mu.Unlock()
	if fn == nil {
		return
	}
	busy := fn()
	s.mu.Lock()
	s.lastBusy = busy
	s.mu.Unlock()
}

func (s *fakeShell) Ask(text string, _ bool) bool {
	defer s.box()()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asks = append(s.asks, text)
	if len(s.answers) == 0 {
		return false
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	return a
}

func (s *fakeShell) Info(text string) {
	defer s.box()()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.infos = append(s.infos, text)
}

func (s *fakeShell) Error(text string) {
	defer s.box()()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.errors = append(s.errors, text)
}

func (s *fakeShell) SetTray(v TrayView, visible bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tray, s.trayOn = v, visible
}

func (s *fakeShell) SetIcon(icon Icon) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.icons = append(s.icons, icon)
}

// iconCalls gives the icons of the SetIcon calls.
func (s *fakeShell) iconCalls() []Icon {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.icons)
}

// on sets the action of the user for a window.
func (s *fakeShell) on(name string, fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.onOpen == nil {
		s.onOpen = map[string]func(){}
	}
	s.onOpen[name] = fn
}

func (s *fakeShell) answer(v ...bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, v...)
}

func (s *fakeShell) get(list *[]string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(*list)
}

// en gives the English string of the key.
func en(key string, args ...any) string { return i18n.T(i18n.EN, key, args...) }

// start gives a started App on a Fake. setup changes the Fake before the
// start. The calls of Start are cleared.
func start(t *testing.T, setup func(f *backend.Fake)) (*App, *backend.Fake, *fakeShell) {
	t.Helper()
	f := backend.NewFake()
	if setup != nil {
		setup(f)
	}
	sh := &fakeShell{}
	a := New(f, sh, Options{Culture: "en-US", Tick: time.Hour})
	sh.mainBusy = func() bool { return a.Main().Busy }
	if err := Start(a); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Stop(a) })
	a.wait()
	f.ResetCalls()
	return a, f, sh
}

// withService installs the "flowseal-z1/general" service and runs it.
func withService(f *backend.Fake) {
	f.Update(func(d *backend.FakeData) {
		d.Settings.Strategy = "flowseal-z1/general"
		d.Status.Installed = "flowseal-z1/general"
		d.Status.InstalledEngine = spec.Winws
		d.Status.Service = backend.ServiceRunning
		d.Status.BypassRunning = true
		d.Status.Running = "flowseal-z1/general"
		d.Status.BypassExes = []string{"winws.exe"}
		d.Status.Divert = backend.ServiceRunning
	})
}

// eventually waits until cond is true.
func eventually(t *testing.T, cond func() bool) {
	t.Helper()
	for range 500 {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the condition is not true after 5 s")
}

func TestStartNoService(t *testing.T) {
	a, _, sh := start(t, nil)
	v := a.Main()
	if v.Lang != i18n.EN {
		t.Errorf("lang = %q", v.Lang)
	}
	if v.Status.Banner.Text != en("BannerNoService") {
		t.Errorf("banner = %q", v.Status.Banner.Text)
	}
	if v.HasSvc || !v.HasStrt || v.Busy {
		t.Errorf("view = %+v", v)
	}
	if v.IPSet != slices.Index(backend.IPSetModes, backend.IPSetLoaded) {
		t.Errorf("ipset index = %d", v.IPSet)
	}
	if sh.trayOn {
		t.Error("the tray icon is on with TrayWatch off")
	}
}

func TestStartConfigError(t *testing.T) {
	a, _, _ := start(t, func(f *backend.Fake) {
		f.Update(func(d *backend.FakeData) { d.ConfigErr = errSample })
	})
	if !strings.Contains(a.StatusText(), en("ConfigParseFail")) {
		t.Errorf("status text has no config error:\n%s", a.StatusText())
	}
}

// TestStartUnknownGames: the journal tells about a game and an option that
// are not in the catalog, and a save of the games removes them.
func TestStartUnknownGames(t *testing.T) {
	a, f, _ := start(t, func(f *backend.Fake) {
		f.Update(func(d *backend.FakeData) {
			d.Settings.Games = []string{"gone", "photon"}
			d.Settings.GameOptions = map[string]map[string]bool{"photon": {"old": true}}
		})
	})
	if !strings.Contains(a.StatusText(), en("GamesUnknown", "gone, photon/old")) {
		t.Errorf("the journal has no GamesUnknown:\n%s", a.StatusText())
	}
	if err := a.saveSettings(func(*backend.Settings) {}); err != nil {
		t.Fatal(err)
	}
	if s := f.Data().Settings; !slices.Equal(s.Games, []string{"photon"}) || s.GameOptions != nil {
		t.Errorf("after a save: %v %v", s.Games, s.GameOptions)
	}
}

func TestSaveSettingsConcurrent(t *testing.T) {
	a, f, _ := start(t, nil)
	old := f.Data().Settings
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = a.saveSettings(func(s *backend.Settings) { s.TrayWatch = !s.TrayWatch })
		}()
		go func() {
			defer wg.Done()
			_ = a.saveSettings(func(s *backend.Settings) { s.AutoUpdateCheck = !s.AutoUpdateCheck })
		}()
	}
	wg.Wait()
	// Each field changes 20 times, so it has its old value again when no
	// save lost the change of another save.
	if s := f.Data().Settings; s.TrayWatch != old.TrayWatch || s.AutoUpdateCheck != old.AutoUpdateCheck {
		t.Errorf("a save lost a change: %+v", s)
	}
}

type sampleError struct{}

func (sampleError) Error() string { return "sample" }

var errSample = sampleError{}

func TestInstallFromStrategyDialog(t *testing.T) {
	a, f, sh := start(t, nil)
	sh.on(WinStrategy, func() {
		v := a.StrategyView("", "")
		if v.Engine != string(spec.Winws) || !v.EngineOK || len(v.Items) != 4 || v.Selected != 0 {
			t.Errorf("strategy view = %+v", v)
		}
		a.StrategyInstall("zapman/lua", string(spec.Winws2))
	})
	a.ClickStrategy()
	a.wait()
	d := f.Data()
	if d.Status.Installed != "zapman/lua" || d.Settings.Engine != spec.Winws2 {
		t.Errorf("installed %q with %q", d.Status.Installed, d.Settings.Engine)
	}
	if got := sh.get(&sh.closed); !slices.Contains(got, WinStrategy) {
		t.Errorf("the dialog did not close: %v", got)
	}
	if !strings.Contains(a.StatusText(), en("InstallDone", "zapman/lua")) {
		t.Error("the journal has no InstallDone")
	}
	// The settings in memory have the strategy of Install: a later save
	// must not lose it.
	a.SetAutoUpdate(false)
	a.wait()
	if s := f.Data().Settings; s.Strategy != "zapman/lua" || s.AutoUpdateCheck {
		t.Errorf("settings = %+v", s)
	}
	v := a.Main()
	if v.Status.Banner.Text != "" || !v.HasSvc {
		t.Errorf("main view = %+v", v)
	}
	sv := a.StrategyView(string(spec.Winws2), "")
	if sv.Selected < 0 || sv.Items[sv.Selected].Name != "zapman/lua" || !strings.HasSuffix(sv.Items[sv.Selected].Label, en("StratMarkRun")) {
		t.Errorf("winws2 view = %+v", sv)
	}
	// winws2 builds no flowseal-z1/ strategy: they have the dialect desync.
	// It builds the flowseal-z2/ strategies and zapman/lua (the dialect lua).
	if len(sv.Items) != 3 || slices.ContainsFunc(sv.Items, func(it StrategyItem) bool { return strings.HasPrefix(it.Name, "flowseal-z1/") }) {
		t.Errorf("winws2 items = %+v", sv.Items)
	}
}

func TestActionErrorKeepsLastError(t *testing.T) {
	a, f, sh := start(t, withService)
	f.FailNext("Stop", backend.Msg("NoStrategies"))
	a.ClickStop()
	a.wait()
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{en("NoStrategies")}) {
		t.Errorf("errors = %q", got)
	}
	// The Stop failed, thus the service runs: the banner is yellow.
	if b := a.Main().Status.Banner.Text; b != en("BannerLastErrorLive") {
		t.Errorf("banner = %q", b)
	}
	a.ClickStart()
	a.wait()
	if b := a.Main().Status.Banner.Text; b != "" {
		t.Errorf("banner after start = %q", b)
	}
}

// TestStartRunningService: the start of a running service does not tell that
// the service started.
func TestStartRunningService(t *testing.T) {
	a, _, _ := start(t, withService)
	a.ClickStart()
	a.wait()
	s := a.StatusText()
	if !strings.Contains(s, en("StartAlready")) || strings.Contains(s, "Started service") {
		t.Errorf("journal:\n%s", s)
	}
}

func TestRunAsksWhenLive(t *testing.T) {
	a, f, sh := start(t, withService)
	a.StrategyRun("flowseal-z1/general (ALT)", string(spec.Winws))
	a.wait()
	if slices.Contains(f.Calls(), "Run") {
		t.Fatal("Run ran with the answer No")
	}
	if got := sh.get(&sh.asks); !slices.Equal(got, []string{en("ConfirmRunOver")}) {
		t.Errorf("asks = %q", got)
	}
	sh.answer(true)
	a.StrategyRun("flowseal-z1/general (ALT)", string(spec.Winws))
	a.wait()
	if d := f.Data(); d.Status.Running != "flowseal-z1/general (ALT)" {
		t.Errorf("running = %q", d.Status.Running)
	}
}

// TestRunFailKeepsSettings checks that a Run or an Install that fails, and
// the tests, do not write the engine to the settings.
func TestRunFailKeepsSettings(t *testing.T) {
	a, f, sh := start(t, nil)
	before := f.Data().Settings
	f.FailNext("Run", errSample)
	a.StrategyRun("zapman/lua", string(spec.Winws2))
	a.wait()
	f.FailNext("Install", errSample)
	a.StrategyInstall("zapman/lua", string(spec.Winws2))
	a.wait()
	sh.on(WinStrategy, func() { a.StrategyTests(string(spec.Winws2)) })
	sh.on(WinTestsSetup, func() {
		if v := a.SetupView(); v.Engine != string(spec.Winws2) {
			t.Errorf("setup engine = %q", v.Engine)
		}
		a.CloseDialog(WinTestsSetup)
	})
	a.ClickStrategy()
	a.wait()
	if calls := f.Calls(); slices.Contains(calls, "SaveSettings") {
		t.Errorf("calls = %v", calls)
	}
	if got := f.Data().Settings; got.Engine != before.Engine || got.Strategy != before.Strategy {
		t.Errorf("settings = %+v, want %+v", got, before)
	}
}

func TestRunBadName(t *testing.T) {
	a, f, sh := start(t, nil)
	a.StrategyRun("nope", string(spec.Winws))
	a.wait()
	if slices.Contains(f.Calls(), "Run") || len(sh.get(&sh.errors)) != 1 {
		t.Errorf("calls %v, errors %q", f.Calls(), sh.get(&sh.errors))
	}
}

// oneEngine makes a catalog where some strategies are only for winws and
// some only for winws2.
func oneEngine(f *backend.Fake) {
	f.Update(func(d *backend.FakeData) {
		d.Strategies = []backend.StrategyInfo{
			{Name: "both", Engines: []spec.Engine{spec.Winws, spec.Winws2}},
			{Name: "z1", Engines: []spec.Engine{spec.Winws}},
			{Name: "z2", Engines: []spec.Engine{spec.Winws2}},
		}
	})
}

func names(items []StrategyItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Name)
	}
	return out
}

func TestStrategyViewHidesOtherEngine(t *testing.T) {
	a, _, _ := start(t, oneEngine)
	for _, tc := range []struct {
		engine, picked string
		items          []string
		selected       int
		note           string
	}{
		{"winws", "", []string{"both", "z1"}, 0, ""},
		{"winws2", "", []string{"both", "z2"}, 0, ""},
		{"winws", "z1", []string{"both", "z1"}, 1, ""},
		{"winws2", "z2", []string{"both", "z2"}, 1, ""},
		// The engine changes and cannot build the strategy: no item is
		// selected, and the note tells the user to choose.
		{"winws2", "z1", []string{"both", "z2"}, -1, en("StratNoEngine", "z1", "winws2")},
		{"winws", "z2", []string{"both", "z1"}, -1, en("StratNoEngine", "z2", "winws")},
	} {
		v := a.StrategyView(tc.engine, tc.picked)
		if !slices.Equal(names(v.Items), tc.items) || v.Selected != tc.selected || v.Note != tc.note {
			t.Errorf("StrategyView(%q, %q) = %+v", tc.engine, tc.picked, v)
		}
	}
}

func TestStrategyViewRunningOtherEngine(t *testing.T) {
	a, _, _ := start(t, func(f *backend.Fake) {
		oneEngine(f)
		f.Update(func(d *backend.FakeData) {
			d.Status.BypassRunning = true
			d.Status.Running = "z2"
			d.Status.BypassExes = []string{"winws2.exe"}
		})
	})
	v := a.StrategyView(string(spec.Winws), "")
	if v.Selected != -1 || v.Note != en("StratNoEngine", "z2", "winws") {
		t.Errorf("winws view = %+v", v)
	}
	v = a.StrategyView(string(spec.Winws2), "")
	if v.Selected != 1 || v.Note != "" || !strings.HasSuffix(v.Items[1].Label, en("StratMarkRun")) {
		t.Errorf("winws2 view = %+v", v)
	}
}

func TestStrategyViewNoneForEngine(t *testing.T) {
	a, _, _ := start(t, func(f *backend.Fake) {
		f.Update(func(d *backend.FakeData) {
			d.Strategies = []backend.StrategyInfo{{Name: "z1", Engines: []spec.Engine{spec.Winws}}}
		})
	})
	v := a.StrategyView(string(spec.Winws2), "z1")
	if len(v.Items) != 0 || v.Selected != -1 || v.Note != en("StratNoneEngine", "winws2") {
		t.Errorf("view = %+v", v)
	}
}

func TestRunOtherEngine(t *testing.T) {
	a, f, sh := start(t, oneEngine)
	a.StrategyRun("z1", string(spec.Winws2))
	a.StrategyInstall("z2", string(spec.Winws))
	a.wait()
	if slices.Contains(f.Calls(), "Run") || slices.Contains(f.Calls(), "Install") {
		t.Errorf("calls = %v", f.Calls())
	}
	got := sh.get(&sh.errors)
	slices.Sort(got)
	want := []string{en("StratNoEngine", "z1", "winws2"), en("StratNoEngine", "z2", "winws")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("errors = %q", got)
	}
}

func TestTestsSetupHidesOtherEngine(t *testing.T) {
	a, _, sh := start(t, oneEngine)
	sh.on(WinStrategy, func() { a.StrategyTests(string(spec.Winws2)) })
	sh.on(WinTestsSetup, func() {
		if v := a.SetupView(); !slices.Equal(v.Names, []string{"both", "z2"}) {
			t.Errorf("setup names = %q", v.Names)
		}
		a.TestsStart("standard", nil)
	})
	a.ClickStrategy()
	a.wait()
}

// TestTestsFlowKeepsService checks that the GUI does not remove the service
// itself: RunTests does it, and starts the Run of before the tests again.
func TestTestsFlowKeepsService(t *testing.T) {
	a, f, sh := start(t, withService)
	sh.on(WinStrategy, func() { a.StrategyTests(string(spec.Winws)) })
	sh.on(WinTestsSetup, func() {
		v := a.SetupView()
		if !slices.Equal(v.Checked, []string{"flowseal-z1/general"}) || len(v.Names) != 4 {
			t.Errorf("setup view = %+v", v)
		}
		a.TestsStart("standard", []string{"flowseal-z1/general", "flowseal-z1/general (ALT)", "nope"})
	})
	sh.on(WinTests, func() {
		go func() {
			eventually(t, func() bool { return a.TestsView().Done })
			a.CloseDialog(WinTests)
		}()
	})
	a.ClickStrategy()
	a.wait()
	calls := f.Calls()
	want := []string{"RunTests"}
	if !slices.Equal(calls, want) {
		t.Errorf("calls = %v, want %v", calls, want)
	}
	v := a.TestsView()
	if len(v.Tabs) != 2 || v.Tabs[0].HasError || !v.Tabs[1].HasError {
		t.Errorf("tabs = %+v", v.Tabs)
	}
	if v.Best != en("TestsBest", "flowseal-z1/general") || v.Status != en("TestsFinishedLog") || v.Value != 2 || v.Max != 2 {
		t.Errorf("view = %+v", v)
	}
	if !strings.Contains(v.Head, "Engine: winws.exe") {
		t.Errorf("head = %q", v.Head)
	}
	if d := f.Data(); d.Status.Installed != "flowseal-z1/general" || d.Status.Service != backend.ServiceRunning {
		t.Errorf("status after the tests = %+v", d.Status)
	}
}

// TestTestsToDPI checks that the DPI test after a standard test gets only
// the strategies with OK results and no errors.
func TestTestsToDPI(t *testing.T) {
	a, f, sh := start(t, nil)
	// The fake: the first strategy has no errors, the second does not start.
	names := []string{"flowseal-z1/general", "flowseal-z1/general (ALT)"}
	sh.on(WinStrategy, func() { a.StrategyTests(string(spec.Winws)) })
	sh.on(WinTestsSetup, func() { a.TestsStart("standard", names) })
	runs := 0
	sh.on(WinTests, func() {
		runs++
		n := runs
		go func() {
			eventually(t, func() bool { return a.TestsView().Done })
			v := a.TestsView()
			if n == 1 {
				if v.Recheck != 1 {
					t.Errorf("recheck = %d", v.Recheck)
				}
				a.TestsToDPI()
				return
			}
			if v.Recheck != 0 || len(v.Tabs) != 1 || v.Tabs[0].Name != names[0] {
				t.Errorf("DPI view = %+v", v)
			}
			a.TestsToDPI()
			a.CloseDialog(WinTests)
		}()
	})
	a.ClickStrategy()
	a.wait()
	if runs != 2 {
		t.Errorf("runs = %d", runs)
	}
	if calls := f.Calls(); !slices.Equal(calls, []string{"RunTests", "RunTests"}) {
		t.Errorf("calls = %v", calls)
	}
}

func TestTestsProgress(t *testing.T) {
	a, _, _ := start(t, nil)
	a.tests = testsState{phase: "head"}
	s := testSink{a}
	s.Line("setup")
	s.Progress(backend.TestProgress{Strategy: "a/b", N: 2, Of: 3, Steps: 5})
	s.Line("not in the head")
	v := a.TestsView()
	if v.Head != "setup\n" || v.Value != 1 || v.Max != 3 || v.StepValue != 0 || v.StepMax != 5 ||
		v.Status != en("TestsProgress", 2, 3, "a/b") || v.Step != en("TestsStepStart") {
		t.Errorf("start: %+v", v)
	}
	s.Progress(backend.TestProgress{Strategy: "a/b", N: 2, Of: 3, Done: 3, Steps: 5})
	if v := a.TestsView(); v.Value != 1 || v.StepValue != 3 || v.Step != en("TestsStepTargets", 2, 4) {
		t.Errorf("targets: %+v", v)
	}
	s.Progress(backend.TestProgress{Strategy: "a/b", N: 2, Of: 3, Done: 5, Steps: 5})
	if v := a.TestsView(); v.Value != 2 || v.StepValue != 5 {
		t.Errorf("end: %+v", v)
	}
}

// TestTestsLineWarn: after the first strategy, the warnings and the errors
// still go to the log of the setup.
func TestTestsLineWarn(t *testing.T) {
	a, _, _ := start(t, nil)
	a.tests = testsState{phase: "head"}
	s := testSink{a}
	s.Line("setup")
	s.Progress(backend.TestProgress{Strategy: "a", N: 1, Of: 1, Steps: 2})
	s.Line("  > [WARN] Stop the config: stop a")
	s.Line("[WARNING] Detected possible DPI TCP 16-20 blocking")
	s.Summary(backend.TestSummary{Type: backend.TestStandard})
	s.Line("All tests finished.")
	s.Line("[ERROR] Stop the engines: winws.exe still runs")
	want := "setup\n  > [WARN] Stop the config: stop a\n[ERROR] Stop the engines: winws.exe still runs\n"
	if v := a.TestsView(); v.Head != want {
		t.Errorf("head = %q", v.Head)
	}
}

func TestTestsCloseCancels(t *testing.T) {
	a, f, sh := start(t, nil)
	f.Delay = time.Hour
	sh.on(WinTestsSetup, func() { a.TestsStart("dpi", []string{"flowseal-z1/general"}) })
	sh.on(WinTests, func() {
		go func() {
			if Closing(a, WinTests) {
				t.Error("the tests window closed while the tests run")
			}
			eventually(t, func() bool { return a.TestsView().Done })
			if !Closing(a, WinTests) {
				t.Error("the tests window did not close at the end")
			}
		}()
	})
	sh.on(WinStrategy, func() { a.StrategyTests(string(spec.Winws)) })
	a.ClickStrategy()
	a.wait()
	if v := a.TestsView(); v.Status != en("TestsCancelledShort") || len(v.Tabs) != 0 || v.Wait {
		t.Errorf("view = %+v", v)
	}
	if calls := f.Calls(); slices.Contains(calls, "SuspendService") || slices.Contains(calls, "RestoreService") {
		t.Errorf("calls = %v, the GUI changed the service", calls)
	}
}

// TestTestsError checks that a RunTests error does not freeze the GUI, and
// that the error goes to the tests window, the journal and the banner. A
// restore error that is joined with a cancel is not hidden.
func TestTestsError(t *testing.T) {
	a, f, sh := start(t, nil)
	f.FailNext("RunTests", errors.Join(context.Canceled, backend.Msg("NoStrategies")))
	sh.on(WinStrategy, func() { a.StrategyTests(string(spec.Winws)) })
	sh.on(WinTestsSetup, func() { a.TestsStart("standard", []string{"flowseal-z1/general"}) })
	sh.on(WinTests, func() {
		go func() {
			eventually(t, func() bool { return a.TestsView().Done })
			a.CloseDialog(WinTests)
		}()
	})
	a.ClickStrategy()
	a.wait()
	want := en("NoStrategies")
	if v := a.TestsView(); !strings.Contains(v.Head, want) || v.Wait {
		t.Errorf("head = %q, wait = %v", v.Head, v.Wait)
	}
	if s := a.StatusText(); !strings.Contains(s, want) || !strings.Contains(s, en("TestsFinished")) {
		t.Errorf("journal:\n%s", s)
	}
	if b := a.Main().Status.Banner.Text; b != en("BannerLastError") {
		t.Errorf("banner = %q", b)
	}
}

func TestTestsNeedOne(t *testing.T) {
	a, f, sh := start(t, nil)
	sh.on(WinStrategy, func() { a.StrategyTests(string(spec.Winws)) })
	sh.on(WinTestsSetup, func() { a.TestsStart("standard", nil) })
	a.ClickStrategy()
	a.wait()
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{en("TestsNeedOne")}) {
		t.Errorf("errors = %q", got)
	}
	if slices.Contains(f.Calls(), "RunTests") {
		t.Error("RunTests ran with no strategy")
	}
}

func TestDownloadCancel(t *testing.T) {
	a, f, sh := start(t, nil)
	f.Delay = time.Hour
	sh.on(WinDownload, func() {
		go func() {
			if v := a.DownloadView(); v.Status != en("DownloadConnecting") || v.Percent != -1 {
				t.Errorf("download view = %+v", v)
			}
			if Closing(a, WinDownload) {
				t.Error("the download window closed while it runs")
			}
		}()
	})
	a.ClickIPSet()
	a.wait()
	if f.Data().IPSetDownloads != 0 {
		t.Error("the download ended")
	}
	if !strings.Contains(a.StatusText(), en("IpsetCancel")) {
		t.Error("the journal has no IpsetCancel")
	}
	if len(sh.get(&sh.errors)) != 0 {
		t.Errorf("errors = %q", sh.get(&sh.errors))
	}
}

func TestDownloadIPSet(t *testing.T) {
	a, f, sh := start(t, nil)
	a.ClickIPSet()
	a.wait()
	if f.Data().IPSetDownloads != 1 || !strings.Contains(a.StatusText(), en("IpsetOk")) {
		t.Errorf("downloads %d", f.Data().IPSetDownloads)
	}
	if v := a.DownloadView(); v.Percent != 100 {
		t.Errorf("download view = %+v", v)
	}
	if got := sh.get(&sh.closed); !slices.Equal(got, []string{WinDownload}) {
		t.Errorf("closed = %v", got)
	}
}

func TestHostsNeedsUpdate(t *testing.T) {
	a, f, sh := start(t, nil)
	sh.on(WinHosts, func() {
		if !strings.Contains(a.HostsView(), "example.invalid") {
			t.Errorf("template = %q", a.HostsView())
		}
		a.HostsOpen()
		a.CloseDialog(WinHosts)
	})
	a.ClickHosts()
	a.wait()
	if f.Data().HostsOpened != 1 || !strings.Contains(a.StatusText(), en("HostsNeed")) {
		t.Errorf("opened %d", f.Data().HostsOpened)
	}
	f.FailNext("CheckHosts", errSample)
	a.ClickHosts()
	a.wait()
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{en("HostsFail", errSample)}) {
		t.Errorf("errors = %q", got)
	}
}

func TestFakesApply(t *testing.T) {
	a, f, sh := start(t, nil)
	sh.on(WinFake, func() {
		v := a.FakesView()
		if v.DiscordSelected != 1 || v.GameSelected != 0 || len(v.Game) != 4 || v.Game[0] != en("FakesMissing") {
			t.Errorf("fakes view = %+v", v)
		}
		a.FakesApply(2, 1)
	})
	a.ClickFakes()
	a.wait()
	d := f.Data().Fakes
	if d.Discord != "tls_clienthello_www_google_com.bin" || d.Game != "quic_initial_www_google_com.bin" {
		t.Errorf("fakes = %+v", d)
	}
	if got := sh.get(&sh.infos); !slices.Equal(got, []string{en("FakeNeedRerun")}) {
		t.Errorf("infos = %q", got)
	}
}

func TestFakesRestartService(t *testing.T) {
	a, f, sh := start(t, withService)
	sh.on(WinFake, func() { a.FakesApply(1, 0) })
	a.ClickFakes()
	a.wait()
	if c := f.Calls(); len(c) != 0 {
		t.Errorf("calls with no change = %v", c)
	}
	sh.on(WinFake, func() { a.FakesApply(0, 2) })
	sh.answer(true)
	a.ClickFakes()
	a.wait()
	want := []string{"SetFake", "SetFake", "Stop", "StartService"}
	if c := f.Calls(); !slices.Equal(c, want) {
		t.Errorf("calls = %v, want %v", c, want)
	}
}

func TestGameFilterReinstalls(t *testing.T) {
	a, f, sh := start(t, withService)
	sh.answer(true)
	a.SetGameFilter(2)
	a.wait()
	d := f.Data()
	if d.Settings.GameFilter != backend.GameFilterModes[2] {
		t.Errorf("game filter = %q", d.Settings.GameFilter)
	}
	if got := sh.get(&sh.asks); !slices.Equal(got, []string{en("FilterNeedInstall", "flowseal-z1/general")}) {
		t.Errorf("asks = %q", got)
	}
	if got := sh.get(&sh.opened); len(got) != 0 {
		t.Errorf("opened = %v", got)
	}
	if !slices.Contains(f.Calls(), "Install") || d.Status.Installed != "flowseal-z1/general" || d.Status.InstalledEngine != spec.Winws {
		t.Errorf("calls %v, installed %q with %q", f.Calls(), d.Status.Installed, d.Status.InstalledEngine)
	}
	if a.Main().GameFilter != 2 {
		t.Error("the combo box index did not change")
	}

	// The same mode again does nothing.
	f.ResetCalls()
	a.SetGameFilter(2)
	a.wait()
	if c := f.Calls(); len(c) != 0 || len(sh.get(&sh.asks)) != 1 {
		t.Errorf("calls with no change = %v, asks = %q", c, sh.get(&sh.asks))
	}
}

// TestGameFilterForeignService: a service of an other program has no
// strategy of the catalog. zapman does not ask; the journal tells to install
// the service again.
func TestGameFilterForeignService(t *testing.T) {
	a, f, sh := start(t, func(f *backend.Fake) {
		withService(f)
		f.Update(func(d *backend.FakeData) { d.Status.Installed, d.Status.InstalledEngine = "", "" })
	})
	a.SetGameFilter(2)
	a.wait()
	if got := sh.get(&sh.asks); len(got) != 0 {
		t.Errorf("asks = %q", got)
	}
	if slices.Contains(f.Calls(), "Install") {
		t.Errorf("calls = %v", f.Calls())
	}
}

func TestGamesNoChange(t *testing.T) {
	a, f, sh := start(t, withService)
	sh.on(WinGames, func() { a.GamesApply(nil, nil) })
	a.ClickGames()
	a.wait()
	if c := f.Calls(); len(c) != 0 {
		t.Errorf("calls = %v", c)
	}
	if got := sh.get(&sh.asks); len(got) != 0 {
		t.Errorf("asks = %q", got)
	}

	sh.on(WinGames, func() { a.GamesApply([]string{"sky"}, nil) })
	sh.answer(false)
	a.ClickGames()
	a.wait()
	if got := sh.get(&sh.asks); !slices.Equal(got, []string{en("GamesNeedInstall", "flowseal-z1/general")}) {
		t.Errorf("asks = %q", got)
	}
	if slices.Contains(f.Calls(), "Install") {
		t.Errorf("calls = %v", f.Calls())
	}
}

func TestGamesApply(t *testing.T) {
	// A bypass of Run: the change needs a new Run, thus a message box.
	a, f, sh := start(t, func(f *backend.Fake) { f.Update(func(d *backend.FakeData) { d.Status.BypassRunning = true }) })
	sh.on(WinGames, func() {
		v := a.GamesView()
		if len(v) != 2 || v[0].Checked {
			t.Errorf("games view = %+v", v)
		}
		// The UI is in en. photon has only a ru text: the view shows it.
		if len(v) == 2 && (v[0].About != "Game UDP" || v[1].About != "UDP Photon") {
			t.Errorf("games about = %q, %q", v[0].About, v[1].About)
		}
		if len(v) == 2 && (len(v[0].Options) != 0 || !v[0].HasLists || len(v[1].Options) != 1 ||
			v[1].Options[0].ID != "ipset" || v[1].Options[0].Checked || v[1].Options[0].Title != "Only the subnets of the list") {
			t.Errorf("games options = %+v", v)
		}
		a.GamesApply([]string{"photon", "nope"}, map[string]map[string]bool{"photon": {"ipset": true, "nope": true}, "nope": {"x": true}})
	})
	a.ClickGames()
	a.wait()
	s := f.Data().Settings
	if !slices.Equal(s.Games, []string{"photon"}) {
		t.Errorf("games = %v", s.Games)
	}
	if !reflect.DeepEqual(s.GameOptions, map[string]map[string]bool{"photon": {"ipset": true}}) {
		t.Errorf("game options = %v", s.GameOptions)
	}
	if got := sh.get(&sh.infos); !slices.Equal(got, []string{en("GamesNeedRerun")}) {
		t.Errorf("infos = %q", got)
	}

	// The view shows the saved value. A default value is not saved.
	sh.on(WinGames, func() {
		if v := a.GamesView(); len(v) != 2 || !v[1].Checked || !v[1].Options[0].Checked {
			t.Errorf("games view = %+v", v)
		}
		a.GamesApply([]string{"photon"}, map[string]map[string]bool{"photon": {"ipset": false}})
	})
	a.ClickGames()
	a.wait()
	if s := f.Data().Settings; s.GameOptions != nil {
		t.Errorf("game options = %v", s.GameOptions)
	}
}

func TestGamesOpenLists(t *testing.T) {
	a, f, sh := start(t, nil)
	a.GamesOpenLists("sky")
	a.wait()
	if got := f.Data().ListsOpened; !slices.Equal(got, []string{"ipset-sky.txt"}) {
		t.Errorf("opened %v", got)
	}
	a.GamesOpenLists("nope")
	a.wait()
	if got := sh.get(&sh.errors); len(got) != 1 {
		t.Errorf("errors = %q", got)
	}
}

func TestPickAbout(t *testing.T) {
	both := map[string]string{"ru": "Р", "en": "E"}
	for _, tc := range []struct {
		about map[string]string
		lang  string
		want  string
	}{
		{both, "ru", "Р"},
		{both, "en", "E"},
		{both, "de", "E"},
		{map[string]string{"ru": "Р"}, "en", "Р"},
		{map[string]string{"en": "E", "ru": ""}, "ru", "E"},
		{nil, "ru", ""},
	} {
		if got := pickAbout(tc.about, tc.lang); got != tc.want {
			t.Errorf("pickAbout(%q, %q) = %q, want %q", tc.about, tc.lang, got, tc.want)
		}
	}
}

func TestMainCloseWithTray(t *testing.T) {
	a, _, sh := start(t, nil)
	if !Closing(a, WinMain) {
		t.Error("main did not close with the tray off")
	}
	a.SetTrayWatch(true)
	a.wait()
	if Closing(a, WinMain) {
		t.Error("main closed with the tray on")
	}
	if got := sh.get(&sh.hidden); !slices.Equal(got, []string{WinMain}) {
		t.Errorf("hidden = %v", got)
	}
	sh.mu.Lock()
	on, tray := sh.trayOn, sh.tray
	sh.mu.Unlock()
	if !on || tray.StartEnabled || tray.StopEnabled {
		t.Errorf("tray %v %+v", on, tray)
	}
}

func TestDiagRun(t *testing.T) {
	a, f, sh := start(t, nil)
	sh.on(WinDiag, func() {
		go func() {
			v := a.DiagView()
			if len(v.Rows) != 7 || !v.Rows[5].HasAction || v.Rows[0].HasAction {
				t.Errorf("diag view = %+v", v)
			}
			a.DiagRun(0)
			a.DiagRun(5)
			eventually(t, func() bool {
				v := a.DiagView()
				return !v.Busy && v.Rows[5].Status == string(backend.DiagOK)
			})
			a.CloseDialog(WinDiag)
		}()
	})
	a.ClickDiag()
	a.wait()
	if c := f.Calls(); !slices.Equal(c, []string{"RunDiagAction"}) {
		t.Errorf("calls = %v", c)
	}
	if !strings.Contains(a.StatusText(), en("DiagDone")) {
		t.Error("the journal has no DiagDone")
	}
}

func TestStrategyNoneReboot(t *testing.T) {
	a, f, sh := start(t, nil)
	sh.answer(true, true)
	a.StrategyNone()
	a.wait()
	if d := f.Data(); d.NetworkResets != 1 || d.Reboots != 1 {
		t.Errorf("resets %d, reboots %d", d.NetworkResets, d.Reboots)
	}
	f.FailNext("NetworkReset", errSample)
	sh.answer(true)
	a.StrategyNone()
	a.wait()
	want := en("StratNoneFail") + "\n\nnetsh winsock reset: FAIL"
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{want}) {
		t.Errorf("errors = %q", got)
	}
}

func TestStopClosesDialog(t *testing.T) {
	a, _, sh := start(t, nil)
	opened := make(chan struct{})
	sh.on(WinStatus, func() { close(opened) })
	a.ClickStatus()
	<-opened
	Stop(a)
	if got := sh.get(&sh.closed); !slices.Equal(got, []string{WinStatus}) {
		t.Errorf("closed = %v", got)
	}
}

func TestStartTwice(t *testing.T) {
	a, f, _ := start(t, nil)
	before := len(f.Calls())
	if err := Start(a); err != nil {
		t.Fatal(err)
	}
	a.wait()
	if n := len(f.Calls()); n != before {
		t.Errorf("the second Start made %d calls", n-before)
	}
}

func TestSetIPSetChangesFile(t *testing.T) {
	a, f, sh := start(t, withService)
	sh.answer(true)
	a.SetIPSet(slices.Index(backend.IPSetModes, backend.IPSetAny))
	a.wait()
	if m := f.Data().IPSet; m != backend.IPSetAny {
		t.Errorf("ipset = %q", m)
	}
	if v := a.Main(); v.IPSet != slices.Index(backend.IPSetModes, backend.IPSetAny) {
		t.Errorf("combo index = %d", v.IPSet)
	}
	// The engine reads the changed file by itself: no dialog, no restart.
	if got := sh.get(&sh.infos); len(got) != 0 {
		t.Errorf("infos = %q", got)
	}
	if got := sh.get(&sh.asks); len(got) != 0 {
		t.Errorf("asks = %q", got)
	}
	for _, c := range f.Calls() {
		if c == "SaveSettings" || strings.HasPrefix(c, "Stop") || strings.HasPrefix(c, "Start") {
			t.Errorf("SetIPSet called %s", c)
		}
	}
	// With no backup, "loaded" fails and the combo box shows the file.
	f.Update(func(d *backend.FakeData) { d.IPSetBackup = false })
	a.SetIPSet(slices.Index(backend.IPSetModes, backend.IPSetLoaded))
	a.wait()
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{en("IpsetNoBackup")}) {
		t.Errorf("errors = %q", got)
	}
	if v := a.Main(); v.IPSet != slices.Index(backend.IPSetModes, backend.IPSetAny) {
		t.Errorf("combo index after the error = %d", v.IPSet)
	}
}

func TestStartSyncsTrayTask(t *testing.T) {
	_, f, _ := start(t, func(f *backend.Fake) {
		f.Update(func(d *backend.FakeData) { d.Settings.TrayWatch = true })
	})
	if !f.Data().TrayTask {
		t.Error("Start did not make the tray task")
	}
}

// TestIconFollowsStatus checks that the icon follows the status of each
// refresh, also after the tray menu items, and that a status that does not
// change sends no icon again.
func TestIconFollowsStatus(t *testing.T) {
	a, _, sh := start(t, nil)
	if got := sh.iconCalls(); !slices.Equal(got, []Icon{IconIdle}) {
		t.Fatalf("no service: icons = %v", got)
	}
	a.refresh()
	if got := sh.iconCalls(); len(got) != 1 {
		t.Errorf("the same status sent the icon again: %v", got)
	}

	a, f, sh := start(t, withService)
	if got := sh.iconCalls(); !slices.Equal(got, []Icon{IconLive}) {
		t.Fatalf("service runs: icons = %v", got)
	}
	a.TrayStop()
	a.wait()
	if got := sh.iconCalls(); !slices.Equal(got, []Icon{IconLive, IconIdle}) {
		t.Fatalf("after Stop: icons = %v (service %q)", got, f.Data().Status.Service)
	}
	a.TrayStart()
	a.wait()
	a.refresh()
	if got := sh.iconCalls(); !slices.Equal(got, []Icon{IconLive, IconIdle, IconLive}) {
		t.Errorf("after Start: icons = %v", got)
	}
}

// trayAlert gives the alert of the last tray view.
func (s *fakeShell) trayAlert() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tray.Alert
}

func TestIconWarnAndError(t *testing.T) {
	a, f, sh := start(t, withService)
	a.TrayStop()
	a.wait()
	f.FailNext("StartService", errSample)
	a.TrayStart()
	a.wait()
	a.refresh()
	want := []Icon{IconLive, IconIdle, IconError}
	if got := sh.iconCalls(); !slices.Equal(got, want) {
		t.Fatalf("after a failed Start: icons = %v", got)
	}
	if got := sh.trayAlert(); got != en("AlertLastError") {
		t.Errorf("tray alert = %q", got)
	}
	a.refresh()
	if got := sh.iconCalls(); len(got) != len(want) {
		t.Errorf("the same status sent the icon again: %v", got)
	}

	// A good Start clears the error.
	a.TrayStart()
	a.wait()
	a.refresh()
	want = append(want, IconLive)
	if got := sh.iconCalls(); !slices.Equal(got, want) {
		t.Fatalf("after Start: icons = %v", got)
	}
	if got := sh.trayAlert(); got != "" {
		t.Errorf("tray alert = %q", got)
	}

	// Two engines that run are a warning.
	f.Update(func(d *backend.FakeData) { d.Status.BypassExes = []string{"winws.exe", "winws2.exe"} })
	a.refresh()
	want = append(want, IconWarn)
	if got := sh.iconCalls(); !slices.Equal(got, want) {
		t.Fatalf("two engines: icons = %v", got)
	}
	if got := sh.trayAlert(); got != en("AlertTwoEngines") {
		t.Errorf("tray alert = %q", got)
	}

	// No WinDivert64.sys and no bypass is an error.
	f.Update(func(d *backend.FakeData) {
		d.Status.DivertSys = false
		d.Status.BypassRunning = false
		d.Status.BypassExes = nil
		d.Status.Service = backend.ServiceStopped
	})
	a.refresh()
	want = append(want, IconError)
	if got := sh.iconCalls(); !slices.Equal(got, want) {
		t.Fatalf("no sys: icons = %v", got)
	}
	if got := sh.trayAlert(); got != en("AlertNoSys") {
		t.Errorf("tray alert = %q", got)
	}
}

func TestTrayWatchTask(t *testing.T) {
	a, f, sh := start(t, nil)
	a.SetTrayWatch(true)
	a.wait()
	if d := f.Data(); !d.TrayTask || !d.Settings.TrayWatch {
		t.Errorf("task %v, setting %v", d.TrayTask, d.Settings.TrayWatch)
	}
	f.FailNext("SetTrayAtLogon", errSample)
	a.SetTrayWatch(false)
	a.wait()
	if d := f.Data(); !d.TrayTask || !d.Settings.TrayWatch {
		t.Errorf("after a fail: task %v, setting %v", d.TrayTask, d.Settings.TrayWatch)
	}
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{en("TrayTaskFail", "sample")}) {
		t.Errorf("errors = %q", got)
	}
	if a.Main().TrayWatch != true {
		t.Error("the box changed after a fail")
	}
}

func TestForeignEngineAsk(t *testing.T) {
	foreign := func(f *backend.Fake) {
		f.Update(func(d *backend.FakeData) { d.Foreign = []string{"winws.exe (PID 7)"} })
	}
	a, f, sh := start(t, foreign)
	a.StrategyRun("flowseal-z1/general", string(spec.Winws))
	a.wait()
	if slices.Contains(f.Calls(), "Run") {
		t.Fatal("Run ran with the answer No")
	}
	want := en("EngineForeignAsk", "winws.exe (PID 7)")
	if got := sh.get(&sh.asks); !slices.Equal(got, []string{want}) {
		t.Errorf("asks = %q", got)
	}
	if !strings.Contains(a.StatusText(), en("EngineForeignKeep", "winws.exe (PID 7)")) {
		t.Error("the journal has no EngineForeignKeep")
	}
	a.StrategyInstall("flowseal-z1/general", string(spec.Winws))
	a.wait()
	if slices.Contains(f.Calls(), "Install") {
		t.Fatal("Install ran with the answer No")
	}
	sh.answer(true)
	a.StrategyInstall("flowseal-z1/general", string(spec.Winws))
	a.wait()
	if d := f.Data(); d.Status.Installed != "flowseal-z1/general" || len(d.Foreign) != 0 {
		t.Errorf("installed %q, foreign %v", d.Status.Installed, d.Foreign)
	}
	if len(sh.get(&sh.errors)) != 0 {
		t.Errorf("errors = %q", sh.get(&sh.errors))
	}
}

// TestForeignEngineAskStart checks that Start asks about an engine of an
// other program, as Run does: the start of the service stops it.
func TestForeignEngineAskStart(t *testing.T) {
	a, f, sh := start(t, func(f *backend.Fake) {
		f.Update(func(d *backend.FakeData) {
			d.Status.Installed = "flowseal-z1/general"
			d.Status.InstalledEngine = spec.Winws
			d.Status.Service = backend.ServiceStopped
			d.Foreign = []string{"winws.exe (PID 7)"}
		})
	})
	a.ClickStart()
	a.wait()
	if slices.Contains(f.Calls(), "StartService") {
		t.Fatal("StartService ran with the answer No")
	}
	want := en("EngineForeignAsk", "winws.exe (PID 7)")
	if got := sh.get(&sh.asks); !slices.Equal(got, []string{want}) {
		t.Errorf("asks = %q", got)
	}
	sh.answer(true)
	a.ClickStart()
	a.wait()
	if d := f.Data(); d.Status.Service != backend.ServiceRunning || len(d.Foreign) != 0 {
		t.Errorf("service %v, foreign %v", d.Status.Service, d.Foreign)
	}
}

func TestRunUpdaters(t *testing.T) {
	a, f, _ := start(t, nil)
	a.runUpdaters()
	if d := f.Data(); d.UpdaterRuns != 0 {
		t.Fatalf("the updater ran with no game on: %d", d.UpdaterRuns)
	}
	a, f, _ = start(t, func(f *backend.Fake) {
		f.Update(func(d *backend.FakeData) {
			d.Settings.Games = []string{"photon", "sky"}
			d.UpdaterAdded = []string{"203.0.113.2/32"}
		})
	})
	a.runUpdaters()
	if d := f.Data(); d.UpdaterRuns != 1 {
		t.Fatalf("updater runs: %d", d.UpdaterRuns)
	}
	if !strings.Contains(a.StatusText(), en("GameListAdded", "Sky", "203.0.113.2/32")) {
		t.Error("the journal has no GameListAdded")
	}
	// The same error goes to the journal one time.
	fail := en("GameUpdaterFail", "Sky", errSample.Error())
	for range 2 {
		f.FailNext("RunUpdater", errSample)
		a.runUpdaters()
	}
	if n := strings.Count(a.StatusText(), fail); n != 1 {
		t.Errorf("GameUpdaterFail lines: %d", n)
	}
	// After a run with no error, the error goes to the journal again.
	a.runUpdaters()
	f.FailNext("RunUpdater", errSample)
	a.runUpdaters()
	if n := strings.Count(a.StatusText(), fail); n != 2 {
		t.Errorf("GameUpdaterFail lines after a good run: %d", n)
	}
}
