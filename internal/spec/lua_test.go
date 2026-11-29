package spec

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stockCatalog loads the catalog of strategies/ with no bin folder.
func stockCatalog(t *testing.T) *Catalog {
	t.Helper()
	c, err := LoadCatalog(filepath.Join("..", "..", "strategies"), "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// luaStrategy gives a zapman/ lua strategy with one rule on the target
// google and the blocks.
func luaStrategy(blocks string) string {
	return fmt.Sprintf(`{"spec":2,"version":1,"dialect":"lua","rules":[{"target":"google","lua":%s}]}`, blocks)
}

func TestLuaErrors(t *testing.T) {
	c := stockCatalog(t)
	cases := []struct {
		name, json string
		origin     Origin
		want       string
	}{
		{"unknown fn", luaStrategy(`[{"calls":[{"fn":"pktdebug"}]}]`), OriginZapman, `unknown Lua function "pktdebug"`},
		{"quic_upgrade arg", luaStrategy(`[{"calls":[{"fn":"quic_upgrade","args":{"x":1}}]}]`), OriginZapman, `unknown arg "x"`},
		{"luaexec fn", luaStrategy(`[{"calls":[{"fn":"luaexec","args":{"code":"x"}}]}]`), OriginZapman, `unknown Lua function "luaexec"`},
		{"unknown arg", luaStrategy(`[{"calls":[{"fn":"multisplit","args":{"foo":1}}]}]`), OriginZapman, `unknown arg "foo"`},
		{"bad chars in pos", luaStrategy(`[{"calls":[{"fn":"multisplit","args":{"pos":"1:fake"}}]}]`), OriginZapman, "not allowed"},
		{"space in tls_mod", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"0x00","tls_mod":"rnd --x"}}]}]`), OriginZapman, "not allowed"},
		{"quote in domain", luaStrategy(`[{"calls":[{"fn":"hostfakesplit","args":{"host":"a\"b"}}]}]`), OriginZapman, "not allowed"},
		{"string for int", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"0x00","repeats":"6"}}]}]`), OriginZapman, "must be an integer"},
		{"int out of range", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"0x00","repeats":1000}}]}]`), OriginZapman, "from 1 to 100"},
		{"false flag", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"0x00","optional":false}}]}]`), OriginZapman, "or true"},
		{"string flag", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"0x00","optional":"1"}}]}]`), OriginZapman, "is a flag"},
		{"bad enum", luaStrategy(`[{"calls":[{"fn":"send","args":{"dir":"both"}}]}]`), OriginZapman, "must be one of"},
		{"required arg", luaStrategy(`[{"calls":[{"fn":"fake"}]}]`), OriginZapman, "arg blob is required"},
		{"user: blob", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"user:x.bin"}}]}]`), OriginZapman, "blob must be"},
		{"unknown builtin", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"builtin:x"}}]}]`), OriginZapman, "unknown builtin blob"},
		{"missing cat file", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"cat:fakes/none.bin"}}]}]`), OriginZapman, "catalog file not found"},
		{"active with no default", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"active:NONE"}}]}]`), OriginZapman, "has no default"},
		{"clone before the clone call", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"clone:t"}}]}]`), OriginZapman, "no tls_client_hello_clone call before"},
		{"clone as pattern", luaStrategy(`[{"calls":[{"fn":"tls_client_hello_clone","args":{"blob":"t"}},{"fn":"multisplit","args":{"seqovl_pattern":"clone:t"}}]}]`), OriginZapman, "not allowed here"},
		{"builtin clone name", luaStrategy(`[{"calls":[{"fn":"tls_client_hello_clone","args":{"blob":"fake_default_tls"}}]}]`), OriginZapman, "clone blob name"},
		{"unknown payload", luaStrategy(`[{"payload":["tls"],"calls":[{"fn":"multisplit"}]}]`), OriginZapman, `unknown payload "tls"`},
		{"second block with no payload", luaStrategy(`[{"calls":[{"fn":"multisplit"}]},{"calls":[{"fn":"multisplit"}]}]`), OriginZapman, "Only the first block"},
		{"bad range", luaStrategy(`[{"outRange":"<s1","calls":[{"fn":"multisplit"}]}]`), OriginZapman, "outRange must be"},
		{"no calls", luaStrategy(`[{"payload":["all"],"calls":[]}]`), OriginZapman, "block has no calls"},
		{"no blocks", luaStrategy(`[]`), OriginZapman, "no payload blocks"},
		{"null arg", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":null}}]}]`), OriginZapman, "Lua arg must be"},
		{"object arg", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":{}}}]}]`), OriginZapman, "Lua arg must be"},
		{"float arg", luaStrategy(`[{"calls":[{"fn":"fake","args":{"blob":"0x00","repeats":1.5}}]}]`), OriginZapman, "integer"},
		{"lua rule with action", `{"spec":2,"version":1,"dialect":"lua","rules":[{"target":"google","action":"multisplit-sni","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginZapman, "has lua, not action"},
		{"lua rule with anyProtocol", `{"spec":2,"version":1,"dialect":"lua","rules":[{"target":"gf-tcp","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginZapman, "anyProtocol"},
		{"desync rule with lua", `{"spec":2,"version":1,"rules":[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginZapman, "lua blocks need the dialect lua"},
		{"desync rule with no action", `{"spec":2,"version":1,"rules":[{"target":"google"}]}`, OriginZapman, "rule has no action"},
		{"unknown dialect", `{"spec":2,"version":1,"dialect":"z2","rules":[{"target":"google","action":"x"}]}`, OriginZapman, "unknown dialect"},
		{"globals on desync", `{"spec":2,"version":1,"globals":{"ipcacheHostname":true},"rules":[{"target":"google","action":"x"}]}`, OriginZapman, "globals need the dialect lua"},
		{"empty globals", `{"spec":2,"version":1,"dialect":"lua","globals":{},"rules":[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginZapman, "globals is empty"},
		{"false globals flag", `{"spec":2,"version":1,"dialect":"lua","globals":{"wfTcpEmpty":false,"ipcacheHostname":true},"rules":[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginZapman, "globals flag must be true"},
		{"payload in wssize", luaStrategy(`[{"calls":[{"fn":"wssize","args":{"payload":["all"],"wsize":1}}]}]`), OriginZapman, `unknown arg "payload"`},
		{"bad ipcache lifetime", `{"spec":2,"version":1,"dialect":"lua","globals":{"ipcacheLifetime":0},"rules":[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginZapman, "ipcacheLifetime"},
		{"flowseal-z1 lua", `{"spec":2,"upstream":"1.0.0","rev":1,"dialect":"lua","rules":[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginFlowsealZ1, "must have the dialect desync"},
		{"flowseal-z2 desync", `{"spec":2,"upstream":"2.0.0-rc","rev":1,"rules":[{"target":"google","action":"multisplit-sni"}]}`, OriginFlowsealZ2, "a flowseal-z2/ strategy must have the dialect lua"},
		{"flowseal-z2 version", `{"spec":2,"version":1,"dialect":"lua","rules":[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginFlowsealZ2, "version is for zapman/ strategies"},
	}
	for _, tc := range cases {
		_, err := c.ParseStrategy("x", tc.origin, []byte(tc.json))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", tc.name, err, tc.want)
		}
	}
}

// TestLuaGameRule checks that a game rule cannot have lua blocks.
func TestLuaGameRule(t *testing.T) {
	c := stockCatalog(t)
	var rules []Rule
	if err := json.Unmarshal([]byte(`[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]`), &rules); err != nil {
		t.Fatal(err)
	}
	_, err := c.resolveRules("games/x.json", rules, nil, DialectDesync)
	if err == nil || !strings.Contains(err.Error(), "a game always has the dialect desync") {
		t.Errorf("error %v", err)
	}
}

// TestLuaEngine checks that a lua strategy builds only for winws2.
func TestLuaEngine(t *testing.T) {
	c := stockCatalog(t)
	st, err := c.ParseStrategy("x", OriginZapman, []byte(luaStrategy(`[{"calls":[{"fn":"multisplit","args":{"pos":"1"}}]}]`)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(st, nil, Winws, goldenPaths, GameFilter{}); err == nil || !strings.Contains(err.Error(), "builds only for winws2") {
		t.Errorf("winws: error %v", err)
	}
	lines, err := Build(st, nil, Winws2, goldenPaths, GameFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if got := lines[len(lines)-1]; !strings.HasSuffix(got, " --lua-desync=multisplit:pos=1") {
		t.Errorf("last line %q", got)
	}
	// A desync strategy builds only for winws.
	z1, err := c.Strategy("flowseal-z1/general")
	if err != nil {
		t.Fatal(err)
	}
	if z1.Engine() != Winws || st.Engine() != Winws2 {
		t.Errorf("engines %s, %s", z1.Engine(), st.Engine())
	}
	if _, err := Build(z1, nil, Winws2, goldenPaths, GameFilter{}); err == nil || !strings.Contains(err.Error(), "dialect desync: it builds only for winws, not for winws2") {
		t.Errorf("desync on winws2: error %v", err)
	}
}

// luaPinTree writes a catalog with the fixture testdata/lua/quic-upgrade.lua
// as lua/quic-upgrade.lua (with CRLF line ends when crlf) and the pin. An
// empty pin is no lua map in catalog.json.
func luaPinTree(t *testing.T, pin string, crlf bool) (dir string, data []byte) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "lua", "quic-upgrade.lua"))
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	file := data
	if crlf {
		file = bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
	}
	info := `{"id":"stock","title":"Z","spec":2}`
	if pin != "" {
		info = `{"id":"stock","title":"Z","spec":2,"lua":{"quic-upgrade.lua":"` + pin + `"}}`
	}
	return v2Tree(t, map[string]string{
		CatalogFile:            info,
		"lua/quic-upgrade.lua": string(file),
		"flowseal-z1/s.json":   okStrategy,
	}), data
}

// quicUpgrade is a lua strategy with a quic_upgrade call.
const quicUpgrade = `{"spec":2,"version":1,"dialect":"lua","rules":[{"target":"quic-general","lua":[{"payload":["quic_initial"],"calls":[{"fn":"quic_upgrade"},{"fn":"fake","args":{"blob":"0x00","repeats":2}}]}]}]}`

// TestLuaPin checks the pins of the catalog Lua files: the load and the
// build compare the SHA256, the argv loads the file from the catalog, and
// CheckArgv allows only the pinned files.
func TestLuaPin(t *testing.T) {
	_, data := luaPinTree(t, "", false)
	sum := sha256.Sum256(data)
	pin := hex.EncodeToString(sum[:])

	// A file with CRLF line ends has the same pin.
	dir, _ := luaPinTree(t, pin, true)
	c, err := LoadCatalog(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.ParseStrategy("q", OriginZapman, []byte(quicUpgrade))
	if err != nil {
		t.Fatal(err)
	}
	lines, err := Build(st, nil, Winws2, goldenPaths, GameFilter{})
	if err != nil {
		t.Fatal(err)
	}
	const want = `--lua-init=@"C:\zapman\bin\lua\zapret-lib.lua" --lua-init=@"C:\zapman\bin\lua\zapret-antidpi.lua" --lua-init=@"C:\zapman\strategies\lua\quic-upgrade.lua"`
	if lines[1] != want {
		t.Errorf("lua-init line %q, want %q", lines[1], want)
	}
	if got := lines[len(lines)-1]; !strings.HasSuffix(got, " --lua-desync=quic_upgrade --lua-desync=fake:blob=hex_00:repeats=2") {
		t.Errorf("last line %q", got)
	}
	if err := CheckArgv(Winws2, st.BuildPaths(goldenPaths), lines); err != nil {
		t.Errorf("CheckArgv with the pins: %v", err)
	}
	if err := CheckArgv(Winws2, goldenPaths, lines); err == nil || !strings.Contains(err.Error(), "--lua-init can only load") {
		t.Errorf("CheckArgv with no pins: %v", err)
	}

	// A file that changed after the load is a build error.
	if err := os.WriteFile(filepath.Join(dir, "lua", "quic-upgrade.lua"), []byte("os.execute('calc')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(st, nil, Winws2, goldenPaths, GameFilter{}); err == nil || !strings.Contains(err.Error(), "not the pin") {
		t.Errorf("changed file: error %v", err)
	}

	// A strategy with no quic_upgrade call has no catalog Lua file.
	plain, err := c.ParseStrategy("p", OriginZapman, []byte(strings.Replace(quicUpgrade, `{"fn":"quic_upgrade"},`, "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	lines, err = Build(plain, nil, Winws2, goldenPaths, GameFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(lines[1], "quic-upgrade") {
		t.Errorf("lua-init line %q has an unused file", lines[1])
	}

	// No pin: the strategy is an error.
	dir, _ = luaPinTree(t, "", false)
	c, err = LoadCatalog(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ParseStrategy("q", OriginZapman, []byte(quicUpgrade)); err == nil || !strings.Contains(err.Error(), "has no pin") {
		t.Errorf("no pin: error %v", err)
	}
}

// TestStockLuaPin checks that the stock catalog pins strategies/lua/
// quic-upgrade.lua (the file of Flowseal) and that a quic_upgrade call loads
// it from the catalog.
func TestStockLuaPin(t *testing.T) {
	c := stockCatalog(t)
	if c.Lua["quic-upgrade.lua"] == "" {
		t.Fatal("catalog.json has no pin of quic-upgrade.lua")
	}
	st, err := c.ParseStrategy("q", OriginZapman, []byte(quicUpgrade))
	if err != nil {
		t.Fatal(err)
	}
	lines, err := Build(st, nil, Winws2, st.BuildPaths(goldenPaths), GameFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(lines[1], ` --lua-init=@"C:\zapman\strategies\lua\quic-upgrade.lua"`) {
		t.Errorf("lua-init line %q has no quic-upgrade.lua", lines[1])
	}
	if err := CheckArgv(Winws2, st.BuildPaths(goldenPaths), lines); err != nil {
		t.Errorf("CheckArgv: %v", err)
	}
}

// TestLuaPinErrors checks the lua map of catalog.json.
func TestLuaPinErrors(t *testing.T) {
	zero := strings.Repeat("0", 64)
	for _, c := range []struct {
		name, info string
		file       bool
		want       string
	}{
		{"SHA mismatch", `"lua":{"quic-upgrade.lua":"` + zero + `"}`, true, "not the pin " + zero},
		{"missing file", `"lua":{"quic-upgrade.lua":"` + zero + `"}`, false, "lua/quic-upgrade.lua is not found"},
		{"bad name", `"lua":{"../x.lua":"` + zero + `"}`, true, `lua: name "../x.lua" is not valid`},
		{"no .lua", `"lua":{"quic-upgrade":"` + zero + `"}`, true, "is not valid"},
		{"bad hash", `"lua":{"quic-upgrade.lua":"00"}`, true, "is not a SHA256"},
		{"upper hash", `"lua":{"quic-upgrade.lua":"` + strings.Repeat("A", 64) + `"}`, true, "is not a SHA256"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{
				CatalogFile:          `{"id":"stock","title":"Z","spec":2,` + c.info + `}`,
				"flowseal-z1/s.json": okStrategy,
			}
			if c.file {
				files["lua/quic-upgrade.lua"] = "x\n"
			}
			_, err := LoadCatalog(v2Tree(t, files), "")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %v, want %q", err, c.want)
			}
		})
	}
}

// TestLuaArgJSON checks that a Lua arg keeps its JSON type.
func TestLuaArgJSON(t *testing.T) {
	const in = `{"a":"x","b":-5,"c":["p","q"],"d":true}`
	var m map[string]LuaArg
	if err := json.Unmarshal([]byte(in), &m); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != in {
		t.Errorf("got %s, want %s", out, in)
	}
}

// TestLuaFnsCoverDesync checks that each attack of the desync dialect is a
// Lua function: games build for winws2 with these calls.
func TestLuaFnsCoverDesync(t *testing.T) {
	for name := range v01Attacks {
		if _, ok := luaFns[name]; !ok {
			t.Errorf("attack %s is not in luaFns", name)
		}
	}
}
