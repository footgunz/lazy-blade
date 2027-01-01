# USB / HID Protocol Specification — Razer Blade 14 (RZ09-0370)

Decoded from live USBPcap captures on `\\.\USBPcap2` targeting `VID_1532&PID_0270` (`Razer Blade`, USB Address `2`, Interface `MI_02`).

---

## 1. Transport Layer

All lighting commands and queries use USB HID Control transfers on **Interface 2 (`MI_02`)**:

| Field | `SET_REPORT` (Host → Device) | `GET_REPORT` (Device → Host) |
|---|---|---|
| `bmRequestType` | `0x21` (Host-to-Device, Class, Interface) | `0xA1` (Device-to-Host, Class, Interface) |
| `bRequest` | `0x09` (`SET_REPORT`) | `0x01` (`GET_REPORT`) |
| `wValue` | `0x0300` (Feature Report, Report ID `0x00`) | `0x0300` (Feature Report, Report ID `0x00`) |
| `wIndex` | `2` (`MI_02`) | `2` (`MI_02`) |
| `wLength` | `90` bytes | `90` bytes |

> **Windows `hid.dll` Driver-Free Access (Verified!):**
> Because `MI_02` declares `UsagePage 0x0001 / Usage 0x0002` (Mouse), `CreateFile` with `GENERIC_READ | GENERIC_WRITE` fails with `ERROR_ACCESS_DENIED (5)`.
> However, opening `MI_02` with **`dwDesiredAccess = 0`** and `FILE_SHARE_READ | FILE_SHARE_WRITE` **succeeds without Admin privileges, without Zadig/WinUSB, and without Razer drivers**, and both `HidD_SetFeature` and `HidD_GetFeature` succeed using a **91-byte** buffer (`buf[0] = 0x00` Report ID + `buf[1..90]` 90-byte Razer packet).
> Verified via `scripts/test-hid-access.ps1`.

---

## 2. 90-Byte Razer Command Frame

| Offset | Size | Field | Description |
|---:|---:|---|---|
| `0` | 1 | `status` | `0x00` = new command (request); device responds with `0x02` = success, `0x01` = busy, `0x03` = fail, `0x04` = timeout, `0x05` = unsupported |
| `1` | 1 | `transaction_id` | Rotating 5-bit sequence ID (`0x00`–`0x1F` observed in Synapse; `0x1F` also standard in OpenRazer) |
| `2` | 2 | `remaining_packets` | Big-endian `uint16`, always `0x0000` for single-packet commands |
| `4` | 1 | `protocol_type` | Always `0x00` |
| `5` | 1 | `data_size` | Number of valid argument bytes in `args[]` (`0`–`80`) |
| `6` | 1 | `command_class` | Command group (`0x00` = device/info, `0x03` = standard LED & matrix) |
| `7` | 1 | `command_id` | Command opcode within the class (MSB `0x80` = GET query, `0x00` = SET) |
| `8` | 80 | `args[80]` | Command arguments, zero-padded to 80 bytes |
| `88` | 1 | `crc` | XOR of bytes `2` through `87` inclusive (`pkt[2] ^ pkt[3] ^ ... ^ pkt[87]`) |
| `89` | 1 | `reserved` | Always `0x00` |

### Timing & Hardware Idle Behavior (Empirically Verified)
- Standard commands (brightness, lid logo, mode switch, queries): `SET_REPORT` → wait **~7–15 ms** → `GET_REPORT`.
- Matrix row writes (`0x03 0x0B`): send all 6 rows back-to-back with **~2–3 ms** between `SET_REPORT` calls and no intervening `GET_REPORT`.
- **Hardware backlight idle-off (~60 s without typing):**
  - When the laptop's EC/keyboard controller puts the backlight into idle sleep, `GET_LED_BRIGHTNESS` / `SET_LED_BRIGHTNESS` (`0x03 0x83` / `0x03 0x03`) returns **`status = 0x05`** and `CUSTOM_FRAME` writes are ignored until a keypress wakes the controller.
  - Note: `SET_LED_BRIGHTNESS` (`0x03 0x03`) should always be sent **after** `SET_MATRIX_EFFECT(CUSTOM_FRAME)` (`0x03 0x0A 0x05`); sending it before entering custom frame mode can return `status = 0x05`.
  - When a keypress wakes the backlight from idle-off, **both** the volatile `CUSTOM_FRAME` buffer (reverts to rainbow spectrum cycling) **and** the `NOSTORE` lid logo state (reverts to `On`) reset to defaults.
  - Therefore, `lazy-blade` must re-apply `SET_MATRIX_EFFECT(0x05)`, `SET_LED_BRIGHTNESS`, 6× `SET_CUSTOM_FRAME`, and `SET_LED_STATE/EFFECT` for the lid logo on startup, wake-from-sleep, and wake-from-idle (or on a lightweight periodic refresh when user is active).
