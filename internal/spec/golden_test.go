package spec

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// update makes TestGolden and TestEdge write the Go output to the golden
// files. Use: go test ./internal/spec -run "Golden|Edge" -update
var update = flag.Bool("update", false, "write testdata/golden and testdata/edge.*.txt from the Go builder")

// writeGolden writes text to path and makes the folder if necessary.
func writeGolden(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// goldenPaths are the fixed folders of the golden files.
// ActiveFiles is empty: the active: refs use the catalog defaults.
var goldenPaths = Paths{Bin: `C:\zapman\bin`, Lists: `C:\zapman\lists`, User: `C:\zapman\user`, Catalog: `C:\zapman\strategies`}

var goldenCases = []struct {
	name string
	gf   GameFilter
}{
	{"gf-off", GameFilter{TCP: "12", UDP: "12"}},
	{"gf-all", GameFilter{TCP: "1024-65535", UDP: "1024-65535"}},
}

// gamesBase is the strategy that TestGolden also builds with games.
// gamesGolden is the golden key of ALT11 with all games and the default
// option values. gamesOptionsGolden has all options on.
const (
	gamesBase          = "flowseal-z1/general (ALT11)"
	gamesGolden        = gamesBase + "+games"
	gamesOptionsGolden = gamesBase + "+games+options"
)

// allOptionsOn gives copies of the games with all options on.
func allOptionsOn(t *testing.T, games []*Game) []*Game {
	t.Helper()
	out := make([]*Game, 0, len(games))
	for _, g := range games {
		on := map[string]bool{}
		for name := range g.Options {
			on[name] = true
		}
		og, err := g.With(on)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, og)
	}
	return out
}

// luaFixture is the golden key of testdata/lua.json, the fixture of the
// lua dialect.
const luaFixture = "fixture/lua"

