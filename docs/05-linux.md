# Linux Support Guide (Razer Blade 14, RZ09-0370)

> [!NOTE]
> Linux support is currently **experimental** — compiled and tested in CI (`ubuntu-latest`), awaiting live hardware verification on a Razer Blade 14 Linux boot. See the [Hardware Verification Checklist](#hardware-verification-checklist) below.

## Zero-Dependency Architecture

Just like on Windows, `lazy-blade` on Linux requires **no OpenRazer DKMS kernel module**, **no root daemon**, **no CGO**, and **no external Go libraries**:

| Subsystem | Linux Implementation |
| --- | --- |
| **USB HID Transport** | Direct `/dev/hidraw*` ioctls (`HIDIOCSFEATURE(91)` / `HIDIOCGFEATURE(91)`) matched via `/sys/class/hidraw` for `00001532:00000270` and `bInterfaceNumber == 02` |
| **CPU Telemetry** | `/sys/class/hwmon` (`k10temp` / `zenpower` / `coretemp`, fallback `acpitz`) + `/proc/stat` CPU utilization |
| **GPU Telemetry** | `nvidia-smi` **only when** the NVIDIA PCI device's `/sys/bus/pci/devices/*/power/runtime_status != "suspended"` (preserves Optimus RTD3 battery life) |
| **Fan Curve & Fail-Safe** | Drives the curve and conservative `78 °C` fail-safe from `max(CPU, GPU)` temperature; reverts to Hardware Auto on `SIGTERM`/`SIGINT`, suspend, or sensor loss |
| **Wake / Sleep Repaint** | Detects suspend/resume via wall-clock vs monotonic delta and EC backlight wake transitions to immediately repaint custom RGB and lid logo state |
| **Autostart** | `systemd --user` service (recommended) or XDG autostart (`~/.config/autostart/lazy-blade.desktop` via `lazy-blade autostart on`) |
| **Config Storage** | `$XDG_CONFIG_HOME/lazy-blade/config.json` (defaults to `~/.config/lazy-blade/config.json`) |
| **Visual Editor** | Embedded `127.0.0.1` web UI launched in Chromium/Chrome/Brave/Edge `--app` window (fallback: `xdg-open`) |

## Quick Install

### 1. Build or download the binary

```bash
# Build from source (Go 1.22+, zero CGO)
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ~/.local/bin/lazy-blade ./cmd/lazy-blade
chmod +x ~/.local/bin/lazy-blade
```

Or use Taskfile:

```bash
task build-linux
install -Dm755 dist/lazy-blade-linux-amd64 ~/.local/bin/lazy-blade
```

### 2. Install the udev rule (rootless `/dev/hidraw` access)

```bash
sudo install -Dm644 packaging/linux/99-lazy-blade.rules /etc/udev/rules.d/99-lazy-blade.rules
sudo udevadm control --reload-rules
sudo udevadm trigger --subsystem-match=hidraw
```

> **Non-systemd distros:** If your distribution does not use `systemd-logind` (`TAG+="uaccess"`), append `, GROUP="plugdev"` (or your preferred group) to the udev rule and make sure your user is a member of that group.

### 3. Verify hardware access

```bash
lazy-blade status
```

You should see the firmware version, brightness, lid logo state, performance/fan mode, CPU temp (`k10temp`), and GPU status (or `suspended` if Optimus has powered down the RTX 3070).

### 4. Run in the background

**Option A — `systemd --user` (recommended):**

```bash
install -Dm644 packaging/linux/lazy-blade.service ~/.config/systemd/user/lazy-blade.service
systemctl --user daemon-reload
systemctl --user enable --now lazy-blade
```

**Option B — XDG Desktop Autostart:**

```bash
lazy-blade autostart on
```

### 5. Open the Visual Editor

```bash
lazy-blade ui
```

If the daemon is already running, stop it or open the URL printed on startup, or run `lazy-blade ui` directly to start the background service and open the visual keyboard & fan-curve editor window.

## Troubleshooting

- **`permission denied` opening `/dev/hidraw*`**: Re-check that `/etc/udev/rules.d/99-lazy-blade.rules` is installed and reloaded (`sudo udevadm trigger --subsystem-match=hidraw`), and check `ls -la /dev/hidraw*` and `getfacl /dev/hidraw*` for your user's ACL.
- **OpenRazer installed**: `lazy-blade` talks directly to `/dev/hidraw` on USB interface `02`. While `hidraw` can coexist with standard kernel `hid-generic`, avoid running `openrazer-daemon` simultaneously so two daemons do not fight over RGB or fan mode commands.
- **NVIDIA GPU shows `n/a`**: When on battery or idle with Optimus RTD3 active, the dGPU stays in PCI `suspended` state and `lazy-blade` intentionally skips `nvidia-smi` so it does not wake the GPU. Under GPU load (or with the dGPU awake), live temperature/power/utilization appears automatically.

## Hardware Verification Checklist

Before marking Linux support stable (removing draft/experimental status), verify the following on a real Razer Blade 14 (RZ09-0370) running Linux:

- [ ] **udev rule & discovery:** `lazy-blade status` finds `00001532:00000270` (`bInterfaceNumber == 02`) without `sudo` after installing `99-lazy-blade.rules`.
- [ ] **Per-key RGB & brightness:** `lazy-blade apply "Default (WASD)"` and `lazy-blade brightness 70` light the exact 78 keys with no shifted rows/columns.
- [ ] **Lid logo:** `lazy-blade logo off` and `lazy-blade logo on` toggle the lid snake logo.
- [ ] **CPU & GPU sensors:** `k10temp` reports live CPU temperature; with Optimus idle, GPU stays `suspended` (verify via `cat /sys/bus/pci/devices/*/power/runtime_status` that `lazy-blade` does not wake the dGPU); under GPU load, `nvidia-smi` reports live GPU temp/power/utilization.
- [ ] **Fan & performance modes:** `lazy-blade fan 4500`, `lazy-blade fan auto`, `lazy-blade perf custom --cpu high --gpu high`, and `lazy-blade fan curve` respond as expected, and `SIGTERM` / `Ctrl+C` reverts fans cleanly to Hardware Auto.
- [ ] **Wake / sleep repaint:** After backlight idle timeout and after `systemctl suspend` resume, the custom RGB layout and lid logo state are automatically repainted.
- [ ] **Web UI & systemd:** `lazy-blade ui` opens cleanly in the browser (`--app` or `xdg-open`), and `systemd --user` starts/restarts cleanly.
