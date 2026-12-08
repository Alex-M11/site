# Module: battery (read-only). powercfg only writes a report file into LaptopCheck\tmp on the USB drive.
$r = [ordered]@{}

$r.win32 = @(Cim Win32_Battery | ForEach-Object {
  [ordered]@{
    name = S $_.Name
    deviceId = S $_.DeviceID
    status = N $_.BatteryStatus
    charge = N $_.EstimatedChargeRemaining
    chemistry = N $_.Chemistry
    runtimeMin = N $_.EstimatedRunTime
  }
})

$full = @{}
Cim BatteryFullChargedCapacity 'root\wmi' | ForEach-Object { $full[[string]$_.InstanceName] = N $_.FullChargedCapacity }
$cycles = @{}
Cim BatteryCycleCount 'root\wmi' | ForEach-Object { $cycles[[string]$_.InstanceName] = N $_.CycleCount }
$status = @{}
Cim BatteryStatus 'root\wmi' | ForEach-Object {
  $status[[string]$_.InstanceName] = [ordered]@{
    powerOnline = [bool]$_.PowerOnline
    charging = [bool]$_.Charging
    discharging = [bool]$_.Discharging
    critical = [bool]$_.Critical
    chargeRate = N $_.ChargeRate
    dischargeRate = N $_.DischargeRate
    remaining = N $_.RemainingCapacity
    voltage = N $_.Voltage
  }
}
$r.wmi = @(Cim BatteryStaticData 'root\wmi' | ForEach-Object {
  $in = [string]$_.InstanceName
  [ordered]@{
    instance = $in
    design = N $_.DesignedCapacity
    full = $full[$in]
    cycles = $cycles[$in]
    manufacturer = S $_.ManufactureName
    deviceName = S $_.DeviceName
    status = $status[$in]
  }
})
# Status may exist even when static data is not exposed.
if ($r.wmi.Count -eq 0 -and $status.Count -gt 0) {
  $r.wmi = @($status.Keys | ForEach-Object { [ordered]@{ instance = $_; design = $null; full = $full[$_]; cycles = $cycles[$_]; status = $status[$_] } })
}

# powercfg battery report (no admin needed). Parsed and deleted afterwards.
$r.report = $null
if ($P_tmp -and (Test-Path -LiteralPath $P_tmp)) {
  $xmlPath = Join-Path $P_tmp 'battery-report.xml'
  Remove-Item -LiteralPath $xmlPath -Force -ErrorAction SilentlyContinue
  & "$env:SystemRoot\System32\powercfg.exe" /batteryreport /xml /output "$xmlPath" 2>&1 | Out-Null
  if (Test-Path -LiteralPath $xmlPath) {
    try {
      $x = New-Object System.Xml.XmlDocument
      $x.Load($xmlPath)
      $rep = [ordered]@{}
      $rep.batteries = @($x.BatteryReport.Batteries.Battery | Where-Object { $_ } | ForEach-Object {
        [ordered]@{
          id = S $_.Id
          manufacturer = S $_.Manufacturer
          chemistry = S $_.Chemistry
          design = N $_.DesignCapacity
          full = N $_.FullChargeCapacity
          cycles = N $_.CycleCount
          manufactureDate = S $_.ManufactureDate
        }
      })
      $hist = @($x.BatteryReport.History.HistoryEntry | Where-Object { $_ })
      $rep.history = @($hist | Select-Object -Last 12 | ForEach-Object {
        $h = [ordered]@{}
        foreach ($a in $_.Attributes) { $h[$a.Name] = $a.Value }
        $h
      })
      $r.report = $rep
    } catch { $r.reportError = $_.Exception.Message }
    Remove-Item -LiteralPath $xmlPath -Force -ErrorAction SilentlyContinue
  }
}

Out-Result $r
