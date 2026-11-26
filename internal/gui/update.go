package gui

import (
	"context"
	"errors"

	"github.com/NONERUN/zapman/internal/gui/backend"
)

// ClickUpdate updates zapman to the latest published release. It finds the
// release, asks the user, downloads and checks the archive, and starts the
// update program of the new version (zapman.exe -install-to). That program
// does the update; then the new zapman starts and closes this one. A dev
// build gets only a message: it has no release to compare.
func (a *App) ClickUpdate() {
	a.goFlow(func() {
		a.action("BtnUpdate", a.update)
	})
}

func (a *App) update(ctx context.Context) error {
	rel, err := a.be.LatestRelease(ctx)
	if isCancel(err) {
		return nil
	}
	if err != nil {
		return backend.Msg("UpdateCheckFail", a.errText(err))
	}
	ver := a.be.Version()
	local, release := parseRelease(ver.App)
	latest, ok := parseRelease(rel.Tag)
	switch {
	case !ok:
		return backend.Msg("UpdateCheckFail", rel.Tag)
	case !release:
		a.shell.Info(a.t("UpdateDev", ver.App, rel.Tag))
		a.logLine(a.t("UpdateDev", ver.App, rel.Tag))
		return nil
	case compareRelease(latest, local) <= 0:
		a.shell.Info(a.t("VersionLatest", ver.App))
		a.logLine(a.t("VersionLatest", ver.App))
		return nil
	}
	if !a.shell.Ask(a.t("UpdateAsk", ver.App, rel.Tag), true) {
		a.logLine(a.t("UpdateNo"))
		return nil
	}

	var dir string
	err = a.download(ctx, "UpdateDownloadTitle", func(ctx context.Context, p backend.Progress) error {
		var err error
		dir, err = a.be.DownloadUpdate(ctx, rel, p)
		return err
	})
	if isCancel(err) {
		a.logLine(a.t("UpdateCancel"))
		return nil
	}
	if err != nil {
		return backend.Msg("UpdateDownloadFail", a.errText(err))
	}

	a.logLine(a.t("UpdateInstalling", rel.Tag))
	err = a.be.InstallUpdate(ctx, dir)
	if errors.Is(err, backend.ErrInstallerFailed) {
		// The update program showed its error.
		a.logLine(a.t("UpdateInstallFail"))
		return nil
	}
	if err != nil {
		return err
	}
	a.logLine(a.t("UpdateDone", rel.Tag))
	return nil
}
