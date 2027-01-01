<#
.SYNOPSIS
    Read-only inventory of system hardware, USB topology for Razer VID_1532,
    driver stack, and active Razer services/drivers/processes.
#>
$ErrorActionPreference = "Continue"

$sys = Get-CimInstance Win32_ComputerSystem | Select-Object Manufacturer, Model, SystemSKUNumber, SystemFamily
$board = Get-CimInstance Win32_BaseBoard | Select-Object Manufacturer, Product, Version
$bios = Get-CimInstance Win32_BIOS | Select-Object Manufacturer, SMBIOSBIOSVersion, ReleaseDate
$os = Get-CimInstance Win32_OperatingSystem | Select-Object Caption, Version, BuildNumber, OSArchitecture

# All PnP devices matching VID_1532
$razerPnp = Get-PnpDevice | Where-Object { $_.InstanceId -match 'VID_1532' } | ForEach-Object {
    $id = $_.InstanceId
    $props = @{}
    foreach ($key in @(
        'DEVPKEY_Device_Parent',
        'DEVPKEY_Device_LocationInfo',
        'DEVPKEY_Device_Address',
        'DEVPKEY_Device_Service',
        'DEVPKEY_Device_UpperFilters',
        'DEVPKEY_Device_LowerFilters',
        'DEVPKEY_Device_DriverInfPath',
        'DEVPKEY_Device_DriverVersion',
        'DEVPKEY_Device_DriverProvider',
        'DEVPKEY_Device_HardwareIds',
        'DEVPKEY_Device_BusReportedDeviceDesc'
    )) {
        $p = Get-PnpDeviceProperty -InstanceId $id -KeyName $key -ErrorAction SilentlyContinue
        if ($p -and $null -ne $p.Data) {
            $props[$key.Replace('DEVPKEY_Device_', '')] = $p.Data
        }
    }
    [PSCustomObject]@{
        FriendlyName = $_.FriendlyName
        Class        = $_.Class
        Status       = $_.Status
        InstanceId   = $id
        Properties   = $props
    }
}

# Walk ancestor chain for USB\VID_1532&PID_0270
$kbdRoot = Get-PnpDevice | Where-Object { $_.InstanceId -match '^USB\\VID_1532&PID_0270\\' } | Select-Object -First 1
$ancestors = @()
if ($kbdRoot) {
    $curId = $kbdRoot.InstanceId
    while ($curId) {
        $dev = Get-PnpDevice -InstanceId $curId -ErrorAction SilentlyContinue
        $loc = (Get-PnpDeviceProperty -InstanceId $curId -KeyName 'DEVPKEY_Device_LocationInfo' -ErrorAction SilentlyContinue).Data
        $addr = (Get-PnpDeviceProperty -InstanceId $curId -KeyName 'DEVPKEY_Device_Address' -ErrorAction SilentlyContinue).Data
        $svc = (Get-PnpDeviceProperty -InstanceId $curId -KeyName 'DEVPKEY_Device_Service' -ErrorAction SilentlyContinue).Data
        $parent = (Get-PnpDeviceProperty -InstanceId $curId -KeyName 'DEVPKEY_Device_Parent' -ErrorAction SilentlyContinue).Data
        $ancestors += [PSCustomObject]@{
            InstanceId   = $curId
            FriendlyName = if ($dev) { $dev.FriendlyName } else { $null }
            Class        = if ($dev) { $dev.Class } else { $null }
            Service      = $svc
            LocationInfo = $loc
            Address      = $addr
        }
        if (-not $parent -or $parent -eq $curId) { break }
        $curId = $parent
    }
}

$services = Get-CimInstance Win32_Service | Where-Object {
    $_.Name -match 'razer|rz' -or $_.DisplayName -match 'razer' -or $_.PathName -match 'razer'
} | Select-Object Name, DisplayName, State, StartMode, PathName

$drivers = Get-CimInstance Win32_SystemDriver | Where-Object {
    $_.Name -match 'razer|rz' -or $_.DisplayName -match 'razer' -or $_.PathName -match 'razer|rz'
} | Select-Object Name, DisplayName, State, StartMode, PathName

$procs = Get-CimInstance Win32_Process | Where-Object {
    $_.Name -match 'razer|rz|synapse|chroma|gamemanager' -or $_.ExecutablePath -match 'Razer'
} | Select-Object ProcessId, Name, ExecutablePath

$tasks = Get-ScheduledTask -ErrorAction SilentlyContinue | Where-Object {
    $_.TaskName -match 'razer|rz' -or $_.TaskPath -match 'razer'
} | Select-Object TaskPath, TaskName, State

[PSCustomObject]@{
    System        = $sys
    BaseBoard     = $board
    BIOS          = $bios
    OS            = $os
    UsbAncestors  = $ancestors
    RazerPnp      = $razerPnp
    RazerServices = $services
    RazerDrivers  = $drivers
    RazerProcs    = $procs
    RazerTasks    = $tasks
} | ConvertTo-Json -Depth 6
