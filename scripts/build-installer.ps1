param(
  [string]$Version = "",
  [switch]$SkipFrontend,
  [switch]$Clean
)

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
$wailsJsonPath = Join-Path $repoRoot "wails.json"
$wailsJson = Get-Content -Raw -Path $wailsJsonPath | ConvertFrom-Json

if ([string]::IsNullOrWhiteSpace($Version)) {
  $Version = [string]$wailsJson.info.productVersion
}
$Version = $Version.Trim().TrimStart('v', 'V')
if ([string]::IsNullOrWhiteSpace($Version)) {
  throw "No se pudo resolver la versión del producto."
}

$verParts = @($Version -split '\.' | ForEach-Object {
  $n = 0
  if ([int]::TryParse(($_ -replace '[^0-9].*$', ''), [ref]$n)) { $n } else { 0 }
})
while ($verParts.Count -lt 4) { $verParts += 0 }
$versionFour = ($verParts[0..3] -join '.')

$makensis = $null
$cmd = Get-Command makensis -ErrorAction SilentlyContinue
if ($cmd) {
  $makensis = $cmd.Source
} else {
  $defaultNsis = "C:\Program Files (x86)\NSIS\makensis.exe"
  if (Test-Path $defaultNsis) {
    $makensis = $defaultNsis
  }
}
if (-not $makensis) {
  throw "No se encontró NSIS (makensis.exe). Instala NSIS 3.x antes de continuar."
}

$binDir = Join-Path $repoRoot "build\bin"
New-Item -ItemType Directory -Force -Path $binDir | Out-Null

$wailsArgs = @("build")
if ($Clean) { $wailsArgs += "-clean" }
if ($SkipFrontend) { $wailsArgs += "-s" }
$ldflags = "-X github.com/Th3Monarch/CraftDeck-V4/v4/internal/buildinfo.Version=$Version"
$wailsArgs += @("-ldflags", $ldflags)

Write-Host "Compilando CraftDeck v$Version con Wails..." -ForegroundColor Cyan
Push-Location $repoRoot
try {
  & wails @wailsArgs
  if ($LASTEXITCODE -ne 0) {
    throw "wails build falló con código $LASTEXITCODE"
  }
} finally {
  Pop-Location
}

$rawExeName = "$($wailsJson.outputfilename).exe"
$rawExePath = Join-Path $binDir $rawExeName
if (-not (Test-Path $rawExePath)) {
  throw "No se encontró el binario compilado: $rawExePath"
}

$portableName = "CraftDeck-Portable-v$Version.exe"
$portablePath = Join-Path $binDir $portableName
Copy-Item -Path $rawExePath -Destination $portablePath -Force

$nsiScript = Join-Path $repoRoot "build\windows\installer\craftdeck.nsi"
$setupName = "CraftDeck-Setup-v$Version.exe"
$setupPath = Join-Path $binDir $setupName

Write-Host "Generando instalador NSIS $setupName..." -ForegroundColor Cyan
& $makensis `
  "/INPUTCHARSET" "UTF8" `
  "/DPRODUCT_VERSION=$Version" `
  "/DPRODUCT_VERSION_FOUR=$versionFour" `
  "/DSOURCE_EXE=$rawExePath" `
  "/DOUT_FILE=$setupPath" `
  $nsiScript

if ($LASTEXITCODE -ne 0) {
  throw "makensis falló con código $LASTEXITCODE"
}

$sumSetup = (Get-FileHash $setupPath -Algorithm SHA256).Hash.ToLower()
$sumPortable = (Get-FileHash $portablePath -Algorithm SHA256).Hash.ToLower()
$sumsPath = Join-Path $binDir "SHA256SUMS.txt"

@(
  "$sumSetup  $setupName"
  "$sumPortable  $portableName"
) | Out-File -FilePath $sumsPath -Encoding ascii

Write-Host "Artefactos generados en ${binDir}:" -ForegroundColor Green
Get-Item $setupPath, $portablePath, $sumsPath | Select-Object Name, Length, LastWriteTime | Format-Table -AutoSize
