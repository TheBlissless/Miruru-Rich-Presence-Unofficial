# Miruro Discord Rich Presence

Discord Rich Presence for [miruro.cx](https://miruro.cx) (and its mirrors
`.tv` / `.online`): shows what you're watching — with the episode progress
line — plus browsing screens for the homepage, anime pages and search.

```
┌──────────────────────────────────────────────┐
│  Watching Dragon Ball Z                      │
│  ┌────────┐  Dragon Ball Z                   │
│  │ ANILIST│  Episode 12: The New Threat      │
│  │ COVER  │  ▬▬▬▬▬▬▬●▬▬▬▬▬▬▬  18:12 / 24:00  │  ← media line
│  └────────┘                                  │
└──────────────────────────────────────────────┘
```

Two parts:

| Part | Folder | What it does |
| --- | --- | --- |
| Chrome extension (MV3) | `miruro-rpc-extension/` | Scrapes page state + player timing, POSTs it to the local app |
| Local tray app | `app/` (Go) | Relays to Discord's named pipe, system-tray icon, enable/disable, start-with-Windows, first-run autostart prompt |

Ready-built Windows x64 binaries are in `dist/`:

- `MiruroRPC-Portable.exe` — single portable exe, put it anywhere
- `MiruroRPC-Setup.exe` — installer, copies the app to `C:\Program Files\Miruro RPC` (adds an Add/Remove-Programs entry + uninstaller)

## What was fixed / added (vs. the old Node bridge)

- **The media line now works.** The old extension posted metadata and video
  timing from *different frames to different endpoints*, and the top frame
  (which has no `<video>`) kept overwriting the player's timing with
  `hasVideo:false`, so Discord never received a start+end pair. The new
  `content.js` builds **one complete activity in the top frame and posts it
  to a single `/activity endpoint**.
- **HLS duration fix.** Miruro's HLS player can report `duration = Infinity`
  or `0`. The real length is now taken from `video.seekable` when needed.
- **Embedded players.** If the player lives inside a cross-origin iframe,
  the new `iframe.js` relays its video state to the page via `postMessage`.
- **Browsing screens** for the homepage, trending/schedule/etc., search and
  anime info pages (with the anime cover on info pages).
- **Reconnects.** The app keeps retrying Discord's pipe every 15 s (start it
  before or after Discord, both work) and re-applies the activity after a
  reconnect. The old server died silently if Discord started later.
- **Tray app.** The Node.js bridge (`miruro-rpc-bridge/server.js` — you can
  delete that folder) is replaced by a ~7 MB static Go exe: system tray
  icon, `Enabled` on/off, `Start with Windows` on/off, single instance, no
  console window, file log at `%AppData%\MiruroRPC\log.txt`.
- **Tray toggles made reliable (1.2.0).** The tray library delivers menu
  clicks as a *non-blocking* send to an *unbuffered* channel — whenever the
  click handler was busy for a moment (a Discord pipe write, saving the
  config file, an open message box), the click was silently dropped and the
  checkbox never flipped. The click loop now only flips state and re-syncs
  the checkmarks from the real state (in-memory flag / registry); every
  slow operation runs in background goroutines, so no click can be lost.
- **Installer (1.2.0).** Asks whether to start the app right after
  installing (launches it de-elevated through `explorer.exe`, because the
  setup itself runs elevated) and creates a Start Menu shortcut, so
  Windows search / the Start menu finds "Miruro". Discord pipe writes now
  carry a 5 s deadline — a wedged pipe drops the connection and the
  reconnect cycle re-applies the presence.
- **Presence not showing at all (1.2.1).** Chrome blocks fetches made from a
  public page (`https://miruro.cx`) to `http://127.0.0.1` ("Local Network
  Access" policy) unless the user grants the site a special permission —
  the extension's POSTs never reached the app. The POST now goes through
  the extension's **background service worker** (`background.js`), which
  is a local initiator and is never blocked. Fallback to the old direct
  fetch only if messaging is unavailable.
- **Diagnostics (1.2.1).** The app now logs every activity POST and every
  push to Discord, and surfaces Discord error responses. The tray menu has
  a **Test presence** item that pushes a test activity straight to Discord
  (bypassing the browser), and the hover tooltip plus the status line
  reflect the enabled state ("presence off") — hovering no longer shows a
  stale "waiting…" while the menu says "connected".
- **Installer autostart (1.2.1).** The setup now also asks whether to start
  Miruro RPC automatically at Windows sign-in (writes the `HKCU\...\Run`
  entry for the installed path and marks the question answered in
  `config.json`, so the app does not ask again on first launch).
- **Wedged-pipe freeze fixed (1.2.2).** The Discord pipe is a synchronous
  handle that cannot take Go I/O deadlines, and the client held its lock
  while writing to it — one blocked write froze every later update (the
  tray, Test presence, everything). Pipe reads/writes are now enforced by
  a watchdog that aborts the syscall via `CancelIoEx`, frames are written
  under a separate write lock, and the client lock is never held during
  I/O.
