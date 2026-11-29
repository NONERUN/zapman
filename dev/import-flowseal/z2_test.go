package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// testTagZ2 is the upstream tag of the zapret2 import test.
const testTagZ2 = "2.0.0-rc2"

// TestImportZ2 imports the zapret2 .bat files of testTagZ2 from git. Each
// file must map, pass the round trip and be the same as its flowseal-z2/
// file. The test is skipped when git or the tag is not available.
func TestImportZ2(t *testing.T) {
	if err := exec.Command("git", "-C", root, "rev-parse", "--verify", "--quiet", testTagZ2+"^{commit}").Run(); err != nil {
		t.Skipf("git or the upstream tag %s is not available: %v", testTagZ2, err)
	}
	var log bytes.Buffer
	res, err := run(options{Git: root, Origin: "flowseal-z2", Ref: testTagZ2, Dir: filepath.Join(root, "strategies")}, &log)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(log.String())
	if len(res) != 26 {
		t.Errorf("got %d results, want 26", len(res))
	}
	for _, r := range res {
		if r.Status != statusSame {
			t.Errorf("%s: status %s: %v %v", r.Name, r.Status, r.Err, r.Diff)
		}
	}
	if c := exitCode(res); c != 0 {
		t.Errorf("exit code %d, want 0", c)
	}
}

// z2Bat is a small zapret2 .bat file with the forms of the Flowseal files:
// the empty lines between the groups, the templates and --lua-init code.
const z2Bat = "@echo off\r\nset \"BIN=%~dp0bin\\\"\r\nset \"LISTS=%~dp0lists\\\"\r\nset \"LUA=%~dp0lua\\\"\r\n" +
	"start \"zapret: %~n0\" /min \"%BIN%winws2.exe\" --debug=0 --wf-tcp-out=443,%GameFilterTCP% --wf-udp-out=443 ^\r\n" +
	"\r\n" +
	"--lua-init=@\"%LUA%zapret-lib.lua\" --lua-init=\"zero4=string.rep(string.char(0),4)\" --blob=one:0x01 ^\r\n" +
	"--ipcache-hostname=1 --ipcache-lifetime=60 ^\r\n" +
	"\r\n" +
	"--template=i --ipset-exclude=\"%LISTS%ipset-exclude.txt\" --new ^\r\n" +
	"--template=h --hostlist-exclude=\"%LISTS%list-exclude.txt\" --import=i --new ^\r\n" +
	"--name=\"A b\" --filter-tcp=443 --import=h --import=i --payload=tls_client_hello ^\r\n" +
	"--lua-desync=fake:blob=zero4:repeats=2 --out-range=-n3 --lua-desync=multisplit:pos=1:seqovl_pattern=one ^\r\n" +
	"--new --filter-udp=443 --lua-desync=fake:blob=fake_default_quic:tcp_ts_up\r\n" +
	"echo done\r\n"

func TestParseArgs2(t *testing.T) {
	words, err := batWords([]byte(z2Bat), exeWinws2)
	if err != nil {
		t.Fatal(err)
	}
	a, err := parseArgs2(words, batPrefixes2)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.WFTCP, ","); got != "443,%GameFilterTCP%" {
		t.Errorf("wf-tcp-out: %s", got)
	}
	if got := strings.Join(a.LuaFiles, " "); got != "lua/zapret-lib.lua" {
		t.Errorf("lua files: %s", got)
	}
	if a.Blobs["zero4"] != "0x00000000" || a.Blobs["one"] != "0x01" {
		t.Errorf("blobs: %v", a.Blobs)
	}
	if got := mustJSON(a.Globals); got != `{"ipcacheHostname":true,"ipcacheLifetime":60}` {
		t.Errorf("globals: %s", got)
	}
	if len(a.Profiles) != 2 {
		t.Fatalf("got %d profiles, want 2", len(a.Profiles))
	}
	p := a.Profiles[0]
	want := "--filter-tcp=443 --hostlist-exclude=lists/list-exclude.txt --ipset-exclude=lists/ipset-exclude.txt --payload=tls_client_hello " +
		"--lua-desync=fake:blob=zero4:repeats=2 --out-range=-n3 --lua-desync=multisplit:pos=1:seqovl_pattern=one"
	if p.Name != "A b" || argsText(p.Args) != want {
		t.Errorf("profile 1: %q:\ngot  %s\nwant %s", p.Name, argsText(p.Args), want)
	}
	if len(a.Notes) != 1 || !strings.Contains(a.Notes[0], "--ipset-exclude=lists/ipset-exclude.txt is two times") {
		t.Errorf("notes: %v", a.Notes)
	}

	l, err := lower(a)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(l.Blocks[0]); got != `[{"payload":["tls_client_hello"],"calls":[{"fn":"fake","args":{"blob":"0x00000000","repeats":2}}]},`+
		`{"payload":["tls_client_hello"],"outRange":"-n3","calls":[{"fn":"multisplit","args":{"pos":"1","seqovl_pattern":"0x01"}}]}]` {
		t.Errorf("blocks of profile 1: %s", got)
	}
	if got := mustJSON(l.Blocks[1]); got != `[{"calls":[{"fn":"fake","args":{"blob":"builtin:fake_default_quic","tcp_ts_up":true}}]}]` {
		t.Errorf("blocks of profile 2: %s", got)
	}
	if got := argsText(l.Filters[1]); got != "--filter-udp=443" {
		t.Errorf("filters of profile 2: %s", got)
	}
}

