<#
.SYNOPSIS
    Standalone driver-free control test for Razer Blade 14 (VID_1532&PID_0270)
    directly over Windows HID (MI_02, dwDesiredAccess = 0).
#>
param(
    [switch]$Status,
    [switch]$CustomTest,
    [switch]$KeymapProbe,
    [switch]$RightEdgeProbe,
    [ValidateSet("", "off", "static", "breathing")]
    [string]$Logo = "",
    [int]$Brightness = -1,
    [int]$DeviceMode = -1,
    [string]$FillHex = "",
    [string]$HardwareStaticHex = ""
)

$ErrorActionPreference = "Stop"

$csharp = @"
using System;
using System.Runtime.InteropServices;
using System.Threading;

public static class RazerBladeHid
{
    private const uint DIGCF_PRESENT = 0x00000002;
    private const uint DIGCF_DEVICEINTERFACE = 0x00000010;
    private const uint FILE_SHARE_READ = 0x00000001;
    private const uint FILE_SHARE_WRITE = 0x00000002;
    private const uint OPEN_EXISTING = 3;
    private static readonly IntPtr INVALID_HANDLE_VALUE = new IntPtr(-1);
    private static byte _txCounter = 0x1F;

    [StructLayout(LayoutKind.Sequential)]
    private struct SP_DEVICE_INTERFACE_DATA
    {
        public uint cbSize;
        public Guid InterfaceClassGuid;
        public uint Flags;
        public IntPtr Reserved;
    }

    [DllImport("hid.dll", SetLastError = true)]
    private static extern void HidD_GetHidGuid(out Guid hidGuid);

