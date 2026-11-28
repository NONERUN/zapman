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
		{"tlsMod lua-init", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, act("tlsMod", `"rnd --lua-init=@C:\\x.lua"`))}, `s.json: rules[1]: tlsMod has a character that is not allowed`},
		{"tlsMod lua arg", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, act("tlsMod", `"rnd:blob=x"`))}, `tlsMod has a character that is not allowed`},
		{"ipId luaexec", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, act("ipId", `"x --lua-desync=luaexec:code=os.execute"`))}, `s.json: rules[1]: ipId has a character that is not allowed`},
		{"ipId quote", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, act("ipId", `"x\"--a"`))}, `ipId has a character that is not allowed`},
		{"splitPos", map[string]string{"flowseal-z1/s.json": rule(tcp, split("splitPos", `"1 --lua-init=x"`))}, `splitPos has a character that is not allowed`},
		{"hostfakesplitMod", map[string]string{"flowseal-z1/s.json": rule(tcp, split("hostfakesplitMod", `"host=a.ru --lua-init=x"`))}, `hostfakesplitMod has a character that is not allowed`},
		{"hostfakesplitMod lua arg", map[string]string{"flowseal-z1/s.json": rule(tcp, split("hostfakesplitMod", `"host=a.ru:blob=x"`))}, `hostfakesplitMod has a character that is not allowed`},
		{"hostfakesplitMod unknown mod", map[string]string{"flowseal-z1/s.json": rule(tcp, split("hostfakesplitMod", `"host=a.ru,midhost=2"`))}, `hostfakesplitMod has a character that is not allowed`},
		{"hostfakesplitMod altorder", map[string]string{"flowseal-z1/s.json": rule(tcp, split("hostfakesplitMod", `"altorder=4"`))}, `hostfakesplitMod has a character that is not allowed`},
		{"fakedsplitPattern raw", map[string]string{"flowseal-z1/s.json": rule(tcp, split("fakedsplitPattern", `"0x00 --lua-init=x"`))}, `fakedsplitPattern must be 0x<hex> or a`},
		{"l3", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"l3":"ipv4 --lua-init=x"}`, `"fake-game"`)}, `l3 must be ipv4, ipv6 or both`},
		{"domain", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"domains":["a.com --lua-init=x"]}`, `"fake-game"`)}, `domains has a character that is not allowed`},
		{"exclude domain", map[string]string{"flowseal-z1/s.json": rule(`{"udp":["1"],"excludeDomains":["a.com\"x"]}`, `"fake-game"`)}, `excludeDomains has a character that is not allowed`},
		{"fake ref quote", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"fake":{"unknownUdp":["bin:g.bin\"x"]}}`)}, `Fake value is not valid`},
		{"fake ref backslash", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"fake":{"unknownUdp":["bin:a\\"]}}`)}, `Fake value is not valid`},
		{"fake ref dotdot", map[string]string{"flowseal-z1/s.json": rule(`"gf-udp"`, `{"desync":["fake"],"fake":{"unknownUdp":["bin:../lua/x.lua"]}}`)}, `Fake value is not valid`},
		{"seqovlPattern quote", map[string]string{"flowseal-z1/s.json": rule(tcp, `{"desync":["multisplit"],"seqovl":1,"seqovlPattern":"bin:a\" --lua-init=x"}`)}, `seqovlPattern must be a`},
		{"bundle ref space", map[string]string{ListsFile: `{"general":{"hostlist":["lists:list-general.txt"]},"exclude-hosts":{"hostlistExclude":["lists:list-exclude.txt"]},"x":{"ipset":["user:a.txt\" --lua-init=@x"]}}`, "flowseal-z1/s.json": okStrategy}, `lists.json: "x": ipset: the file name has a character that is not allowed`},
		{"game bundle ref", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"lists":{"x":{"ipset":["user:a b.txt"]}},"rules":[{"target":{"udp":["1"],"lists":["x"]},"action":"fake-game"}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: lists: "x": ipset: the file name has a character that is not allowed`},
		{"named action", map[string]string{ActionsFile: `{"fake-quic":{"desync":["fake"],"repeats":6,"fake":{"quic":["bin:q.bin"]}},"fake-game":{"desync":["fake"],"cutoff":4,"fake":{"unknownUdp":["bin:g.bin"]}},"a":{"desync":["fake"],"tlsMod":"rnd --lua-init=x"}}`, "flowseal-z1/s.json": okStrategy}, `actions.json: "a": tlsMod has a character that is not allowed`},
		{"game action", map[string]string{"games/g.json": `{"id":"g","title":"G","version":1,"order":1,"rules":[{"target":"gf-udp","action":{"desync":["fake"],"ipId":"x --lua-desync=luaexec","fake":{"unknownUdp":["bin:g.bin"]}}}]}`, "flowseal-z1/s.json": okStrategy}, `games/g.json: rules[0]: ipId has a character that is not allowed`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := v2Tree(t, c.files)
			cat, err := LoadCatalog(dir, "")
			if err == nil {
				_, err = cat.Strategy("flowseal-z1/s")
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

// craftedSpec has profiles with injection values. The catalog refuses each
// of them (TestInjectionRejected). Here they go to the builder without the
// catalog checks, as if a check is missing.
func craftedSpec() *V01Spec {
	tls := FakeSlot{Set: true, Refs: StringList{"!"}}
	hex := FakeSlot{Set: true, Refs: StringList{"0x00"}}
	return &V01Spec{WF: &V01WF{TCP: StringList{"443"}, UDP: StringList{"443"}}, Profiles: []V01Profile{
		{TCP: "443", L7: "tls", Desync: StringList{"fake"}, Fake: V01Fakes{TLS: tls}, TLSMod: `rnd --lua-init=@C:\evil.lua`},
		{UDP: "443", Desync: StringList{"fake"}, Fake: V01Fakes{UnknownUDP: hex}, IPID: "x --lua-desync=luaexec:code=os.execute(1)"},
		{TCP: "443", Desync: StringList{"hostfakesplit"}, HostfakesplitMod: `host=a.ru --lua-init=@C:\evil.lua`},
		{TCP: "443", Desync: StringList{"multisplit"}, Hostlist: StringList{`user:a.txt" --lua-init=@"C:\evil.lua`}, SplitPos: "1"},
	}}
}

// TestCraftedArgv is a golden-like test: a crafted catalog cannot give an
// argv with --lua-init of a foreign file or with luaexec.
func TestCraftedArgv(t *testing.T) {
	for _, eng := range []Engine{Winws, Winws2} {
		s := craftedSpec()
		if _, err := BuildV01(s, eng, goldenPaths, GameFilter{}); err == nil {
			t.Errorf("%s: BuildV01 of the crafted spec gives no error", eng)
		}
		for i := range s.Profiles {
			one := &V01Spec{WF: s.WF, Profiles: s.Profiles[i : i+1]}
			build := buildWinws2
			if eng == Winws {
				build = buildWinws
			}
			lines, err := build(one, goldenPaths, GameFilter{})
			if err != nil {
				t.Fatalf("%s profile %d: %v", eng, i, err)
			}
			text := strings.Join(lines, "\n")
			// The bug: without the checks the value adds an engine arg.
			if !strings.Contains(text, `--lua-init=@C:\evil.lua`) && !strings.Contains(text, `--lua-init=@"C:\evil.lua`) && !strings.Contains(text, "luaexec") {
				t.Errorf("%s profile %d: the crafted value is not in the argv:\n%s", eng, i, text)
			}
			if len(argvRuleErrors(eng, lines)) == 0 {
				t.Errorf("%s profile %d: argvRuleErrors finds nothing:\n%s", eng, i, text)
			}
			if err := CheckArgv(eng, goldenPaths, lines); err == nil {
				t.Errorf("%s profile %d: CheckArgv gives no error:\n%s", eng, i, text)
			}
		}
	}
}

