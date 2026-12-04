# wiim

A fast terminal controller for WiiM speakers, in the spirit of lazygit. Volume,
playback, groups, inputs, EQ, presets and speaker settings for every WiiM on
your network, from one screen, plus one-line commands for scripts.

```
 ◉ WiiM                                                                                                       3 speakers
╭─ 1 Speakers ─────────────────────────────────╮╭─ 2 Player ───────────────────────────────────────────────────────────╮
│   Kitchen                              ■  30 ││ ░░▒▒▓▓████████▓▓▒▒  Too Long / Steam Machine                         │
│ ▸ Living Room                          ▶  24 ││ ░▒▓▓██▓▓▒▒▒▒▓▓██▓▒  Daft Punk · Alive 2007                           │
│     └ Living Room R (right)               24 ││ ▒▓██▓▒░    ░▒▓██▓▒  16-bit · 44.1 kHz · 320 kbps                     │
│                                              ││ ▓██▓▒░  ♪♪  ░▒▓██▓  ▅▅ ▆▆ ▄▄ ▃▃ ▅▅ ▂▂    ▁▁ ▃▃ ▁▁    ▁▁              │
│                                              ││ ▓██▓▒░  ♪♪  ░▒▓██▓  ██ ██ ██ ██ ██ ██ ██ ▇▇ ██ ▆▆ ▃▃ ▆▆ ▃▃ ▁▁ ▂▂ ▁▁  │
│                                              ││ ▒▓██▓▒░    ░▒▓██▓▒  ▶ Playing · Spotify · ⤮ shuffle      2:44 / 7:02 │
│                                              ││ ░▒▓▓██▓▓▒▒▒▒▓▓██▓▒  ━━━━━━━━━━━━━━━━━━────────────────────────────── │
│                                              ││ ░░▒▒▓▓████████▓▓▒▒                                                   │
│                                              ││ ░░░▒▒▒▓▓▓▓▓▓▒▒▒░░░  Volume ████████░░░░░░░░░░░░░░░░░░░░░░░░░░░░░  24 │
╰──────────────────────────────────────────────╯╰──────────────────────────────────────────────────────────────────────╯
╭─ 3 Settings · Living Room ───────────────────────────────────────────────────────────────────────────────────────────╮
│ ▸ Name          Living Room  enter                                              Model     WiiM Sound Lite            │
│   Group         Stereo pair main speaker                                        Address   192.168.1.20               │
│   Input         Spotify                                                         Wi-Fi     strong (-55 dBm)           │
│   EQ            choose a preset                                                 Firmware  5.2.829446                 │
│   Balance       centre                                                                                               │
│   Sleep timer   off                                                                                                  │
│   Status light  on or off                                                                                            │
│   Restart                                                                                                            │
╰──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────╯
 ↑↓ setting · enter change · ←→ panels · ? keys · q quit
```

- Finds your speakers by itself. No setup, no account, no cloud.
- Also finds other LinkPlay speakers, such as Audio Pro, including grouping on
  Audio Pro's second generation (see [Other LinkPlay speakers](#other-linkplay-speakers)).
- Three panels with lazygit's navigation: **← →** or **1 2 3** to move,
  **↑ ↓** and **Enter** inside, **Esc** to go back.
- **?** lists every key for where you are, and runs the one you pick, so
  there's nothing to memorise. The key bar at the bottom is clickable.
- Shows the album art of what's playing, in colour, with animated bars and
  the stream quality (bit depth, sample rate, bit rate).
- Group speakers, take them out of groups, and set each speaker's own volume.
- Works with the mouse too: click a speaker, scroll to change the volume.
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

Run `wiim` to open the controller. The screen has three panels:

1. **Speakers**: your speakers and groups
2. **Player**: what's playing, with its album art
3. **Settings**: the selected speaker's settings

Move between panels like in lazygit: **← →** (or **h l**, **Tab**), jump
with **1 2 3**, or click one. **Esc** goes back to Speakers. The focused panel
has a highlighted border, and the bar at the bottom shows its keys; you can
click those too.

| Panel | ↑ ↓ | Enter |
| --- | --- | --- |
| 1 Speakers | Choose speaker | All actions for the speaker |
| 2 Player | Volume | Play / pause |
| 3 Settings | Choose setting | Change it |

**?** opens the keys for the panel you're in, plus everything you can do with
the selected speaker. Pick one and press Enter to run it, so you never need to
remember a key.

These keys work in every panel:

| Key | Does |
| --- | --- |
| space | Play / pause |
| + - | Volume (also mouse scroll) |
| [ ] | Volume in bigger steps |
| , . | Back / forward 10 seconds |
| n b | Next / previous track |
| s R | Shuffle / repeat (off → all → one) |
| m | Mute |
| p | Presets |
| i e B | Input · EQ · balance |
| g a u | Join a group · add a speaker · ungroup or remove |
| z c | Sleep timer · rename |
| r | Scan for speakers again |
| q | Quit |

The **Enter** menu also has the status light and restarting the speaker.
Anything that interrupts playback asks first.

### Groups

