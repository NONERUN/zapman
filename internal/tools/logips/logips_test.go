package logips

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/NONERUN/zapman/internal/spec"
)

// The cases of dev/test-sky.ps1 (tag v0.1.1), and more.
const sampleLog = `[info] Connecting to server: [203.0.113.1:5100]
[info] Connected to game server: [203.0.113.2:6200]
[info] Connected to game server: [203.0.113.2:6200]
[info] Connecting to server: [192.168.1.5:5100]
[info] Connecting to server: [999.1.1.1:5100]
[info] Connecting to server: [203.0.113.3:443]
[info] Connecting to server: [10.0.0.1:5100] [127.0.0.1:5100]
[info] Connecting to server: [172.20.0.1:5100]
[info] Connecting to server: [169.254.1.1:5100]
[info] Connecting to server: [224.0.0.1:5100]
[info] Connecting to server: [0.1.2.3:5100]
[info] Connecting to server: [198.51.100.7:8000]
[info] Server: [198.51.100.8:5100]
`

// sky is the updater of strategies/games/sky.json.
var sky = spec.Updater{
	Kind:    spec.UpdaterLogIPs,
	Process: "Sky.exe",
	File:    "Sky.log",
	Pattern: `(?:Connecting to server|Connected to game server): \[(?P<ip>\d+\.\d+\.\d+\.\d+):(?P<port>\d+)\]`,
	Ports:   []string{"5000-8000"},
	List:    "ipset-sky",
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func compile(t *testing.T, s spec.Updater) *Updater {
	t.Helper()
	u, err := New(&s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestAddrs(t *testing.T) {
	log := filepath.Join(t.TempDir(), "Sky.log")
	write(t, log, sampleLog)
	got, err := compile(t, sky).Addrs(log)
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Addr{
		netip.MustParseAddr("203.0.113.1"),
		netip.MustParseAddr("203.0.113.2"),
		netip.MustParseAddr("198.51.100.7"),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// An updater with no ports and no group port takes all public addresses,
// also IPv6.
func TestAddrsNoPorts(t *testing.T) {
	log := filepath.Join(t.TempDir(), "game.log")
	write(t, log, "ip=2001:db8::1\nip=fd00::1\nip=fe80::1\nip=::ffff:203.0.113.5\nip=203.0.113.6\nip=::1\n")
	u := compile(t, spec.Updater{Kind: spec.UpdaterLogIPs, File: "%APPDATA%/Game/game.log", Pattern: `ip=(?P<ip>\S+)`, List: "x"})
	got, err := u.Addrs(log)
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Addr{
		netip.MustParseAddr("2001:db8::1"),
		netip.MustParseAddr("203.0.113.5"),
		netip.MustParseAddr("203.0.113.6"),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFindProcess(t *testing.T) {
	dir := t.TempDir()
	u := compile(t, sky)
	var asked string
	findExe := func(name string) (string, error) {
		asked = name
		return filepath.Join(dir, "Sky.exe"), nil
	}
	if got, err := u.Find(findExe); got != "" || err != nil {
		t.Fatalf("no log: %q, %v", got, err)
	}
	if asked != "Sky.exe" {
		t.Fatalf("asked for %q", asked)
	}
	log := filepath.Join(dir, "Sky.log")
	write(t, log, "a\n")
	if got, err := u.Find(findExe); got != log || err != nil {
		t.Fatalf("got %q, %v", got, err)
	}
	if got, err := u.Find(func(string) (string, error) { return "", nil }); got != "" || err != nil {
		t.Fatalf("no process: %q, %v", got, err)
	}
}

func TestFindDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	if err := os.MkdirAll(filepath.Join(dir, "Game", "Logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "Game", "Logs", "game.log")
	write(t, log, "a\n")
	u := compile(t, spec.Updater{Kind: spec.UpdaterLogIPs, File: `%LOCALAPPDATA%\Game\Logs\game.log`, Pattern: `(?P<ip>x)`, List: "x"})
	got, err := u.Find(func(string) (string, error) { t.Fatal("findExe with no process"); return "", nil })
	if got != log || err != nil {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestMerge(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "ipset-sky.txt")
	stock := filepath.Join(dir, "stock.txt")
	write(t, list, "# my list\r\n203.0.113.1/32\r\n203.0.113.113/32")
	write(t, stock, "# stock\n198.51.100.0/24\n")
	addrs := []netip.Addr{
		netip.MustParseAddr("203.0.113.1"),
		netip.MustParseAddr("203.0.113.2"),
		netip.MustParseAddr("198.51.100.7"),
		netip.MustParseAddr("203.0.113.9"),
		netip.MustParseAddr("2001:db8::1"),
	}
	added, err := Merge(list, addrs, stock, filepath.Join(dir, "missing.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"203.0.113.2/32", "203.0.113.9/32", "2001:db8::1/128"}; !slices.Equal(added, want) {
		t.Fatalf("added %v, want %v", added, want)
	}
	b, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	want := "# my list\r\n203.0.113.1/32\r\n203.0.113.113/32\r\n203.0.113.2/32\r\n203.0.113.9/32\r\n2001:db8::1/128\r\n"
	if string(b) != want {
		t.Fatalf("list %q, want %q", b, want)
	}

	// A second merge adds nothing and does not write the file.
	fi, err := os.Stat(list)
	if err != nil {
		t.Fatal(err)
	}
	added, err = Merge(list, addrs, stock)
	if err != nil || added != nil {
		t.Fatal(added, err)
	}
	fi2, err := os.Stat(list)
	if err != nil {
		t.Fatal(err)
	}
	if !fi2.ModTime().Equal(fi.ModTime()) {
		t.Fatal("the list was written again")
	}
}

func TestMergeNoList(t *testing.T) {
	_, err := Merge(filepath.Join(t.TempDir(), "none.txt"), []netip.Addr{netip.MustParseAddr("203.0.113.2")})
	if !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestStampOf(t *testing.T) {
	log := filepath.Join(t.TempDir(), "Sky.log")
	write(t, log, "a\n")
	s1, err := StampOf(log)
	if err != nil {
		t.Fatal(err)
	}
	s2, _ := StampOf(log)
	if s1 != s2 {
		t.Fatal("the same file has two stamps")
	}
	write(t, log, "a\nb\n")
	if s3, _ := StampOf(log); s3 == s1 {
		t.Fatal("the stamp did not change")
	}
}
