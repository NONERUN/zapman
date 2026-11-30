package spec

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The lua dialect: payload blocks with --lua-desync= calls for winws2. Each
// function and each arg is in a closed table (luaFns). An arg has a type,
// thus no free text goes into the argv.

// luaArgKind is the type of a Lua arg.
type luaArgKind int

// The types of the Lua args.
const (
	// argInt is an integer from min to max.
	argInt luaArgKind = iota + 1
	// argFlag is true: the argv has the name with no value.
	argFlag
	// argEnum is a string of enum.
	argEnum
	// argPayloads is a list of names of luaPayloads.
	argPayloads
	// argPos is a list of split positions (splitPosPattern).
	argPos
	// argBlob is a blob ref (see luaBlobRef).
	argBlob
	// argPattern is a blob ref that is not clone:.
	argPattern
	// argCloneOut is the name of the blob that tls_client_hello_clone makes.
	argCloneOut
	// argDomain is a domain name (domainPattern).
	argDomain
	// argTLSMod is a list of tls mods (tlsModPattern).
	argTLSMod
)

// luaArgSpec is the type of one Lua arg.
type luaArgSpec struct {
	kind     luaArgKind
	min, max int
	enum     []string
}

// luaFnSpec is one function of luaFns.
type luaFnSpec struct {
	args     map[string]luaArgSpec
	required []string
	// luaFile is the Lua file of the catalog (lua/<name>) that has the
	// function. Empty is a function of the stock Lua files in bin.
	luaFile string
}

// The int32 range of the tcp_seq, tcp_ack and tcp_ts args.
const (
	minInt32 = -1 << 31
	maxInt32 = 1<<31 - 1
)

// luaFilterArgs are the Lua args that select the packets of a call.
var luaFilterArgs = map[string]luaArgSpec{
	"payload": {kind: argPayloads},
	"dir":     {kind: argEnum, enum: []string{"any", "in", "out"}},
}

// luaSendArgs are the Lua args of the functions that send packets.
var luaSendArgs = withArgs(luaFilterArgs, map[string]luaArgSpec{
	"repeats":   {kind: argInt, min: 1, max: 100},
	"ip_id":     {kind: argEnum, enum: []string{"none", "rnd", "seq", "zero"}},
	"ip_ttl":    {kind: argInt, min: 1, max: 255},
	"ip6_ttl":   {kind: argInt, min: 1, max: 255},
	"tcp_seq":   {kind: argInt, min: minInt32, max: maxInt32},
	"tcp_ack":   {kind: argInt, min: minInt32, max: maxInt32},
	"tcp_ts":    {kind: argInt, min: minInt32, max: maxInt32},
	"tcp_ts_up": {kind: argFlag},
	"tcp_md5":   {kind: argFlag},
})

// luaSplitArgs are the Lua args of multisplit and multidisorder.
var luaSplitArgs = map[string]luaArgSpec{
	"pos":            {kind: argPos},
	"seqovl":         {kind: argInt, min: 0, max: 65535},
	"seqovl_pattern": {kind: argPattern},
}

