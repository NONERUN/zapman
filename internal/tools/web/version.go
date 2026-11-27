package web

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// ErrNoVersion is the error when the answer of GitHub has no version tag.
var ErrNoVersion = errors.New("the answer of GitHub has no version tag")

// NormalizeVersion is ConvertTo-ZapmanVersion: the first line of text
// without spaces, with a "v" in front (a "V" becomes "v"). Empty text
// gives "".
func NormalizeVersion(text string) string {
	t := strings.TrimSpace(text)
	if t == "" {
		return ""
	}
	t, _, _ = strings.Cut(t, "\n")
	t = strings.TrimSpace(t)
	if t[0] == 'v' || t[0] == 'V' {
		return "v" + t[1:]
	}
	return "v" + t
}

var versionRE = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// ParseVersion gives the three numbers of the tag (after NormalizeVersion),
// or false when the tag is not vMAJOR.MINOR.PATCH.
func ParseVersion(tag string) ([3]int, bool) {
	var n [3]int
	m := versionRE.FindStringSubmatch(NormalizeVersion(tag))
	if m == nil {
		return n, false
	}
	for i := range n {
		v, err := strconv.Atoi(m[i+1])
		if err != nil {
			return n, false
		}
		n[i] = v
	}
	return n, true
}
