package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/NONERUN/zapman/internal/config"
	"github.com/NONERUN/zapman/internal/spec"
)

const testStrategy = "flowseal-z1/general (ALT11)"

func TestBuild(t *testing.T) {
	l := testLayout(t)
	writeFile(t, filepath.Join(l.Bin, "winws.exe"), "")
	writeFile(t, filepath.Join(l.Bin, "winws2.exe"), "")
	cat := stockCatalog(t, l)
	cfg := config.Default()
	cfg.Strategy = testStrategy
	cfg.Games = []string{"photon", "sky"}
	cfg.GameOptions = map[string]map[string]bool{"photon": {"ipset": true}}
	cfg.GameFilter = config.GameFilterUDP
	cfg.GameFilterUDP = "1024-1934,1936-65535"

	b, err := l.Build(cat, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if b.Exe != filepath.Join(l.Bin, "winws.exe") || b.Bin != l.Bin || b.Strategy.Key() != testStrategy {
		t.Fatalf("got %+v", b)
	}
	if got := b.GameVersions(); !reflect.DeepEqual(got, []string{
		"photon " + strconv.Itoa(cat.Game("photon").GameFile.Version) + " ipset=on",
		"sky " + strconv.Itoa(cat.Game("sky").GameFile.Version),
	}) {
		t.Errorf("games: %v", got)
	}
	cl := b.CommandLine()
	if !strings.HasPrefix(cl, `"`+b.Exe+`" --wf-tcp=`) || strings.Contains(cl, "--chdir") {
		t.Errorf("winws: %s", cl)
	}
	if !strings.Contains(cl, ",1024-1934,1936-65535 ") || !strings.Contains(cl, `user\ipset-sky.txt`) || !strings.Contains(cl, `user\ipset-photon.txt`) {
		t.Errorf("Game Filter or game is not in the argv: %s", cl)
	}
	if strings.Contains(cl, "  ") || strings.ContainsAny(cl, "\r\n") {
		t.Errorf("bad spaces: %q", cl)
	}

	cfg.Engine = spec.Winws2
	if _, err := l.Build(cat, &cfg); err == nil || !strings.Contains(err.Error(), "builds only for winws") {
		t.Errorf("desync strategy on winws2: %v", err)
	}
	l.Strategies = luaCatalog(t, l.Strategies)
	cat = stockCatalog(t, l)
	cfg.Strategy = luaTestStrategy
	b2, err := l.Build(cat, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	cl = b2.CommandLine()
	if want := `"` + filepath.Join(l.Bin, "winws2.exe") + `" --chdir="` + l.Bin + `" --wf-tcp-out=`; !strings.HasPrefix(cl, want) {
		t.Errorf("winws2: %s", cl)
	}
	if want := ` --lua-init=@"` + filepath.Join(l.Strategies, "lua", "quic-upgrade.lua") + `" `; !strings.Contains(cl, want) {
		t.Errorf("winws2 has no %s: %s", want, cl)
	}
	if !strings.Contains(cl, `user\ipset-photon.txt`) || !strings.Contains(cl, " --lua-desync=quic_upgrade") {
		t.Errorf("winws2: no game or no lua call: %s", cl)
	}
}

// luaTestStrategy is the lua strategy of luaCatalog.
const luaTestStrategy = "zapman/lua-test"

// luaCatalog copies the catalog folder dir to a temp folder and adds the
// lua strategy luaTestStrategy with a call of the pinned Lua file
// lua/quic-upgrade.lua. It gives the new folder.
func luaCatalog(t *testing.T, dir string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "strategies")
	if err := os.CopyFS(out, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	const lua = "function quic_upgrade(ctx, desync)\n\treturn VERDICT_PASS\nend\n"
	writeFile(t, filepath.Join(out, "lua", "quic-upgrade.lua"), lua)
	sum := sha256.Sum256([]byte(lua))
	infoPath := filepath.Join(out, spec.CatalogFile)
	data, err := os.ReadFile(infoPath)
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]any
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatal(err)
	}
	info["lua"] = map[string]string{"quic-upgrade.lua": hex.EncodeToString(sum[:])}
	if data, err = json.Marshal(info); err != nil {
		t.Fatal(err)
	}
	writeFile(t, infoPath, string(data))
	writeFile(t, filepath.Join(out, "zapman", "lua-test.json"), `{"spec":2,"version":1,"dialect":"lua","rules":[`+
		`{"target":"quic-general","lua":[{"payload":["quic_initial"],"calls":[{"fn":"quic_upgrade"}]}]},`+
		`{"target":"google","lua":[{"calls":[{"fn":"multisplit","args":{"pos":"1"}}]}]}]}`)
	return out
}

