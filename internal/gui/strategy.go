package gui

import (
	"context"
	"slices"
	"strings"

	"github.com/NONERUN/zapman/internal/gui/backend"
	"github.com/NONERUN/zapman/internal/spec"
)

// stratDialog is the state of the Strategy dialog.
type stratDialog struct {
	// engineOK tells which engines have their files in bin.
	engineOK map[spec.Engine]bool
	// tests tells that the dialog closed with the Run tests button.
	tests bool
}

// StrategyItem is an item of the strategy list.
type StrategyItem struct {
	Name string
	// Label is the name with the mark of the running or installed strategy.
	Label string
}

// StrategyView is the state of the Strategy dialog.
type StrategyView struct {
	Engine string
	// Items are only the strategies that the engine can build.
	Items []StrategyItem
	// Selected is the index of the selected item. It is -1 when no item is
	// selected: the strategy of the dialog is not in Items.
	Selected int
	// Note tells why no item is selected, else it is empty.
	Note string
	// EngineOK tells if bin has the files of the engine. Run and Install
	// are on when EngineOK and an item is selected.
	EngineOK bool
}

// ClickStrategy opens the Strategy dialog.
func (a *App) ClickStrategy() { a.goFlow(a.strategyFlow) }

// strategyFlow shows the Strategy dialog, as Show-StrategyDialog does.
// After the Run tests button it starts the tests.
func (a *App) strategyFlow() {
	a.mu.Lock()
	n := len(a.strategies)
	a.mu.Unlock()
	if n == 0 {
		a.shell.Error(a.t("NoStrategies"))
		return
	}
	ok := map[spec.Engine]bool{}
	for _, e := range []spec.Engine{spec.Winws, spec.Winws2} {
		ok[e] = a.be.CheckEngine(a.ctx, e) == nil
	}
	a.mu.Lock()
	a.stratDlg = stratDialog{engineOK: ok}
	a.mu.Unlock()
	a.showDialog(WinStrategy, "StratTitle")
	a.refresh()
	a.mu.Lock()
	tests := a.stratDlg.tests
	a.stratDlg.tests = false
	a.mu.Unlock()
	if tests {
		a.testsFlow()
	}
}

