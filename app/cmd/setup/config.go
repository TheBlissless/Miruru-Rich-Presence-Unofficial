//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// markStartupPrompted writes config.json with startupPrompted=true so the
// app does not ask its first-launch autostart question again — the setup just
// answered it. Values of an existing config (e.g. from the portable app) are
// kept. Best effort: if the file cannot be read or written, the app simply
// asks its question again on first launch.
func markStartupPrompted() {
	base, err := os.UserConfigDir()
	if err != nil {
		return
	}
	dir := filepath.Join(base, "MiruroRPC")
	path := filepath.Join(dir, "config.json")

	cfg := map[string]any{"enabled": true}
	if data, err := os.ReadFile(path); err == nil {
		var m map[string]any
		if json.Unmarshal(data, &m) == nil {
			for k, v := range m {
				cfg[k] = v
			}
		}
	}
	cfg["startupPrompted"] = true

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}
