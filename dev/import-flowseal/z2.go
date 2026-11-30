package main

// The import of the zapret2 .bat files (origin flowseal-z2). A .bat file
// starts winws2.exe. Its argv has the globals, the templates and the
// profiles. A profile has the filters and the payload blocks with the
// --lua-desync= calls. The importer maps each profile to a rule of the lua
// dialect.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/NONERUN/zapman/dev/internal/jsonfmt"
	"github.com/NONERUN/zapman/dev/internal/upstream"
	"github.com/NONERUN/zapman/internal/spec"
)

// The Lua files of zapret2 in the bin folder of the product. The build
// loads them for each lua strategy.
var stockLua = []string{"zapret-lib.lua", "zapret-antidpi.lua"}

// blobsLua is the Lua file of Flowseal that loads the fakes of bin\ as Lua
// variables. The importer reads its table and maps each name to a blob ref.
// The product does not use the file: the build writes a --blob= item for
// each ref.
const blobsLua = "blobs.lua"

// batPrefixes2 are the path prefixes of the zapret2 .bat files.
var batPrefixes2 = append([]prefix{{dp0 + `lua\`, "lua/"}}, batPrefixes...)

// rtPrefixes2 are the path prefixes of the winws2 round trip build. The Lua
// files of bin and of the catalog give lua/; the other paths are as in
// rtPrefixes.
var rtPrefixes2 = append([]prefix{
	{rtPaths.Catalog + `\` + spec.LuaFileDir + `\`, "lua/"},
	{rtPaths.Bin + `\lua\`, "lua/"},
}, rtPrefixes...)

// z2Argv is a winws2 command line.
type z2Argv struct {
	WFTCP, WFUDP []string
	// LuaFiles are the --lua-init=@ files in order, for example
	// lua/zapret-lib.lua.
	LuaFiles []string
	// Blobs maps a blob name of the argv to its blob ref.
	Blobs map[string]string
	// Globals are the global flags; nil when the argv has none.
	Globals  *spec.LuaGlobals
	Profiles []z2Profile
	// Notes are the changes of the importer that keep the same effect, for
	// example a list that is two times in a profile.
	Notes []string
}

// z2Profile is one profile: the args with the templates expanded.
type z2Profile struct {
	Name string // --name; empty when the profile has none
	Args []arg
}

// The Lua code of --lua-init that makes a blob of N bytes with the same
// value (zero256 of Flowseal).
var reLuaRep = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=string\.rep\(string\.char\(([0-9]{1,3})\),([0-9]{1,5})\)$`)

// z2ListFlags are the list flags of a profile. A value that is two times in
// a profile has no effect the second time.
var z2ListFlags = map[string]bool{"--hostlist": true, "--ipset": true, "--hostlist-exclude": true, "--ipset-exclude": true}

// z2FilterFlags are the filter flags of a profile that go to the target.
var z2FilterFlags = map[string]bool{
	"--filter-l3": true, "--filter-tcp": true, "--filter-udp": true, "--filter-l7": true,
	"--hostlist": true, "--ipset": true, "--hostlist-exclude": true, "--ipset-exclude": true,
	"--hostlist-domains": true, "--hostlist-exclude-domains": true,
}

// parseArgs2 makes the argv of the winws2 words. The words have no quotes.
// The globals must be before the first profile flag. A group that starts
// with --template=N is a template: it is not a profile, and --import=N puts
// its args into the profile. --name is not in the args. A list that is two
// times in a profile is there one time, with a note.
func parseArgs2(words []string, prefixes []prefix) (*z2Argv, error) {
	a := &z2Argv{Blobs: map[string]string{}}
	var groups [][]arg
	var group []arg
	seen := map[string]bool{}
	for _, w := range words {
		if w == "--new" {
			if len(group) == 0 {
				return nil, fmt.Errorf("group %d is empty", len(groups)+1)
			}
			groups = append(groups, group)
			group = nil
			continue
		}
		if !strings.HasPrefix(w, "--") {
			return nil, fmt.Errorf("%q is not a flag", w)
		}
		x := arg{Flag: w}
		if f, v, ok := strings.Cut(w, "="); ok {
			x = arg{Flag: f, Value: v, HasValue: true}
		}
		global, err := a.global(x, prefixes, seen)
		if err != nil {
			return nil, err
		}
		if global {
			if len(groups) > 0 || len(group) > 0 {
				return nil, fmt.Errorf("%s is after a profile flag", x.Flag)
			}
			continue
		}
		if z2ListFlags[x.Flag] {
			x.Value = normPath(x.Value, prefixes)
		}
		group = append(group, x)
	}
	if len(group) == 0 {
		return nil, fmt.Errorf("group %d is empty", len(groups)+1)
	}
	groups = append(groups, group)
	if len(a.LuaFiles) == 0 {
		return nil, errors.New("no --lua-init files")
	}

	templates := map[string][]arg{}
	for _, g := range groups {
		if g[0].Flag == "--template" {
			name := g[0].Value
			if name == "" {
				return nil, errors.New("--template has no name")
			}
			if _, ok := templates[name]; ok {
				return nil, fmt.Errorf("template %s is two times", name)
			}
			args, _, err := expand2(g[1:], templates)
			if err != nil {
				return nil, fmt.Errorf("template %s: %w", name, err)
			}
			for _, x := range args {
				if !z2ListFlags[x.Flag] {
					return nil, fmt.Errorf("template %s: %s: only list flags are supported in a template", name, x.Flag)
				}
			}
			templates[name] = args
			continue
		}
		args, name, err := expand2(g, templates)
		if err != nil {
			return nil, fmt.Errorf("profile %d: %w", len(a.Profiles)+1, err)
		}
		args, dups := dedupLists(args)
		for _, d := range dups {
			a.Notes = append(a.Notes, fmt.Sprintf("profile %d (%s): %s is two times; the strategy has it one time", len(a.Profiles)+1, name, d))
		}
		a.Profiles = append(a.Profiles, z2Profile{Name: name, Args: args})
	}
	if len(a.Profiles) == 0 {
		return nil, errors.New("no profiles")
	}
	return a, nil
}

// global puts a global flag into the argv. It tells if x is a global flag.
func (a *z2Argv) global(x arg, prefixes []prefix, seen map[string]bool) (bool, error) {
	v := x.Value
	switch x.Flag {
	case "--debug":
		if v != "0" {
			return true, errors.New("--debug: only 0 is supported")
		}
	case "--wf-tcp-out", "--wf-udp-out":
		if seen[x.Flag] {
			return true, fmt.Errorf("%s is two times", x.Flag)
		}
		seen[x.Flag] = true
		if x.Flag == "--wf-tcp-out" {
			a.WFTCP = strings.Split(v, ",")
		} else {
			a.WFUDP = strings.Split(v, ",")
		}
	case "--lua-init":
		if file, ok := strings.CutPrefix(v, "@"); ok {
			p := normPath(file, prefixes)
			name, ok := strings.CutPrefix(p, "lua/")
			if !ok || name == "" || strings.Contains(name, "/") {
				return true, fmt.Errorf("--lua-init: %s is not in the lua folder", file)
			}
			if slices.Contains(a.LuaFiles, p) {
				return true, fmt.Errorf("--lua-init: %s is two times", p)
			}
			a.LuaFiles = append(a.LuaFiles, p)
			return true, nil
		}
		m := reLuaRep.FindStringSubmatch(v)
		if m == nil {
			return true, fmt.Errorf("--lua-init: only a file or the code NAME=string.rep(string.char(B),N) is supported: %s", v)
		}
		b, _ := strconv.Atoi(m[2])
		n, _ := strconv.Atoi(m[3])
		if b > 255 || n < 1 {
			return true, fmt.Errorf("--lua-init: byte %d or count %d is not supported", b, n)
		}
		return true, a.addBlob(m[1], "0x"+strings.Repeat(fmt.Sprintf("%02x", b), n))
	case "--blob":
		name, val, ok := strings.Cut(v, ":")
		if !ok || name == "" {
			return true, fmt.Errorf("--blob: %q is not name:value", v)
		}
		if file, ok := strings.CutPrefix(val, "@"); ok {
			// The mapper gives the ref later (see resolveBlobs).
			return true, a.addBlob(name, "@"+normPath(file, prefixes))
		}
		if !strings.HasPrefix(val, "0x") {
			return true, fmt.Errorf("--blob %s: only 0x<hex> or @file is supported", name)
		}
		return true, a.addBlob(name, strings.ToLower(val))
	case "--wf-tcp-empty":
		if v != "1" {
			return true, errors.New("--wf-tcp-empty: only 1 is supported")
		}
		a.globals().WfTCPEmpty = true
	case "--ipcache-hostname":
		if v != "1" {
			return true, errors.New("--ipcache-hostname: only 1 is supported")
		}
		a.globals().IpcacheHostname = true
	case "--ipcache-lifetime":
		n, err := strconv.Atoi(v)
		if err != nil {
			return true, fmt.Errorf("--ipcache-lifetime: %q is not a number", v)
		}
		a.globals().IpcacheLifetime = &n
	default:
		return false, nil
	}
	return true, nil
}

func (a *z2Argv) globals() *spec.LuaGlobals {
	if a.Globals == nil {
		a.Globals = &spec.LuaGlobals{}
	}
	return a.Globals
}

func (a *z2Argv) addBlob(name, value string) error {
	if _, ok := a.Blobs[name]; ok {
		return fmt.Errorf("blob %s is two times", name)
	}
	a.Blobs[name] = value
	return nil
}

// resolveBlobs changes the @file values of Blobs to blob refs (see
// mapper.fileRef).
func (a *z2Argv) resolveBlobs(m *mapper) error {
	for _, name := range sortedKeys(a.Blobs) {
		file, ok := strings.CutPrefix(a.Blobs[name], "@")
		if !ok {
			continue
		}
		ref, err := m.fileRef(file)
		if err != nil {
			return fmt.Errorf("blob %s: %w", name, err)
		}
		a.Blobs[name] = ref
	}
	return nil
}

// expand2 gives the args of a group with the --import=N args of the
// templates in their place, and the --name of the group.
func expand2(g []arg, templates map[string][]arg) ([]arg, string, error) {
	var out []arg
	name := ""
	for _, x := range g {
		switch x.Flag {
		case "--template":
			return nil, "", errors.New("--template must be the first flag of a group")
		case "--import":
			t, ok := templates[x.Value]
			if !ok {
				return nil, "", fmt.Errorf("--import: no template %s before it", x.Value)
			}
			out = append(out, t...)
		case "--name":
			if name != "" {
				return nil, "", errors.New("--name is two times")
			}
			name = x.Value
		default:
			out = append(out, x)
		}
	}
	return out, name, nil
}

// dedupLists removes a list arg that is in the args before it (with no
// case). It gives the args and the removed args as text.
func dedupLists(args []arg) ([]arg, []string) {
	var out []arg
	var dups []string
	seen := map[string]bool{}
	for _, x := range args {
		if z2ListFlags[x.Flag] {
			k := strings.ToLower(x.String())
			if seen[k] {
				dups = append(dups, x.String())
				continue
			}
			seen[k] = true
		}
		out = append(out, x)
	}
	return out, dups
}

// z2ArgKind is the type of a Lua arg for the importer.
type z2ArgKind int

const (
	z2String   z2ArgKind = iota + 1 // a string
	z2Int                           // an integer
	z2Flag                          // true: the item has no value
	z2List                          // a list of strings
	z2Blob                          // a blob name of the argv: it gives a blob ref
	z2CloneOut                      // the name of the blob that tls_client_hello_clone makes
)

// z2Fns are the functions of the stock zapret2 Lua files (and of the
// catalog Lua files) that the importer knows. internal/spec checks the args
// of each function again.
var z2Fns = map[string]bool{
	"fake": true, "multisplit": true, "multidisorder": true, "fakedsplit": true, "hostfakesplit": true,
	"syndata": true, "send": true, "tls_client_hello_clone": true, "udplen": true, "quic_upgrade": true,
	"wssize": true, "wssize_compensate": true,
}

// z2Args are the types of the Lua args.
var z2Args = map[string]z2ArgKind{
	"repeats": z2Int, "ip_ttl": z2Int, "ip6_ttl": z2Int, "tcp_seq": z2Int, "tcp_ack": z2Int, "tcp_ts": z2Int,
	"seqovl": z2Int, "min": z2Int, "max": z2Int, "increment": z2Int, "wsize": z2Int, "scale": z2Int,
	"tcp_ts_up": z2Flag, "tcp_md5": z2Flag, "optional": z2Flag, "sni_del": z2Flag,
	"payload": z2List,
	"blob":    z2Blob, "pattern": z2Blob, "seqovl_pattern": z2Blob,
	"pos": z2String, "ip_id": z2String, "dir": z2String, "host": z2String, "tls_mod": z2String,
	"sni_first": z2String, "sni_last": z2String,
}

// lowerProfile gives the filter args and the payload blocks of a profile.
// blobs maps the blob names of the argv to blob refs.
func lowerProfile(args []arg, blobs map[string]string) ([]arg, []spec.LuaBlock, error) {
	type state struct{ payload, out, in string }
	var filters []arg
	var blocks []spec.LuaBlock
	var cur, last state
	pending := false // a filter changed after the last call
	clones := map[string]bool{}
	seen := map[string]bool{}
	for _, x := range args {
		if !x.HasValue {
			return nil, nil, fmt.Errorf("%s has no value", x.Flag)
		}
		switch x.Flag {
		case "--payload":
			cur.payload, pending = x.Value, true
			continue
		case "--out-range":
			cur.out, pending = x.Value, true
			continue
		case "--in-range":
			cur.in, pending = x.Value, true
			continue
		case "--lua-desync":
			c, err := parseCall(x.Value, blobs, clones)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", x, err)
			}
			if len(blocks) == 0 || cur != last {
				b := spec.LuaBlock{}
				if cur.payload != "" {
					b.Payload = strings.Split(cur.payload, ",")
				} else if len(blocks) > 0 {
					return nil, nil, fmt.Errorf("%s: a range changed before the first --payload: the strategy cannot hold it", x)
				}
				if cur.out != last.out {
					b.OutRange = cur.out
				}
				if cur.in != last.in {
					b.InRange = cur.in
				}
				blocks = append(blocks, b)
				last = cur
			}
			blocks[len(blocks)-1].Calls = append(blocks[len(blocks)-1].Calls, c)
			pending = false
			continue
		}
		if !z2FilterFlags[x.Flag] {
			return nil, nil, fmt.Errorf("unknown flag %s", x.Flag)
		}
		if !z2ListFlags[x.Flag] {
			if seen[x.Flag] {
				return nil, nil, fmt.Errorf("%s is two times", x.Flag)
			}
			seen[x.Flag] = true
		}
		filters = append(filters, x)
	}
	if len(blocks) == 0 {
		return nil, nil, errors.New("no --lua-desync calls")
	}
	if pending {
		return nil, nil, errors.New("a --payload or a range is after the last --lua-desync call")
	}
	return filters, blocks, nil
}

// parseCall gives the call of a --lua-desync= value: fn:name=value:flag.
// clones are the clone blobs of the profile before the call.
func parseCall(v string, blobs map[string]string, clones map[string]bool) (spec.LuaCall, error) {
	items := strings.Split(v, ":")
	c := spec.LuaCall{Fn: items[0]}
	if !z2Fns[c.Fn] {
		return c, fmt.Errorf("unknown Lua function %s", c.Fn)
	}
	raw := map[string]any{}
	clone := ""
	for _, it := range items[1:] {
		name, val, hasVal := strings.Cut(it, "=")
		kind, ok := z2Args[name]
		if !ok {
			return c, fmt.Errorf("%s: unknown arg %s", c.Fn, name)
		}
		if c.Fn == "tls_client_hello_clone" && name == "blob" {
			kind = z2CloneOut
		}
		if _, ok := raw[name]; ok {
			return c, fmt.Errorf("%s: arg %s is two times", c.Fn, name)
		}
		if (kind == z2Flag) == hasVal {
			if kind == z2Flag {
				return c, fmt.Errorf("%s: %s is a flag: it has no value", c.Fn, name)
			}
			return c, fmt.Errorf("%s: %s has no value", c.Fn, name)
		}
		switch kind {
		case z2Flag:
			raw[name] = true
		case z2Int:
			n, err := strconv.Atoi(val)
			if err != nil {
				return c, fmt.Errorf("%s: %s: %q is not a number", c.Fn, name, val)
			}
			raw[name] = n
		case z2List:
			raw[name] = strings.Split(val, ",")
		case z2Blob:
			ref, err := blobRef(val, blobs, clones)
			if err != nil {
				return c, fmt.Errorf("%s: %s: %w", c.Fn, name, err)
			}
			raw[name] = ref
		case z2CloneOut:
			raw[name], clone = val, val
		default:
			raw[name] = val
		}
	}
	if len(raw) > 0 {
		b, err := json.Marshal(raw)
		if err != nil {
			return c, err
		}
		if err := json.Unmarshal(b, &c.Args); err != nil {
			return c, err
		}
	}
	if clone != "" {
		clones[clone] = true
	}
	return c, nil
}

// blobRef gives the blob ref of a blob name of the argv: a clone of the
// profile, a blob of blobs, or a builtin blob of winws2.
func blobRef(name string, blobs map[string]string, clones map[string]bool) (string, error) {
	if clones[name] {
		return spec.PrefixClone + name, nil
	}
	if ref, ok := blobs[name]; ok {
		return ref, nil
	}
	switch name {
	case "fake_default_tls", "fake_default_http", "fake_default_quic":
		return spec.PrefixBuiltin + name, nil
	}
	return "", fmt.Errorf("unknown blob %s", name)
}

// callTexts gives one text per call of the blocks: the payload and the
// ranges that apply to the call, the function and the args. Two profiles
// with the same texts have the same effect.
func callTexts(blocks []spec.LuaBlock) []string {
	payload, out, in := "-", "-", "-"
	var texts []string
	for _, b := range blocks {
		if len(b.Payload) > 0 {
			payload = strings.Join(b.Payload, ",")
		}
		if b.OutRange != "" {
			out = b.OutRange
		}
		if b.InRange != "" {
			in = b.InRange
		}
		for _, c := range b.Calls {
			texts = append(texts, fmt.Sprintf("payload=%s out-range=%s in-range=%s %s %s", payload, out, in, c.Fn, mustJSON(c.Args)))
		}
	}
	return texts
}

// z2Lowered is a z2Argv with the profiles as filters and payload blocks.
type z2Lowered struct {
	*z2Argv
	Filters [][]arg
	Blocks  [][]spec.LuaBlock
}

// lower gives the filters and blocks of all profiles.
func lower(a *z2Argv) (*z2Lowered, error) {
	l := &z2Lowered{z2Argv: a}
	for i, p := range a.Profiles {
		f, b, err := lowerProfile(p.Args, a.Blobs)
		if err != nil {
			return nil, fmt.Errorf("profile %d (%s): %w", i+1, p.Name, err)
		}
		l.Filters = append(l.Filters, f)
		l.Blocks = append(l.Blocks, b)
	}
	return l, nil
}

// diffArgv2 compares our winws2 argv and the Flowseal argv. It gives one
// line per difference.
func diffArgv2(ours, theirs *z2Lowered) []string {
	var out []string
	for _, wf := range []struct {
		name string
		a, b []string
	}{{"--wf-tcp-out", ours.WFTCP, theirs.WFTCP}, {"--wf-udp-out", ours.WFUDP, theirs.WFUDP}} {
		onlyA, onlyB := setDiff(wf.a, wf.b), setDiff(wf.b, wf.a)
		if len(onlyA) > 0 || len(onlyB) > 0 {
			out = append(out, fmt.Sprintf("%s: only ours: %s; only Flowseal: %s", wf.name, listText(onlyA), listText(onlyB)))
		}
	}
	if a, b := strings.Join(ours.LuaFiles, " "), strings.Join(theirs.LuaFiles, " "); a != b {
		out = append(out, fmt.Sprintf("--lua-init: ours %s; Flowseal %s", a, b))
	}
	if a, b := mustJSON(ours.Globals), mustJSON(theirs.Globals); a != b {
		out = append(out, fmt.Sprintf("globals: ours %s; Flowseal %s", a, b))
	}
	if len(ours.Profiles) != len(theirs.Profiles) {
		out = append(out, fmt.Sprintf("profiles: ours %d, Flowseal %d", len(ours.Profiles), len(theirs.Profiles)))
	}
	for i := 0; i < len(ours.Profiles) && i < len(theirs.Profiles); i++ {
		for _, d := range diffGroup(ours.Filters[i], theirs.Filters[i]) {
			out = append(out, fmt.Sprintf("profile %d: %s", i+1, d))
		}
		a, b := callTexts(ours.Blocks[i]), callTexts(theirs.Blocks[i])
		for j := range max(len(a), len(b)) {
			switch {
			case j >= len(a):
				out = append(out, fmt.Sprintf("profile %d: call %d: only Flowseal: %s", i+1, j+1, b[j]))
			case j >= len(b):
				out = append(out, fmt.Sprintf("profile %d: call %d: only ours: %s", i+1, j+1, a[j]))
			case a[j] != b[j]:
				out = append(out, fmt.Sprintf("profile %d: call %d: ours %s; Flowseal %s", i+1, j+1, a[j], b[j]))
			}
		}
	}
	return out
}

// z2Run is the state of one z2 import run: the upstream files that the
// importer reads one time.
type z2Run struct {
	repo upstream.Repo
	cat  *spec.Catalog
	m    *mapper
	// luaBlobs maps the names of blobs.lua to blob refs; nil before the
	// first read.
	luaBlobs map[string]string
	luaErr   error
	// fakeSHA maps the SHA256 of each catalog fake to its file name.
	fakeSHA map[string]string
	// Notes are the notes of the run, for example an active fake with
	// another default upstream.
	Notes []string
	// luaOK are the catalog Lua files that are checked.
	luaOK map[string]bool
}

func newZ2Run(repo upstream.Repo, cat *spec.Catalog, m *mapper) *z2Run {
	return &z2Run{repo: repo, cat: cat, m: m, luaOK: map[string]bool{}}
}

// reBlobsItem is an item NAME = "file", of the blobs table of blobs.lua.
var reBlobsItem = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*"([^"\\]+)"\s*,?\s*$`)

