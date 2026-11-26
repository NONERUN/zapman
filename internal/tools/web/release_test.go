package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLatestRelease(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	for _, tc := range []struct {
		name, body string
		want       Release
		err        error
		errText    string
	}{
		{"digest", `{"tag_name":"v0.3.0","assets":[{"name":"zapman-v0.3.0.rar","size":1},{"name":"zapman-v0.3.0.zip","size":42,"digest":"sha256:` + strings.ToUpper(sum) + `"}]}`,
			Release{Tag: "v0.3.0", Size: 42, SHA256: sum}, nil, ""},
		{"no digest", `{"tag_name":"0.3.1","assets":[{"name":"zapman-v0.3.1.zip","size":7}]}`,
			Release{Tag: "v0.3.1", Size: 7}, nil, ""},
		{"no zip", `{"tag_name":"v0.3.0","assets":[{"name":"zapman-v0.3.0.rar"}]}`, Release{}, ErrNoArchive, ""},
		{"bad tag", `{"tag_name":"nightly","assets":[]}`, Release{}, ErrNoVersion, ""},
		{"bad digest", `{"tag_name":"v0.3.0","assets":[{"name":"zapman-v0.3.0.zip","digest":"sha256:xyz"}]}`, Release{}, nil, "bad digest"},
		{"not json", `[`, Release{}, nil, "answer of GitHub"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, last := server(t, http.StatusOK, tc.body)
			c := &Client{HTTP: s.Client(), LatestReleaseURL: s.URL + "/latest"}
			got, err := c.LatestRelease(t.Context())
			switch {
			case tc.err != nil:
				if !errors.Is(err, tc.err) {
					t.Fatalf("err = %v, want %v", err, tc.err)
				}
			case tc.errText != "":
				if err == nil || !strings.Contains(err.Error(), tc.errText) {
					t.Fatalf("err = %v, want %q", err, tc.errText)
				}
			case err != nil || got != tc.want:
				t.Fatalf("LatestRelease = %+v, %v; want %+v", got, err, tc.want)
			}
			if r := last.Load(); r.URL.Path != "/latest" || r.Header.Get("User-Agent") != UserAgent {
				t.Errorf("request %s, headers %v", r.URL.Path, r.Header)
			}
		})
	}
}

func TestLatestReleaseStatus(t *testing.T) {
	s, _ := server(t, http.StatusNotFound, "{}")
	c := &Client{HTTP: s.Client(), LatestReleaseURL: s.URL}
	var he *HTTPError
	if _, err := c.LatestRelease(t.Context()); !errors.As(err, &he) {
		t.Fatalf("err = %v, want HTTPError", err)
	}
}

func TestDownloadRelease(t *testing.T) {
	body := "PK archive"
	h := sha256.Sum256([]byte(body))
	sum := hex.EncodeToString(h[:])
	s, last := server(t, http.StatusOK, body)
	c := &Client{HTTP: s.Client(), ReleaseDownloadURL: s.URL + "/dl"}

	var done, total int64
	got, err := c.DownloadRelease(t.Context(), Release{Tag: "v0.3.0", SHA256: sum}, func(d, n int64) { done, total = d, n })
	if err != nil || string(got) != body {
		t.Fatalf("DownloadRelease = %q, %v", got, err)
	}
	if p := last.Load().URL.Path; p != "/dl/v0.3.0/zapman-v0.3.0.zip" {
		t.Errorf("path = %q", p)
	}
	if done != int64(len(body)) || total != int64(len(body)) {
		t.Errorf("progress = %d / %d", done, total)
	}

	if got, err := c.DownloadRelease(t.Context(), Release{Tag: "v0.3.0"}, nil); err != nil || string(got) != body {
		t.Errorf("no digest: %q, %v", got, err)
	}
	if _, err := c.DownloadRelease(t.Context(), Release{Tag: "v0.3.0", SHA256: strings.Repeat("0", 64)}, nil); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("bad digest: %v", err)
	}
	for _, tag := range []string{"", "v0.3.0/../x", "0.3.0", "dev"} {
		if _, err := c.DownloadRelease(t.Context(), Release{Tag: tag}, nil); !errors.Is(err, ErrNoVersion) {
			t.Errorf("tag %q: err = %v", tag, err)
		}
	}
}

func TestDownloadReleaseEmptyAndCancel(t *testing.T) {
	s, _ := server(t, http.StatusOK, "")
	c := &Client{HTTP: s.Client(), ReleaseDownloadURL: s.URL}
	if _, err := c.DownloadRelease(t.Context(), Release{Tag: "v0.3.0"}, nil); !errors.Is(err, ErrEmpty) {
		t.Errorf("empty: %v", err)
	}

	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	hs := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(hs.Close)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c = &Client{HTTP: hs.Client(), ReleaseDownloadURL: hs.URL}
	if _, err := c.DownloadRelease(ctx, Release{Tag: "v0.3.0"}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
}
