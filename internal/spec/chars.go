package spec

import (
	"fmt"
	"regexp"
	"strings"
)

// The patterns of the free strings that go into the argv. The build joins
// the argv items with spaces, and winws2 uses ":" between the Lua args. Thus
// a value must not have a space, a quote, ":" or a control character. The
// JSON Schema uses the same patterns (schemaPatterns).
const (
	// tlsModPattern is a comma list of tls mods: rnd,dupsid,sni=ya.ru.
	tlsModPattern = `^[A-Za-z0-9_.,=-]+$`
	// ipIDPattern is an ip id mode: seq, zero.
	ipIDPattern = `^[A-Za-z0-9_]+$`
	// hostfakesplitModPattern is a comma list of mods: host=ya.ru,altorder=1.
	// winws knows only these two mods. An empty piece is ignored.
	hostfakesplitModPattern = `^(host=[A-Za-z0-9_.-]+|altorder=[0-3])?(,(host=[A-Za-z0-9_.-]+|altorder=[0-3])?)*$`
	// splitPosPattern is a comma list of positions: 2,sniext+1, 1,midsld.
	splitPosPattern = `^[A-Za-z0-9_.,+-]+$`
	// payloadPattern is a comma list of payload names (see matchLuaPayload).
	payloadPattern = `^[A-Za-z0-9_]+(,[A-Za-z0-9_]+)*$`
	// l3Pattern is ipv4, ipv6 or both.
	l3Pattern = `^(ipv4|ipv6)(,(ipv4|ipv6))*$`
	// domainPattern is a domain name: letters, digits, _, . and -.
	domainPattern = `^[A-Za-z0-9_.-]+$`
	// refNamePart is a part of the file name of a ref. The parts have / between
	// them. A part must not be . or .. (refNameOK).
	refNamePart = `[A-Za-z0-9_.+-]+`
	// fileRefPattern is a file ref: a prefix and a name, or active: and an
	// active name.
	fileRefPattern = `^((lists|user|cat|bin):` + refNamePart + `(/` + refNamePart + `)*|active:[A-Z0-9]+(_[A-Z0-9]+)*)$`
	// fakePattern is a fake value: !, 0x<hex> or a file ref.
	fakePattern = `^(!|0x[0-9A-Fa-f]+|(lists|user|cat|bin):` + refNamePart + `(/` + refNamePart + `)*|active:[A-Z0-9]+(_[A-Z0-9]+)*)$`
	// hexOrRefPattern is 0x<hex> or a file ref.
	hexOrRefPattern = `^(0x[0-9A-Fa-f]+|(lists|user|cat|bin):` + refNamePart + `(/` + refNamePart + `)*|active:[A-Z0-9]+(_[A-Z0-9]+)*)$`
)

var (
	reTLSMod           = regexp.MustCompile(tlsModPattern)
	reIPID             = regexp.MustCompile(ipIDPattern)
	reHostfakesplitMod = regexp.MustCompile(hostfakesplitModPattern)
	reSplitPos         = regexp.MustCompile(splitPosPattern)
	reL3               = regexp.MustCompile(l3Pattern)
	reDomain           = regexp.MustCompile(domainPattern)
	reRefNamePart      = regexp.MustCompile(`^` + refNamePart + `$`)
	// reLuaArgName is the name of a Lua arg in a --lua-desync item.
	reLuaArgName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// checkChars gives an error when v does not match re. The error names the
// field and shows the allowed characters.
func checkChars(field, v string, re *regexp.Regexp, allowed string) error {
	if re.MatchString(v) {
		return nil
	}
	return fmt.Errorf("%s has a character that is not allowed: %q. Use %s.", field, v, allowed)
}

// refNameOK tells if name (the part of a ref after the prefix) is a safe
// file name: parts with /, each part from refNamePart, and no . or .. part.
// A name with a space, a quote or \ can change the argv. A part must not be
// a Windows device name (isDeviceName).
func refNameOK(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if part == "." || part == ".." || !reRefNamePart.MatchString(part) || isDeviceName(part) {
			return false
		}
	}
	return true
}

// isDeviceName tells if Windows opens a device for the part: CON, PRN, AUX,
// NUL, COM0-9 or LPT0-9, with no case, also with an extension (nul.txt).
func isDeviceName(part string) bool {
	base, _, _ := strings.Cut(strings.ToUpper(part), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9'
}

// isSafeFileRef tells if ref is a file ref with a safe name.
func isSafeFileRef(ref string) bool {
	_, name, ok := splitRef(ref)
	return ok && refNameOK(name)
}

// checkFileRef checks a list ref of the field.
func checkFileRef(field, ref string) error {
	_, name, ok := splitRef(ref)
	if !ok {
		return fmt.Errorf("Path prefix is not %s : %s", refPrefixText, ref)
	}
	if !refNameOK(name) {
		return fmt.Errorf("%s: the file name has a character that is not allowed: %q. %s", field, ref, refNameText)
	}
	return nil
}

// refNameText tells the rules of refNameOK in the errors.
const refNameText = "The file name can have A-Z, a-z, 0-9, _ . + - and / between the parts, with no . or .. part and no Windows device name (CON, NUL, COM1, ...)."

// checkPortText checks a v0.1 port text: port items (N or N-M) and the
// $gf.Tcp / $gf.Udp tokens, with commas.
func checkPortText(field, v string) error {
	for _, it := range strings.Split(v, ",") {
		if it != "$gf.Tcp" && it != "$gf.Udp" && !isPortItem(it) {
			return fmt.Errorf("%s: port must be N, N-M, $gf.Tcp or $gf.Udp: %q", field, v)
		}
	}
	return nil
}
