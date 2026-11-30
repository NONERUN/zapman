package gui

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/NONERUN/zapman/internal/gui/backend"
	"github.com/NONERUN/zapman/internal/gui/i18n"
	"github.com/NONERUN/zapman/internal/spec"
)

// MainView is the state of the main window.
type MainView struct {
	Title   string
	Lang    string
	Status  StatusLabels
	Busy    bool
	HasSvc  bool
	HasStrt bool
	// GameFilter and IPSet are the indexes of the combo boxes.
	GameFilter int
	IPSet      int
	AutoUpdate bool
	TrayWatch  bool
}

// Main gives the state of the main window.
func (a *App) Main() MainView {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := MainView{
		Title:      i18n.T(a.lang, "AppTitle", a.be.Version().App),
		Lang:       a.lang,
		Status:     statusLabels(a.lang, a.status, len(a.strategies) > 0, a.lastError),
		Busy:       a.busy,
		HasSvc:     a.status.HasService(),
		HasStrt:    len(a.strategies) > 0,
		GameFilter: max(0, slices.Index(backend.GameFilterModes, a.settings.GameFilter)),
		IPSet:      max(0, slices.Index(backend.IPSetModes, a.ipset)),
		AutoUpdate: a.settings.AutoUpdateCheck,
		TrayWatch:  a.settings.TrayWatch,
	}
	return v
}

// SetLanguage sets the UI language and saves it.
func (a *App) SetLanguage(lang string) {
	if !i18n.Valid(lang) {
		return
	}
	a.goTask(func() {
		if err := a.saveSettings(func(s *backend.Settings) { s.Language = lang }); err != nil {
			a.fail(err)
			return
		}
		a.mu.Lock()
		a.lang = lang
		a.mu.Unlock()
		a.shell.SetTitle(WinMain, a.t("AppTitle", a.be.Version().App))
		a.emit(EvLang)
		a.refresh()
	})
}

// ClickStart starts the installed service.
func (a *App) ClickStart() { a.goFlow(a.startService) }

// startService starts the service. The start stops all engine processes,
// thus it asks about an engine of an other program first, as Run does.
func (a *App) startService() {
	if !a.foreignOK() {
		return
	}
	a.action("BtnStart", func(ctx context.Context) error {
		ran := a.statusNow().Service == backend.ServiceRunning
		if err := a.be.StartService(ctx); err != nil {
			return err
		}
		a.clearLastError()
		st := a.statusNow()
		switch {
		case ran:
			a.logLine(a.t("StartAlready"))
		case st.Installed != "":
			a.logLine(a.t("StartDoneName", st.Installed))
		default:
			a.logLine(a.t("StartDone"))
		}
		return nil
	})
}

// ClickStop stops the bypass and the service.
func (a *App) ClickStop() { a.goFlow(a.stopBypass) }

func (a *App) stopBypass() {
	a.action("BtnStop", func(ctx context.Context) error {
		if err := a.be.Stop(ctx); err != nil {
			return err
		}
		a.logLine(a.t("StopDone"))
		return nil
	})
}

// ClickRemove removes the services. It does not ask, as in the PS GUI.
func (a *App) ClickRemove() {
	a.goFlow(func() {
		a.action("BtnRemove", func(ctx context.Context) error {
			if err := a.be.RemoveServices(ctx); err != nil {
				return err
			}
			a.logLine(a.t("RemoveDone"))
			return nil
		})
	})
}

// restartService stops the bypass and starts the service again, after a
// change of a filter or a fake.
func (a *App) restartService() {
	a.action("BtnStop", func(ctx context.Context) error {
		if err := a.be.Stop(ctx); err != nil {
			return err
		}
		if err := a.be.StartService(ctx); err != nil {
			return err
		}
		a.clearLastError()
		a.logLine(a.t("StartDone"))
		return nil
	})
}

// ClickStatus opens the Status dialog.
func (a *App) ClickStatus() {
	a.mu.Lock()
	busy := a.busy
	a.mu.Unlock()
	if busy {
		return
	}
	a.goFlow(func() { a.showDialog(WinStatus, "StatusDlgTitle") })
}

