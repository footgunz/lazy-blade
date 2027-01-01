<#
.SYNOPSIS
    Read-only probe of Razer Blade 14 EC fan/power registers (class 0x0D on MI_02)
    and native GPU (nvml.dll) + Windows thermal sensors.
#>
param(
    [switch]$SpinTest
)
$ErrorActionPreference = "Stop"

$csharp = @"
using System;
using System.Runtime.InteropServices;
using System.Threading;

public static class FanSensorProbe
{
    private const uint DIGCF_PRESENT = 0x00000002;
    private const uint DIGCF_DEVICEINTERFACE = 0x00000010;
    private const uint FILE_SHARE_READ = 0x00000001;
    private const uint FILE_SHARE_WRITE = 0x00000002;
    private const uint OPEN_EXISTING = 3;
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

    // NVML
    [DllImport("nvml.dll", CallingConvention = CallingConvention.Cdecl)]
    private static extern int nvmlInit_v2();
    [DllImport("nvml.dll", CallingConvention = CallingConvention.Cdecl)]
    private static extern int nvmlShutdown();
    [DllImport("nvml.dll", CallingConvention = CallingConvention.Cdecl)]
    private static extern int nvmlDeviceGetHandleByIndex_v2(uint index, out IntPtr device);
    [DllImport("nvml.dll", CallingConvention = CallingConvention.Cdecl)]
    private static extern int nvmlDeviceGetTemperature(IntPtr device, uint sensorType, out uint temp);
    [DllImport("nvml.dll", CallingConvention = CallingConvention.Cdecl)]
    private static extern int nvmlDeviceGetPowerUsage(IntPtr device, out uint powerMw);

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
                        return path;
                }
                finally { Marshal.FreeHGlobal(buf); }
            }
        }
        finally { SetupDiDestroyDeviceInfoList(devInfo); }
        return null;
    }

    private static byte[] Query(IntPtr h, byte tx, byte len, byte cls, byte cmd, byte[] args)
    {
        byte[] buf = new byte[91];
        buf[0] = 0x00;
        buf[1 + 0] = 0x00;
        buf[1 + 1] = tx;
        buf[1 + 5] = len;
        buf[1 + 6] = cls;
        buf[1 + 7] = cmd;
        if (args != null)
            for (int i = 0; i < args.Length; i++) buf[1 + 8 + i] = args[i];
        byte crc = 0;
        for (int i = 2; i <= 87; i++) crc ^= buf[1 + i];
        buf[1 + 88] = crc;
        if (!HidD_SetFeature(h, buf, 91)) throw new Exception("SetFeature err=" + Marshal.GetLastWin32Error());
        Thread.Sleep(15);
        byte[] resp = new byte[91];
        if (!HidD_GetFeature(h, resp, 91)) throw new Exception("GetFeature err=" + Marshal.GetLastWin32Error());
        return resp;
    }

    public static void SpinTest()
    {
        string path = FindMi02Path();
        IntPtr h = CreateFile(path, 0, FILE_SHARE_READ | FILE_SHARE_WRITE, IntPtr.Zero, OPEN_EXISTING, 0, IntPtr.Zero);
        if (h == INVALID_HANDLE_VALUE) throw new Exception("CreateFile failed: " + Marshal.GetLastWin32Error());
        try
        {
            Console.WriteLine("Holding Balanced (0x00) + Manual (0x01) + 5400 RPM (0x36) for 15 seconds...");
            var f01 = Query(h, 0x01, 0x03, 0x0D, 0x01, new byte[] { 0x01, 0x01, 0x36 });
            var f02 = Query(h, 0x02, 0x03, 0x0D, 0x01, new byte[] { 0x01, 0x02, 0x36 });
            var m1  = Query(h, 0x03, 0x04, 0x0D, 0x02, new byte[] { 0x01, 0x01, 0x00, 0x01 });
            var m2  = Query(h, 0x04, 0x04, 0x0D, 0x02, new byte[] { 0x01, 0x02, 0x00, 0x01 });
            var f1  = Query(h, 0x05, 0x03, 0x0D, 0x01, new byte[] { 0x01, 0x01, 0x36 });
            var f2  = Query(h, 0x06, 0x03, 0x0D, 0x01, new byte[] { 0x01, 0x02, 0x36 });
            Console.WriteLine("Statuses: m1=0x{0:X2} m2=0x{1:X2} f1=0x{2:X2} f2=0x{3:X2}", m1[1], m2[1], f1[1], f2[1]);
            for (int t = 0; t < 15; t += 3)
            {
                var g1 = Query(h, (byte)(0x07 + t), 0x04, 0x0D, 0x82, new byte[] { 0x01, 0x01, 0x00, 0x00 });
                var r1 = Query(h, (byte)(0x08 + t), 0x03, 0x0D, 0x81, new byte[] { 0x01, 0x01, 0x00 });
                Console.WriteLine("t+{0,2}s: mode={1} rpm={2} ({3} RPM)", t, BitConverter.ToString(g1, 9, 4), BitConverter.ToString(r1, 9, 3), r1[11] * 100);
                Thread.Sleep(3000);
            }
        }
        finally
        {
            Console.WriteLine("Reverting to Balanced + Auto Fan...");
            Query(h, 0x05, 0x04, 0x0D, 0x02, new byte[] { 0x01, 0x01, 0x00, 0x00 });
            Query(h, 0x06, 0x04, 0x0D, 0x02, new byte[] { 0x01, 0x02, 0x00, 0x00 });
            CloseHandle(h);
        }
    }

    public static void Run()
    {
        string path = FindMi02Path();
        IntPtr h = CreateFile(path, 0, FILE_SHARE_READ | FILE_SHARE_WRITE, IntPtr.Zero, OPEN_EXISTING, 0, IntPtr.Zero);
        if (h == INVALID_HANDLE_VALUE) throw new Exception("CreateFile failed: " + Marshal.GetLastWin32Error());
        try
        {
            var rMode1 = Query(h, 0x10, 0x04, 0x0D, 0x82, new byte[] { 0x01, 0x01, 0x00, 0x00 });
            Console.WriteLine("GET_POWER_MODE(z1) : st=0x{0:X2} args={1}", rMode1[1], BitConverter.ToString(rMode1, 9, 4));
            var rMode2 = Query(h, 0x11, 0x04, 0x0D, 0x82, new byte[] { 0x01, 0x02, 0x00, 0x00 });
            Console.WriteLine("GET_POWER_MODE(z2) : st=0x{0:X2} args={1}", rMode2[1], BitConverter.ToString(rMode2, 9, 4));
            var rFan1  = Query(h, 0x12, 0x03, 0x0D, 0x81, new byte[] { 0x01, 0x01, 0x00 });
            Console.WriteLine("GET_FAN_RPM(z1)    : st=0x{0:X2} args={1} ({2} RPM)", rFan1[1], BitConverter.ToString(rFan1, 9, 3), rFan1[11] * 100);
            var rFan2  = Query(h, 0x13, 0x03, 0x0D, 0x81, new byte[] { 0x01, 0x02, 0x00 });
            Console.WriteLine("GET_FAN_RPM(z2)    : st=0x{0:X2} args={1} ({2} RPM)", rFan2[1], BitConverter.ToString(rFan2, 9, 3), rFan2[11] * 100);
            var rLim   = Query(h, 0x14, 0x0C, 0x0D, 0x83, new byte[12]);
            Console.WriteLine("GET_FAN_LIMITS     : st=0x{0:X2} args={1}", rLim[1], BitConverter.ToString(rLim, 9, 12));
            var rCpu   = Query(h, 0x15, 0x03, 0x0D, 0x87, new byte[] { 0x01, 0x01, 0x00 });
            Console.WriteLine("GET_CPU_BOOST      : st=0x{0:X2} args={1}", rCpu[1], BitConverter.ToString(rCpu, 9, 3));
            var rGpu   = Query(h, 0x16, 0x03, 0x0D, 0x87, new byte[] { 0x01, 0x02, 0x00 });
            Console.WriteLine("GET_GPU_BOOST      : st=0x{0:X2} args={1}", rGpu[1], BitConverter.ToString(rGpu, 9, 3));
        }
        finally { CloseHandle(h); }

        Console.WriteLine("--- NVML GPU ---");
        try
        {
            int rc = nvmlInit_v2();
            Console.WriteLine("nvmlInit_v2 rc=" + rc);
            if (rc == 0)
            {
                try
                {
                    IntPtr dev;
                    if (nvmlDeviceGetHandleByIndex_v2(0, out dev) == 0)
                    {
                        uint temp;
                        if (nvmlDeviceGetTemperature(dev, 0, out temp) == 0)
                            Console.WriteLine("NVIDIA GPU Temp: " + temp + " C");
                        uint pwr;
                        if (nvmlDeviceGetPowerUsage(dev, out pwr) == 0)
                            Console.WriteLine("NVIDIA GPU Power: " + (pwr / 1000.0).ToString("F1") + " W");
                    }
                }
                finally { nvmlShutdown(); }
            }
        }
        catch (Exception ex) { Console.WriteLine("NVML error: " + ex.Message); }
    }
}
"@

if (-not ("FanSensorProbe" -as [type])) {
    Add-Type -TypeDefinition $csharp -Language CSharp
}

if ($SpinTest) {
    [FanSensorProbe]::SpinTest()
} else {
    [FanSensorProbe]::Run()

    Write-Output "--- Windows Thermal Zones ---"
    Get-CimInstance -Namespace root/cimv2 -ClassName Win32_PerfFormattedData_Counters_ThermalZoneInformation -ErrorAction SilentlyContinue | Select-Object Name, Temperature, HighPrecisionTemperature | Format-Table -AutoSize
}
