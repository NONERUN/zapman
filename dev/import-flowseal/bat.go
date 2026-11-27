package main

import (
	"fmt"
	"regexp"
	"strings"
)

// The Game Filter variables of the Flowseal .bat files. service.bat sets
// them.
const (
	gfTCPVar = "%GameFilterTCP%"
	gfUDPVar = "%GameFilterUDP%"
)

// dp0 is the folder of the .bat file.
const dp0 = "%~dp0"

// batPrefixes are the path prefixes of the .bat files after the variables
// are expanded.
var batPrefixes = []prefix{{dp0 + `bin\`, "bin/"}, {dp0 + `lists\`, "lists/"}}

// setRe finds a line set "NAME=value".
var setRe = regexp.MustCompile(`(?i)^\s*set\s+"([A-Za-z_][A-Za-z0-9_]*)=([^"]*)"\s*$`)

// varRe finds a %NAME% variable.
var varRe = regexp.MustCompile(`%[A-Za-z_][A-Za-z0-9_]*%`)

// The engines that a .bat file can start, and the origins of the importer
// for them.
const (
	exeWinws  = "winws.exe"
	exeWinws2 = "winws2.exe"
)

// parseBat gives the winws argv of a Flowseal .bat file of zapret1 (see
// batWords).
func parseBat(data []byte) (*argv, error) {
	words, err := batWords(data, exeWinws)
	if err != nil {
		return nil, err
	}
	return parseArgs(words, batPrefixes)
}

// batWords gives the args of the one line of a Flowseal .bat file that
// starts exe (winws.exe or winws2.exe). It joins the lines that end with ^
// and expands the variables of the set lines. An empty line after a line
// with ^ continues the line: cmd reads it as a space, and the zapret2 .bat
// files have such lines between the arg groups. %~dp0, %GameFilterTCP% and
// %GameFilterUDP% stay in the args. Another variable in the args is an
// error. A line that starts the other engine is an error.
func batWords(data []byte, exe string) ([]string, error) {
	other := exeWinws2
	if exe == exeWinws2 {
		other = exeWinws
	}
	text := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var lines []string
	cur := ""
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimRight(l, " \t")
		if strings.HasSuffix(t, "^") {
			cur += strings.TrimSuffix(t, "^") + " "
			continue
		}
		if cur != "" && t == "" {
			continue
		}
		lines = append(lines, cur+l)
		cur = ""
	}
	if cur != "" {
		lines = append(lines, cur)
	}

	vars := map[string]string{}
	var words []string
	found := 0
	for _, l := range lines {
		if m := setRe.FindStringSubmatch(l); m != nil {
			v, err := expand(m[2], vars)
			if err != nil {
				return nil, fmt.Errorf("set %s: %w", m[1], err)
			}
			vars[strings.ToUpper(m[1])] = v
			continue
		}
		ws := splitWords(l)
		for i, w := range ws {
			x, err := expand(batWord(w), vars)
			if err != nil {
				continue
			}
			low := strings.ToLower(x)
			if isExe(low, other) {
				return nil, fmt.Errorf("the .bat file starts %s: the importer reads %s for this origin", other, exe)
			}
			if !isExe(low, exe) {
				continue
			}
			found++
			for _, a := range ws[i+1:] {
				v, err := expand(batWord(a), vars)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", a, err)
				}
				words = append(words, v)
			}
			break
		}
	}
	switch {
	case found == 0:
		return nil, fmt.Errorf("no line starts %s", exe)
	case found > 1:
		return nil, fmt.Errorf("%d lines start %s; only one is supported", found, exe)
	}
	return words, nil
}

// isExe tells if the word (in lower case) is the file exe or a path to it.
func isExe(low, exe string) bool {
	return low == exe || strings.HasSuffix(low, `\`+exe)
}

// batWord removes the double quotes of a word. Out of quotes, ^ escapes
// the next character: cmd removes the ^ (for example ^! gives !).
func batWord(w string) string {
	var b strings.Builder
	quoted, esc := false, false
	for _, r := range w {
		switch {
		case esc:
			b.WriteRune(r)
			esc = false
		case r == '"':
			quoted = !quoted
		case r == '^' && !quoted:
			esc = true
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// expand replaces the variables of vars in s (with no case). %~dp0 and the
// Game Filter variables stay. Another variable is an error.
func expand(s string, vars map[string]string) (string, error) {
	var bad string
	out := varRe.ReplaceAllStringFunc(s, func(v string) string {
		if strings.EqualFold(v, gfTCPVar) || strings.EqualFold(v, gfUDPVar) {
			return v
		}
		if x, ok := vars[strings.ToUpper(strings.Trim(v, "%"))]; ok {
			return x
		}
		if bad == "" {
			bad = v
		}
		return v
	})
	if bad != "" {
		return "", fmt.Errorf("unknown variable %s", bad)
	}
	// %~dp0 is not a %NAME% variable; other %~ forms are not supported.
	if strings.Contains(strings.ReplaceAll(out, dp0, ""), "%~") {
		return "", fmt.Errorf("unknown variable in %q", out)
	}
	return out, nil
}
