package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The URLs of the update. The archive URL is made from ReleaseDownloadURL
// and the tag, so the update downloads only from the releases of the
// repository.
const (
	LatestReleaseURL   = "https://api.github.com/repos/NONERUN/zapman/releases/latest"
	ReleaseDownloadURL = "https://github.com/NONERUN/zapman/releases/download"
)

// UpdateTimeout is the time limit of the download of a release archive.
// The user can cancel the download before.
const UpdateTimeout = 10 * time.Minute

// maxReleaseBody is the size limit of a release archive.
const maxReleaseBody = 256 << 20

// ErrNoArchive is the error of LatestRelease when the release has no zip
// archive.
var ErrNoArchive = errors.New("the latest release has no zip archive")

// Release is a published release of the repository.
type Release struct {
	// Tag is the tag of the release, vMAJOR.MINOR.PATCH.
	Tag string
	// Size is the size of the archive in bytes; 0 when it is not known.
	Size int64
	// SHA256 is the hash of the archive (lower-case hex) that GitHub gives;
	// "" when GitHub does not give it.
	SHA256 string
}

// ArchiveName gives the name of the zip archive of a release.
func ArchiveName(tag string) string { return "zapman-" + tag + ".zip" }

// LatestRelease gives the latest published release. A draft release is not
// a published release. It waits VersionTimeout at most.
func (c *Client) LatestRelease(ctx context.Context) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, VersionTimeout)
	defer cancel()
	body, err := c.get(ctx, or(c.LatestReleaseURL, LatestReleaseURL), "application/vnd.github+json", maxVersionBody, nil)
	if err != nil {
		return Release{}, err
	}
	return releaseFromBody(body)
}

func releaseFromBody(body []byte) (Release, error) {
	var r struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name   string `json:"name"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return Release{}, fmt.Errorf("the answer of GitHub: %w", err)
	}
	tag := NormalizeVersion(r.TagName)
	if _, ok := ParseVersion(tag); !ok {
		return Release{}, ErrNoVersion
	}
	rel := Release{Tag: tag}
	for _, a := range r.Assets {
		if a.Name != ArchiveName(tag) {
			continue
		}
		rel.Size = max(a.Size, 0)
		if sum, ok := strings.CutPrefix(a.Digest, "sha256:"); ok {
			if b, err := hex.DecodeString(sum); err != nil || len(b) != sha256.Size {
				return Release{}, fmt.Errorf("%s: bad digest %q", a.Name, a.Digest)
			}
			rel.SHA256 = strings.ToLower(sum)
		}
		return rel, nil
	}
	return Release{}, fmt.Errorf("%w: %s", ErrNoArchive, ArchiveName(tag))
}

// DownloadRelease downloads the zip archive of rel and gives its content.
// When rel has a SHA256, the archive must have it.
func (c *Client) DownloadRelease(ctx context.Context, rel Release, p Progress) ([]byte, error) {
	if _, ok := ParseVersion(rel.Tag); !ok || rel.Tag != NormalizeVersion(rel.Tag) {
		return nil, fmt.Errorf("release tag %q: %w", rel.Tag, ErrNoVersion)
	}
	ctx, cancel := context.WithTimeout(ctx, UpdateTimeout)
	defer cancel()
	u, err := url.JoinPath(or(c.ReleaseDownloadURL, ReleaseDownloadURL), rel.Tag, ArchiveName(rel.Tag))
	if err != nil {
		return nil, err
	}
	body, err := c.get(ctx, u, "application/octet-stream", maxReleaseBody, p)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, ErrEmpty
	}
	if rel.SHA256 != "" {
		sum := sha256.Sum256(body)
		if got := hex.EncodeToString(sum[:]); got != rel.SHA256 {
			return nil, fmt.Errorf("%s is damaged: its SHA256 is %s, GitHub gives %s", ArchiveName(rel.Tag), got, rel.SHA256)
		}
	}
	return body, nil
}
