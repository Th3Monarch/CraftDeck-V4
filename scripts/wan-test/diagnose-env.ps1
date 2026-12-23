<#
.SYNOPSIS
  Diagnostico 100% de solo lectura del equipo anfitrion para pruebas WAN de CraftDeck Connect (1 operador, coste 0).
  NO modifica adaptadores, firewall, reglas UPnP, registros ni procesos existentes.
.PARAMETER OutJson
  Ruta opcional donde guardar un resumen JSON anonimizado (sin IPs publicas completas ni secretos).
#>
[CmdletBinding()]
param(
  [string]$OutJson = ""
)

$ErrorActionPreference = "SilentlyContinue"

function Protect-IP([string]$ip) {
  if ([string]::IsNullOrWhiteSpace($ip)) { return "" }
  if ($ip -match '^(\d{1,3})\.(\d{1,3})\.\d{1,3}\.\d{1,3}$') {
    $a = [int]$Matches[1]; $b = [int]$Matches[2]
    if ($a -eq 10 -or $a -eq 127 -or ($a -eq 192 -and $b -eq 168) -or ($a -eq 172 -and $b -ge 16 -and $b -le 31)) {
      return $ip
    }
    return "$($Matches[1]).$($Matches[2]).xxx.xxx"
  }
  if ($ip -match ':') { return "[ipv6-anon]" }
  return $ip
}

$os = Get-CimInstance Win32_OperatingSystem
$cs = Get-CimInstance Win32_ComputerSystem
$cpu = Get-CimInstance Win32_Processor | Select-Object -First 1
$ramTotalGB = [Math]::Round($cs.TotalPhysicalMemory / 1GB, 1)
$ramFreeGB = [Math]::Round($os.FreePhysicalMemory / 1MB, 1)
$isHomeEdition = $os.Caption -match '\bHome\b'

# Hipervisores
$hyperV = [bool](Get-Command Get-VM -ErrorAction SilentlyContinue)
$vboxPath = @('VBoxManage', 'C:\Program Files\Oracle\VirtualBox\VBoxManage.exe') | Where-Object { (Get-Command $_ -ErrorAction SilentlyContinue) -or (Test-Path $_) } | Select-Object -First 1
$vmware = [bool](Get-Command vmrun -ErrorAction SilentlyContinue)
$qemu = [bool](Get-Command qemu-system-x86_64 -ErrorAction SilentlyContinue)

# Adaptadores fisicos vs virtuales/VPN
$vpnRegex = 'tailscale|hamachi|radmin|zerotier|openvpn|wireguard|surfshark|bluetooth|hyper-v|vethernet|virtualbox|vmware|wsl|teredo|isatap|6to4|\btap\b|\btun\b|tunnel'
$adapters = Get-NetAdapter | ForEach-Object {
  $isVpn = ($_.Virtual -eq $true) -or ($_.Name -match $vpnRegex) -or ($_.InterfaceDescription -match $vpnRegex)
  [pscustomobject]@{
    Name        = $_.Name
    Description = $_.InterfaceDescription
    Status      = $_.Status
    LinkSpeed   = $_.LinkSpeed
    Category    = if ($isVpn) { "virtual_or_vpn_exclude" } else { "physical" }
  }
}
$physUp = @($adapters | Where-Object { $_.Category -eq "physical" -and $_.Status -eq "Up" })
$physAll = @($adapters | Where-Object { $_.Category -eq "physical" })
$vpnUp = @($adapters | Where-Object { $_.Category -eq "virtual_or_vpn_exclude" -and $_.Status -eq "Up" })

# Gateway IPv4 e IPv6 global (anonimizando prefijo)
$gw = Get-NetRoute -DestinationPrefix '0.0.0.0/0' | Sort-Object RouteMetric, InterfaceMetric | Select-Object -First 1 -ExpandProperty NextHop
$globalV6 = @(Get-NetIPAddress -AddressFamily IPv6 | Where-Object {
  $_.IPAddress -notmatch '^(::1|fe80:|fc|fd|ff)' -and $_.PrefixOrigin -ne 'WellKnown' -and $_.InterfaceAlias -notmatch $vpnRegex
})

