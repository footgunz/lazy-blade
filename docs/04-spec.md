# Specification — `lazy-blade`

A lightweight, single-binary Go utility to control per-key RGB keyboard lighting, brightness, and lid logo lighting on the **Razer Blade 14 (2021, RZ09-0370, `VID_1532&PID_0270`)**—with **zero Razer software, zero custom drivers, zero Zadig/WinUSB, zero CGO, and zero admin privileges**.

---

## 1. Architecture Overview

- **Language & Build:** Pure Go (stdlib only: `syscall`, `net/http`, `embed`, `encoding/json`). Single static Windows binary (`lazy-blade.exe`, ~7 MB, ~5–8 MB idle RAM).
- **Hardware Transport (`internal/hid`):**
  - Enumerates HID interfaces via `setupapi.dll` + `hid.dll` matching `vid_1532`, `pid_0270`, and `mi_02`.
  - Opens `MI_02` with `CreateFile(..., dwDesiredAccess = 0, FILE_SHARE_READ|FILE_SHARE_WRITE, OPEN_EXISTING)`.
  - Sends 91-byte Feature Reports (`buf[0] = 0x00` Report ID + 90-byte Razer packet with XOR CRC over bytes `2..87`) via `HidD_SetFeature` and reads responses via `HidD_GetFeature`.
  - Applies settings in the hardware-verified sequence:
    1. `SET_MATRIX_EFFECT(CUSTOM_FRAME = 0x05)` (`class=0x03, cmd=0x0A, args=[0x05, 0x00]`)
    2. `SET_LED_BRIGHTNESS` (`class=0x03, cmd=0x03, args=[0x01, 0x05, brightness]`)
    3. 6× `SET_CUSTOM_FRAME` (`class=0x03, cmd=0x0B`, rows `0..5`, cols `0..15`, 16 RGB triplets per row)
    4. Lid logo `SET_LED_EFFECT` (`0x03 0x02`, `[0x00, 0x04, 0x00]`) + `SET_LED_STATE` (`0x03 0x00`, `[0x00, 0x04, 0x00|0x01]`)
- **Keymap (`internal/keymap`):**
  - Embeds the verified 78-key Blade 14 (`RZ09-0370`) physical layout and visual keycap geometry (`docs/keymap-rz09-0370.json`).
- **Config & Profiles (`internal/config`):**
  - Stored in `%APPDATA%\lazy-blade\config.json` (overrideable with `--config`).
  - Supports multiple named profiles (default includes a clean `Default` profile with dark blue base + cyan WASD), active profile selection, global/per-profile brightness (`0–255`), lid logo (`on`/`off`), refresh policy (`smart` vs `always`), and optional `Start with Windows` (`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`).
- **Smart Wake / Idle Repaint Watcher (`internal/watcher`):**
  - Solves the Blade 14's hardware idle reset (where waking from ~60s backlight idle reverts volatile `CUSTOM_FRAME` to rainbow and lid logo to On):
    - Polls Windows `GetLastInputInfo` (~250 ms) to detect the exact moment the user returns from idle (`idleDuration` drops after having exceeded 15 s) and immediately re-applies the active profile (~20 ms).
    - Listens to `WM_POWERBROADCAST` (`PBT_APMRESUMEAUTOMATIC` / `PBT_APMRESUMESUSPEND`) to re-apply after Windows sleep/hibernation.
    - While user is actively typing (`idle < 50 s`), periodically verifies/refreshes every 4 seconds (and checks `GetBrightness` status `0x02` vs `0x05` to avoid unnecessary wake writes while idle-asleep).
    - Optional **"Always Keep Awake"** mode (Synapse-style 4-second refresh even while idle) toggleable in config/UI.
- **Windows System Tray (`internal/tray`):**
  - Pure Win32 `Shell_NotifyIconW` tray icon with right-click context menu:
    - **Edit Lighting...** (opens embedded Web UI in Edge/Chrome `--app` chromeless window or default browser)
    - **Profiles** submenu (one-click switch between saved profiles)
    - **Lid Logo: On / Off** (toggle checkmark)
    - **Re-apply Now**
    - **Start with Windows** (toggle `HKCU\...\Run` entry)
    - **Quit**
  - Left-click / double-click on tray icon opens **Edit Lighting...** directly.
- **On-Demand Embedded Visual Keyboard Editor (`internal/webui`):**
  - Starts an HTTP server bound strictly to `127.0.0.1:<ephemeral-or-configured-port>` only while editing (or while `lazy-blade ui` is running), protected by an ephemeral session/origin check.
  - Features:
    - Accurate visual **Razer Blade 14 (78-key)** keyboard layout (showing non-backlit Spacebar clearly marked as unlit).
    - **Click**, **Ctrl/Shift+Click**, or **Click-and-Drag marquee selection** across keys, plus quick-select groups (**All Keys**, **WASD**, **Function Row**, **Arrows**, **Modifiers**, **Clear Selection**).
    - **Color picker + preset swatches + hex input + eyedropper** with **instant live hardware preview** as you change colors.
    - **Brightness slider (0–100%)** and **Lid Logo On/Off** switch with live hardware updates.
    - **Profile management:** switch, create, duplicate, rename, delete, import/export JSON.
    - **Refresh mode toggle** (Smart wake-repaint vs Always keep lit) and **Start with Windows** toggle.

---

## 2. CLI Interface

```text
lazy-blade                      # Run system tray daemon + smart wake watcher (default)
lazy-blade ui [--port 0]        # Launch tray (or standalone) and open visual keyboard editor
lazy-blade apply [profile]      # Apply active or named profile once and exit
lazy-blade brightness <0-100>   # Set keyboard brightness (%) and save to active profile
lazy-blade logo <on|off>        # Set lid logo state and save to active profile
lazy-blade status               # Print live hardware state (device mode, brightness, lid logo)
lazy-blade autostart <on|off>   # Enable/disable launch at Windows login (HKCU Run)
```

---

## 3. Repository Layout

```text
lazy-blade/
├── go.mod
├── cmd/lazy-blade/main.go
├── internal/
│   ├── hid/        # Pure-Go Win32 SetupDi + HidD_SetFeature/GetFeature + Razer 90B protocol
│   ├── keymap/     # Embedded 78-key RZ09-0370 keymap & RGB matrix builder
│   ├── config/     # JSON profiles, persistence (%APPDATA%\lazy-blade), HKCU autostart
│   ├── watcher/    # Smart idle/wake repaint loop (GetLastInputInfo + resume notifications)
│   ├── tray/       # Pure-Go Win32 Shell_NotifyIconW system tray & WM_POWERBROADCAST window
│   └── webui/      # Embedded HTML/CSS/JS Blade 14 visual editor + 127.0.0.1 HTTP API
├── docs/
└── scripts/
```
