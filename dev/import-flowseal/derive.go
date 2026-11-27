package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/NONERUN/zapman/internal/spec"
)

// Our strategy files have two additions to the Flowseal .bat files (from
// v0.1). winws2 needs them, and for winws they do not change the result:
//
//   - --filter-l7 or a winws2 --payload group on each target with no
//     --filter-l7 and no --dpi-desync-any-protocol, so that winws2 can find
//     the payload type. winws without any-protocol changes only the payload
//     types of the table below, so the added --filter-l7 removes nothing.
//     A TCP target with port 80 and no fake.http gets only the --payload
//     group: winws changes HTTP there too, with its stock HTTP fake, and
//     --filter-l7=tls would remove HTTP from the profile. The --payload group
//     is not in the winws argv, so the winws argv is the .bat argv. The form
//     is the form of the zapret2 .bat files of Flowseal.
//   - --dpi-desync-fake-tls=! (the stock hello) in a profile with
//     --dpi-desync-fake-tls-mod, no --dpi-desync-fake-tls and no
//     --dpi-desync-any-protocol. winws uses the stock hello in this profile
//     implicitly; winws2 has no implicit TLS fake. A profile with
//     --dpi-desync-any-protocol gets no stock hello: it is for all
//     payloads, and the hello would go to them (the Game Filter profiles).
//
// The importer derives the additions with the rules below. It adds them to
// the rules, and it adds the derived winws args to the .bat argv before the
// compare. A target that fits no l7 rule is an error.

// l7Rule is one rule of the derived --filter-l7 or --payload group.
//
//	Filter        Ports                              Fake HTTP  --filter-l7  winws2 --payload
//	--filter-udp  443                                -          quic         -
//	--filter-tcp  443, 2053, 2083, 2087, 2096, 8443  no         tls          -
//	              (any of them)
//	--filter-tcp  the same and 80, with 80           no         -            tls_client_hello,http_req
//	--filter-tcp  the same and 80, with 80           yes        tls,http     -
type l7Rule struct {
	udp      bool            // the rule is for --filter-udp, else --filter-tcp
	ports    map[string]bool // each port of the filter must be in ports
	need     string          // a port that the filter must have; empty: none
	fakeHTTP bool            // the action must have fake.http (TCP only)
	l7       []string        // the --filter-l7 names; empty: use payload
	payload  string          // the winws2 --payload group when l7 is empty
}

// tlsPorts are the TCP ports of the TLS targets of Flowseal.
var tlsPorts = map[string]bool{"443": true, "2053": true, "2083": true, "2087": true, "2096": true, "8443": true}

// webPorts are the TCP ports of the TLS and HTTP targets of Flowseal.
var webPorts = map[string]bool{"80": true, "443": true, "2053": true, "2083": true, "2087": true, "2096": true, "8443": true}

// l7Rules is the table of the derived --filter-l7 and --payload groups.
var l7Rules = []l7Rule{
	{udp: true, ports: map[string]bool{"443": true}, l7: []string{"quic"}},
	{ports: tlsPorts, l7: []string{"tls"}},
	{ports: webPorts, need: "80", payload: "tls_client_hello,http_req"},
	{ports: webPorts, need: "80", fakeHTTP: true, l7: []string{"tls", "http"}},
}

// match tells if the rule is for the target and the fakes.
func (r l7Rule) match(t *spec.Target, f *spec.Fakes) bool {
	ports, other := t.TCP, t.UDP
	if r.udp {
		ports, other = t.UDP, t.TCP
	}
	if len(ports) == 0 || len(other) > 0 {
		return false
	}
	for _, p := range ports {
		if !r.ports[p] {
			return false
		}
	}
	if r.need != "" && !slices.Contains(ports, r.need) {
		return false
	}
	return r.udp || r.fakeHTTP == (len(f.HTTP) > 0)
}

// derive adds the derived additions to the target and the fakes. It gives
// the args that the additions add to the winws argv.
func derive(t *spec.Target, a *spec.Action, f *spec.Fakes) ([]arg, error) {
	if t.AnyProtocol {
		return nil, nil
	}
	var out []arg
	if len(t.L7) == 0 && t.Payload == "" {
		var found []l7Rule
		for _, r := range l7Rules {
			if r.match(t, f) {
				found = append(found, r)
			}
		}
		if len(found) != 1 {
			return nil, fmt.Errorf("%d rules of the derived --filter-l7 or --payload fit the target (--filter-tcp=%s --filter-udp=%s, fake http %v); one must fit",
				len(found), listText(t.TCP), listText(t.UDP), len(f.HTTP) > 0)
		}
		if r := found[0]; len(r.l7) == 0 {
			// Only winws2 uses the --payload group: no winws arg.
			t.Payload = r.payload
		} else {
			t.L7 = r.l7
			out = append(out, arg{Flag: "--filter-l7", Value: strings.Join(t.L7, ","), HasValue: true})
		}
	}
	if a.TLSMod != "" && len(f.TLS) == 0 {
		f.TLS = []string{"!"}
		out = append(out, arg{Flag: "--dpi-desync-fake-tls", Value: "!", HasValue: true})
	}
	return out, nil
}

// withDerived gives the .bat argv with the derived args. The stock hello
// goes before the first --dpi-desync-fake-tls-mod, as in the build.
func withDerived(a *argv, derived [][]arg) *argv {
	out := &argv{WFTCP: a.WFTCP, WFUDP: a.WFUDP}
	for i, g := range a.Groups {
		g = slices.Clone(g)
		for _, d := range derived[i] {
			at := len(g)
			if d.Flag == "--dpi-desync-fake-tls" {
				at = slices.IndexFunc(g, func(x arg) bool { return x.Flag == "--dpi-desync-fake-tls-mod" })
			}
			g = slices.Insert(g, at, d)
		}
		out.Groups = append(out.Groups, g)
	}
	return out
}
