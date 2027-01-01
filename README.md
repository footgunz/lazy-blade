# lazy-blade

A lightweight, pure-Go replacement utility for controlling per-key RGB keyboard lighting, brightness, lid logo lighting, and performance/fan curves on a **Razer Blade 14 (2021, RZ09-0370)**—with **zero Razer Synapse, zero OpenRazer DKMS, zero custom drivers, zero Zadig/WinUSB, zero CGO, and zero Admin/root rights**.

## Platform Support

| Platform | Transport | Sensors | Background Mode | Status |
| --- | --- | --- | --- | --- |
| **Windows** (`amd64`) | Native `setupapi.dll` + `hid.dll` (`dwDesiredAccess = 0`) | `nvml.dll` (GPU) + `GetSystemTimes` (CPU load) | Native Win32 system tray + `HKCU\...\Run` | **Hardware verified** |
| **Linux** (`amd64`) | Direct `/dev/hidraw` ioctls + `udev` `uaccess` rule | `/sys/class/hwmon` (`k10temp`) + Optimus-safe `nvidia-smi` | Headless daemon (`systemd --user` / XDG autostart) | **Experimental** ([docs/05-linux.md](docs/05-linux.md)) |

## Features

- **Driver-free HID control:** Talks directly to `VID_1532&PID_0270` USB interface `02` (`MI_02`) using the verified 90-byte Razer Feature Report protocol—no Synapse, no WinUSB/Zadig on Windows, and no OpenRazer kernel modules on Linux.
- **Visual Blade 14 keyboard editor (`//go:embed`):** Accurate 78-key layout with click, Ctrl/Shift-click, marquee drag-select, paint-brush drag mode, quick-select groups (WASD, Arrows, Function row, etc.), color swatches, brightness slider, lid logo toggle, and live hardware preview.
- **Performance & Fan Curve control:** Balanced / Custom (CPU & GPU boost) modes, Hardware Auto / Manual RPM (`3300–5400 RPM`) / interactive draggable **Temp → Fan RPM curve** driven by live GPU temperature (and `max(CPU, GPU)` on Linux) with hysteresis, conservative `78 °C` default fail-safe (`65–82 °C` configurable, 4 °C cooldown), and automatic Hardware-Auto revert on exit/sleep/sensor loss.
- **Smart wake/idle repaint watcher:** Detects return from hardware backlight idle and system sleep/resume to immediately repaint your custom layout and lid logo state (eliminating the firmware's rainbow fallback), with an optional *"Always keep awake"* mode.
- **Minimal footprint + CLI:** Opens the embedded editor in a clean chromeless Chromium/Edge/Chrome `--app` window (0 MB GUI overhead when closed) and provides full CLI control for scripting.

## Build

Requires only Go 1.22+ (zero external dependencies, zero CGO):

```powershell
# Using Taskfile (recommended)
task check        # vet + test + build for current OS
task build        # build for current OS (Windows: .exe + -cli.exe; Linux: dist/lazy-blade)
task build-linux  # cross-compile dist/lazy-blade-linux-amd64
task run          # build and open visual editor

# Or directly via PowerShell on Windows
.\build.ps1
```

Windows build produces:
- `dist\lazy-blade.exe` — Windowless Windows tray + visual editor binary (for daily use & autostart)
- `dist\lazy-blade-cli.exe` — Console CLI binary (for terminal usage & scripting)

Linux build produces:
- `dist/lazy-blade` (or `dist/lazy-blade-linux-amd64` via `task build-linux`) — Single static binary for both CLI and daemon/UI modes.

## Usage

### Windows

```powershell
# Launch system tray daemon + smart wake watcher (or double-click dist\lazy-blade.exe)
.\dist\lazy-blade.exe

# Launch tray and immediately open the visual keyboard editor
.\dist\lazy-blade.exe ui

# CLI commands (use lazy-blade-cli.exe for terminal output)
.\dist\lazy-blade-cli.exe status
.\dist\lazy-blade-cli.exe profiles
.\dist\lazy-blade-cli.exe apply "Default (WASD)"
.\dist\lazy-blade-cli.exe brightness 70
.\dist\lazy-blade-cli.exe logo off
.\dist\lazy-blade-cli.exe fan auto
.\dist\lazy-blade-cli.exe fan 4300
.\dist\lazy-blade-cli.exe fan curve
.\dist\lazy-blade-cli.exe perf custom --cpu high --gpu high
.\dist\lazy-blade-cli.exe autostart on
```

Profiles and settings are stored in `%APPDATA%\lazy-blade\config.json`.

### Linux

```bash
# Install udev rule for rootless /dev/hidraw access
sudo install -Dm644 packaging/linux/99-lazy-blade.rules /etc/udev/rules.d/99-lazy-blade.rules
sudo udevadm control --reload-rules && sudo udevadm trigger --subsystem-match=hidraw

# Query hardware & sensors, or launch the visual editor
lazy-blade status
lazy-blade ui

# Enable background daemon via systemd --user (or `lazy-blade autostart on`)
install -Dm644 packaging/linux/lazy-blade.service ~/.config/systemd/user/lazy-blade.service
systemctl --user enable --now lazy-blade
```

Profiles and settings are stored in `$XDG_CONFIG_HOME/lazy-blade/config.json` (fallback `~/.config/lazy-blade/config.json`). See [docs/05-linux.md](docs/05-linux.md) for full Linux setup, Optimus RTD3 behavior, troubleshooting, and the hardware verification checklist.

## Repository Structure

- `cmd/lazy-blade/` — Cross-platform CLI, single-instance lock, and daemon entrypoint
- `internal/hid/` — Verified 90-byte Razer protocol + native Win32 (`hid_windows.go`) and Linux `/dev/hidraw` (`hid_linux.go`) transports
- `internal/keymap/` — Embedded 78-key `RZ09-0370` matrix & keycap geometry
- `internal/config/` — JSON profiles, atomic persistence, and OS autostart (`HKCU\...\Run` / XDG `.desktop`)
- `internal/sensors/` — GPU & CPU telemetry (`nvml.dll` on Windows; `k10temp` + Optimus-safe `nvidia-smi` on Linux)
- `internal/fanctrl/` — Fan curve controller with hysteresis, configurable fail-safe, and Hardware-Auto safety revert
- `internal/watcher/` — Smart idle/wake repaint watcher (Windows & Linux)
- `internal/tray/` — Win32 `Shell_NotifyIconW` system tray (Windows) and headless daemon + `--app` launcher (Linux)
- `internal/webui/` — Embedded HTML/CSS/JS visual Blade 14 keyboard & fan-curve editor + `127.0.0.1` API
- `packaging/linux/` — `udev` rule (`99-lazy-blade.rules`) and `systemd --user` unit (`lazy-blade.service`)
- `docs/` — Hardware inventory, USB capture plan, decoded protocol spec, 78-key map, app spec, and Linux guide
- `scripts/` — Read-only HID/system inspection, capture parser, and protocol test scripts
