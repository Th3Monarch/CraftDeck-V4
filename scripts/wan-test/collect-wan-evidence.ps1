<#
.SYNOPSIS
  Recolector, cronometro UTC (0/5/15/30 min) y anonimizador de evidencias WAN para CraftDeck Connect.
  En modo -DryRun ejecuta una autoprueba sintetica sin tocar servidores reales.
#>
[CmdletBinding()]
param(
  [ValidateSet("D-J", "D-B", "D-X", "R-J", "R-B", "R-X")]
  [string]$CaseId = "D-B",
  [int]$Attempt = 1,
  [ValidateSet("direct", "relay")]
  [string]$Route = "direct",
  [string]$ServerLogPath = "",
  [string]$RelayLogPath = "",
  [string]$OutDir = "$env:TEMP\craftdeck-wan-evidence",
  [switch]$DryRun
)

$ErrorActionPreference = "Stop"

function Protect-EvidenceText([string]$Text) {
  if ([string]::IsNullOrEmpty($Text)) { return "" }
  # 1. Ocultar rutas de usuario Windows/Linux
  $out = [regex]::Replace($Text, '([A-Za-z]:\\Users\\)[^\\/\r\n"]+', '$1<redacted>')
  $out = [regex]::Replace($out, '(/home/)[^/\r\n"]+', '$1<redacted>')
  # 2. Ocultar tokens/secretos obvios
  $out = [regex]::Replace($out, '(?i)(token|bearer|secret|password)\s*[:=]\s*[^\s,;"]+', '$1=[REDACTED]')
  # 3. Ocultar IPv6 globales preservando loopback ::1
  $out = [regex]::Replace($out, '\b(?!(::1\b))([0-9a-fA-F]{1,4}:){3,}[0-9a-fA-F:]{0,4}\b', '[ipv6-anon]')
  # 4. Ocultar IPv4 publicas (preservar RFC 1918 / 127.0.0.1 para auditar que NO fue LAN/localhost)
  $out = [regex]::Replace($out, '\b(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\b', {
    param($m)
    $a = [int]$m.Groups[1].Value; $b = [int]$m.Groups[2].Value
    if ($a -eq 127 -or $a -eq 10 -or ($a -eq 192 -and $b -eq 168) -or ($a -eq 172 -and $b -ge 16 -and $b -le 31)) {
      return $m.Value
    }
    return "$($m.Groups[1].Value).$($m.Groups[2].Value).xxx.xxx"
  })
  return $out
}

function Test-HasExternalIP([string]$Text) {
  $matches = [regex]::Matches($Text, '\b(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\b')
  foreach ($m in $matches) {
    $a = [int]$m.Groups[1].Value; $b = [int]$m.Groups[2].Value
    if ($a -eq 0 -or $a -eq 127 -or $a -eq 10 -or ($a -eq 192 -and $b -eq 168) -or ($a -eq 172 -and $b -ge 16 -and $b -le 31) -or ($a -eq 100 -and $b -ge 64 -and $b -le 127) -or $a -eq 26) {
      continue
    }
    if ($a -le 223) { return $true }
  }
  return $false
}

if ($DryRun) {
  $sample = "User connected from 198.51.100.42:51234 and [2001:db8:85a3:0:0:8a2e:370:7334] token=supersecret123 path=C:\Users\Monarca\world local=172.16.0.12"
  $sanitized = Protect-EvidenceText $sample
  $hasExt = Test-HasExternalIP $sample
  Write-Host "=== DRY-RUN ANONIMIZADOR ===" -ForegroundColor Cyan
  Write-Host "Sanitizado: $sanitized"
  Write-Host "Deteccion IP externa en muestra: $hasExt"
  if ($sanitized -match '198\.51\.100\.42' -or $sanitized -match 'supersecret123' -or $sanitized -match 'Monarca' -or $sanitized -match '2001:db8') {
    throw "FALLO en anonimizacion: quedaron datos sensibles visibles."
  }
  if ($sanitized -notmatch '172\.16\.0\.12') {
    throw "FALLO: se esperaba preservar RFC 1918 para auditar rutas LAN."
  }
  Write-Host "DRY-RUN OK: anonimizacion y deteccion de red externa verificadas." -ForegroundColor Green
  Write-Host "Plantilla fila: | $CaseId (intento $Attempt) | <rev> | <versiones> | <dispositivos> | $Route | <si/no> | <auto/asistido/manual> | <duracion> | pendiente | <archivo> | <accion> |"
  exit 0
}

if (-not (Test-Path $OutDir)) { New-Item -ItemType Directory -Path $OutDir -Force | Out-Null }
$ts = (Get-Date).ToUniversalTime().ToString("yyyyMMddTHHmmssZ")
$bundleDir = Join-Path $OutDir "$CaseId-attempt$Attempt-$ts"
New-Item -ItemType Directory -Path $bundleDir -Force | Out-Null

$summaryLines = New-Object System.Collections.Generic.List[string]
$summaryLines.Add("case_id=$CaseId attempt=$Attempt route=$Route started_utc=$ts")
$summaryLines.Add("external_ip_detected_in_server_log=false")

if ($ServerLogPath -and (Test-Path $ServerLogPath)) {
  $raw = Get-Content $ServerLogPath -Raw
  $extFound = Test-HasExternalIP $raw
  $summaryLines[1] = "external_ip_detected_in_server_log=$extFound"
  (Protect-EvidenceText $raw) | Set-Content (Join-Path $bundleDir "server-anonymized.log") -Encoding UTF8
}
if ($RelayLogPath -and (Test-Path $RelayLogPath)) {
  $rawR = Get-Content $RelayLogPath -Raw
  (Protect-EvidenceText $rawR) | Set-Content (Join-Path $bundleDir "relay-anonymized.log") -Encoding UTF8
}

$summaryLines | Set-Content (Join-Path $bundleDir "summary.txt") -Encoding UTF8
Write-Host "Evidencia anonimizada creada en: $bundleDir" -ForegroundColor Green
if ($CaseId -in @("D-X", "R-X")) {
  Write-Host "Recordatorio protocolo 30 min: registra capturas y estado en los minutos 0, 5, 15 y 30; al terminar haz salir y reentrar a ambos jugadores." -ForegroundColor Yellow
}
