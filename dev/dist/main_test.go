package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/NONERUN/zapman/internal/update"
)

// fakeEnv makes the test binary a fake installer: it writes its arguments
// to the file of the variable and gives fakeExit.
const (
	fakeEnv  = "ZAPMAN_DIST_FAKE_INSTALLER"
	fakeExit = 7
)

func TestMain(m *testing.M) {
	if p := os.Getenv(fakeEnv); p != "" {
		if err := os.WriteFile(p, []byte(strings.Join(os.Args[1:], "\n")), 0o644); err != nil {
			os.Exit(1)
		}
		os.Exit(fakeExit)
	}
	os.Exit(m.Run())
}

// bundle makes a release folder with the test binary as zapman.exe.
func bundle(t *testing.T, tag string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), update.ReleaseDir(tag))
	if err := copyFile(self, filepath.Join(dir, update.ExeName)); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(dir, "lists", "a.txt"), strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	m, err := update.Make(dir, tag)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// runScript runs the script of install without administrator rights and
// gives the exit code.
func runScript(t *testing.T, script, out string) int {
	t.Helper()
	cmd := exec.Command(powershell(), "-NoProfile", "-NonInteractive", "-EncodedCommand", encodeCommand(script))
	cmd.Env = append(os.Environ(), fakeEnv+"="+out)
	b, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		t.Logf("output: %s", b)
		return ee.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0
}

func TestElevatedScript(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the script is for Windows PowerShell")
	}
	const tag = "v0.0.0-dist.test"
	src := bundle(t, tag)
	// The name has a quote: the script must quote it.
	root := filepath.Join(t.TempDir(), "zap'man")
	stale := filepath.Join(root, update.DownloadDir, "zapman-v0.0.1", "zapman.exe")
	if err := writeFile(stale, strings.NewReader("old")); err != nil {
		t.Fatal(err)
	}
	script, err := elevatedScript(src, root, tag)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "args.txt")
	if code := runScript(t, script, out); code != fakeExit {
		t.Fatalf("exit code = %d, want %d (the code of the installer)", code, fakeExit)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), "-install-to\n"+root; got != want {
		t.Errorf("arguments of the installer = %q, want %q", got, want)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old content of %s stays: %v", update.DownloadDir, err)
	}
	dst := filepath.Join(root, update.DownloadDir, update.ReleaseDir(tag))
	if err := update.CheckRelease(dst, tag); err != nil {
		t.Errorf("the copy in %s: %v", update.DownloadDir, err)
	}
}

func TestElevatedScriptHash(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the script is for Windows PowerShell")
	}
	const tag = "v0.0.0-dist.test"
	src := bundle(t, tag)
	root := t.TempDir()
	script, err := elevatedScript(src, root, tag)
	if err != nil {
		t.Fatal(err)
	}
	// The bundle changes after the hash: the installer must not run.
	if err := os.WriteFile(filepath.Join(src, update.ExeName), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "args.txt")
	if code := runScript(t, script, out); code != exitHash {
		t.Fatalf("exit code = %d, want %d", code, exitHash)
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Error("the installer ran")
	}
}

// TestInstallWrongRoot: install finds a folder that is not a zapman folder
// before the UAC prompt.
func TestInstallWrongRoot(t *testing.T) {
	root := t.TempDir()
	if err := writeFile(filepath.Join(root, "doc.txt"), strings.NewReader("not zapman")); err != nil {
		t.Fatal(err)
	}
	err := install(t.TempDir(), root, "v0.0.0-dist.test")
	if err == nil || !strings.Contains(err.Error(), "is not a zapman folder") {
		t.Errorf("install = %v, want the error of update.CheckRoot", err)
	}
	if _, err := os.Stat(filepath.Join(root, update.DownloadDir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("install made %s in a wrong folder", update.DownloadDir)
	}
}

func TestArgQuote(t *testing.T) {
	for in, want := range map[string]string{
		`D:\`:         `"D:\\"`,
		`C:\zap man`:  `"C:\zap man"`,
		`C:\zap man\`: `"C:\zap man\\"`,
	} {
		if got := argQuote(in); got != want {
			t.Errorf("argQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEncodeCommand(t *testing.T) {
	// powershell -EncodedCommand of "exit 5" (UTF-16LE).
	if got, want := encodeCommand("exit 5"), "ZQB4AGkAdAAgADUA"; got != want {
		t.Errorf("encodeCommand = %q, want %q", got, want)
	}
}

func TestElevatedParams(t *testing.T) {
	const want = "-NoProfile -NonInteractive -WindowStyle Hidden -EncodedCommand ZQB4AGkAdAAgADUA"
	if got := elevatedParams("exit 5"); got != want {
		t.Errorf("elevatedParams = %q, want %q", got, want)
	}
}
