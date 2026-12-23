<#
.SYNOPSIS
  Diagnostico y sonda opcional IPv6 para ejecutar en la laptop Windows 10 (anfitrion en el Wi-Fi de casa).
  NO desactiva el firewall, NO modifica el router y NO expone RCON.
  Muestra la IPv6 global completa SOLO en esta consola local para copiarla al cliente; en -OutLog siempre anonimiza.
#>
[CmdletBinding()]
param(
  [int]$JavaPort = 25565,
  [int]$BedrockPort = 19132,
  [int]$DurationSeconds = 180,
  [switch]$QuickPortProbe,
  [string]$OutLog = ""
)

$ErrorActionPreference = "SilentlyContinue"
$vpnRegex = 'tailscale|hamachi|radmin|zerotier|openvpn|wireguard|surfshark|bluetooth|hyper-v|vethernet|virtualbox|vmware|wsl|teredo|isatap|6to4|\btap\b|\btun\b|tunnel'

function Protect-IPv6([string]$addr) {
  if ([string]::IsNullOrWhiteSpace($addr)) { return "" }
  $clean = $addr.Split('%')[0]
  if ($clean -eq '::1') { return '::1' }
  $parts = $clean.Split(':')
  if ($parts.Length -ge 2) {
    return "$($parts[0]):$($parts[1]):xxxx::xxxx"
  }
  return "[ipv6-anon]"
}

function Get-IPv6Prefix64([string]$addr) {
  if ([string]::IsNullOrWhiteSpace($addr)) { return "" }
  try {
    $ip = [Net.IPAddress]::Parse($addr.Split('%')[0])
    $b = $ip.GetAddressBytes()
    if ($b.Length -ne 16) { return "" }
    return (0..7 | ForEach-Object { $b[$_].ToString("x2") }) -join ""
  } catch { return "" }
}

