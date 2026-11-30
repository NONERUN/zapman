package update

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Clean removes the files of the old versions from the zapman folder root.
// Call it at the start of zapman with the version of the build.
//
// The old versions are the manifests in root with an other name than the
// manifest of version. Clean deletes each file of an old manifest that the
// manifest of version does not have, but only when the file has the content
// of an old manifest: a file that the user changed stays (Report.Kept). When
// all deletes are done, it deletes the old manifests; after an error they
// stay, and the next start tries again. It also deletes OldExeName.
//
// After an update that did not end (root has its backup folder), Clean
// does nothing and gives an error: the files of the backup and OldExeName
// can be the only copy of the old version.
//
// When root has no manifest of version (for example a build of "go run"),
// Clean does nothing: then it cannot know the files of the version.
func Clean(root, version string) (*Report, error) {
	r := &Report{}
	name, err := ManifestName(version)
	if err != nil {
		return r, nil //nolint:nilerr // a build without a version has no manifest.
	}
	cur, err := Load(filepath.Join(root, name))
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if err := checkBackup(root); err != nil {
		return r, err
	}
	ms, paths, lerr := loadManifests(root)
	var (
		olds     []*Manifest
		oldPaths []string
	)
	for i, p := range paths {
		if !strings.EqualFold(filepath.Base(p), name) {
			olds = append(olds, ms[i])
			oldPaths = append(oldPaths, p)
		}
	}
	errs := []error{lerr, removeOldExe(root)}
	if len(olds) == 0 {
		return r, errors.Join(errs...)
	}
	pl, err := makePlan(root, cur, olds, false)
	if err != nil {
		return r, errors.Join(append(errs, err)...)
	}
	r.Kept = pl.keep
	failed := false
	for _, p := range pl.del {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(p))); err != nil {
			errs = append(errs, fmt.Errorf("remove %s: %w", p, err))
			failed = true
			continue
		}
		r.Deleted = append(r.Deleted, p)
	}
	removeEmptyDirs(root, r.Deleted)
	if !failed {
		for _, p := range oldPaths {
			if err := os.Remove(p); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return r, errors.Join(errs...)
}
