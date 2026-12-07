# Love Thunder

A small background app that turns War Thunder events into Lovense toy actions.
Get a kill, the toy pulses. Catch fire, it buzzes louder and louder. Die, a hard burst, then quiet.
A web panel on `http://127.0.0.1:8112/` shows the links, the rules, a live log and a big STOP button.

One Go binary, no cgo, web panel built in, tray icon. Runs on Linux (plain or Flatpak) and Windows.

> **Disclaimer.** Love Thunder is an unofficial fan project. It is **not affiliated with or
> endorsed by Gaijin Entertainment** (War Thunder) **or Lovense** (Hytto). **Adults (18+) only.**
> Use it at your own risk; it comes with no warranty (MIT License). Keep the intensity and the
> strength cap low and STOP in reach. On first start the panel shows this notice and asks you to
> confirm you are 18 or older. See [Lovense terms](#lovense-terms) before you use it.

## How it works

```
War Thunder  --GET 127.0.0.1:8111-->  Love Thunder  --POST /command-->  Lovense Remote / Connect / Game Mode
 (/hudmsg, /indicators, /state,         rule engine                       (toy)
  /mission.json, /map_info.json)        + safety limits
                                         + panel on 127.0.0.1:8112
```

- It polls the game's local web API every 0.5 s. When the game is closed it retries every 3 s.
- It reads the HUD kill feed (`/hudmsg`), the vehicle gauges (`/indicators`), the aircraft
  flight state (`/state`), the battle result (`/mission.json`) and the map state (`/map_info.json`).
- It turns these into events, picks the best matching rule, and sends one Lovense command.

## Quick start

1. **War Thunder:** turn on the game's web map server (the `allowWebUi` option, off by default).
   Check that `http://127.0.0.1:8111` opens a map page while you are in a battle.
   **Set the game language to English.** Kills, deaths, fires and damage come from the HUD kill
   feed, and Love Thunder only understands its English text. In another language the game still
   connects, but those events never fire (the diagnostics page then shows a "No events seen" hint).
2. **Lovense:** open Lovense Remote (PC) or Lovense Connect and pair your toy.
   - PC app: the default `127.0.0.1`, port `30010`, HTTPS (uses `https://127-0-0-1.lovense.club:30010`).
   - Phone: Lovense Remote > Discover > Game Mode > Enable LAN. Put the Local IP and port it shows
     into the panel (HTTP port `20010`, or HTTPS port `30010`).
3. Run Love Thunder and open the panel:
   ```sh
   go build -o lovethunder ./cmd/lovethunder
   ./lovethunder -open
   ```
4. In the panel, type your **in-game nickname** (needed to tell your kills from everyone else's),
   pick the Lovense connection, press **Save connection settings**, then press **Test** on a rule.

It runs in the background with a **tray icon** and no window. Left-click the icon (or right-click >
**Open panel**) to open the panel; right-click > **Quit** sends `Stop` to the toy and exits.

It starts in **dry-run mode** (no toy, commands only show in the log). Switch the connection
to a real one when you are ready.

### Flags

| flag | meaning |
|---|---|
| `-open` | open the panel in the browser at start |
| `-port N` | panel port (default 8112, also in the config) |
| `-bind ADDR` | panel listen address (default `127.0.0.1`; other values expose the panel, see Safety) |
| `-mock` | force dry-run, never talk to a real toy |
| `-verbose` | verbose log: every 8111 answer and Lovense command (also a panel toggle) |
| `-diagnose` | print a redacted diagnostics report and exit (asks the running copy if there is one) |
| `-quit` | ask the running copy to stop the toy and exit (the Windows uninstaller uses it) |
| `-no-tray` | no tray icon, run headless (stop with Ctrl+C / SIGTERM, or the panel) |
| `-config PATH` | config file (default: see [Files](#files)) |

### One copy only

Only one Love Thunder runs per user. Starting it again (menu, desktop icon, autostart) does not
start a second copy: it opens the running copy's panel in the browser and exits. This uses an
OS file lock in the state folder (`flock` on Linux, `LockFileEx` on Windows), which the OS drops
if the app crashes, so there is never a stale lock to delete.

### Files

Love Thunder never writes next to its binary. It uses the per-user folders:

| | Linux | Flatpak | Windows |
|---|---|---|---|
| config | `$XDG_CONFIG_HOME/LoveThunder/config.json` (`~/.config/...`) | `~/.var/app/io.github.lovethunder.LoveThunder/config/LoveThunder/` | `%APPDATA%\LoveThunder\config.json` |
| state, lock | `$XDG_STATE_HOME/LoveThunder/` (`~/.local/state/...`) | `~/.var/app/io.github.lovethunder.LoveThunder/.local/state/LoveThunder/` | `%APPDATA%\LoveThunder\` |
| logs | `<state>/logs/` | `<state>/logs/` | `%APPDATA%\LoveThunder\logs\` |

Folders are created owner-only. If an old build left a `config.json` beside the binary or in
`./LoveThunder/`, it is copied to the new place on first start (the old file is left as is).

### Logs and diagnostics

- The log goes to `<state>/logs/lovethunder.log` (and to the console). It rotates at 1 MB and
  keeps 3 old files (`.1` .. `.3`). Token-like text is scrubbed before it is written.
- **Verbose log** (panel App card, `"verboseLog": true`, or `-verbose`) adds every 8111 answer and
  every Lovense command and reply.
- **Diagnostics** (panel footer link, or `lovethunder -diagnose`) shows the version, OS, paths,
  8111 reachability and the last answer per 8111 path, the Lovense link and toy list, the rule
  engine state (STOP latch, running cooldowns, enabled rules), and the recent app and panel log.
  A **hints** section names likely causes when nothing happens, such as HUD lines that arrive but
  are not understood (game not in English) or a missing nickname.
  **Copy diagnostics** copies a redacted version: tokens, IP addresses (127.0.0.1 kept), host
  names, toy ids and toy names, your nickname, other players' names and squad tags in HUD lines,
  and your home folder are replaced. Check it before you paste it.
  `-diagnose` never sends a toy command and does not need the app to be running.

### Tray icon

The right-click menu has **Open panel**, two grey status lines (War Thunder connected or not,
toy connected / dry-run / not reachable, plus a STOPPED line while STOP is latched) and **Quit**.
The hover text shows the same status.

- **Windows:** notification area icon. `LoveThunder.exe` is built with `-H=windowsgui`, so it has
  no console window. `LoveThunder-console.exe` is the same app with a console for logs.
- **Linux:** StatusNotifierItem over DBus (KDE, XFCE, Cinnamon, most panels; GNOME needs the
  AppIndicator extension). No terminal and no GTK needed. Left-click opens the panel where the
  desktop supports it; the menu always works.
- **No tray host?** If there is no DBus session bus, or no `org.kde.StatusNotifierWatcher` shows up
  within 5 s, it logs `no tray icon, running headless` and keeps running without the icon.
  Use `-no-tray` to skip the tray on purpose (servers, systemd).
- **Flatpak:** the manifest grants `--talk-name=org.kde.StatusNotifierWatcher` for the icon.

### Try it without the game

```sh
python3 scripts/fake8111.py 18111      # plays a short scripted tank battle as "PlayerOne"
./lovethunder -mock -open              # then set WT port 18111 and nickname PlayerOne in the panel
```

The panel also has **Simulate** (push any event through the rules) and **Test** (fire one rule).

## Safety

- **STOP** button (or **Esc**) sends `Stop` to every toy and latches output off until you press **Re-arm**.
- Global **cap** (max strength, default 60 %) and **intensity** (master multiplier, default 70 %).
- Every command has a time limit (`timeSec` never 0, max 12 s by default). Nothing runs forever.
- Per-rule cooldowns, a rate limit for continuous rules (G-load), and priorities: a running
  high-priority action (death) blocks lower ones.
- Lovense presets ignore the strength cap, so they are blocked unless you allow them.
- On exit (tray **Quit**, Ctrl+C, SIGTERM, logout) it sends `Stop`.
- The panel listens on `127.0.0.1` only by default. `-bind` (or `panelBind` in the config) can change
  that, but the panel has no password, so anyone who reaches it can drive the toy. Love Thunder
  prints a loud warning when the bind is not loopback.
- It checks the `Host` header (no DNS rebinding: only `localhost` and IP addresses pass), refuses
  cross-site requests (`Sec-Fetch-Site`, `Origin`), and every write needs an `X-Love-Thunder` header,
  which a web page cannot send to another site without a CORS preflight that is never allowed.
  Responses forbid framing and sniffing (CSP `frame-ancestors 'none'`, `nosniff`).
- No tokens or passwords: the local Lovense API needs none, and token-like text is scrubbed from
  the log anyway. The config file and its folder are owner-only (`0600` / `0700`); a config that
  others can read is tightened on start.

## Update check

Once a day (and when you press **Check now** in the panel's App card) Love Thunder asks the public
GitHub releases API for the latest release of one repository. If it is newer, the panel shows a
banner with a link to the release page and the tray menu shows an "Update available" line.

- It **only notifies**. It never downloads or installs anything.
- No telemetry: an anonymous `GET /repos/<owner>/<repo>/releases/latest` with a fixed
  `User-Agent: LoveThunder-update-check`. No version, id, nickname or cookie is sent.
- On by default; turn it off in the panel (App card) or with `"updateCheck": false` in the config.
- The repository is `update.DefaultRepo` in `internal/update/update.go` (placeholder
  `owner/LoveThunder`; set it before you publish a build), or `"updateRepo": "owner/repo"` in the
  config. While it is still the placeholder, no request is made at all.
- Links only ever point to `https://github.com/<owner>/<repo>/...`.

## Lovense terms

Our reading of the Lovense developer pages (December 2026, not legal advice; check them yourself,
they can change):

- [Standard API docs](https://developer.lovense.com/docs/standard-solutions/standard-api.html):
  the **local** API that Love Thunder uses (Lovense Remote on PC, or Game Mode on a phone on your
  LAN) needs **no developer token** and no account. Each request carries an `X-platform` header
  with the app name; Lovense Remote shows it ("Love Thunder"). Developer tokens and callback URLs
  are only for the **server** API (QR code pairing through Lovense's cloud), which Love Thunder does
  not use. If you build a server-API fork: a developer token comes from the Lovense developer
  dashboard and must stay on your server, never in client code.
- [Lovense Developer Agreement](https://www.lovense.com/app-develop-api): end users must be
  **18+**; no "Lovense" in app names and no implied endorsement; no repackaging or reselling the
  API; no sharing Lovense service data with other device makers or ad networks; the user must
  always be able to stop the device; tip-activated features and paid live content need Lovense's
  prior written approval or a separate license; the API is provided "as is".
- Using Lovense apps and toys is also subject to Lovense's own terms of use.

## Default rules

| rule | event | action |
|---|---|---|
| kill-ground | you destroy a ground target | heavy thump, stronger with streak |
| kill-air | you shoot down an aircraft | double snap, stronger with streak |
| kill-streak | 3rd+ kill since your last death | escalating wave |
| assist | assist line with your name (best effort) | gentle pulse |
| hit-enemy | you set afire / crit an enemy | short tick |
| damaged | you are crit or lose crew | jolt scaled by severity |
| on-fire | you are set afire | 8 s rising buzz |
| crew-lost | tank crew count drops | stutter |
| death | you are destroyed / shot down / crash | long hard burst, then stop |
| left-vehicle | vehicle gone with no death line (bail out, eject, J-out) | whoosh and drop |
| win / loss | mission ends | long wave / fade out |
| battle-start | map loads | double tap |
| achievement | "you has achieved ..." | sparkle |
| gload | aircraft G over 3 | vibration follows G (3G..9G) |
| low-fuel | fuel under 10 % | three slow pulses |
| stall (off) | high AoA at low speed | flutter |
| idle (off) | 20 s in battle with nothing happening | faint heartbeat |
| tank-speed (off) | tank speed 20..70 km/h | low rumble |

## Rules format

Rules live in the config file and can be edited in the panel (form or raw JSON).

```json
{
  "id": "kill-air", "name": "Air kill", "enabled": true,
  "event": "kill", "target": "air", "minStreak": 0, "minValue": null, "maxValue": null,
  "cooldownMs": 0, "priority": 50,
  "action": {
    "type": "pattern", "function": "Vibrate", "strength": 0.7,
    "steps": [1, 0, 1, 0, 0.3, 0], "stepMs": 130, "durationSec": 2,
    "scale": { "by": "streak", "from": 1, "to": 5, "min": 1, "max": 1.5 }
  }
}
```

- `event`: `kill assist hit_enemy damaged on_fire crew_lost death left_vehicle achievement battle_start win loss gload stall low_fuel idle speed`
- `target`: `air` / `ground` for kills; your own vehicle class (`tank`, `air`) for others.
- `action.type`: `function` (one level, `Vibrate Rotate Pump Thrusting Fingering Suction Depth Oscillate All`),
  `pattern` (up to 50 steps, each 0..1, step > 100 ms), `preset` (`pulse wave fireworks earthquake`), `stop`.
- Strengths are 0..1 of the toy range (Vibrate 0-20, Pump and Depth 0-3).
  Final = strength x scale factor x intensity, clipped to the cap.
- `scale`: factor goes from `min` at `from` to `max` at `to` of the event value (`by: value`) or kill streak (`by: streak`).
- The highest `priority` matching rule wins.

## Lovense API used

Local Standard API ("Game Mode"): `POST {base}/command`, JSON, header `X-platform`.
- `GetToys` for the toy list.
- `Function` with `action: "Vibrate:12"`, `timeSec`, optional `loopRunningSec` / `loopPauseSec`, `toy`, `apiVer: 1`.
- `Pattern` with `rule: "V:1;F:v;S:150#"`, `strength: "20;10;0"`, `apiVer: 2`.
- `Preset` with `name`.
- `Function` with `action: "Stop"`, `timeSec: 0` to stop.

The Lovense server API (QR code + developer token + callback URL) is not used. It needs a public
server, and the local API covers a PC or a phone on the same network.

## Autostart

Turn on **Start at login** in the tray menu or in the panel (Autostart card). It starts in the
background with the tray icon; a later launch just opens the panel (see [One copy only](#one-copy-only)).

- **Windows:** a `LoveThunder` value under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`.
  The installer's "Start when I log in" option sets the same value; uninstall removes it.
- **Linux:** an XDG autostart entry, `~/.config/autostart/io.github.lovethunder.LoveThunder.desktop`,
  pointing at the running binary.
- **Flatpak:** asks the Background portal (`org.freedesktop.portal.Background`, through the
  `org.freedesktop.portal.Desktop` permission the manifest already has). The desktop may ask you
  to allow it. The sandbox cannot see the host autostart folder, so the panel shows the portal's
  last answer; if you remove the entry by hand in your desktop settings, toggle it off and on.
- **systemd (optional, plain binary):** the XDG autostart entry above is the main path. If you
  prefer systemd, copy the binary to `~/.local/bin/`, then
  ```sh
  cp packaging/linux/lovethunder.service ~/.config/systemd/user/
  systemctl --user daemon-reload && systemctl --user enable --now lovethunder
  ```
  The unit starts with `graphical-session.target`, so it needs a desktop that starts that target
  (GNOME, KDE Plasma and most systemd-based sessions). Do not turn on both this unit and
  "Start at login": the second copy only opens the panel of the first and exits.

## Build and package

```sh
go test ./...                 # unit tests (fixtures in internal/wt/testdata); the tray tests
                              # start a private dbus-daemon and skip if it is not installed
./scripts/build.sh            # dist/: linux amd64/arm64, LoveThunder.exe (no console), console exe
flatpak-builder --user --install --force-clean build-dir packaging/flatpak/io.github.lovethunder.LoveThunder.yml
iscc packaging\windows\LoveThunder.iss   # Windows installer (Inno Setup), after build.sh
```

Dependencies (`fyne.io/systray`, `godbus/dbus`, `x/sys`) are vendored in `vendor/`, so builds and
the Flatpak need no network. After changing `go.mod`, run `go mod vendor`; CI checks it.

`.github/workflows/build.yml` checks gofmt, vets for Linux and Windows, runs the tests with `-race`
on Linux and natively on Windows (file lock, Run key), builds the binaries, the Windows installer
and a Flatpak bundle.

## Limits and unknowns

- Kills, fires and damage come from the English HUD kill feed. Other game languages will not match;
  set the game to English. No verified text for other languages is known yet, so none is guessed.
- Your nickname must be set; the API does not say which player you are.
- `/hudmsg` phrasing beyond `destroyed` (shot down, set afire, critically/severely damaged,
  has crashed, has been wrecked, has achieved) and the `/mission.json` end values
  (`success` / `fail`) come from community knowledge and are not yet checked against a live battle.
- Assists: no confirmed assist line in the 8111 feed. The rule only fires if one shows up.
- Eject / bail out is a guess: the vehicle disappears and no death line comes within 2.5 s.
- No Lovense rate limit is documented; Love Thunder sends at most one continuous update per second.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md), [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) and, for
security problems, [SECURITY.md](SECURITY.md) (private reporting, please).

## License

MIT License, copyright (c) 2026 Love Thunder contributors. See [LICENSE](LICENSE).
