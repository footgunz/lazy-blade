<#
.SYNOPSIS
    Safe read-only test of direct Windows HID Feature Report access
    (HidD_SetFeature / HidD_GetFeature) on Razer Blade 14 MI_02
    using dwDesiredAccess = 0 (no admin, no Zadig, no Razer SDK).
#>
$ErrorActionPreference = "Stop"

$csharp = @"
using System;
using System.Runtime.InteropServices;
using System.Threading;

public static class RazerHidProbe
{
    private const uint DIGCF_PRESENT = 0x00000002;
    private const uint DIGCF_DEVICEINTERFACE = 0x00000010;
    private const uint FILE_SHARE_READ = 0x00000001;
    private const uint FILE_SHARE_WRITE = 0x00000002;
    private const uint OPEN_EXISTING = 3;
    private const uint GENERIC_READ = 0x80000000;
    private const uint GENERIC_WRITE = 0x40000000;
    private static readonly IntPtr INVALID_HANDLE_VALUE = new IntPtr(-1);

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

    [DllImport("setupapi.dll", SetLastError = true)]
    private static extern bool SetupDiDestroyDeviceInfoList(IntPtr DeviceInfoSet);

    [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern IntPtr CreateFile(string lpFileName, uint dwDesiredAccess, uint dwShareMode, IntPtr lpSecurityAttributes, uint dwCreationDisposition, uint dwFlagsAndAttributes, IntPtr hTemplateFile);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool CloseHandle(IntPtr hObject);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern bool HidD_SetFeature(IntPtr HidDeviceObject, byte[] ReportBuffer, uint ReportBufferLength);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern bool HidD_GetFeature(IntPtr HidDeviceObject, byte[] ReportBuffer, uint ReportBufferLength);

    public static string FindMi02Path()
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

    public static byte[] BuildPacket(byte txId, byte dataSize, byte cmdClass, byte cmdId, byte[] args)
    {
        byte[] buf = new byte[91]; // buf[0] = Report ID 0x00, buf[1..90] = 90-byte Razer packet
        buf[0] = 0x00;
        buf[1 + 0] = 0x00; // status
        buf[1 + 1] = txId;
        buf[1 + 2] = 0x00; // remaining hi
        buf[1 + 3] = 0x00; // remaining lo
        buf[1 + 4] = 0x00; // proto
        buf[1 + 5] = dataSize;
        buf[1 + 6] = cmdClass;
        buf[1 + 7] = cmdId;
        if (args != null)
        {
            for (int i = 0; i < args.Length && i < 80; i++)
                buf[1 + 8 + i] = args[i];
        }
        byte crc = 0;
        for (int i = 2; i <= 87; i++)
            crc ^= buf[1 + i];
        buf[1 + 88] = crc;
        buf[1 + 89] = 0x00;
        return buf;
    }

    public static void Probe(bool readWriteAccess)
    {
        string path = FindMi02Path();
        Console.WriteLine("Path: " + path);
        if (path == null) return;

        uint access = readWriteAccess ? (GENERIC_READ | GENERIC_WRITE) : 0u;
        Console.WriteLine("Opening with dwDesiredAccess=0x" + access.ToString("X8"));
        IntPtr h = CreateFile(path, access, FILE_SHARE_READ | FILE_SHARE_WRITE, IntPtr.Zero, OPEN_EXISTING, 0, IntPtr.Zero);
        if (h == INVALID_HANDLE_VALUE)
        {
            Console.WriteLine("CreateFile FAILED, Win32Error=" + Marshal.GetLastWin32Error());
            return;
        }

        try
        {
            Console.WriteLine("CreateFile SUCCEEDED!");
            // Read-only query: GET_DEVICE_MODE (class=0x00, cmd=0x84, len=0x02)
            byte[] req = BuildPacket(0x1F, 0x02, 0x00, 0x84, new byte[] { 0x00, 0x00 });
            bool okSet = HidD_SetFeature(h, req, (uint)req.Length);
            Console.WriteLine("HidD_SetFeature (GET_DEVICE_MODE): ok=" + okSet + " err=" + (okSet ? 0 : Marshal.GetLastWin32Error()));
            if (!okSet) return;

            Thread.Sleep(20);
            byte[] resp = new byte[91];
            resp[0] = 0x00;
            bool okGet = HidD_GetFeature(h, resp, (uint)resp.Length);
            Console.WriteLine("HidD_GetFeature: ok=" + okGet + " err=" + (okGet ? 0 : Marshal.GetLastWin32Error()));
            if (okGet)
            {
                Console.WriteLine("Response (first 16 bytes of 90B frame): " + BitConverter.ToString(resp, 1, 16));
                Console.WriteLine("Status=0x" + resp[1].ToString("X2") + " Mode=0x" + resp[9].ToString("X2") + " Param=0x" + resp[10].ToString("X2"));
            }

            // Read-only query: GET_LED_BRIGHTNESS (class=0x03, cmd=0x83, len=0x03, args=[0x01, 0x05, 0x00])
            byte[] reqBri = BuildPacket(0x1F, 0x03, 0x03, 0x83, new byte[] { 0x01, 0x05, 0x00 });
            if (HidD_SetFeature(h, reqBri, (uint)reqBri.Length))
            {
                Thread.Sleep(20);
                byte[] respBri = new byte[91];
                respBri[0] = 0x00;
                if (HidD_GetFeature(h, respBri, (uint)respBri.Length))
                {
                    Console.WriteLine("GET_LED_BRIGHTNESS resp: " + BitConverter.ToString(respBri, 1, 16));
                    Console.WriteLine("Status=0x" + respBri[1].ToString("X2") + " Brightness=" + respBri[11] + " (0x" + respBri[11].ToString("X2") + ")");
                }
            }

            // Read-only query: GET_LED_STATE for LOGO_LED (class=0x03, cmd=0x80, len=0x03, args=[0x00, 0x04, 0x00])
            byte[] reqLogo = BuildPacket(0x1F, 0x03, 0x03, 0x80, new byte[] { 0x00, 0x04, 0x00 });
            if (HidD_SetFeature(h, reqLogo, (uint)reqLogo.Length))
            {
                Thread.Sleep(20);
                byte[] respLogo = new byte[91];
                respLogo[0] = 0x00;
                if (HidD_GetFeature(h, respLogo, (uint)respLogo.Length))
                {
                    Console.WriteLine("GET_LOGO_STATE resp: " + BitConverter.ToString(respLogo, 1, 16));
                    Console.WriteLine("Status=0x" + respLogo[1].ToString("X2") + " LogoState=" + respLogo[11]);
                }
            }
        }
        finally
        {
            CloseHandle(h);
        }
    }
}
"@

if (-not ("RazerHidProbe" -as [type])) {
    Add-Type -TypeDefinition $csharp -Language CSharp
}

Write-Output "=== Test 1: dwDesiredAccess = 0 ==="
[RazerHidProbe]::Probe($false)
Write-Output ""
Write-Output "=== Test 2: dwDesiredAccess = GENERIC_READ | GENERIC_WRITE ==="
[RazerHidProbe]::Probe($true)
