package spec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// Version is the "spec" value of a v2 strategy file.
const Version = 2

// GameFilterPort is the port item that the Game Filter ports replace.
const GameFilterPort = "$gameFilter"

// Bundle is a named set of list refs (strategies/lists.json). A bundle in
// Target.Lists holds hostlist and ipset refs. A bundle in Target.Exclude
// holds hostlistExclude and ipsetExclude refs.
type Bundle struct {
	Hostlist        []string `json:"hostlist,omitempty" doc:"--hostlist= refs (lists:, user: or bin: path)" schema:"pattern=fileref"`
	HostlistExclude []string `json:"hostlistExclude,omitempty" doc:"--hostlist-exclude= refs" schema:"pattern=fileref"`
	Ipset           []string `json:"ipset,omitempty" doc:"--ipset= refs" schema:"pattern=fileref"`
	IpsetExclude    []string `json:"ipsetExclude,omitempty" doc:"--ipset-exclude= refs" schema:"pattern=fileref"`
}

// GameBundle is a bundle of a game module. When is the name of a game
// option. When the option is off, a target uses the bundle as an empty
// bundle: the rule has no lists from it.
type GameBundle struct {
	Bundle
	When string `json:"when,omitempty" doc:"game option; when it is off, the targets do not use this bundle" schema:"pattern=name"`
}

// GameOption is an option of a game module. The user sets it in the Games
// dialog. An option must change the argv.
type GameOption struct {
	Title   map[string]string `json:"title" doc:"name in the UI: language (ru, en) to text" schema:"required,keys=lang,values=text"`
	About   map[string]string `json:"about,omitempty" doc:"a short text for the UI: language (ru, en) to text" schema:"keys=lang,values=text"`
	Default bool              `json:"default,omitempty" doc:"the value when the user did not set it"`
}

// MaxGameOptions is the maximum number of options of a game. The catalog
// checks all value sets of the options.
const MaxGameOptions = 4

// Target is a traffic selector (strategies/targets.json).
type Target struct {
	TCP            []string `json:"tcp,omitempty" doc:"TCP ports: N or N-M; $gameFilter is the Game Filter ports" schema:"pattern=port"`
	UDP            []string `json:"udp,omitempty" doc:"UDP ports: N or N-M; $gameFilter is the Game Filter ports" schema:"pattern=port"`
	L3             string   `json:"l3,omitempty" doc:"--filter-l3= (ipv4 or ipv6)" schema:"pattern=l3"`
	L7             []string `json:"l7,omitempty" doc:"--filter-l7= names" schema:"items=l7"`
	Lists          []string `json:"lists,omitempty" doc:"bundle names with hostlist / ipset refs" schema:"pattern=name"`
	Exclude        []string `json:"exclude,omitempty" doc:"bundle names with hostlistExclude / ipsetExclude refs" schema:"pattern=name"`
	Domains        []string `json:"domains,omitempty" doc:"--hostlist-domains=" schema:"pattern=domain"`
	ExcludeDomains []string `json:"excludeDomains,omitempty" doc:"--hostlist-exclude-domains=" schema:"pattern=domain"`
	AnyProtocol    bool     `json:"anyProtocol,omitempty" doc:"winws --dpi-desync-any-protocol=1; winws2 --payload=all"`
}

// Action is a desync preset (strategies/actions.json).
type Action struct {
	Desync            []string `json:"desync" doc:"attacks, in order" schema:"required,items=desync"`
	Repeats           *int     `json:"repeats,omitempty" doc:"--dpi-desync-repeats= / repeats=" schema:"min=1,max=1024"`
	TTL               *int     `json:"ttl,omitempty" doc:"--dpi-desync-ttl= / ip_ttl=" schema:"min=1,max=255"`
	Cutoff            *Cutoff  `json:"cutoff,omitempty" doc:"number of packets (winws nN) or \"none\""`
	SplitPos          string   `json:"splitPos,omitempty" doc:"--dpi-desync-split-pos= / pos=" schema:"pattern=splitpos"`
	Seqovl            *int     `json:"seqovl,omitempty" doc:"--dpi-desync-split-seqovl= / seqovl="`
	SeqovlPattern     string   `json:"seqovlPattern,omitempty" doc:"bin:, lists: or user: file" schema:"pattern=fileref"`
	Fooling           []string `json:"fooling,omitempty" doc:"fooling names" schema:"items=fooling"`
	BadseqIncrement   *int     `json:"badseqIncrement,omitempty" doc:"--dpi-desync-badseq-increment= / tcp_seq="`
	IPID              string   `json:"ipId,omitempty" doc:"--ip-id= / ip_id=" schema:"pattern=ipid"`
	HostfakesplitMod  string   `json:"hostfakesplitMod,omitempty" doc:"--dpi-desync-hostfakesplit-mod=" schema:"pattern=hfsmod"`
	FakedsplitPattern string   `json:"fakedsplitPattern,omitempty" doc:"--dpi-desync-fakedsplit-pattern= (0x<hex> or file)" schema:"pattern=hexref"`
	TLSMod            string   `json:"tlsMod,omitempty" doc:"--dpi-desync-fake-tls-mod= / tls_mod=" schema:"pattern=tlsmod"`
	LuaPayload        string   `json:"luaPayload,omitempty" doc:"winws2 payload= on each Lua attack" schema:"pattern=payload"`
	Fake              *Fakes   `json:"fake,omitempty" doc:"fake payloads per slot"`
}

