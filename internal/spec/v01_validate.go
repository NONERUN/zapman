package spec

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// v01Fooling are the allowed fooling names.
var v01Fooling = map[string]bool{"ts": true, "md5sig": true, "badseq": true}

// v01L7 are the --filter-l7 names of winws (nfqws.c parse_l7_list). winws2
// knows them too (protocol.c l7proto_name). Both engines compare with case.
var v01L7 = map[string]bool{
	"http": true, "tls": true, "quic": true, "wireguard": true,
	"dht": true, "discord": true, "stun": true, "unknown": true,
}

// validate checks the spec. The rules are the same for both engines. Names
// and path prefixes are case-sensitive.
func (s *V01Spec) validate() error {
	if s.WF == nil {
		return errors.New("Strategy JSON has no wf.")
	}
	if len(s.Profiles) == 0 {
		return errors.New("Strategy has no profiles.")
	}
	for _, it := range append(append([]string(nil), s.WF.TCP...), s.WF.UDP...) {
		if !isBlank(it) {
			if err := checkPortText("wf", it); err != nil {
				return err
			}
		}
	}
	for i := range s.Profiles {
		if err := s.Profiles[i].validate(); err != nil {
			return s.at(i, err)
		}
	}
	return nil
}

func (pr *V01Profile) validate() error {
	switch {
	case pr.isLua():
		// A lua rule has no desync fields: applyAction does not fill them.
		if len(pr.Desync) > 0 {
			return errors.New("lua rule cannot have desync attacks")
		}
		if pr.AnyProtocol {
			return errors.New("lua rule cannot have anyProtocol. Use the payload all in a block")
		}
		if err := validateLua(pr.lua); err != nil {
			return err
		}
	case len(pr.Desync) == 0:
		return errors.New("Strategy profile has no desync attacks.")
	}
	for _, d := range pr.Desync {
		if _, ok := v01Attacks[d]; !ok {
			return fmt.Errorf("Unknown desync attack '%s'.", d)
		}
	}
	for _, f := range pr.Fooling {
		if !v01Fooling[f] {
			return fmt.Errorf("Unknown fooling '%s'.", f)
		}
	}
	if pr.TTL != nil && (*pr.TTL < 1 || *pr.TTL > 255) {
		return errors.New("ttl must be an integer from 1 to 255.")
	}
	// winws rejects repeats out of 1..1024 (nfqws.c).
	if pr.Repeats != nil && (*pr.Repeats < 1 || *pr.Repeats > 1024) {
		return errors.New("repeats must be an integer from 1 to 1024.")
	}
	if pr.Seqovl != nil && *pr.Seqovl < 0 {
		return errors.New("seqovl must be 0 or more.")
	}
	if pr.BadseqIncrement != nil && *pr.BadseqIncrement < 0 {
		return errors.New("badseqIncrement must be 0 or more.")
	}
	if pr.Cutoff != "" && pr.Cutoff != "none" {
		if _, ok := matchCutoffN(pr.Cutoff); !ok {
			return fmt.Errorf("cutoff must be nN or none: %s", pr.Cutoff)
		}
	}
	if pr.L7 != "" {
		for _, n := range strings.Split(pr.L7, ",") {
			if !v01L7[n] {
				return fmt.Errorf("Unknown l7 '%s'.", n)
			}
		}
		// The winws2 build has one payload group for quic and one for tls.
		if pr.hasL7("quic") && pr.hasL7("tls") {
			return errors.New("l7 cannot have both quic and tls.")
		}
	}
	for _, l := range []struct {
		field string
		refs  StringList
	}{
		{"hostlist", pr.Hostlist}, {"hostlistExclude", pr.HostlistExclude},
		{"ipset", pr.Ipset}, {"ipsetExclude", pr.IpsetExclude},
	} {
		for _, ref := range l.refs {
			if err := checkFileRef(l.field, ref); err != nil {
				return err
			}
		}
	}
	for _, l := range []struct {
		field string
		list  StringList
	}{{"domains", pr.HostlistDomains}, {"excludeDomains", pr.HostlistExcludeDomains}} {
		for _, d := range l.list {
			if isBlank(d) {
				return errors.New("Domain list has an empty item.")
			}
			if err := checkChars(l.field, d, reDomain, "A-Z, a-z, 0-9, _ . and -"); err != nil {
				return err
			}
		}
	}
	if pr.SeqovlPattern != "" && !isSafeFileRef(pr.SeqovlPattern) {
		return fmt.Errorf("seqovlPattern must be a %s path: %s. %s", refPrefixText, pr.SeqovlPattern, refNameText)
	}
	for _, d := range v01FakeSlots {
		for _, ref := range d.get(&pr.Fake).Refs {
			if !isFakeValue(ref) {
				return fmt.Errorf("Fake value is not valid: '%s'. Use !, 0x<hex> or a %s path. %s", ref, refPrefixText, refNameText)
			}
		}
	}
	return pr.validateText()
}

// validateText checks the free strings of the profile that go into the
// argv. Each field has a set of allowed characters (chars.go). A space, a
// quote or ":" in a value can add an engine arg or a Lua arg.
func (pr *V01Profile) validateText() error {
	for _, f := range []struct {
		field, value string
		re           *regexp.Regexp
		allowed      string
	}{
		{"tlsMod", pr.TLSMod, reTLSMod, "A-Z, a-z, 0-9, _ . , = and -"},
		{"ipId", pr.IPID, reIPID, "A-Z, a-z, 0-9 and _"},
		{"hostfakesplitMod", pr.HostfakesplitMod, reHostfakesplitMod, "host=<domain> and altorder=0-3, with commas"},
		{"splitPos", pr.SplitPos, reSplitPos, "A-Z, a-z, 0-9, _ . , + and -"},
	} {
		if f.value == "" {
			continue
		}
		if err := checkChars(f.field, f.value, f.re, f.allowed); err != nil {
			return err
		}
	}
	if pr.FakedsplitPattern != "" && !isHexRef(pr.FakedsplitPattern) && !isSafeFileRef(pr.FakedsplitPattern) {
		return fmt.Errorf("fakedsplitPattern must be 0x<hex> or a %s path: %s. %s", refPrefixText, pr.FakedsplitPattern, refNameText)
	}
	// luaPayload goes only into the winws2 argv. The winws2 build checks it
	// (luaPayloadArgs), so a strategy with a bad luaPayload stays usable on
	// winws.
	if pr.Payload != "" && !matchLuaPayload(pr.Payload) {
		return errors.New("payload must contain comma-separated payload names.")
	}
	if pr.L3 != "" && !reL3.MatchString(pr.L3) {
		return fmt.Errorf("l3 must be ipv4, ipv6 or both, with a comma: %q", pr.L3)
	}
	if pr.TCP != "" {
		if err := checkPortText("tcp", pr.TCP); err != nil {
			return err
		}
	}
	if pr.UDP != "" {
		return checkPortText("udp", pr.UDP)
	}
	return nil
}

// hasL7 tells if the l7 list has the name.
func (pr *V01Profile) hasL7(name string) bool {
	for _, n := range strings.Split(pr.L7, ",") {
		if n == name {
			return true
		}
	}
	return false
}

// isFakeValue tells if ref is "!", 0x<hex> or a prefixed path with a safe
// file name (refNameOK).
func isFakeValue(ref string) bool {
	if ref == "!" || isHexRef(ref) {
		return true
	}
	return isSafeFileRef(ref)
}

// isHexRef tells if ref is 0x and hex digits.
func isHexRef(ref string) bool {
	return strings.HasPrefix(ref, "0x") && isHex(ref[2:])
}
