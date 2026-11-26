package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/NONERUN/zapman/internal/gui/backend"
	"github.com/NONERUN/zapman/internal/tools/web"
	"github.com/NONERUN/zapman/internal/update"
)

// updateDir gives the folder where DownloadUpdate unpacks the release:
// update.DownloadDir in the zapman folder. It must not be in the temporary
// folder of the user: a program without administrator rights can write
// there, and the exe of the update runs as administrator. The update
// program runs from the folder, so it stays after the update; the next
// update removes it first.
func (w *wired) updateDir() string { return filepath.Join(w.b.l.Root, update.DownloadDir) }

// LatestRelease implements Tools.
func (w *wired) LatestRelease(ctx context.Context) (backend.Release, error) {
	r, err := w.web.LatestRelease(ctx)
	if err != nil {
		return backend.Release{}, err
	}
	return backend.Release{Tag: r.Tag, SHA256: r.SHA256}, nil
}

// DownloadUpdate implements Tools. It removes the update folder, downloads
// the zip archive of rel (with the check of its SHA256 when rel has one),
// and unpacks it with update.Unpack, which checks the files with the
// manifest of the release.
func (w *wired) DownloadUpdate(ctx context.Context, rel backend.Release, p backend.Progress) (string, error) {
	data, err := w.web.DownloadRelease(ctx, web.Release{Tag: rel.Tag, SHA256: rel.SHA256}, web.Progress(p))
	if err != nil {
		return "", err
	}
	dst := w.updateDir()
	if err := os.RemoveAll(dst); err != nil {
		return "", fmt.Errorf("remove the folder of the last update: %w", err)
	}
	return update.Unpack(data, dst, rel.Tag)
}

// InstallUpdate implements Tools. dir must be a release folder in the
// update folder. InstallUpdate checks it again, then starts its zapman.exe
// with -install-to and the zapman folder, and waits until that program
// ends. The program stops and starts the service when it must (see
// update.Install). The other operations of the Backend wait.
func (w *wired) InstallUpdate(_ context.Context, dir string) error {
	b := w.b
	if err := b.elevated(); err != nil {
		return err
	}
	rel, err := filepath.Rel(w.updateDir(), dir)
	if err != nil || !filepath.IsLocal(rel) || strings.ContainsRune(rel, filepath.Separator) {
		return fmt.Errorf("%s is not a release folder of the update", dir)
	}
	version, ok := strings.CutPrefix(rel, update.ReleaseDir(""))
	if !ok {
		return fmt.Errorf("%s is not a release folder of the update", dir)
	}
	if err := update.CheckRelease(dir, version); err != nil {
		return err
	}
	b.op.Lock()
	defer b.op.Unlock()
	return w.installer(filepath.Join(dir, update.ExeName), b.l.Root)
}

// runInstaller runs exe with -install-to root and waits until it ends. It
// does not use a context: a stop of the GUI must not stop an update. An
// exit code that is not 0 gives backend.ErrInstallerFailed.
func runInstaller(exe, root string) error {
	cmd := exec.Command(exe, "-install-to", root) //nolint:gosec // G204: the exe of the release folder that CheckRelease checked.
	cmd.Dir = filepath.Dir(exe)
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Errorf("%w: exit code %d", backend.ErrInstallerFailed, ee.ExitCode())
	}
	return err
}

// LatestRelease implements Tools.
func (NotWired) LatestRelease(context.Context) (backend.Release, error) {
	return backend.Release{}, notWired("LatestRelease")
}

// DownloadUpdate implements Tools.
func (NotWired) DownloadUpdate(context.Context, backend.Release, backend.Progress) (string, error) {
	return "", notWired("DownloadUpdate")
}

// InstallUpdate implements Tools.
func (NotWired) InstallUpdate(context.Context, string) error { return notWired("InstallUpdate") }

// LatestRelease implements backend.Backend with Options.Tools.
func (b *Backend) LatestRelease(ctx context.Context) (backend.Release, error) {
	return b.tools.LatestRelease(ctx)
}

// DownloadUpdate implements backend.Backend with Options.Tools.
func (b *Backend) DownloadUpdate(ctx context.Context, rel backend.Release, p backend.Progress) (string, error) {
	return b.tools.DownloadUpdate(ctx, rel, p)
}

// InstallUpdate implements backend.Backend with Options.Tools.
func (b *Backend) InstallUpdate(ctx context.Context, dir string) error {
	return b.tools.InstallUpdate(ctx, dir)
}
