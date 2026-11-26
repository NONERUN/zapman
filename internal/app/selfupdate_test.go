package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NONERUN/zapman/internal/gui/backend"
	"github.com/NONERUN/zapman/internal/tools/web"
	"github.com/NONERUN/zapman/internal/update"
)

const updateTag = "v9.9.9"

// releaseArchive makes the zip archive of a release with a manifest.
func releaseArchive(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	for p, body := range map[string]string{update.ExeName: "new exe", "bin/winws.exe": "engine"} {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m, err := update.Make(dir, updateTag)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	top := update.ReleaseDir(updateTag)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		w, err := zw.Create(top + "/" + filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pathRT answers each request with the body of its URL path, or 404.
type pathRT map[string][]byte

func (m pathRT) RoundTrip(r *http.Request) (*http.Response, error) {
	b, ok := m[r.URL.Path]
	st, status := http.StatusOK, "200 OK"
	if !ok {
		st, status = http.StatusNotFound, "404 Not Found"
	}
	return &http.Response{
		StatusCode: st, Status: status, Request: r, ContentLength: int64(len(b)),
		Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b)),
	}, nil
}

// installCall is a call of the installer.
type installCall struct{ exe, root string }

// updateEnv gives the wired env with a fake GitHub, a temporary update
// folder and an installer that records its calls.
func updateEnv(t *testing.T, digest string) (*env, *wired, *[]installCall) {
	t.Helper()
	e, w, _ := wiredEnv(t)
	zipData := releaseArchive(t)
	if digest == "" {
		h := sha256.Sum256(zipData)
		digest = hex.EncodeToString(h[:])
	}
	api := `{"tag_name":"` + updateTag + `","assets":[{"name":"zapman-` + updateTag + `.zip","digest":"sha256:` + digest + `"}]}`
	w.web = &web.Client{
		HTTP:               &http.Client{Transport: pathRT{"/latest": []byte(api), "/dl/" + updateTag + "/zapman-" + updateTag + ".zip": zipData}},
		LatestReleaseURL:   "https://github.invalid/latest",
		ReleaseDownloadURL: "https://github.invalid/dl",
	}
	upd := filepath.Join(t.TempDir(), UpdateDirName)
	w.updateDir = func() string { return upd }
	var calls []installCall
	w.installer = func(exe, root string) error {
		calls = append(calls, installCall{exe, root})
		return nil
	}
	return e, w, &calls
}

func TestUpdate(t *testing.T) {
	e, w, calls := updateEnv(t, "")
	old := filepath.Join(w.updateDir(), "zapman-v0.0.1", "old.txt")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	rel, err := e.b.LatestRelease(ctx)
	if err != nil || rel.Tag != updateTag || len(rel.SHA256) != 64 {
		t.Fatalf("LatestRelease = %+v, %v", rel, err)
	}
	var done int64
	dir, err := e.b.DownloadUpdate(ctx, rel, func(d, _ int64) { done = d })
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(w.updateDir(), "zapman-"+updateTag); dir != want {
		t.Errorf("dir = %q, want %q", dir, want)
	}
	if done == 0 {
		t.Error("no progress")
	}
	if _, err := os.Stat(old); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the old update folder stays: %v", err)
	}
	if err := e.b.InstallUpdate(ctx, dir); err != nil {
		t.Fatal(err)
	}
	want := installCall{filepath.Join(dir, update.ExeName), e.l.Root}
	if len(*calls) != 1 || (*calls)[0] != want {
		t.Errorf("installer calls = %+v, want %+v", *calls, want)
	}
}

func TestUpdateBadDigest(t *testing.T) {
	e, _, _ := updateEnv(t, strings.Repeat("0", 64))
	rel, err := e.b.LatestRelease(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.b.DownloadUpdate(ctx, rel, nil); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("err = %v", err)
	}
}

func TestInstallUpdateChecks(t *testing.T) {
	e, w, calls := updateEnv(t, "")
	dir, err := e.b.DownloadUpdate(ctx, backend.Release{Tag: updateTag}, nil)
	if err != nil {
		t.Fatal(err)
	}

	e.h.elevated = false
	if err := e.b.InstallUpdate(ctx, dir); msgKey(err) != "AdminRequired" {
		t.Errorf("not elevated: %v", err)
	}
	e.h.elevated = true

	for _, d := range []string{t.TempDir(), w.updateDir(), filepath.Join(dir, "bin"), filepath.Join(w.updateDir(), "other")} {
		if err := e.b.InstallUpdate(ctx, d); err == nil {
			t.Errorf("%s: no error", d)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, update.ExeName), []byte("bad exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.b.InstallUpdate(ctx, dir); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("damaged exe: %v", err)
	}
	if len(*calls) != 0 {
		t.Errorf("installer calls = %+v", *calls)
	}
}

// TestRunInstaller runs the test program as the update program: it does not
// know the flag -install-to and ends with the exit code 2.
func TestRunInstaller(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := runInstaller(exe, t.TempDir()); !errors.Is(err, backend.ErrInstallerFailed) {
		t.Errorf("err = %v, want ErrInstallerFailed", err)
	}
	if err := runInstaller(filepath.Join(t.TempDir(), "missing.exe"), t.TempDir()); err == nil || errors.Is(err, backend.ErrInstallerFailed) {
		t.Errorf("missing exe: %v", err)
	}
}