func TestParseArgs2Errors(t *testing.T) {
	const lib = "--lua-init=@lua/zapret-lib.lua "
	for _, tc := range []struct{ args, want string }{
		{"--filter-tcp=443", "no --lua-init files"},
		{lib + "--filter-tcp=443 --blob=a:0x00", "--blob is after a profile flag"},
		{lib + "--debug=1 --filter-tcp=443", "only 0 is supported"},
		{lib + `--lua-init=os.execute("calc") --filter-tcp=443`, "only a file or the code"},
		{lib + "--lua-init=@C:/x.lua --filter-tcp=443", "is not in the lua folder"},
		{lib + "--blob=a:@x.bin --blob=a:0x00 --filter-tcp=443", "blob a is two times"},
		{lib + "--blob=a:abc --filter-tcp=443", "only 0x<hex> or @file"},
		{lib + "--filter-tcp=443 --import=x", "no template x before it"},
		{lib + "--template=t --filter-tcp=443 --new --filter-tcp=443", "only list flags are supported in a template"},
		{lib + "--filter-tcp=443 --template=t", "--template must be the first flag"},
		{lib + "--template=t --hostlist=a", "no profiles"},
		{lib + "--filter-tcp=443 --new --new --filter-tcp=80", "group 2 is empty"},
	} {
		_, err := parseArgs2(strings.Fields(tc.args), nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestLowerProfileErrors(t *testing.T) {
	blobs := map[string]string{"g": "cat:fakes/g.bin"}
	for _, tc := range []struct{ args, want string }{
		{"--filter-tcp=443", "no --lua-desync calls"},
		{"--filter-tcp=443 --lua-desync=fake:blob=g --payload=all", "after the last --lua-desync call"},
		{"--filter-tcp=443 --lua-desync=fake:blob=g --out-range=-n2 --lua-desync=fake:blob=g", "a range changed before the first --payload"},
		{"--filter-tcp=443 --filter-tcp=80 --lua-desync=fake:blob=g", "--filter-tcp is two times"},
		{"--filter-tcp=443 --dpi-desync=fake", "unknown flag --dpi-desync"},
		{"--lua-desync=luaexec:code=x", "unknown Lua function luaexec"},
		{"--lua-desync=fake:blob=g:badarg=1", "unknown arg badarg"},
		{"--lua-desync=fake:blob=x", "unknown blob x"},
		{"--lua-desync=fake:blob=g:repeats=a", `"a" is not a number`},
		{"--lua-desync=fake:blob=g:repeats", "repeats has no value"},
		{"--lua-desync=fake:blob=g:optional=1", "optional is a flag"},
		{"--lua-desync=fake:blob=g:repeats=1:repeats=2", "arg repeats is two times"},
		{"--lua-desync=fake:blob=live", "unknown blob live"},
	} {
		_, _, err := lowerProfile(fields(tc.args), blobs)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.args, err, tc.want)
		}
	}

	// A clone blob is known only after its tls_client_hello_clone call.
	_, b, err := lowerProfile(fields("--payload=tls_client_hello --lua-desync=tls_client_hello_clone:blob=live:sni_del --lua-desync=fake:blob=live"), blobs)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustJSON(b[0].Calls[1]); got != `{"fn":"fake","args":{"blob":"clone:live"}}` {
		t.Errorf("clone call: %s", got)
	}
}

// fields gives the args of a text with no quotes.
func fields(s string) []arg {
	var out []arg
	for _, w := range strings.Fields(s) {
		f, v, ok := strings.Cut(w, "=")
		out = append(out, arg{Flag: f, Value: v, HasValue: ok})
	}
	return out
}

func TestDiffArgv2(t *testing.T) {
	parse := func(s string) *z2Lowered {
		a, err := parseArgs2(strings.Fields(s), nil)
		if err != nil {
			t.Fatal(err)
		}
		l, err := lower(a)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	const head = "--wf-tcp-out=80,443 --lua-init=@lua/zapret-lib.lua --blob=a:0x00 --blob=b:0x00 "
	ours := parse(head + "--filter-tcp=443 --payload=tls_client_hello --lua-desync=fake:blob=a:repeats=2 --lua-desync=multisplit")
	same := parse(head + "--filter-tcp=443 --payload=tls_client_hello --lua-desync=fake:repeats=2:blob=b --payload=tls_client_hello --lua-desync=multisplit")
	if d := diffArgv2(ours, same); len(d) > 0 {
		t.Errorf("got differences: %v", d)
	}
	other := parse("--wf-tcp-out=443 --lua-init=@lua/zapret-lib.lua --blob=a:0x00 " +
		"--filter-tcp=443 --payload=tls_client_hello --lua-desync=fake:blob=a:repeats=2 --payload=all --lua-desync=multisplit")
	want := []string{
		"--wf-tcp-out: only ours: 80; only Flowseal: -",
		`profile 1: call 2: ours payload=tls_client_hello out-range=- in-range=- multisplit null; Flowseal payload=all out-range=- in-range=- multisplit null`,
	}
	if got := diffArgv2(ours, other); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
