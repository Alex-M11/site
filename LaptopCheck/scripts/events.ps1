# Module: Windows System log - crashes, hardware errors, disk errors (read-only).
$r = [ordered]@{}
if ($P_since) { $since = [datetime]::ParseExact($P_since, "yyyy-MM-dd'T'HH:mm:ss", [Globalization.CultureInfo]::InvariantCulture) }
else {
  $days = 30
  if ($P_days) { $days = [int]$P_days }
  $since = (Get-Date).AddDays(-$days)
}
$r.since = D $since

$defs = @(
  @{ key = 'kernelPower41'; provider = 'Microsoft-Windows-Kernel-Power'; ids = @(41) },
  @{ key = 'unexpectedShutdown'; provider = 'EventLog'; ids = @(6008) },
  @{ key = 'bugcheck'; provider = 'Microsoft-Windows-WER-SystemErrorReporting'; ids = @(1001) },
  @{ key = 'whea'; provider = 'Microsoft-Windows-WHEA-Logger'; ids = $null },
  @{ key = 'diskBadBlock'; provider = 'disk'; ids = @(7) },
  @{ key = 'diskIo'; provider = 'disk'; ids = @(51, 153, 154) },
  @{ key = 'nvme'; provider = 'stornvme'; ids = @(11) },
  @{ key = 'ntfs'; provider = 'Ntfs'; ids = @(55, 98) },
  @{ key = 'displayTdr'; provider = 'Display'; ids = @(4101) },
  @{ key = 'boots'; provider = 'Microsoft-Windows-Kernel-General'; ids = @(12) }
)

foreach ($d in $defs) {
  $fh = @{ LogName = 'System'; ProviderName = $d.provider; StartTime = $since }
  if ($d.ids) { $fh.Id = $d.ids }
  $ev = @()
  try { $ev = @(Get-WinEvent -FilterHashtable $fh -MaxEvents 500 -ErrorAction Stop) } catch { }
  $entry = [ordered]@{
    count = $ev.Count
    errors = @($ev | Where-Object { $_.Level -le 2 -and $_.Level -ge 1 }).Count
  }
  if ($d.key -ne 'boots') {
    $entry.last = @($ev | Select-Object -First 5 | ForEach-Object {
      $msg = $null
      try { $msg = S $_.Message } catch { }
      if ($msg -and $msg.Length -gt 300) { $msg = $msg.Substring(0, 300) + '...' }
      [ordered]@{ time = D $_.TimeCreated; id = $_.Id; level = $_.Level; message = $msg }
    })
  }
  $r[$d.key] = $entry
}

$os = Cim Win32_OperatingSystem | Select-Object -First 1
$r.lastBoot = D $os.LastBootUpTime
Out-Result $r