// readBlobsLua reads the blobs table of lua/blobs.lua and gives the blob
// ref of each name. The file of a cat: ref must have the same bytes as the
// file of bin\ upstream. For an active: ref the default of catalog.json can
// have other bytes: then a note tells it.
func (z *z2Run) readBlobsLua() (map[string]string, error) {
	if z.luaBlobs != nil || z.luaErr != nil {
		return z.luaBlobs, z.luaErr
	}
	z.luaBlobs, z.luaErr = z.loadBlobsLua()
	return z.luaBlobs, z.luaErr
}

func (z *z2Run) loadBlobsLua() (map[string]string, error) {
	data, err := z.repo.Show("lua/" + blobsLua)
	if err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	_, body, ok := strings.Cut(text, "local blobs = {\n")
	if !ok {
		return nil, fmt.Errorf("lua/%s: no table local blobs = {", blobsLua)
	}
	body, _, ok = strings.Cut(body, "\n}")
	if !ok {
		return nil, fmt.Errorf("lua/%s: the blobs table has no end", blobsLua)
	}
	out := map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		it := reBlobsItem.FindStringSubmatch(line)
		if it == nil {
			return nil, fmt.Errorf("lua/%s: the line %q is not NAME = \"file\",", blobsLua, line)
		}
		name, file := it[1], it[2]
		if _, ok := out[name]; ok {
			return nil, fmt.Errorf("lua/%s: %s is two times", blobsLua, name)
		}
		ref, err := z.m.fileRef("bin/" + file)
		if err != nil {
			return nil, fmt.Errorf("lua/%s: %s: %w", blobsLua, name, err)
		}
		if err := z.checkFake(name, file, ref); err != nil {
			return nil, fmt.Errorf("lua/%s: %s: %w", blobsLua, name, err)
		}
		out[name] = ref
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("lua/%s: the blobs table is empty", blobsLua)
	}
	return out, nil
}

