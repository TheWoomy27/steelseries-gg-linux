# SteelSeries GG for Linux

gg-linux runs SteelSeries GG on Linux: the Engine (device settings, key
bindings, macros, Prism lighting, GameSense), Sonar, Moments and QuickSet,
in GG's own interface. It runs **your own copy** of the official GG client
on Linux Electron and replaces the Windows services behind it.

![GG's Engine page on GNOME, listing an Apex 7, Aerox 5 Wireless, Alias and Arctis Nova 7](docs/screenshot-gnome.webp)

gg-linux is an unofficial project, not affiliated with or endorsed by
SteelSeries. Nothing from SteelSeries' installer is in this repository or
the AppImage: the setup script or the AppImage's setup window downloads the
installer from steelseries.com and unpacks it on your machine.

## How it works

- `ggd` (Go) serves the APIs the client talks to: the GG core, Engine,
  PrismSync, GameSense, Sonar and Moments. It talks to devices over hidraw,
  runs Sonar's audio on PipeWire, and puts GG's icon in the tray.
- `internal/devicert` runs SteelSeries' device specifications (the Engine's
  device DSL) on [golisp](https://github.com/steelseries/golisp), the
  interpreter the Engine embeds. All 606 device declarations in GG 126's
  489 specification files load.
- `client/linux` is the Electron bootstrap: it starts `ggd`, stands in for
  the client's handful of Windows-only calls, and loads the original
  client.
- `gg-setup` unpacks the client, device specifications, database
  migrations and images from the installer, and recovers the key for the
  device specifications from that installer's `SteelSeriesEngine.exe`.

## Install

### AppImage

Download `SteelSeries_GG-<version>-x86_64.AppImage` from the
[latest release](https://github.com/TheWoomy27/steelseries-gg-linux/releases/latest),
make it executable and run it:

    chmod +x SteelSeries_GG-*-x86_64.AppImage
    ./SteelSeries_GG-*-x86_64.AppImage

The first run opens a setup window. It downloads SteelSeries GG's installer
from steelseries.com (about 430 MB) or takes one you have, and imports it.
It also installs the udev rule for device access (it asks for your
password), and can start ggd at login and add GG to the application menu.
Run the AppImage with `--setup` to import a newer GG later.

The AppImage carries gg-linux, Electron 39 and 7-Zip. It needs glibc 2.34
or newer: Ubuntu 22.04, Debian 12, Fedora 35 and later. The recommended
packages below still come from your system. Where user namespaces are
restricted (Ubuntu 24.04's AppArmor rule), it runs Electron without its
sandbox. From a terminal it also runs gg-linux's programs, for example
`./SteelSeries_GG-*-x86_64.AppImage ggctl report`.

If you move the AppImage, run it once from its new place: it updates the
login service and the menu entry. To update gg-linux, replace the AppImage
with a newer one and run it; AppImageUpdate can also update it in place.

### From source

    git clone https://github.com/TheWoomy27/steelseries-gg-linux.git
    cd steelseries-gg-linux
    ./setup.sh

`setup.sh` installs gg-linux for your user:

1. Checks dependencies and offers to install missing packages with APT
   (Ubuntu, Mint, Debian), DNF (Fedora), rpm-ostree (Bazzite), or pacman
   (Arch and derivatives). Bazzite needs a reboot after package installation.
   Run setup again after that reboot.
2. Downloads SteelSeries GG's Windows installer from
   <https://steelseries.com/gg/downloads/gg/latest/windows> into
   `~/.cache/gg-linux` (about 430 MB). `--installer PATH` uses one you
   already have instead.
3. Builds gg-linux, imports the installer and runs `packaging/install.sh`.
4. Offers to install the udev rule for device access (sudo), then enables
   and starts ggd.

`--yes` answers its questions, and `--no-udev` / `--no-service` skip the
last two steps. Then open SteelSeries GG from your application menu.

Needed: Go 1.26 or newer (or Go 1.21+ with automatic toolchain downloads), a C
compiler and readline development files (for golisp), 7-Zip, curl, and
Electron 37 or newer. Electron 37 and 39 are tested.

[Dependency setup](docs/install.md) gives manual commands for each distribution,
a local Electron installation, and fixes for Go and Electron library errors.
`./setup.sh --deps-only` checks dependencies without downloading GG.
`GG_LINUX_ELECTRON` selects a custom Electron executable.

Recommended:

| Package | For |
| --- | --- |
| PipeWire, WirePlumber, `pactl` | Sonar, Prism's audio effects, Moments audio |
| ffmpeg, gpu-screen-recorder | Moments |
| wl-clipboard | text macros, sharing clips |
| xdg-utils | opening links and files |
| DeepFilterNet's LADSPA plugin, LSP plugins | Sonar's mic and chat effects |
| PipeWire's SOFA plugin, libmysofa | Sonar's spatial audio |

Recording macros reads every keyboard and mouse through `/dev/input`, so
your user has to be in the `input` group for it.

#### By hand

    go build -o bin/ ./cmd/...
    bin/gg-setup SteelSeriesGG<version>Setup.exe      # import into ~/.local/share/steelseries-gg
    packaging/install.sh                               # install for your user
    sudo cp packaging/70-steelseries-gg.rules /etc/udev/rules.d/   # device access
    systemctl --user enable --now steelseries-ggd.service          # start ggd at login

`install.sh` puts `ggd`, `ggctl`, `gg-setup` and the `steelseries-gg`
launcher in `~/.local/bin` (`PREFIX` changes that), adds a desktop entry
with GG's icon, and installs a systemd user service that starts `ggd` with
your graphical session. The launcher starts `ggd` itself when it is not
running.

### Updating

From source, pull and run `./setup.sh` again. It downloads a newer GG when there is one,
imports only when the installer changed, rebuilds and restarts ggd.

### Uninstalling

For the AppImage, delete it, then:

    systemctl --user disable --now steelseries-ggd.service
    rm ~/.config/systemd/user/steelseries-ggd.service ~/.local/share/applications/steelseries-gg.desktop
    rm ~/.local/share/icons/hicolor/*/apps/steelseries-gg.*
    sudo rm /etc/udev/rules.d/70-steelseries-gg.rules

For an installation from source:

    systemctl --user disable --now steelseries-ggd.service
    rm ~/.local/bin/{ggd,ggctl,gg-setup,steelseries-gg}
    rm -r ~/.local/lib/steelseries-gg
    rm ~/.local/share/applications/steelseries-gg.desktop ~/.config/systemd/user/steelseries-ggd.service
    rm ~/.local/share/icons/hicolor/*/apps/steelseries-gg.png
    sudo rm /etc/udev/rules.d/70-steelseries-gg.rules

GG's data (configurations, Sonar and Moments settings, the imported
client) is in `~/.local/share/steelseries-gg`, and the downloaded installer
in `~/.cache/gg-linux`; remove them too for a clean slate. Clips stay in
`~/Videos/SteelSeries Moments`. ggd also writes a `coreProps.json` into
Wine and Proton prefixes, under
`drive_c/ProgramData/SteelSeries/SteelSeries Engine 3`.

## What works

### Devices and configurations

- The home page, the Engine's gear page and each device's configuration
  pages, with the Engine's configuration migrations.
- Deploying configurations: settings, key mappings and the Apex keyboards'
  meta layer, re-applied when a device connects. A wireless mouse that
  misses settings while asleep gets them when it wakes. gg-linux writes
  nothing to a device until you change a setting in GG.
- Settings kept in the device's own memory, so they hold without ggd: on
  the Aerox 9 Wireless only so far, saved while the mouse is awake.
  Windows GG does this for every device; the others wait for someone to
  check them (`storesSettings` in `internal/engine/configs.go` says how).
- Parametric EQ presets for headsets, and the Arctis Nova 7 Gen 2's
  on-device EQ. With Sonar on, GG's Auto-Flatten EQ banner reports a
  headset EQ that stacks on Sonar's and flattens it when you ask.
- A wireless mouse plugged in by cable while its dongle is in.
- Bluetooth, for the devices GG supports over it: the Aerox 3, 5 and 9
  Wireless and the Apex Pro TKL and Mini Wireless keyboards. It needs the
  current udev rule (run `setup.sh` again). Tested with a virtual device
  only so far. The Arctis GameBuds have no Bluetooth support in GG, on
  Windows either; they work through their dongle.
- Mouse rotation on the mice where GG marks it "GG required" (Sensei and
  Rival Pro, Aerox 3 Wireless Gen 2): GG's Windows driver turns their
  motion, and on Linux ggd does, through a virtual copy of the mouse. It
  needs the current udev rule (run `setup.sh` again). Those mice also send
  their angle snapping and acceleration settings to that driver; ggd does
  not stand in for it there yet.
- Battery levels, and a desktop notification when a device's battery runs
  low, with GG's low battery sound.
- The tray icon: open GG, switch each connected device's configuration,
  sub-apps' menus, and Exit, which stops ggd and the client.

### Key bindings and macros

A configuration's keys can be bound to macros, OS shortcuts, other keys,
launching an application, switching configurations, text macros, GameSense
game events and switching Engine apps (PrismSync, ImageSync, GameSense
games).

- Devices with onboard macro memory (the Apex 7, Apex Pro and Apex 9
  keyboards, the Prime mice) play macros themselves; they are written with
  the key mappings, in the format Windows GG uses.
- ggd runs the rest. A key bound that way sends a spare key code the
  desktop ignores (unless the binding passes the input through); ggd reads
  the device's reports and plays the binding through a virtual keyboard
  and mouse on `/dev/uinput`. Text macros are pasted from the clipboard, as
  Windows GG pastes them.
- Launch Application offers the desktop's applications, `.desktop` files,
  AppImages and shell scripts.
- GG's macro editor, Quick Record and shortcut settings record from
  `/dev/input`. ggd reads only while GG records, and never grabs the
  devices.

### Sonar

Sonar runs on PipeWire, in classic and streamer mode: the Game, Chat,
Media, Aux and Microphone channels with their EQ, volumes, ChatMix and
devices; per-app routing; samples; fallback devices; the Arctis Nova 7's
ChatMix dial; device volumes and level meters; ClearCast, noise reduction,
noise gate and the compressor; smart volume; and spatial audio (virtual 7.1
for headphones or speakers, with reverb). Echo canceling is offered while
Sonar plays to speakers of any brand, where Windows offers it for
SteelSeries Arena speakers only. Effects whose plugins are missing are left
out. [docs/sonar.md](docs/sonar.md) describes how each part maps to
PipeWire.

### Moments

The clip library, the editor (trim, 9:16 crop, texts, audio tracks,
screenshots, montages), exports and the settings pages.

- Capture is off until you turn it on. Then Moments keeps the last minutes
  of the game (or the desktop, in desktop mode) in a replay buffer in RAM,
  and its shortcut saves a clip in `~/Videos/SteelSeries Moments`, with the
  game sound, chat and microphone on separate tracks.
- Recording uses gpu-screen-recorder when it is installed (it encodes on
  the GPU and keeps sound and picture in sync), else wf-recorder on
  Wayland or ffmpeg on X11.
- GG's Moments shortcuts (Alt+S saves a clip) are bound while capture is
  on; see [Global shortcuts](#global-shortcuts).
- Sharing: clips drag out of GG's share dialogs into Discord, browsers and
  file managers. Sharing to YouTube exports the clip into the Shared Clips
  folder, shows it in the file manager with its path on the clipboard, and
  opens YouTube's upload page; Windows GG uploads through SteelSeries'
  cloud instead.

On Wayland, Electron offers dragged files but cannot hand them over
(Chromium sends nothing for `text/uri-list`), so the launcher preloads a
small library, `packaging/dragfix.c`, that answers for it on GG's Wayland
connection.

### Prism

ggd renders PrismSync lighting and sends it to the devices made for it
(Apex 7, Alias, the Aerox 3 and 5 Wireless and others), which follow Prism
as soon as they connect. A device switched out of Prism gets its own
configuration's lighting back.

- Configurations, presets, the device canvas, and the Off, Single color,
  Breathe and Color shift effects on any selection of keys and zones.
- The idle layer and the reactive one (Line, Ripple and Fade on key
  presses). ggd reads key reports only while a configuration uses one of
  these layers.
- The Audio Visualizer, from the default output or the one picked in its
  menu, through PipeWire.
- Reflect, which copies the focused monitor through wlr-screencopy
  (Hyprland, sway and other wlroots compositors) at most 10 times a second,
  when the screen changes. It costs the compositor some CPU (Hyprland:
  about 10% of a core on a 2560x1440 monitor). On KDE Plasma it asks KWin
  for a PipeWire stream of the monitor, scaled down to 180 pixels high on
  the GPU, and reads it with GStreamer: this needs GStreamer's PipeWire
  plugin (`pipewire-gstreamer` on Fedora, `gstreamer1.0-pipewire` on
  Debian/Ubuntu, `gst-plugin-pipewire` on Arch). Elsewhere (GNOME, and
  X11 sessions) the desktop's screen sharing portal asks once which
  monitor to share, remembers the choice, and Reflect follows that monitor
  rather than the focused one; it needs the same GStreamer pieces, and the
  desktop shows its screen sharing indicator while Reflect is on. Declined,
  it asks again ten minutes later at the earliest.
  `GG_LINUX_REFLECT_CAPTURE` set to `screencopy`, `kde` or `portal` picks
  the way.
- On Hyprland and KDE Plasma (Wayland), lighting dims or goes off while
  every monitor sleeps, as each configuration's "When Monitor Sleeps" says.
- ImageSync plays a GIF on per-key keyboards.

GG's previews of the Audio Visualizer and Reflect use made-up sound and a
made-up picture.

### GameSense

- Lighting: games that use the GameSense SDK light keys and zones with
  their handlers, as the Windows Engine runs them (static, gradient and
  ranged colours, flashing, percent and count bars, context colours and
  22x6 bitmaps), drawn over Prism's lighting until the game stops or goes
  quiet for its timeout.
- Screens: games' screen handlers show on the Apex OLED (text, progress
  bars, GG's event icons and pictures), timed and repeated as on Windows.
  The Engine's own screen apps, Now Playing (from MPRIS players), System
  Stats and Clock, are in Engine > Apps.
- GG's Apps page lists the games, with their switch, and its GameSense
  page edits a game's effects per device.
- Native games find ggd through `SteelSeries Engine 3/coreProps.json` in
  the data folder. For Windows games under Proton or Wine, ggd writes that
  file into every prefix it finds: Steam's in each library (new ones as
  soon as Proton makes them), `~/.wine`, Lutris and umu prefixes in
  `~/Games`, Heroic's and Bottles'.

### QuickSet

A game profile is deployed while its game is in front (Steam games by
app id, others by install folder, Wine and Proton ones too) and Default
comes back when it is not. Device configurations and the Sonar Game
preset follow the profile, and a game with a Sonar preset gets a profile
made from it. Profiles are off until you turn them on in QuickSet. On KDE
Plasma ggd learns which window is in front from a small KWin script it
loads while it runs; Wayland has no portable way to tell elsewhere, so
there a running game counts as in front. The profile
shortcuts (QuickSet's settings) are bound while profiles are on; see
[Global shortcuts](#global-shortcuts).

### Global shortcuts

Wayland lets no application grab keys, so ggd asks the desktop to bind
GG's Moments shortcuts (while capture is on) and QuickSet's profile
shortcuts (while profiles are on, for those with a profile):

- On Hyprland, through hyprctl, except keys your configuration already
  uses. A key changed in GG is rebound at once.
- On KDE Plasma 6, GNOME 48 and other desktops whose portal has
  GlobalShortcuts, through the desktop portal. The first time, the desktop
  asks you to confirm them, with GG's keys filled in. They are then listed
  under SteelSeries GG in System Settings → Keyboard → Shortcuts (KDE), and
  the desktop keeps the key set there: change a key there, not in GG.
- Elsewhere, bind keys to `ggctl moments clip|mic|desktop|toggle` and
  `ggctl profile 1`…`5` in your desktop's settings.

Ctrl+Alt+F1 to F12 are never bound: they switch virtual terminals.

### Desktop integration

- On tiling compositors (Hyprland, sway), GG's secondary windows float at
  GG's size and the main window tiles. Hyprland ignores the minimize
  button.
- On machines with two kinds of GPU (an Intel iGPU and an NVIDIA card, say)
  the launcher points Chromium at the GPU driving the displays.
- GG's Auto-run setting enables or disables the ggd user service.
- Where Windows GG draws an overlay over the game, gg-linux shows a
  desktop notification: a low battery, a QuickSet profile switching, a
  Moments clip saved, capture or desktop capture going on. Each follows
  its switch in GG's "Overlays and Notifications" settings.
- The client's error reports to SteelSeries (Sentry) are blocked: errors
  from a client running on gg-linux are not theirs to look into.

## Not supported

- SteelSeries account sign-in. GG runs signed in to a local profile (your
  Linux user), so Sonar and Moments open offline. Log Out works as in GG
  (it also switches Sonar off); "I don't have a SteelSeries account",
  "Skip this step" and "Continue anyway" sign the local profile back in.
- Firmware updates, on purpose: gg-linux never flashes a device.
- GameSense vibration, cooldown timers (an effect of GG's older per-key
  lighting editor, for the Apex M750/M800, Apex 3 and MSI keyboards) and
  the Moments record toggle as a key binding.
- Sonar's keyboard shortcuts and its overlays (their settings pages are
  there, and empty or without effect).
- The Engine's older PrismSync app. Its switch is kept but, as on Windows,
  the Prism tab lights its devices whether it is on or off; "Configure" on
  the app opens the Prism tab.

## Tested hardware

Tested on Hyprland and GNOME (CachyOS) with an Apex 7, an Aerox 5 Wireless,
an Alias and an Arctis Nova 7 Gen 2, on Electron 37 and 39. Other devices
run on the same device specifications as on Windows and are expected to
work, but are untested. The Aerox 5's extra side buttons are read from
where that mouse reports them, so other mice's extra buttons may need work.

Reports from other devices and desktops are welcome: open an issue with
your device and a report from `ggctl report` (see below).

## Troubleshooting

- **Reporting a problem:** run `ggctl report`. It writes
  `gg-linux-report-<date>.txt` in the current folder, with your system, your
  SteelSeries devices, whether GG can reach them, and the end of each log.
  Your home folder, user and host names and e-mail addresses are replaced.
  Read it, then attach it to your issue.
- **More detail for a device problem:** turn on debug logging, do the thing
  that fails, then run `ggctl report`:

  ```sh
  systemctl --user set-environment GG_LINUX_DEBUG=1
  systemctl --user restart steelseries-ggd
  ```

  Turn it off again with `systemctl --user unset-environment GG_LINUX_DEBUG`
  and another restart.
- **One device at a time:** `GG_LINUX_ONLY_DEVICES=1038:1852,0111:1854`
  (vendor:product in hex, as `ggctl hid` lists them) makes ggd use only
  those devices and leave the others alone.
- ggd's log: `journalctl --user -u steelseries-ggd`, also in
  `~/.local/share/steelseries-gg/Logs/ggd.log`.
- The client's log: `~/.local/share/steelseries-gg/Logs/client.log`.
- GG does not see a device: check the udev rule is installed, then replug
  the device.
- `ggctl` talks to devices directly: `ggctl devices`, `ggctl apis 1852`,
  `ggctl read 1852 read_battery_status`, `ggctl call 22a1 get_headset_status`.
  It also drives Moments in the running ggd: `ggctl moments clip` saves a
  clip, and `ggctl moments toggle|mic|desktop|status` switch capture, the
  microphone and desktop capture. `ggctl profile N` deploys the QuickSet
  profile on GG's profile shortcut N.

## Development

    go build ./... && go test ./...

Tests that need a desktop, devices or a private PipeWire are skipped unless
their environment variable is set; the comment above each test says which.
Sonar's PipeWire tests are described in [docs/sonar.md](docs/sonar.md#tests),
and `python3 packaging/dragfix_test.py` tests the drag fix.

To run a source checkout without installing, point the launcher at it:
`GG_LINUX_GGD=$PWD/bin/ggd GG_LINUX_BOOTSTRAP=$PWD/client/linux/bootstrap.js packaging/steelseries-gg`.

`tools/gorev` inspects stripped Go binaries, which is how the GG core,
Engine and PrismSync APIs were mapped; `tools/sonar-oracle` checks Sonar's
config upgrades against Sonar's own code.

`tools/gg-check/check.sh INSTALLER OUTDIR` checks a SteelSeries GG installer
against what gg-linux handles: the import, the client patches, the device
specifications and database migrations, and the API calls and routes new
since the version in `tools/gg-check/known`. A daily workflow
([gg-update.yml](.github/workflows/gg-update.yml)) runs it on each new GG
that steelseries.com serves and opens an issue with the report. Once ggd
handles a new version, `check.sh --update` records it in `known`.

## License

gg-linux is licensed under the GNU General Public License v3.0; see
[LICENSE](LICENSE). SteelSeries, GG, Sonar, Moments, Prism and GameSense
are trademarks of SteelSeries ApS. The GG client and device specifications
gg-linux runs are SteelSeries' and come from your own copy of their
installer.
