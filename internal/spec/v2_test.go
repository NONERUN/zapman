package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v2Tree writes a strategies folder with the files and gives its path.
// Missing catalog files get a default.
func v2Tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	defaults := map[string]string{
		CatalogFile: `{"$schema":"schema/catalog.json","id":"stock","title":"Zapman","spec":2}`,
		ListsFile:   `{"$schema":"schema/lists.json","general":{"hostlist":["lists:list-general.txt"]},"exclude-hosts":{"hostlistExclude":["lists:list-exclude.txt"]}}`,
		TargetsFile: `{"quic-general":{"udp":["443"],"l7":["quic"],"lists":["general"],"exclude":["exclude-hosts"]},"gf-udp":{"udp":["$gameFilter"],"anyProtocol":true}}`,
		ActionsFile: `{"fake-quic":{"desync":["fake"],"repeats":6,"fake":{"quic":["bin:q.bin"]}},"fake-game":{"desync":["fake"],"cutoff":4,"fake":{"unknownUdp":["bin:g.bin"]}}}`,
	}
	for name, text := range defaults {
		if _, ok := files[name]; !ok {
			files[name] = text
		}
	}
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const okStrategy = `{"spec":2,"upstream":"1.10.4","rev":1,"rules":[{"target":"quic-general","action":"fake-quic"},{"target":"gf-udp","action":"fake-game"}]}`

// zapStrategy is okStrategy for the zapman/ folder.
var zapStrategy = withVersion(`"version":3`)

// withVersion gives the rules of okStrategy with the version fields vf.
func withVersion(vf string) string {
	return `{"spec":2,` + vf + `,"rules":[{"target":"quic-general","action":"fake-quic"},{"target":"gf-udp","action":"fake-game"}]}`
}