// Fakes holds the fake refs per slot. A slot that is not in the JSON is not
// set. A set slot must have refs.
type Fakes struct {
	QUIC       []string `json:"quic,omitempty" doc:"--dpi-desync-fake-quic=" schema:"pattern=fake"`
	TLS        []string `json:"tls,omitempty" doc:"--dpi-desync-fake-tls=; ! is the stock hello" schema:"pattern=fake"`
	HTTP       []string `json:"http,omitempty" doc:"--dpi-desync-fake-http=" schema:"pattern=fake"`
	Discord    []string `json:"discord,omitempty" doc:"--dpi-desync-fake-discord=" schema:"pattern=fake"`
	STUN       []string `json:"stun,omitempty" doc:"--dpi-desync-fake-stun=" schema:"pattern=fake"`
	Unknown    []string `json:"unknown,omitempty" doc:"--dpi-desync-fake-unknown=" schema:"pattern=fake"`
	UnknownUDP []string `json:"unknownUdp,omitempty" doc:"--dpi-desync-fake-unknown-udp=" schema:"pattern=fake"`
}

// Cutoff is the cutoff of an action: a number of packets or none. The
// number N is the nN of winws.
type Cutoff struct {
	N    int
	None bool
}

// String gives the v0.1 cutoff text: nN or none.
func (c Cutoff) String() string {
	if c.None {
		return "none"
	}
	return "n" + strconv.Itoa(c.N)
}

// MarshalJSON implements json.Marshaler.
func (c Cutoff) MarshalJSON() ([]byte, error) {
	if c.None {
		return []byte(`"none"`), nil
	}
	return []byte(strconv.Itoa(c.N)), nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (c *Cutoff) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		if s != "none" {
			return fmt.Errorf("cutoff must be a number or \"none\": %q", s)
		}
		*c = Cutoff{None: true}
		return nil
	}
	n, err := strconv.Atoi(string(b))
	if err != nil || n < 0 {
		return fmt.Errorf("cutoff must be a number or \"none\": %s", b)
	}
	*c = Cutoff{N: n}
	return nil
}

// Ref is a reference to a named item or an inline item.
type Ref[T any] struct {
	Name   string
	Inline *T
}

// MarshalJSON implements json.Marshaler.
func (r Ref[T]) MarshalJSON() ([]byte, error) {
	if r.Inline != nil {
		return json.Marshal(r.Inline)
	}
	return json.Marshal(r.Name)
}

// UnmarshalJSON implements json.Unmarshaler. A string is a name. An object
// is an inline item. Unknown fields are an error.
func (r *Ref[T]) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) > 0 && b[0] == '"':
		*r = Ref[T]{}
		if err := json.Unmarshal(b, &r.Name); err != nil {
			return err
		}
		if isBlank(r.Name) {
			return errors.New("name is empty")
		}
		return nil
	case len(b) > 0 && b[0] == '{':
		var v T
		if err := decodeStrict(b, &v); err != nil {
			return err
		}
		*r = Ref[T]{Inline: &v}
		return nil
	}
	return fmt.Errorf("must be a name or an object: %s", b)
}

// Rule is one rule of a strategy or a game: a target and an action. A rule
// of the desync dialect has Action. A rule of the lua dialect has Lua. A
// game rule is always of the desync dialect.
type Rule struct {
	Target Ref[Target] `json:"target" doc:"target name or inline target" schema:"required"`
	Action Ref[Action] `json:"action,omitzero" doc:"desync dialect: action name or inline action"`
	Lua    []LuaBlock  `json:"lua,omitempty" doc:"lua dialect: payload blocks, in winws2 order"`
}

