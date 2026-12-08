# Module: network adapters - Ethernet / Wi-Fi link state and signal (read-only, nothing is connected).
$r = [ordered]@{}
$r.adapters = @(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | ForEach-Object {
  $kind = 'other'
  if ($_.PhysicalMediaType -eq 'Native 802.11' -or $_.InterfaceDescription -match 'Wi-?Fi|Wireless|WLAN|802\.11') { $kind = 'wifi' }
  elseif ($_.PhysicalMediaType -eq '802.3' -or $_.InterfaceDescription -match 'Ethernet|GbE|Gigabit|Realtek PCIe|2\.5G|LAN') { $kind = 'ethernet' }
  elseif ($_.InterfaceDescription -match 'Bluetooth') { $kind = 'bluetooth' }
  [ordered]@{
    name = S $_.Name; description = S $_.InterfaceDescription; kind = $kind
    status = S $_.Status; linkSpeed = S $_.LinkSpeed; mac = S $_.MacAddress
    mediaConnected = S $_.MediaConnectionState; usb = [bool]($_.PnPDeviceID -match '^USB')
  }
})
# Current Wi-Fi connection: netsh output is localized, so only language-neutral values are parsed.
$wl = (& "$env:SystemRoot\System32\netsh.exe" wlan show interfaces 2>$null | Out-String)
if ($wl) {
  $w = [ordered]@{}
  $m = [regex]::Match($wl, '(?m):\s*(\d{1,3})\s*%\s*$')
  if ($m.Success) { $w.signalPct = [int]$m.Groups[1].Value }
  $m = [regex]::Match($wl, '802\.11\s*[a-z]{1,2}')
  if ($m.Success) { $w.radio = $m.Value -replace '\s', '' }
  $rates = @([regex]::Matches($wl, '(?m)\(Mbps\)\s*:\s*([\d\.,]+)') | ForEach-Object { N ($_.Groups[1].Value -replace ',', '.') })
  if ($rates.Count -ge 1) { $w.rxMbps = $rates[0] }
  if ($rates.Count -ge 2) { $w.txMbps = $rates[1] }
  $w.connected = ($null -ne $w.signalPct)
  $r.wifi = $w
}
Out-Result $r
