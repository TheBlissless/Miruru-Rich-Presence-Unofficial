//go:build live

package update

import (
	"context"
	"testing"
	"time"
)

// TestLiveGitHub exercises the real GitHub Releases API against the upstream
// repo and downloads + verifies a real asset. Not part of the normal test
// run (no network in CI); run manually with:
//
//	go test -tags live ./internal/update/ -run TestLiveGitHub -v
func TestLiveGitHub(t *testing.T) {
	const repo = "TheBlissless/Miruru-Rich-Presence-Unofficial"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	rel, err := Latest(ctx, repo)
	if err != nil {
		t.Skipf("github api unreachable: %v", err)
	}
	t.Logf("latest release: %s (%d assets)", rel.Tag, len(rel.Assets))

	a := rel.FindAsset("MiruroRPC-Portable.exe")
	if a == nil {
		t.Fatal("release has no MiruroRPC-Portable.exe asset")
	}
	t.Logf("asset %s size=%d digest=%s", a.Name, a.Size, a.Digest)

	path, err := Fetch(ctx, a, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(path, a); err != nil {
		t.Fatal(err)
	}
	t.Logf("downloaded and verified: %s", path)
}
