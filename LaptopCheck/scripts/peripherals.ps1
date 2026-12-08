# Module: peripherals - device presence and driver state (read-only).
$r = [ordered]@{}
$all = @(Get-PnpDevice -PresentOnly -ErrorAction SilentlyContinue)

function Pick($devices) {
  return @($devices | ForEach-Object {
    [ordered]@{ name = S $_.FriendlyName; cls = S $_.Class; status = S $_.Status; code = N $_.ConfigManagerErrorCode }
  })
}

$r.camera = Pick ($all | Where-Object { $_.Class -eq 'Camera' -or ($_.Class -eq 'Image' -and $_.FriendlyName -match 'cam|video|IR') })
$r.audioEndpoints = Pick ($all | Where-Object { $_.Class -eq 'AudioEndpoint' })
$r.audioDevices = Pick ($all | Where-Object { $_.Class -eq 'MEDIA' })
$r.keyboards = Pick ($all | Where-Object { $_.Class -eq 'Keyboard' })
$r.pointing = Pick ($all | Where-Object { $_.Class -eq 'Mouse' -or ($_.Class -eq 'HIDClass' -and $_.FriendlyName -match 'touch ?pad|precision|I2C HID') })
$r.biometric = Pick ($all | Where-Object { $_.Class -eq 'Biometric' })
$r.bluetooth = Pick ($all | Where-Object { $_.Class -eq 'Bluetooth' -and $_.InstanceId -match '^(USB|PCI|BTH\\MS_BTHBRB|ACPI)' })
$r.bluetoothAll = @($all | Where-Object { $_.Class -eq 'Bluetooth' }).Count
$r.usbControllers = Pick ($all | Where-Object { $_.Class -eq 'USB' -and $_.FriendlyName -match 'Controller|Host|USB4|xHCI|Thunderbolt' })
$r.cardReaders = Pick ($all | Where-Object { $_.Class -eq 'SDHost' -or $_.FriendlyName -match 'Card Reader|SD Host' })

# Devices with driver problems (code 22 = disabled, 28 = no driver, 10 = cannot start, 43 = reported a problem).
$r.problemDevices = Pick ($all | Where-Object { $null -ne $_.ConfigManagerErrorCode -and [int]$_.ConfigManagerErrorCode -ne 0 })

# Wi-Fi: adapters and visible networks (nothing is connected or changed).
$r.wifiAdapters = @(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object {
  $_.PhysicalMediaType -eq 'Native 802.11' -or $_.InterfaceDescription -match 'Wi-?Fi|Wireless|WLAN|802\.11'
} | ForEach-Object { [ordered]@{ name = S $_.Name; description = S $_.InterfaceDescription; status = S $_.Status; linkSpeed = S $_.LinkSpeed } })
$nets = (& "$env:SystemRoot\System32\netsh.exe" wlan show networks mode=bssid 2>$null | Out-String)
$ssids = @([regex]::Matches($nets, '(?m)^\s*SSID\s+\d+\s*:\s*(.*)$') | ForEach-Object { $_.Groups[1].Value.Trim() })
$r.wifiNetworkCount = $ssids.Count
$r.wifiNetworks = @($ssids | Select-Object -First 30)
if ($ssids.Count -eq 0) {
  $t = S $nets
  if ($t -and $t.Length -gt 600) { $t = $t.Substring(0, 600) }
  $r.wifiMessage = $t
}

$bt = Get-Service -Name bthserv -ErrorAction SilentlyContinue
if ($bt) { $r.bluetoothService = S $bt.Status }

Out-Result $r
