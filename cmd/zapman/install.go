package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/NONERUN/zapman/internal/config"
	"github.com/NONERUN/zapman/internal/engine"
	"github.com/NONERUN/zapman/internal/gui/i18n"
	"github.com/NONERUN/zapman/internal/service"
	"github.com/NONERUN/zapman/internal/update"
)

// runInstall is the run of the flag -install-to: the exe of the new version,
// in the folder of the new version, copies the version into the zapman
// folder root (see update.Install). Then it starts the new zapman.exe there;
// the takeover of instance.go closes the old zapman. The run has no window:
// a message box shows the errors and the files that stay.
func runInstall(root string) error {
	lang := i18n.Pick(installLanguage(root), uiCulture())
	kept, err := install(root)
	switch {
	case err != nil:
		showMessage(i18n.T(lang, "UpdateTitle"), i18n.T(lang, "UpdateFail", err), true)
	case len(kept) > 0:
		showMessage(i18n.T(lang, "UpdateTitle"), i18n.T(lang, "UpdateKept", strings.Join(kept, "\n")), false)
	}
	return err
}

// install gives the files of the user that stay (update.Report.Kept).
func install(root string) ([]string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	m := &service.Manager{Host: service.NewHost()}
	free := func() (func() error, error) {
		st, err := m.Status(nil)
		if err != nil {
			return nil, err
		}
		running := st.Installed && st.State == service.Running
		restart := func() error {
			if !running {
				return nil
			}
			return m.Start()
		}
		return restart, m.FreeBin()
	}
	rep, err := update.Install(filepath.Dir(exe), root, free)
	if rep == nil {
		return nil, err
	}
	// The update is done. An error here is an error of the service start;
	// the new zapman starts also then, and shows the state.
	newExe := filepath.Join(root, update.ExeName)
	if serr := exec.Command(newExe).Start(); serr != nil { //nolint:gosec // G204: the exe of the update in the zapman folder.
		err = errors.Join(err, fmt.Errorf("start %s: %w", newExe, serr))
	}
	return rep.Kept, err
}

// installLanguage gives the language of user/config.json of root, or "".
func installLanguage(root string) string {
	c, err := config.Load(engine.NewLayout(root).ConfigPath())
	if err != nil {
		return ""
	}
	return c.Language
}
