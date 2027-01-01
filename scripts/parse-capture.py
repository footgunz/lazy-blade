#!/usr/bin/env python3
"""
Parse Wireshark/USBPcap .pcapng captures for Razer Blade 14 (VID_1532&PID_0270).

Extracts USB control transfers (especially HID SET_REPORT / GET_REPORT) via tshark
and formats them cleanly for protocol analysis, including candidate 90-byte Razer
report decoding and XOR checksum verification.
"""

import argparse
import shutil
import subprocess
import sys
from pathlib import Path

DEFAULT_TSHARK_PATHS = [
    Path(r"C:\Program Files\Wireshark\tshark.exe"),
    Path(r"C:\Program Files (x86)\Wireshark\tshark.exe"),
]

REQ_NAMES = {
    "0x01": "GET_REPORT",
    "0x09": "SET_REPORT",
    "0x02": "GET_IDLE",
    "0x0a": "SET_IDLE",
    "0x03": "GET_PROTOCOL",
    "0x0b": "SET_PROTOCOL",
}


def find_tshark(explicit: str | None) -> str:
    if explicit:
        return explicit
    found = shutil.which("tshark")
    if found:
        return found
    for p in DEFAULT_TSHARK_PATHS:
        if p.exists():
            return str(p)
    raise FileNotFoundError(
        "tshark.exe not found in PATH or C:\\Program Files\\Wireshark\\tshark.exe. "
        "Pass --tshark <path>."
    )


def parse_hex_bytes(hex_str: str) -> bytes:
    cleaned = hex_str.replace(":", "").replace(" ", "").strip()
    if not cleaned:
        return b""
    return bytes.fromhex(cleaned)


def razer_xor_crc(pkt: bytes) -> int:
    crc = 0
    for b in pkt[2:88]:
        crc ^= b
    return crc


def format_razer_90(pkt: bytes) -> str:
    status = pkt[0]
    tx_id = pkt[1]
    remaining = int.from_bytes(pkt[2:4], "big")
    proto = pkt[4]
    data_size = pkt[5]
    cmd_class = pkt[6]
    cmd_id = pkt[7]
    args = pkt[8 : 8 + min(data_size, 80)]
    crc = pkt[88]
    calc_crc = razer_xor_crc(pkt)
    crc_ok = "OK" if crc == calc_crc else f"MISMATCH(calc=0x{calc_crc:02X})"
    return (
        f"status=0x{status:02X} tx=0x{tx_id:02X} rem={remaining} proto=0x{proto:02X} "
        f"len={data_size} class=0x{cmd_class:02X} cmd=0x{cmd_id:02X} "
        f"args=[{args.hex(' ')}] crc=0x{crc:02X}({crc_ok})"
    )


def list_devices(tshark: str, pcap: Path) -> None:
    cmd = [
        tshark,
        "-r",
        str(pcap),
        "-Y",
        "usb.idVendor || usb.idProduct",
        "-T",
        "fields",
        "-e",
        "usb.bus_id",
        "-e",
        "usb.device_address",
        "-e",
        "usb.idVendor",
        "-e",
        "usb.idProduct",
    ]
    proc = subprocess.run(cmd, capture_output=True, text=True, check=False)
    seen = set()
    for line in proc.stdout.splitlines():
        if not line.strip():
            continue
        if line not in seen:
            seen.add(line)
            parts = line.split("\t")
            print(f"bus={parts[0]} addr={parts[1]} vid={parts[2]} pid={parts[3]}")
    if not seen:
        print("No USB device descriptors found in capture (device was already enumerated).")


def dump_control_transfers(
    tshark: str,
    pcap: Path,
    device_addr: int | None,
    only_hid_reports: bool,
) -> None:
    display_filter = "usb.transfer_type == 0x02"
    if device_addr is not None:
        display_filter += f" && usb.device_address == {device_addr}"

    fields = [
        "frame.number",
        "frame.time_relative",
        "usb.bus_id",
        "usb.device_address",
        "usb.endpoint_address",
        "usb.bmRequestType",
        "usb.setup.bRequest",
        "usb.setup.wValue",
        "usb.setup.wIndex",
        "usb.setup.wLength",
        "usb.data_fragment",
        "usbhid.data",
        "usb.capdata",
    ]

    cmd = [tshark, "-r", str(pcap), "-Y", display_filter, "-T", "fields"]
    for f in fields:
        cmd.extend(["-e", f])

    proc = subprocess.run(cmd, capture_output=True, text=True, check=False)
    if proc.returncode != 0:
        print(proc.stderr, file=sys.stderr)
        sys.exit(proc.returncode)

    last_req_by_addr: dict[tuple[str, str], str] = {}

    for line in proc.stdout.splitlines():
        cols = line.split("\t")
        while len(cols) < len(fields):
            cols.append("")
        (
            frame_no,
            t_rel,
            bus_id,
            addr,
            ep,
            bm_req,
            b_req,
            w_val,
            w_idx,
            w_len,
            data_frag,
            hid_data,
            capdata,
        ) = cols

        raw_hex = data_frag or hid_data or capdata
        payload = parse_hex_bytes(raw_hex) if raw_hex else b""

        req_norm = b_req.lower() if b_req else ""
        if req_norm in ("0x01", "0x09"):
            last_req_by_addr[(bus_id, addr)] = (
                f"{REQ_NAMES.get(req_norm, req_norm)} wValue={w_val} wIndex={w_idx} wLen={w_len}"
            )
        elif only_hid_reports and not payload:
            continue

        if only_hid_reports and req_norm and req_norm not in ("0x01", "0x09"):
            continue

        direction = "IN " if ep.lower().startswith("0x8") else "OUT"
        t_val = f"{float(t_rel):8.3f}s" if t_rel else "       ?"

        if b_req:
            req_label = REQ_NAMES.get(req_norm, f"bReq={b_req}")
            header = (
                f"#{frame_no:>5} {t_val} [{bus_id}.{addr}] {direction} "
                f"{req_label:<10} bmReq={bm_req} wVal={w_val} wIdx={w_idx} wLen={w_len}"
            )
        else:
            ctx = last_req_by_addr.get((bus_id, addr), "CONTROL_DATA")
            header = f"#{frame_no:>5} {t_val} [{bus_id}.{addr}] {direction} RESP ({ctx})"

        if len(payload) == 90:
            print(f"{header}\n       RAZER90: {format_razer_90(payload)}")
        elif len(payload) == 91 and payload[0] == 0x00:
            print(f"{header}\n       RAZER91(rid=00): {format_razer_90(payload[1:])}")
        elif payload:
            print(f"{header}\n       DATA({len(payload)}B): {payload.hex(' ')}")
        else:
            print(header)


def main() -> None:
    parser = argparse.ArgumentParser(description="Parse Razer USBPcap captures via tshark.")
    parser.add_argument("pcap", type=Path, help="Path to .pcapng or .pcap capture file")
    parser.add_argument("--tshark", help="Explicit path to tshark.exe")
    parser.add_argument("--addr", type=int, help="Filter to a specific usb.device_address")
    parser.add_argument(
        "--list-devices",
        action="store_true",
        help="List USB VID/PID descriptors seen in the capture",
    )
    parser.add_argument(
        "--all-control",
        action="store_true",
        help="Include non-HID control transfers as well",
    )
    args = parser.parse_args()

    tshark = find_tshark(args.tshark)
    if args.list_devices:
        list_devices(tshark, args.pcap)
        return

    dump_control_transfers(
        tshark=tshark,
        pcap=args.pcap,
        device_addr=args.addr,
        only_hid_reports=not args.all_control,
    )


if __name__ == "__main__":
    main()
