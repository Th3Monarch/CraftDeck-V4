//go:build windows

package updater

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

const portableRelaunchScript = `$oldPid = [int]$env:CRAFTDECK_WAIT_PID
if ($oldPid -gt 0) {
  try {
    $p = Get-Process -Id $oldPid -ErrorAction SilentlyContinue
    if ($p) { $null = $p.WaitForExit(20000) }
  } catch {}
}
Start-Sleep -Milliseconds 400
$exe = $env:CRAFTDECK_RELAUNCH_EXE
if ($exe -and (Test-Path -LiteralPath $exe)) {
  Start-Process -FilePath $exe -WorkingDirectory (Split-Path -Parent $exe)
}`

const nsisInstallAndRelaunchScript = `$oldPid = [int]$env:CRAFTDECK_WAIT_PID
if ($oldPid -gt 0) {
  try {
    $p = Get-Process -Id $oldPid -ErrorAction SilentlyContinue
    if ($p) { $null = $p.WaitForExit(20000) }
  } catch {}
}
Start-Sleep -Milliseconds 350
$inst = $env:CRAFTDECK_INSTALLER_EXE
if ($inst -and (Test-Path -LiteralPath $inst)) {
  $proc = Start-Process -FilePath $inst -ArgumentList '/S' -Wait -PassThru
  if ($proc -and $proc.ExitCode -eq 0) {
    Start-Sleep -Milliseconds 350
    $exe = $env:CRAFTDECK_RELAUNCH_EXE
    try {
      $reg = Get-ItemProperty -Path 'HKCU:\Software\CraftDeck' -Name 'InstallDir' -ErrorAction SilentlyContinue
      if ($reg -and $reg.InstallDir) {
        $cand = Join-Path $reg.InstallDir 'CraftDeck.exe'
        if (Test-Path -LiteralPath $cand) { $exe = $cand }
      }
    } catch {}
    if ($exe -and (Test-Path -LiteralPath $exe)) {
      Start-Process -FilePath $exe -WorkingDirectory (Split-Path -Parent $exe)
    }
  }
}`

func resolvePowerShellExe() string {
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		cand := filepath.Join(sysRoot, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return "powershell.exe"
}

func spawnDetachedPowerShell(script string, extraEnv []string) error {
	cmd := exec.Command(
		resolvePowerShellExe(),
		"-NoProfile",
		"-NonInteractive",
		"-WindowStyle", "Hidden",
		"-Command", script,
	)
	cmd.Env = append(os.Environ(), extraEnv...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNewProcessGroup | createNoWindow,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// CanAutoUpdatePlatform reports whether 1-click in-app self-update is supported (NSIS & Portable on Windows).
func CanAutoUpdatePlatform() bool {
	return true
}

// CleanupOldPortableExe removes a leftover <exe>.old created by a previous portable self-update.
func CleanupOldPortableExe() {
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return
	}
	_ = os.Remove(exePath + ".old")
}

// ApplyAppImageUpdate is only available on Linux AppImage installations.
func ApplyAppImageUpdate(_ string) error {
	return os.ErrInvalid
}

// LaunchNSISUpdate waits for the current CraftDeck PID to exit, runs the verified NSIS installer silently,
// and relaunches CraftDeck.exe once installation completes so SingleInstanceLock never suppresses the new window.
func LaunchNSISUpdate(installerPath string) error {
	if _, err := os.Stat(installerPath); err != nil {
		return err
	}
	currentExe, _ := os.Executable()
	extraEnv := []string{
		fmt.Sprintf("CRAFTDECK_WAIT_PID=%d", os.Getpid()),
		"CRAFTDECK_INSTALLER_EXE=" + installerPath,
		"CRAFTDECK_RELAUNCH_EXE=" + currentExe,
	}
	return spawnDetachedPowerShell(nsisInstallAndRelaunchScript, extraEnv)
}

// swapPortableExeFiles atomically replaces currentExe with verifiedNewPath on Windows
// by renaming the running binary to .old and moving the new binary into place (with rollback on error).
func swapPortableExeFiles(currentExe, verifiedNewPath string) error {
	absCurrent, err := filepath.Abs(currentExe)
	if err != nil {
		return err
	}
	newTmp := absCurrent + ".new"
	oldBak := absCurrent + ".old"

	src, err := os.Open(verifiedNewPath)
	if err != nil {
		return err
	}
	dst, err := os.Create(newTmp)
	if err != nil {
		_ = src.Close()
		return err
	}
	_, copyErr := io.Copy(dst, src)
	_ = src.Close()
	closeErr := dst.Close()
	if copyErr != nil {
		_ = os.Remove(newTmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(newTmp)
		return closeErr
	}

	_ = os.Remove(oldBak)
	if err := os.Rename(absCurrent, oldBak); err != nil {
		_ = os.Remove(newTmp)
		return fmt.Errorf("no se pudo mover el ejecutable actual: %w", err)
	}
	if err := os.Rename(newTmp, absCurrent); err != nil {
		// Attempt rollback so the user never loses their executable.
		_ = os.Rename(oldBak, absCurrent)
		_ = os.Remove(newTmp)
		return fmt.Errorf("no se pudo instalar el nuevo ejecutable: %w", err)
	}
	_ = os.Remove(verifiedNewPath)
	return nil
}

// ApplyPortableExeUpdate replaces the running portable .exe with the SHA-256-verified build
// and schedules a detached relaunch that waits for the current PID to exit first.
func ApplyPortableExeUpdate(verifiedNewExePath string) error {
	if _, err := os.Stat(verifiedNewExePath); err != nil {
		return err
	}
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return fmt.Errorf("no se pudo determinar la ruta actual de CraftDeck.exe: %w", err)
	}
	if err := swapPortableExeFiles(exePath, verifiedNewExePath); err != nil {
		return err
	}
	extraEnv := []string{
		fmt.Sprintf("CRAFTDECK_WAIT_PID=%d", os.Getpid()),
		"CRAFTDECK_RELAUNCH_EXE=" + exePath,
	}
	if err := spawnDetachedPowerShell(portableRelaunchScript, extraEnv); err != nil {
		return fmt.Errorf("CraftDeck actualizado pero no se pudo relanzar automáticamente: %w", err)
	}
	return nil
}
