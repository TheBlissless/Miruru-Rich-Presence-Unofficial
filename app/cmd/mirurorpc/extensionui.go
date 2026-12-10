//go:build windows

package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"mirurorpc/internal/update"
)

// Chrome will not auto-update an UNPACKED extension — by design the user
// reloads it by hand. What the app can do is own the folder the unpacked
// extension is loaded from: %AppData%\MiruroRPC\extension. The app keeps
// that folder in sync with the GitHub releases (the miruro-rpc-extension.zip
// asset, digest-verified), and Chrome — which watches a loaded unpacked
// folder — flags a ↻ on the extension's card in chrome://extensions when the
// files change. That single click is as automatic as an unpacked extension
// gets; truly zero-click needs the Chrome Web Store or an enterprise
// policy install (both documented in CHANGES.md).
func extensionDir() (string, error) {
	base, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "extension"), nil
}

// updateExtensionNow is the tray item: a manual check that also performs the
// one-time setup (creating the folder and explaining how to load it).
func updateExtensionNow(logger *log.Logger) {
	if updateRepo == "" || appVersion == "dev" {
		msgBox(appTitle, "This build cannot update the extension — it has no update\nrepository (VERSION and UPDATE_REPO in build.sh / build.bat).", mbIconInfo)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rel, err := update.Latest(ctx, updateRepo)
	if err != nil {
		msgBox(appTitle, "Could not check for the extension update:\n\n"+err.Error(), mbIconWarn)
		return
	}
	maybeUpdateExtension(rel, true, logger)
}

// maybeUpdateExtension refreshes the app-managed extension folder from rel —
// the same GitHub release the app updates itself from. On quiet checks
// (startup) a missing folder is left alone: the one-time setup needs the
// user, because only they can load the folder into Chrome (see
// updateExtensionNow).
func maybeUpdateExtension(rel *update.Release, manual bool, logger *log.Logger) {
	dir, err := extensionDir()
	if err != nil {
		return
	}
	installed := update.ReadExtensionVersion(dir)
	firstSetup := installed == ""
	if !manual && firstSetup {
		return
	}
	if !firstSetup && update.CompareVersions(rel.Tag, installed) <= 0 {
		if manual {
			msgBox(appTitle, "The Chrome extension files are up to date ("+installed+").\n\n"+
				"When a newer release ships, Miruro RPC refreshes this folder by\n"+
				"itself; Chrome then flags a ↻ on the extension's card in\n"+
				"chrome://extensions — one click applies it.", mbIconInfo)
		}
		return
	}
	a := rel.FindAsset(update.ExtensionAssetName)
	if a == nil {
		logger.Printf("extension: release %s has no %s asset", rel.Tag, update.ExtensionAssetName)
		if manual {
			msgBox(appTitle, "The "+rel.Tag+" release has no "+update.ExtensionAssetName+"\nasset, so the extension files cannot be refreshed from it.", mbIconWarn)
		}
		return
	}

	logger.Printf("extension: updating %s to %s (installed: %q)", dir, rel.Tag, installed)
	tmp, err := update.Fetch(context.Background(), a, filepath.Dir(dir))
	if err != nil {
		logger.Printf("extension: download: %v", err)
		if manual {
			msgBox(appTitle, "Could not download the extension files:\n\n"+err.Error(), mbIconError)
		}
		return
	}
	defer os.Remove(tmp)
	if err := update.Verify(tmp, a); err != nil {
		logger.Printf("extension: verify: %v", err)
		if manual {
			msgBox(appTitle, "The downloaded extension zip failed verification:\n\n"+err.Error(), mbIconError)
		}
		return
	}
	if err := update.ExtractExtensionZip(tmp, dir); err != nil {
		logger.Printf("extension: %v", err)
		if manual {
			msgBox(appTitle, "Could not update the extension folder:\n\n"+err.Error(), mbIconError)
		}
		return
	}

	if firstSetup {
		setClipboardText(dir)
		msgBox(appTitle, "The extension folder is ready.\n\n"+dir+
			"\n\n(path copied to the clipboard)\n\n"+
			"In Chrome, open chrome://extensions, enable Developer mode,\n"+
			"press \"Load unpacked\" and select that folder — once.\n\n"+
			"From then on Miruro RPC keeps the folder current; whenever the\n"+
			"files change, Chrome flags a ↻ on the extension's card —\n"+
			"click it to apply the new version.", mbIconInfo)
		return
	}
	msgBox(appTitle, "The extension files were updated to "+rel.Tag+".\n\n"+
		"Chrome flags a ↻ on the extension's card in chrome://extensions\n"+
		"when its files changed — click it once to apply the update.", mbIconInfo)
}