// loadLuaFixture reads testdata/lua.json as a zapman/ strategy of cat.
func loadLuaFixture(t *testing.T, cat *Catalog) *Strategy {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "lua.json"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := cat.ParseStrategy("lua", OriginZapman, data)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// TestGolden compares the argv of each strategy in strategies/ with
// testdata/golden/<engine>/<case>/<origin>/<name>.txt, for the engine of the
// dialect of the strategy. The strategies are built without games. gamesBase is also built with all games, as gamesGolden and
// gamesOptionsGolden. ZAPMAN_SPEC_ROOT
// can point to another tree with strategies/, bin/ and testdata/golden/.
func TestGolden(t *testing.T) {
	root := os.Getenv("ZAPMAN_SPEC_ROOT")
	if root == "" {
		root = filepath.Join("..", "..")
	}
	cat, err := LoadCatalog(filepath.Join(root, "strategies"), filepath.Join(root, "bin"))
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.StrategyKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatalf("no strategies in %s", root)
	}
	type goldenStrategy struct {
		name  string
		st    *Strategy
		games []*Game
	}
	var all []goldenStrategy
	for _, name := range names {
		st, err := cat.Strategy(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		all = append(all, goldenStrategy{name, st, nil})
		if name == gamesBase {
			all = append(all, goldenStrategy{gamesGolden, st, cat.Games},
				goldenStrategy{gamesOptionsGolden, st, allOptionsOn(t, cat.Games)})
		}
	}
	lua := loadLuaFixture(t, cat)
	all = append(all, goldenStrategy{luaFixture, lua, nil},
		goldenStrategy{luaFixture + "+games", lua, cat.Games},
		goldenStrategy{luaFixture + "+games+options", lua, allOptionsOn(t, cat.Games)})
	n := 0
	for _, s := range all {
		// The dialect sets the engine. The games build on winws with the
		// desync strategies and on winws2 with the lua fixture.
		for _, eng := range []Engine{s.st.Engine()} {
			for _, c := range goldenCases {
				golden := filepath.Join(root, "testdata", "golden", string(eng), c.name, filepath.FromSlash(s.name)+".txt")
				lines, err := Build(s.st, s.games, eng, goldenPaths, c.gf)
				if err != nil {
					t.Errorf("%s %s %s: %v", s.name, eng, c.name, err)
					continue
				}
				for _, e := range argvRuleErrors(eng, lines) {
					t.Errorf("%s %s %s: %s", s.name, eng, c.name, e)
				}
				got := goldenHeader(s.st, s.games) + strings.Join(lines, "\n") + "\n"
				if *update {
					writeGolden(t, golden, got)
					n++
					continue
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Errorf("%s: %v", golden, err)
					continue
				}
				if err := checkGolden(got, string(want)); err != nil {
					t.Errorf("%s %s %s: %v", s.name, eng, c.name, err)
				}
				n++
			}
		}
	}
	if *update {
		t.Logf("%d golden files written", n)
		return
	}
	t.Logf("%d golden files match", n)
}

// versionPrefix starts the first line of a golden file.
const versionPrefix = "# version: "

// errBump tells that the argv changed, but the version did not change.
var errBump = errors.New("argv changed: bump rev/version")

// goldenHeader gives the first line of a golden file: the version of the
// strategy and of each game, for example
// "# version: flowseal z1 1.10.4 r3; sky 3; photon 3 ipset=off".
func goldenHeader(st *Strategy, games []*Game) string {
	h := versionPrefix + strings.ToLower(st.Version())
	for _, g := range games {
		h += "; " + g.ID + " " + strconv.Itoa(g.GameFile.Version)
		if o := g.OptionText(); o != "" {
			h += " " + o
		}
	}
	return h + "\n"
}

// splitGolden gives the version line and the argv of a golden text. The
// version line is empty when the text has no version line.
func splitGolden(text string) (header, argv string) {
	if !strings.HasPrefix(text, versionPrefix) {
		return "", text
	}
	header, argv, _ = strings.Cut(text, "\n")
	return header, argv
}

// checkGolden compares the Go output got with the golden text want. When
// the argv is different and the version line is the same, the error is
// errBump: a person must increase rev or version. Other differences are
// also an error.
func checkGolden(got, want string) error {
	if got == want {
		return nil
	}
	gh, ga := splitGolden(got)
	wh, wa := splitGolden(want)
	switch {
	case wh == "":
		return errors.New("the golden file has no version line; run the test with -update")
	case ga != wa && gh == wh:
		return fmt.Errorf("%w\n%s", errBump, firstDiff(got, want))
	case ga != wa:
		return fmt.Errorf("argv and version changed; run the test with -update and examine the diff\n%s", firstDiff(got, want))
	default:
		return fmt.Errorf("version changed (%s, golden %s); run the test with -update", gh, wh)
	}
}

func TestCheckGolden(t *testing.T) {
	const (
		v1 = versionPrefix + "flowseal z1 1.10.4 r1\n"
		v2 = versionPrefix + "flowseal z1 1.10.4 r2\n"
		a  = "--wf-udp=443\n--filter-udp=443\n"
		b  = "--wf-udp=443\n--filter-udp=444\n"
	)
	cases := []struct {
		name, got, want string
		wantErr         string // empty: no error
	}{
		{"same", v1 + a, v1 + a, ""},
		{"argv changed, version same", v1 + b, v1 + a, errBump.Error()},
		{"argv and version changed", v2 + b, v1 + a, "argv and version changed"},
		{"version changed only", v2 + a, v1 + a, "version changed"},
		{"no version line", v1 + a, a, "no version line"},
	}
	for _, c := range cases {
		err := checkGolden(c.got, c.want)
		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: error %v, want %q", c.name, err, c.wantErr)
		}
	}
	if err := checkGolden(v1+b, v1+a); !errors.Is(err, errBump) {
		t.Errorf("error %v is not errBump", err)
	}
	if !strings.Contains(checkGolden(v1+b, v1+a).Error(), "line 3") {
		t.Error("the bump error does not show the line")
	}
}