// luaHost gives a zapman/ lua strategy of c with one multisplit rule on the
// target. A desync strategy builds only for winws; the tests build the games
// for winws2 with this strategy.
func luaHost(t *testing.T, c *Catalog, target string) *Strategy {
	t.Helper()
	data := fmt.Sprintf(`{"spec":2,"version":1,"dialect":"lua","rules":[{"target":%q,"lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, target)
	st, err := c.ParseStrategy("host", OriginZapman, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestV2Build(t *testing.T) {
	dir := v2Tree(t, map[string]string{
		"flowseal-z1/s.json": okStrategy,
		"games/b.json":       `{"id":"b","title":"B","version":1,"order":2,"rules":[{"target":{"udp":["5000-6000"],"anyProtocol":true},"action":"fake-game"}]}`,
		"games/a.json": `{"id":"a","title":"A","version":1,"order":2,"options":{"only":{"title":{"en":"Only A","ru":"Только A"},"default":true}},"lists":{"ipset-a":{"ipset":["user:ipset-a.txt"],"when":"only"}},
			"rules":[{"target":{"udp":["443","27000"],"lists":["ipset-a"]},"action":{"desync":["fake"],"ttl":8,"cutoff":"none","luaPayload":"all","fake":{"unknownUdp":["bin:g.bin"]}}}]}`,
	})
	c, err := LoadCatalog(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Games) != 2 || c.Games[0].ID != "a" || c.Games[1].ID != "b" {
		t.Fatalf("games are not in order: %v", c.Games)
	}
	if g := c.Games[0]; g.Origin() != OriginZapman || g.Version() != "Zapman 1" {
		t.Errorf("game a: origin %s, version %q", g.Origin(), g.Version())
	}
	st, err := c.Strategy("flowseal-z1/s")
	if err != nil {
		t.Fatal(err)
	}
	gf := GameFilter{TCP: "12", UDP: "13"}
	lines, err := Build(st, []*Game{c.Game("b"), c.Game("a")}, Winws, goldenPaths, gf)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"--wf-tcp= --wf-udp=443,5000-6000,27000,13",
		`--filter-udp=443,27000 --ipset="C:\zapman\user\ipset-a.txt" --dpi-desync=fake --dpi-desync-ttl=8 --dpi-desync-fake-unknown-udp="C:\zapman\bin\g.bin" --new`,
		`--filter-udp=5000-6000 --dpi-desync=fake --dpi-desync-any-protocol=1 --dpi-desync-cutoff=n4 --dpi-desync-fake-unknown-udp="C:\zapman\bin\g.bin" --new`,
		`--filter-udp=443 --filter-l7=quic --hostlist="C:\zapman\lists\list-general.txt" --hostlist-exclude="C:\zapman\lists\list-exclude.txt" --dpi-desync=fake --dpi-desync-repeats=6 --dpi-desync-fake-quic="C:\zapman\bin\q.bin" --new`,
		`--filter-udp=13 --dpi-desync=fake --dpi-desync-any-protocol=1 --dpi-desync-cutoff=n4 --dpi-desync-fake-unknown-udp="C:\zapman\bin\g.bin"`,
	}
	if got := strings.Join(lines, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("argv differs\n%s", firstDiff(got, strings.Join(want, "\n")))
	}
	z2, err := Build(luaHost(t, c, "quic-general"), c.Games, Winws2, goldenPaths, gf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(z2[3], "--filter-udp=443,27000 --ipset=\"C:\\zapman\\user\\ipset-a.txt\" --lua-desync=fake:payload=all:blob=g:ip_ttl=8 --new") {
		t.Errorf("winws2 game rule: %s", z2[3])
	}
	// The Game Filter ports can be a list (Flowseal custom ranges).
	list, err := Build(st, nil, Winws, goldenPaths, GameFilter{TCP: "12", UDP: "1024-1934,1936-65535"})
	if err != nil {
		t.Fatal(err)
	}
	if list[0] != "--wf-tcp= --wf-udp=443,1024-1934,1936-65535" || !strings.HasPrefix(list[len(list)-1], "--filter-udp=1024-1934,1936-65535 ") {
		t.Errorf("Game Filter list: %q", list)
	}
	// Option off: the rule has no lists from the bundle.
	a := c.Game("a")
	if a.OptionText() != "only=on" || c.Game("b").OptionText() != "" {
		t.Errorf("option text: %q, %q", a.OptionText(), c.Game("b").OptionText())
	}
	off, err := a.With(map[string]bool{"only": false})
	if err != nil {
		t.Fatal(err)
	}
	if off.OptionText() != "only=off" || a.OptionText() != "only=on" {
		t.Errorf("With: %q, the catalog game %q", off.OptionText(), a.OptionText())
	}
	lines, err = Build(st, []*Game{off}, Winws, goldenPaths, gf)
	if err != nil {
		t.Fatal(err)
	}
	if want := `--filter-udp=443,27000 --dpi-desync=fake --dpi-desync-ttl=8 --dpi-desync-fake-unknown-udp="C:\zapman\bin\g.bin" --new`; lines[1] != want {
		t.Errorf("option off:\n got: %s\nwant: %s", lines[1], want)
	}
	if _, err := a.With(map[string]bool{"nope": true}); err == nil || !strings.Contains(err.Error(), `game "a" has no option "nope"`) {
		t.Errorf("unknown option: %v", err)
	}
	if _, err := Build(st, []*Game{c.Game("a"), c.Game("a")}, Winws, goldenPaths, gf); err == nil {
		t.Error("game two times: no error")
	}
	if _, err := Build(nil, nil, Winws, goldenPaths, gf); err == nil {
		t.Error("nil strategy: no error")
	}
}

func TestV2Errors(t *testing.T) {
	rule := func(target, action string) string {
		return `{"spec":2,"upstream":"1.10.4","rev":1,"rules":[{"target":"quic-general","action":"fake-quic"},{"target":` + target + `,"action":` + action + `}]}`
	}
	// upd gives a game with the updater u and the bundle x.
	upd := func(u string) map[string]string {
		return map[string]string{"flowseal-z1/s.json": okStrategy, "games/g.json": `{"id":"g","title":"G","version":1,"order":1,"lists":{"x":{"ipset":["lists:x.txt","user:x.txt"]},"y":{"ipset":["lists:y.txt"]}},"updater":` + u + `,"rules":[{"target":{"udp":["1"],"lists":["x","y"]},"action":"fake-game"}]}`}
	}
	cases := []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{"spec 1", map[string]string{"flowseal-z1/s.json": `{"spec":1,"rules":[]}`}, "s.json: spec must be 2, not 1"},
		{"no rules", map[string]string{"flowseal-z1/s.json": `{"spec":2,"upstream":"1.10.4","rev":1,"rules":[]}`}, "s.json: Strategy has no rules."},
		{"unknown root field", map[string]string{"flowseal-z1/s.json": `{"spec":2,"upstream":"1.10.4","rev":1,"wf":{},"rules":[]}`}, `unknown field "wf"`},
		{"unknown rule field", map[string]string{"flowseal-z1/s.json": `{"spec":2,"upstream":"1.10.4","rev":1,"rules":[{"target":"gf-udp","action":"fake-game","note":1}]}`}, `unknown field "note"`},
		{"unknown target", map[string]string{"flowseal-z1/s.json": rule(`"quic"`, `"fake-quic"`)}, `s.json: rules[1]: unknown target "quic"`},
		{"unknown action", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `"fake"`)}, `s.json: rules[1]: unknown action "fake"`},
		{"empty name", map[string]string{"flowseal-z1/s.json": rule(`""`, `"fake-quic"`)}, "name is empty"},
		{"inline target unknown field", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"ipset":["user:x.txt"]}`, `"fake-quic"`)}, `unknown field "ipset"`},
		{"inline action unknown field", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"payload":"all"}`)}, `unknown field "payload"`},
		{"target payload", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"payload":"all"}`, `"fake-game"`)}, `unknown field "payload"`},
		{"bad port", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["443,80"]}`, `"fake-game"`)}, `s.json: rules[1]: udp: port must be N, N-M or $gameFilter: "443,80"`},
		{"bad range", map[string]string{"flowseal-z1/s.json": rule(`{"tcp":["90-80"]}`, `"fake-game"`)}, `tcp: port must be`},
		{"old gf token", map[string]string{"flowseal-z1/s.json": rule(`{"tcp":["$gf.Tcp"]}`, `"fake-game"`)}, `tcp: port must be`},
		{"unknown l7", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"l7":["tls,http"]}`, `"fake-game"`)}, "Unknown l7 'tls,http'."},
		{"unknown bundle", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"lists":["google"]}`, `"fake-game"`)}, `unknown list bundle "google"`},
		{"include bundle in exclude", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"exclude":["general"]}`, `"fake-game"`)}, `bundle "general" in exclude has hostlist or ipset refs`},
		{"exclude bundle in lists", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"lists":["exclude-hosts"]}`, `"fake-game"`)}, `bundle "exclude-hosts" in lists has exclude refs`},
		{"v0.1 rule in action", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"fooling":["TS"]}`)}, "s.json: rules[1]: Unknown fooling 'TS'."},
		{"cutoff text", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"cutoff":"n4"}`)}, `cutoff must be a number or "none"`},
		{"cutoff negative", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"cutoff":-1}`)}, `cutoff must be a number or "none"`},
		{"empty fake slot", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"fake":{"quic":[]}}`)}, "Fake slot 'quic' is empty."},
		{"bad named target", map[string]string{TargetsFile: `{"t":{"udp":["x"]}}`, "flowseal-z1/s.json": okStrategy}, `targets.json: "t": udp: port must be`},
		{"bad named action", map[string]string{ActionsFile: `{"a":{"desync":["Fake"]}}`, "flowseal-z1/s.json": okStrategy}, `actions.json: "a": Unknown desync attack 'Fake'.`},
		{"bad name", map[string]string{ActionsFile: `{"Fake":{"desync":["fake"]}}`, "flowseal-z1/s.json": okStrategy}, `actions.json: name "Fake" is not valid`},
		{"empty bundle", map[string]string{ListsFile: `{"x":{}}`, "flowseal-z1/s.json": okStrategy}, `lists.json: "x": bundle has no refs`},
		{"bundle prefix", map[string]string{ListsFile: `{"x":{"ipset":["ipset.txt"]}}`, "flowseal-z1/s.json": okStrategy}, `lists.json: "x": Path prefix is not lists:/user:/cat:/active:/bin: : ipset.txt`},
		{"unknown bundle field", map[string]string{ListsFile: `{"x":{"hostlistDomains":["a.com"]}}`, "flowseal-z1/s.json": okStrategy}, `unknown field "hostlistDomains"`},
		{"game id", map[string]string{"games/g.json": `{"id":"h","title":"G","version":1,"order":1,"rules":[{"target":"gf-udp","action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: id must be "g"`},
		{"game no title", map[string]string{"games/g.json": `{"id":"g","title":"","version":1,"order":1,"rules":[{"target":"gf-udp","action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: title is empty`},
		{"game about lang", map[string]string{"games/g.json": `{"id":"g","title":"G","about":{"de":"Text"},"version":1,"order":1,"rules":[{"target":"gf-udp","action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: about: unknown language "de". Use en or ru`},
		{"game about empty", map[string]string{"games/g.json": `{"id":"g","title":"G","about":{"en":"Text","ru":" "},"version":1,"order":1,"rules":[{"target":"gf-udp","action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: about: the ru text is empty`},
		{"game updater string", upd(`"sky-log"`), `cannot unmarshal string`},
		{"game updater kind", upd(`{"kind":"x","file":"a.log","pattern":"(?P<ip>x)","list":"x"}`), `games/g.json: updater: unknown updater "x"`},
		{"game updater field", upd(`{"kind":"log-ips","file":"a.log","pattern":"(?P<ip>x)","list":"x","url":"http://a"}`), `unknown field "url"`},
		{"game updater process", upd(`{"kind":"log-ips","process":"C:\\G\\g.exe","file":"a.log","pattern":"(?P<ip>x)","list":"x"}`), `updater: process: "C:\\G\\g.exe" is not a name of an .exe file`},
		{"game updater no dir", upd(`{"kind":"log-ips","file":"C:\\G\\a.log","pattern":"(?P<ip>x)","list":"x"}`), `updater: file: with no process, the path must start with %LOCALAPPDATA%`},
		{"game updater dotdot", upd(`{"kind":"log-ips","file":"%APPDATA%\\..\\a.log","pattern":"(?P<ip>x)","list":"x"}`), `updater: file: bad part ".."`},
		{"game updater dotdot process", upd(`{"kind":"log-ips","process":"g.exe","file":"../a.log","pattern":"(?P<ip>x)","list":"x"}`), `updater: file: bad part ".."`},
		{"game updater absolute", upd(`{"kind":"log-ips","process":"g.exe","file":"\\a.log","pattern":"(?P<ip>x)","list":"x"}`), `updater: file: the path must not be absolute`},
		{"game updater only dir", upd(`{"kind":"log-ips","file":"%APPDATA%","pattern":"(?P<ip>x)","list":"x"}`), `updater: file: the file name is missing`},
		{"game updater regexp", upd(`{"kind":"log-ips","process":"g.exe","file":"a.log","pattern":"(?P<ip>x","list":"x"}`), `updater: pattern: error parsing regexp`},
		{"game updater no ip", upd(`{"kind":"log-ips","process":"g.exe","file":"a.log","pattern":"(x)","list":"x"}`), `updater: pattern: the group (?P<ip>...) is missing`},
		{"game updater no port", upd(`{"kind":"log-ips","process":"g.exe","file":"a.log","pattern":"(?P<ip>x)","ports":["1"],"list":"x"}`), `updater: pattern: ports needs the group (?P<port>...)`},
		{"game updater ports", upd(`{"kind":"log-ips","process":"g.exe","file":"a.log","pattern":"(?P<ip>x):(?P<port>1)","ports":["$gameFilter"],"list":"x"}`), `updater: ports: port must be N or N-M`},
		{"game updater list", upd(`{"kind":"log-ips","process":"g.exe","file":"a.log","pattern":"(?P<ip>x)","list":"general"}`), `updater: list: "general" is not a bundle of this game`},
		{"game updater no user list", upd(`{"kind":"log-ips","process":"g.exe","file":"a.log","pattern":"(?P<ip>x)","list":"y"}`), `updater: list: bundle "y" must have one user: ipset, not 0`},
		{"game bundle clash", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"lists":{"general":{"ipset":["user:x.txt"]}},"rules":[{"target":"gf-udp","action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: lists: "general" is also in lists.json`},
		{"game seed", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"lists":{"x":{"ipset":["user:x.txt"],"seed":"lists:x.txt"}},"rules":[{"target":"gf-udp","action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `unknown field "seed"`},
		{"game option name", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"options":{"O":{"title":{"en":"O"}}},"lists":{"x":{"ipset":["user:x.txt"],"when":"O"}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: options: name "O" is not valid`},
		{"game option no title", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"options":{"o":{"title":{}}},"lists":{"x":{"ipset":["user:x.txt"],"when":"o"}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: options: "o": title is empty`},
		{"game option lang", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"options":{"o":{"title":{"en":"O"},"about":{"de":"X"}}},"lists":{"x":{"ipset":["user:x.txt"],"when":"o"}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: options: "o": about: unknown language "de"`},
		{"game option empty text", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"options":{"o":{"title":{"en":" "}}},"lists":{"x":{"ipset":["user:x.txt"],"when":"o"}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: options: "o": title: the en text is empty`},
		{"game option field", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"options":{"o":{"title":{"en":"O"},"value":true}},"lists":{"x":{"ipset":["user:x.txt"],"when":"o"}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `unknown field "value"`},
		{"game when unknown", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"lists":{"x":{"ipset":["user:x.txt"],"when":"o"}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: lists: "x": when: unknown option "o"`},
		{"game option not used", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"options":{"o":{"title":{"en":"O"}}},"lists":{"x":{"ipset":["user:x.txt"]}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: options: "o" is not used`},
		{"game option no change", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"options":{"o":{"title":{"en":"O"}}},"lists":{"x":{"ipset":["user:x.txt"],"when":"o"}},"rules":[{"target":"gf-udp","action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: options: "o" does not change the rules (options o=off)`},
		{"game too many options", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"options":{"a":{"title":{"en":"A"}},"b":{"title":{"en":"B"}},"c":{"title":{"en":"C"}},"d":{"title":{"en":"D"}},"e":{"title":{"en":"E"}}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: options: a game can have 4 options or fewer`},
		{"game rule", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"rules":[{"target":"gf-udp","action":"nope"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: rules[0]: unknown action "nope"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := v2Tree(t, c.files)
			cat, err := LoadCatalog(dir, "")
			if err == nil {
				err = readStrategies(cat)
			}
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("error %q, want %q", err, c.wantErr)
			}
		})
	}
}

func TestV2Bin(t *testing.T) {
	dir := v2Tree(t, map[string]string{"flowseal-z1/s.json": okStrategy})
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "q.bin"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCatalog(dir, bin); err == nil || !strings.Contains(err.Error(), `actions.json: "fake-game": bin file not found: bin:g.bin`) {
		t.Errorf("missing bin file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(bin, "g.bin"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadCatalog(dir, bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Strategy("flowseal-z1/s"); err != nil {
		t.Error(err)
	}
}

func TestV2Layout(t *testing.T) {
	dir := v2Tree(t, map[string]string{"flowseal-z1/a.json": okStrategy, "flowseal-z1/b.json": okStrategy, "zapman/b.json": zapStrategy})
	c, err := LoadCatalog(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != "stock" || c.Title != "Zapman" {
		t.Errorf("catalog info: %+v", c.CatalogInfo)
	}
	names, err := c.StrategyKeys()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "flowseal-z1/a,flowseal-z1/b,zapman/b" {
		t.Errorf("names: %v", names)
	}
	for _, w := range []struct {
		name    string
		origin  Origin
		version string
	}{
		{"flowseal-z1/a", OriginFlowsealZ1, "Flowseal z1 1.10.4 r1"},
		{"flowseal-z1/b", OriginFlowsealZ1, "Flowseal z1 1.10.4 r1"},
		{"zapman/b", OriginZapman, "Zapman 3"},
	} {
		st, err := c.Strategy(w.name)
		if err != nil {
			t.Fatal(err)
		}
		if st.Key() != w.name || st.Origin() != w.origin {
			t.Errorf("%s: key %s, origin %s, want %s", w.name, st.Key(), st.Origin(), w.origin)
		}
		if st.Version() != w.version {
			t.Errorf("%s: version %q, want %q", w.name, st.Version(), w.version)
		}
	}
	for key, want := range map[string]string{
		"zapman/a":        `strategy "zapman/a" not found`,
		"a":               `strategy "a" must be <origin>/<name>`,
		"flowseal-z1/":    `must be <origin>/<name>`,
		"flowseal-z1/a/b": `must be <origin>/<name>`,
		"flowseal/a":      `strategy "flowseal/a": unknown origin "flowseal"`,
	} {
		if _, err := c.Strategy(key); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", key, err, want)
		}
	}
	if err := os.Remove(filepath.Join(dir, CatalogFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCatalog(dir, ""); err == nil || !strings.Contains(err.Error(), "JSON file not found") {
		t.Errorf("no catalog.json: %v", err)
	}

	cases := []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{"catalog spec", map[string]string{CatalogFile: `{"id":"stock","title":"Z","spec":1}`}, "catalog.json: spec must be 2, not 1"},
		{"catalog id", map[string]string{CatalogFile: `{"id":"Stock","title":"Z","spec":2}`}, `catalog.json: id "Stock" is not valid`},
		{"catalog title", map[string]string{CatalogFile: `{"id":"stock","title":" ","spec":2}`}, "catalog.json: title is empty"},
		{"catalog field", map[string]string{CatalogFile: `{"id":"stock","title":"Z","spec":2,"x":1}`}, `unknown field "x"`},
		{"strategy in root", map[string]string{"s.json": okStrategy}, "s.json: unknown file in the catalog root"},
		{"flowseal no upstream", map[string]string{"flowseal-z1/s.json": withVersion(`"rev":1`)}, `upstream must be an upstream tag`},
		{"flowseal bad upstream", map[string]string{"flowseal-z1/s.json": withVersion(`"upstream":"v 1","rev":1`)}, `upstream must be an upstream tag`},
		{"flowseal no rev", map[string]string{"flowseal-z1/s.json": withVersion(`"upstream":"1.10.4"`)}, "flowseal-z1/s.json: rev must be 1 or more"},
		{"flowseal version", map[string]string{"flowseal-z1/s.json": withVersion(`"upstream":"1.10.4","rev":1,"version":1`)}, "version is for zapman/ strategies"},
		{"zapman no version", map[string]string{"zapman/s.json": withVersion(`"about":"x"`)}, "zapman/s.json: version must be 1 or more"},
		{"zapman upstream", map[string]string{"zapman/s.json": withVersion(`"upstream":"1.10.4","version":1`)}, "upstream and rev are for flowseal-z1/ and flowseal-z2/ strategies"},
		{"zapman rev", map[string]string{"zapman/s.json": withVersion(`"rev":1,"version":1`)}, "upstream and rev are for flowseal-z1/ and flowseal-z2/ strategies"},
		{"game no version", map[string]string{"flowseal-z1/s.json": okStrategy, "games/g.json": `{"id":"g","title":"G","order":1,"rules":[{"target":"gf-udp","action":"fake-game"}]}`}, "games/g.json: version must be 1 or more"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := v2Tree(t, c.files)
			cat, err := LoadCatalog(dir, "")
			if err == nil {
				err = readStrategies(cat)
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("error %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestPortLess(t *testing.T) {
	st := &Strategy{rules: []resolvedRule{
		{tcp: []string{"443", GameFilterPort}, udp: []string{"50000-50100"}},
		{tcp: []string{"2053", "80"}, udp: []string{"5055-5058", "443", "5000-8000"}},
		{tcp: []string{"443"}, udp: []string{"5000"}},
	}}
	tcp, udp := WFPorts(st, nil)
	if got := strings.Join(tcp, ","); got != "80,443,2053,$gf.Tcp" {
		t.Errorf("tcp: %s", got)
	}
	if got := strings.Join(udp, ","); got != "443,5000,5000-8000,5055-5058,50000-50100" {
		t.Errorf("udp: %s", got)
	}
}

// readStrategies reads all strategies of the catalog and gives the first
// error.
func readStrategies(cat *Catalog) error {
	keys, err := cat.StrategyKeys()
	if err != nil {
		return err
	}
	for _, k := range keys {
		if _, err := cat.Strategy(k); err != nil {
			return err
		}
	}
	return nil
}

func TestSplitStrategyKey(t *testing.T) {
	if o, name, err := SplitStrategyKey("flowseal-z1/general (ALT3)"); err != nil || o != OriginFlowsealZ1 || name != "general (ALT3)" {
		t.Fatalf("got %q %q %v", o, name, err)
	}
	for _, key := range []string{
		"flowseal-z1", "flowseal-z1/", "flowseal-z1/ ", "other/general",
		"flowseal-z1/a/b", `flowseal-z1/..\..\x`, "flowseal-z1/..", "flowseal-z1/c:x",
		"flowseal-z1/a*", "flowseal-z1/a ", "flowseal-z1/ a",
	} {
		if _, _, err := SplitStrategyKey(key); err == nil {
			t.Errorf("%q: no error", key)
		}
	}
}