- **Lid logo behavior:**
  - `Off` (`effect=0x00, state=0x00`) and `Static On` (`effect=0x00, state=0x01`) are physically verified in normal mode (`mode=0x00`).
  - `Breathing` (`effect=0x02, state=0x01`) returned `status=0x02`, but read back `effect=0` and remained solid in `mode=0x00`.
  - When the keyboard enters hardware idle-off, the lid logo also turns off until wake.

---

## 3. Verified Commands

### 3.1 Keyboard Backlight Brightness — `SET_LED_BRIGHTNESS`
- **Header:** `data_size = 0x03`, `command_class = 0x03`, `command_id = 0x03`
- **Args (`3` bytes):**
  - `args[0]`: `0x01` (`VARSTORE` — persisted in variable storage)
  - `args[1]`: `0x05` (`BACKLIGHT_LED`)
  - `args[2]`: Brightness level `0x00` (off) to `0xFF` (100%)
- **Captured Examples:**
  - `100%`: `03 03 03 | 01 05 ff` → `crc = 0xF8`
  - `50%`:  `03 03 03 | 01 05 80` → `crc = 0x87`
  - `0%`:   `03 03 03 | 01 05 00` → `crc = 0x07`

---

### 3.2 Lid Logo Lighting (`LED ID = 0x04`)

Synapse always sends **two** sequential commands (each followed by `GET_REPORT`):

1. **`SET_LED_EFFECT`** (`data_size = 0x03`, `command_class = 0x03`, `command_id = 0x02`)
   - `args[0]`: `0x00` (`NOSTORE`)
   - `args[1]`: `0x04` (`LOGO_LED`)
   - `args[2]`: Effect mode:
     - `0x00` = **Static**
     - `0x02` = **Breathing**
2. **`SET_LED_STATE`** (`data_size = 0x03`, `command_class = 0x03`, `command_id = 0x00`)
   - `args[0]`: `0x00` (`NOSTORE`)
   - `args[1]`: `0x04` (`LOGO_LED`)
   - `args[2]`: State:
     - `0x00` = **Off**
     - `0x01` = **On**

**Captured Sequences:**

| Desired Lid Logo State | Packet 1 (`SET_LED_EFFECT`) | Packet 2 (`SET_LED_STATE`) |
|---|---|---|
| **Off** | `len=03 cls=03 cmd=02 args=[00 04 00] crc=06` | `len=03 cls=03 cmd=00 args=[00 04 00] crc=04` |
| **Static (On)** | `len=03 cls=03 cmd=02 args=[00 04 00] crc=06` | `len=03 cls=03 cmd=00 args=[00 04 01] crc=05` |
| **Breathing (On)** | `len=03 cls=03 cmd=02 args=[00 04 02] crc=04` | `len=03 cls=03 cmd=00 args=[00 04 01] crc=05` |

---

### 3.3 Enter Per-Key Custom Matrix Mode — `SET_MATRIX_EFFECT`
- **Header:** `data_size = 0x02`, `command_class = 0x03`, `command_id = 0x0A`
- **Args (`2` bytes):**
  - `args[0]`: `0x05` (`CUSTOM_FRAME` effect)
  - `args[1]`: `0x00`
- **Captured Example:**
  - `len=02 cls=03 cmd=0a args=[05 00] crc=0e`

---

### 3.4 Per-Key RGB Row Frame — `SET_CUSTOM_FRAME`
- **Header:** `data_size = 0x34` (`52` bytes), `command_class = 0x03`, `command_id = 0x0B`
- **Args (`52` bytes):**
  - `args[0]`: `0xFF` (frame/varstore marker)
  - `args[1]`: `row` (`0x00` through `0x05` — **6 rows**)
  - `args[2]`: `start_col` (`0x00`)
  - `args[3]`: `stop_col` (`0x0F` — **16 columns**, indices `0..15`)
  - `args[4..51]`: **16 × 3-byte RGB triplets** (`[R, G, B]` per column, 48 bytes total)

---

### 3.5 Query Commands Verified
- **Get Device Mode (`0x00 0x84`):** `len=02 cls=00 cmd=84 args=[00 00] crc=86`
  - Verified response: `status=0x02`, `args[0] = mode` (`0x03` = driver mode while Synapse is active; `0x00` = normal mode), `args[1] = 0x00`
- **Get Keyboard Layout (`0x00 0x86`):** `len=03 cls=00 cmd=86 args=[00 00 00] crc=85`
- **Get Keyboard Brightness (`0x03 0x83`):** `len=03 cls=03 cmd=83 args=[01 05 00] crc=85`
  - Verified response: `status=0x02`, `args = [01, 05, <brightness 0x00-0xFF>]` (returned `0x83` = 131)
