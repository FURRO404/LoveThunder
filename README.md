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

## Install

### Linux (Flatpak)

1. Download `LoveThunder.flatpak` from the
   [latest release](https://github.com/FURRO404/LoveThunder/releases/latest).
2. Install it (Flatpak fetches the Freedesktop runtime from Flathub if you do not have it):
   ```sh
   flatpak install --user LoveThunder.flatpak
   ```
3. Start **Love Thunder** from your app menu (search "Love Thunder"), or run
   ```sh
   flatpak run io.github.lovethunder.LoveThunder
   ```

The first start opens the panel in your browser and puts an icon in the tray. Starting it again
from the menu opens the panel of the copy that already runs. Update by installing a newer bundle
the same way; remove it with `flatpak uninstall io.github.lovethunder.LoveThunder`.

No Flatpak? Each release also has `lovethunder-<version>-linux-amd64.tar.gz` (and arm64) with a
plain binary; check it against `SHA256SUMS`.

### Windows

Download `LoveThunder-Setup-<version>.exe` from the
[latest release](https://github.com/FURRO404/LoveThunder/releases/latest) and run it. No admin
rights are needed. It adds **Love Thunder** to the Start menu (and, if you tick it, the desktop),
and can start it when you log in. It runs in the notification area, without a console window.
`LoveThunder.exe` on the release page is the same app without an installer.

## Quick start

1. **War Thunder:** nothing to set up. The game serves its local web API on `127.0.0.1:8111`
   whenever it runs, in any game language. Love Thunder shows "War Thunder: not running" until
   the game starts, and game events arrive once you are in a battle.
2. **Lovense:** open Lovense Remote (PC) or Lovense Connect and pair your toy.
   - PC app: the default `127.0.0.1`, port `30010`, HTTPS (uses `https://127-0-0-1.lovense.club:30010`).
   - Phone: Lovense Remote > Discover > Game Mode > Enable LAN. Put the Local IP and port it shows
     into the panel (HTTP port `20010`, or HTTPS port `30010`).
3. Start Love Thunder (see [Install](#install)); the panel opens at `http://127.0.0.1:8112/`.
4. In the panel, type your **in-game nickname** (needed to tell your kills from everyone else's),
   pick the Lovense connection, press **Save connection settings**, then press **Test** on a rule.

It runs in the background with a **tray icon** and no window. Left-click the icon (or right-click >
**Open panel**) to open the panel; right-click > **Quit** sends `Stop` to the toy and exits.

It starts in **dry-run mode** (no toy, commands only show in the log). Switch the connection
to a real one when you are ready.

### Game language

Kills, deaths, fires and damage come from the HUD kill feed, which the game writes in its own
language. Love Thunder knows the kill feed phrases of all 21 game languages (English, French,
Italian, German, Spanish, Russian, Polish, Czech, Turkish, Chinese, Japanese, Portuguese,
Ukrainian, Serbian, Hungarian, Korean, Belarusian, Romanian, Traditional Chinese, HChinese,
Vietnamese). They are taken from the game's own lang files (see
[Kill feed phrases](#kill-feed-phrases)).

The **Game language** setting in the panel's War Thunder card is **Auto** by default: every
language is tried, and the panel shows the language the lines matched. Pick your language to
only try that one (plus English, which the game uses where a translation is missing).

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
  are not understood (a wrong game language setting, or a game update that changed the phrases)
  or a missing nickname.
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
python3 scripts/fake8111.py 18111 de   # the same battle with a German kill feed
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
- The repository is `FURRO404/LoveThunder` (`update.DefaultRepo` in `internal/update/update.go`);
  a fork can set `"updateRepo": "owner/repo"` in the config. The old placeholder
  `owner/LoveThunder` is never queried.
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

## Limits and unknowns

- The kill feed phrases of other languages come from the game's lang files and the way the
  game's battle log joins them (`<who> <phrase> <whom>`). Only English lines were seen in a live
  battle so far.
- Your nickname must be set; the API does not say which player you are.
- The `/mission.json` end values
  (`success` / `fail`) come from community knowledge and are not yet checked against a live battle.
- Assists: the game's kill feed phrases have no assist line. The rule only fires on an
  (English) line that says "assist", if one ever shows up.
- Eject / bail out: a "left the vehicle" line fires it at once. Without that line it is a guess:
  the vehicle disappears and no death line comes within 2.5 s.
- No Lovense rate limit is documented; Love Thunder sends at most one continuous update per second.

## Building from source

You only need this to work on Love Thunder; releases have ready-made packages.

```sh
go build -o lovethunder ./cmd/lovethunder && ./lovethunder -open
go test -race ./...           # unit tests (fixtures in internal/wt/testdata); the tray tests
                              # start a private dbus-daemon and skip if it is not installed
./scripts/build.sh            # dist/: linux amd64/arm64, LoveThunder.exe (no console), console exe
./scripts/package.sh          # dist/: Linux tarballs and SHA256SUMS-linux
flatpak-builder --user --install --force-clean build-dir packaging/flatpak/io.github.lovethunder.LoveThunder.yml
iscc packaging\windows\LoveThunder.iss   # Windows installer (Inno Setup), after build.sh
```

Dependencies (`fyne.io/systray`, `godbus/dbus`, `x/sys`) are vendored in `vendor/`, so builds and
the Flatpak need no network. After changing `go.mod`, run `go mod vendor`; CI checks it.

`.github/workflows/build.yml` checks gofmt, vets for Linux and Windows, runs the tests with `-race`
on Linux and natively on Windows (file lock, Run key), validates the `.desktop` and AppStream
files, and builds the binaries, the Windows installer and the Flatpak bundle. A `v*` tag also
publishes them, with the Linux tarballs and `SHA256SUMS`, as a GitHub release.

### Kill feed phrases

`internal/wt/hudlang_gen.go` is generated from the game's lang files by `scripts/genlang.py`
(Python 3; the `zstd` tool to read `lang.vromfs.bin`). Re-run it after a game update:

```sh
python3 scripts/genlang.py --game "/path/to/War Thunder"   # reads lang.vromfs.bin (or lang/*.csv)
python3 scripts/genlang.py --lang-dir path/to/lang         # or a folder with ui.csv, unlocks_streaks.csv
```

It reads the battle log keys of `ui.csv` (`NET_UNIT_KILLED_FM`, `NET_UNIT_KILLED_GM`,
`NET_UNIT_CRITICAL_HIT`, `NET_UNIT_CRITICAL_HIT_BURN`, `NET_UNIT_SEVERE_DAMAGE`,
`NET_PLAYER_HAS_CRASHED`, `NET_PLAYER_GM_HAS_DESTROYED`, `NET_PLAYER_EXITED`,
`NET_PLAYER_SHOT_BY_AIR_DEFENCE`) and the `streaks/*/other` award phrases of
`unlocks_streaks.csv`, and writes only those short phrases.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md), [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) and, for
security problems, [SECURITY.md](SECURITY.md) (private reporting, please).

## License

MIT License, copyright (c) 2026 Love Thunder contributors. See [LICENSE](LICENSE).
