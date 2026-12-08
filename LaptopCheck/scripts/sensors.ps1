# Module: sensor loop - prints one JSON line every ~1.5 s until the parent program exits.
# Uses only built-in performance counters and ACPI data; no drivers are installed.
$parent = 0
if ($P_parent) { $parent = [int]$P_parent }
$useAcpi = $null
while ($true) {
  if ($parent -gt 0 -and -not (Get-Process -Id $parent -ErrorAction SilentlyContinue)) { break }
  $o = [ordered]@{}
  $o.zones = @(Cim Win32_PerfFormattedData_Counters_ThermalZoneInformation | ForEach-Object {
    $k = $null
    if ($_.HighPrecisionTemperature) { $k = [double]$_.HighPrecisionTemperature / 10.0 }
    elseif ($_.Temperature) { $k = [double]$_.Temperature }
    if ($k -and $k -gt 200) { [ordered]@{ name = S $_.Name; c = [math]::Round($k - 273.15, 1) } }
  })
  if ($o.zones.Count -eq 0 -and $useAcpi -ne $false) {
    $acpi = @(Cim MSAcpi_ThermalZoneTemperature 'root\wmi')
    $useAcpi = ($acpi.Count -gt 0)
    $o.zones = @($acpi | ForEach-Object {
      if ($_.CurrentTemperature -gt 2000) { [ordered]@{ name = S $_.InstanceName; c = [math]::Round($_.CurrentTemperature / 10.0 - 273.15, 1) } }
    })
  }
  $p = Cim Win32_PerfFormattedData_Counters_ProcessorInformation 'root\cimv2' "Name='_Total'" | Select-Object -First 1
  if ($p) {
    $o.perf = N $p.PercentProcessorPerformance
    $o.limit = N $p.PercentPerformanceLimit
    $o.baseMHz = N $p.ProcessorFrequency
    $o.util = N $p.PercentProcessorUtility
    $o.load = N $p.PercentProcessorTime
  }
  $b = Cim BatteryStatus 'root\wmi' | Select-Object -First 1
  if ($b) {
    $o.bat = [ordered]@{
      online = [bool]$b.PowerOnline; charging = [bool]$b.Charging; discharging = [bool]$b.Discharging
      chargeRate = N $b.ChargeRate; dischargeRate = N $b.DischargeRate; remaining = N $b.RemainingCapacity; voltage = N $b.Voltage
    }
  }
  $w = Cim Win32_Battery | Select-Object -First 1
  if ($w) { $o.batPct = N $w.EstimatedChargeRemaining }
  try { Write-Line (ConvertTo-Json -InputObject $o -Depth 4 -Compress) } catch { break }
  Start-Sleep -Milliseconds 1500
}
