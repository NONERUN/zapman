package gui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/NONERUN/zapman/internal/gui/backend"
)

// newRelease sets a release build and a newer published release.
func newRelease(f *backend.Fake) {
	f.Update(func(d *backend.FakeData) {
		d.Version.App = "v0.2.0"
		d.Release = backend.Release{Tag: "v0.10.0"}
	})
}

func TestUpdateInstall(t *testing.T) {
	a, f, sh := start(t, newRelease)
	sh.answer(true)
	a.ClickUpdate()
	a.wait()
	if got := sh.get(&sh.asks); !slices.Equal(got, []string{en("UpdateAsk", "v0.2.0", "v0.10.0")}) {
		t.Errorf("asks = %q", got)
	}
	if got := f.Calls(); !slices.Equal(got, []string{"DownloadUpdate", "InstallUpdate"}) {
		t.Errorf("calls = %q", got)
	}
	if d := f.Data(); d.UpdateDownloads != 1 || d.UpdateInstalls != 1 {
		t.Errorf("downloads %d, installs %d", d.UpdateDownloads, d.UpdateInstalls)
	}
	if !slices.Contains(sh.get(&sh.opened), WinDownload) {
		t.Error("the download window did not open")
	}
	if !strings.Contains(a.StatusText(), en("UpdateDone", "v0.10.0")) {
		t.Error("the journal has no UpdateDone")
	}
	if got := sh.get(&sh.errors); len(got) != 0 {
		t.Errorf("errors = %q", got)
	}
	if a.Main().Busy {
		t.Error("the main window stays busy")
	}
}

func TestUpdateNo(t *testing.T) {
	a, f, sh := start(t, newRelease)
	sh.answer(false)
	a.ClickUpdate()
	a.wait()
	if got := f.Calls(); len(got) != 0 {
		t.Errorf("calls = %q", got)
	}
	if !strings.Contains(a.StatusText(), en("UpdateNo")) {
		t.Error("the journal has no UpdateNo")
	}
}

// TestUpdateNoOffer: the latest version, an old release and a dev build get
// a message and no offer.
func TestUpdateNoOffer(t *testing.T) {
	for _, tc := range []struct{ app, tag, info string }{
		{"v0.2.0", "v0.2.0", en("VersionLatest", "v0.2.0")},
		{"v0.2.0", "v0.1.1", en("VersionLatest", "v0.2.0")},
		{"dev-0123abc", "v0.1.1", en("UpdateDev", "dev-0123abc", "v0.1.1")},
		{"v0.1.1+dirty", "v9.9.9", en("UpdateDev", "v0.1.1+dirty", "v9.9.9")},
	} {
		t.Run(tc.app+"_"+tc.tag, func(t *testing.T) {
			a, f, sh := start(t, nil)
			f.Update(func(d *backend.FakeData) { d.Version.App = tc.app; d.Release = backend.Release{Tag: tc.tag} })
			a.ClickUpdate()
			a.wait()
			if got := sh.get(&sh.asks); len(got) != 0 {
				t.Errorf("asks = %q", got)
			}
			if got := sh.get(&sh.infos); !slices.Equal(got, []string{tc.info}) {
				t.Errorf("infos = %q, want %q", got, tc.info)
			}
			if got := f.Calls(); len(got) != 0 {
				t.Errorf("calls = %q", got)
			}
		})
	}
}

func TestUpdateCheckFail(t *testing.T) {
	a, f, sh := start(t, newRelease)
	f.FailNext("LatestRelease", errors.New("no network"))
	a.ClickUpdate()
	a.wait()
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{en("UpdateCheckFail", "no network")}) {
		t.Errorf("errors = %q", got)
	}

	f.Update(func(d *backend.FakeData) { d.Release = backend.Release{Tag: "latest"} })
	a.ClickUpdate()
	a.wait()
	if got := sh.get(&sh.errors); len(got) != 2 || got[1] != en("UpdateCheckFail", "latest") {
		t.Errorf("errors = %q", got)
	}
	if got := sh.get(&sh.asks); len(got) != 0 {
		t.Errorf("asks = %q", got)
	}
}

func TestUpdateCancel(t *testing.T) {
	a, f, sh := start(t, newRelease)
	sh.answer(true)
	sh.on(WinDownload, func() { a.DownloadCancel() })
	a.ClickUpdate()
	a.wait()
	if slices.Contains(f.Calls(), "InstallUpdate") || f.Data().UpdateDownloads != 0 {
		t.Errorf("calls = %q", f.Calls())
	}
	if !strings.Contains(a.StatusText(), en("UpdateCancel")) {
		t.Error("the journal has no UpdateCancel")
	}
	if got := sh.get(&sh.errors); len(got) != 0 {
		t.Errorf("errors = %q", got)
	}
}

func TestUpdateDownloadFail(t *testing.T) {
	a, f, sh := start(t, newRelease)
	sh.answer(true)
	f.FailNext("DownloadUpdate", errors.New("the archive is damaged"))
	a.ClickUpdate()
	a.wait()
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{en("UpdateDownloadFail", "the archive is damaged")}) {
		t.Errorf("errors = %q", got)
	}
	if slices.Contains(f.Calls(), "InstallUpdate") {
		t.Error("InstallUpdate ran after a failed download")
	}
}

func TestUpdateInstallFail(t *testing.T) {
	// The update program shows its error itself: no second message.
	a, f, sh := start(t, newRelease)
	sh.answer(true)
	f.FailNext("InstallUpdate", backend.ErrInstallerFailed)
	a.ClickUpdate()
	a.wait()
	if got := sh.get(&sh.errors); len(got) != 0 {
		t.Errorf("errors = %q", got)
	}
	if !strings.Contains(a.StatusText(), en("UpdateInstallFail")) {
		t.Error("the journal has no UpdateInstallFail")
	}

	// Another error, for example no admin rights, gets a message.
	sh.answer(true)
	f.FailNext("InstallUpdate", errors.New("access is denied"))
	a.ClickUpdate()
	a.wait()
	if got := sh.get(&sh.errors); !slices.Equal(got, []string{"access is denied"}) {
		t.Errorf("errors = %q", got)
	}
}
