package update

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// ExeName is the file name of the zapman exe.
	ExeName = "zapman.exe"
	// OldExeName is the name of the old exe after Install. The old process
	// can run from it; Clean removes it at the next start.
	OldExeName = ExeName + ".old"
	// binDir is the folder of the engine files. The engine processes and the
	// WinDivert driver use them.
	binDir = "bin"
)

// Report tells what Clean or Install did. The paths are paths of the
// manifests, with "/".
type Report struct {
	// Written are the files that Install wrote.
	Written []string
	// Deleted are the files of the old version that are not in the new
	// version.
	Deleted []string
	// Kept are the files that the user changed: Install does not write a
	// changed file of bin, and no function deletes a changed old file.
	Kept []string
	// Stopped tells that Install stopped the engines, because files of bin
	// changed.
	Stopped bool
}

// plan is what to change in a folder.
type plan struct {
	write []string
	del   []string
	keep  []string
}

// index is a manifest with lower-case keys: Windows paths do not have case.
type index map[string]string

func indexOf(m *Manifest) index {
	ix := make(index, len(m.Files))
	for p, sum := range m.Files {
		ix[strings.ToLower(p)] = sum
	}
	return ix
}

// stock tells if sum is the hash of p in an old manifest.
func stock(olds []index, p, sum string) bool {
	k := strings.ToLower(p)
	return slices.ContainsFunc(olds, func(ix index) bool { return ix[k] == sum })
}

// inBin tells if the path of a manifest is in bin.
func inBin(p string) bool {
	return strings.EqualFold(strings.SplitN(p, "/", 2)[0], binDir)
}

// makePlan compares the folder root with the manifest cur and the old
// manifests. With writes, it gives the files of cur that root must get:
// the missing files and the files with an other content. A file of bin
// that is not the file of an old manifest is a file of the user: it stays.
// Without old manifests nothing tells a file of the user from an old stock
// file, so the files of bin are written.
// The files of the old manifests that are not in cur are deleted, but only
// when they have the content of an old manifest.
func makePlan(root string, cur *Manifest, olds []*Manifest, writes bool) (*plan, error) {
	var pl plan
	ixs := make([]index, 0, len(olds))
	for _, m := range olds {
		ixs = append(ixs, indexOf(m))
	}
	if writes {
		for _, p := range sortedKeys(cur.Files) {
			disk, err := fileSHA256At(root, p)
			if err != nil {
				return nil, err
			}
			switch {
			case disk == cur.Files[p]:
			case inBin(p) && disk != "" && len(ixs) > 0 && !stock(ixs, p, disk):
				pl.keep = append(pl.keep, p)
			default:
				pl.write = append(pl.write, p)
			}
		}
	}
	now := indexOf(cur)
	done := map[string]bool{}
	for _, m := range olds {
		for _, p := range sortedKeys(m.Files) {
			k := strings.ToLower(p)
			if _, ok := now[k]; ok || done[k] {
				continue
			}
			done[k] = true
			disk, err := fileSHA256At(root, p)
			if err != nil {
				return nil, err
			}
			switch {
			case disk == "":
			case stock(ixs, p, disk):
				pl.del = append(pl.del, p)
			default:
				pl.keep = append(pl.keep, p)
			}
		}
	}
	slices.Sort(pl.keep)
	return &pl, nil
}

// fileSHA256At gives the SHA256 of the file of the manifest path p in root.
// It gives "" when no file is at p: the path is missing, a folder is at p,
// or a file is at a folder of p (the old version had a file with the name
// of a new folder). A link or a junction at p or at a folder of p is an
// error: the update runs as administrator and must not change the files
// that a link points to.
func fileSHA256At(root, p string) (string, error) {
	cur := root
	parts := strings.Split(p, "/")
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return "", fmt.Errorf("%s: a link or a junction; the update does not change files through it", cur)
		}
		if i < len(parts)-1 && !fi.IsDir() {
			return "", nil
		}
		if i == len(parts)-1 && !fi.Mode().IsRegular() {
			return "", nil
		}
	}
	return diskSHA256(cur)
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// loadManifests reads the manifests in the root of dir. It gives the
// manifests that it could read with their paths, and the errors of the
// others.
func loadManifests(dir string) ([]*Manifest, []string, error) {
	paths, err := manifests(dir)
	if err != nil {
		return nil, nil, err
	}
	var (
		ms   []*Manifest
		ok   []string
		errs []error
	)
	for _, p := range paths {
		m, err := Load(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ms = append(ms, m)
		ok = append(ok, p)
	}
	return ms, ok, errors.Join(errs...)
}

// removeEmptyDirs removes the folders of the deleted files that are empty
// now, up to root (root stays).
func removeEmptyDirs(root string, deleted []string) {
	var dirs []string
	for _, p := range deleted {
		for d := filepath.Dir(filepath.FromSlash(p)); d != "."; d = filepath.Dir(d) {
			if !slices.Contains(dirs, d) {
				dirs = append(dirs, d)
			}
		}
	}
	// A longer path is deeper: remove it first.
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) })
	for _, d := range dirs {
		// A new version can have a file at the path of an old folder.
		if fi, err := os.Lstat(filepath.Join(root, d)); err == nil && fi.IsDir() {
			_ = os.Remove(filepath.Join(root, d)) // a folder that is not empty stays.
		}
	}
}

// removeOldExe removes OldExeName. A missing file is not an error.
func removeOldExe(root string) error {
	err := os.Remove(filepath.Join(root, OldExeName))
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("remove %s: %w", OldExeName, err)
}