// StatusText gives the text of the Status dialog.
func (a *App) StatusText() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	lines := statusLines(a.lang, a.be.Version(), a.status, a.configErr, a.lastError)
	text := ""
	for _, l := range lines {
		text += l + "\n"
	}
	return text + "\n" + i18n.T(a.lang, "JournalHeader") + "\n" + a.journal.text()
}

// SetGameFilter saves the Game Filter mode of the combo box index.
func (a *App) SetGameFilter(idx int) {
	if idx < 0 || idx >= len(backend.GameFilterModes) {
		return
	}
	a.goFlow(func() {
		a.mu.Lock()
		same := a.settings.GameFilter == backend.GameFilterModes[idx]
		a.mu.Unlock()
		if same {
			return
		}
		err := a.saveSettings(func(s *backend.Settings) { s.GameFilter = backend.GameFilterModes[idx] })
		if err != nil {
			a.fail(err)
			return
		}
		a.afterGameChange("GameHintInstall", "GameHintRerun", "FilterNeedRerun", "FilterNeedInstall")
	})
}

// afterGameChange tells how to apply a change of the game rules. With a
// service of a strategy of the catalog, it can install the same strategy
// with the same engine again. For an other service, the journal tells to
// install the service again. Without a service, a message box (rerunKey)
// shows only when a bypass runs: else the next Run takes the change.
func (a *App) afterGameChange(hintInstall, hintRerun, rerunKey, askKey string) {
	svc := a.hasService()
	if svc {
		a.logLine(a.t(hintInstall))
	} else {
		a.logLine(a.t(hintRerun))
	}
	a.emit(EvMain)
	if !svc {
		if a.statusNow().BypassRunning {
			a.shell.Info(a.t(rerunKey))
		}
		return
	}
	a.mu.Lock()
	name, e := a.status.Installed, a.status.InstalledEngine
	known := slices.ContainsFunc(a.strategies, func(s backend.StrategyInfo) bool { return s.Name == name })
	a.mu.Unlock()
	if name == "" || e == "" || !known {
		return
	}
	if a.shell.Ask(a.t(askKey, name), true) {
		a.reinstall(name, e)
	}
}

// warnNotSaved writes an error with the key backend.SelectionNotSaved to the
// journal and gives nil: the engine or the service works. It gives other
// errors as they are.
func (a *App) warnNotSaved(err error) error {
	var m *backend.MsgError
	if errors.As(err, &m) && m.Key == backend.SelectionNotSaved {
		a.logLine(a.errText(err))
		return nil
	}
	return err
}

// reinstall installs the service again with the strategy and the engine.
func (a *App) reinstall(name string, e spec.Engine) {
	if !a.foreignOK() {
		return
	}
	a.action("BtnInstall", func(ctx context.Context) error {
		if err := a.warnNotSaved(a.be.Install(ctx, name, e)); err != nil {
			return err
		}
		a.reloadSettings()
		a.clearLastError()
		a.logLine(a.t("InstallDone", name))
		return nil
	})
}

// SetIPSet changes user/ipset-all.txt to the IPSet Filter mode of the
// combo box index. A running engine reads the changed file again by itself
// (it compares the time and the size of the file), thus no restart is
// necessary.
func (a *App) SetIPSet(idx int) {
	if idx < 0 || idx >= len(backend.IPSetModes) {
		return
	}
	mode := backend.IPSetModes[idx]
	a.goFlow(func() {
		if err := a.be.SetIPSet(a.ctx, mode); err != nil {
			a.fail(err)
			return
		}
		a.mu.Lock()
		a.ipset = mode
		a.mu.Unlock()
		a.logLine(a.t("IpsetSaved"))
		a.emit(EvMain)
	})
}

// SetAutoUpdate saves the Auto-Update Check box.
func (a *App) SetAutoUpdate(on bool) {
	a.goTask(func() {
		if err := a.saveSettings(func(s *backend.Settings) { s.AutoUpdateCheck = on }); err != nil {
			a.fail(err)
			return
		}
		if on {
			a.logLine(a.t("AutoOn"))
		} else {
			a.logLine(a.t("AutoOff"))
		}
		a.emit(EvMain)
	})
}

