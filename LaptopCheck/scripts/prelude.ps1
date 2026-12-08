# LaptopCheck: common prelude. All module scripts are READ-ONLY:
# they query WMI/CIM, the registry and event logs and never change settings.
$ErrorActionPreference = 'SilentlyContinue'
$ProgressPreference = 'SilentlyContinue'
$WarningPreference = 'SilentlyContinue'
Remove-TypeData System.Array -ErrorAction SilentlyContinue

function S($v) {
  if ($null -eq $v) { return $null }
  $t = ([string]$v).Trim()
  if ($t -eq '') { return $null }
  return $t
}

function N($v) {
  if ($null -eq $v) { return $null }
  if ($v -is [string] -and $v.Trim() -eq '') { return $null }
  try { return [double]$v } catch { return $null }
}

function D($v) {
  if ($null -eq $v) { return $null }
  try { return ([datetime]$v).ToString("yyyy-MM-dd'T'HH:mm:ss") } catch { return $null }
}

function Cim($class, $ns = 'root\cimv2', $filter = $null) {
  try {
    if ($filter) { return @(Get-CimInstance -Namespace $ns -ClassName $class -Filter $filter -ErrorAction Stop) }
    return @(Get-CimInstance -Namespace $ns -ClassName $class -ErrorAction Stop)
  } catch { return @() }
}

function Dec($arr) {
  if ($null -eq $arr) { return $null }
  $chars = @($arr | Where-Object { $_ -ne 0 } | ForEach-Object { [char][int]$_ })
  return S (-join $chars)
}

function Test-Admin {
  try {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    return ([Security.Principal.WindowsPrincipal]$id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
  } catch { return $false }
}

# Writes UTF-8 bytes straight to stdout (works without an attached console).
$script:StdOut = [Console]::OpenStandardOutput()
$script:Utf8 = New-Object System.Text.UTF8Encoding $false
function Write-Line([string]$text) {
  $bytes = $script:Utf8.GetBytes($text + "`n")
  $script:StdOut.Write($bytes, 0, $bytes.Length)
  $script:StdOut.Flush()
}

function Out-Result($obj) {
  Write-Line (ConvertTo-Json -InputObject $obj -Depth 8 -Compress)
}
