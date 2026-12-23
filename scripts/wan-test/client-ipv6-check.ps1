<#
.SYNOPSIS
  Comprobacion de cliente IPv6 externo desde la PC Windows 11 conectada al HOTSPOT MOVIL del celular.
  Verifica que NO seguimos en la LAN del hogar (172.16.0.1), que el hotspot entrega IPv6 global,
  que la ruta no sale por VPNs y prueba alcance real hacia [TargetIPv6] en TCP/UDP.
#>
[CmdletBinding()]
param(
  [Parameter(Mandatory = $true)]
  [string]$TargetIPv6,
  [int]$JavaPort = 25565,
  [int]$BedrockPort = 19132,
  [int]$TimeoutMs = 3500,
  [string]$HomeGateway = "172.16.0.1",
  [string]$OutLog = ""
)

$ErrorActionPreference = "SilentlyContinue"
$vpnRegex = 'tailscale|hamachi|radmin|zerotier|openvpn|wireguard|surfshark|bluetooth|hyper-v|vethernet|virtualbox|vmware|wsl|teredo|isatap|6to4|\btap\b|\btun\b|tunnel'

function Protect-IPv6([string]$addr) {
  if ([string]::IsNullOrWhiteSpace($addr)) { return "" }
  $clean = $addr.Split('%')[0].Trim('[', ']')
  $parts = $clean.Split(':')
  if ($parts.Length -ge 2) { return "$($parts[0]):$($parts[1]):xxxx::xxxx" }
  return "[ipv6-anon]"
}

