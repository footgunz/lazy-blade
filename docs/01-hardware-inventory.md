# Hardware & Software Inventory — Razer Blade 14 (RZ09-0370)

Recorded baseline prior to USB packet capture and Synapse removal.
Generated from `scripts/inspect-hid.ps1` and `scripts/inspect-system.ps1`.

---

## 1. System Hardware & OS

| Field | Value |
|---|---|
| Manufacturer | Razer |
| Model | `Blade 14 - RZ09-0370` |
| SKU | `RZ09-0370BEA3` |
| System Family | `1A582014 Razer Blade` |
| Baseboard | `Razer PI411` (Version `4`) |
| BIOS | Razer `1.06` (2021-06-07) |
| OS | Windows 11 Pro for Workstations 64-bit (`10.0.26100`) |

---

## 2. USB Topology (Wireshark / USBPcap Target)

```text
PCI Express Root Complex (ACPI\PNP0A08\0)
 └─ PCI Express Root Port (PCI bus 0, dev 8, fn 1 — VEN_1022&DEV_1635)
     └─ AMD USB 3.10 eXtensible Host Controller (PCI bus 4, dev 0, fn 3 — VEN_1022&DEV_1639, USBXHCI)
         └─ USB Root Hub (USB 3.0) (USB\ROOT_HUB30\5&2c89fe70&0&0)
             └─ USB Composite Device — "Razer Blade" (USB\VID_1532&PID_0270\6&52C0812&0&4)
                 │  Location: Port_#0004.Hub_#0001 | USB Address: 4 | Driver: usbccgp
                 ├─ MI_00 (Address 4, HidUsb) ── Standard HID Keyboard
                 ├─ MI_01 (Address 5, HidUsb + LowerFilter RzDev_0270) ── 5 HID collections + RZVIRTUAL child
                 └─ MI_02 (Address 6, HidUsb) ── Mouse TLC + 91-byte Feature Report + RZCONTROL child
```

> **Wireshark Capture Note:** Select the `USBPcap` root hub attached to `AMD USB 3.10 eXtensible Host Controller` at `PCI bus 4, dev 0, fn 3` (`USB\ROOT_HUB30\5&2c89fe70&0&0`). The Razer Blade keyboard controller sits on **Port 4** (`VID_1532`, `PID_0270`).

---

## 3. HID Interfaces & Report Capabilities (`VID_1532&PID_0270`, `REV_0200`)

All 8 HID device paths enumerated for `VID_1532&PID_0270` can be opened with `CreateFile(..., dwDesiredAccess=0, FILE_SHARE_READ|FILE_SHARE_WRITE, ...)`.

| Interface / Collection | HID Class / Friendly Name | Usage Page | Usage | Input (B) | Output (B) | Feature (B) | Driver Stack |
|---|---|---:|---:|---:|---:|---:|---|
| `MI_00` | Keyboard (`HID Keyboard Device`) | `0x0001` | `0x0006` (Keyboard) | 9 | 2 | 0 | `kbdhid` (Microsoft) |
| `MI_01&COL01` | Keyboard (`Razer Blade 14`) | `0x0001` | `0x0006` (Keyboard) | 16 | 0 | 0 | `kbdhid` + UpperFilter `RzDev_0270` |
| `MI_01&COL02` | HIDClass (Consumer Control) | `0x000C` | `0x0001` | 16 | 0 | 0 | `hidserv.inf` (Microsoft) |
| `MI_01&COL03` | HIDClass (System Controller) | `0x0001` | `0x0080` | 16 | 0 | 0 | `input.inf` (Microsoft) |
| `MI_01&COL04` | HIDClass (Vendor/Reserved) | `0x0001` | `0x0000` | 16 | 0 | 0 | `input.inf` (Microsoft) |
| `MI_01&COL05` | HIDClass (Vendor/Reserved) | `0x0001` | `0x0000` | 16 | 0 | 0 | `input.inf` (Microsoft) |
| **`MI_02`** | **Mouse (`Razer Blade 14`)** | **`0x0001`** | **`0x0002` (Mouse)** | **9** | **0** | **91** | **`mouhid` + UpperFilter `RzDev_0270`** |
| `MI_00&COL03` *(virtual)* | HIDClass (Consumer Control, `REV_0101`) | `0x000C` | `0x0001` | 3 | 0 | 0 | Child of `RZVIRTUAL` (`RzDev_0270`) |

### Architectural Notes