// luaFns are the functions that a --lua-desync= call can have. The first
// six are the attacks of the desync dialect (v01Attacks).
var luaFns = map[string]luaFnSpec{
	"fake": {
		args: withArgs(luaSendArgs, map[string]luaArgSpec{
			"blob": {kind: argBlob}, "optional": {kind: argFlag}, "tls_mod": {kind: argTLSMod},
		}),
		required: []string{"blob"},
	},
	"multisplit":    {args: withArgs(luaSendArgs, luaSplitArgs)},
	"multidisorder": {args: withArgs(luaSendArgs, luaSplitArgs)},
	"fakedsplit": {args: withArgs(luaSendArgs, map[string]luaArgSpec{
		"pos": {kind: argPos}, "pattern": {kind: argPattern},
	})},
	"hostfakesplit": {args: withArgs(luaSendArgs, map[string]luaArgSpec{"host": {kind: argDomain}})},
	"syndata": {args: withArgs(luaSendArgs, map[string]luaArgSpec{
		"blob": {kind: argBlob}, "tls_mod": {kind: argTLSMod},
	})},
	"send": {args: luaSendArgs},
	"tls_client_hello_clone": {
		args: withArgs(luaFilterArgs, map[string]luaArgSpec{
			"blob": {kind: argCloneOut}, "sni_del": {kind: argFlag},
			"sni_first": {kind: argDomain}, "sni_last": {kind: argDomain},
		}),
		required: []string{"blob"},
	},
	"udplen": {args: withArgs(luaFilterArgs, map[string]luaArgSpec{
		"min": {kind: argInt, min: 0, max: 65535}, "max": {kind: argInt, min: 0, max: 65535},
		"increment": {kind: argInt, min: -65535, max: 65535}, "pattern": {kind: argPattern},
	})},
	// The Lua function wssize does not check the payload: it has only dir.
	"wssize": {args: map[string]luaArgSpec{
		"dir":   luaFilterArgs["dir"],
		"wsize": {kind: argInt, min: 0, max: 65535}, "scale": {kind: argInt, min: 0, max: 14},
	}},
	// wssize_compensate is in the Lua file of the catalog wssize-compensate.lua.
	// It has no args.
	"wssize_compensate": {luaFile: "wssize-compensate.lua"},
	// quic_upgrade is in the Lua file of the catalog quic-upgrade.lua. It has
	// no args.
	"quic_upgrade": {luaFile: "quic-upgrade.lua"},
}

