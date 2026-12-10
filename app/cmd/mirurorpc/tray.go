//go:build windows

package main

import (
	_ "embed"
	"log"
	"time"

	"github.com/getlantern/systray"

	"mirurorpc/internal/rpc"
	"mirurorpc/internal/winreg"
)

//go:embed icon.ico
var iconICO []byte

// runTray sets up the system tray icon and menu. Blocks until Exit.
//
// Menu:
//   - Miruro RPC — Discord: <status>   (disabled status line)
//   - Enabled                         (checkbox: presence on/off)
//   - Start with Windows              (checkbox: HKCU Run entry)
//   - Test presence (10 s)            (push a test activity to Discord)
//   - Check for updates…              (look for a newer GitHub release)
//   - Update Chrome extension…        (set up / refresh the app-managed folder)
//   - Exit
func runTray(status *rpc.Status, client *rpc.Client, cfg Config, cfgPath string, logger *log.Logger) {
	systray.Run(func() { onTrayReady(status, client, cfg, cfgPath, logger) }, func() {})
}

// enabledOp is one queued settings apply: the config file is saved and the
// Discord presence is re-applied.
type enabledOp struct {
	enabled bool
	cfg     Config
	path    string
}

func onTrayReady(status *rpc.Status, client *rpc.Client, cfg Config, cfgPath string, logger *log.Logger) {
	systray.SetIcon(iconICO)
	systray.SetTooltip("Miruro RPC — Discord: waiting…")

	mStatus := systray.AddMenuItem("Discord: waiting for Discord…", "Connection to the Discord desktop app")
	mStatus.Disable()

	systray.AddSeparator()

	mEnabled := systray.AddMenuItemCheckbox("Enabled", "Show Discord Rich Presence", status.Enabled())
	mStartup := systray.AddMenuItemCheckbox("Start with Windows", "Run Miruro RPC at Windows sign-in", winreg.StartupEnabled())

	systray.AddSeparator()

	mTest := systray.AddMenuItem("Test presence (10 s)", "Push a test activity to Discord for 10 seconds")
	mUpdate := systray.AddMenuItem("Check for updates…", "Look for a newer Miruro RPC release on GitHub")
	mExt := systray.AddMenuItem("Update Chrome extension…", "Set up / refresh the app-managed unpacked extension folder")
	mExit := systray.AddMenuItem("Exit", "Quit Miruro RPC")

	// syncStatusText mirrors the Discord connection and the enabled state in
	// the status line and the tray tooltip. It also runs once at startup:
	// Discord may already have connected before the menu was built, which
	// would otherwise leave a stale "waiting…" hover text on the icon.
	syncStatusText := func() {
		up, on := status.DiscordUp(), status.Enabled()
		menu := "Discord: waiting for Discord…"
		tip := "Miruro RPC — Discord: waiting…"
		if up {
			menu = "Discord: connected"
			tip = "Miruro RPC — Discord connected"
		}
		if !on {
			menu += " — presence off"
			tip = "Miruro RPC — presence disabled"
		}
		mStatus.SetTitle(menu)
		systray.SetTooltip(tip)
	}
	syncStatusText()
	status.OnDiscordChange(func(up bool) { syncStatusText() })

	// One worker owns the slow side effects of the Enabled checkbox (config
	// file, Discord pipe writes), in order.
	applyCh := make(chan enabledOp, 64)
	go func() {
		for op := range applyCh {
			logger.Printf("tray: enabled=%v", op.enabled)
			if err := saveConfig(op.cfg, op.path); err != nil {
				logger.Printf("config save: %v", err)
			}
			if op.enabled {
				// Re-apply the last activity the extension sent.
				if last := status.Last(); last != nil && !last.Clear {
					client.SetActivity(last)
				}
			} else {
				client.Clear() // hide the presence immediately
			}
		}
	}()

	// Click handling. systray delivers a menu click as a NON-BLOCKING send to
	// an UNBUFFERED channel: whenever this loop is busy at the moment of the
	// click — a registry write, a file save, a Discord pipe write, an open
	// message box — the click is silently dropped and the checkbox never
	// flips. The loop therefore only flips in-memory state and re-syncs the
	// checkmarks; every slow operation runs in its own goroutine.
	go func() {
		for {
			select {
			case <-mEnabled.ClickedCh:
				enabled := !status.Enabled() // status is the single source of truth
				status.SetEnabled(enabled)
				if enabled {
					mEnabled.Check()
				} else {
					mEnabled.Uncheck()
				}
				syncStatusText()
				cfgC := cfg
				cfgC.Enabled = enabled
				applyCh <- enabledOp{enabled: enabled, cfg: cfgC, path: cfgPath}

			case <-mStartup.ClickedCh:
				// The registry is the single source of truth, and the
				// checkmark is re-synced from it afterwards (this also heals
				// a checkmark that went out of sync with reality).
				want := !winreg.StartupEnabled()
				go func() {
					logger.Printf("tray: start with windows=%v", want)
					if err := winreg.SetStartup(want); err != nil {
						logger.Printf("startup toggle: %v", err)
						msgBox(appTitle, "Could not change the startup entry: "+err.Error(), mbIconError)
					}
					if winreg.StartupEnabled() {
						mStartup.Check()
					} else {
						mStartup.Uncheck()
					}
				}()

			case <-mTest.ClickedCh:
				// Pushes a test activity straight to Discord, bypassing the
				// browser extension — the quickest way to tell an app
				// problem (nothing shows) from an extension problem (the
				// test shows up, the page does not).
				go func() {
					logger.Printf("tray: test presence (10 s)")
					client.SetActivity(&rpc.Activity{
						Type:    3,
						Details: "Miruro",
						State:   "Test — if you read this, app to Discord works",
					})
					time.Sleep(10 * time.Second)
					// Restore whatever the real state is.
					if last := status.Last(); status.Enabled() && last != nil && !last.Clear {
						client.SetActivity(last)
					} else {
						client.Clear()
					}
				}()

			case <-mUpdate.ClickedCh:
				// Runs in its own goroutine: the check involves network
				// requests and message boxes (the click loop must stay
				// responsive — see the comment above).
				go checkForUpdate(true, cfg, cfgPath, logger)

			case <-mExt.ClickedCh:
				// Own goroutine, for the same reason: the extension
				// refresh downloads a release asset and opens boxes.
				go updateExtensionNow(logger)

			case <-mExit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}
