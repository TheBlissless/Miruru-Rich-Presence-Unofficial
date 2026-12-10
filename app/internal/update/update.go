// Package update implements a small, dependency-free self-updater for the
// Miruro RPC tray app.
//
// The update feed is the project's GitHub Releases: GET
// /repos/<owner>/<repo>/releases/latest returns the newest release with its
// assets, and each asset's browser_download_url + digest ("sha256:…") drive
// the download and the verification. Everything goes over HTTPS.
//
// A running Windows executable cannot be overwritten, but it CAN be renamed:
// Apply() moves the running exe to <name>.old, moves the downloaded exe into
// its place, and the caller then relaunches itself (-updaterestart) and
// exits; the stale ".old" is removed on the next start. When the exe's
// directory is not writable (e.g. an install under Program Files), the
// caller falls back to running the release's Setup exe, which elevates
// through its manifest and reinstalls.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const userAgent = "miruro-rpc-updater"

// apiBaseURL is a variable so tests can point the client at httptest.
var apiBaseURL = "https://api.github.com"

// httpClient is shared by the API check and the exe download. The timeout
// covers the whole transfer — generous, since the Setup exe is ~10 MB.
var httpClient = &http.Client{Timeout: 5 * time.Minute}

// Asset is one downloadable file attached to a release.
type Asset struct {
	Name   string
	URL    string
	Size   int64
	Digest string // "sha256:<hex>" when GitHub provides a digest
}

// Release is the subset of a GitHub release the updater cares about.
type Release struct {
	Tag    string // e.g. "v1.2.4"
	Notes  string
	Assets []Asset
}

// FindAsset returns the release asset with the exact name, or nil.
func (r *Release) FindAsset(name string) *Asset {
	for i := range r.Assets {
		if r.Assets[i].Name == name {
			return &r.Assets[i]
		}
	}
	return nil
}

// Latest fetches the newest release of repo ("owner/name") from the GitHub
// Releases API.
func Latest(ctx context.Context, repo string) (*Release, error) {
	url := fmt.Sprintf("%s/repos/%s/releases/latest", apiBaseURL, repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, errors.New("no release published yet")
	default:
		return nil, fmt.Errorf("github api: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return parseLatest(body)
}

func parseLatest(body []byte) (*Release, error) {
	var api struct {
		TagName string `json:"tag_name"`
		Body    string `json:"body"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
			Size               int64  `json:"size"`
			Digest             string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &api); err != nil {
		return nil, fmt.Errorf("bad release json: %w", err)
	}
	rel := &Release{Tag: api.TagName, Notes: api.Body}
	for _, a := range api.Assets {
		rel.Assets = append(rel.Assets, Asset{
			Name:   a.Name,
			URL:    a.BrowserDownloadURL,
			Size:   a.Size,
			Digest: a.Digest,
		})
	}
	return rel, nil
}

// CompareVersions compares two "vMAJOR.MINOR.PATCH" style version strings
// ("v" prefix optional, "-rc1"/"+build" suffixes ignored). It returns -1
// when a < b, 0 when equal and 1 when a > b. Non-numeric components count
// as 0 — the project tags plain "v1.2.3" style releases.
func CompareVersions(a, b string) int {
	as, bs := parseVersion(a), parseVersion(b)
	for i := 0; i < len(as) || i < len(bs); i++ {
		var av, bv int
		if i < len(as) {
			av = as[i]
		}
		if i < len(bs) {
			bv = bs[i]
		}
		switch {
		case av < bv:
			return -1
		case av > bv:
			return 1
		}
	}
	return 0
}

func parseVersion(v string) []int {
	v = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "V")
	if i := strings.IndexAny(v, "-+"); i >= 0 { // drop "-rc1" / "+build" suffixes
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, _ := strconv.Atoi(strings.TrimSpace(p))
		out = append(out, n)
	}
	return out
}

// Verify checks path against the asset's sha256 digest when GitHub provided
// one; without a digest it is a no-op (the transfer is still HTTPS).
func Verify(path string, a *Asset) error {
	want := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a.Digest)), "sha256:")
	if want == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("sha256 mismatch for %s (want %s, got %s)", a.Name, want, got)
	}
	return nil
}

// Fetch downloads the asset into dir (empty means the system temp dir) and
// returns the path of the downloaded file. For an in-place update dir must
// be the directory of the exe being replaced, so Apply() can rename the
// file into place on the same volume.
func Fetch(ctx context.Context, a *Asset, dir string) (path string, err error) {
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.CreateTemp(dir, ".mirurorpc-download-*")
	if err != nil {
		return "", err
	}
	defer func() {
		f.Close() // closing twice is fine, the error is irrelevant here
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download %s: %s", a.Name, resp.Status)
	}
	n, err := io.Copy(f, resp.Body)
	if err != nil {
		return "", err
	}
	if a.Size > 0 && n != a.Size {
		return "", fmt.Errorf("download %s: got %d bytes, expected %d", a.Name, n, a.Size)
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = os.Chmod(f.Name(), 0o755); err != nil {
		return "", err
	}
	return f.Name(), nil
}

// Apply replaces exePath with newPath. A running executable cannot be
// deleted or overwritten on Windows, but it can be RENAMED: the running exe
// is moved to exePath+".old", the downloaded file is moved into its place,
// and the caller then relaunches itself and exits. The stale ".old" is
// removed on the next start (RemoveStaleOld). If the second rename fails,
// the first one is rolled back so the app still starts.
func Apply(exePath, newPath string) error {
	old := exePath + ".old"
	_ = os.Remove(old) // stale copy from an interrupted update
	if err := os.Rename(exePath, old); err != nil {
		return fmt.Errorf("move running exe aside: %w", err)
	}
	if err := os.Rename(newPath, exePath); err != nil {
		_ = os.Rename(old, exePath) // roll back
		return fmt.Errorf("move new exe in place: %w", err)
	}
	return nil
}

// RemoveStaleOld deletes the leftover <exe>.old of a previous in-place
// update. Best effort.
func RemoveStaleOld(exePath string) {
	_ = os.Remove(exePath + ".old")
}
