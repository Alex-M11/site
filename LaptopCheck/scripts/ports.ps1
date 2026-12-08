# Module: live port monitor - USB devices, displays and power (read-only, lightweight).
$r = [ordered]@{}
$r.usb = @(Cim Win32_PnPEntity 'root\cimv2' "PNPDeviceID LIKE 'USB\\VID%'" | Where-Object {
  $_.Name -notmatch 'Hub|Root|Composite' } | ForEach-Object {
  [ordered]@{ id = S $_.PNPDeviceID; name = S $_.Name; cls = S $_.PNPClass; code = N $_.ConfigManagerErrorCode }
})
$r.removable = @(Cim Win32_LogicalDisk 'root\cimv2' 'DriveType=2' | ForEach-Object {
  [ordered]@{ drive = S $_.DeviceID; label = S $_.VolumeName; size = N $_.Size }
})
$conn = @{}
Cim WmiMonitorConnectionParams 'root\wmi' | ForEach-Object { $conn[[string]$_.InstanceName] = N $_.VideoOutputTechnology }
$r.monitors = @(Cim WmiMonitorID 'root\wmi' | ForEach-Object {
  $in = [string]$_.InstanceName
  [ordered]@{ id = $in; name = Dec $_.UserFriendlyName; maker = Dec $_.ManufacturerName; active = [bool]$_.Active; output = $conn[$in] }
})
$b = Cim BatteryStatus 'root\wmi' | Select-Object -First 1
if ($b) {
  $r.power = [ordered]@{ online = [bool]$b.PowerOnline; charging = [bool]$b.Charging; chargeRate = N $b.ChargeRate; dischargeRate = N $b.DischargeRate }
}
Out-Result $r