The main speaker of a group is listed first, with the speakers following it
underneath. Playback controls always go to the main speaker; volume and mute
work per speaker, so you can balance a group room by room.

- **Join a group:** select a speaker, press `g`, pick the speaker to follow.
- **Build a group from the main speaker:** select it, press `a`, pick a speaker to add.
- **Leave:** select a follower and press `u`. On a main speaker, `u` ungroups everyone.

**Stereo pairs** (two speakers as left and right) can only be created in the
WiiM Home app. You can take a stereo pair apart here, and `wiim` warns you
first, but you'll need the WiiM Home app to pair them again.

> Grouping uses commands that aren't in WiiM's official documentation. They
> come from the WiiM community and are tested against simulated speakers, not
> yet on every model. If something doesn't work on yours, please open an issue.

### Commands

```bash
wiim list                    # speakers, volume and state
wiim status                  # what's playing
wiim vol 30 | +5 | -5        # set or change volume (wiim vol shows it)
wiim mute / wiim unmute
wiim play / pause / toggle / next / prev
wiim seek 1:30 | +10 | -10   # jump, or forward / back in seconds
wiim shuffle on|off
wiim repeat off|all|one
wiim input bluetooth         # wifi, bluetooth, line-in, optical, udisk
wiim eq "Bass Booster"       # wiim eq lists presets; wiim eq off
wiim preset 3                # wiim preset lists them

wiim groups                  # show groups
wiim -s kitchen join "living room"   # kitchen plays what living room plays
wiim -s kitchen leave
wiim -s "living room" ungroup

wiim sleep 30 | off          # sleep timer in minutes
wiim -s kitchen rename "Kitchen speaker"
wiim balance -0.5            # -1 left … 0 centre … 1 right
wiim light on|off            # status light
wiim reboot
```

Options:

- `-s, --speaker NAME` picks a speaker by part of its name, for example `wiim -s kitchen vol +5`. The default is the first main speaker.
- `--host IP` talks to a speaker directly and skips the network scan.
- `--json` gives JSON output for `list` and `status`.
- `WIIM_SPEAKER` and `WIIM_HOST` environment variables work like the options.

The addresses of the speakers it finds are cached, so commands after the first
one answer in a fraction of a second.

## Other LinkPlay speakers

WiiM speakers are built on LinkPlay, and so are speakers from several other
brands, such as Audio Pro. `wiim` finds them too, and works out how to talk to
each one:

- **Full control** for speakers with the same HTTP API as WiiM.
- **Audio Pro second generation** (A10 MkII, A15, C20 and others on firmware
  1.56+): their HTTP API is on port 4443 and only answers apps that present
  LinkPlay's client certificate, which `wiim` includes (see below). That API
  covers device info, grouping, inputs, renaming, the sleep timer and restart;
  playback, volume and what's playing come from the speaker's UPnP renderer.
  These models have no EQ, presets, balance, shuffle/repeat or status light.
- **Basic control** for anything else that only answers over UPnP: volume,
  mute, play/pause/next/previous/seek and what's playing.

Speakers can only be grouped with speakers of the same kind (WiiM with WiiM,
Audio Pro with Audio Pro).

Checked with an Audio Pro C20, A15 and two A10 MkII. Reading status, groups and
settings was checked on the speakers; changing them (volume, grouping, inputs,
renaming, sleep timer, restart) on Audio Pros so far only against simulated
speakers. Other brands are untested.

**About the certificate:** `internal/wiim/certs/linkplay_client.pem` is the
shared client certificate built into LinkPlay's apps, not tied to any user or
speaker. It comes from [linkplay-cli](https://github.com/ramikg/linkplay-cli)
and is the same file Home Assistant's LinkPlay integration (python-linkplay)
and pywiim use. It is only sent to speakers on your network, on port 4443.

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
certificate checks are skipped for these local requests. Speakers that refuse
port 443 are tried on port 4443 with LinkPlay's client certificate, and their
playback state comes from their UPnP media renderer (`AVTransport` and
`RenderingControl`, found from `/description.xml`). A speaker that doesn't
answer at all is left out rather than tried another way, so a slow WiiM is
never mistaken for a basic one.

Grouping (`multiroom:*`, `ConnectMasterAp:JoinGroupMaster`), balance and the
status light aren't in the official documentation; they come from the WiiM
community. Renaming takes plain text (older LinkPlay docs say hex, but current
firmware stores the text as given).

Album art comes from the `albumArtURI` the speaker reports (Spotify, TIDAL
and most streaming sources give one) and is drawn with half-block characters,
so it works in any terminal with colour. The bars are decoration: the speaker
plays the stream itself and never sends audio to your computer, so they move
while music plays but don't follow the sound.

Built with Go, [Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss).

## Related

[WiiM Volume](https://github.com/skrulling/wiim-volume) is a macOS menu bar app
that makes your keyboard's volume keys control a WiiM speaker.

## Development

```bash
go run ./cmd/wiim           # run the controller
go test ./...               # tests: use simulated speakers (internal/wiimtest)
```

Releases are built by GoReleaser when a `v*` tag is pushed.

## Licence

MIT. Not affiliated with WiiM or Linkplay.