// The dialects of a strategy file.
const (
	// DialectDesync is the typed actions of actions.json. A strategy of
	// this dialect builds only for winws. Games also use these actions,
	// and they build for both engines.
	DialectDesync = "desync"
	// DialectLua is the payload blocks with the Lua calls of winws2. A
	// strategy of this dialect builds only for winws2.
	DialectLua = "lua"
)

// LuaBlock is one payload block of a lua rule. Payload, OutRange and
// InRange are the filters of winws2 in C (--payload=, --out-range=,
// --in-range=). They apply to the calls of the block. winws2 keeps a filter
// until the next flag of the same name, thus a block with no OutRange uses
// the range of the block before it.
type LuaBlock struct {
	Payload  []string  `json:"payload,omitempty" doc:"--payload= names; only the first block can omit it" schema:"items=luapayload"`
	OutRange string    `json:"outRange,omitempty" doc:"--out-range=, for example -n3, -d10, n2-n5, a or x" schema:"pattern=range"`
	InRange  string    `json:"inRange,omitempty" doc:"--in-range=, the same form as outRange" schema:"pattern=range"`
	Calls    []LuaCall `json:"calls" doc:"--lua-desync= calls, in order" schema:"required"`
}

// LuaCall is one --lua-desync= call: a function of luaFns and its args.
type LuaCall struct {
	Fn   string            `json:"fn"`
	Args map[string]LuaArg `json:"args,omitempty"`
}

// LuaArg is the value of a Lua arg: a string, an integer, a list of
// strings, or true for a flag with no value. luaFns gives the type of each
// arg.
type LuaArg struct {
	kind luaValueKind
	str  string
	num  int
	list []string
}

// luaValueKind is the JSON type of a LuaArg.
type luaValueKind int

// The JSON types of a LuaArg.
const (
	luaString luaValueKind = iota + 1
	luaInt
	luaList
	luaTrue
)

// MarshalJSON implements json.Marshaler.
func (a LuaArg) MarshalJSON() ([]byte, error) {
	switch a.kind {
	case luaString:
		return json.Marshal(a.str)
	case luaInt:
		return json.Marshal(a.num)
	case luaList:
		return json.Marshal(a.list)
	case luaTrue:
		return []byte("true"), nil
	}
	return nil, errors.New("Lua arg has no value")
}

// UnmarshalJSON implements json.Unmarshaler. A string, an integer, an
// array of strings and true are values. false, null, an object and a
// number that is not an integer are an error.
func (a *LuaArg) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return errors.New("Lua arg has no value")
	}
	switch {
	case b[0] == '"':
		*a = LuaArg{kind: luaString}
		return json.Unmarshal(b, &a.str)
	case b[0] == '[':
		*a = LuaArg{kind: luaList}
		if err := json.Unmarshal(b, &a.list); err != nil {
			return fmt.Errorf("Lua arg list must be an array of strings: %s", b)
		}
		return nil
	case string(b) == "true":
		*a = LuaArg{kind: luaTrue}
		return nil
	case b[0] == '-' || b[0] >= '0' && b[0] <= '9':
		n, err := strconv.Atoi(string(b))
		if err != nil {
			return fmt.Errorf("Lua arg number must be an integer: %s", b)
		}
		*a = LuaArg{kind: luaInt, num: n}
		return nil
	}
	return fmt.Errorf("Lua arg must be a string, an integer, an array of strings or true: %s", b)
}

// LuaFlag is a flag of LuaGlobals. The only JSON value is true: false is an
// error, because a flag that is off is not in the JSON.
type LuaFlag bool

// UnmarshalJSON accepts only true.
func (f *LuaFlag) UnmarshalJSON(b []byte) error {
	if string(b) != "true" {
		return fmt.Errorf("a globals flag must be true: %s", b)
	}
	*f = true
	return nil
}

// LuaGlobals are the global flags of winws2 that a lua strategy can set.
type LuaGlobals struct {
	WfTCPEmpty      LuaFlag `json:"wfTcpEmpty,omitempty" doc:"--wf-tcp-empty=1: winws2 also gets the TCP packets with no data (empty ACK)"`
	IpcacheHostname LuaFlag `json:"ipcacheHostname,omitempty" doc:"--ipcache-hostname=1: the IP cache keeps the host name of each IP"`
	IpcacheLifetime *int    `json:"ipcacheLifetime,omitempty" doc:"--ipcache-lifetime=: seconds that an IP cache entry stays" schema:"min=1,max=31536000"`
}

