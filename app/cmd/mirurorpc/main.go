//go:build windows

// Miruro Discord RPC — local tray app.
//
// It replaces the old Node.js bridge server.js: a tiny loopback HTTP server
// (127.0.0.1:3721) receives the activity from the browser extension and
// relays it to Discord's local RPC named pipe. The app lives in the system
// tray, can be enabled/disabled, offers "Start with Windows", and asks on
// first launch whether it should start automatically.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"time"

	"mirurorpc/internal/rpc"
	"mirurorpc/internal/update"
	"mirurorpc/internal/winreg"
)

const (
	appTitle        = "Miruro RPC"
	httpAddr        = "127.0.0.1:3721"
	discordClientID = "1577062623277490327"
)

// Stamped in by build.sh / build.bat via
// -ldflags "-X main.appVersion=… -X main.updateRepo=…". The "dev" defaults
// (a plain `go build` / `go run`) disable the self-updater; updateRepo is
// the "owner/name" of the GitHub repo whose Releases are the update feed.
// It must point at the repo that publishes the releases — a fork must not
// silently "update" itself with the upstream's exes.
var (
	appVersion = "dev"
	updateRepo = ""
)

func main() {
	// A relaunch right after a self-update passes -updaterestart: the
	// previous instance is exiting, so wait for it to release the
	// single-instance mutex (and its port) instead of showing "already
	// running".
	waitForExit := len(os.Args) > 1 && os.Args[1] == "-updaterestart"
	if alreadyRunning(waitForExit) {
		msgBox(appTitle, "Miruro RPC is already running. Look for its icon in the system tray.", mbIconInfo)
		return
	}

	cfg, cfgPath := loadConfig()
	logger := initLog()

	status := rpc.NewStatus(cfg.Enabled)
	client := rpc.NewClient(discordClientID, status, logger)
	ctx := context.Background()

	go client.Run(ctx)
	go func() {
		if err := rpc.StartServer(httpAddr, status, client, logger); err != nil {
			logger.Printf("http server error: %v", err)
			if httpPortServesApp() {
				msgBox(appTitle, "Miruro RPC is already running. Look for its icon in the system tray.", mbIconInfo)
			} else {
				msgBox(appTitle,
					"Miruro RPC could not listen on port 3721: another program is using it.\n\n"+
						"If the old Node.js bridge (server.js) is still running, end the \"node\" process in the Task Manager.",
					mbIconError)
			}
			os.Exit(1)
		}
	}()

	// First launch: ask about autostart once. Later launches self-heal the
	// Run entry so a moved portable exe keeps working.
	if !cfg.StartupPrompted {
		if msgBoxYesNo(appTitle, "Start Miruro RPC automatically when you sign in to Windows?") {
			if err := winreg.SetStartup(true); err != nil {
				logger.Printf("autostart: %v", err)
			}
		}
		cfg.StartupPrompted = true
		if err := saveConfig(cfg, cfgPath); err != nil {
			logger.Printf("config save: %v", err)
		}
	} else if winreg.StartupEnabled() {
		if err := winreg.SetStartup(true); err != nil {
			logger.Printf("autostart refresh: %v", err)
		}
	}

	// Self-update: remove the leftover of a previous in-place update, and
	// look for a newer release a few seconds after startup (the tray menu
	// also has a manual "Check for updates…"). The check is quiet unless an
	// update is found.
	if exe, err := os.Executable(); err == nil {
		update.RemoveStaleOld(exe)
	}
	go func() {
		time.Sleep(5 * time.Second)
		checkForUpdate(false, cfg, cfgPath, logger)
	}()

	runTray(status, client, cfg, cfgPath, logger)
}

// httpPortServesApp reports whether something on our port already answers
// the app's /health endpoint with ok:true (another Miruro RPC instance). If
// not, whatever holds the port is a different program — most likely the old
// Node.js bridge.
func httpPortServesApp() bool {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + httpAddr + "/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var out struct {
		OK bool `json:"ok"`
	}
	return json.NewDecoder(resp.Body).Decode(&out) == nil && out.OK
}
