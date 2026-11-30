package update

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeTree writes the files into dir. The keys are paths with "/".
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// release makes a release folder with the files and its manifest.
func release(t *testing.T, version string, files map[string]string) (string, *Manifest) {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, files)
	m, err := Make(dir, version)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	return dir, m
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func TestManifestRoundTrip(t *testing.T) {
	dir, m := release(t, "v1", map[string]string{
		"zapman.exe":    "exe",
		"bin/winws.exe": "winws",
		"user/x.txt":    "user",
	})
	if _, ok := m.Files["user/x.txt"]; ok {
		t.Error("Make included user/")
	}
	if len(m.Files) != 2 {
		t.Errorf("Files = %v, want 2 files", m.Files)
	}
	got, err := Load(filepath.Join(dir, "manifest-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "v1" || got.Files["bin/winws.exe"] != m.Files["bin/winws.exe"] {
		t.Errorf("Load = %+v, want %+v", got, m)
	}
	// A second Make does not include the manifest.
	m2, err := Make(dir, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(m2.Files) != 2 {
		t.Errorf("second Make = %v", m2.Files)
	}
}

// TestMakeBad: Make rejects a folder that gives a manifest that Load rejects.
func TestMakeBad(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"user file":   {"zapman.exe": "exe", "user": "x"},
		"backup file": {"zapman.exe": "exe", ".update-backup": "x"},
	} {
		dir := t.TempDir()
		writeTree(t, dir, files)
		if _, err := Make(dir, "v1"); err == nil {
			t.Errorf("%s: Make gave no error", name)
		}
	}
}

func TestBadManifest(t *testing.T) {
	sum := "0000000000000000000000000000000000000000000000000000000000000000"
	bad := map[string]Manifest{
		"version":   {Version: "../x", Files: map[string]string{"a": sum}},
		"dot dot":   {Version: "v1", Files: map[string]string{"../a": sum}},
		"absolute":  {Version: "v1", Files: map[string]string{"/a": sum}},
		"backslash": {Version: "v1", Files: map[string]string{`a\b`: sum}},
		"user":      {Version: "v1", Files: map[string]string{"User/a": sum}},
		"download":  {Version: "v1", Files: map[string]string{".Update/zapman-v2/zapman.exe": sum}},
		"manifest":  {Version: "v1", Files: map[string]string{"manifest-v0.json": sum}},
		"backup":    {Version: "v1", Files: map[string]string{".update-backup/a": sum}},
		"dot":       {Version: "v1", Files: map[string]string{"bin./a": sum}},
		"space":     {Version: "v1", Files: map[string]string{"a ": sum}},
		"hash":      {Version: "v1", Files: map[string]string{"a": "abc"}},
		"upper":     {Version: "v1", Files: map[string]string{"a": "AB" + sum[2:]}},
		"case":      {Version: "v1", Files: map[string]string{"a": sum, "A": sum}},
	}
	for name, m := range bad {
		if err := m.check(); err == nil {
			t.Errorf("%s: check gave no error", name)
		}
	}
}

func TestClean(t *testing.T) {
	root, _ := release(t, "v1", map[string]string{
		"zapman.exe":     "exe1",
		"old.txt":        "old",
		"changed.txt":    "changed",
		"gone/deep/a.js": "a",
		"same.txt":       "same",
	})
	_, m2 := release(t, "v2", map[string]string{
		"zapman.exe": "exe2",
		"same.txt":   "same",
	})
	// The new version is unpacked over the old folder.
	writeTree(t, root, map[string]string{
		"zapman.exe":     "exe2",
		"zapman.exe.old": "exe1",
		"changed.txt":    "the user changed it",
		"user/keep.txt":  "user",
	})
	if err := m2.Write(root); err != nil {
		t.Fatal(err)
	}

	r, err := Clean(root, "v2")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"gone/deep/a.js", "old.txt"}; !slices.Equal(r.Deleted, want) {
		t.Errorf("Deleted = %v, want %v", r.Deleted, want)
	}
	if want := []string{"changed.txt"}; !slices.Equal(r.Kept, want) {
		t.Errorf("Kept = %v, want %v", r.Kept, want)
	}
	for _, p := range []string{"old.txt", "gone", "manifest-v1.json", "zapman.exe.old"} {
		if exists(filepath.Join(root, p)) {
			t.Errorf("%s is not removed", p)
		}
	}
	for _, p := range []string{"changed.txt", "same.txt", "user/keep.txt", "manifest-v2.json"} {
		if !exists(filepath.Join(root, p)) {
			t.Errorf("%s is removed", p)
		}
	}
}