// StrategyView gives the state of the Strategy dialog for the engine. An
// empty engine is the engine of the settings. The list has only the
// strategies that the engine can build. Picked is the strategy that the user
// selected in the dialog; when it is empty, the dialog selects the running or
// installed strategy, else the first item. When the engine cannot build this
// strategy, no item is selected and Note tells the user to choose one: the
// dialog does not select an other strategy.
func (a *App) StrategyView(engine, picked string) StrategyView {
	e := spec.Engine(engine)
	if e != spec.Winws && e != spec.Winws2 {
		e = a.engine()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	v := StrategyView{Engine: string(e), Selected: -1, EngineOK: a.stratDlg.engineOK[e]}
	st := a.status
	pick := picked
	if pick == "" && st.BypassRunning {
		pick = st.Running
	}
	if pick == "" {
		pick = st.Installed
	}
	for _, s := range a.strategies {
		if !s.Supports(e) {
			continue
		}
		it := StrategyItem{Name: s.Name, Label: s.Name}
		switch {
		case st.BypassRunning && s.Name == st.Running:
			it.Label += a.tLocked("StratMarkRun")
		case s.Name == st.Installed:
			it.Label += a.tLocked("StratMarkService")
		}
		if s.Name == pick {
			v.Selected = len(v.Items)
		}
		v.Items = append(v.Items, it)
	}
	known := slices.ContainsFunc(a.strategies, func(s backend.StrategyInfo) bool { return s.Name == pick })
	switch {
	case len(v.Items) == 0:
		v.Note = a.tLocked("StratNoneEngine", string(e))
	case v.Selected >= 0:
	case known:
		v.Note = a.tLocked("StratNoEngine", pick, string(e))
	default:
		// The strategy of the service is not in the catalog, or there is no
		// strategy to keep.
		v.Selected = 0
	}
	return v
}

// StrategyRun runs the strategy with no service.
func (a *App) StrategyRun(name, engine string) {
	e, ok := a.pickStrategy(name, engine)
	if !ok {
		return
	}
	a.goTask(func() {
		st := a.statusNow()
		if st.Live() && !a.shell.Ask(a.t("ConfirmRunOver"), false) {
			return
		}
		if !a.foreignOK() {
			a.emit(EvStrategy)
			return
		}
		a.action("BtnRunSelected", func(ctx context.Context) error {
			if err := a.saveSettings(func(s *backend.Settings) { s.Engine = e }); err != nil {
				return err
			}
			if err := a.be.Run(ctx, name, e); err != nil {
				return err
			}
			a.reloadSettings()
			a.clearLastError()
			a.logLine(a.t("RunDone", name))
			return nil
		})
		a.emit(EvStrategy)
	})
}

// StrategyInstall installs the service with the strategy. On success the
// dialog closes.
func (a *App) StrategyInstall(name, engine string) {
	e, ok := a.pickStrategy(name, engine)
	if !ok {
		return
	}
	a.goTask(func() {
		if !a.foreignOK() {
			a.emit(EvStrategy)
			return
		}
		done := a.action("BtnInstall", func(ctx context.Context) error {
			if err := a.saveSettings(func(s *backend.Settings) { s.Engine = e }); err != nil {
				return err
			}
			if err := a.be.Install(ctx, name, e); err != nil {
				return err
			}
			a.reloadSettings()
			a.clearLastError()
			a.logLine(a.t("InstallDone", name))
			return nil
		})
		if done {
			a.closeDialog(WinStrategy, nil)
		} else {
			a.emit(EvStrategy)
		}
	})
}

// foreignOK asks the user when a winws.exe or winws2.exe runs that zapman
// did not start: Run and Install stop it. It returns false when the user
// says No. When the list of processes cannot be read, it writes the error
// to the journal and returns true.
func (a *App) foreignOK() bool {
	list, err := a.be.ForeignEngines(a.ctx)
	if err != nil {
		a.logLine(a.errText(err))
		return true
	}
	if len(list) == 0 {
		return true
	}
	names := strings.Join(list, ", ")
	if a.shell.Ask(a.t("EngineForeignAsk", names), false) {
		return true
	}
	a.logLine(a.t("EngineForeignKeep", names))
	return false
}

// pickStrategy checks the strategy name and the engine of the dialog. On a
// bad name it shows NoStrategies, as Get-SelectedStrategy does. When the
// engine cannot build the strategy, it shows StratNoEngine.
func (a *App) pickStrategy(name, engine string) (spec.Engine, bool) {
	e := spec.Engine(engine)
	a.mu.Lock()
	found, supported := false, false
	for _, s := range a.strategies {
		if s.Name == name {
			found, supported = true, s.Supports(e)
		}
	}
	a.mu.Unlock()
	if !found || (e != spec.Winws && e != spec.Winws2) {
		a.goTask(func() { a.shell.Error(a.t("NoStrategies")) })
		return "", false
	}
	if !supported {
		a.goTask(func() { a.shell.Error(a.t("StratNoEngine", name, string(e))) })
		return "", false
	}
	return e, true
}

// StrategyTests saves the engine and closes the dialog; then the tests
// start.
func (a *App) StrategyTests(engine string) {
	e := spec.Engine(engine)
	if e != spec.Winws && e != spec.Winws2 {
		return
	}
	a.goTask(func() {
		if err := a.saveSettings(func(s *backend.Settings) { s.Engine = e }); err != nil {
			a.shell.Error(a.errText(err))
			return
		}
		a.mu.Lock()
		a.stratDlg.tests = true
		a.mu.Unlock()
		a.closeDialog(WinStrategy, nil)
	})
}

// StrategyNone resets the network stack, as the None work? button does.
func (a *App) StrategyNone() {
	a.goTask(func() {
		if !a.shell.Ask(a.t("StratNoneConfirm"), false) {
			return
		}
		var text string
		var resetErr error
		ran := a.action("BtnStratNone", func(ctx context.Context) error {
			text, resetErr = a.be.NetworkReset(ctx)
			return nil
		})
		if !ran {
			return
		}
		if text != "" {
			a.logLine(text)
		}
		if resetErr != nil {
			if text == "" {
				text = a.errText(resetErr)
			}
			a.shell.Error(a.t("StratNoneFail") + "\n\n" + text)
			return
		}
		if a.shell.Ask(a.t("StratNoneDoneReboot"), false) {
			if err := a.be.Reboot(a.ctx); err != nil {
				a.shell.Error(a.errText(err))
			}
			return
		}
		a.shell.Info(a.t("StratNoneRebootLater"))
	})
}