function Write-Both([string]$text, [string]$color = "White") {
  Write-Host $text -ForegroundColor $color
  if (-not [string]::IsNullOrWhiteSpace($OutLog)) {
    $dir = Split-Path -Parent $OutLog
    if ($dir -and -not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
    $ts = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    Add-Content -Path $OutLog -Value "$ts $text" -Encoding UTF8
  }
}

$targetClean = $TargetIPv6.Trim().Trim('[', ']')
$targetIP = $null
try {
  $targetIP = [Net.IPAddress]::Parse($targetClean)
  if ($targetIP.AddressFamily -ne [Net.Sockets.AddressFamily]::InterNetworkV6) {
    throw "No es IPv6"
  }
} catch {
  Write-Host "ERROR: -TargetIPv6 '$TargetIPv6' no es una direccion IPv6 valida." -ForegroundColor Red
  exit 2
}
$targetMasked = Protect-IPv6 $targetClean

Write-Both "=== CRAFTDECK CONNECT — CLIENTE EXTERNO IPv6 ===" "Cyan"
Write-Both "Destino (anonimizado): [$targetMasked] | Java=$JavaPort/TCP | Bedrock=$BedrockPort/TCP+UDP"

# 1. Comprobar que NO seguimos conectados al router del hogar
$gwRoute = Get-NetRoute -DestinationPrefix '0.0.0.0/0' | Sort-Object RouteMetric, InterfaceMetric | Select-Object -First 1
$gw = if ($gwRoute) { $gwRoute.NextHop } else { "" }
if ($gw -eq $HomeGateway) {
  Write-Both "ABORTADO: Esta PC sigue conectada al router del hogar ($HomeGateway). Conectala primero al hotspot movil de tu celular." "Red"
  exit 3
}
Write-Both "Gateway IPv4 actual distinto al hogar: $(if ($gw) { $gw } else { 'sin-IPv4' }) (interfaz: $($gwRoute.InterfaceAlias))"

# 2. Comprobar que el hotspot movil entrega IPv6 global
$myV6 = @(Get-NetIPAddress -AddressFamily IPv6 | Where-Object {
  $_.IPAddress -notmatch '^(::1|fe80:|fc|fd|ff)' -and
  $_.PrefixOrigin -ne 'WellKnown' -and
  $_.InterfaceAlias -notmatch $vpnRegex
})
if ($myV6.Count -eq 0) {
  Write-Both "VEREDICTO: MOBILE_NO_IPV6 — El hotspot movil no asigno direccion IPv6 global a esta PC; no se puede probar Direct IPv6 desde esta linea." "Yellow"
  exit 4
}
Write-Both "IPv6 global de cliente presente en: $($myV6[0].InterfaceAlias) ($(Protect-IPv6 $myV6[0].IPAddress))"

# 3. Verificar que la ruta hacia destino NO salga por Hamachi/Radmin/Tailscale
$routeCheck = Find-NetRoute -RemoteIPAddress $targetClean -ErrorAction SilentlyContinue | Select-Object -First 1
if ($routeCheck -and $routeCheck.InterfaceAlias -match $vpnRegex) {
  Write-Both "ABORTADO: La ruta hacia el destino pasa por una VPN/adaptador virtual ($($routeCheck.InterfaceAlias)). Desactivala para la prueba." "Red"
  exit 3
}
if ($routeCheck) {
  Write-Both "Interfaz de salida hacia destino: $($routeCheck.InterfaceAlias) (OK, fisica)"
}

# 4. Probar TCP Java, TCP Bedrock y UDP Bedrock en IPv6
function Test-TCP6([int]$port, [string]$label) {
  $cli = New-Object Net.Sockets.TcpClient ([Net.Sockets.AddressFamily]::InterNetworkV6)
  try {
    $ar = $cli.BeginConnect($targetIP, $port, $null, $null)
    $ok = $ar.AsyncWaitHandle.WaitOne($TimeoutMs, $false)
    if (-not $ok) {
      Write-Both "  $label ($port/TCP): TIMEOUT (${TimeoutMs}ms)" "Yellow"
      return $false
    }
    $cli.EndConnect($ar)
    $stream = $cli.GetStream()
    $stream.ReadTimeout = 1500
    $buf = New-Object byte[] 64
    $read = 0
    try { $read = $stream.Read($buf, 0, $buf.Length) } catch {}
    $banner = if ($read -gt 0) { [Text.Encoding]::ASCII.GetString($buf, 0, $read).Trim() } else { "connected" }
    Write-Both "  $label ($port/TCP): OK ($banner)" "Green"
    return $true
  } catch {
    Write-Both "  $label ($port/TCP): FALLO ($($_.Exception.Message))" "Red"
    return $false
  } finally {
    $cli.Close()
  }
}

function Test-UDP6([int]$port, [string]$label) {
  $udp = New-Object Net.Sockets.UdpClient ([Net.Sockets.AddressFamily]::InterNetworkV6)
  try {
    $udp.Client.ReceiveTimeout = $TimeoutMs
    $ep = New-Object Net.IPEndPoint ($targetIP, $port)
    $pkt = [Text.Encoding]::ASCII.GetBytes("CD-IPV6-PING")
    [void]$udp.Send($pkt, $pkt.Length, $ep)
    $from = New-Object Net.IPEndPoint ([Net.IPAddress]::IPv6Any, 0)
    $resp = $udp.Receive([ref]$from)
    $txt = [Text.Encoding]::ASCII.GetString($resp).Trim()
    Write-Both "  $label ($port/UDP): OK ($txt)" "Green"
    return $true
  } catch {
    Write-Both "  $label ($port/UDP): TIMEOUT/BLOQUEADO" "Yellow"
    return $false
  } finally {
    $udp.Close()
  }
}

$jOK = Test-TCP6 $JavaPort "Java"
$btOK = Test-TCP6 $BedrockPort "Bedrock-Signal"
$buOK = Test-UDP6 $BedrockPort "Bedrock-Game"

if ($jOK -and $btOK -and $buOK) {
  Write-Both "VEREDICTO: IPV6_REACHABLE_READY_FOR_GAME — Los 3 canales entraron por IPv6 desde fuera. Ahora abre CraftDeck en la laptop con Paper+Geyser+Floodgate+ViaVersion y juega con Minecraft Bedrock Windows y Java (esta sonda NO aprueba D-J/D-B/D-X)." "Green"
  exit 0
} elseif ($jOK -or $btOK -or $buOK) {
  Write-Both "VEREDICTO: IPV6_PARTIAL — Solo algunos canales respondieron (JavaTCP=$jOK, BedTCP=$btOK, BedUDP=$buOK). Revisa firewall Windows de la laptop o filtros del operador." "Yellow"
  exit 5
} else {
  Write-Both "VEREDICTO: IPV6_BLOCKED_OR_TIMEOUT — Ningun canal entro por IPv6. El firewall IPv6 del router/operadora probablemente bloquea trafico entrante; pasa a CraftDeck Relay nativo." "Red"
  exit 6
}
