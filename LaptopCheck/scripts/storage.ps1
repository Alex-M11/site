# Module: storage devices (read-only). Never touches partitions or data.
$r = [ordered]@{}
$r.isAdmin = Test-Admin

$launchDisk = $null
if ($P_drive) {
  try { $launchDisk = [int](Get-Partition -DriveLetter $P_drive -ErrorAction Stop | Select-Object -First 1).DiskNumber } catch { }
}
$r.launchDisk = $launchDisk

$r.disks = @(Get-PhysicalDisk -ErrorAction SilentlyContinue | Sort-Object { [int]$_.DeviceId } | ForEach-Object {
  $d = $_
  $c = $null
  try { $c = $d | Get-StorageReliabilityCounter -ErrorAction Stop } catch { }
  $rel = $null
  if ($c) {
    $rel = [ordered]@{
      temperature = N $c.Temperature
      temperatureMax = N $c.TemperatureMax
      wear = N $c.Wear
      powerOnHours = N $c.PowerOnHours
      startStopCycles = N $c.StartStopCycleCount
      loadUnloadCycles = N $c.LoadUnloadCycleCount
      readErrorsTotal = N $c.ReadErrorsTotal
      readErrorsCorrected = N $c.ReadErrorsCorrected
      readErrorsUncorrected = N $c.ReadErrorsUncorrected
      writeErrorsTotal = N $c.WriteErrorsTotal
      writeErrorsUncorrected = N $c.WriteErrorsUncorrected
    }
  }
  $num = [int]$d.DeviceId
  [ordered]@{
    number = $num
    name = S $d.FriendlyName
    model = S $d.Model
    serial = S $d.SerialNumber
    firmware = S $d.FirmwareVersion
    mediaType = S $d.MediaType
    busType = S $d.BusType
    size = N $d.Size
    health = S $d.HealthStatus
    operational = @($d.OperationalStatus | ForEach-Object { S $_ })
    isLaunchDisk = ($null -ne $launchDisk -and $num -eq $launchDisk)
    reliability = $rel
  }
})

# Older systems without the Storage module: fall back to Win32_DiskDrive.
if ($r.disks.Count -eq 0) {
  $r.disks = @(Cim Win32_DiskDrive | ForEach-Object {
    $num = [int]$_.Index
    [ordered]@{
      number = $num
      name = S $_.Model
      model = S $_.Model
      serial = S $_.SerialNumber
      firmware = S $_.FirmwareRevision
      mediaType = S $_.MediaType
      busType = S $_.InterfaceType
      size = N $_.Size
      health = S $_.Status
      operational = @()
      isLaunchDisk = ($null -ne $launchDisk -and $num -eq $launchDisk)
      reliability = $null
    }
  })
}

# Windows' own failure prediction (SMART threshold exceeded), admin only.
$r.predictFailure = @(Cim MSStorageDriver_FailurePredictStatus 'root\wmi' | ForEach-Object {
  [ordered]@{ instance = S $_.InstanceName; predictFailure = [bool]$_.PredictFailure; reason = N $_.Reason }
})

Out-Result $r
