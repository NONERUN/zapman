package spec

import (
	"fmt"
	"strings"
)

// argvFlags are the engine flags that the build writes. CheckArgv refuses
// all other flags.
var argvFlags = map[string]bool{
	"--wf-tcp": true, "--wf-udp": true, "--wf-tcp-out": true, "--wf-udp-out": true,
	"--chdir": true, "--lua-init": true, "--blob": true, "--new": true,
	"--filter-l3": true, "--filter-l7": true, "--filter-tcp": true, "--filter-udp": true,
	"--hostlist": true, "--hostlist-exclude": true, "--ipset": true, "--ipset-exclude": true,
	"--hostlist-domains": true, "--hostlist-exclude-domains": true,
	"--ip-id": true, "--out-range": true, "--in-range": true, "--payload": true, "--lua-desync": true,
	"--ipcache-hostname": true, "--ipcache-lifetime": true, "--wf-tcp-empty": true,
	"--dpi-desync": true, "--dpi-desync-repeats": true, "--dpi-desync-ttl": true,
	"--dpi-desync-any-protocol": true, "--dpi-desync-cutoff": true,
	"--dpi-desync-split-seqovl": true, "--dpi-desync-split-pos": true,
	"--dpi-desync-fooling": true, "--dpi-desync-badseq-increment": true,
	"--dpi-desync-split-seqovl-pattern": true, "--dpi-desync-hostfakesplit-mod": true,
	"--dpi-desync-fakedsplit-pattern": true, "--dpi-desync-fake-tls-mod": true,
	"--dpi-desync-fake-quic": true, "--dpi-desync-fake-tls": true,
	"--dpi-desync-fake-http": true, "--dpi-desync-fake-discord": true,
	"--dpi-desync-fake-stun": true, "--dpi-desync-fake-unknown": true,
	"--dpi-desync-fake-unknown-udp": true,
}

// luaFlags are the flags of winws2 only.
var luaFlags = map[string]bool{
	"--lua-init": true, "--lua-desync": true, "--blob": true, "--chdir": true,
	"--out-range": true, "--in-range": true, "--payload": true,
	"--ipcache-hostname": true, "--ipcache-lifetime": true, "--wf-tcp-empty": true,
}

// CheckArgv checks the argv lines before the join into one command line.
// The check is a second barrier after the catalog checks: each argv item
// must be a known flag of the engine, the text out of quotes has only safe
// characters, and a quoted path is at the end of the item, after = or @,
// with no quote, no control character and no \ at its end. --lua-init can
// only be one of the two stock Lua files in p.Bin\lua or a pinned Lua file
// of the catalog in p.Catalog\lua (Strategy.BuildPaths). --lua-desync can only
// call a function of luaFns, and its arg names are plain names. No item can have luaexec. The check does not
// remove a bad item: it gives an error.
func CheckArgv(eng Engine, p Paths, lines []string) error {
	luaInit := map[string]bool{
		"@" + quote(joinPath(p.Bin, `lua\zapret-lib.lua`)):     true,
		"@" + quote(joinPath(p.Bin, `lua\zapret-antidpi.lua`)): true,
	}
	for name := range p.luaPins {
		luaInit["@"+quote(joinPath(p.Catalog, LuaFileDir+`\`+name))] = true
	}
	for i, line := range lines {
		items, err := argvItems(line)
		if err != nil {
			return fmt.Errorf("argv line %d is not safe: %w", i+1, err)
		}
		for _, it := range items {
			if err := checkArgvItem(eng, it, luaInit); err != nil {
				return fmt.Errorf("argv item %q is not safe: %w", it, err)
			}
		}
	}
	return nil
}

// HasChdir tells if an argv item of the lines is --chdir=<path>. A line that
// argvItems cannot split has no --chdir; CheckArgv gives the error for it.
func HasChdir(lines []string) bool {
	for _, line := range lines {
		items, _ := argvItems(line)
		for _, it := range items {
			if strings.HasPrefix(it, "--chdir=") {
				return true
			}
		}
	}
	return false
}

// argvItems splits the line into items at the spaces out of quotes. A
// quote that does not close and a control character are an error.
func argvItems(line string) ([]string, error) {
	var items []string
	var cur strings.Builder
	in := false
	for _, r := range line {
		switch {
		case r < 0x20 || r == 0x7f:
			return nil, fmt.Errorf("control character %U", r)
		case r == '"':
			in = !in
			cur.WriteRune(r)
		case r == ' ' && !in:
			if cur.Len() > 0 {
				items = append(items, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if in {
		return nil, fmt.Errorf("a quote does not close: %q", line)
	}
	if cur.Len() > 0 {
		items = append(items, cur.String())
	}
	return items, nil
}

// isArgvChar tells if r can be in an argv item out of quotes. % is for the
// %GameFilterTCP% tokens of dev/import-flowseal; it does not split an item.
func isArgvChar(r rune) bool {
	return isASCIIAlnum(r) || strings.ContainsRune("_.,:=+~!@%-", r)
}

func checkArgvItem(eng Engine, it string, luaInit map[string]bool) error {
	if strings.Contains(strings.ToLower(it), "luaexec") {
		return fmt.Errorf("luaexec is not allowed")
	}
	if !strings.HasPrefix(it, "--") {
		return fmt.Errorf("the item does not start with --")
	}
	flag, value, hasValue := strings.Cut(it, "=")
	if !argvFlags[flag] {
		return fmt.Errorf("unknown flag %s", flag)
	}
	if luaFlags[flag] && eng != Winws2 {
		return fmt.Errorf("%s is a flag of winws2 only", flag)
	}
	if flag == "--new" && hasValue {
		return fmt.Errorf("--new has no value")
	}
	// The text out of quotes, then zero or one quoted path at the end.
	plain, quoted, hasQuote := strings.Cut(value, `"`)
	for _, r := range plain {
		if !isArgvChar(r) {
			return fmt.Errorf("character %q is not allowed out of quotes", r)
		}
	}
	if hasQuote {
		path, ok := strings.CutSuffix(quoted, `"`)
		switch {
		case !ok || strings.Contains(path, `"`):
			return fmt.Errorf("a quoted path must be at the end of the item")
		case plain != "" && !strings.HasSuffix(plain, "@"):
			return fmt.Errorf("a quoted path must come after = or @")
		case path == "" || strings.HasSuffix(path, `\`):
			return fmt.Errorf("a quoted path must not be empty or end with \\")
		}
	}
	switch flag {
	case "--lua-init":
		if !luaInit[value] {
			return fmt.Errorf("--lua-init can only load the stock Lua files of the bin folder and the pinned Lua files of the catalog")
		}
	case "--lua-desync":
		fn, args, _ := strings.Cut(value, ":")
		if _, ok := luaFns[fn]; !ok {
			return fmt.Errorf("--lua-desync function %q is not a known function", fn)
		}
		// winws2 reads %name and #name as other things than a plain arg name.
		for _, a := range strings.Split(args, ":") {
			if name, _, _ := strings.Cut(a, "="); args != "" && !reLuaArgName.MatchString(name) {
				return fmt.Errorf("--lua-desync arg name %q is not allowed", name)
			}
		}
	}
	return nil
}
