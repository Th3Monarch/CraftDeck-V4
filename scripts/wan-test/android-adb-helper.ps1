<#
.SYNOPSIS
  Control autorizado por cable USB (ADB) para validar D-B, D-X, R-B y R-X desde Android con datos moviles.
  Rechaza ADB por red (tcpip) y tuneles adb forward/reverse para garantizar trafico externo real.
#>
[CmdletBinding()]
param(
  [ValidateSet("check", "verify-mobile", "capture", "launch-minecraft", "input-test")]
  [string]$Action = "check",
  [string]$Serial = "",
  [string]$OutDir = "$env:TEMP\craftdeck-wan-evidence",
  [string]$Message = "",
  [switch]$ConfirmGameInForeground
)

$ErrorActionPreference = "Stop"

# Bloqueo explicito: nunca permitir ADB TCP/IP ni redirecciones de trafico.
if ($Serial -match '^\d{1,3}(\.\d{1,3}){3}:\d+$') {
  throw "Rechazado: solo se admite ADB fisico por USB autorizado, nunca por TCP/IP."
}

$adb = @(
  (Get-Command adb -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source),
  "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe",
  'C:\platform-tools\adb.exe'
) | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1

if (-not $adb) {
  Write-Host "ERROR: No se encontro adb.exe (Android Platform-Tools)." -ForegroundColor Red
  exit 2
}

$rawDevices = & $adb devices -l 2>$null
$physDevices = @()
$emuDevices = @()
foreach ($ln in $rawDevices) {
  if ($ln -match '^(\S+)\s+(device|offline|unauthorized)\b') {
    $s = $Matches[1]; $st = $Matches[2]
    if ($s -like 'emulator-*') {
      $emuDevices += [pscustomobject]@{ Serial = $s; State = $st }
    } else {
      $physDevices += [pscustomobject]@{ Serial = $s; State = $st }
    }
  }
}

function Select-PhysicalDevice {
  if ($Serial) {
    $m = $physDevices | Where-Object { $_.Serial -eq $Serial -and $_.State -eq 'device' } | Select-Object -First 1
    if (-not $m) { throw "El dispositivo fisico '$Serial' no esta conectado o autorizado." }
    return $m.Serial
  }
  $ready = $physDevices | Where-Object { $_.State -eq 'device' } | Select-Object -First 1
  if (-not $ready) {
    throw "No hay ningun telefono Android fisico en estado 'device' (emuladores ignorados: $($emuDevices.Count)). Conecta el telefono por USB y acepta la depuracion."
  }
  return $ready.Serial
}

if ($Action -eq "check") {
  Write-Host "ADB: $adb" -ForegroundColor Cyan
  Write-Host "Fisicos detectados: $($physDevices.Count)"
  foreach ($d in $physDevices) {
    $mask = if ($d.Serial.Length -gt 4) { "***" + $d.Serial.Substring($d.Serial.Length - 4) } else { "***" }
    Write-Host "  - $mask : $($d.State)"
  }
  Write-Host "Emuladores ignorados: $($emuDevices.Count)"
  foreach ($e in $emuDevices) { Write-Host "  - $($e.Serial) : $($e.State) (ignorado)" }
  if (-not ($physDevices | Where-Object { $_.State -eq 'device' })) {
    Write-Host "Estado: PENDIENTE de conectar telefono Android fisico por USB y autorizar depuracion." -ForegroundColor Yellow
  }
  Write-Host "Recordatorio: revoca la depuracion USB en Android al terminar las pruebas."
  exit 0
}

$target = Select-PhysicalDevice
$targetMask = if ($target.Length -gt 4) { "***" + $target.Substring($target.Length - 4) } else { "***" }

switch ($Action) {
  "verify-mobile" {
    $wifiOn = (& $adb -s $target shell settings get global wifi_on 2>$null).Trim()
    $netDump = (& $adb -s $target shell dumpsys connectivity 2>$null)
    $hasCell = [bool]($netDump | Select-String -Pattern 'TRANSPORT_CELLULAR.*CONNECTED|CELLULAR.*CONNECTED')
    $hasWifiConn = [bool]($netDump | Select-String -Pattern 'TRANSPORT_WIFI.*CONNECTED|WIFI.*CONNECTED')
    $tetherDump = (& $adb -s $target shell dumpsys tethering 2>$null) | Select-String -Pattern 'rndis|ncm' | Select-Object -First 3
    $usbTetherActive = [bool]($tetherDump | Where-Object { $_ -match 'TETHERED|active' })
    $mcPkg = [bool]((& $adb -s $target shell pm list packages com.mojang.minecraftpe 2>$null) -match 'com\.mojang\.minecraftpe')

    Write-Host "Dispositivo $targetMask | wifi_on=$wifiOn | WiFi conectado=$hasWifiConn | Datos moviles=$hasCell | Anclaje USB activo=$usbTetherActive | Minecraft=$mcPkg"
    if ($wifiOn -ne '0' -or $hasWifiConn) {
      Write-Host "FALLO: desactiva el WiFi en Android antes de probar D-B/R-B." -ForegroundColor Red
      exit 3
    }
    if (-not $hasCell) {
      Write-Host "FALLO: no se detecta conectividad movil (CELLULAR) activa." -ForegroundColor Red
      exit 3
    }
    if ($usbTetherActive) {
      Write-Host "AVISO: desactiva el anclaje USB para este ensayo (solo control ADB)." -ForegroundColor Yellow
    }
    if (-not $mcPkg) {
      Write-Host "AVISO: com.mojang.minecraftpe no aparece instalado en este perfil." -ForegroundColor Yellow
    }
    Write-Host "OK: Android listo en datos moviles sin WiFi." -ForegroundColor Green
  }
  "launch-minecraft" {
    Write-Host "Abriendo Minecraft Bedrock en $targetMask (el propietario conserva control del inicio de sesion)." -ForegroundColor Cyan
    & $adb -s $target shell monkey -p com.mojang.minecraftpe -c android.intent.category.LAUNCHER 1 | Out-Null
  }
  "capture" {
    if (-not (Test-Path $OutDir)) { New-Item -ItemType Directory -Path $OutDir -Force | Out-Null }
    $ts = (Get-Date).ToUniversalTime().ToString("yyyyMMddTHHmmssZ")
    $file = Join-Path $OutDir "android-$ts.png"
    $bytes = & $adb -s $target exec-out screencap -p
    [IO.File]::WriteAllBytes($file, [byte[]]$bytes)
    Write-Host "Captura guardada: $file (revisa antes de compartir para ocultar datos personales)." -ForegroundColor Green
  }
  "input-test" {
    if (-not $ConfirmGameInForeground) {
      throw "Debes confirmar visualmente la pantalla del juego y pasar -ConfirmGameInForeground."
    }
    $focus = (& $adb -s $target shell dumpsys window 2>$null) | Select-String -Pattern 'mCurrentFocus|mFocusedApp' | Out-String
    if ($focus -notmatch 'minecraft') {
      throw "Seguridad: Minecraft no esta en primer plano en Android. Entradas canceladas."
    }
    if ($Message) {
      $safeMsg = ($Message -replace '[^A-Za-z0-9_\- ]', '').Replace(' ', '%s')
      & $adb -s $target shell input text $safeMsg
      & $adb -s $target shell input keyevent 66
      Write-Host "Mensaje de prueba enviado (codigo sanitizado)." -ForegroundColor Green
    } else {
      Write-Host "Sin -Message: verificacion de foco superada sin enviar entradas." -ForegroundColor Green
    }
  }
}

Write-Host "Recordatorio: revoca la depuracion USB en Opciones de desarrollador si ya no la necesitas."