// TestCleanUnfinished: after an update that did not end, Clean gives an
// error and removes nothing, also not the old exe.
func TestCleanUnfinished(t *testing.T) {
	root, _ := release(t, "v1", map[string]string{"zapman.exe": "exe1", "old.txt": "old"})
	_, m2 := release(t, "v2", map[string]string{"zapman.exe": "exe2"})
	writeTree(t, root, map[string]string{"zapman.exe": "exe2", OldExeName: "exe1", backupDir + "/x.txt": "x"})
	if err := m2.Write(root); err != nil {
		t.Fatal(err)
	}
	r, err := Clean(root, "v2")
	if err == nil || len(r.Deleted) != 0 {
		t.Fatalf("Clean = %+v, %v", r, err)
	}
	for _, p := range []string{OldExeName, "old.txt", "manifest-v1.json"} {
		if !exists(filepath.Join(root, p)) {
			t.Errorf("%s is removed", p)
		}
	}
}

func TestCleanNoManifest(t *testing.T) {
	root, _ := release(t, "v1", map[string]string{"old.txt": "old"})
	for _, v := range []string{"v2", "dev-abc", ""} {
		r, err := Clean(root, v)
		if err != nil || len(r.Deleted) != 0 {
			t.Errorf("Clean(%q) = %+v, %v", v, r, err)
		}
	}
	if !exists(filepath.Join(root, "old.txt")) || !exists(filepath.Join(root, "manifest-v1.json")) {
		t.Error("Clean without the current manifest removed files")
	}
}

// freeBin is a FreeBin that counts its calls.
type freeBin struct{ stops, starts int }

func (f *freeBin) fn() (func() error, error) {
	f.stops++
	return func() error { f.starts++; return nil }, nil
}

var v1 = map[string]string{
	"zapman.exe":      "exe1",
	"bin/winws.exe":   "winws",
	"bin/old.dll":     "dll",
	"lists/a.txt":     "a1",
	"lists/old.txt":   "old",
	"strategies.json": "s",
}

func TestInstallBinSame(t *testing.T) {
	root, _ := release(t, "v1", v1)
	src, _ := release(t, "v2", map[string]string{
		"zapman.exe":      "exe2",
		"bin/winws.exe":   "winws",
		"bin/old.dll":     "dll",
		"lists/a.txt":     "a2",
		"strategies.json": "s",
	})
	var f freeBin
	r, err := Install(src, root, f.fn)
	if err != nil {
		t.Fatal(err)
	}
	if f.stops != 0 || r.Stopped {
		t.Error("Install stopped the engines, but bin did not change")
	}
	if want := []string{"lists/a.txt", "zapman.exe"}; !slices.Equal(r.Written, want) {
		t.Errorf("Written = %v, want %v", r.Written, want)
	}
	if want := []string{"lists/old.txt"}; !slices.Equal(r.Deleted, want) {
		t.Errorf("Deleted = %v, want %v", r.Deleted, want)
	}
	if got := read(t, filepath.Join(root, "zapman.exe")); got != "exe2" {
		t.Errorf("zapman.exe = %q", got)
	}
	if got := read(t, filepath.Join(root, OldExeName)); got != "exe1" {
		t.Errorf("%s = %q", OldExeName, got)
	}
	for _, p := range []string{"manifest-v1.json", backupDir, "lists/old.txt"} {
		if exists(filepath.Join(root, p)) {
			t.Errorf("%s is not removed", p)
		}
	}
	if !exists(filepath.Join(root, "manifest-v2.json")) {
		t.Error("no new manifest")
	}
	// The start of the new version has nothing to do, but removes the old exe.
	r, err = Clean(root, "v2")
	if err != nil || len(r.Deleted) != 0 || exists(filepath.Join(root, OldExeName)) {
		t.Errorf("Clean = %+v, %v", r, err)
	}
}