1. **`MI_02` is the sole Feature Report endpoint:** Its `FeatureReportByteLength` is **91 bytes** (1-byte HID Report ID `0x00` + 90-byte payload), matching the standard Razer 90-byte HID control protocol.
2. **How Razer's driver hooks into `MI_02`:** `RzDev_0270.sys` attaches as an UpperFilter on `HID\VID_1532&PID_0270&MI_02` and enumerates a virtual child bus device `RZCONTROL\VID_1532&PID_0270&MI_00` (`Razer Control Device`, driven by `RzCommon.sys`).
3. **Why `MI_02` matters for a driver-free replacement:** Because `MI_02` advertises `UsagePage 0x0001 / Usage 0x0002` (Mouse), Windows reserves exclusive `GENERIC_READ | GENERIC_WRITE` handles on it for the Raw Input Thread. However, `CreateFile` with `dwDesiredAccess = 0` succeeds even without Razer drivers, and Windows allows `HidD_SetFeature` / `HidD_GetFeature` on a zero-access HID handle. We will confirm in Wireshark which USB interface (`wIndex`) Synapse actually targets and verify direct `HidD_SetFeature` / `HidD_GetFeature` replay with Razer services stopped.

*(Unrelated Razer peripheral also present in PnP: Bluetooth LE Razer device `VID_1532&PID_0082`, with `RZCONTROL` / `RzDev_0082.sys`.)*

---

## 4. Current Razer Software Footprint (Baseline to Replace)

Running at idle just for keyboard backlight control: **7 Windows services**, **3 Razer kernel drivers** (2 for the Blade keyboard + 1 for `PID_0082`), and **28 active processes** (including 10 Electron `RazerAppEngine.exe` instances and a Windows Dynamic Lighting LampArray bridge `razerwdl.exe`).

### Windows Services (7 Running)

| Service Name | Display Name | Start Mode | Binary |
|---|---|---|---|
| `Razer Chroma SDK Diagnostic Service` | Razer Chroma SDK Diagnostic Service | Auto | `C:\Program Files (x86)\Razer Chroma SDK\bin\RzDiagnosticService.exe` |
| `Razer Chroma SDK Server` | Razer Chroma SDK Server | Auto | `C:\Program Files (x86)\Razer Chroma SDK\bin\RzSDKServer.exe` |
| `Razer Chroma SDK Service` | Razer Chroma SDK Service | Auto | `C:\Program Files (x86)\Razer Chroma SDK\bin\RzSDKService.exe` |
| `Razer Chroma Stream Server` | Razer Chroma Stream Server | Auto | `C:\Program Files (x86)\Razer Chroma SDK\bin\RzChromaStreamServer.exe` |
| `Razer Elevation Service` | Razer Elevation Service | Manual | `C:\Program Files\Razer\razer_elevation_service\razer_elevation_service.exe` |
| `Razer Game Manager Service 3` | Razer Game Manager Service 3 | Auto | `C:\Program Files (x86)\Razer\Razer Services\GMS3\GameManagerService3.exe` |
| `RzActionSvc` | Razer Central Service | Auto | `C:\Program Files (x86)\Razer\Razer Services\Razer Central\RazerCentralService.exe` |

### Kernel Drivers (3 Running)

| Driver | Description | Path |
|---|---|---|
| `RzCommon` | Razer Control Service | `C:\WINDOWS\system32\drivers\RzCommon.sys` |
| `RzDev_0270` | Razer 0270 Service (Blade 14 keyboard) | `C:\WINDOWS\system32\drivers\RzDev_0270.sys` |
| `RzDev_0082` | Razer 0082 Service (secondary peripheral) | `C:\WINDOWS\system32\drivers\RzDev_0082.sys` |

### Notable Running Processes (28 Total)

- **Synapse 4 / App Engine (`app-4.0.896`):** 10× `RazerAppEngine.exe`, `RzEngineMon.exe`, `razerwdl.exe` (Windows Dynamic Lighting / LampArray bridge)
- **Device & Chroma Managers:** `RzAppManager`, `RzBTLEManager`, `RzChromaConnectManager`, `RzChromaConnectServer`, `RzDeviceManager`, `RzDeviceManagerEx`, `RzIoTDeviceManager`, `RzSmartlightingDeviceManager`, `RzWDLDeviceManager`
- **Core Services:** `RzDiagnosticService.exe`, `RzSDKService.exe`, `RzSDKServer.exe`, `RzChromaStreamServer.exe`, `RazerCentralService.exe`, `GameManagerService3.exe`, `razer_elevation_service.exe`
- **Scheduled Tasks:** None detected.