- **Presence kept dying after a second or two (1.2.3).** 1.2.2's log
  revealed the deeper truth: Windows cannot run a pending read and a write
  on the *same synchronous* pipe handle — the first write after connect
  worked, then the read loop blocked the pipe and every later write hung
  until the watchdog killed the connection (`Der E/A-Vorgang wurde …
  abgebrochen`), Discord cleared the presence, and the cycle repeated. The
  pipe is now opened with **overlapped I/O** (`go-winio`): reads, writes
  and native deadlines all run concurrently. A second bug fed the cycle:
  each connection's ping goroutine survived its own connection's death
  and kept killing newer connections — pings and pong replies are now
  bound to their own connection.
- **Media times visible in the log (1.2.3).** Watching payloads log their
  `start`/`end`/`left` times, so a missing elapsed/remaining line on the
  Discord profile can be told apart from the extension never sending the
  times.
- **Decisive diagnostics (1.2.2).** Every log line carries the process id
  (two interleaved ids = two copies running). Every `SET_ACTIVITY`
  response from Discord is logged — `accepted` or `rejected (code …)` — so
  "no presence" is diagnosable from `log.txt`: no response line means the
  frame never left the app; a rejected line means Discord refused it.
  Handshake failures name their reason, and "listening" is only logged
  after the port bind actually succeeded.
- **Port conflict made clear (1.2.2).** If port 3721 is taken, the app
  probes whether the port-holder answers the app's own `/health`
  endpoint: "already running, check the tray" vs. "another program is
  using the port — end the old Node.js bridge's node.exe in the Task
  Manager".
