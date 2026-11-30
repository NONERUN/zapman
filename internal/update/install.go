package update

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// FreeBin stops the processes that use the files of bin: the zapret
// service, the engine processes and the WinDivert driver. It gives a
// function that starts again what it stopped.
type FreeBin func() (restart func() error, err error)

const (
	// backupDir keeps the old files while Install runs. After an error,
	// Install moves them back.
	backupDir = ".update-backup"
	// newSuffix is the suffix of a new file before its rename.
	newSuffix = ".update-new"
)

// Install copies the new version in the folder src into the zapman folder
// root. src is a release folder: it has one manifest, and its files are
// the files of the manifest.
//
// Install writes only the files that are missing or have an other content.
// It deletes the old files as Clean does, and writes the new manifest. It
// calls freeBin only when a file of bin changes; a file of bin that the
// user changed stays (Report.Kept). The old zapman.exe gets the name
// OldExeName, because a running exe cannot be replaced. After an error,
// Install moves the old files back.
//
// root must be a zapman folder (it has zapman.exe) or an empty folder.
func Install(src, root string, freeBin FreeBin) (rep *Report, err error) {
	if src, err = filepath.Abs(src); err != nil {
		return nil, err
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Clean(src), filepath.Clean(root)) {
		return nil, errors.New("the new version is already in the zapman folder")
	}
	cur, curPath, err := sourceManifest(src)
	if err != nil {
		return nil, err
	}
	if err := CheckRoot(root); err != nil {
		return nil, err
	}
	olds, oldPaths, err := loadManifests(root)
	if err != nil {
		return nil, err
	}
	// After an update that did not end, OldExeName can be the old exe of the
	// backup. Thus check the backup before the old exe is removed.
	if err := checkBackup(root); err != nil {
		return nil, err
	}
	backup := filepath.Join(root, backupDir)
	if err := removeOldExe(root); err != nil {
		return nil, fmt.Errorf("%w: close the old zapman and try again", err)
	}
	pl, err := makePlan(root, cur, olds, true)
	if err != nil {
		return nil, err
	}

	rep = &Report{Kept: pl.keep}
	for _, p := range append(pl.write, pl.del...) {
		if inBin(p) {
			rep.Stopped = true
			break
		}
	}
	if rep.Stopped {
		restart, ferr := freeBin()
		if restart != nil {
			// err is the result of Install: the defer adds the error of restart.
			defer func() {
				if rerr := restart(); rerr != nil {
					err = errors.Join(err, fmt.Errorf("start the engines again: %w", rerr))
				}
			}()
		}
		if ferr != nil {
			return nil, fmt.Errorf("stop the engines: %w", ferr)
		}
	}

	tx := &txn{src: src, root: root, backup: backup}
	// The new manifest is a step of the transaction too: after an error the
	// folder has the old files and the old manifest.
	terr := tx.apply(pl)
	if terr == nil {
		terr = tx.write(filepath.Base(curPath))
	}
	if err := terr; err != nil {
		if rerr := tx.rollback(); rerr != nil {
			return nil, errors.Join(err, fmt.Errorf("move the old files back: %w; they are in %s", rerr, backup))
		}
		return nil, err
	}
	for _, p := range oldPaths {
		if !strings.EqualFold(filepath.Base(p), filepath.Base(curPath)) {
			_ = os.Remove(p) // Clean tries again at the start.
		}
	}
	_ = os.RemoveAll(backup) // the old files: Install does not need them now.
	rep.Written, rep.Deleted = pl.write, pl.del
	return rep, nil
}

// sourceManifest reads the manifest of the release folder src and checks
// the files of src. The manifest must have ExeName.
func sourceManifest(src string) (*Manifest, string, error) {
	paths, err := manifests(src)
	if err != nil {
		return nil, "", err
	}
	if len(paths) != 1 {
		return nil, "", fmt.Errorf("%s: a release folder has one manifest, not %d", src, len(paths))
	}
	m, err := Load(paths[0])
	if err != nil {
		return nil, "", err
	}
	// A folder without the exe is not zapman: after Install it cannot start.
	if _, ok := m.Files[ExeName]; !ok {
		return nil, "", fmt.Errorf("the release folder has no %s", ExeName)
	}
	for _, p := range sortedKeys(m.Files) {
		sum, err := FileSHA256(filepath.Join(src, filepath.FromSlash(p)))
		if err != nil {
			return nil, "", fmt.Errorf("the new version is not complete: %w", err)
		}
		if sum != m.Files[p] {
			return nil, "", fmt.Errorf("the new version is damaged: %s is not the file of the manifest", p)
		}
	}
	return m, paths[0], nil
}

// CheckRoot gives an error when root is not a zapman folder and not an
// empty folder. It prevents an update of a wrong folder. A folder with only
// DownloadDir is empty: a first install from DownloadDir puts the new
// version there before it runs.
func CheckRoot(root string) error {
	es, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	es = slices.DeleteFunc(es, func(e fs.DirEntry) bool { return strings.EqualFold(e.Name(), DownloadDir) })
	if len(es) == 0 {
		return nil
	}
	if fi, err := os.Stat(filepath.Join(root, ExeName)); err == nil && fi.Mode().IsRegular() {
		return nil
	}
	return fmt.Errorf("%s is not a zapman folder: it has no %s", root, ExeName)
}