# Sonda SSDP UPnP estrictamente de solo lectura (NO crea ni elimina reglas)
$upnpFound = $false
if ($gw -match '^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)') {
  try {
    $udp = New-Object System.Net.Sockets.UdpClient
    $udp.Client.ReceiveTimeout = 1500
    $payload = [Text.Encoding]::ASCII.GetBytes(
      "M-SEARCH * HTTP/1.1`r`nHOST: 239.255.255.250:1900`r`nMAN: `"ssdp:discover`"`r`nMX: 1`r`nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1`r`n`r`n"
    )
    $ep = New-Object System.Net.IPEndPoint ([Net.IPAddress]::Parse("239.255.255.250"), 1900)
    [void]$udp.Send($payload, $payload.Length, $ep)
    $remote = New-Object System.Net.IPEndPoint ([Net.IPAddress]::Any, 0)
    $deadline = (Get-Date).AddMilliseconds(1800)
    while ((Get-Date) -lt $deadline) {
      try {
        $resp = $udp.Receive([ref]$remote)
        if ($remote.Address.IPAddressToString -eq $gw) {
          $txt = [Text.Encoding]::ASCII.GetString($resp)
          if ($txt -match ' 200 ') { $upnpFound = $true; break }
        }
      } catch { break }
    }
    $udp.Close()
  } catch {}
}

# Observacion STUN RFC 8489 minima (socket UDP efimero saliente, anonimizada)
$stunMasked = ""
$stunRemapped = $false
try {
  $sUdp = New-Object System.Net.Sockets.UdpClient(0)
  $sUdp.Client.ReceiveTimeout = 1500
  $localPort = $sUdp.Client.LocalEndPoint.Port
  $req = New-Object byte[] 20
  $req[1] = 0x01; $req[4] = 0x21; $req[5] = 0x12; $req[6] = 0xA4; $req[7] = 0x42
  $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
  $tx = New-Object byte[] 12; $rng.GetBytes($tx); [Array]::Copy($tx, 0, $req, 8, 12)
  $sIP = [Net.Dns]::GetHostAddresses("stun.cloudflare.com") | Where-Object { $_.AddressFamily -eq 'InterNetwork' } | Select-Object -First 1
  if ($sIP) {
    $sep = New-Object Net.IPEndPoint ($sIP, 3478)
    [void]$sUdp.Send($req, $req.Length, $sep)
    $repEp = New-Object Net.IPEndPoint ([Net.IPAddress]::Any, 0)
    $resp = $sUdp.Receive([ref]$repEp)
    if ($resp.Length -ge 32 -and $resp[0] -eq 0x01 -and $resp[1] -eq 0x01) {
      $off = 20
      while ($off + 4 -le $resp.Length) {
        $at = ($resp[$off] -shl 8) -bor $resp[$off+1]
        $al = ($resp[$off+2] -shl 8) -bor $resp[$off+3]
        $off += 4
        if ($at -eq 0x0020 -and $al -ge 8 -and $resp[$off+1] -eq 0x01) {
          $xp = (($resp[$off+2] -shl 8) -bor $resp[$off+3]) -bxor 0x2112
          $o1 = $resp[$off+4] -bxor 0x21; $o2 = $resp[$off+5] -bxor 0x12
          $stunMasked = "$o1.$o2.xxx.xxx:$xp"
          if ($xp -ne $localPort) { $stunRemapped = $true }
          break
        }
        $off += (($al + 3) -band (-bnot 3))
      }
    }
  }
  $sUdp.Close()
} catch {}

# ADB y dispositivos fisicos (excluye emuladores)
$adbCandidates = @(
  (Get-Command adb -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source),
  "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe",
  'C:\platform-tools\adb.exe'
) | Where-Object { $_ -and (Test-Path $_) }
$adbPath = $adbCandidates | Select-Object -First 1
$adbPhysical = @()
$adbEmulators = @()
$androidDetails = $null
if ($adbPath) {
  $lines = & $adbPath devices -l 2>$null
  foreach ($ln in $lines) {
    if ($ln -match '^(\S+)\s+(device|offline|unauthorized)\b') {
      $serial = $Matches[1]; $state = $Matches[2]
      if ($serial -like 'emulator-*') {
        $adbEmulators += "$serial ($state)"
      } else {
        $adbPhysical += "$serial ($state)"
        if ($state -eq 'device' -and -not $androidDetails) {
          $wifiOn = (& $adbPath -s $serial shell settings get global wifi_on 2>$null).Trim()
          $mcPkg = (& $adbPath -s $serial shell pm list packages com.mojang.minecraftpe 2>$null) -match 'com\.mojang\.minecraftpe'
          $connDump = (& $adbPath -s $serial shell dumpsys connectivity 2>$null) | Select-String -Pattern 'CELLULAR|TRANSPORT_CELLULAR' | Select-Object -First 1
          $androidDetails = [pscustomobject]@{
            SerialMasked       = if ($serial.Length -gt 4) { "***" + $serial.Substring($serial.Length - 4) } else { "***" }
            WifiSetting        = $wifiOn
            HasCellularDump    = [bool]$connDump
            MinecraftInstalled = [bool]$mcPkg
          }
        }
      }
    }
  }
}

# Clientes oficiales y binarios CraftDeck
$bedrockPkg = Get-AppxPackage Microsoft.MinecraftUWP -ErrorAction SilentlyContinue | Select-Object -First 1
$launcherPkg = Get-AppxPackage Microsoft.4297127D64EC6 -ErrorAction SilentlyContinue | Select-Object -First 1
$repoRoot = Resolve-Path (Join-Path $PSScriptRoot "..\..") -ErrorAction SilentlyContinue
$binDir = if ($repoRoot -and (Test-Path (Join-Path $repoRoot "build\bin"))) {
  Join-Path $repoRoot "build\bin"
} else {
  $PSScriptRoot
}
$bins = Get-ChildItem $binDir -File -ErrorAction SilentlyContinue | Where-Object {
  $_.Name -match '^(CraftDeck\.exe|craftdeck-relay)'
} | Select-Object Name, Length

# Recomendacion de topologia sin coste adicional
$topologyNote = if ($isHomeEdition -and -not $vboxPath -and -not $vmware -and -not $qemu) {
  "Windows Home sin Hyper-V ni VirtualBox instalado (RAM libre: ${ramFreeGB} GB). Recomendado: ejecutar CraftDeck/servidor en una segunda PC/laptop propia (coste 0) o liberar RAM >= 6 GB e instalar VirtualBox gratuito."
} elseif ($ramFreeGB -lt 6.0) {
  "RAM libre baja (${ramFreeGB} GB). Cierra aplicaciones pesadas o usa una segunda PC/laptop propia para alojar el servidor."
} else {
  "Recursos suficientes para evaluar VM en puente o segunda PC/laptop propia."
}

$report = [pscustomobject]@{
  TimestampUTC      = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
  OS                = "$($os.Caption) (Build $($os.BuildNumber), $($os.OSArchitecture))"
  IsWindowsHome     = $isHomeEdition
  CPU               = "$($cpu.Name) ($($cpu.NumberOfCores) cores)"
  HypervisorPresent = [bool]$cs.HypervisorPresent
  RAMTotalGB        = $ramTotalGB
  RAMFreeGB         = $ramFreeGB
  Hypervisors       = [pscustomobject]@{ HyperV = $hyperV; VirtualBox = [bool]$vboxPath; VMware = $vmware; QEMU = $qemu }
  PhysicalAdapters  = $physAll
  PhysicalUpCount   = $physUp.Count
  ActiveVPNsExclude = @($vpnUp | Select-Object -ExpandProperty Name)
  DefaultGateway    = $gw
  UPnPIGDDetected   = $upnpFound
  HasGlobalIPv6     = ($globalV6.Count -gt 0)
  STUNOutboundObs   = if ($stunMasked) { "$stunMasked (ephemeral_outbound_only, remapped=$stunRemapped)" } else { "unreachable_or_timeout" }
  ADBPath           = if ($adbPath) { $adbPath } else { "NOT_FOUND" }
  ADBPhysical       = $adbPhysical
  ADBEmulators      = $adbEmulators
  AndroidDetail     = $androidDetails
  Clients           = [pscustomobject]@{
    BedrockWindows = if ($bedrockPkg) { $bedrockPkg.Version } else { "NOT_FOUND" }
    MCJavaLauncher = if ($launcherPkg) { $launcherPkg.Version } else { "NOT_FOUND" }
    DotMinecraft   = (Test-Path "$env:APPDATA\.minecraft")
  }
  CraftDeckBinaries = @($bins)
  TopologyVerdict   = $topologyNote
}

Write-Host "=== CRAFTDECK CONNECT — DIAGNOSTICO SOLO LECTURA ===" -ForegroundColor Cyan
Write-Host "UTC: $($report.TimestampUTC)"
Write-Host "SO: $($report.OS) | RAM: ${ramFreeGB} GB libres / ${ramTotalGB} GB totales"
Write-Host "CPU: $($report.CPU) | HypervisorPresent: $($report.HypervisorPresent)"
Write-Host "Hipervisores: Hyper-V=$hyperV | VirtualBox=$([bool]$vboxPath) | VMware=$vmware | QEMU=$qemu"
Write-Host "Adaptadores fisicos: $($physAll.Count) total ($($physUp.Count) activos) | VPNs activas a EXCLUIR: $(($report.ActiveVPNsExclude) -join ', ')"
Write-Host "Gateway IPv4: $(if ($gw) { $gw } else { 'NINGUNO' }) | UPnP IGD (solo lectura): $upnpFound | Prefijo IPv6 global: $($report.HasGlobalIPv6)"
Write-Host "STUN saliente (anonimizado): $($report.STUNOutboundObs)"
Write-Host "ADB: $($report.ADBPath) | Fisicos: $(if ($adbPhysical.Count) { $adbPhysical -join ', ' } else { 'NINGUNO' }) | Emuladores ignorados: $(if ($adbEmulators.Count) { $adbEmulators -join ', ' } else { 'ninguno' })"
if ($androidDetails) {
  Write-Host "Android fisico: wifi_on=$($androidDetails.WifiSetting) | CELLULAR=$($androidDetails.HasCellularDump) | Minecraft=$($androidDetails.MinecraftInstalled)"
}
Write-Host "Clientes Windows: Bedrock=$($report.Clients.BedrockWindows) | Launcher Java=$($report.Clients.MCJavaLauncher) | .minecraft=$($report.Clients.DotMinecraft)"
Write-Host "Binarios CraftDeck: $(($bins | ForEach-Object { "$($_.Name) ($($_.Length) B)" }) -join ', ')"
Write-Host "Veredicto topologia: $topologyNote" -ForegroundColor Yellow

if (-not [string]::IsNullOrWhiteSpace($OutJson)) {
  $outDir = Split-Path -Parent $OutJson
  if ($outDir -and -not (Test-Path $outDir)) { New-Item -ItemType Directory -Path $outDir -Force | Out-Null }
  $report | ConvertTo-Json -Depth 6 | Set-Content -Path $OutJson -Encoding UTF8
  Write-Host "Resumen anonimizado guardado en: $OutJson" -ForegroundColor Green
}