// luaFiles gives the catalog Lua files (luaFnSpec.luaFile) that the calls of
// the profiles use, sorted, each one time.
func luaFiles(profiles []V01Profile) []string {
	var out []string
	for i := range profiles {
		for _, b := range profiles[i].lua {
			for _, c := range b.Calls {
				if f := luaFns[c.Fn].luaFile; f != "" {
					out = append(out, f)
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// LuaFileDir is the folder of the catalog with the Lua files.
const LuaFileDir = "lua"

// luaFilePattern is the form of the name of a catalog Lua file.
const luaFilePattern = `^[a-z0-9][a-z0-9-]*\.lua$`

var reLuaFile = regexp.MustCompile(luaFilePattern)

// luaFileSHA gives the SHA256 (lowercase hex) of the Lua file data. CRLF
// becomes LF first, thus a checkout with CRLF gives the same hash.
func luaFileSHA(data []byte) string {
	sum := sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
	return hex.EncodeToString(sum[:])
}

// checkLuaFile reads the Lua file name of the catalog folder dir and
// compares its hash with the pin.
func checkLuaFile(dir, name, pin string) error {
	data, err := os.ReadFile(filepath.Join(dir, LuaFileDir, name))
	if err != nil {
		return fmt.Errorf("Lua file %s/%s is not found", LuaFileDir, name)
	}
	if got := luaFileSHA(data); got != pin {
		return fmt.Errorf("Lua file %s/%s has the SHA256 %s, not the pin %s of %s", LuaFileDir, name, got, pin, CatalogFile)
	}
	return nil
}

// withArgs gives a new map with the args of all maps.
func withArgs(maps ...map[string]luaArgSpec) map[string]luaArgSpec {
	out := map[string]luaArgSpec{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// luaPayloads are the payload names of winws2 (protocol.c) for --payload=
// and the payload= Lua arg: the names of the payload types and all, known,
// unknown and empty.
var luaPayloads = map[string]bool{
	"all": true, "known": true, "unknown": true, "empty": true,
	"http_req": true, "http_reply": true,
	"tls_client_hello": true, "tls_server_hello": true,
	"dtls_client_hello": true, "dtls_server_hello": true,
	"quic_initial":         true,
	"wireguard_initiation": true, "wireguard_response": true, "wireguard_cookie": true,
	"wireguard_keepalive": true, "wireguard_data": true,
	"dht": true, "discord_ip_discovery": true, "stun": true,
	"xmpp_stream": true, "xmpp_starttls": true, "xmpp_proceed": true, "xmpp_features": true,
	"dns_query": true, "dns_response": true,
	"mtproto_initial": true, "bt_handshake": true, "utp_bt_handshake": true,
}

// The prefixes of the blob refs of the lua dialect. cat:, active: and 0x
// are also blob refs; the build writes a --blob= item for them.
const (
	// PrefixBuiltin is a blob of winws2: fake_default_tls, fake_default_http
	// or fake_default_quic.
	PrefixBuiltin = "builtin:"
	// PrefixClone is the blob that tls_client_hello_clone makes in the
	// same rule.
	PrefixClone = "clone:"
)

// luaBuiltinBlobs are the blobs of winws2 for builtin: refs.
var luaBuiltinBlobs = map[string]bool{"fake_default_tls": true, "fake_default_http": true, "fake_default_quic": true}

// The patterns of the lua dialect. The JSON Schema uses them too.
const (
	// rangePattern is a --out-range= or --in-range= value: a, x, a range
	// from a mark to a mark, or a range to a mark (-mark). A mark is n, s, b
	// or d and a number.
	rangePattern = `^(a|x|[nsbd][0-9]{1,10}(-[nsbd][0-9]{1,10})?|-[nsbd][0-9]{1,10})$`
	// cloneNamePattern is the name of a clone blob.
	cloneNamePattern = `^[a-z][a-z0-9_]{0,31}$`
)

var (
	reRange     = regexp.MustCompile(rangePattern)
	reCloneName = regexp.MustCompile(cloneNamePattern)
)

// isLua tells if the profile is a rule of the lua dialect.
func (pr *V01Profile) isLua() bool { return pr.lua != nil }

// validateLua checks the payload blocks of a lua rule. clone: refs must
// come after a tls_client_hello_clone call with the same blob name in the
// rule.
func validateLua(blocks []LuaBlock) error {
	if len(blocks) == 0 {
		return errors.New("lua rule has no payload blocks")
	}
	clones := map[string]bool{}
	for i, b := range blocks {
		if err := b.validate(i, clones); err != nil {
			return fmt.Errorf("lua[%d]: %w", i, err)
		}
	}
	return nil
}

func (b *LuaBlock) validate(i int, clones map[string]bool) error {
	if len(b.Payload) == 0 && i > 0 {
		return errors.New("payload is empty. Only the first block can use the default payload of winws2")
	}
	for _, n := range b.Payload {
		if !luaPayloads[n] {
			return fmt.Errorf("unknown payload %q", n)
		}
	}
	for _, r := range []struct{ field, v string }{{"outRange", b.OutRange}, {"inRange", b.InRange}} {
		if r.v != "" && !reRange.MatchString(r.v) {
			return fmt.Errorf("%s must be a, x, <mark>, <mark>-<mark> or -<mark> with a mark n, s, b or d and a number: %q", r.field, r.v)
		}
	}
	if len(b.Calls) == 0 {
		return errors.New("block has no calls")
	}
	for j := range b.Calls {
		if err := b.Calls[j].validate(clones); err != nil {
			return fmt.Errorf("calls[%d]: %w", j, err)
		}
	}
	return nil
}

func (c *LuaCall) validate(clones map[string]bool) error {
	fn, ok := luaFns[c.Fn]
	if !ok {
		return fmt.Errorf("unknown Lua function %q. Use one of: %s", c.Fn, strings.Join(sortedKeys(luaFns), ", "))
	}
	for _, name := range fn.required {
		if _, ok := c.Args[name]; !ok {
			return fmt.Errorf("%s: arg %s is required", c.Fn, name)
		}
	}
	for _, name := range sortedKeys(c.Args) {
		spec, ok := fn.args[name]
		if !ok {
			return fmt.Errorf("%s: unknown arg %q. Use one of: %s", c.Fn, name, strings.Join(sortedKeys(fn.args), ", "))
		}
		if err := spec.check(c.Args[name], clones); err != nil {
			return fmt.Errorf("%s: %s: %w", c.Fn, name, err)
		}
	}
	// The clone blob is known to the calls after this one.
	if c.Fn == "tls_client_hello_clone" {
		clones[c.Args["blob"].str] = true
	}
	return nil
}

// check tells if the value has the type of the arg.
func (s luaArgSpec) check(a LuaArg, clones map[string]bool) error {
	switch s.kind {
	case argInt:
		if a.kind != luaInt {
			return errors.New("must be an integer")
		}
		if a.num < s.min || a.num > s.max {
			return fmt.Errorf("must be from %d to %d: %d", s.min, s.max, a.num)
		}
		return nil
	case argFlag:
		if a.kind != luaTrue {
			return errors.New("is a flag: its value must be true")
		}
		return nil
	case argPayloads:
		if a.kind != luaList || len(a.list) == 0 {
			return errors.New("must be a list of payload names")
		}
		for _, n := range a.list {
			if !luaPayloads[n] {
				return fmt.Errorf("unknown payload %q", n)
			}
		}
		return nil
	}
	if a.kind != luaString {
		return errors.New("must be a string")
	}
	v := a.str
	switch s.kind {
	case argEnum:
		if !slices.Contains(s.enum, v) {
			return fmt.Errorf("must be one of %s: %q", strings.Join(s.enum, ", "), v)
		}
	case argPos:
		return checkChars("value", v, reSplitPos, "A-Z, a-z, 0-9, _ . , + and -")
	case argDomain:
		return checkChars("value", v, reDomain, "A-Z, a-z, 0-9, _ . and -")
	case argTLSMod:
		return checkChars("value", v, reTLSMod, "A-Z, a-z, 0-9, _ . , = and -")
	case argCloneOut:
		if !reCloneName.MatchString(v) || luaBuiltinBlobs[v] {
			return fmt.Errorf("clone blob name must be a-z, then a-z, 0-9 and _, 32 characters or fewer, and not a builtin: name: %q", v)
		}
	case argBlob, argPattern:
		return checkLuaBlobRef(v, s.kind == argBlob, clones)
	}
	return nil
}

// checkLuaBlobRef tells if ref is a blob ref of the lua dialect: cat:<file>,
// active:<name>, builtin:<name>, 0x<hex>, or clone:<name> when clone is
// true and the rule made the clone before.
func checkLuaBlobRef(ref string, clone bool, clones map[string]bool) error {
	switch {
	case isHexRef(ref):
		return nil
	case strings.HasPrefix(ref, PrefixBuiltin):
		if !luaBuiltinBlobs[strings.TrimPrefix(ref, PrefixBuiltin)] {
			return fmt.Errorf("unknown builtin blob %q. Use one of: %s", ref, strings.Join(sortedKeys(luaBuiltinBlobs), ", "))
		}
		return nil
	case strings.HasPrefix(ref, PrefixClone):
		if !clone {
			return fmt.Errorf("a clone: blob is not allowed here: %q", ref)
		}
		if !clones[strings.TrimPrefix(ref, PrefixClone)] {
			return fmt.Errorf("blob %q has no tls_client_hello_clone call before it in the rule", ref)
		}
		return nil
	}
	if pre, _, ok := splitRef(ref); ok && (pre == PrefixCat || pre == PrefixActive) && isSafeFileRef(ref) {
		return nil
	}
	return fmt.Errorf("blob must be cat:<file>, active:<name>, builtin:<name>, 0x<hex> or clone:<name>: %q. %s", ref, refNameText)
}

// luaBlobRefs gives the values of the blob and pattern args of the blocks.
func luaBlobRefs(blocks []LuaBlock) []string {
	var out []string
	for _, b := range blocks {
		for _, c := range b.Calls {
			fn := luaFns[c.Fn]
			for _, name := range sortedKeys(c.Args) {
				if k := fn.args[name].kind; k == argBlob || k == argPattern {
					out = append(out, c.Args[name].str)
				}
			}
		}
	}
	return out
}

// luaCloneNames gives the names of the blobs that tls_client_hello_clone
// makes in the blocks.
func luaCloneNames(blocks []LuaBlock) []string {
	var out []string
	for _, b := range blocks {
		for _, c := range b.Calls {
			if c.Fn == "tls_client_hello_clone" {
				out = append(out, c.Args["blob"].str)
			}
		}
	}
	return out
}

// luaParts gives the winws2 argv items of a lua profile: the filters, then
// for each block the --payload=, --out-range= and --in-range= filters and
// the --lua-desync= calls.
func (pr *V01Profile) luaParts(p Paths, gf GameFilter, reg *blobRegistry) ([]string, error) {
	parts := pr.commonFilters(p, gf)
	for _, b := range pr.lua {
		if len(b.Payload) > 0 {
			parts = append(parts, "--payload="+strings.Join(b.Payload, ","))
		}
		if b.OutRange != "" {
			parts = append(parts, "--out-range="+b.OutRange)
		}
		if b.InRange != "" {
			parts = append(parts, "--in-range="+b.InRange)
		}
		for _, c := range b.Calls {
			v, err := c.argv(reg)
			if err != nil {
				return nil, err
			}
			parts = append(parts, "--lua-desync="+v)
		}
	}
	return parts, nil
}

// argv gives the value of the --lua-desync= item: the function and the
// args in name order, with ":" between them.
func (c *LuaCall) argv(reg *blobRegistry) (string, error) {
	fn := luaFns[c.Fn]
	items := []string{c.Fn}
	for _, name := range sortedKeys(c.Args) {
		a := c.Args[name]
		switch fn.args[name].kind {
		case argFlag:
			items = append(items, name)
		case argInt:
			items = append(items, name+"="+strconv.Itoa(a.num))
		case argPayloads:
			items = append(items, name+"="+strings.Join(a.list, ","))
		case argBlob, argPattern:
			n, err := luaBlobName(a.str, reg)
			if err != nil {
				return "", err
			}
			items = append(items, name+"="+n)
		default:
			items = append(items, name+"="+a.str)
		}
	}
	return strings.Join(items, ":"), nil
}

// luaBlobName gives the winws2 name of a blob ref.
func luaBlobName(ref string, reg *blobRegistry) (string, error) {
	if n, ok := strings.CutPrefix(ref, PrefixBuiltin); ok {
		return n, nil
	}
	if n, ok := strings.CutPrefix(ref, PrefixClone); ok {
		return n, nil
	}
	n, ok := reg.name(ref)
	if !ok {
		return "", fmt.Errorf("Lua blob is missing: %s", ref)
	}
	return n, nil
}

// check checks the globals of a lua strategy.
func (g *LuaGlobals) check() error {
	if !g.WfTCPEmpty && !g.IpcacheHostname && g.IpcacheLifetime == nil {
		return errors.New("globals is empty")
	}
	if g.IpcacheLifetime != nil && (*g.IpcacheLifetime < 1 || *g.IpcacheLifetime > 31536000) {
		return fmt.Errorf("globals: ipcacheLifetime must be from 1 to 31536000: %d", *g.IpcacheLifetime)
	}
	return nil
}

// argv gives the winws2 argv items of the globals.
func (g *LuaGlobals) argv() []string {
	var out []string
	if g.WfTCPEmpty {
		out = append(out, "--wf-tcp-empty=1")
	}
	if g.IpcacheHostname {
		out = append(out, "--ipcache-hostname=1")
	}
	if g.IpcacheLifetime != nil {
		out = append(out, "--ipcache-lifetime="+strconv.Itoa(*g.IpcacheLifetime))
	}
	return out
}