// checkFake compares the upstream file bin/<file> with the file of the ref.
func (z *z2Run) checkFake(name, file, ref string) error {
	up, err := z.repo.Show("bin/" + file)
	if err != nil {
		return err
	}
	local := ref
	if n, ok := strings.CutPrefix(ref, spec.PrefixActive); ok {
		local = z.cat.Active[n]
	}
	rel, ok := strings.CutPrefix(local, spec.PrefixCat)
	if !ok {
		return fmt.Errorf("%s is not a cat: file", local)
	}
	ours, err := os.ReadFile(filepath.Join(z.cat.Dir, filepath.FromSlash(rel)))
	if err != nil {
		return err
	}
	if bytes.Equal(up, ours) {
		return nil
	}
	if local == ref {
		return fmt.Errorf("upstream bin/%s is not the same as %s", file, rel)
	}
	same, err := z.sameFake(up)
	if err != nil {
		return err
	}
	z.Notes = append(z.Notes, fmt.Sprintf("%s (%s): upstream bin/%s is %s; the default of %s in %s is %s",
		name, ref, file, same, ref, spec.CatalogFile, rel))
	return nil
}

// sameFake gives the catalog fake with the bytes of data, or a text that
// tells that the catalog has no such file.
func (z *z2Run) sameFake(data []byte) (string, error) {
	if z.fakeSHA == nil {
		z.fakeSHA = map[string]string{}
		dir := filepath.Join(z.cat.Dir, spec.FakesDir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", err
		}
		for _, e := range entries {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return "", err
			}
			z.fakeSHA[sha(b)] = spec.FakesDir + "/" + e.Name()
		}
	}
	if n, ok := z.fakeSHA[sha(data)]; ok {
		return "the same as " + n, nil
	}
	return "not a file of " + spec.FakesDir, nil
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// checkLua checks the Lua files of the .bat argv. The stock files and
// blobs.lua need no check. A catalog Lua file must have a pin in
// catalog.json, and the upstream file (with LF line ends) must have the
// SHA256 of the pin.
func (z *z2Run) checkLua(files []string) error {
	for _, f := range files {
		name := strings.TrimPrefix(f, "lua/")
		if name == blobsLua || slices.Contains(stockLua, name) || z.luaOK[name] {
			continue
		}
		pin, ok := z.cat.Lua[name]
		if !ok {
			return fmt.Errorf("Lua file %s has no pin in %s lua", f, spec.CatalogFile)
		}
		data, err := z.repo.Show(f)
		if err != nil {
			return err
		}
		if got := sha(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))); got != pin {
			return fmt.Errorf("upstream %s has the SHA256 %s, not the pin %s of %s", f, got, pin, spec.CatalogFile)
		}
		z.luaOK[name] = true
	}
	return nil
}

