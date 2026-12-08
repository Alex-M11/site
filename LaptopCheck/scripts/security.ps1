# Module: security and identification (read-only).
$r = [ordered]@{}
$r.isAdmin = Test-Admin
$cs = Cim Win32_ComputerSystem | Select-Object -First 1
$csp = Cim Win32_ComputerSystemProduct | Select-Object -First 1
$bios = Cim Win32_BIOS | Select-Object -First 1
$bb = Cim Win32_BaseBoard | Select-Object -First 1
$enc = Cim Win32_SystemEnclosure | Select-Object -First 1

$r.ids = [ordered]@{
  manufacturer = S $cs.Manufacturer
  model = S $cs.Model
  productName = S $csp.Name
  family = S $cs.SystemFamily
  sku = S $cs.SystemSKUNumber
  biosSerial = S $bios.SerialNumber
  productSerial = S $csp.IdentifyingNumber
  enclosureSerial = S $enc.SerialNumber
  boardSerial = S $bb.SerialNumber
  boardProduct = S $bb.Product
  uuid = S $csp.UUID
  assetTag = S $enc.SMBIOSAssetTag
  chassisTypes = @($enc.ChassisTypes | ForEach-Object { N $_ })
}

# BIOS/UEFI passwords: generic SMBIOS status (0 disabled, 1 enabled, 2 not implemented, 3 unknown).
$r.passwords = [ordered]@{
  admin = N $cs.AdminPasswordStatus
  powerOn = N $cs.PowerOnPasswordStatus
  keyboard = N $cs.KeyboardPasswordStatus
}
# Vendor WMI interfaces (only read whether a password is set).
$vp = [ordered]@{}
$lp = Cim Lenovo_BiosPasswordSettings 'root\wmi' | Select-Object -First 1
if ($lp) { $vp.lenovoPasswordState = N $lp.PasswordState }
$hp = @(Cim HP_BIOSPassword 'root\HP\InstrumentedBIOS' | ForEach-Object { [ordered]@{ name = S $_.Name; isSet = N $_.IsSet } })
if ($hp.Count -gt 0) { $vp.hp = $hp }
$dp = @(Cim PasswordObject 'root\dcim\sysman\wmisecurity' | ForEach-Object { [ordered]@{ name = S $_.NameId; isSet = N $_.IsPasswordSet } })
if ($dp.Count -gt 0) { $vp.dell = $dp }
$r.vendorPasswords = $vp

# TPM
$tpm = [ordered]@{}
try {
  $t = Get-CimInstance -Namespace 'root\cimv2\Security\MicrosoftTpm' -ClassName Win32_Tpm -ErrorAction Stop | Select-Object -First 1
  $tpm.wmiAccess = $true
  if ($t) {
    $tpm.present = $true
    $tpm.enabled = [bool]$t.IsEnabled_InitialValue
    $tpm.activated = [bool]$t.IsActivated_InitialValue
    $tpm.owned = [bool]$t.IsOwned_InitialValue
    $tpm.specVersion = S $t.SpecVersion
    $tpm.manufacturer = S $t.ManufacturerIdTxt
  } else { $tpm.present = $false }
} catch { $tpm.wmiAccess = $false }
$tpmDev = @(Get-PnpDevice -PresentOnly -ErrorAction SilentlyContinue | Where-Object { $_.FriendlyName -match 'Trusted Platform Module|\bTPM\b' -or $_.InstanceId -match '^ACPI\\(MSFT0101|PNP0C31)' })
$tpm.devices = @($tpmDev | ForEach-Object { [ordered]@{ name = S $_.FriendlyName; status = S $_.Status } })
$tt = & "$env:SystemRoot\System32\tpmtool.exe" getdeviceinformation 2>$null
if ($tt) {
  $txt = ($tt | Out-String)
  $tpm.tpmtool = S $txt.Substring(0, [Math]::Min(1500, $txt.Length))
}
$r.tpm = $tpm

# Secure Boot
$sb = [ordered]@{ firmwareType = S $env:firmware_type }
try { $sb.confirm = [bool](Confirm-SecureBootUEFI -ErrorAction Stop) } catch { $sb.confirmError = S $_.Exception.GetType().Name }
$sbReg = Get-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\SecureBoot\State' -ErrorAction SilentlyContinue
if ($sbReg) { $sb.registry = N $sbReg.UEFISecureBootEnabled }
$r.secureBoot = $sb

