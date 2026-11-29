package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// junction makes the junction link to the folder target.
func junction(t *testing.T, link, target string) {
	t.Helper()
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Skipf("mklink /J: %v %s", err, out)
	}
}

// TestInstallJunction: Install and Clean do not change files through a
// junction in the zapman folder.
func TestInstallJunction(t *testing.T) {
	root, _ := release(t, "v1", v1)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.RemoveAll(filepath.Join(root, "lists")); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(root, "lists"), outside)
	writeTree(t, outside, map[string]string{"a.txt": "a1", "old.txt": "old"})
	src, _ := release(t, "v2", map[string]string{"zapman.exe": "exe2", "lists/a.txt": "a2"})
	var f freeBin
	if _, err := Install(src, root, f.fn); err == nil {
		t.Fatal("Install through a junction gave no error")
	}
	if got := read(t, filepath.Join(outside, "a.txt")); got != "a1" {
		t.Errorf("a.txt outside = %q", got)
	}
	if !exists(filepath.Join(outside, "old.txt")) {
		t.Error("Install deleted old.txt outside")
	}
}
