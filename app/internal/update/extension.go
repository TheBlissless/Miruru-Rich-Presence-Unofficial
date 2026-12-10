package update

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ExtensionAssetName is the GitHub release asset that carries the Chrome
// extension files (published alongside the exes).
const ExtensionAssetName = "miruro-rpc-extension.zip"

// ReadExtensionVersion returns the "version" of the extension installed in
// dir (its manifest.json), or "" when there is nothing readable there — a
// missing folder, a missing manifest or an unparseable one.
func ReadExtensionVersion(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return ""
	}
	var m struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(data, &m) != nil {
		return ""
	}
	return m.Version
}

// ExtractExtensionZip unpacks the extension release asset into destDir.
// Entries may sit at the archive root or under the "miruro-rpc-extension/"
// folder — both layouts the releases have used. The files are extracted into
// a sibling ".new" directory first and then swapped in, so a failure never
// leaves a half-updated folder behind.
func ExtractExtensionZip(zipPath, destDir string) error {
	if err := os.MkdirAll(filepath.Dir(destDir), 0o755); err != nil {
		return err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	newDir := destDir + ".new"
	if err := os.RemoveAll(newDir); err != nil {
		return err
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return err
	}
	for _, f := range zr.File {
		// Normalize: drop the folder prefix, unify separators, then reject
		// anything that could point outside destDir (zip-slip).
		name := strings.TrimPrefix(f.Name, "miruro-rpc-extension/")
		name = strings.ReplaceAll(name, "\\", "/")
		clean := path.Clean(name)
		if clean == "." {
			continue // the folder entry itself
		}
		if isUnsafeEntry(clean) {
			return fmt.Errorf("refusing unsafe zip entry %q", f.Name)
		}
		target := filepath.Join(newDir, filepath.FromSlash(clean))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := extractZipFile(f, target); err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Join(newDir, "manifest.json")); err != nil {
		os.RemoveAll(newDir)
		return fmt.Errorf("zip contains no manifest.json")
	}

	// Swap: the current folder moves aside, the new one takes its place and
	// the aside copy is dropped. Renaming a directory is atomic-ish on
	// Windows and fails cleanly when Chrome holds a file open, instead of
	// leaving a mixture of old and new files behind.
	oldDir := destDir + ".old"
	if err := os.RemoveAll(oldDir); err != nil {
		return err
	}
	if _, err := os.Stat(destDir); err == nil {
		if err := os.Rename(destDir, oldDir); err != nil {
			os.RemoveAll(newDir)
			return fmt.Errorf("move current extension aside: %w", err)
		}
	}
	if err := os.Rename(newDir, destDir); err != nil {
		if _, statErr := os.Stat(oldDir); statErr == nil {
			_ = os.Rename(oldDir, destDir) // roll back
		}
		return fmt.Errorf("move new extension in place: %w", err)
	}
	return os.RemoveAll(oldDir)
}

// isUnsafeEntry reports whether a cleaned (slash-separated, relative)
// archive entry could point outside the destination: absolute paths, drive
// letters and parent-directory traversal.
func isUnsafeEntry(clean string) bool {
	return strings.HasPrefix(clean, "/") ||
		strings.HasPrefix(clean, "../") ||
		clean == ".." ||
		(len(clean) >= 2 && clean[1] == ':') // "C:…", "C:/…"
}

func extractZipFile(f *zip.File, target string) error {
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}