// The argv rules of argvRuleErrors.
var (
	reRawPrefix  = regexp.MustCompile(`=(bin|cat|active|lists|user):`)
	reBlobEquals = regexp.MustCompile(`--blob=[^\s:]+=`)
	reTLSModLast = regexp.MustCompile(`--dpi-desync-fake-tls-mod=\S+.*--dpi-desync-fake-tls=`)
	// reLuaInit is the only --lua-init form: a Lua file in goldenPaths.Bin\lua
	// (the stock files of zapret2) or in goldenPaths.Catalog\lua (the pinned
	// files of the catalog).
	reLuaInit = regexp.MustCompile(`^--lua-init=@"(` + regexp.QuoteMeta(goldenPaths.Bin+`\lua\`) + `|` +
		regexp.QuoteMeta(goldenPaths.Catalog+`\lua\`) + `)[A-Za-z0-9_-]+\.lua"$`)
)

// argvRuleErrors checks the argv lines of one engine for flags of the other
// engine and for forms that the engine does not accept. A golden file can
// be written with -update, so these rules do not depend on it.
func argvRuleErrors(eng Engine, lines []string) []string {
	var errs []string
	add := func(i int, msg string) {
		errs = append(errs, fmt.Sprintf("argv line %d: %s", i+1, msg))
	}
	for i, l := range lines {
		if reRawPrefix.MatchString(l) {
			add(i, "a path prefix (bin:, cat:, ...) is not resolved")
		}
		for _, a := range strings.Fields(l) {
			if strings.Contains(strings.ToLower(a), "luaexec") {
				add(i, "argv has luaexec: "+a)
			}
			if strings.HasPrefix(a, "--lua-init=") && !reLuaInit.MatchString(a) {
				add(i, `--lua-init must be @"<bin>\lua\<name>.lua" or @"<catalog>\lua\<name>.lua": `+a)
			}
			if fn, ok := strings.CutPrefix(a, "--lua-desync="); ok {
				fn, _, _ = strings.Cut(fn, ":")
				if _, known := luaFns[fn]; !known {
					add(i, "--lua-desync function is not a function of luaFns: "+a)
				}
			}
		}
		if eng == Winws {
			if strings.Contains(l, "--lua-desync") {
				add(i, "winws argv has --lua-desync")
			}
			if reTLSModLast.MatchString(l) {
				add(i, "winws: --dpi-desync-fake-tls must come before --dpi-desync-fake-tls-mod")
			}
			continue
		}
		if strings.Contains(l, "--dpi-desync") {
			add(i, "winws2 argv has --dpi-desync")
		}
		if reBlobEquals.MatchString(l) {
			add(i, "winws2 --blob must be name:value (colon)")
		}
		if strings.Contains(l, "--blob=0x") {
			add(i, "winws2 blob name starts with 0x")
		}
		if strings.Contains(l, "blob=empty") {
			add(i, "winws2 argv has blob=empty")
		}
		for _, a := range strings.Fields(l) {
			if strings.HasPrefix(a, "--lua-desync=fake:") && strings.Contains(a, "tls_mod=") && !strings.Contains(a, "blob=") {
				add(i, "winws2 fake with tls_mod has no blob: "+a)
			}
		}
	}
	return errs
}

func TestArgvRuleErrors(t *testing.T) {
	cases := []struct {
		eng  Engine
		line string
		want string // empty: no error
	}{
		{Winws, `--filter-tcp=443 --dpi-desync=fake --dpi-desync-fake-tls=! --dpi-desync-fake-tls-mod=rnd`, ""},
		{Winws, `--dpi-desync-fake-tls-mod=rnd --dpi-desync-fake-tls=!`, "before"},
		{Winws, `--lua-desync=fake`, "--lua-desync"},
		{Winws, `--dpi-desync-fakedsplit-pattern=bin:x.bin`, "prefix"},
		{Winws2, `--blob=a:@"C:\x.bin" --lua-desync=fake:blob=a:tls_mod=rnd`, ""},
		{Winws2, `--dpi-desync=fake`, "--dpi-desync"},
		{Winws2, `--blob=a=@x.bin`, "colon"},
		{Winws2, `--blob=0x00:0x00`, "0x"},
		{Winws2, `--lua-desync=fake:blob=empty`, "blob=empty"},
		{Winws2, `--lua-desync=fake:tls_mod=rnd`, "no blob"},
		{Winws2, `--lua-desync=fake:blob=cat:fakes/x.bin`, "prefix"},
		{Winws2, `--lua-init=@"C:\zapman\bin\lua\zapret-lib.lua" --lua-init=@"C:\zapman\bin\lua\zapret-antidpi.lua"`, ""},
		{Winws2, `--lua-init=@"C:\zapman\strategies\lua\quic-upgrade.lua"`, ""},
		{Winws2, `--lua-init=@"C:\zapman\strategies\x\y.lua"`, "--lua-init must be"},
		{Winws2, `--lua-init=@"C:\zapman\user\x.lua"`, "--lua-init must be"},
		{Winws2, `--lua-init=@C:\zapman\bin\lua\x.lua`, "--lua-init must be"},
		{Winws2, `--lua-init=os.execute("calc")`, "--lua-init must be"},
		{Winws, `--dpi-desync-fake-tls-mod=rnd --lua-init=@x.lua`, "--lua-init must be"},
		{Winws2, `--lua-desync=luaexec:code=os.execute`, "luaexec"},
		{Winws2, `--lua-desync=fake:blob=a:x=LuaExec`, "luaexec"},
		{Winws2, `--lua-desync=pktdebug`, "not a function of luaFns"},
		{Winws2, `--lua-desync=udplen:min=2`, ""},
		{Winws2, `--lua-desync=multisplit:pos=1`, ""},
	}
	for _, c := range cases {
		errs := argvRuleErrors(c.eng, []string{c.line})
		switch {
		case c.want == "" && len(errs) > 0:
			t.Errorf("%s %q: %v", c.eng, c.line, errs)
		case c.want != "" && (len(errs) == 0 || !strings.Contains(strings.Join(errs, "\n"), c.want)):
			t.Errorf("%s %q: errors %v, want %q", c.eng, c.line, errs, c.want)
		}
	}
}

func firstDiff(got, want string) string {
	g := strings.Split(got, "\n")
	w := strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var a, b string
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			return "line " + strconv.Itoa(i+1) + "\n got: " + a + "\nwant: " + b
		}
	}
	return ""
}
