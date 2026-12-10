//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// Config is persisted to %AppData%\MiruroRPC\config.json.
type Config struct {
	Enabled         bool `json:"enabled"`
	StartupPrompted bool `json:"startupPrompted"`
	// SkipUpdateVersion is the release tag the user chose not to be asked
	// about again ("skip this version" in the update prompt).
	SkipUpdateVersion string `json:"skipUpdateVersion,omitempty"`
}

func configDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "MiruroRPC"), nil
}

func loadConfig() (Config, string) {
	var cfg Config
	dir, err := configDir()
	if err != nil {
		return Config{Enabled: true}, ""
	}
	path := filepath.Join(dir, "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{Enabled: true}, path
	}
	if json.Unmarshal(data, &cfg) != nil {
		return Config{Enabled: true}, path
	}
	return cfg, path
}

func saveConfig(cfg Config, path string) error {
	if path == "" {
		dir, err := configDir()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		path = filepath.Join(dir, "config.json")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// initLog logs to %AppData%\MiruroRPC\log.txt (truncated when it grows too
// large). The GUI-subsystem binary has no console, so the file is the only
// trace. Every line carries the process id: two interleaved ids in one file
// mean two copies of the app were writing at the same time.
func initLog() *log.Logger {
	dir, err := configDir()
	if err != nil {
		return log.Default()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return log.Default()
	}
	path := filepath.Join(dir, "log.txt")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(path); err == nil && info.Size() > 512*1024 {
		flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return log.Default()
	}
	logger := log.New(f, fmt.Sprintf("[pid %d] ", os.Getpid()), log.LstdFlags|log.Lmsgprefix)
	logger.Printf("--- %s started ---", appTitle)
	return logger
}
