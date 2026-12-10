package update

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func writeZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	for name, content := range entries {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func testManifest(version string) string {
	return `{"manifest_version": 3, "name": "Miruro Discord Rich Presence", "version": "` + version + `"}`
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestExtractExtensionZipFolderLayout(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "ext.zip")
	writeZip(t, zipPath, map[string]string{
		"miruro-rpc-extension/manifest.json":    testManifest("1.2.5"),
		"miruro-rpc-extension/content.js":       "// content",
		"miruro-rpc-extension/icons/icon16.png": "png",
	})
	dir := filepath.Join(t.TempDir(), "extension")
	if err := ExtractExtensionZip(zipPath, dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"manifest.json":    testManifest("1.2.5"),
		"content.js":       "// content",
		"icons/icon16.png": "png",
	} {
		if got := mustRead(t, filepath.Join(dir, filepath.FromSlash(name))); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestExtractExtensionZipRootLayout(t *testing.T) {
	// The same archive without the folder prefix must produce the same tree.
	zipPath := filepath.Join(t.TempDir(), "ext.zip")
	writeZip(t, zipPath, map[string]string{
		"manifest.json": testManifest("1.2.5"),
		"content.js":    "// content",
	})
	dir := filepath.Join(t.TempDir(), "extension")
	if err := ExtractExtensionZip(zipPath, dir); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dir, "content.js")); got != "// content" {
		t.Fatalf("content.js = %q", got)
	}
}

func TestExtractExtensionZipReplacesDestination(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "extension")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(testManifest("1.0.0")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "obsolete.js"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(base, "ext.zip")
	writeZip(t, zipPath, map[string]string{
		"miruro-rpc-extension/manifest.json": testManifest("1.2.5"),
		"miruro-rpc-extension/content.js":    "// new",
	})
	if err := ExtractExtensionZip(zipPath, dir); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dir, "manifest.json")); got != testManifest("1.2.5") {
		t.Fatalf("manifest was not replaced: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "obsolete.js")); !os.IsNotExist(err) {
		t.Fatal("obsolete.js survived the swap")
	}
	// No swap helpers left behind.
	for _, leftover := range []string{dir + ".new", dir + ".old"} {
		if _, err := os.Stat(leftover); !os.IsNotExist(err) {
			t.Fatalf("%s left behind", leftover)
		}
	}
}

func TestExtractExtensionZipRejectsTraversal(t *testing.T) {
	for _, name := range []string{"../evil.txt", "a/../../evil.txt", "/etc/evil", "C:/evil", `..\..\evil`} {
		zipPath := filepath.Join(t.TempDir(), "ext.zip")
		writeZip(t, zipPath, map[string]string{
			"miruro-rpc-extension/manifest.json": testManifest("1.2.5"),
			name:                                 "boom",
		})
		base := t.TempDir()
		dir := filepath.Join(base, "extension")
		err := ExtractExtensionZip(zipPath, dir)
		if err == nil {
			t.Fatalf("entry %q was accepted", name)
		}
		// Nothing may have landed outside the destination folder.
		if _, statErr := os.Stat(filepath.Join(base, "evil.txt")); statErr == nil {
			t.Fatalf("entry %q escaped the destination", name)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "manifest.json")); statErr == nil {
			t.Fatalf("a rejected zip must not install anything (%q)", name)
		}
	}
}

func TestExtractExtensionZipRejectsArchiveWithoutManifest(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "ext.zip")
	writeZip(t, zipPath, map[string]string{"content.js": "// no manifest"})
	dir := filepath.Join(t.TempDir(), "extension")
	if err := ExtractExtensionZip(zipPath, dir); err == nil {
		t.Fatal("a zip without manifest.json must be rejected")
	}
}

func TestReadExtensionVersion(t *testing.T) {
	base := t.TempDir()
	if v := ReadExtensionVersion(base); v != "" {
		t.Fatalf("missing folder: %q", v)
	}
	if err := os.WriteFile(filepath.Join(base, "manifest.json"), []byte(testManifest("1.2.5")), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := ReadExtensionVersion(base); v != "1.2.5" {
		t.Fatalf("got %q, want 1.2.5", v)
	}
}

// TestExtractExtensionZipRealAsset runs against a real downloaded release
// asset when MIRURO_REAL_ZIP points at one, e.g.
//
//	MIRURO_REAL_ZIP=miruro-rpc-extension.zip go test -run RealAsset -v
func TestExtractExtensionZipRealAsset(t *testing.T) {
	zipPath := os.Getenv("MIRURO_REAL_ZIP")
	if zipPath == "" {
		t.Skip("set MIRURO_REAL_ZIP to run against a real release asset")
	}
	dir := filepath.Join(t.TempDir(), "extension")
	if err := ExtractExtensionZip(zipPath, dir); err != nil {
		t.Fatal(err)
	}
	v := ReadExtensionVersion(dir)
	if v == "" {
		t.Fatal("real zip extracted but has no readable manifest version")
	}
	t.Logf("real asset extracted, extension version %s", v)
}
