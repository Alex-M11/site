# Module: system information (read-only)
$r = [ordered]@{}
$r.isAdmin = Test-Admin
$cs = Cim Win32_ComputerSystem | Select-Object -First 1
$csp = Cim Win32_ComputerSystemProduct | Select-Object -First 1
$bios = Cim Win32_BIOS | Select-Object -First 1
$bb = Cim Win32_BaseBoard | Select-Object -First 1
$os = Cim Win32_OperatingSystem | Select-Object -First 1

$r.computer = [ordered]@{
  manufacturer = S $cs.Manufacturer
  model = S $cs.Model
  family = S $cs.SystemFamily
  sku = S $cs.SystemSKUNumber
  productName = S $csp.Name
  productVersion = S $csp.Version
  totalPhysicalMemory = N $cs.TotalPhysicalMemory
  pcSystemType = N $cs.PCSystemType
  hostname = S $env:COMPUTERNAME
}
$r.bios = [ordered]@{
  vendor = S $bios.Manufacturer
  version = S $bios.SMBIOSBIOSVersion
  releaseDate = D $bios.ReleaseDate
  smbios = S ("{0}.{1}" -f $bios.SMBIOSMajorVersion, $bios.SMBIOSMinorVersion)
  firmwareType = S $env:firmware_type
}
$r.board = [ordered]@{
  manufacturer = S $bb.Manufacturer
  product = S $bb.Product
  version = S $bb.Version
}
$r.os = [ordered]@{
  caption = S $os.Caption
  version = S $os.Version
  build = S $os.BuildNumber
  arch = S $os.OSArchitecture
  installDate = D $os.InstallDate
  lastBoot = D $os.LastBootUpTime
}

$r.cpu = @(Cim Win32_Processor | ForEach-Object {
  [ordered]@{
    name = S $_.Name
    manufacturer = S $_.Manufacturer
    cores = N $_.NumberOfCores
    threads = N $_.NumberOfLogicalProcessors
    maxMHz = N $_.MaxClockSpeed
    l2KB = N $_.L2CacheSize
    l3KB = N $_.L3CacheSize
    virtualization = $_.VirtualizationFirmwareEnabled
  }
})

# Dedicated video memory: the registry value is accurate above 4 GB (AdapterRAM is 32-bit).
$vram = @{}
$classKey = 'HKLM:\SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}'
Get-ChildItem -Path $classKey -ErrorAction SilentlyContinue | ForEach-Object {
  $p = Get-ItemProperty -Path $_.PSPath -ErrorAction SilentlyContinue
  if ($p -and $p.DriverDesc) {
    $m = $null
    $q = $p.'HardwareInformation.qwMemorySize'
    if ($q) { $m = [double]$q }
    else {
      $v = $p.'HardwareInformation.MemorySize'
      if ($v -is [byte[]] -and $v.Length -ge 4) { $m = [double][BitConverter]::ToUInt32($v, 0) }
      elseif ($v) { $m = [double]$v }
    }
    if ($m) { $vram[[string]$p.DriverDesc] = $m }
  }
}
$r.gpu = @(Cim Win32_VideoController | ForEach-Object {
  $n = S $_.Name
  $vm = $null
  if ($n -and $vram.ContainsKey($n)) { $vm = $vram[$n] }
  [ordered]@{
    name = $n
    vendor = S $_.AdapterCompatibility
    driverVersion = S $_.DriverVersion
    driverDate = D $_.DriverDate
    adapterRAM = N $_.AdapterRAM
    vram = $vm
    status = S $_.Status
    errorCode = N $_.ConfigManagerErrorCode
    hRes = N $_.CurrentHorizontalResolution
    vRes = N $_.CurrentVerticalResolution
    refresh = N $_.CurrentRefreshRate
    maxRefresh = N $_.MaxRefreshRate
  }
})

$r.memory = @(Cim Win32_PhysicalMemory | ForEach-Object {
  [ordered]@{
    capacity = N $_.Capacity
    speed = N $_.Speed
    configuredSpeed = N $_.ConfiguredClockSpeed
    manufacturer = S $_.Manufacturer
    part = S $_.PartNumber
    slot = S $_.DeviceLocator
    formFactor = N $_.FormFactor
    smbiosType = N $_.SMBIOSMemoryType
  }
})
$arr = Cim Win32_PhysicalMemoryArray | Where-Object { $_.Use -eq 3 } | Select-Object -First 1
if ($arr) {
  $r.memoryArray = [ordered]@{ slots = N $arr.MemoryDevices; maxCapacityKB = N $arr.MaxCapacityEx }
}

# Displays: EDID names, connection type and physical size.
$conn = @{}
Cim WmiMonitorConnectionParams 'root\wmi' | ForEach-Object { $conn[[string]$_.InstanceName] = N $_.VideoOutputTechnology }
$size = @{}
Cim WmiMonitorBasicDisplayParams 'root\wmi' | ForEach-Object { $size[[string]$_.InstanceName] = @((N $_.MaxHorizontalImageSize), (N $_.MaxVerticalImageSize)) }
$r.monitors = @(Cim WmiMonitorID 'root\wmi' | ForEach-Object {
  $in = [string]$_.InstanceName
  $sz = $size[$in]
  [ordered]@{
    name = Dec $_.UserFriendlyName
    maker = Dec $_.ManufacturerName
    product = Dec $_.ProductCodeID
    year = N $_.YearOfManufacture
    active = [bool]$_.Active
    output = $conn[$in]
    widthCm = if ($sz) { $sz[0] } else { $null }
    heightCm = if ($sz) { $sz[1] } else { $null }
  }
})

Out-Result $r
