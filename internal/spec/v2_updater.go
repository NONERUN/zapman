package spec

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// UpdaterLogIPs is the kind of the list updater that reads IP addresses
// from a log file of the game and adds them to a user list of the game.
const UpdaterLogIPs = "log-ips"

// gameUpdaters are the known values of Updater.Kind.
var gameUpdaters = map[string]bool{UpdaterLogIPs: true}

// UpdaterDirs are the folders that Updater.File can start with when it has
// no Process. All of them are in the user profile.
var UpdaterDirs = []string{"%LOCALAPPDATA%", "%APPDATA%", "%USERPROFILE%"}

// Updater is the list updater of a game module (GameFile.Updater). The
// tray runs it while the game module is on. It only reads a file of the
// user and writes only to a user list of the same game module. It does not
// use the network.
type Updater struct {
	Kind    string   `json:"kind" doc:"the kind of the updater: log-ips" schema:"required,enum=updater"`
	Process string   `json:"process,omitempty" doc:"log-ips: the exe name of the game; file is in the folder of the exe of the process that runs" schema:"pattern=exe"`
	File    string   `json:"file" doc:"log-ips: the log file: a path in the folder of process, or with no process a path that starts with %LOCALAPPDATA%, %APPDATA% or %USERPROFILE%; no .." schema:"required,pattern=text"`
	Pattern string   `json:"pattern" doc:"log-ips: an RE2 regexp with the group (?P<ip>...) and, for ports, the group (?P<port>...)" schema:"required,pattern=text"`
	Ports   []string `json:"ports,omitempty" doc:"log-ips: only the addresses with these ports: N or N-M" schema:"pattern=portrange"`
	List    string   `json:"list" doc:"log-ips: a bundle in lists of this game with one user: ipset; the addresses go to that list" schema:"required,pattern=name"`
}

// Regexp compiles Pattern. It gives the indexes of the groups ip and port;
// port is -1 when the pattern has no group port.
func (u *Updater) Regexp() (re *regexp.Regexp, ip, port int, err error) {
	re, err = regexp.Compile(u.Pattern)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("pattern: %w", err)
	}
	ip = re.SubexpIndex("ip")
	if ip < 0 {
		return nil, 0, 0, errors.New("pattern: the group (?P<ip>...) is missing")
	}
	return re, ip, re.SubexpIndex("port"), nil
}

// PortRanges gives Ports as ranges [N, M]. A port N is [N, N].
func (u *Updater) PortRanges() ([][2]int, error) {
	out := make([][2]int, 0, len(u.Ports))
	for _, p := range u.Ports {
		if !isPortItem(p) {
			return nil, fmt.Errorf("ports: port must be N or N-M: %q", p)
		}
		lo, hi, rng := strings.Cut(p, "-")
		a, _ := portNumber(lo)
		b := a
		if rng {
			b, _ = portNumber(hi)
		}
		out = append(out, [2]int{a, b})
	}
	return out, nil
}

// FilePath splits File. dir is the folder of UpdaterDirs that File starts
// with, or "" when the updater has Process. parts are the names of the
// path after dir.
func (u *Updater) FilePath() (dir string, parts []string, err error) {
	parts = strings.FieldsFunc(u.File, func(r rune) bool { return r == '/' || r == '\\' })
	if u.Process == "" {
		if len(parts) == 0 || !slices.Contains(UpdaterDirs, parts[0]) {
			return "", nil, fmt.Errorf("file: with no process, the path must start with %s", strings.Join(UpdaterDirs, ", "))
		}
		dir, parts = parts[0], parts[1:]
	}
	if len(parts) == 0 {
		return "", nil, errors.New("file: the file name is missing")
	}
	if strings.HasPrefix(u.File, "/") || strings.HasPrefix(u.File, `\`) {
		return "", nil, fmt.Errorf("file: the path must not be absolute: %q", u.File)
	}
	for _, p := range parts {
		if p == "." || p == ".." || strings.ContainsAny(p, `:%*?"<>|`) {
			return "", nil, fmt.Errorf("file: bad part %q in %q", p, u.File)
		}
	}
	return dir, parts, nil
}

// UpdaterLists gives the user list of the bundle Updater.List (the name
// after user:) and the lists: lists of the same bundle (the names after
// lists:). The updater adds an address only when none of them has it.
// The game must have an updater.
func (g *Game) UpdaterLists() (user string, stock []string) {
	for _, r := range g.Lists[g.Updater.List].Ipset {
		if name, ok := strings.CutPrefix(r, PrefixUser); ok {
			user = name
		} else if name, ok := strings.CutPrefix(r, PrefixLists); ok {
			stock = append(stock, name)
		}
	}
	return user, stock
}

// checkUpdater checks the updater of the game g.
func checkUpdater(g *Game) error {
	u := g.Updater
	if !gameUpdaters[u.Kind] {
		return fmt.Errorf("unknown updater %q", u.Kind)
	}
	if u.Process != "" && !isExeName(u.Process) {
		return fmt.Errorf("process: %q is not a name of an .exe file", u.Process)
	}
	if _, _, err := u.FilePath(); err != nil {
		return err
	}
	_, _, port, err := u.Regexp()
	if err != nil {
		return err
	}
	if _, err := u.PortRanges(); err != nil {
		return err
	}
	if len(u.Ports) > 0 && port < 0 {
		return errors.New("pattern: ports needs the group (?P<port>...)")
	}
	b, ok := g.Lists[u.List]
	if !ok {
		return fmt.Errorf("list: %q is not a bundle of this game", u.List)
	}
	n := 0
	for _, r := range b.Ipset {
		if strings.HasPrefix(r, PrefixUser) {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("list: bundle %q must have one user: ipset, not %d", u.List, n)
	}
	return nil
}

// isExeName tells if s is a file name (no folder) that ends with .exe.
func isExeName(s string) bool {
	return len(s) > len(".exe") && strings.EqualFold(s[len(s)-4:], ".exe") &&
		!strings.ContainsAny(s, `/\:%*?"<>|`) && !strings.HasPrefix(s, ".")
}
