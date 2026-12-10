package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.4", -1},
		{"v1.2.4", "1.2.3", 1},
		{"1.2.3", "v1.2.3", 0},
		{"1.10.0", "1.9.9", 1},
		{"1.2", "1.2.0", 0},
		{"2.0.0", "10.0.0", -1},
		{"v1.2.3-rc1", "1.2.3", 0}, // pre-release suffixes are ignored
		{"", "1.0.0", -1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseLatest(t *testing.T) {
	body := []byte(`{
		"tag_name": "v1.2.4",
		"body": "release notes",
		"assets": [
			{"name": "MiruroRPC-Portable.exe", "browser_download_url": "https://x/p.exe", "size": 100, "digest": "sha256:aa"},
			{"name": "MiruroRPC-Setup.exe", "browser_download_url": "https://x/s.exe", "size": 200}
		]
	}`)
	rel, err := parseLatest(body)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Tag != "v1.2.4" || rel.Notes != "release notes" || len(rel.Assets) != 2 {
		t.Fatalf("release = %+v", rel)
	}
	a := rel.FindAsset("MiruroRPC-Portable.exe")
	if a == nil || a.URL != "https://x/p.exe" || a.Digest != "sha256:aa" {
		t.Fatalf("portable asset = %+v", a)
	}
	if rel.FindAsset("nope.exe") != nil {
		t.Fatal("unknown asset must not be found")
	}
}

func TestLatestUsesGitHubAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases/latest" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("User-Agent") == "" {
			t.Error("the GitHub API requires a User-Agent header")
		}
		w.Write([]byte(`{"tag_name":"v9.9.9","assets":[{"name":"MiruroRPC-Portable.exe","browser_download_url":"u","size":1}]}`))
	}))
	defer srv.Close()
	old := apiBaseURL
	apiBaseURL = srv.URL
	defer func() { apiBaseURL = old }()

	rel, err := Latest(context.Background(), "o/r")
	if err != nil {
		t.Fatal(err)
	}
	if rel.Tag != "v9.9.9" || rel.FindAsset("MiruroRPC-Portable.exe") == nil {
		t.Fatalf("release = %+v", rel)
	}
}

func TestLatestHandlesNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	old := apiBaseURL
	apiBaseURL = srv.URL
	defer func() { apiBaseURL = old }()

	if _, err := Latest(context.Background(), "o/r"); err == nil {
		t.Fatal("404 must be an error")
	}
}

func TestFetchAndVerify(t *testing.T) {
	payload := []byte("hello updater")
	sum := sha256.Sum256(payload)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("download must send a User-Agent")
		}
		w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	a := &Asset{Name: "x.exe", URL: srv.URL, Size: int64(len(payload)), Digest: digest}

	path, err := Fetch(context.Background(), a, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if got, _ := os.ReadFile(path); string(got) != string(payload) {
		t.Fatal("downloaded content mismatch")
	}
	if err := Verify(path, a); err != nil {
		t.Fatal(err)
	}

	// wrong digest → must fail
	bad := &Asset{Name: "x.exe", Digest: "sha256:" + strings.Repeat("0", 64)}
	if err := Verify(path, bad); err == nil {
		t.Fatal("wrong digest must fail verification")
	}
	// no digest → no-op
	none := &Asset{Name: "x.exe"}
	if err := Verify(path, none); err != nil {
		t.Fatal(err)
	}
	// size mismatch → must fail, and the partial file must be removed
	short := &Asset{Name: "x.exe", URL: srv.URL, Size: 999}
	if _, err := Fetch(context.Background(), short, dir); err == nil {
		t.Fatal("size mismatch must fail the fetch")
	}
}

func TestApplySwapsExe(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app.exe")
	newExe := filepath.Join(dir, "new.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	os.WriteFile(newExe, []byte("new"), 0o755)

	if err := Apply(exe, newExe); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new" {
		t.Fatal("exe was not replaced")
	}
	if _, err := os.Stat(exe + ".old"); err != nil {
		t.Fatal("old exe must be parked at app.exe.old")
	}
	if got, _ := os.ReadFile(exe + ".old"); string(got) != "old" {
		t.Fatal("the parked .old must hold the previous exe")
	}
	if _, err := os.Stat(newExe); !os.IsNotExist(err) {
		t.Fatal("the downloaded file must have been moved")
	}

	// A stale .old from an interrupted update is removed on the next start.
	RemoveStaleOld(exe)
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Fatal("stale .old must be removed")
	}
}