// theirs gives the lowered argv of a zapret2 .bat file. The names of
// blobs.lua become blobs of the argv, and blobs.lua is not in LuaFiles.
func (z *z2Run) theirs(data []byte) (*z2Lowered, error) {
	words, err := batWords(data, exeWinws2)
	if err != nil {
		return nil, err
	}
	a, err := parseArgs2(words, batPrefixes2)
	if err != nil {
		return nil, err
	}
	if err := z.checkLua(a.LuaFiles); err != nil {
		return nil, err
	}
	if i := slices.Index(a.LuaFiles, "lua/"+blobsLua); i >= 0 {
		a.LuaFiles = slices.Delete(a.LuaFiles, i, i+1)
		lb, err := z.readBlobsLua()
		if err != nil {
			return nil, err
		}
		for _, name := range sortedKeys(lb) {
			if _, ok := a.Blobs[name]; ok {
				return nil, fmt.Errorf("blob %s is in the argv and in %s", name, blobsLua)
			}
			a.Blobs[name] = lb[name]
		}
	}
	if err := a.resolveBlobs(z.m); err != nil {
		return nil, err
	}
	return lower(a)
}

// buildArgv2 builds the winws2 argv of the lua strategy with no games. The
// active fakes use the user files, as in buildArgv.
func buildArgv2(cat *spec.Catalog, m *mapper, st *spec.Strategy) (*z2Lowered, error) {
	p := rtPaths
	p.ActiveFiles = map[string]bool{}
	for n := range cat.Active {
		p.ActiveFiles[n] = true
	}
	lines, err := spec.Build(st, nil, spec.Winws2, p, rtGameFilter)
	if err != nil {
		return nil, err
	}
	var words []string
	for _, l := range lines {
		for _, w := range splitWords(l) {
			words = append(words, strings.ReplaceAll(w, `"`, ""))
		}
	}
	a, err := parseArgs2(words, rtPrefixes2)
	if err == nil {
		err = a.resolveBlobs(m)
	}
	if err != nil {
		return nil, errors.New("argv of the build: " + err.Error())
	}
	l, err := lower(a)
	if err != nil {
		return nil, errors.New("argv of the build: " + err.Error())
	}
	return l, nil
}

