//go:build windows

package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/getlantern/systray"

	"mirurorpc/internal/update"
)

// The release assets the updater looks for (build.sh / build.bat produce
// exactly these names).
const (
	portableAssetName = "MiruroRPC-Portable.exe"
	setupAssetName    = "MiruroRPC-Setup.exe"
)

// updateChecking keeps two checks (startup + tray click) from racing.
var updateChecking atomic.Bool

// checkForUpdate looks for a newer GitHub release and offers to install it.
// With manual=false it is the quiet startup check — silent unless an update
// is found; with manual=true it also reports "up to date" and errors to the
// user (the tray menu item).
func checkForUpdate(manual bool, cfg Config, cfgPath string, logger *log.Logger) {
	if !updateChecking.CompareAndSwap(false, true) {
		return
	}
	defer updateChecking.Store(false)

	if updateRepo == "" || appVersion == "dev" {
		logger.Printf("update: not configured — set VERSION and UPDATE_REPO in build.sh / build.bat")
		if manual {
			msgBox(appTitle, "This build cannot update itself.\n\n"+
				"Updates are configured at build time: the VERSION and UPDATE_REPO\n"+
				"variables at the top of build.sh / build.bat.", mbIconInfo)
		}
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	rel, err := update.Latest(ctx, updateRepo)
	cancel()
	if err != nil {
		logger.Printf("update check: %v", err)
		if manual {
			msgBox(appTitle, "Could not check for updates:\n\n"+err.Error(), mbIconWarn)
		}
		return
	}

	// The same release also feeds the app-managed Chrome extension folder
	// (extensionui.go): refresh it when it ships a newer extension.
	maybeUpdateExtension(rel, manual, logger)

	if update.CompareVersions(rel.Tag, appVersion) <= 0 {
		logger.Printf("update: %s is the latest (running %s)", rel.Tag, appVersion)
		if manual {
			msgBox(appTitle, "Miruro RPC "+appVersion+" is up to date.", mbIconInfo)
		}
		return
	}
	if !manual && rel.Tag == cfg.SkipUpdateVersion {
		return // the user chose "skip this version"
	}

	switch msgBoxYesNoCancel(appTitle,
		"Miruro RPC "+rel.Tag+" is available (this build: "+appVersion+").\n\n"+
			"Yes — download and install now\n"+
			"No — remind me later\n"+
			"Cancel — skip this version") {
	case idNo:
		return
	case idCancel:
		skip := cfg
		skip.SkipUpdateVersion = rel.Tag
		if err := saveConfig(skip, cfgPath); err != nil {
			logger.Printf("config save: %v", err)
		}
		return
	}
	installUpdate(rel, logger)
}

// installUpdate downloads and applies a release. The preferred path is the
// in-place swap of the running exe (works for the portable exe and any
// user-writable location); when that fails — e.g. an install under Program
// Files, which needs elevation — the release's Setup exe is run instead:
// it elevates through its manifest, kills the running app and reinstalls.
func installUpdate(rel *update.Release, logger *log.Logger) {
	exe, err := os.Executable()
	if err != nil {
		msgBox(appTitle, "Could not locate the running executable:\n\n"+err.Error(), mbIconError)
		return
	}
	logger.Printf("update: installing %s (running %s)", rel.Tag, appVersion)

	// 1. In-place swap with the portable asset.
	if a := rel.FindAsset(portableAssetName); a != nil {
		if err := fetchVerifyApply(exe, a); err != nil {
			logger.Printf("update: in-place swap failed: %v — falling back to the installer", err)
		} else {
			logger.Printf("update: %s installed, restarting", rel.Tag)
			if err := update.RestartVia(exe); err != nil {
				logger.Printf("update: restart: %v", err)
				// Stay running (from the renamed .old image); the new exe
				// is used on the next start.
				msgBox(appTitle, "The update is installed and will be used the next\ntime Miruro RPC starts.", mbIconWarn)
				return
			}
			systray.Quit() // exit so the new exe can take over
			return
		}
	}

	// 2. Installer fallback (elevated; it kills this app itself).
	a := rel.FindAsset(setupAssetName)
	if a == nil {
		msgBox(appTitle, "The "+rel.Tag+" release has no "+setupAssetName+" asset.", mbIconError)
		return
	}
	setupPath, err := update.Fetch(context.Background(), a, "")
	if err != nil {
		msgBox(appTitle, "Could not download the installer:\n\n"+err.Error(), mbIconError)
		return
	}
	if err := update.Verify(setupPath, a); err != nil {
		os.Remove(setupPath)
		msgBox(appTitle, "The downloaded installer failed verification:\n\n"+err.Error(), mbIconError)
		return
	}
	logger.Printf("update: starting %s", setupPath)
	msgBox(appTitle, "Starting the installer — Windows will ask for permission (UAC)\n"+
		"and Miruro RPC will close.", mbIconInfo)
	if err := update.RunDetached(setupPath); err != nil {
		msgBox(appTitle, "Could not start the installer:\n\n"+err.Error(), mbIconError)
		os.Remove(setupPath)
		return
	}
	systray.Quit()
}

func fetchVerifyApply(exe string, a *update.Asset) error {
	tmp, err := update.Fetch(context.Background(), a, filepath.Dir(exe))
	if err != nil {
		return err
	}
	if err := update.Verify(tmp, a); err != nil {
		os.Remove(tmp)
		return err
	}
	return update.Apply(exe, tmp)
}
