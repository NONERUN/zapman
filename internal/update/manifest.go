// Package update changes a zapman folder to a new version in the same
// folder, and removes the files of the old version.
//
// Each release folder has the manifest manifest-<version>.json: the list of
// the files of the release with their SHA256. The name has the version, so
// a new release that you unpack over the old folder does not replace the
// old manifest. At each start, Clean compares the old manifests with the
// manifest of the version that runs and removes the old files that are not
// in the new version (see Clean). Install copies a new version that is in an
// other folder into the zapman folder (see Install).
//
// The two functions never touch user/, DownloadDir and the files that are
// not in a manifest.
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	manifestPrefix = "manifest-"
	manifestExt    = ".json"
	// userDir is the folder of the user data. No manifest has a file in it.
	userDir = "user"
	// DownloadDir is the folder in the zapman folder where the GUI unpacks
	// a new release before it starts its zapman.exe -install-to. It has the
	// same rights as zapman.exe: a folder of the temporary folder of the user
	// does not, and an other program could change the exe there before it
	// runs as administrator. No manifest has a file in it, so Make, Clean
	// and Install never touch it.
	DownloadDir = ".update"
)

// Manifest is the list of the files of a release.
type Manifest struct {
	// Version is the tag of the release, for example v0.2.0.
	Version string `json:"version"`
	// Files has the SHA256 (lower-case hex) of each file. The key is the
	// path from the release folder, with "/".
	Files map[string]string `json:"files"`
}

// ManifestName gives the file name of the manifest of the version.
func ManifestName(version string) (string, error) {
	if version == "" || strings.ContainsAny(version, `/\:*?"<>|`) || strings.HasPrefix(version, ".") {
		return "", fmt.Errorf("version %q: a version is a part of a file name", version)
	}
	return manifestPrefix + version + manifestExt, nil
}

// isManifestName tells if name (a path from the folder, with "/") is the
// name of a manifest in the root of the folder.
func isManifestName(name string) bool {
	n := strings.ToLower(name)
	return !strings.Contains(n, "/") && strings.HasPrefix(n, manifestPrefix) && strings.HasSuffix(n, manifestExt)
}

// Make gives the manifest of the files in dir. It does not include the
// manifests in the root of dir and the folders user, DownloadDir and the
// backup folder of Install. It checks the manifest as Load does: a manifest
// that Load rejects cannot install.
func Make(dir, version string) (*Manifest, error) {
	if _, err := ManifestName(version); err != nil {
		return nil, err
	}
	m := &Manifest{Version: version, Files: map[string]string{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.EqualFold(rel, userDir) || strings.EqualFold(rel, DownloadDir) || strings.EqualFold(rel, backupDir) {
				return filepath.SkipDir
			}
			return nil
		}
		if isManifestName(rel) {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", rel)
		}
		sum, err := FileSHA256(p)
		if err != nil {
			return err
		}
		m.Files[rel] = sum
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := m.check(); err != nil {
		return nil, err
	}
	return m, nil
}

// Write writes the manifest into the folder dir.
func (m *Manifest) Write(dir string) error {
	name, err := ManifestName(m.Version)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), append(b, '\n'), 0o644)
}

// Load reads and checks the manifest at p. The file name must be the name of
// the version (ManifestName). The errors have the file name.
func Load(p string) (*Manifest, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
	}
	if err := m.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
	}
	// A file with an other name is not the manifest of the version: Clean and
	// Install find a manifest by the name.
	if name, _ := ManifestName(m.Version); !strings.EqualFold(filepath.Base(p), name) {
		return nil, fmt.Errorf("%s: the manifest of %s has the name %s", filepath.Base(p), m.Version, name)
	}
	return &m, nil
}

// check finds the errors of a manifest: a bad version, a path that goes out
// of the folder or into user, DownloadDir or the backup folder of Install, a
// name with a dot or a space at the end, a hash that is not SHA256, two paths
// that are different only in case.
func (m *Manifest) check() error {
	if _, err := ManifestName(m.Version); err != nil {
		return err
	}
	seen := map[string]bool{}
	for p, sum := range m.Files {
		if err := checkPath(p); err != nil {
			return err
		}
		if b, err := hex.DecodeString(sum); err != nil || len(b) != sha256.Size || sum != strings.ToLower(sum) {
			return fmt.Errorf("%s: bad SHA256 %q", p, sum)
		}
		k := strings.ToLower(p)
		if seen[k] {
			return fmt.Errorf("%s: two paths with the same name", p)
		}
		seen[k] = true
	}
	return nil
}

// checkPath finds the errors of a path of a manifest. Windows removes the
// dots and spaces at the end of a name, so "a." is the file "a": such a
// name is an error.
func checkPath(p string) error {
	switch {
	case p == "" || strings.Contains(p, `\`) || path.Clean(p) != p || !filepath.IsLocal(filepath.FromSlash(p)):
		return fmt.Errorf("bad path %q", p)
	case slices.ContainsFunc(strings.Split(p, "/"), func(s string) bool { return strings.TrimRight(s, ". ") != s }):
		return fmt.Errorf("bad path %q: a name ends with a dot or a space", p)
	case strings.EqualFold(strings.SplitN(p, "/", 2)[0], userDir):
		return fmt.Errorf("%s: a path in %s", p, userDir)
	case strings.EqualFold(strings.SplitN(p, "/", 2)[0], DownloadDir):
		return fmt.Errorf("%s: a path in %s", p, DownloadDir)
	case strings.EqualFold(strings.SplitN(p, "/", 2)[0], backupDir):
		return fmt.Errorf("%s: a path in %s", p, backupDir)
	case isManifestName(p):
		return fmt.Errorf("%s: a manifest in a manifest", p)
	}
	return nil
}

// manifests gives the paths of the manifests in the root of dir.
func manifests(dir string) ([]string, error) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range es {
		if e.Type().IsRegular() && isManifestName(e.Name()) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out, nil
}

// FileSHA256 gives the SHA256 of the file at p in lower-case hex.
func FileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // a file that was only read.
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// diskSHA256 is FileSHA256, but a missing file gives "" and no error.
func diskSHA256(p string) (string, error) {
	sum, err := FileSHA256(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return sum, err
}