func TestInstallBinChanged(t *testing.T) {
	root, _ := release(t, "v1", v1)
	src, _ := release(t, "v2", map[string]string{
		"zapman.exe":    "exe1",
		"bin/winws.exe": "winws2",
	})
	var f freeBin
	r, err := Install(src, root, f.fn)
	if err != nil {
		t.Fatal(err)
	}
	if f.stops != 1 || f.starts != 1 || !r.Stopped {
		t.Errorf("stops %d, starts %d, Stopped %v; want 1, 1, true", f.stops, f.starts, r.Stopped)
	}
	if got := read(t, filepath.Join(root, "bin/winws.exe")); got != "winws2" {
		t.Errorf("winws.exe = %q", got)
	}
	if exists(filepath.Join(root, "bin/old.dll")) {
		t.Error("bin/old.dll is not removed")
	}
	if exists(filepath.Join(root, OldExeName)) {
		t.Error("the exe did not change, but it has a new name")
	}
}

func TestInstallBinOfUser(t *testing.T) {
	root, _ := release(t, "v1", v1)
	writeTree(t, root, map[string]string{"bin/winws.exe": "my winws"})
	src, _ := release(t, "v2", map[string]string{
		"zapman.exe":    "exe2",
		"bin/winws.exe": "winws2",
		"bin/old.dll":   "dll",
	})
	var f freeBin
	r, err := Install(src, root, f.fn)
	if err != nil {
		t.Fatal(err)
	}
	if f.stops != 0 {
		t.Error("Install stopped the engines for a file of the user")
	}
	if want := []string{"bin/winws.exe"}; !slices.Equal(r.Kept, want) {
		t.Errorf("Kept = %v, want %v", r.Kept, want)
	}
	if got := read(t, filepath.Join(root, "bin/winws.exe")); got != "my winws" {
		t.Errorf("winws.exe = %q", got)
	}
}

// TestInstallBinNoOldManifest: without old manifests, Install writes the
// files of bin.
func TestInstallBinNoOldManifest(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"zapman.exe": "exe1", "bin/winws.exe": "old winws"})
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe2", "bin/winws.exe": "winws2"})
	var f freeBin
	r, err := Install(src, root, f.fn)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Kept) != 0 || !r.Stopped {
		t.Errorf("Kept = %v, Stopped %v; want none, true", r.Kept, r.Stopped)
	}
	if got := read(t, filepath.Join(root, "bin/winws.exe")); got != "winws2" {
		t.Errorf("winws.exe = %q", got)
	}
}

func TestInstallRollback(t *testing.T) {
	root, _ := release(t, "v1", v1)
	src, _ := release(t, "v2", map[string]string{
		"zapman.exe":    "exe2",
		"bin/winws.exe": "winws2",
		"z.txt":         "z",
	})
	// A folder at the temporary path of the last file makes its write fail.
	if err := os.MkdirAll(filepath.Join(root, "z.txt"+newSuffix, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Fatal("Install gave no error")
	}
	if f.stops != 1 || f.starts != 1 {
		t.Errorf("stops %d, starts %d; want 1, 1", f.stops, f.starts)
	}
	for p, body := range v1 {
		if got := read(t, filepath.Join(root, filepath.FromSlash(p))); got != body {
			t.Errorf("%s = %q, want %q", p, got, body)
		}
	}
	for _, p := range []string{OldExeName, backupDir, "z.txt", "manifest-v2.json"} {
		if exists(filepath.Join(root, p)) {
			t.Errorf("%s is in the folder after the rollback", p)
		}
	}
	if !exists(filepath.Join(root, "manifest-v1.json")) {
		t.Error("the old manifest is removed")
	}
}

// TestInstallManifestRollback: when the new manifest is not written, the
// old files come back.
func TestInstallManifestRollback(t *testing.T) {
	root, _ := release(t, "v1", v1)
	src, _ := release(t, "v2", map[string]string{
		"zapman.exe":    "exe2",
		"bin/winws.exe": "winws2",
	})
	if err := os.MkdirAll(filepath.Join(root, "manifest-v2.json"+newSuffix, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Fatal("Install gave no error")
	}
	for p, body := range v1 {
		if got := read(t, filepath.Join(root, filepath.FromSlash(p))); got != body {
			t.Errorf("%s = %q, want %q", p, got, body)
		}
	}
	for _, p := range []string{OldExeName, backupDir, "manifest-v2.json"} {
		if exists(filepath.Join(root, p)) {
			t.Errorf("%s is in the folder after the rollback", p)
		}
	}
	if !exists(filepath.Join(root, "manifest-v1.json")) {
		t.Error("the old manifest is removed")
	}
}

// TestInstallUnfinished: after an update that did not end, Install stops
// and keeps the old exe of the backup.
func TestInstallUnfinished(t *testing.T) {
	root, _ := release(t, "v1", v1)
	writeTree(t, root, map[string]string{OldExeName: "exe0", backupDir + "/lists/a.txt": "a0"})
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe2"})
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Fatal("Install gave no error")
	}
	if got := read(t, filepath.Join(root, OldExeName)); got != "exe0" {
		t.Errorf("%s = %q", OldExeName, got)
	}
}

// TestInstallTypeChange: a path can change from a file to a folder and
// back between two versions.
func TestInstallTypeChange(t *testing.T) {
	root, _ := release(t, "v1", map[string]string{"zapman.exe": "exe1", "docs/ui": "file", "docs/a/b.txt": "b"})
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe2", "docs/ui/x.svg": "svg", "docs/a": "file"})
	var f freeBin
	if _, err := Install(src, root, f.fn); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(root, "docs/ui/x.svg")); got != "svg" {
		t.Errorf("docs/ui/x.svg = %q", got)
	}
	if got := read(t, filepath.Join(root, "docs/a")); got != "file" {
		t.Errorf("docs/a = %q", got)
	}
}