// SetTrayWatch makes or removes the logon task of the tray, saves the Tray
// icon box and shows or removes the icon. As Set-ZapmanTrayWatchEnabled,
// it changes the task first; when the task fails, the box does not change.
func (a *App) SetTrayWatch(on bool) {
	a.goTask(func() {
		// Two fast clicks: the task and the box change in the order of
		// the clicks.
		a.trayMu.Lock()
		defer a.trayMu.Unlock()
		if err := a.be.SetTrayAtLogon(a.ctx, on); err != nil {
			a.fail(backend.Msg("TrayTaskFail", a.errText(err)))
			a.emit(EvMain)
			return
		}
		if err := a.saveSettings(func(s *backend.Settings) { s.TrayWatch = on }); err != nil {
			a.fail(err)
			return
		}
		if on {
			a.logLine(a.t("TrayOn"))
		} else {
			a.logLine(a.t("TrayOff"))
		}
		a.refresh()
	})
}

// ClickIPSet downloads the ipset list.
func (a *App) ClickIPSet() {
	a.goFlow(func() {
		a.action("BtnIpset", func(ctx context.Context) error {
			err := a.download(ctx, "IpsetTitle", func(ctx context.Context, p backend.Progress) error {
				return a.be.DownloadIPSet(ctx, p)
			})
			if isCancel(err) {
				a.logLine(a.t("IpsetCancel"))
				return nil
			}
			if err != nil {
				return err
			}
			a.logLine(a.t("IpsetOk"))
			return nil
		})
	})
}

// ClickHosts compares the hosts file with the template.
func (a *App) ClickHosts() {
	a.goFlow(func() {
		a.action("BtnHosts", func(ctx context.Context) error {
			var hc backend.HostsCheck
			err := a.download(ctx, "HostsTitle", func(ctx context.Context, p backend.Progress) error {
				var err error
				hc, err = a.be.CheckHosts(ctx, p)
				return err
			})
			if isCancel(err) {
				a.logLine(a.t("HostsCancel"))
				return nil
			}
			if err != nil {
				return backend.Msg("HostsFail", a.errText(err))
			}
			if !hc.NeedsUpdate {
				a.shell.Info(a.t("HostsOk"))
				a.logLine(a.t("HostsOk"))
				return nil
			}
			a.mu.Lock()
			a.hosts = hc
			a.mu.Unlock()
			a.showDialog(WinHosts, "HostsTitle")
			a.logLine(a.t("HostsNeed"))
			return nil
		})
	})
}

// HostsView gives the template of the Hosts dialog.
func (a *App) HostsView() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hosts.Template
}

// HostsOpen opens the system hosts file.
func (a *App) HostsOpen() {
	a.goTask(func() {
		if err := a.be.OpenHosts(a.ctx); err != nil {
			a.shell.Error(a.errText(err))
		}
	})
}

// releaseRE is a release tag. It is the same as in web.ParseVersion; the
// GUI logic does not import the network package.
var releaseRE = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// parseRelease gives the three numbers of a release tag vMAJOR.MINOR.PATCH.
// It gives false for all other text: a dev build, a pseudo-version, a tag
// with +dirty, an empty text.
func parseRelease(tag string) ([3]int, bool) {
	var n [3]int
	m := releaseRE.FindStringSubmatch(strings.TrimSpace(tag))
	if m == nil {
		return n, false
	}
	for i := range n {
		v, err := strconv.Atoi(m[i+1])
		if err != nil {
			return n, false
		}
		n[i] = v
	}
	return n, true
}

// compareRelease compares two releases as numbers: -1, 0 or +1.
func compareRelease(a, b [3]int) int {
	for i := range a {
		if c := cmp.Compare(a[i], b[i]); c != 0 {
			return c
		}
	}
	return 0
}

// Tray gives the state of the tray icon.
func (a *App) Tray() TrayView {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, alert := a.iconLocked()
	return trayView(a.lang, a.status, alert)
}

// TrayOpen shows the main window.
func (a *App) TrayOpen() {
	a.shell.OpenWindow(WinMain, a.t("AppTitle", a.be.Version().App))
}

// TrayStart starts the service from the tray menu. As the buttons of the
// main window, it does nothing when an other flow runs (for example the
// tests).
func (a *App) TrayStart() { a.goFlow(a.startService) }

// TrayStop stops the bypass from the tray menu. It does nothing when an
// other flow runs.
func (a *App) TrayStop() { a.goFlow(a.stopBypass) }