// txn changes the files of root and keeps what it did for a rollback.
type txn struct {
	src, root, backup string
	done              []step
}

// step is a change of one file, or a new folder.
type step struct {
	p      string // path of the manifest, or path of the folder with "/"
	added  bool   // a new file is at p
	backed bool   // the old file is in the backup folder
	exe    bool   // the old file is OldExeName
	dir    bool   // the transaction made the folder p
}

// checkBackup gives an error when root has the backup folder of an update
// that did not end. Then OldExeName can be the only copy of the old exe:
// Install and Clean must not remove it.
func checkBackup(root string) error {
	backup := filepath.Join(root, backupDir)
	if _, err := os.Stat(backup); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: an update did not end; move its files back into the folder (%s is the old %s), or delete it", backup, OldExeName, ExeName)
	}
	return nil
}

func (t *txn) path(p string) string   { return filepath.Join(t.root, filepath.FromSlash(p)) }
func (t *txn) backed(p string) string { return filepath.Join(t.backup, filepath.FromSlash(p)) }

// apply does the deletes first, and then the writes. Thus a path can change
// from a file to a folder (or back) between two versions: the old file or
// the old folder goes away before the new one comes.
func (t *txn) apply(pl *plan) error {
	for _, p := range pl.del {
		if err := t.moveAway(&step{p: p}); err != nil {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	removeEmptyDirs(t.root, pl.del)
	for _, p := range pl.write {
		if err := t.write(p); err != nil {
			return err
		}
	}
	return nil
}

// write writes the file p of src: first to a temporary file, then the old
// file goes away and the new file gets its name.
func (t *txn) write(p string) error {
	dst := t.path(p)
	tmp := dst + newSuffix
	_ = os.Remove(tmp) // a file of an update that did not end.
	// The new folders are steps before the copy: after an error of the copy,
	// rollback removes them too.
	if err := t.mkdirAll(filepath.Dir(dst)); err != nil {
		return fmt.Errorf("write %s: %w", p, err)
	}
	if err := copyFile(filepath.Join(t.src, filepath.FromSlash(p)), tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write %s: %w", p, err)
	}
	s := step{p: p}
	if fi, err := os.Lstat(dst); err == nil {
		// A folder that is not empty after the deletes has files of the user.
		if fi.IsDir() {
			_ = os.Remove(tmp)
			return fmt.Errorf("replace %s: a folder with other files is at this path", p)
		}
		s.exe = strings.EqualFold(p, ExeName)
		if err := t.moveAway(&s); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("replace %s: %w", p, err)
		}
		// moveAway recorded the step.
		t.done = t.done[:len(t.done)-1]
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		if s.backed || s.exe {
			t.done = append(t.done, s)
		}
		return fmt.Errorf("replace %s: %w", p, err)
	}
	s.added = true
	t.done = append(t.done, s)
	return nil
}

// mkdirAll makes the folder d of root and its missing parent folders. It
// records each folder that it makes as a step.
func (t *txn) mkdirAll(d string) error {
	var missing []string
	for ; ; d = filepath.Dir(d) {
		_, err := os.Lstat(d)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		missing = append(missing, d)
		if filepath.Dir(d) == d {
			break
		}
	}
	// The parent folder first.
	for _, d := range slices.Backward(missing) {
		if err := os.Mkdir(d, 0o755); err != nil {
			return err
		}
		rel, err := filepath.Rel(t.root, d)
		if err != nil {
			return err
		}
		t.done = append(t.done, step{p: filepath.ToSlash(rel), dir: true})
	}
	return nil
}

// moveAway moves the file of s.p to the backup folder, or to OldExeName
// when s.exe, and records the step.
func (t *txn) moveAway(s *step) error {
	to := filepath.Join(t.root, OldExeName)
	if !s.exe {
		to = t.backed(s.p)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
	}
	if err := os.Rename(t.path(s.p), to); err != nil {
		return err
	}
	s.backed = !s.exe
	t.done = append(t.done, *s)
	return nil
}

// rollback undoes the steps, the last step first, and removes the backup
// folder when all old files are back.
func (t *txn) rollback() error {
	var errs []error
	for i := len(t.done) - 1; i >= 0; i-- {
		s := t.done[i]
		dst := t.path(s.p)
		if s.dir {
			// A new folder can be at the path of an old file. The steps after
			// the folder are undone, thus the folder is empty. The last
			// folder comes first, thus a deeper folder goes first.
			if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		if s.added {
			if err := os.Remove(dst); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		if s.exe || s.backed {
			// The deletes can remove a folder that an old file needs.
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		switch {
		case s.exe:
			if err := os.Rename(filepath.Join(t.root, OldExeName), dst); err != nil {
				errs = append(errs, err)
			}
		case s.backed:
			if err := os.Rename(t.backed(s.p), dst); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return os.RemoveAll(t.backup)
}

// copyFile copies the file src to dst. The folder of dst must exist.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // a file that was only read.
	// O_EXCL: a link at dst is not followed. The caller removes an old dst.
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
