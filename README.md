# lazy-blade

A lightweight, pure-Go replacement utility for controlling per-key RGB keyboard lighting, brightness, and lid logo lighting on a **Razer Blade 14 (2021, RZ09-0370)**—with **zero Razer Synapse, zero Razer services, zero custom drivers, zero Zadig/WinUSB, zero CGO, and zero Admin rights**.

## Features

- **Driver-free Windows HID control:** Talks directly to `VID_1532&PID_0270&MI_02` via native `setupapi.dll` + `hid.dll` using `dwDesiredAccess = 0`.
- **Visual Blade 14 keyboard editor (`//go:embed`):** Accurate 78-key layout with click, Ctrl/Shift-click, marquee drag-select, paint-brush drag mode, quick-select groups (WASD, Arrows, Function row, etc.), color swatches, brightness slider, lid logo toggle, and live hardware preview.
- **Performance & Fan Curve control:** Balanced / Custom (CPU & GPU boost) modes, Hardware Auto / Manual RPM (`3300–5400 RPM`) / interactive draggable **GPU Temp → Fan RPM curve** driven by live `nvml.dll` GPU temperature with hysteresis, 85 °C max-fan fail-safe, and automatic Hardware-Auto revert on exit/sleep.
- **Smart wake/idle repaint watcher:** Detects return from hardware backlight idle (`GetLastInputInfo`) and sleep/resume (`WM_POWERBROADCAST`) to immediately repaint your custom layout and lid logo state (eliminating the firmware's rainbow fallback), with an optional *"Always keep awake"* mode.
- **Minimal Windows system tray + CLI:** Switch profiles, toggle lid logo, open the editor in a clean chromeless Edge/Chrome `--app` window (0 MB GUI overhead when closed), and toggle Windows autostart (`HKCU\...\Run`).

## Build

Requires only Go 1.22+ (zero external dependencies, zero CGO):

```powershell
# Using Taskfile (recommended)
task check      # vet + test + build
task build      # build dist/lazy-blade.exe and dist/lazy-blade-cli.exe
task run        # build and open visual editor

# Or directly via PowerShell
.\build.ps1
```

Produces:
- `dist\lazy-blade.exe` — Windowless Windows tray + visual editor binary (for daily use & autostart)
- `dist\lazy-blade-cli.exe` — Console CLI binary (for terminal usage & scripting)

## Usage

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

## Repository Structure

- `cmd/lazy-blade/` — CLI & tray daemon entrypoint
- `internal/hid/` — Pure-Go Win32 HID transport & verified 90-byte Razer protocol
- `internal/keymap/` — Embedded 78-key `RZ09-0370` matrix & keycap geometry
- `internal/config/` — JSON profiles, atomic persistence, and `HKCU\...\Run` autostart
- `internal/watcher/` — Smart idle/wake repaint watcher
- `internal/tray/` — Pure-Go Win32 `Shell_NotifyIconW` system tray & `WM_POWERBROADCAST`
- `internal/webui/` — Embedded HTML/CSS/JS visual Blade 14 keyboard editor & `127.0.0.1` API
- `docs/` — Hardware inventory, USB capture plan, decoded protocol spec, 78-key map, and app spec
- `scripts/` — Read-only HID/system inspection, capture parser, and protocol test scripts