- **Watch-page titles fixed (1.2.2).** The series title no longer falls
  back to the watch page's h1 (which is the *episode* title — details
  showed "Global Training" instead of "Dragon Ball Z"); watch pages now
  prefer `document.title`, and episode-number-like text ("Episode 12") is
  never used as a series or episode title (no more "Episode 12: Episode
  12").
- **"(Paused)" vanished while still paused (1.2.6).** The player lives in
  an embedded iframe whose state relay (`iframe.js`) re-reported only
  while *playing* — on pause it sent one report and went silent — while
  the top frame (`content.js`) dropped embedded-player data older than
  5 s. Result: the paused indicator showed right after pausing, then
  disappeared a few seconds later even though the episode was still
  paused. The relay now keeps a heartbeat while paused, and a stale
  report that said "paused" stays honored (a player cannot resume
  without firing a `play` event, which refreshes the report immediately)
  — only a stale *playing* report is dropped.
- **The presence only ever calls the service "Miruro" (1.2.6).** The
  Discord application the presence runs under is named "Miruro", and the
  extension's own lines say "Miruro" only. The title cleanup now also
  strips a leading site label ("Miruro.tv - Watch Dragon Ball Z") and
  rejects the bare site name with any domain suffix ("Miruro.com",
  "www.miruro.tv"), so no mirror's domain can leak into the anime-name
  line.

## Install

### 1. Chrome extension (required in both variants)

1. Open `chrome://extensions`
2. Enable **Developer mode** (top right)
3. **Load unpacked** → select the `miruro-rpc-extension` folder

Works in any Chromium browser (Chrome, Edge, Brave, Opera).

### 2a. Portable

Put `dist/MiruroRPC-Portable.exe` anywhere and run it. On first launch it
asks whether to start with Windows automatically (that is a `HKCU\...\Run`
entry pointing at the exe's current location; moving the exe? just launch it
once and the entry self-heals).

### 2b. Installer

Run `dist/MiruroRPC-Setup.exe` (UAC prompt). It installs to
`C:\Program Files\Miruro RPC` (app + `Uninstall.exe` + Add/Remove-Programs
entry), creates a **Start Menu shortcut** — so "Miruro" shows up in Windows
search and the Start menu — then asks whether to **start automatically at
Windows sign-in** (a `HKCU\...\Run` entry; the app will not re-ask) and
finally whether to **start the app right away** (it is launched de-elevated,
as your normal user). Uninstall from Windows *Settings → Apps* or by
running `Uninstall.exe` (the shortcut and the autostart entry are removed
with it).

### Requirements

- Windows 10/11 x64
- Discord **desktop app** running (the browser Discord has no local RPC)
- The tray app must be running while you browse (the extension shows nothing
  on its own)

## Tray menu

- **Discord: connected / waiting…** — status line (shows "presence off" while
  disabled)
- **Enabled** — checkbox, turns the Rich Presence on/off instantly
- **Start with Windows** — checkbox, adds/removes the autostart entry
- **Test presence (10 s)** — pushes a test activity straight to Discord,
  bypassing the browser: if the test shows up on your Discord profile but the
  page does not, the app is fine and the problem is extension-side
- **Exit**

## How it works

```
miruro.cx ──(content.js/iframe.js)──▶ background.js ──▶ POST http://127.0.0.1:3721/activity
                                     (service worker)          │
                                                       MiruroRPC.exe (tray app)
                                                                  │
                                                    \\.\pipe\discord-ipc-0 … 9
                                                                  │
                                                           Discord desktop app
```

The POST is made by the extension's background service worker, not by the
page: Chrome's "Local Network Access" policy blocks fetches from public
pages to `127.0.0.1`, but requests initiated by the extension itself are
local-to-local and always allowed. The app listens only on `127.0.0.1` and
answers the CORS preflight for the direct-fetch fallback. Nothing leaves
your machine.

Activity payload (`POST /activity`):

```json
{
  "clear": false,
  "type": 3,
  "details": "Dragon Ball Z",
  "state": "Episode 12: The New Threat",
  "largeImageKey": "https://s4.anilist.co/…/bx813.png",
  "largeImageText": "Dragon Ball Z",
  "startTimestamp": 1767100000000,
  "endTimestamp": 1767101440000,
  "statusDisplayType": 2
}
```

`startTimestamp`/`endTimestamp` are epoch **milliseconds**; while paused they
are omitted (state gets an " (Paused)" suffix instead, matching the original
design). The Discord client ID is the original app's
(`1577062623277490327`) — change `discordClientID` in
`app/cmd/mirurorpc/main.go` to use your own Discord application, then
rebuild.

## Screens (page states)

| Page | details | state | image |
| --- | --- | --- | --- |
| `/watch/...` | anime title | `Episode N: title` (+ ` (Paused)`) | AniList cover, media line while playing |
| `/info/...` | anime title | `Browsing Anime Details` | AniList cover |
| `/search?q=…` | `Searching Miruro` | `"query"` | Miruro logo |
| `/` | `Browsing Homepage` | `Home` | Miruro logo |
| `/trending`, `/schedule`, … | `Browsing Miruro` | `Trending`, `Schedule`, … | Miruro logo |

The logo image for browsing screens currently points at a public jsDelivr
copy of the project icon (`MIRURO_LOGO` in `content.js`). After you push this
to your own GitHub, swap in your own file, e.g.
`https://cdn.jsdelivr.net/gh/<you>/<repo>@main/miruro-rpc-extension/icons/icon128.png`.

## Build from source

Needs only [Go 1.24+](https://go.dev/dl/) (cross-compiles from any OS):

```bash
./build.sh        # Linux / macOS / WSL
build.bat         # Windows
```

Output: `dist/MiruroRPC-Portable.exe`, `dist/MiruroRPC-Setup.exe`
(embeds the app exe, icon resources, GUI subsystem, no console window).
Run the tests with:

```bash
cd app && go test ./internal/...
```

## Troubleshooting

- **No presence at all** → work through this list; the app's log at
  `%AppData%\MiruroRPC\log.txt` tells you which side fails:
  1. Tray icon there and the status line says "Discord: connected"? The app
     is fine. If not: is the Discord *desktop* app running? (The browser
     Discord has no local RPC.)
  2. Right-click the tray icon → **Test presence (10 s)**. If the test shows
     up on your Discord profile, the app→Discord link works and the problem
     is on the browser side; continue with 3.
  3. Any `http: activity` lines in the log while a Miruro tab is open?
     - **None** → the extension is not talking to the app: reload it
       (`chrome://extensions` → find "Miruro Discord Rich Presence" → reload
       icon ↻) and make sure the loaded folder is the `miruro-rpc-extension`
       from the current zip (it must contain `background.js`). The page
       console (F12) also prints `[Miruro RPC]` status messages.
     - **Lines present** → look for the matching `SET_ACTIVITY accepted` /
       `rejected` lines: no response line means the frame never left the
       app (pipe problem — check the `write failed` / `handshake failed`
       lines), a `rejected` line means Discord refused the payload.
  4. **Discord hides activities that were accepted.** If the log shows
     `SET_ACTIVITY accepted` but nothing appears on your profile, check
     Discord's own privacy setting: *Settings (gear next to your name) →
     Activity Privacy → "Display current activity as a status message"* must
     be **on**. With it off, Discord accepts every activity and silently
     never displays it. Also check the per-server override (right-click the
     server → Privacy Settings → Activity status) and that you look at your
     profile in the *same* Discord account.
- **Media line missing** → it only shows while the episode is actually
  playing (paused hides it) and needs the player to expose a duration.
- **Two Miruro tabs open** → the most recently active one wins for now.
- **Port** `3721` in use → either a second Miruro RPC instance (look in the
  tray; the app tells you) or another program — most likely the old Node.js
  bridge (`server.js`). End the `node` process in the Task Manager.
- **Two processes in the log** → every log line carries `[pid N]`;
  interleaved different ids mean two copies ran at the same time.

## Repo layout

```
miruro-rpc-extension/     Chrome MV3 extension (content.js, iframe.js, background.js, manifest.json, icons/)
app/
  internal/rpc/           Discord IPC client, activity mapping, HTTP server (+ tests)
  internal/winreg/        Registry helpers (autostart, Add/Remove Programs)
  cmd/mirurorpc/          Tray app entry point
  cmd/setup/              Installer/uninstaller entry point
dist/                     Built exes (gitignored, produced by build.sh/build.bat)
build.sh / build.bat      Build both exes
```

The old `miruro-rpc-bridge/` Node.js server is obsolete — delete it.
