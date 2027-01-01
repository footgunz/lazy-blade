<#
.SYNOPSIS
    Read-only inspection of Razer (VID 0x1532) USB/HID devices, interfaces,
    driver stacks, and HID report capabilities on Windows.
#>
param(
    [string]$VendorIdHex = "1532",
    [string]$ProductIdHex = ""
)

$ErrorActionPreference = "Stop"

$csharp = @"
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;

public static class HidInspector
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

    [StructLayout(LayoutKind.Sequential)]
    private struct HIDD_ATTRIBUTES
    {
        public int Size;
        public ushort VendorID;
        public ushort ProductID;
        public ushort VersionNumber;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct HIDP_CAPS
    {
        public ushort Usage;
        public ushort UsagePage;
        public ushort InputReportByteLength;
        public ushort OutputReportByteLength;
        public ushort FeatureReportByteLength;
        [MarshalAs(UnmanagedType.ByValArray, SizeConst = 17)]
        public ushort[] Reserved;
        public ushort NumberLinkCollectionNodes;
        public ushort NumberInputButtonCaps;
        public ushort NumberInputValueCaps;
        public ushort NumberInputDataIndices;
        public ushort NumberOutputButtonCaps;
        public ushort NumberOutputValueCaps;
        public ushort NumberOutputDataIndices;
        public ushort NumberFeatureButtonCaps;
        public ushort NumberFeatureValueCaps;
        public ushort NumberFeatureDataIndices;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct HIDP_VALUE_CAPS
    {
        public ushort UsagePage;
        public byte ReportID;
        public byte IsAlias;
        public ushort BitField;
        public ushort LinkCollection;
        public ushort LinkUsage;
        public ushort LinkUsagePage;
        public byte IsRange;
        public byte IsStringRange;
        public byte IsDesignatorRange;
        public byte IsAbsolute;
        public byte HasNull;
        public byte Reserved;
        public ushort BitSize;
        public ushort ReportCount;
        [MarshalAs(UnmanagedType.ByValArray, SizeConst = 5)]
        public ushort[] Reserved2;
        public uint UnitsExp;
        public uint Units;
        public int LogicalMin;
        public int LogicalMax;
        public int PhysicalMin;
        public int PhysicalMax;
        public ushort UsageMin;
        public ushort UsageMax;
        public ushort StringMin;
        public ushort StringMax;
        public ushort DesignatorMin;
        public ushort DesignatorMax;
        public ushort DataIndexMin;
        public ushort DataIndexMax;
    }

    public class FeatureCapInfo
    {
        public byte ReportID { get; set; }
        public string UsagePage { get; set; }
        public string UsageRange { get; set; }
        public ushort BitSize { get; set; }
        public ushort ReportCount { get; set; }
    }

    public class HidDeviceInfo
    {
        public string DevicePath { get; set; }
        public bool Opened { get; set; }
        public int LastError { get; set; }
        public string VendorId { get; set; }
        public string ProductId { get; set; }
        public string VersionNumber { get; set; }
        public string Manufacturer { get; set; }
        public string Product { get; set; }
        public string SerialNumber { get; set; }
        public string UsagePage { get; set; }
        public string Usage { get; set; }
        public ushort InputReportByteLength { get; set; }
        public ushort OutputReportByteLength { get; set; }
        public ushort FeatureReportByteLength { get; set; }
        public ushort NumberFeatureButtonCaps { get; set; }
        public ushort NumberFeatureValueCaps { get; set; }
        public List<FeatureCapInfo> FeatureValueCaps { get; set; }
    }

    [DllImport("hid.dll", SetLastError = true)]
    private static extern void HidD_GetHidGuid(out Guid hidGuid);

    [DllImport("setupapi.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern IntPtr SetupDiGetClassDevs(
        ref Guid ClassGuid,
        IntPtr Enumerator,
        IntPtr hwndParent,
        uint Flags);

    [DllImport("setupapi.dll", SetLastError = true)]
    private static extern bool SetupDiEnumDeviceInterfaces(
        IntPtr DeviceInfoSet,
        IntPtr DeviceInfoData,
        ref Guid InterfaceClassGuid,
        uint MemberIndex,
        ref SP_DEVICE_INTERFACE_DATA DeviceInterfaceData);

    [DllImport("setupapi.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern bool SetupDiGetDeviceInterfaceDetail(
        IntPtr DeviceInfoSet,
        ref SP_DEVICE_INTERFACE_DATA DeviceInterfaceData,
        IntPtr DeviceInterfaceDetailData,
        uint DeviceInterfaceDetailDataSize,
        out uint RequiredSize,
        IntPtr DeviceInfoData);

    [DllImport("setupapi.dll", SetLastError = true)]
    private static extern bool SetupDiDestroyDeviceInfoList(IntPtr DeviceInfoSet);

    [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern IntPtr CreateFile(
        string lpFileName,
        uint dwDesiredAccess,
        uint dwShareMode,
        IntPtr lpSecurityAttributes,
        uint dwCreationDisposition,
        uint dwFlagsAndAttributes,
        IntPtr hTemplateFile);

    [DllImport("kernel32.dll", SetLastError = true)]
    private static extern bool CloseHandle(IntPtr hObject);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern bool HidD_GetAttributes(IntPtr HidDeviceObject, ref HIDD_ATTRIBUTES Attributes);

    [DllImport("hid.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern bool HidD_GetManufacturerString(IntPtr HidDeviceObject, StringBuilder Buffer, uint BufferLength);

    [DllImport("hid.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern bool HidD_GetProductString(IntPtr HidDeviceObject, StringBuilder Buffer, uint BufferLength);

    [DllImport("hid.dll", SetLastError = true, CharSet = CharSet.Unicode)]
    private static extern bool HidD_GetSerialNumberString(IntPtr HidDeviceObject, StringBuilder Buffer, uint BufferLength);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern bool HidD_GetPreparsedData(IntPtr HidDeviceObject, out IntPtr PreparsedData);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern bool HidD_FreePreparsedData(IntPtr PreparsedData);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern uint HidP_GetCaps(IntPtr PreparsedData, out HIDP_CAPS Capabilities);

    [DllImport("hid.dll", SetLastError = true)]
    private static extern uint HidP_GetValueCaps(
        int ReportType,
        [Out] HIDP_VALUE_CAPS[] ValueCaps,
        ref ushort ValueCapsLength,
        IntPtr PreparsedData);

    public static List<HidDeviceInfo> Enumerate(string vidFilter, string pidFilter)
    {
        var results = new List<HidDeviceInfo>();
        Guid hidGuid;
        HidD_GetHidGuid(out hidGuid);

        IntPtr devInfo = SetupDiGetClassDevs(ref hidGuid, IntPtr.Zero, IntPtr.Zero, DIGCF_PRESENT | DIGCF_DEVICEINTERFACE);
        if (devInfo == INVALID_HANDLE_VALUE)
            return results;

        try
        {
            uint index = 0;
            while (true)
            {
                var ifaceData = new SP_DEVICE_INTERFACE_DATA();
                ifaceData.cbSize = (uint)Marshal.SizeOf(typeof(SP_DEVICE_INTERFACE_DATA));
                if (!SetupDiEnumDeviceInterfaces(devInfo, IntPtr.Zero, ref hidGuid, index, ref ifaceData))
                    break;
                index++;

                uint reqSize = 0;
                SetupDiGetDeviceInterfaceDetail(devInfo, ref ifaceData, IntPtr.Zero, 0, out reqSize, IntPtr.Zero);
                if (reqSize == 0)
                    continue;

                IntPtr detailBuf = Marshal.AllocHGlobal((int)reqSize);
                try
                {
                    int cbSize = (IntPtr.Size == 8) ? 8 : 6;
                    Marshal.WriteInt32(detailBuf, cbSize);
                    if (!SetupDiGetDeviceInterfaceDetail(devInfo, ref ifaceData, detailBuf, reqSize, out reqSize, IntPtr.Zero))
                        continue;

                    string path = Marshal.PtrToStringUni(new IntPtr(detailBuf.ToInt64() + 4));
                    if (!string.IsNullOrEmpty(vidFilter) &&
                        path.IndexOf("vid_" + vidFilter, StringComparison.OrdinalIgnoreCase) < 0)
                        continue;
                    if (!string.IsNullOrEmpty(pidFilter) &&
                        path.IndexOf("pid_" + pidFilter, StringComparison.OrdinalIgnoreCase) < 0)
                        continue;

                    var info = new HidDeviceInfo
                    {
                        DevicePath = path,
                        FeatureValueCaps = new List<FeatureCapInfo>()
                    };

                    IntPtr handle = CreateFile(path, 0, FILE_SHARE_READ | FILE_SHARE_WRITE, IntPtr.Zero, OPEN_EXISTING, 0, IntPtr.Zero);
                    if (handle == INVALID_HANDLE_VALUE)
                    {
                        info.Opened = false;
                        info.LastError = Marshal.GetLastWin32Error();
                        results.Add(info);
                        continue;
                    }

                    try
                    {
                        info.Opened = true;
                        var attrs = new HIDD_ATTRIBUTES { Size = Marshal.SizeOf(typeof(HIDD_ATTRIBUTES)) };
                        if (HidD_GetAttributes(handle, ref attrs))
                        {
                            info.VendorId = string.Format("0x{0:X4}", attrs.VendorID);
                            info.ProductId = string.Format("0x{0:X4}", attrs.ProductID);
                            info.VersionNumber = string.Format("0x{0:X4}", attrs.VersionNumber);
                        }

                        var sb = new StringBuilder(256);
                        if (HidD_GetManufacturerString(handle, sb, (uint)(sb.Capacity * 2)))
                            info.Manufacturer = sb.ToString();
                        sb.Clear();
                        if (HidD_GetProductString(handle, sb, (uint)(sb.Capacity * 2)))
                            info.Product = sb.ToString();
                        sb.Clear();
                        if (HidD_GetSerialNumberString(handle, sb, (uint)(sb.Capacity * 2)))
                            info.SerialNumber = sb.ToString();

                        IntPtr preparsed;
                        if (HidD_GetPreparsedData(handle, out preparsed))
                        {
                            try
                            {
                                HIDP_CAPS caps;
                                if (HidP_GetCaps(preparsed, out caps) == 0x00110000)
                                {
                                    info.UsagePage = string.Format("0x{0:X4}", caps.UsagePage);
                                    info.Usage = string.Format("0x{0:X4}", caps.Usage);
                                    info.InputReportByteLength = caps.InputReportByteLength;
                                    info.OutputReportByteLength = caps.OutputReportByteLength;
                                    info.FeatureReportByteLength = caps.FeatureReportByteLength;
                                    info.NumberFeatureButtonCaps = caps.NumberFeatureButtonCaps;
                                    info.NumberFeatureValueCaps = caps.NumberFeatureValueCaps;

                                    if (caps.NumberFeatureValueCaps > 0)
                                    {
                                        ushort count = caps.NumberFeatureValueCaps;
                                        var vcaps = new HIDP_VALUE_CAPS[count];
                                        if (HidP_GetValueCaps(2, vcaps, ref count, preparsed) == 0x00110000)
                                        {
                                            for (int i = 0; i < count; i++)
                                            {
                                                var vc = vcaps[i];
                                                info.FeatureValueCaps.Add(new FeatureCapInfo
                                                {
                                                    ReportID = vc.ReportID,
                                                    UsagePage = string.Format("0x{0:X4}", vc.UsagePage),
                                                    UsageRange = vc.IsRange != 0
                                                        ? string.Format("0x{0:X4}-0x{1:X4}", vc.UsageMin, vc.UsageMax)
                                                        : string.Format("0x{0:X4}", vc.UsageMin),
                                                    BitSize = vc.BitSize,
                                                    ReportCount = vc.ReportCount
                                                });
                                            }
                                        }
                                    }
                                }
                            }
                            finally
                            {
                                HidD_FreePreparsedData(preparsed);
                            }
                        }
                    }
                    finally
                    {
                        CloseHandle(handle);
                    }

                    results.Add(info);
                }
                finally
                {
                    Marshal.FreeHGlobal(detailBuf);
                }
            }
        }
        finally
        {
            SetupDiDestroyDeviceInfoList(devInfo);
        }

        return results;
    }
}
"@

if (-not ("HidInspector" -as [type])) {
    Add-Type -TypeDefinition $csharp -Language CSharp
}

$devices = [HidInspector]::Enumerate($VendorIdHex, $ProductIdHex)
$devices | ConvertTo-Json -Depth 5
