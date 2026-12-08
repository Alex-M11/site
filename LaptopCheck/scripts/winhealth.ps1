# Module: Windows and software health (read-only). Nothing is scanned, repaired, removed or changed.
$r = [ordered]@{}
$r.isAdmin = Test-Admin

# Windows image health flag (DISM CheckHealth only reads the stored flag; needs admin).
if ($r.isAdmin) {
  try {
    $h = Repair-WindowsImage -Online -CheckHealth -ErrorAction Stop
    $r.imageHealth = S $h.ImageHealthState
  } catch { $r.imageHealthError = S $_.Exception.Message }
}

# Microsoft Defender status and detection history.
try {
  $mp = Get-MpComputerStatus -ErrorAction Stop
  $r.defender = [ordered]@{
    service = [bool]$mp.AMServiceEnabled; realtime = [bool]$mp.RealTimeProtectionEnabled
    antivirus = [bool]$mp.AntivirusEnabled; tamper = [bool]$mp.IsTamperProtected
    signatures = D $mp.AntivirusSignatureLastUpdated; quickScan = D $mp.QuickScanEndTime; fullScan = D $mp.FullScanEndTime
  }
} catch { $r.defenderError = S $_.Exception.Message }
try {
  $names = @{}
  Get-MpThreat -ErrorAction Stop | ForEach-Object { $names[[string]$_.ThreatID] = @{ name = S $_.ThreatName; sev = N $_.SeverityID } }
  $r.threats = @(Get-MpThreatDetection -ErrorAction Stop | Sort-Object InitialDetectionTime -Descending | Select-Object -First 30 | ForEach-Object {
    $n = $names[[string]$_.ThreatID]
    [ordered]@{ name = $n.name; severity = $n.sev; time = D $_.InitialDetectionTime; success = [bool]$_.ActionSuccess; resources = @($_.Resources | Select-Object -First 3 | ForEach-Object { S $_ }) }
  })
} catch { $r.threats = @() }
$r.avProducts = @(Cim AntiVirusProduct 'root\SecurityCenter2' | ForEach-Object { [ordered]@{ name = S $_.displayName; state = N $_.productState } })

# Installed programs (names only).
$keys = @('HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*')
$seen = @{}
$r.software = @(Get-ItemProperty -Path $keys -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName -and -not $_.SystemComponent } | ForEach-Object {
  $n = S $_.DisplayName
  if ($n -and -not $seen.ContainsKey($n)) { $seen[$n] = 1; [ordered]@{ name = $n; publisher = S $_.Publisher; installed = S $_.InstallDate } }
} | Select-Object -First 500)

# Running processes and autostart entries (names and paths only).
$r.processes = @(Get-Process -ErrorAction SilentlyContinue | ForEach-Object { [ordered]@{ name = S $_.ProcessName; path = S $_.Path; cpu = N $_.CPU } } | Select-Object -First 400)
$run = @()
foreach ($k in 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Run', 'HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\Run', 'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run') {
  $p = Get-ItemProperty -Path $k -ErrorAction SilentlyContinue
  if ($p) { $p.PSObject.Properties | Where-Object { $_.Name -notmatch '^PS' } | ForEach-Object { $run += [ordered]@{ name = S $_.Name; cmd = S $_.Value } } }
}
$r.autorun = $run
$r.tasks = @(Get-ScheduledTask -ErrorAction SilentlyContinue | Where-Object { $_.TaskPath -notmatch '^\\Microsoft\\' } | Select-Object -First 200 | ForEach-Object {
  [ordered]@{ name = S $_.TaskName; path = S $_.TaskPath; state = S $_.State; exec = S (@($_.Actions | ForEach-Object { $_.Execute }) -join ' ') }
})
$r.services = @(Cim Win32_Service | Where-Object { $_.PathName -and $_.PathName -notmatch '\\Windows\\(System32|SysWOW64|servicing|WinSxS)\\|Microsoft' } | Select-Object -First 200 | ForEach-Object {
  [ordered]@{ name = S $_.Name; display = S $_.DisplayName; state = S $_.State; path = S $_.PathName }
})

# Traces of unofficial activation (registry value and well-known files; nothing is touched).
$spp = Get-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SoftwareProtectionPlatform' -ErrorAction SilentlyContinue
$r.kmsHost = S $spp.KeyManagementServiceName
$files = @("$env:SystemRoot\AutoKMS", "$env:SystemRoot\KMSAutoS", "$env:SystemRoot\System32\SECOH-QAD.exe", "$env:SystemRoot\System32\SECOH-QAD.dll",
  "$env:ProgramData\KMSAutoS", "$env:ProgramData\KMSAuto", "$env:SystemRoot\Setup\Scripts\SetupComplete.cmd")
$r.activatorFiles = @($files | Where-Object { Test-Path -LiteralPath $_ })

# User profiles, updates, OS install.
$r.profiles = @(Cim Win32_UserProfile | Where-Object { -not $_.Special } | ForEach-Object {
  [ordered]@{ path = S $_.LocalPath; lastUse = D $_.LastUseTime; loaded = [bool]$_.Loaded }
})
$hf = @(Get-HotFix -ErrorAction SilentlyContinue | Where-Object { $_.InstalledOn } | Sort-Object InstalledOn -Descending)
$r.hotfixCount = $hf.Count
if ($hf.Count -gt 0) { $r.lastHotfix = D $hf[0].InstalledOn; $r.lastHotfixId = S $hf[0].HotFixID }
$os = Cim Win32_OperatingSystem | Select-Object -First 1
$r.osInstall = D $os.InstallDate
$wu = Get-Service -Name wuauserv -ErrorAction SilentlyContinue
if ($wu) { $r.updateService = [ordered]@{ status = S $wu.Status; startType = S $wu.StartType } }
Out-Result $r
