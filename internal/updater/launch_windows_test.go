//go:build windows

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestResolvePowerShellExe(t *testing.T) {
	exe := resolvePowerShellExe()
	if exe == "powershell.exe" {
		return
	}
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("resolvePowerShellExe returned non-existent path %q: %v", exe, err)
	}
	if info.IsDir() {
		t.Fatalf("resolvePowerShellExe returned a directory %q", exe)
	}
}

func TestPortableRelaunchWaitsForProcessExit(t *testing.T) {
	psExe := resolvePowerShellExe()
	markerPath := filepath.Join(t.TempDir(), "relaunched.txt")

	child := exec.Command(
		psExe,
		"-NoProfile",
		"-NonInteractive",
		"-Command", "Start-Sleep -Milliseconds 450",
	)
	if err := child.Start(); err != nil {
		t.Fatalf("failed to start child process: %v", err)
	}

	childDone := make(chan struct{})
	var childExitMs int64
	var childWaitErr error
	go func() {
		childWaitErr = child.Wait()
		childExitMs = time.Now().UnixMilli()
		close(childDone)
	}()

	waitScript := `$oldPid = [int]$env:CRAFTDECK_WAIT_PID
if ($oldPid -gt 0) {
  try {
    $p = Get-Process -Id $oldPid -ErrorAction SilentlyContinue
    if ($p) { $null = $p.WaitForExit(10000) }
  } catch {}
}
Start-Sleep -Milliseconds 120
$ts = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds().ToString()
[System.IO.File]::WriteAllText($env:CRAFTDECK_MARKER, $ts)`

	err := spawnDetachedPowerShell(waitScript, []string{
		fmt.Sprintf("CRAFTDECK_WAIT_PID=%d", child.Process.Pid),
		"CRAFTDECK_MARKER=" + markerPath,
	})
	if err != nil {
		t.Fatalf("spawnDetachedPowerShell failed: %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	var markerBytes []byte
	for time.Now().Before(deadline) {
		b, readErr := os.ReadFile(markerPath)
		if readErr == nil && len(strings.TrimSpace(string(b))) > 0 {
			markerBytes = b
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(markerBytes) == 0 {
		t.Fatalf("marker file %q was not written before timeout", markerPath)
	}

	select {
	case <-childDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("child process did not complete before timeout")
	}
	if childWaitErr != nil {
		t.Fatalf("child process failed: %v", childWaitErr)
	}

	markerMs, err := strconv.ParseInt(strings.TrimSpace(string(markerBytes)), 10, 64)
	if err != nil {
		t.Fatalf("invalid marker timestamp %q: %v", string(markerBytes), err)
	}
	if markerMs < childExitMs {
		t.Fatalf("helper fired before child exited: markerMs=%d < childExitMs=%d", markerMs, childExitMs)
	}
}
