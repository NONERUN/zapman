package spec

import (
	"strings"
	"testing"
)

// TestInjectionRejected checks that a free string of the catalog cannot add
// engine args. The values have spaces, quotes or ":" that make new argv
// items or new Lua args.
func TestInjectionRejected(t *testing.T) {
	rule := func(target, action string) string {
		return `{"spec":2,"upstream":"1.10.4","rev":1,"rules":[{"target":"quic-general","action":"fake-quic"},{"target":` + target + `,"action":` + action + `}]}`
	}
	act := func(field, value string) string {
		return `{"desync":["fake"],"fake":{"unknownUdp":["bin:g.bin"]},"` + field + `":` + value + `}`
	}
	split := func(field, value string) string {
		return `{"desync":["multisplit","hostfakesplit","fakedsplit"],"` + field + `":` + value + `}`
	}
	tcp := `{"tcp":["443"]}`
	cases := []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{"tlsMod lua-init", map[string]string{"flowseal/s.json": rule(`"gf-udp"`, act("tlsMod", `"rnd --lua-init=@C:\\x.lua"`))}, `s.json: rules[1]: tlsMod has a character that is not allowed`},
		{"tlsMod lua arg", map[string]string{"flowseal/s.json": rule(`"gf-udp"`, act("tlsMod", `"rnd:blob=x"`))}, `tlsMod has a character that is not allowed`},
		{"ipId luaexec", map[string]string{"flowseal/s.json": rule(`"gf-udp"`, act("ipId", `"x --lua-desync=luaexec:code=os.execute"`))}, `s.json: rules[1]: ipId has a character that is not allowed`},
		{"ipId quote", map[string]string{"flowseal/s.json": rule(`"gf-udp"`, act("ipId", `"x\"--a"`))}, `ipId has a character that is not allowed`},
		{"splitPos", map[string]string{"flowseal/s.json": rule(tcp, split("splitPos", `"1 --lua-init=x"`))}, `splitPos has a character that is not allowed`},
		{"hostfakesplitMod", map[string]string{"flowseal/s.json": rule(tcp, split("hostfakesplitMod", `"host=a.ru --lua-init=x"`))}, `hostfakesplitMod has a character that is not allowed`},
		{"hostfakesplitMod lua arg", map[string]string{"flowseal/s.json": rule(tcp, split("hostfakesplitMod", `"host=a.ru:blob=x"`))}, `hostfakesplitMod has a character that is not allowed`},
		{"fakedsplitPattern raw", map[string]string{"flowseal/s.json": rule(tcp, split("fakedsplitPattern", `"0x00 --lua-init=x"`))}, `fakedsplitPattern must be 0x<hex> or a`},
		{"l3", map[string]string{"flowseal/s.json": rule(`{"udp":["1"],"l3":"ipv4 --lua-init=x"}`, `"fake-game"`)}, `l3 must be ipv4, ipv6 or both`},
		{"payload", map[string]string{"flowseal/s.json": rule(`{"udp":["1"],"payload":"all --lua-init=x"}`, `"fake-game"`)}, `payload must contain comma-separated payload names`},
		{"domain", map[string]string{"flowseal/s.json": rule(`{"udp":["1"],"domains":["a.com --lua-init=x"]}`, `"fake-game"`)}, `domains has a character that is not allowed`},
		{"exclude domain", map[string]string{"flowseal/s.json": rule(`{"udp":["1"],"excludeDomains":["a.com\"x"]}`, `"fake-game"`)}, `excludeDomains has a character that is not allowed`},
		{"fake ref quote", map[string]string{"flowseal/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"fake":{"unknownUdp":["bin:g.bin\"x"]}}`)}, `Fake value is not valid`},
		{"fake ref backslash", map[string]string{"flowseal/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"fake":{"unknownUdp":["bin:a\\"]}}`)}, `Fake value is not valid`},
		{"fake ref dotdot", map[string]string{"flowseal/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"fake":{"unknownUdp":["bin:../lua/x.lua"]}}`)}, `Fake value is not valid`},
		{"seqovlPattern quote", map[string]string{"flowseal/s.json": rule(tcp, `{"desync":["multisplit"],"seqovl":1,"seqovlPattern":"bin:a\" --lua-init=x"}`)}, `seqovlPattern must be a`},
		{"bundle ref space", map[string]string{ListsFile: `{"general":{"hostlist":["lists:list-general.txt"]},"exclude-hosts":{"hostlistExclude":["lists:list-exclude.txt"]},"x":{"ipset":["user:a.txt\" --lua-init=@x"]}}`, "flowseal/s.json": okStrategy}, `lists.json: "x": ipset: the file name has a character that is not allowed`},
		{"game bundle ref", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"lists":{"x":{"ipset":["user:a b.txt"]}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal/s.json": okStrategy}, `games/g.json: lists: "x": ipset: the file name has a character that is not allowed`},
		{"named action", map[string]string{ActionsFile: `{"fake-quic":{"desync":["fake"],"repeats":6,"fake":{"quic":["bin:q.bin"]}},"fake-game":{"desync":["fake"],"cutoff":4,"fake":{"unknownUdp":["bin:g.bin"]}},"a":{"desync":["fake"],"tlsMod":"rnd --lua-init=x"}}`, "flowseal/s.json": okStrategy}, `actions.json: "a": tlsMod has a character that is not allowed`},
		{"game action", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"rules":[{"target":"gf-udp","action":{"desync":["fake"],"ipId":"x --lua-desync=luaexec","fake":{"unknownUdp":["bin:g.bin"]}}}]}`, "flowseal/s.json": okStrategy}, `games/g.json: rules[0]: ipId has a character that is not allowed`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := v2Tree(t, c.files)
			cat, err := LoadCatalog(dir, "")
			if err == nil {
				_, err = cat.Strategy("s")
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