# Domain / Entra ID (Azure AD) / MDM / Autopilot
$m = [ordered]@{ partOfDomain = [bool]$cs.PartOfDomain; domain = S $cs.Domain; workgroup = S $cs.Workgroup }
$ds = & "$env:SystemRoot\System32\dsregcmd.exe" /status 2>$null
if ($ds) {
  foreach ($k in @('AzureAdJoined', 'EnterpriseJoined', 'DomainJoined', 'WorkplaceJoined', 'TenantName', 'DomainName', 'MdmUrl')) {
    $line = $ds | Where-Object { $_ -match ('^\s*' + $k + '\s*:') } | Select-Object -First 1
    if ($line) { $m[$k] = S (($line -split ':', 2)[1]) }
  }
}
$m.enrollments = @(Get-ChildItem -Path 'HKLM:\SOFTWARE\Microsoft\Enrollments' -ErrorAction SilentlyContinue | ForEach-Object {
  $p = Get-ItemProperty -Path $_.PSPath -ErrorAction SilentlyContinue
  if ($p -and ($p.ProviderID -or $p.UPN)) {
    $upnDomain = $null
    if ($p.UPN -and ([string]$p.UPN).Contains('@')) { $upnDomain = '@' + ([string]$p.UPN).Split('@')[-1] }
    [ordered]@{ provider = S $p.ProviderID; upnDomain = $upnDomain; type = N $p.EnrollmentType; state = N $p.EnrollmentState }
  }
})
$ap = Get-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Provisioning\Diagnostics\Autopilot' -ErrorAction SilentlyContinue
if ($ap) {
  $m.autopilot = [ordered]@{
    tenantDomain = S $ap.CloudAssignedTenantDomain
    tenantId = S $ap.CloudAssignedTenantId
    forcedEnrollment = N $ap.CloudAssignedForcedEnrollment
    oobeConfig = N $ap.CloudAssignedOobeConfig
  }
}
$m.policyKeys = @(Get-ChildItem -Path 'HKLM:\SOFTWARE\Policies' -Recurse -ErrorAction SilentlyContinue).Count
$r.management = $m

# Anti-theft, management and remote-access agents (services only, nothing is changed).
$pattern = 'rpcnet|Absolute|Computrace|CTES|^LMS$|IntuneManagementExtension|CcmExec|ManageEngine|Kaseya|NinjaRMM|TeamViewer|AnyDesk|LogMeIn|ScreenConnect|RustDesk|Splashtop|Radmin'
$dpattern = 'Absolute|Computrace|Intel\(R\) Management and Security|Intune|Configuration Manager|ManageEngine|Kaseya|NinjaRMM|TeamViewer|AnyDesk|LogMeIn|ScreenConnect|RustDesk|Splashtop|Radmin'
$r.services = @(Cim Win32_Service | Where-Object { $_.Name -match $pattern -or $_.DisplayName -match $dpattern } | ForEach-Object {
  [ordered]@{ name = S $_.Name; display = S $_.DisplayName; state = S $_.State; start = S $_.StartMode }
})

# BitLocker / device encryption
$bl = @()
try {
  $bl = @(Get-BitLockerVolume -ErrorAction Stop | ForEach-Object {
    [ordered]@{ drive = S $_.MountPoint; source = 'cmdlet'; volumeStatus = S $_.VolumeStatus; protection = S $_.ProtectionStatus; percent = N $_.EncryptionPercentage }
  })
} catch { }
if ($bl.Count -eq 0) {
  try {
    $sh = New-Object -ComObject Shell.Application
    $bl = @(Cim Win32_LogicalDisk 'root\cimv2' 'DriveType=3' | ForEach-Object {
      $v = $null
      try { $v = $sh.NameSpace($_.DeviceID + '\').Self.ExtendedProperty('System.Volume.BitLockerProtection') } catch { }
      [ordered]@{ drive = S $_.DeviceID; source = 'shell'; shellValue = N $v }
    })
  } catch { }
}
$r.bitlocker = $bl

# Windows activation (the product key itself is never read or shown).
$lic = Cim SoftwareLicensingProduct 'root\cimv2' "ApplicationID='55c92734-d682-4d71-983e-d6ec3f16059f' AND PartialProductKey IS NOT NULL" | Select-Object -First 1
$sls = Cim SoftwareLicensingService | Select-Object -First 1
$r.license = [ordered]@{
  status = N $lic.LicenseStatus
  name = S $lic.Name
  channel = S $lic.ProductKeyChannel
  description = S $lic.Description
  oemKeyInFirmware = [bool]($sls -and $sls.OA3xOriginalProductKey)
}

Out-Result $r