- **Get Lid Logo State (`0x03 0x80`):** `len=03 cls=03 cmd=80 args=[00 04 00] crc=84`
  - Verified response: `status=0x02`, `args = [00, 04, <0x00=Off | 0x01=On>]` (returned `0x00`)

---

## 4. Verified Performance & Fan Control Commands (`class = 0x0D` on `MI_02`)

Captured from Razer Synapse Performance tab and physically verified on `RZ09-0370` (BIOS `1.06`) via `scripts/probe-fan.ps1`.

### 4.1 Power / Performance Mode & Fan Auto/Manual (`0x0D 0x02` SET / `0x0D 0x82` GET)
- **Header:** `data_size = 0x04`, `command_class = 0x0D`, `command_id = 0x02` (SET) / `0x82` (GET)
- **Args (`4` bytes):** `[0x01, zone, perf_mode, fan_manual]`
  - `zone`: `0x01` (Zone 1) and `0x02` (Zone 2) — send to **both** zones.
  - `perf_mode`:
    - `0x00` = **Balanced**
    - `0x04` = **Custom**
  - `fan_manual`:
    - `0x00` = **Auto** (hardware EC curve)
    - `0x01` = **Manual** (verified physically in Balanced mode `0x00`)

### 4.2 Manual Fan RPM (`0x0D 0x01` SET / `0x0D 0x81` GET)
- **Header:** `data_size = 0x03`, `command_class = 0x0D`, `command_id = 0x01` (SET) / `0x81` (GET)
- **Args (`3` bytes):** `[0x01, zone, rpm_div_100]`
  - `zone`: `0x01` and `0x02`
  - `rpm_div_100`: Target RPM divided by 100 (e.g., `0x21` = `3300 RPM`, `0x2B` = `4300 RPM`, `0x36` = `5400 RPM`).
  - Physically verified: setting `Balanced + Manual` (`[01, zone, 00, 01]`) + `0x36` (`5400 RPM`) audibly ramps fans to max within ~8–12 s and reverts cleanly when `fan_manual` is set back to `0x00`.

### 4.3 Hardware Fan RPM Bounds (`0x0D 0x83` GET)
- **Header:** `data_size = 0x0C`, `command_class = 0x0D`, `command_id = 0x83`
- **Observed EC Responses:**
  - Balanced (`0x00`): `00 00 00 00 00 00 21 21 2b 36 36 36` → Min `3300`, Mid `4300`, Max `5400` RPM
  - Custom (`0x04`): `00 00 64 01 90 00 23 23 2c 36 36 36` → Min `3500`, Mid `4400`, Max `5400` RPM

### 4.4 CPU & GPU Boost Levels (`0x0D 0x07` SET / `0x0D 0x87` GET)
- **Header:** `data_size = 0x03`, `command_class = 0x0D`, `command_id = 0x07` (SET) / `0x87` (GET)
- **Args (`3` bytes):** `[0x01, target, level]`
  - `target = 0x01` (**CPU**): `0x00` Low, `0x01` Medium, `0x02` High, `0x03` Boost
  - `target = 0x02` (**GPU**): `0x00` Low, `0x01` Medium, `0x02` High

---

## 5. Blade 14 (`RZ09-0370`) 6×16 Physical LED Matrix Mask

Extracted directly from Synapse's full-keyboard green fill in Capture 2 (78 active LED positions; `.` = no LED at that matrix coordinate):

| Row | `00` | `01` | `02` | `03` | `04` | `05` | `06` | `07` | `08` | `09` | `10` | `11` | `12` | `13` | `14` | `15` | Active |
|---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|:---:|---:|
| **0** | `.` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | 15 |
| **1** | `.` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `.` | `X` | 14 |
| **2** | `.` | `X` | `X` | `X`* | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `.` | `X` | 14 |
| **3** | `.` | `X` | `X`* | `X`* | `X`* | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `.` | `.` | `X` | 13 |
| **4** | `.` | `X` | `.` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `X` | `.` | `.` | `X` | 12 |
| **5** | `.` | `X` | `X` | `X` | `.` | `X` | `.` | `.` | `.` | `X` | `.` | `X` | `X` | `X` | `X` | `X` | 10 |

*\*All 78 physical keys are verified and recorded in `docs/keymap-rz09-0370.json`.*
- **Notable non-obvious mappings verified physically:**
  - Row 0 top-right: `(0,13) = F12`, `(0,14) = Del`, `(0,15) = Power`
  - Row 5: Spacebar has **no** RGB LED; `(5,9) = Right Alt`, `(5,11) = Right Ctrl`
  - Arrow cluster order in Row 5 is non-sequential: `(5,12) = Left`, `(5,13) = Up`, `(5,14) = Right`, `(5,15) = Down`
