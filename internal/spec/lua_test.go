package spec

import (
	"encoding/json"
	"fmt"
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
		{"bad ipcache lifetime", `{"spec":2,"version":1,"dialect":"lua","globals":{"ipcacheLifetime":0},"rules":[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginZapman, "ipcacheLifetime"},
		{"flowseal-z1 lua", `{"spec":2,"upstream":"1.0.0","rev":1,"dialect":"lua","rules":[{"target":"google","lua":[{"calls":[{"fn":"multisplit"}]}]}]}`, OriginFlowsealZ1, "must have the dialect desync"},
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