// luaTarget gives the target of the filter args of a profile.
func (m *mapper) luaTarget(filters []arg) (spec.Ref[spec.Target], error) {
	var t spec.Target
	var a spec.Action
	var f spec.Fakes
	var lists [4][]string
	for _, x := range filters {
		if err := m.apply(x, &t, &a, &f, &lists); err != nil {
			return spec.Ref[spec.Target]{}, fmt.Errorf("%s: %w", x, err)
		}
	}
	var ok bool
	if t.Lists, ok = decompose([2][]string{lists[0], lists[1]}, m.include); !ok {
		return spec.Ref[spec.Target]{}, fmt.Errorf("no bundles of %s give --hostlist %s and --ipset %s", spec.ListsFile, listText(lists[0]), listText(lists[1]))
	}
	if t.Exclude, ok = decompose([2][]string{lists[2], lists[3]}, m.exclude); !ok {
		return spec.Ref[spec.Target]{}, fmt.Errorf("no bundles of %s give --hostlist-exclude %s and --ipset-exclude %s", spec.ListsFile, listText(lists[2]), listText(lists[3]))
	}
	return m.targetRef(t), nil
}

// importBat2 imports one zapret2 .bat file (see importBat).
func importBat2(z *z2Run, have map[string]bool, name string, o options) result {
	const origin = spec.OriginFlowsealZ2
	cat, m := z.cat, z.m
	r := result{Name: name}
	fail := func(err error) result {
		r.Status, r.Err = statusError, err
		return r
	}
	data, err := z.repo.Show(name + ".bat")
	if err != nil {
		return fail(err)
	}
	want, err := z.theirs(data)
	if err != nil {
		return fail(err)
	}
	r.Notes = want.Notes
	rules := make([]spec.Rule, 0, len(want.Profiles))
	for i := range want.Profiles {
		t, err := m.luaTarget(want.Filters[i])
		if err != nil {
			return fail(fmt.Errorf("profile %d (%s): %w", i+1, want.Profiles[i].Name, err))
		}
		rules = append(rules, spec.Rule{Target: t, Lua: want.Blocks[i]})
	}

	sf := spec.StrategyFile{Schema: "../schema/strategy.json", Spec: spec.Version, Rev: 1,
		Dialect: spec.DialectLua, Globals: want.Globals, Rules: rules}
	var old *spec.Strategy
	if have[name] {
		old, err = cat.Strategy(spec.StrategyKey(origin, name))
	}
	switch {
	case err != nil:
		return fail(err)
	case old == nil:
		r.Status = statusNew
	default:
		sf.About = old.About
		ours, err := buildArgv2(cat, m, old)
		if err != nil {
			return fail(fmt.Errorf("build of %s/%s.json: %w", origin, name, err))
		}
		r.Diff = diffArgv2(ours, want)
		r.Status = statusChanged
		if len(r.Diff) == 0 {
			r.Status = statusSame
		}
	}

	// The round trip: the new file must give the .bat argv.
	sf.Upstream = "0"
	if r.Status != statusSame {
		tag, _, err := z.repo.Tag(name)
		if err != nil {
			return fail(fmt.Errorf("upstream tag: %w", err))
		}
		sf.Upstream, r.Tag = tag, tag
	}
	text, err := jsonfmt.Marshal(sf)
	if err != nil {
		return fail(err)
	}
	file := jsonfmt.Pretty(string(text))
	st, err := cat.ParseStrategy(name, origin, file)
	if err != nil {
		return fail(fmt.Errorf("new file: %w", err))
	}
	ours, err := buildArgv2(cat, m, st)
	if err != nil {
		return fail(fmt.Errorf("build of the new file: %w", err))
	}
	if d := diffArgv2(ours, want); len(d) > 0 {
		return fail(fmt.Errorf("round trip: the new file does not give the .bat argv:\n\t%s", strings.Join(d, "\n\t")))
	}

	if o.Write && r.Status != statusSame {
		dir := filepath.Join(o.Dir, string(origin))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fail(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".json"), file, 0o644); err != nil {
			return fail(err)
		}
		r.Written = true
	}
	return r
}
