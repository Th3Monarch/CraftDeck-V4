//go:build windows

package network

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

func verifyPlayitBinarySignature(binPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		ctx,
		windowsPowerShellPath(),
		"-NoProfile",
		"-NonInteractive",
		"-Command",
		`(Get-AuthenticodeSignature -LiteralPath $env:CRAFTDECK_VERIFY_BIN).Status.ToString()`,
	)
	cmd.Env = append(cmd.Environ(), "CRAFTDECK_VERIFY_BIN="+binPath)
	configureSilentCmd(cmd)
	out, err := cmd.CombinedOutput()
	status := strings.TrimSpace(string(out))
	if err != nil || !strings.EqualFold(status, "Valid") {
		return fmt.Errorf("firma Authenticode inválida o ausente en binario de playit.gg (estado: %q)", status)
	}
	return nil
}