// TestInstallTypeChangeRollback: after an error, the old file and the old
// folder come back to the paths of the new folder and the new file.
func TestInstallTypeChangeRollback(t *testing.T) {
	v1 := map[string]string{"zapman.exe": "exe1", "docs/ui": "file", "docs/a/b.txt": "b"}
	root, _ := release(t, "v1", v1)
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe2", "docs/ui/x.svg": "svg", "docs/a": "file", "z.txt": "z"})
	if err := os.MkdirAll(filepath.Join(root, "z.txt"+newSuffix, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Fatal("Install gave no error")
	}
	for p, body := range v1 {
		if got := read(t, filepath.Join(root, filepath.FromSlash(p))); got != body {
			t.Errorf("%s = %q, want %q", p, got, body)
		}
	}
	if exists(filepath.Join(root, backupDir)) {
		t.Error("the backup is in the folder after the rollback")
	}
}

// TestRollbackNewFolder: a write that fails can make a folder at the path
// of an old file. The rollback removes the folder and moves the old file
// back.
func TestRollbackNewFolder(t *testing.T) {
	root, src := t.TempDir(), t.TempDir()
	writeTree(t, root, map[string]string{"docs/ui": "file", "docs/a.txt": "a"})
	// A folder at the path of the new file makes the copy fail after the
	// write made the folder docs/ui/sub.
	if err := os.MkdirAll(filepath.Join(src, "docs", "ui", "sub", "x.svg"), 0o755); err != nil {
		t.Fatal(err)
	}
	tx := &txn{src: src, root: root, backup: filepath.Join(root, backupDir)}
	if err := tx.apply(&plan{del: []string{"docs/ui"}, write: []string{"docs/ui/sub/x.svg"}}); err == nil {
		t.Fatal("apply gave no error")
	}
	if err := tx.rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got := read(t, filepath.Join(root, "docs", "ui")); got != "file" {
		t.Errorf("docs/ui = %q, want %q", got, "file")
	}
	if exists(filepath.Join(root, backupDir)) {
		t.Error("the backup is in the folder after the rollback")
	}
}

// TestInstallUserFolder: a folder with files of the user at the path of a
// new file stops the update, and the folder stays.
func TestInstallUserFolder(t *testing.T) {
	root, _ := release(t, "v1", v1)
	writeTree(t, root, map[string]string{"z/mine.txt": "mine"})
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe2", "z": "file"})
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Fatal("Install gave no error")
	}
	if got := read(t, filepath.Join(root, "z/mine.txt")); got != "mine" {
		t.Errorf("z/mine.txt = %q", got)
	}
}

func TestInstallBadSource(t *testing.T) {
	root, _ := release(t, "v1", v1)
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe2"})
	writeTree(t, src, map[string]string{"zapman.exe": "damaged"})
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Fatal("Install of a damaged source gave no error")
	}
	if got := read(t, filepath.Join(root, "zapman.exe")); got != "exe1" {
		t.Errorf("zapman.exe = %q", got)
	}
}