// CatalogInfo is the JSON of catalog.json, in the root of a catalog folder.
type CatalogInfo struct {
	Schema string `json:"$schema,omitempty"`
	ID     string `json:"id" doc:"catalog id: stock for the catalog of zapman" schema:"required,pattern=name"`
	Title  string `json:"title" doc:"name in the UI" schema:"required"`
	Spec   int    `json:"spec" doc:"format version: 2" schema:"required,const=2"`
	// Active maps the name X of an active:X ref to the cat: file that the
	// ref uses when the user has no file of the name.
	Active map[string]string `json:"active,omitempty" doc:"defaults of the active:<NAME> fakes: NAME to a cat: file" schema:"keys=active,values=catref"`
	// Lua pins the Lua files of the catalog: the name of a file in lua/ to
	// the SHA256 of its data with LF line ends. A lua strategy can call a
	// function of a catalog Lua file only when the file has a pin.
	Lua map[string]string `json:"lua,omitempty" doc:"pins of the Lua files in lua/: file name to the SHA256 (hex) of the data with LF line ends; write each pin by hand" schema:"keys=luafile,values=sha256"`
	// Files maps the path of each catalog file (with /, from the catalog
	// root) to its SHA256. catalog.json and schema/ are not in it.
	Files map[string]string `json:"files,omitempty" doc:"SHA256 (hex) of each file but catalog.json and schema/; go generate ./internal/spec writes it" schema:"keys=relpath,values=sha256"`
}

// StrategyFile is the JSON of strategies/<origin>/<name>.json.
type StrategyFile struct {
	Schema   string `json:"$schema,omitempty"`
	Spec     int    `json:"spec" doc:"format version: 2" schema:"required,const=2"`
	Upstream string `json:"upstream,omitempty" doc:"flowseal-z1/ and flowseal-z2/ only: the first upstream tag with the last change of the .bat file" schema:"pattern=tag"`
	Rev      int    `json:"rev,omitempty" doc:"flowseal-z1/ and flowseal-z2/ only: 1 + the number of zapman changes of the argv since the upstream tag" schema:"min=1"`
	Version  int    `json:"version,omitempty" doc:"zapman/ only: the version of the strategy; add 1 when the argv changes" schema:"min=1"`
	About    string `json:"about,omitempty" doc:"a short text for people"`
	// Dialect tells the form of the rules and the engine: desync (the
	// default) builds only for winws, lua builds only for winws2.
	Dialect string      `json:"dialect,omitempty" doc:"desync (the default; actions; winws only) or lua (payload blocks; winws2 only)" schema:"enum=dialect"`
	Globals *LuaGlobals `json:"globals,omitempty" doc:"lua dialect only: global flags of winws2"`
	Rules   []Rule      `json:"rules" doc:"rules in winws order (the first match wins)" schema:"required"`
}

// DialectName gives the dialect of the strategy file: Dialect, or
// DialectDesync when Dialect is empty.
func (f *StrategyFile) DialectName() string {
	if f.Dialect == "" {
		return DialectDesync
	}
	return f.Dialect
}

// Engine gives the engine of the dialect of the strategy file: winws for
// desync, winws2 for lua.
func (f *StrategyFile) Engine() Engine {
	if f.DialectName() == DialectLua {
		return Winws2
	}
	return Winws
}

// AboutLangs are the languages of GameFile.About.
var AboutLangs = map[string]bool{"en": true, "ru": true}

// GameFile is the JSON of strategies/games/<id>.json.
type GameFile struct {
	Schema  string                `json:"$schema,omitempty"`
	ID      string                `json:"id" doc:"same as the file name" schema:"required"`
	Title   string                `json:"title" doc:"name in the UI" schema:"required"`
	About   map[string]string     `json:"about,omitempty" doc:"a short text for the UI: language (ru, en) to text" schema:"keys=lang,values=text"`
	Version int                   `json:"version" doc:"the version of the game module; add 1 when the argv changes" schema:"required,min=1"`
	Order   int                   `json:"order" doc:"games with a lower order go first" schema:"required"`
	Options map[string]GameOption `json:"options,omitempty" doc:"options of this game: name to option"`
	Lists   map[string]GameBundle `json:"lists,omitempty" doc:"bundles of this game"`
	Updater *Updater              `json:"updater,omitempty" doc:"the list updater of this game"`
	Rules   []Rule                `json:"rules" doc:"rules; they go before the strategy rules" schema:"required"`
}

// decodeStrict decodes one JSON value. Unknown fields and data after the
// value are an error.
func decodeStrict(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("data after the JSON value")
	}
	return nil
}