    [DllImport("setupapi.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern IntPtr SetupDiGetClassDevs(ref Guid ClassGuid, IntPtr Enumerator, IntPtr hwndParent, uint Flags);

    [DllImport("setupapi.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern bool SetupDiEnumDeviceInterfaces(IntPtr DeviceInfoSet, IntPtr DeviceInfoData, ref Guid InterfaceClassGuid, uint MemberIndex, ref SP_DEVICE_INTERFACE_DATA DeviceInterfaceData);

    [DllImport("setupapi.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern bool SetupDiGetDeviceInterfaceDetail(IntPtr DeviceInfoSet, ref SP_DEVICE_INTERFACE_DATA DeviceInterfaceData, IntPtr DeviceInterfaceDetailData, uint DeviceInterfaceDetailDataSize, out uint RequiredSize, IntPtr DeviceInfoData);

    [DllImport("setupapi.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern bool SetupDiDestroyDeviceInfoList(IntPtr DeviceInfoSet);

    [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern IntPtr CreateFile(string lpFileName, uint dwDesiredAccess, uint dwShareMode, IntPtr lpSecurityAttributes, uint dwCreationDisposition, uint dwFlagsAndAttributes, IntPtr hTemplateFile);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool CloseHandle(IntPtr hObject);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern bool HidD_SetFeature(IntPtr HidDeviceObject, byte[] ReportBuffer, uint ReportBufferLength);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern bool HidD_GetFeature(IntPtr HidDeviceObject, byte[] ReportBuffer, uint ReportBufferLength);

    private static string FindMi02Path()
    {
        Guid hidGuid;
        HidD_GetHidGuid(out hidGuid);
        IntPtr devInfo = SetupDiGetClassDevs(ref hidGuid, IntPtr.Zero, IntPtr.Zero, DIGCF_PRESENT | DIGCF_DEVICEINTERFACE);
        if (devInfo == INVALID_HANDLE_VALUE) return null;
        try
        {
            uint index = 0;
            while (true)
            {
                var ifaceData = new SP_DEVICE_INTERFACE_DATA();
                ifaceData.cbSize = (uint)Marshal.SizeOf(typeof(SP_DEVICE_INTERFACE_DATA));
                if (!SetupDiEnumDeviceInterfaces(devInfo, IntPtr.Zero, ref hidGuid, index++, ref ifaceData)) break;
                uint reqSize;
                SetupDiGetDeviceInterfaceDetail(devInfo, ref ifaceData, IntPtr.Zero, 0, out reqSize, IntPtr.Zero);
                if (reqSize == 0) continue;
                IntPtr buf = Marshal.AllocHGlobal((int)reqSize);
                try
                {
                    Marshal.WriteInt32(buf, IntPtr.Size == 8 ? 8 : 6);
                    if (!SetupDiGetDeviceInterfaceDetail(devInfo, ref ifaceData, buf, reqSize, out reqSize, IntPtr.Zero)) continue;
                    string path = Marshal.PtrToStringUni(new IntPtr(buf.ToInt64() + 4));
                    if (path.IndexOf("vid_1532", StringComparison.OrdinalIgnoreCase) >= 0 &&
                        path.IndexOf("pid_0270", StringComparison.OrdinalIgnoreCase) >= 0 &&
                        path.IndexOf("mi_02", StringComparison.OrdinalIgnoreCase) >= 0)
                    {
                        return path;
                    }
                }
                finally { Marshal.FreeHGlobal(buf); }
            }
        }
        finally { SetupDiDestroyDeviceInfoList(devInfo); }
        return null;
    }

    private static IntPtr OpenDevice()
    {
        string path = FindMi02Path();
        if (path == null) throw new Exception("Razer Blade 14 (VID_1532&PID_0270&MI_02) not found.");
        IntPtr h = CreateFile(path, 0, FILE_SHARE_READ | FILE_SHARE_WRITE, IntPtr.Zero, OPEN_EXISTING, 0, IntPtr.Zero);
        if (h == INVALID_HANDLE_VALUE)
            throw new Exception("CreateFile failed, Win32Error=" + Marshal.GetLastWin32Error());
        return h;
    }

    private static byte[] BuildPacket(byte dataSize, byte cmdClass, byte cmdId, byte[] args)
    {
        byte tx = (byte)(_txCounter++ & 0x1F);
        byte[] buf = new byte[91];
        buf[0] = 0x00;
        buf[1 + 0] = 0x00;
        buf[1 + 1] = tx;
        buf[1 + 2] = 0x00;
        buf[1 + 3] = 0x00;
        buf[1 + 4] = 0x00;
        buf[1 + 5] = dataSize;
        buf[1 + 6] = cmdClass;
        buf[1 + 7] = cmdId;
        if (args != null)
        {
            for (int i = 0; i < args.Length && i < 80; i++)
                buf[1 + 8 + i] = args[i];
        }
        byte crc = 0;
        for (int i = 2; i <= 87; i++) crc ^= buf[1 + i];
        buf[1 + 88] = crc;
        buf[1 + 89] = 0x00;
        return buf;
    }

    private static byte[] SendCommand(IntPtr h, byte dataSize, byte cmdClass, byte cmdId, byte[] args, bool readResponse)
    {
        byte[] req = BuildPacket(dataSize, cmdClass, cmdId, args);
        if (!HidD_SetFeature(h, req, (uint)req.Length))
            throw new Exception("HidD_SetFeature failed, Win32Error=" + Marshal.GetLastWin32Error());

        if (!readResponse)
        {
            Thread.Sleep(3);
            return null;
        }

        Thread.Sleep(15);
        byte[] resp = new byte[91];
        resp[0] = 0x00;
        if (!HidD_GetFeature(h, resp, (uint)resp.Length))
            throw new Exception("HidD_GetFeature failed, Win32Error=" + Marshal.GetLastWin32Error());
        return resp;
    }

    public static void PrintStatus()
    {
        IntPtr h = OpenDevice();
        try
        {
            byte[] rMode = SendCommand(h, 0x02, 0x00, 0x84, new byte[] { 0x00, 0x00 }, true);
            Console.WriteLine("DeviceMode : status=0x{0:X2} mode=0x{1:X2} param=0x{2:X2}", rMode[1], rMode[9], rMode[10]);

            byte[] rBri1 = SendCommand(h, 0x03, 0x03, 0x83, new byte[] { 0x01, 0x05, 0x00 }, true);
            Console.WriteLine("Brightness(store=1): status=0x{0:X2} val={1} (0x{1:X2})", rBri1[1], rBri1[11]);

            byte[] rBri0 = SendCommand(h, 0x03, 0x03, 0x83, new byte[] { 0x00, 0x05, 0x00 }, true);
            Console.WriteLine("Brightness(store=0): status=0x{0:X2} val={1} (0x{1:X2})", rBri0[1], rBri0[11]);

            byte[] rLogoS = SendCommand(h, 0x03, 0x03, 0x80, new byte[] { 0x00, 0x04, 0x00 }, true);
            Console.WriteLine("LogoState  : status=0x{0:X2} state={1}", rLogoS[1], rLogoS[11]);

            byte[] rLogoE = SendCommand(h, 0x03, 0x03, 0x82, new byte[] { 0x00, 0x04, 0x00 }, true);
            Console.WriteLine("LogoEffect : status=0x{0:X2} effect={1}", rLogoE[1], rLogoE[11]);
        }
        finally { CloseHandle(h); }
    }

    public static void SetDeviceMode(byte mode)
    {
        IntPtr h = OpenDevice();
        try
        {
            byte[] r = SendCommand(h, 0x02, 0x00, 0x04, new byte[] { mode, 0x00 }, true);
            Console.WriteLine("SetDeviceMode({0}): status=0x{1:X2}", mode, r[1]);
        }
        finally { CloseHandle(h); }
    }

    public static void SetBrightness(byte level)
    {
        IntPtr h = OpenDevice();
        try
        {
            byte[] r = SendCommand(h, 0x03, 0x03, 0x03, new byte[] { 0x01, 0x05, level }, true);
            Console.WriteLine("SetBrightness({0}): status=0x{1:X2}", level, r[1]);
        }
        finally { CloseHandle(h); }
    }

    public static void SetLogo(string mode)
    {
        IntPtr h = OpenDevice();
        try
        {
            byte effect = (mode == "breathing") ? (byte)0x02 : (byte)0x00;
            byte state  = (mode == "off")       ? (byte)0x00 : (byte)0x01;
            byte[] r1 = SendCommand(h, 0x03, 0x03, 0x02, new byte[] { 0x00, 0x04, effect }, true);
            byte[] r2 = SendCommand(h, 0x03, 0x03, 0x00, new byte[] { 0x00, 0x04, state }, true);
            Console.WriteLine("SetLogo({0}): effectStatus=0x{1:X2} stateStatus=0x{2:X2}", mode, r1[1], r2[1]);
        }
        finally { CloseHandle(h); }
    }

    public static void SetHardwareStatic(byte r, byte g, byte b)
    {
        IntPtr h = OpenDevice();
        try
        {
            // Method A: Standard matrix static (class=0x03, cmd=0x0A, args=[0x06, R, G, B])
            byte[] r1 = SendCommand(h, 0x04, 0x03, 0x0A, new byte[] { 0x06, r, g, b }, true);
            Console.WriteLine("StdStatic (0x03 0x0A 0x06): status=0x{0:X2}", r1[1]);

            // Method B: Extended matrix static with VARSTORE (class=0x0F, cmd=0x02, args=[0x01, 0x05, 0x01, 0x00, 0x00, 0x01, R, G, B])
            byte[] r2 = SendCommand(h, 0x09, 0x0F, 0x02, new byte[] { 0x01, 0x05, 0x01, 0x00, 0x00, 0x01, r, g, b }, true);
            Console.WriteLine("ExtStatic VARSTORE (0x0F 0x02): status=0x{0:X2}", r2[1]);
        }
        finally { CloseHandle(h); }
    }

    public static void SendCustomFrame(byte[,,] grid)
    {
        IntPtr h = OpenDevice();
        try
        {
            // Activate Custom Frame mode (class=0x03, cmd=0x0A, args=[0x05, 0x00])
            byte[] rMode = SendCommand(h, 0x02, 0x03, 0x0A, new byte[] { 0x05, 0x00 }, true);
            Console.WriteLine("SetMatrixEffect(CUSTOM_FRAME): status=0x{0:X2}", rMode[1]);

            for (byte row = 0; row < 6; row++)
            {
                byte[] args = new byte[52];
                args[0] = 0xFF;
                args[1] = row;
                args[2] = 0x00;
                args[3] = 0x0F;
                for (int col = 0; col < 16; col++)
                {
                    args[4 + col * 3 + 0] = grid[row, col, 0];
                    args[4 + col * 3 + 1] = grid[row, col, 1];
                    args[4 + col * 3 + 2] = grid[row, col, 2];
                }
                SendCommand(h, 0x34, 0x03, 0x0B, args, false);
            }
            Console.WriteLine("Sent 6 custom matrix rows (0..5).");
        }
        finally { CloseHandle(h); }
    }
}
"@

if (-not ("RazerBladeHid" -as [type])) {
    Add-Type -TypeDefinition $csharp -Language CSharp
}

if ($DeviceMode -ge 0) {
    [RazerBladeHid]::SetDeviceMode([byte]$DeviceMode)
}
if ($Brightness -ge 0) {
    [RazerBladeHid]::SetBrightness([byte]$Brightness)
}
if ($Logo -ne "") {
    [RazerBladeHid]::SetLogo($Logo)
}
if ($CustomTest) {
    $grid = New-Object 'byte[,,]' 6, 16, 3
    # Base: deep blue (#000080) across all keys
    for ($r = 0; $r -lt 6; $r++) {
        for ($c = 0; $c -lt 16; $c++) {
            $grid[$r, $c, 0] = 0x00
            $grid[$r, $c, 1] = 0x00
            $grid[$r, $c, 2] = 0x80
        }
    }
    # Highlight WASD in bright cyan (#00FFFF)
    foreach ($pos in @(@(2,3), @(3,2), @(3,3), @(3,4))) {
        $grid[$pos[0], $pos[1], 0] = 0x00
        $grid[$pos[0], $pos[1], 1] = 0xFF
        $grid[$pos[0], $pos[1], 2] = 0xFF
    }
    # Highlight Esc (0,1) in bright red (#FF0000) so we know it's our test!
    $grid[0, 1, 0] = 0xFF
    $grid[0, 1, 1] = 0x00
    $grid[0, 1, 2] = 0x00

    [RazerBladeHid]::SendCustomFrame($grid)
}
if ($FillHex -ne "") {
    $hex = $FillHex.TrimStart('#')
    $rVal = [Convert]::ToByte($hex.Substring(0,2), 16)
    $gVal = [Convert]::ToByte($hex.Substring(2,2), 16)
    $bVal = [Convert]::ToByte($hex.Substring(4,2), 16)
    $grid = New-Object 'byte[,,]' 6, 16, 3
    for ($r = 0; $r -lt 6; $r++) {
        for ($c = 0; $c -lt 16; $c++) {
            $grid[$r, $c, 0] = $rVal
            $grid[$r, $c, 1] = $gVal
            $grid[$r, $c, 2] = $bVal
        }
    }
    [RazerBladeHid]::SendCustomFrame($grid)
}
if ($KeymapProbe) {
    [RazerBladeHid]::SetBrightness(200)
    $grid = New-Object 'byte[,,]' 6, 16, 3
    $cells = @(
        # Top-right (Row 0)
        @(0, 13, 0xFF, 0x00, 0x00), # Red
        @(0, 14, 0x00, 0xFF, 0x00), # Green
        @(0, 15, 0x00, 0x00, 0xFF), # Blue
        # Row 4 right
        @(4, 14, 0xFF, 0xFF, 0x00), # Yellow
        @(4, 15, 0x00, 0xFF, 0xFF), # Cyan
        # Row 5 left + space
        @(5,  1, 0xFF, 0x00, 0x00), # Red
        @(5,  2, 0x00, 0xFF, 0x00), # Green
        @(5,  3, 0x00, 0x00, 0xFF), # Blue
        @(5,  5, 0xFF, 0xFF, 0xFF), # White
        @(5,  9, 0xFF, 0xFF, 0x00), # Yellow
        # Row 5 right
        @(5, 11, 0xFF, 0x00, 0x00), # Red
        @(5, 12, 0x00, 0xFF, 0x00), # Green
        @(5, 13, 0x00, 0x00, 0xFF), # Blue
        @(5, 14, 0xFF, 0xFF, 0xFF), # White
        @(5, 15, 0xFF, 0x00, 0xFF)  # Magenta
    )
    foreach ($p in $cells) {
        $grid[$p[0], $p[1], 0] = $p[2]
        $grid[$p[0], $p[1], 1] = $p[3]
        $grid[$p[0], $p[1], 2] = $p[4]
    }
    [RazerBladeHid]::SendCustomFrame($grid)
}
if ($HardwareStaticHex -ne "") {
    $hex = $HardwareStaticHex.TrimStart('#')
    $rVal = [Convert]::ToByte($hex.Substring(0,2), 16)
    $gVal = [Convert]::ToByte($hex.Substring(2,2), 16)
    $bVal = [Convert]::ToByte($hex.Substring(4,2), 16)
    [RazerBladeHid]::SetHardwareStatic($rVal, $gVal, $bVal)
}
if ($RightEdgeProbe) {
    [RazerBladeHid]::SetBrightness(255)
    $grid = New-Object 'byte[,,]' 6, 16, 3
    $cells = @(
        @(4,  1, 0xFF, 0x00, 0x00), # Red     (expect LShift)
        @(4,  2, 0xFF, 0xFF, 0x00), # Yellow  (expect unused)
        @(4, 13, 0x00, 0xFF, 0x00), # Green   (expect unused)
        @(4, 14, 0x00, 0x00, 0xFF), # Blue    (expect unused)
        @(4, 15, 0x00, 0xFF, 0xFF), # Cyan    (expect RShift)
        @(3, 15, 0xFF, 0xFF, 0xFF), # White   (expect Enter)
        @(2, 15, 0xFF, 0x00, 0xFF), # Magenta (expect \)
        @(1, 15, 0x00, 0xFF, 0x00)  # Green   (expect Backspace)
    )
    foreach ($p in $cells) {
        $grid[$p[0], $p[1], 0] = $p[2]
        $grid[$p[0], $p[1], 1] = $p[3]
        $grid[$p[0], $p[1], 2] = $p[4]
    }
    [RazerBladeHid]::SendCustomFrame($grid)
}
if ($Status -or (-not $CustomTest -and -not $KeymapProbe -and -not $RightEdgeProbe -and $Logo -eq "" -and $Brightness -lt 0 -and $DeviceMode -lt 0 -and $FillHex -eq "" -and $HardwareStaticHex -eq "")) {
    [RazerBladeHid]::PrintStatus()
}
