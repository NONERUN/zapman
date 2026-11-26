package update

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zipEntry is a file of a test archive.
type zipEntry struct {
	name, body string
	mode       fs.FileMode
}

func makeZip(t *testing.T, es []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range es {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(e.mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// releaseZip gives the entries of the release archive of v0.3.0 with the files of the folder dir.
func releaseZip(t *testing.T, dir string) []zipEntry {
	t.Helper()
	top := ReleaseDir("v0.3.0")
	es := []zipEntry{{name: top + "/", mode: fs.ModeDir | 0o755}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b, err := os.ReadFile(p)
		es = append(es, zipEntry{name: top + "/" + filepath.ToSlash(rel), body: string(b), mode: 0o644})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return es
}

var unpackFiles = map[string]string{
	ExeName:         "new exe",
	"bin/winws.exe": "engine",
	"docs/usage.md": "usage",
}

func TestUnpack(t *testing.T) {
	dir, _ := release(t, "v0.3.0", unpackFiles)
	dst := t.TempDir()
	src, err := Unpack(makeZip(t, releaseZip(t, dir)), dst, "v0.3.0")
	if err != nil {
		t.Fatal(err)
	}
	if src != filepath.Join(dst, "zapman-v0.3.0") {
		t.Errorf("src = %q", src)
	}
	if got := read(t, filepath.Join(src, "bin", "winws.exe")); got != "engine" {
		t.Errorf("bin/winws.exe = %q", got)
	}
	if !exists(filepath.Join(src, "manifest-v0.3.0.json")) {
		t.Error("no manifest")
	}
}

func TestUnpackBad(t *testing.T) {
	dir, _ := release(t, "v0.3.0", unpackFiles)
	good := releaseZip(t, dir)
	damaged := append([]zipEntry(nil), good...)
	for i, e := range damaged {
		if strings.HasSuffix(e.name, "/"+ExeName) {
			damaged[i].body = "bad exe"
		}
	}
	noExeDir, _ := release(t, "v0.3.0", map[string]string{"docs/usage.md": "usage"})

	for _, tc := range []struct {
		name    string
		data    []byte
		version string
		want    string
	}{
		{"not zip", []byte("text"), "v0.3.0", "release archive"},
		{"slip", makeZip(t, append(good, zipEntry{name: "zapman-v0.3.0/../evil.txt", mode: 0o644})), "v0.3.0", "not in the folder"},
		{"abs", makeZip(t, append(good, zipEntry{name: "/evil.txt", mode: 0o644})), "v0.3.0", "not in the folder"},
		{"other top", makeZip(t, append(good, zipEntry{name: "other/x.txt", mode: 0o644})), "v0.3.0", "not in the folder"},
		{"backslash", makeZip(t, append(good, zipEntry{name: `zapman-v0.3.0/a\..\..\x`, mode: 0o644})), "v0.3.0", "not in the folder"},
		{"symlink", makeZip(t, append(good, zipEntry{name: "zapman-v0.3.0/link", body: "C:/", mode: fs.ModeSymlink | 0o777})), "v0.3.0", "not a regular file"},
		{"damaged", makeZip(t, damaged), "v0.3.0", "damaged"},
		{"other version", makeZip(t, releaseZip(t, dir)), "v0.4.0", "not in the folder"},
		{"no exe", makeZip(t, releaseZip(t, noExeDir)), "v0.3.0", "no " + ExeName},
		{"bad version", makeZip(t, good), "../v1", "part of a file name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := t.TempDir()
			_, err := Unpack(tc.data, dst, tc.version)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if exists(filepath.Join(filepath.Dir(dst), "evil.txt")) || exists(filepath.Join(dst, "evil.txt")) {
				t.Error("a file out of the release folder")
			}
		})
	}
}

func TestCheckReleaseVersion(t *testing.T) {
	dir, _ := release(t, "v0.3.0", unpackFiles)
	if err := CheckRelease(dir, "v0.3.0"); err != nil {
		t.Fatal(err)
	}
	if err := CheckRelease(dir, "v0.3.1"); err == nil || !strings.Contains(err.Error(), "not of v0.3.1") {
		t.Fatalf("err = %v", err)
	}
}