func TestCheckArgv(t *testing.T) {
	const lib = `--lua-init=@"C:\zapman\bin\lua\zapret-lib.lua"`
	cases := []struct {
		eng  Engine
		line string
		want string // empty: no error
	}{
		{Winws, `--wf-tcp=80,443 --wf-udp=`, ""},
		{Winws, `--filter-tcp=443 --hostlist="C:\Program Files\z\list.txt" --dpi-desync=fake --dpi-desync-fake-tls=! --dpi-desync-fake-tls-mod=rnd,sni=ya.ru --new`, ""},
		{Winws2, lib + ` --lua-init=@"C:\zapman\bin\lua\zapret-antidpi.lua"`, ""},
		{Winws2, `--chdir="C:\zapman\bin" --blob=g:@"C:\zapman\bin\g.bin" --blob=hex_00:0x00 --payload=~empty,stun --out-range=-d10 --lua-desync=fake:blob=g:tcp_ack=-66000`, ""},
		{Winws2, `--lua-init=@"C:\zapman\user\x.lua"`, "--lua-init can only load"},
		{Winws2, `--lua-init=@"C:\zapman\bin\lua\zapret-lib.lua" --lua-init=x`, "--lua-init can only load"},
		{Winws, lib, "winws2 only"},
		{Winws2, `--lua-desync=luaexec:code=x`, "luaexec"},
		{Winws2, `--lua-desync=fake:blob=a:LuaExec=1`, "luaexec"},
		{Winws2, `--lua-desync=pktdebug`, `function "pktdebug"`},
		{Winws2, `--lua-desync=send`, ""},
		{Winws2, `--lua-desync=fake:blob=g:%x=1`, `arg name "%x"`},
		{Winws2, `--lua-desync=fake:blob=g:Repeats=1`, `arg name "Repeats"`},
		{Winws, `--dpi-desync=fake --wf-raw=x`, "unknown flag --wf-raw"},
		{Winws, `--dpi-desync=fake x`, "does not start with --"},
		{Winws, `--ip-id=a"b"`, "after = or @"},
		{Winws, `--hostlist="C:\a" --x`, "unknown flag"},
		{Winws, `--hostlist="C:\a"b`, "at the end of the item"},
		{Winws, `--hostlist="C:\a\"`, "end with"},
		{Winws, `--hostlist=""`, "empty"},
		{Winws, `--hostlist="C:\a`, "does not close"},
		{Winws, "--dpi-desync=fake\t--new", "control character"},
		{Winws, `--dpi-desync-fake-tls-mod=rnd;x`, "not allowed out of quotes"},
		{Winws, `--new=1`, "no value"},
	}
	for _, c := range cases {
		err := CheckArgv(c.eng, goldenPaths, []string{c.line})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s %q: %v", c.eng, c.line, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s %q: error %v, want %q", c.eng, c.line, err, c.want)
		}
	}
}

func TestHasChdir(t *testing.T) {
	for _, tc := range []struct {
		lines []string
		want  bool
	}{
		{[]string{`--wf-tcp=443`, `--chdir="D:\l" --a=1`}, true},
		{[]string{`--blob=a:@"C:\x --chdir=y\a.bin"`}, false},
		{[]string{`--a=1`, ``}, false},
	} {
		if got := HasChdir(tc.lines); got != tc.want {
			t.Errorf("%q: %v", tc.lines, got)
		}
	}
}
