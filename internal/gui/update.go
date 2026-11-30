package gui

import (
	"context"
	"errors"

	"github.com/NONERUN/zapman/internal/gui/backend"
)

// ClickUpdate is the one update button of the main window. It finds the
// latest published release and tells the result. When the release is newer,
// it asks the user, downloads and checks the archive, and starts the update
// program of the new version (zapman.exe -install-to). That program does the
// update; then the new zapman starts and closes this one. A dev build gets
// only a message: it has no release to compare.
func (a *App) ClickUpdate() {
	a.goFlow(func() {
		a.action("BtnUpdate", func(ctx context.Context) error {
			rel, ok := a.newRelease(ctx, true)
			if !ok {
				return nil
			}
			return a.install(ctx, rel)
		})
	})
}

// autoUpdate is the Auto-Update Check at the start. It does not block the
// window and it tells only about a newer release: then it asks as
// ClickUpdate does. When another flow runs, it does not ask; the journal
// has the line about the new release.
func (a *App) autoUpdate() {
	ctx, cancel := context.WithTimeout(a.ctx, a.opt.VersionTimeout)
	rel, ok := a.newRelease(ctx, false)
	cancel()
	if !ok || a.ctx.Err() != nil {
		return
	}
	a.goFlow(func() {
		a.action("BtnUpdate", func(ctx context.Context) error {
			return a.install(ctx, rel)
		})
	})
}

// newRelease gets the latest published release and gives true when it is
// newer than this build. With report true, it shows each other result in a
// message; with report false, it writes only a failure to the journal.
func (a *App) newRelease(ctx context.Context, report bool) (backend.Release, bool) {
	rel, err := a.be.LatestRelease(ctx)
	if a.ctx.Err() != nil {
		return rel, false
	}
	ver := a.be.Version()
	local, release := parseRelease(ver.App)
	latest, ok := parseRelease(rel.Tag)
	var info string
	switch {
	case err != nil && !report:
		a.logLine(a.t("AutoFail"))
		return rel, false
	case err != nil:
		info = a.t("UpdateCheckFail", a.errText(err))
	case !ok:
		info = a.t("UpdateCheckFail", rel.Tag)
	case !release:
		// A dev build (dev-<commit>, a pseudo-version, +dirty) has no
		// release to compare. The latest release is only information.
		info = a.t("UpdateDev", ver.App, rel.Tag)
	case compareRelease(latest, local) <= 0:
		info = a.t("VersionLatest", ver.App)
	default:
		a.logLine(a.t("VersionNew", rel.Tag))
		return rel, true
	}
	if report {
		a.shell.Info(info)
		a.logLine(info)
	}
	return rel, false
}

// install asks the user and installs the release.
func (a *App) install(ctx context.Context, rel backend.Release) error {
	ver := a.be.Version()
	if !a.shell.Ask(a.t("UpdateAsk", ver.App, rel.Tag), true) {
		a.logLine(a.t("UpdateNo"))
		return nil
	}

	var dir string
	err := a.download(ctx, "UpdateDownloadTitle", func(ctx context.Context, p backend.Progress) error {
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