func TestBuildErrors(t *testing.T) {
	l := testLayout(t)
	writeFile(t, filepath.Join(l.Bin, "winws.exe"), "")
	cat := stockCatalog(t, l)
	cfg := config.Default()
	if _, err := l.Build(cat, &cfg); !errors.Is(err, ErrNoStrategy) {
		t.Errorf("no strategy: %v", err)
	}
	cfg.Strategy = "no such strategy"
	if _, err := l.Build(cat, &cfg); err == nil {
		t.Error("unknown strategy: no error")
	}
	cfg.Strategy = testStrategy
	cfg.GameOptions = nil
	cfg.Games = nil
	cfg.Engine = spec.Winws2
	if _, err := l.Build(cat, &cfg); err == nil || !strings.Contains(err.Error(), "winws2.exe is missing") {
		t.Errorf("missing exe: %v", err)
	}
}

// TestBuildSkipsUnknown: a game and an option that are not in the catalog
// do not change the build.
func TestBuildSkipsUnknown(t *testing.T) {
	l := testLayout(t)
	writeFile(t, filepath.Join(l.Bin, "winws.exe"), "")
	cat := stockCatalog(t, l)
	cfg := config.Default()
	cfg.Strategy = testStrategy
	cfg.Games = []string{"photon"}
	cfg.GameOptions = map[string]map[string]bool{"photon": {"ipset": true}}
	want, err := l.Build(cat, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Games = []string{"nogame", "photon"}
	cfg.GameOptions = map[string]map[string]bool{
		"nogame": {"x": true},
		"photon": {"ipset": true, "nope": true},
		"sky":    {"ipset": true},
	}
	got, err := l.Build(cat, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got.CommandLine() != want.CommandLine() || !reflect.DeepEqual(got.GameVersions(), want.GameVersions()) {
		t.Errorf("got %v %s, want %v %s", got.GameVersions(), got.CommandLine(), want.GameVersions(), want.CommandLine())
	}
}

func TestArgs(t *testing.T) {
	b := &Build{Engine: spec.Winws2, Exe: `C:\z\bin\winws2.exe`, Bin: `C:\z\bin\`, Lines: []string{" --a=1 --new ", "", "--b=\"C:\\x y\\f.txt\""}}
	if got := b.CommandLine(); got != `"C:\z\bin\winws2.exe" --chdir="C:\z\bin" --a=1 --new --b="C:\x y\f.txt"` {
		t.Errorf("got %s", got)
	}
	b.Lines = []string{`--chdir="D:\l" --a=1`}
	if got := b.Args(); got != `--chdir="D:\l" --a=1` {
		t.Errorf("own chdir: %s", got)
	}
	b.Engine = spec.Winws
	b.Lines = []string{"--a=1"}
	if got := b.Args(); got != "--a=1" {
		t.Errorf("winws: %s", got)
	}
}

func TestCheckPath(t *testing.T) {
	if err := checkPath("bin", `C:\Program Files\zapman\bin`); err != nil {
		t.Error(err)
	}
	for _, p := range []string{`C:\z" --lua-init=@"C:\x.lua`, "C:\\z\n", `C:\%TEMP%\zapman\bin`} {
		if err := checkPath("bin", p); err == nil {
			t.Errorf("%q: no error", p)
		}
	}
}

func TestCheckLength(t *testing.T) {
	if err := checkLength(strings.Repeat("a", MaxCommandLine)); err != nil {
		t.Error(err)
	}
	if err := checkLength(strings.Repeat("a", MaxCommandLine+1)); err == nil {
		t.Error("no error")
	}
	// U+1F600 is two UTF-16 units.
	if err := checkLength(strings.Repeat("a", MaxCommandLine-1) + "\U0001F600"); err == nil {
		t.Error("no error for a surrogate pair")
	}
}
