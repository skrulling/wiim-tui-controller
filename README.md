# wiim

A fast terminal controller for WiiM speakers. Volume, playback, inputs, EQ and
presets for every WiiM on your network, from one screen, plus one-line commands
for scripts.

```
 ◉ WiiM                                                        3 speakers

 ▸ Living Room                                           ▶ Spotify   24
   └ Living Room Right  right                                        24
   Kitchen                                               ■ Idle      30

╭──────────────────────────────────────────────────────────────────────╮
│  Aruarian Dance                                                      │
│  Nujabes · Samurai Champloo Music Record: Departure                  │
│                                                                      │
│  ▶ Playing · Spotify                                    0:57 / 4:10  │
│  ━━━━━━━━━━━━━━━───────────────────────────────────────────────────  │
│                                                                      │
│  Volume ███████████████░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░  24  │
╰──────────────────────────────────────────────────────────────────────╯
 ←→ volume · space play/pause · m mute · ? all keys · q quit
```

- Finds your speakers by itself. No setup, no account, no cloud.
- Shows stereo pairs and groups, what's playing, and a live progress bar.
- A single small program for macOS, Linux and Windows, with nothing else to install.

## Install

**macOS and Linux**

```bash
curl -fsSL https://raw.githubusercontent.com/skrulling/wiim-tui-controller/main/install.sh | sh
```

This puts `wiim` in `/usr/local/bin` (or `~/.local/bin`). Run the same line to update.

**With Go**

```bash
go install github.com/skrulling/wiim-tui-controller/cmd/wiim@latest
```

**Windows, or by hand:** download the archive for your system from
[Releases](https://github.com/skrulling/wiim-tui-controller/releases), unzip it
and put `wiim` somewhere on your PATH.

## Use

Run `wiim` to open the controller.

| Key | Does |
| --- | --- |
| ↑ ↓ | Choose speaker |
| ← → or - + | Volume down / up |
| [ ] or H L | Volume in bigger steps |
| m | Mute / unmute |
| space | Play / pause |
| n b | Next / previous track |
| 1–9 | Play preset |
| p | List presets |
| i | Switch input (Wi-Fi, Bluetooth, line-in, optical, USB) |
| e | EQ preset |
| r | Scan for speakers again |
| ? | All keys |
| q | Quit |

In a stereo pair or group, the main speaker is the one you control; the others
follow it and are listed underneath.

### Commands

```bash
wiim list                    # speakers, volume and state
wiim status                  # what's playing
wiim vol                     # current volume
wiim vol 30                  # set volume
wiim vol +5                  # change volume
wiim mute / wiim unmute
wiim play / pause / toggle / next / prev
wiim input bluetooth         # wifi, bluetooth, line-in, optical, udisk
wiim eq                      # list EQ presets
wiim eq "Bass Booster"       # or: wiim eq off
wiim preset 3                # play preset 3 (wiim preset lists them)
```

Options:

- `-s, --speaker NAME` picks a speaker by part of its name, for example `wiim -s kitchen vol +5`. The default is the first main speaker.
- `--host IP` talks to a speaker directly and skips the network scan.
- `--json` gives JSON output for `list` and `status`.
- `WIIM_SPEAKER` and `WIIM_HOST` environment variables work like the options.

The addresses of the speakers it finds are cached, so commands after the first
one answer in a fraction of a second.

## Troubleshooting

- **No speakers found:** this computer must be on the same network as the
  speakers, and the network must allow device discovery (mDNS). Guest Wi-Fi often
  doesn't allow it. You can always use `--host <speaker IP>`; the IP is shown in
  the WiiM Home app under the speaker's settings.
- **macOS asks about local network access:** allow it. It's needed to find and
  talk to the speakers.
- **A command fails on one model:** not every WiiM has every input. The API
  responds with an error, which `wiim` shows.

## How it works

`wiim` uses the speakers' local HTTPS API, as documented by WiiM in
[HTTP API for WiiM Products](https://www.wiimhome.com/pdf/HTTP%20API%20for%20WiiM%20Products.pdf).
It finds speakers with mDNS (`_linkplay._tcp`) and reads each one's role in a
group from `getStatusEx`. The speakers use a self-signed certificate, so
certificate checks are skipped for these local requests.

Groups use `multiroom:getSlaveList`, which isn't in the official documentation.

Built with Go, [Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss).

## Related

[WiiM Volume](https://github.com/skrulling/wiim-volume) is a macOS menu bar app
that makes your keyboard's volume keys control a WiiM speaker.

## Development

```bash
go run ./cmd/wiim           # run the controller
go test ./...               # tests (no speakers needed)
```

Releases are built by GoReleaser when a `v*` tag is pushed.

## Licence

MIT. Not affiliated with WiiM or Linkplay.
