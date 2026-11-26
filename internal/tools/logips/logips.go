// Package logips is the list updater "log-ips" of the game modules (see
// spec.Updater). It reads the addresses of the game servers from a log
// file of the game and adds them to a user list of the game. The game
// module sky uses it for Sky.log.
//
// The PowerShell version (Update-ZapmanSkyIpList in tag v0.1.1) did the
// same for Sky only. This version keeps the lines of the list, also the
// comments, and adds only the new addresses at the end.
package logips

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/NONERUN/zapman/internal/spec"
	"github.com/NONERUN/zapman/internal/tools/web"
)

// Updater is a compiled spec.Updater of the kind log-ips.
type Updater struct {
	process  string
	dir      string
	parts    []string
	re       *regexp.Regexp
	ip, port int
	ports    [][2]int
}

// New compiles the updater u. The catalog checks u, so an error here is
// a bug or a changed catalog.
func New(u *spec.Updater) (*Updater, error) {
	if u.Kind != spec.UpdaterLogIPs {
		return nil, fmt.Errorf("unknown updater %q", u.Kind)
	}
	dir, parts, err := u.FilePath()
	if err != nil {
		return nil, err
	}
	re, ip, port, err := u.Regexp()
	if err != nil {
		return nil, err
	}
	ports, err := u.PortRanges()
	if err != nil {
		return nil, err
	}
	return &Updater{process: u.Process, dir: dir, parts: parts, re: re, ip: ip, port: port, ports: ports}, nil
}

// Find gives the path of the log file. It gives "" when the log is not
// available: the process does not run, or the file is missing. findExe
// gives the path of the exe of a process that runs, or "" (see FindExe).
func (u *Updater) Find(findExe func(name string) (string, error)) (string, error) {
	var base string
	if u.process != "" {
		exe, err := findExe(u.process)
		if err != nil || exe == "" {
			return "", err
		}
		base = filepath.Dir(exe)
	} else {
		base = os.Getenv(strings.Trim(u.dir, "%"))
		if base == "" {
			return "", nil
		}
	}
	path := filepath.Join(append([]string{base}, u.parts...)...)
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", nil
	}
	return path, nil
}

// Stamp identifies a version of the log file. When the stamp did not
// change, the log has no new lines.
type Stamp struct {
	Path    string
	ModTime time.Time
	Size    int64
}

// StampOf gives the stamp of the file at path.
func StampOf(path string) (Stamp, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return Stamp{}, err
	}
	return Stamp{Path: path, ModTime: fi.ModTime(), Size: fi.Size()}, nil
}

// Addrs reads the log at path. It gives the public addresses that the
// pattern finds, with a port of the updater, with no duplicates, in the
// order of the log.
//
// os.Open lets other processes read and write the file: the game keeps
// the log open while it runs.
func (u *Updater) Addrs(path string) ([]netip.Addr, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // a close of a file that was only read.
	var out []netip.Addr
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		for _, m := range u.re.FindAllStringSubmatch(sc.Text(), -1) {
			port := ""
			if u.port >= 0 {
				port = m[u.port]
			}
			a, ok := u.addr(m[u.ip], port)
			if ok && !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return out, nil
}

// addr gives the address when it is a public address and the port is in
// the ports of the updater.
func (u *Updater) addr(ip, port string) (netip.Addr, bool) {
	if len(u.ports) > 0 {
		p, err := strconv.Atoi(port)
		if err != nil || !slices.ContainsFunc(u.ports, func(r [2]int) bool { return p >= r[0] && p <= r[1] }) {
			return netip.Addr{}, false
		}
	}
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Zone() != "" {
		return netip.Addr{}, false
	}
	a = a.Unmap()
	// 0.0.0.0/8, 224.0.0.0/4 and 240.0.0.0/4 are not addresses of hosts.
	if a.Is4() {
		if b := a.As4()[0]; b == 0 || b >= 224 {
			return netip.Addr{}, false
		}
	}
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return netip.Addr{}, false
	}
	return a, true
}

// Merge adds each address that no list has to the list at path, as
// "<ip>/32" or "<ip>/128" at the end of the file. The other lists (for
// example the stock list) are only read; a list that is missing is empty.
// It writes the file only when it adds an address, with a temporary file
// and a rename. It gives the lines that it added.
func Merge(path string, addrs []netip.Addr, others ...string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	known := prefixes(data)
	for _, o := range others {
		b, err := os.ReadFile(o)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		known = append(known, prefixes(b)...)
	}
	var added []string
	for _, a := range addrs {
		if slices.ContainsFunc(known, func(p netip.Prefix) bool { return p.Contains(a) }) {
			continue
		}
		p := netip.PrefixFrom(a, a.BitLen())
		known = append(known, p)
		added = append(added, p.String())
	}
	if len(added) == 0 {
		return nil, nil
	}
	eol := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		eol = "\r\n"
	}
	var b bytes.Buffer
	b.Write(data)
	if len(data) > 0 && !bytes.HasSuffix(data, []byte("\n")) {
		b.WriteString(eol)
	}
	for _, s := range added {
		b.WriteString(s + eol)
	}
	if err := web.WriteFileAtomic(path, b.Bytes()); err != nil {
		return nil, fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return added, nil
}

// prefixes gives the addresses and the subnets of an ipset list. It
// ignores the comments and the lines that it cannot read.
func prefixes(data []byte) []netip.Prefix {
	var out []netip.Prefix
	for line := range strings.Lines(string(data)) {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if p, err := netip.ParsePrefix(line); err == nil {
			out = append(out, p.Masked())
		} else if a, err := netip.ParseAddr(line); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	return out
}