function Write-LogLine([string]$msg, [string]$fileMsg = "") {
  Write-Host $msg
  if (-not [string]::IsNullOrWhiteSpace($OutLog)) {
    $line = "$(Get-Date -Format 'yyyy-MM-ddTHH:mm:ssZ' -AsUTC) " + $(if ($fileMsg) { $fileMsg } else { $msg })
    $dir = Split-Path -Parent $OutLog
    if ($dir -and -not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
    Add-Content -Path $OutLog -Value $line -Encoding UTF8
  }
}

$globalAddrs = @(Get-NetIPAddress -AddressFamily IPv6 | Where-Object {
  $_.IPAddress -notmatch '^(::1|fe80:|fc|fd|ff)' -and
  $_.PrefixOrigin -ne 'WellKnown' -and
  $_.InterfaceAlias -notmatch $vpnRegex
} | Sort-Object @{ Expression = { if ($_.SuffixOrigin -eq 'Random') { 1 } else { 0 } } })

Write-Host "=== CRAFTDECK CONNECT — LAPTOP ANFITRION IPv6 ===" -ForegroundColor Cyan
if ($globalAddrs.Count -eq 0) {
  Write-Host "ERROR: No se detecto ninguna direccion IPv6 global en interfaces fisicas (VPNs excluidas)." -ForegroundColor Red
  Write-LogLine "IPV6_GLOBAL=NONE" "IPV6_GLOBAL=NONE"
  exit 2
}

$primary = $globalAddrs[0]
$hostIPv6 = $primary.IPAddress.Split('%')[0]
$hostPrefix = Get-IPv6Prefix64 $hostIPv6
$hostMasked = Protect-IPv6 $hostIPv6

Write-Host "Interfaz fisica: $($primary.InterfaceAlias)"
Write-Host "IPv6 global (SOLO pantalla local, no publicar completa): $hostIPv6" -ForegroundColor Green
Write-Host "Etiqueta anonimizada para logs: $hostMasked"
if ($OutLog) {
  $ts = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
  $dir = Split-Path -Parent $OutLog
  if ($dir -and -not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  Add-Content -Path $OutLog -Value "$ts HOST_IPV6_DETECTED iface=$($primary.InterfaceAlias) addr=$hostMasked" -Encoding UTF8
}

# Verificar reglas existentes del Firewall de Windows (SOLO LECTURA)
Write-Host "`n--- Estado de Firewall de Windows (solo lectura) ---" -ForegroundColor Cyan
$allRules = Get-NetFirewallRule -Direction Inbound -Enabled True -Action Allow -ErrorAction SilentlyContinue
$needed = @(
  @{ Port = $JavaPort; Proto = "TCP"; Label = "Java" },
  @{ Port = $BedrockPort; Proto = "TCP"; Label = "Bedrock-Signal" },
  @{ Port = $BedrockPort; Proto = "UDP"; Label = "Bedrock-Game" }
)
$missingRules = @()
foreach ($item in $needed) {
  $found = $false
  foreach ($r in $allRules) {
    $pf = $r | Get-NetFirewallPortFilter -ErrorAction SilentlyContinue
    if ($pf -and $pf.Protocol -eq $item.Proto) {
      $lp = "$($pf.LocalPort)"
      if ($lp -eq "$($item.Port)" -or $lp -eq "Any") { $found = $true; break }
    }
  }
  $statusTxt = if ($found) { "PERMITIDO" } else { "SIN REGLA EXPLICITA" }
  Write-Host ("  {0} {1}/{2}: {3}" -f $item.Label, $item.Port, $item.Proto, $statusTxt)
  if (-not $found) { $missingRules += $item }
}

if ($missingRules.Count -gt 0) {
  Write-Host "`nSi autorizas abrir temporalmente solo estos puertos en el Firewall de Windows (Admin):" -ForegroundColor Yellow
  foreach ($m in $missingRules) {
    $rName = "CraftDeck-IPv6Test-$($m.Proto)-$($m.Port)"
    Write-Host "  New-NetFirewallRule -DisplayName '$rName' -Direction Inbound -Protocol $($m.Proto) -LocalPort $($m.Port) -Action Allow -Profile Private,Public"
  }
  Write-Host "Para limpiarlas al terminar:"
  Write-Host "  Get-NetFirewallRule -DisplayName 'CraftDeck-IPv6Test-*' | Remove-NetFirewallRule"
}

if (-not $QuickPortProbe) {
  Write-Host "`nModo solo diagnostico finalizado. Proximo paso:" -ForegroundColor Yellow
  Write-Host "  1. Sonda rapida IPv6: .\laptop-host-ipv6-probe.ps1 -QuickPortProbe"
  Write-Host "  2. O abrir CraftDeck.exe en esta laptop (Paper + Geyser + Floodgate + ViaVersion, modo Direct, preferIpv4Only=false)."
  exit 0
}

Write-Host "`n--- Sonda IPv6 TCP+UDP activa por ${DurationSeconds}s (Ctrl+C para detener) ---" -ForegroundColor Cyan
Write-Host "Escuchando en [::]:$JavaPort/TCP, [::]:$BedrockPort/TCP y [::]:$BedrockPort/UDP..."
Write-Host "En tu PC Win11 (conectada al hotspot movil) ejecuta:"
Write-Host "  .\scripts\wan-test\client-ipv6-check.ps1 -TargetIPv6 `"$hostIPv6`" -JavaPort $JavaPort -BedrockPort $BedrockPort" -ForegroundColor Yellow

$tcpJava = $null; $tcpBed = $null; $udpBed = $null
$hits = @{ JavaTCP = 0; BedrockTCP = 0; BedrockUDP = 0; ExternalOrigin = 0 }

try {
  $tcpJava = New-Object Net.Sockets.TcpListener ([Net.IPAddress]::IPv6Any, $JavaPort)
  $tcpJava.Server.DualMode = $true
  $tcpJava.Start()

  $tcpBed = New-Object Net.Sockets.TcpListener ([Net.IPAddress]::IPv6Any, $BedrockPort)
  $tcpBed.Server.DualMode = $true
  $tcpBed.Start()

  $udpBed = New-Object Net.Sockets.UdpClient ([Net.Sockets.AddressFamily]::InterNetworkV6)
  $udpBed.Client.DualMode = $true
  $udpBed.Client.Bind((New-Object Net.IPEndPoint ([Net.IPAddress]::IPv6Any, $BedrockPort)))

  $deadline = (Get-Date).AddSeconds($DurationSeconds)
  $remoteEp = New-Object Net.IPEndPoint ([Net.IPAddress]::IPv6Any, 0)

  while ((Get-Date) -lt $deadline) {
    # Java TCP
    if ($tcpJava.Pending()) {
      $c = $tcpJava.AcceptTcpClient()
      $rIP = $c.Client.RemoteEndPoint.Address.ToString()
      $rClean = $rIP.Replace('::ffff:', '')
      $isExt = ($rIP -notmatch '^(::1|fe80:|fc|fd)') -and ((Get-IPv6Prefix64 $rClean) -ne $hostPrefix)
      $hits.JavaTCP++
      if ($isExt) { $hits.ExternalOrigin++ }
      $msg = "HIT JavaTCP desde $(Protect-IPv6 $rClean) | externo=$isExt"
      Write-Host $msg -ForegroundColor Green
      if ($OutLog) { Add-Content -Path $OutLog -Value "$((Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')) $msg" -Encoding UTF8 }
      $resp = [Text.Encoding]::ASCII.GetBytes("CD-IPV6-JAVA-TCP-OK`n")
      $c.GetStream().Write($resp, 0, $resp.Length)
      $c.Close()
    }
    # Bedrock TCP
    if ($tcpBed.Pending()) {
      $c = $tcpBed.AcceptTcpClient()
      $rIP = $c.Client.RemoteEndPoint.Address.ToString()
      $rClean = $rIP.Replace('::ffff:', '')
      $isExt = ($rIP -notmatch '^(::1|fe80:|fc|fd)') -and ((Get-IPv6Prefix64 $rClean) -ne $hostPrefix)
      $hits.BedrockTCP++
      if ($isExt) { $hits.ExternalOrigin++ }
      $msg = "HIT BedrockTCP desde $(Protect-IPv6 $rClean) | externo=$isExt"
      Write-Host $msg -ForegroundColor Green
      if ($OutLog) { Add-Content -Path $OutLog -Value "$((Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')) $msg" -Encoding UTF8 }
      $resp = [Text.Encoding]::ASCII.GetBytes("CD-IPV6-BEDROCK-TCP-OK`n")
      $c.GetStream().Write($resp, 0, $resp.Length)
      $c.Close()
    }
    # Bedrock UDP
    if ($udpBed.Available -gt 0) {
      $data = $udpBed.Receive([ref]$remoteEp)
      $rIP = $remoteEp.Address.ToString()
      $rClean = $rIP.Replace('::ffff:', '')
      $isExt = ($rIP -notmatch '^(::1|fe80:|fc|fd)') -and ((Get-IPv6Prefix64 $rClean) -ne $hostPrefix)
      $hits.BedrockUDP++
      if ($isExt) { $hits.ExternalOrigin++ }
      $msg = "HIT BedrockUDP ($($data.Length) B) desde $(Protect-IPv6 $rClean) | externo=$isExt"
      Write-Host $msg -ForegroundColor Green
      if ($OutLog) { Add-Content -Path $OutLog -Value "$((Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')) $msg" -Encoding UTF8 }
      $resp = [Text.Encoding]::ASCII.GetBytes("CD-IPV6-BEDROCK-UDP-OK")
      [void]$udpBed.Send($resp, $resp.Length, $remoteEp)
    }
    Start-Sleep -Milliseconds 100
  }
} catch {
  Write-Host "ERROR abriendo sockets de prueba: $($_.Exception.Message)" -ForegroundColor Red
  exit 3
} finally {
  if ($tcpJava) { $tcpJava.Stop() }
  if ($tcpBed) { $tcpBed.Stop() }
  if ($udpBed) { $udpBed.Close() }
}

Write-Host "`n--- Resumen de sonda IPv6 ---" -ForegroundColor Cyan
Write-Host ("JavaTCP={0} | BedrockTCP={1} | BedrockUDP={2} | Paquetes de prefijo externo={3}" -f $hits.JavaTCP, $hits.BedrockTCP, $hits.BedrockUDP, $hits.ExternalOrigin)
if ($hits.ExternalOrigin -gt 0) {
  Write-Host "NOTA: Esta sonda confirma que el router deja pasar trafico IPv6 entrante; NO sustituye las partidas reales D-J/D-B/D-X." -ForegroundColor Green
} else {
  Write-Host "No se recibieron paquetes externos durante la ventana de ${DurationSeconds}s." -ForegroundColor Yellow
}