func TestInstallNoExe(t *testing.T) {
	root, _ := release(t, "v1", v1)
	src, _ := release(t, "v2", map[string]string{"bin/winws.exe": "winws2"})
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Fatal("Install of a release without zapman.exe gave no error")
	}
	if got := read(t, filepath.Join(root, "bin/winws.exe")); got != "winws" {
		t.Errorf("winws.exe = %q", got)
	}
}

// TestLoadName: a manifest with the name of an other version is an error,
// and the error has the file name.
func TestLoadName(t *testing.T) {
	dir, _ := release(t, "v1", map[string]string{"zapman.exe": "exe"})
	p := filepath.Join(dir, "manifest-v2.json")
	if err := os.Rename(filepath.Join(dir, "manifest-v1.json"), p); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "manifest-v2.json") {
		t.Errorf("Load = %v, want an error with the file name", err)
	}
}

func TestInstallWrongRoot(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"doc.txt": "not zapman"})
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe2"})
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Error("Install into a folder without zapman.exe gave no error")
	}
	if _, err := Install(src, src, f.fn); err == nil {
		t.Error("Install into its own folder gave no error")
	}
	empty := t.TempDir()
	if _, err := Install(src, empty, f.fn); err != nil {
		t.Errorf("Install into an empty folder: %v", err)
	}
	// dev/dist -install into a new folder: only DownloadDir is in it.
	first := t.TempDir()
	nested := filepath.Join(first, DownloadDir, "zapman-v2")
	writeTree(t, nested, map[string]string{"zapman.exe": "exe2"})
	m, err := Make(nested, "v2")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Write(nested); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(nested, first, f.fn); err != nil {
		t.Errorf("Install into a folder with only %s: %v", DownloadDir, err)
	}
	if got := read(t, filepath.Join(first, "zapman.exe")); got != "exe2" {
		t.Errorf("zapman.exe = %q", got)
	}
}

// TestInstallNestedSource: the GUI unpacks the new version into
// DownloadDir of the zapman folder. Install from there changes only the
// files of the manifests; the source folder and the update folder stay. Make
// and Clean do not see them.
func TestInstallNestedSource(t *testing.T) {
	root, _ := release(t, "v1", v1)
	src := filepath.Join(root, DownloadDir, "zapman-v2")
	files := map[string]string{"zapman.exe": "exe2", "bin/winws.exe": "winws2", "lists/a.txt": "a1"}
	writeTree(t, src, files)
	m, err := Make(src, "v2")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Write(src); err != nil {
		t.Fatal(err)
	}
	if mr, err := Make(root, "v9"); err != nil || len(mr.Files) != len(v1) {
		t.Errorf("Make of the zapman folder = %v, %v; want the %d files of v1", mr, err, len(v1))
	}

	var f freeBin
	r, err := Install(src, root, f.fn)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"bin/old.dll", "lists/old.txt", "strategies.json"}; !slices.Equal(r.Deleted, want) {
		t.Errorf("Deleted = %v, want %v", r.Deleted, want)
	}
	if got := read(t, filepath.Join(root, "zapman.exe")); got != "exe2" {
		t.Errorf("zapman.exe = %q", got)
	}
	for p, body := range files {
		if got := read(t, filepath.Join(src, filepath.FromSlash(p))); got != body {
			t.Errorf("source %s = %q, want %q", p, got, body)
		}
	}
	if !exists(filepath.Join(src, "manifest-v2.json")) {
		t.Error("the manifest of the source is removed")
	}
	if r, err := Clean(root, "v2"); err != nil || len(r.Deleted) != 0 || len(r.Kept) != 0 {
		t.Errorf("Clean = %+v, %v", r, err)
	}
	if !exists(filepath.Join(src, "zapman.exe")) {
		t.Error("Clean removed the source")
	}
}

func TestInstallFreeBinFails(t *testing.T) {
	root, _ := release(t, "v1", v1)
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe1", "bin/winws.exe": "winws2"})
	_, err := Install(src, root, func() (func() error, error) { return nil, errors.New("no") })
	if err == nil || !strings.Contains(err.Error(), "stop the engines") {
		t.Fatalf("Install = %v, want the error of freeBin", err)
	}
	if got := read(t, filepath.Join(root, "bin/winws.exe")); got != "winws" {
		t.Errorf("winws.exe = %q", got)
	}
}
