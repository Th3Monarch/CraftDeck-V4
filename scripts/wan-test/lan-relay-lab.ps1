<#
.SYNOPSIS
  Orquestador de LABORATORIO LAN para probar CraftDeck Relay nativo (TLS 1.3) entre dos maquinas fisicas:
  - Esta PC Windows 11 actua como nodo Relay LAN (NO Internet, NO resuelve CGNAT).
  - La laptop Windows 10 aloja CraftDeck + Paper + Geyser + Floodgate + ViaVersion.
  Los resultados de este ensayo clasifican estrictamente como "laboratorio".
#>
[CmdletBinding()]
param(
  [string]$OutDir = "$env:TEMP\craftdeck-lan-relay-lab",
  [int]$ControlPort = 7000,
  [string]$AllowPorts = "25565,19132",
  [switch]$StartRelay
)

$ErrorActionPreference = "Stop"
$localRelay = Join-Path $PSScriptRoot "craftdeck-relay-windows-amd64.exe"
$repoRoot = Resolve-Path (Join-Path $PSScriptRoot "..\..") -ErrorAction SilentlyContinue
$relayBin = if (Test-Path $localRelay) {
  $localRelay
} elseif ($repoRoot) {
  Join-Path $repoRoot "build\bin\craftdeck-relay-windows-amd64.exe"
} else {
  $localRelay
}
if (-not (Test-Path $relayBin)) {
  throw "No se encontro $relayBin. Asegurate de tener craftdeck-relay-windows-amd64.exe en la misma carpeta o compilar cmd/craftdeck-relay."
}

$vpnRegex = 'tailscale|hamachi|radmin|zerotier|openvpn|wireguard|surfshark|bluetooth|hyper-v|vethernet|virtualbox|vmware|wsl|teredo|isatap|6to4|\btap\b|\btun\b|tunnel'
$physIPv4 = Get-NetIPAddress -AddressFamily IPv4 | Where-Object {
  $_.IPAddress -notmatch '^(127\.|169\.254\.)' -and $_.InterfaceAlias -notmatch $vpnRegex
} | Select-Object -First 1

if (-not $physIPv4) {
  throw "No se detecto ninguna IPv4 privada en adaptadores fisicos (Wi-Fi/Ethernet)."
}
$lanIP = $physIPv4.IPAddress
Write-Host "=== CRAFTDECK RELAY — LABORATORIO LAN (NO INTERNET) ===" -ForegroundColor Cyan
Write-Host "Interfaz fisica: $($physIPv4.InterfaceAlias) | IPv4 LAN del nodo: $lanIP" -ForegroundColor Green

$pubDir = Join-Path $OutDir "public-node"
$hostDir = Join-Path $OutDir "host-pc"
if (-not (Test-Path $pubDir)) {
  & $relayBin -init-lan-lab-ip $lanIP -init-lan-lab-out $OutDir -port $ControlPort -allow $AllowPorts
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} else {
  Write-Host "Reutilizando perfiles de laboratorio existentes en: $OutDir"
}

Write-Host "`n--- Pasos en la laptop Windows 10 (anfitrion Paper + Geyser) ---" -ForegroundColor Yellow
Write-Host "1. Copia SOLO estos 2 archivos desde $hostDir a una carpeta privada en la laptop:"
Write-Host "     - ca.crt"
Write-Host "     - session.token   (NUNCA copies session.token.dpapi: es exclusivo de esta PC)"
Write-Host "2. En CraftDeck (laptop) -> CraftDeck Connect -> Configuracion avanzada:"
Write-Host "     - Modo: CraftDeck Relay (deja ruta frpc VACIA para usar el cliente nativo Go)"
Write-Host "     - IPv4 del nodo Relay: $lanIP | Puerto control: $ControlPort"
Write-Host "     - Carpeta del perfil: carpeta que contiene host-pc\{ca.crt,session.token}"
Write-Host "3. Comparte un mundo temporal Paper + Geyser + Floodgate + ViaVersion."
Write-Host "4. Conecta tus clientes oficiales Java y Bedrock a: $lanIP (puertos 25565 y 19132)."
Write-Host "   IMPORTANTE: esto verifica el relay nativo en LABORATORIO LAN, NO por Internet."

# Comprobar firewall Windows en solo lectura
Write-Host "`n--- Reglas recomendadas en Firewall Windows (solo si hace falta) ---" -ForegroundColor Cyan
Write-Host "  New-NetFirewallRule -DisplayName 'CraftDeck-LANRelay-TCP' -Direction Inbound -Protocol TCP -LocalPort $ControlPort,25565,19132 -Action Allow -Profile Private"
Write-Host "  New-NetFirewallRule -DisplayName 'CraftDeck-LANRelay-UDP' -Direction Inbound -Protocol UDP -LocalPort 19132 -Action Allow -Profile Private"
Write-Host "Para limpiarlas al terminar:"
Write-Host "  Get-NetFirewallRule -DisplayName 'CraftDeck-LANRelay-*' | Remove-NetFirewallRule"

if (-not $StartRelay) {
  Write-Host "`nPerfiles listos. Para arrancar el nodo Relay LAN ejecuta:" -ForegroundColor Green
  Write-Host "  .\scripts\wan-test\lan-relay-lab.ps1 -OutDir `"$OutDir`" -StartRelay"
  exit 0
}

Write-Host "`nIniciando craftdeck-relay en $lanIP (Ctrl+C para detener y ver resumen de contadores)..." -ForegroundColor Green
$logFile = Join-Path $OutDir "lan-relay-stats.log"
& $relayBin -dir $pubDir -bind $lanIP -port $ControlPort -allow $AllowPorts -stats-interval 15s | Tee-Object -FilePath $logFile -Append
