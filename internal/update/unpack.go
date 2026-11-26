package update

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// maxUnpacked is the size limit of all files of a release archive.
const maxUnpacked = 1 << 30

// ReleaseDir gives the name of the top folder of the release archive of
// the version: zapman-<version>.
func ReleaseDir(version string) string { return "zapman-" + version }

// Unpack unpacks the zip release archive data into the folder dst and
// gives the release folder: dst\zapman-<version>. Each file of the archive
// must be a regular file in that folder. Then Unpack checks the release
// folder with CheckRelease. After an error, dst can have a part of the
// files.
func Unpack(data []byte, dst, version string) (string, error) {
	if _, err := ManifestName(version); err != nil {
		return "", err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("the release archive: %w", err)
	}
	top := ReleaseDir(version)
	src := filepath.Join(dst, top)
	if err := os.MkdirAll(src, 0o755); err != nil {
		return "", err
	}
	left := int64(maxUnpacked)
	for _, f := range zr.File {
		rel, err := archivePath(f.Name, top)
		if err != nil {
			return "", err
		}
		if rel == "" {
			continue
		}
		to := filepath.Join(src, filepath.FromSlash(rel))
		switch m := f.Mode(); {
		case m.IsDir():
			if err := os.MkdirAll(to, 0o755); err != nil {
				return "", err
			}
		case m.IsRegular():
			n, err := unzipFile(f, to, left)
			if err != nil {
				return "", fmt.Errorf("unpack %s: %w", f.Name, err)
			}
			left -= n
		default:
			return "", fmt.Errorf("the release archive: %s is not a regular file", f.Name)
		}
	}
	if err := CheckRelease(src, version); err != nil {
		return "", err
	}
	return src, nil
}

// archivePath gives the path of the archive entry name in the folder top,
// with "/". The top folder itself gives "". A path out of top is an error.
func archivePath(name, top string) (string, error) {
	n := strings.TrimSuffix(name, "/")
	if n == top {
		return "", nil
	}
	rel, ok := strings.CutPrefix(n, top+"/")
	if !ok || strings.Contains(rel, `\`) || path.Clean(rel) != rel || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", fmt.Errorf("the release archive: %q is not in the folder %s", name, top)
	}
	return rel, nil
}

// unzipFile writes the file f of an archive to the path to. It writes not
// more than limit bytes and gives the number of bytes.
func unzipFile(f *zip.File, to string, limit int64) (int64, error) {
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return 0, err
	}
	out, err := os.Create(to)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > limit {
		err = errors.New("the release archive is too large")
	}
	return n, err
}

// CheckRelease checks the release folder src of the version: it has one
// manifest, the manifest is the manifest of the version, and each file of
// the manifest has its SHA256. Install does the same checks; call
// CheckRelease before you start a program of src.
func CheckRelease(src, version string) error {
	m, _, err := sourceManifest(src)
	if err != nil {
		return err
	}
	if m.Version != version {
		return fmt.Errorf("the release folder has the manifest of %s, not of %s", m.Version, version)
	}
	if _, ok := m.Files[ExeName]; !ok {
		return fmt.Errorf("the release folder has no %s", ExeName)
	}
	return nil
}
