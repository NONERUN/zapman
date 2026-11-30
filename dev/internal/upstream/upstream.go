// Package upstream finds the upstream tag of a Flowseal strategy: the
// first tag of Flowseal/zapret-discord-youtube that has the last change of
// the .bat file of the strategy.
//
// The dev tools use this package. The product does not use it.
package upstream

import (
	"errors"
	"fmt"
	"os/exec"
	"path"
	"sort"
	"strings"

	"github.com/NONERUN/zapman/internal/spec"
)

// refs are the git refs of the upstream, one for each origin with an
// upstream. The zapret1 .bat files of flowseal-z1/ are in the branch
// zapret1. The zapret2 .bat files of flowseal-z2/ are in the branch main;
// the ref is the tag 2.0.0-rc2 (the last release), because main can have changes that are not
// in a release yet.
var refs = map[spec.Origin]string{
	spec.OriginFlowsealZ1: "upstream/zapret1",
	spec.OriginFlowsealZ2: "2.0.0-rc2",
}

// Ref gives the git ref of the upstream branch of the origin.
func Ref(o spec.Origin) (string, error) {
	ref, ok := refs[o]
	if !ok {
		return "", fmt.Errorf("origin %q has no upstream", o)
	}
	return ref, nil
}

// ErrNoBat tells that the ref has no commit that changes the .bat file.
var ErrNoBat = errors.New("no .bat upstream")

// ErrNoTag tells that no upstream tag has the last change of the .bat file
// yet.
var ErrNoTag = errors.New("no upstream tag has the last change")

// Repo is a git repository with the upstream ref.
type Repo struct {
	Dir string // git folder; empty: the current folder
	Ref string // upstream ref or tag; must not be empty (see Ref)
}

// Tag gives the upstream tag of the strategy name and the last commit that
// changes <name>.bat in the ref. The tag is the first tag by creator date
// that has the commit and that is in the ref. A tag that is not in the
// ref (for example a zapman release tag) is not an upstream tag.
func (r Repo) Tag(name string) (tag, commit string, err error) {
	ref := r.ref()
	commit, err = r.git("log", "-1", "--format=%H", ref, "--", name+".bat")
	if err != nil {
		return "", "", err
	}
	if commit == "" {
		return "", "", ErrNoBat
	}
	out, err := r.git("tag", "--contains", commit, "--merged", ref, "--sort=creatordate")
	if err != nil {
		return "", commit, err
	}
	if out == "" {
		return "", commit, ErrNoTag
	}
	tag, _, _ = strings.Cut(out, "\n")
	return strings.TrimSpace(tag), commit, nil
}

// ref gives r.Ref. An empty Ref is a bug of the caller.
func (r Repo) ref() string {
	if r.Ref == "" {
		panic("upstream: Repo.Ref is empty")
	}
	return r.Ref
}

// Bats gives the strategy names of the general*.bat files in the root of
// the ref, sorted. A name has no .bat extension.
func (r Repo) Bats() ([]string, error) {
	// ls-tree has no glob pathspecs: list the root and select the names.
	out, err := r.git("ls-tree", "--name-only", r.ref())
	if err != nil {
		return nil, err
	}
	var names []string
	// Names have spaces: read the lines.
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if ok, _ := path.Match("general*.bat", line); !ok {
			continue
		}
		names = append(names, strings.TrimSuffix(line, ".bat"))
	}
	sort.Strings(names)
	return names, nil
}

// Files gives the names of the files in the folder dir (a path with /) of
// the ref, sorted. A folder that is not in the ref is an error.
func (r Repo) Files(dir string) ([]string, error) {
	out, err := r.git("ls-tree", "--name-only", r.ref()+":"+dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	sort.Strings(names)
	return names, nil
}

// Show gives the bytes of the file (a path with /) in the ref.
func (r Repo) Show(file string) ([]byte, error) {
	args := []string{"show", r.ref() + ":" + file}
	if r.Dir != "" {
		args = append([]string{"-C", r.Dir}, args...)
	}
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil, gitError(args, err)
	}
	return out, nil
}

// git runs git in r.Dir and gives the output without the last line break.
func (r Repo) git(args ...string) (string, error) {
	if r.Dir != "" {
		args = append([]string{"-C", r.Dir}, args...)
	}
	cmd := exec.Command("git", args...)
	out, err := cmd.Output()
	if err != nil {
		return "", gitError(args, err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// gitError gives the error of a git run with the stderr text of git.
func gitError(args []string, err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) && len(ee.Stderr) > 0 {
		return fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(ee.Stderr)))
	}
	return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
}
