# USB Capture Plan (Wireshark + USBPcap)

This guide defines a controlled set of USB captures to document how Razer Synapse controls:
1. **Per-key RGB lighting** (custom key color layouts)
2. **Lid logo lighting**
3. **Keyboard brightness**

on the Razer Blade 14 keyboard controller (`VID_1532&PID_0270`). Animated quick effects (Wave, Starlight, etc.) are out of scope.

## Pre-Capture Setup

1. **Install Wireshark with USBPcap checked** (reboot if prompted so the USBPcap filter driver attaches to the root hubs).
2. **Select the right USBPcap root hub**:
   - Host controller: `AMD USB 3.10 eXtensible Host Controller` (`PCI bus 4, dev 0, fn 3`) -> `USB\ROOT_HUB30\5&2c89fe70&0&0`
   - Device: **Port 4** (`VID_1532`, `PID_0270`, `Razer Blade`)
3. **Privacy note**: Because the keyboard is on this USB hub, **avoid typing passwords or sensitive text while capturing**. Raw `.pcapng` files are excluded from Git via `.gitignore`; only sanitized decoded packet logs and protocol notes belong in `docs/`.
4. **Useful Wireshark display filter**:
   - Once you see the device's `usb.device_address` (currently `4` for the composite device, or check `parse-capture.py --list-devices`), filter control transfers with:
     ```
     usb.device_address == <N> && usb.transfer_type == 0x02
     ```

## Controlled Capture Matrix

Save each test into its own small `.pcapng` file under `captures/`. Pause ~2 seconds before and after each UI change in Synapse so timestamps cleanly separate commands.

| # | Filename | Action in Synapse / System | What We Learn |
|---|----------|----------------------------|---------------|
| 01 | `01-idle-baseline.pcapng` | Do nothing for 10 seconds with Synapse open | Identify background polling/heartbeat traffic so we can filter it out |
| 02 | `02-brightness-steps.pcapng` | Set keyboard brightness: `100%` -> `50%` -> `25%` -> `0%` -> `100%` | Exact brightness command ID, value range (`0x00–0xFF` vs `0x00–0x64`), LED ID, storage flag |
| 03 | `03-static-colors.pcapng` | Set simple **Static** color: `#FF0000` (Red) -> `#00FF00` (Green) -> `#0000FF` (Blue) -> `#000000` (Off) | Baseline single-color command format, RGB byte order, checksum validation |
| 04 | `04-per-key-landmarks.pcapng` | Open **Chroma Studio** (per-key custom). Clear all keys to `#000000` (Off), then color 4 landmark keys one by one: `Esc` = `#FF0000` (Red), `Backspace` = `#00FF00` (Green), `Left Ctrl` = `#0000FF` (Blue), `Right Arrow` = `#FFFFFF` (White). Wait 3s after applying. | Exact per-key matrix packet format (`row`, `start_col`, `end_col`, RGB data), commit/apply command, matrix dimensions, and whether Synapse sends once or streams continuously |
| 05 | `05-lid-logo.pcapng` | Toggle **Lid Logo** through every available option in Synapse (e.g., `Off` -> `Static` -> `Breathing` -> `Off`) | Whether the lid logo is controlled via a separate `led_id` on `VID_1532&PID_0270` (or via ACPI/WMI if no USB packets appear) |
| 06 | `06-fn-keys.pcapng` | Press `Fn+F10` / `Fn+F11` (brightness down/up) while capturing | Whether Fn brightness keys are handled in firmware or software |
| 07 | `07-synapse-startup.pcapng` | Start capture, then launch Synapse / restart Razer services | Initialization handshake, device mode (`normal` vs `driver` mode), and profile restore |

## Post-Capture Physical Keymap Verification

Once capture #04 reveals the exact matrix frame format (`row` × `col`), we will **not** guess key positions: we will write a tiny standalone script to light up each `(row, col)` cell one at a time and record the exact physical key map for the Blade 14 (`RZ09-0370`) into `docs/keymap-rz09-0370.json`.

## What to Record Per Capture

For each captured command/response pair, document in `docs/03-protocol.md`:
- USB Interface (`wIndex`), `bmRequestType`, `bRequest` (`0x09` SET_REPORT / `0x01` GET_REPORT), `wValue` (Report Type & ID), `wLength`
- Exact 90-byte (or N-byte) payload hex dump
- Device response from subsequent `GET_REPORT` (status byte, echoed command, response payload)
- Timing/delay required between `SET_REPORT` and `GET_REPORT`
- Checksum calculation verified across all captured frames
- Persistence behavior across sleep/wake and reboot (especially for per-key custom frames vs lid logo)
