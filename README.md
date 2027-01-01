# lazy-blade

A lightweight, open replacement utility for controlling the keyboard backlighting on a **Razer Blade 14 (RZ09-0370)** without installing or running Razer Synapse or its background services.

## Goals & Scope

- **Per-key RGB control:** Assign arbitrary colors to individual keys (custom color maps / layouts)
- **Lid logo control:** Control the green Razer lid logo (e.g., off / static / breathing, depending on hardware support)
- **Brightness control:** Adjust keyboard backlight brightness
- **No bloat:** Standalone lightweight utility using native Windows HID APIs—no Razer Synapse, Chroma SDK, or background services (fancy animated effects are out of scope)

## Target Hardware

- **Laptop:** Razer Blade 14 (`RZ09-0370`, SKU `RZ09-0370BEA3`)
- **USB Controller:** `VID_1532&PID_0270` (`Razer Blade`, USB Composite Device)
- **Control Channel Candidate:** `MI_02` (`FeatureReportByteLength = 91` bytes, i.e., 1-byte Report ID + 90-byte feature report)

## Repository Structure

- `docs/01-hardware-inventory.md` — System, USB topology, HID capabilities, driver stack, and Razer service inventory
- `docs/02-capture-plan.md` — Controlled Wireshark + USBPcap capture matrix and instructions
- `docs/03-protocol.md` — Decoded & verified USB/HID protocol specification
- `docs/keymap-rz09-0370.json` — Verified 78-key physical `(row, col)` matrix and visual keycap geometry
- `docs/04-spec.md` — *(Next)* Replacement utility specification
- `scripts/inspect-hid.ps1` — Read-only Windows HID capability dumper for `VID_1532`
- `scripts/inspect-system.ps1` — Read-only Windows USB topology & Razer stack inventory script
- `scripts/test-hid-access.ps1` — Read-only driver-free `MI_02` HID probe
- `scripts/test-control.ps1` — Standalone HID write test (per-key RGB, brightness, lid logo, keymap probe)
- `captures/` — Local directory for raw `.pcapng` captures (gitignored for privacy/size)

## Project Status

- [x] Initial hardware & HID interface discovery (`VID_1532&PID_0270`)
- [x] Capture plan authored & Wireshark + USBPcap captures collected
- [x] Protocol decoded (`docs/03-protocol.md`) & driver-free Windows HID access verified
- [x] Standalone per-key RGB, brightness, lid logo, idle behavior, and exact 78-key keymap verified (`docs/keymap-rz09-0370.json`)
- [ ] Replacement utility specification (`docs/04-spec.md`) & implementation
