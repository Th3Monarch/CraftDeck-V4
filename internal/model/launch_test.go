// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package model

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidateLaunchMode(t *testing.T) {
	for _, ok := range []LaunchMode{"", LaunchModeJar, LaunchModeArgsFile} {
		if err := ValidateLaunchMode(ok); err != nil {
			t.Fatalf("expected %q valid, got %v", ok, err)
		}
	}
	for _, bad := range []LaunchMode{"shell", "cmd", "exec"} {
		if err := ValidateLaunchMode(bad); err == nil {
			t.Fatalf("expected %q invalid", bad)
		}
	}
}

func TestValidateLaunchFilePath(t *testing.T) {
	dir := t.TempDir()
	jarPath := filepath.Join(dir, "server.jar")
	if err := os.WriteFile(jarPath, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ValidateLaunchFilePath(dir, "server.jar", ".jar", true)
	if err != nil || got != "server.jar" {
		t.Fatalf("valid jar failed: got=%q err=%v", got, err)
	}

	badCases := []string{
		"../server.jar",
		"/etc/server.jar",
		"C:/server.jar",
		"\\\\host\\share\\server.jar",
		"-Xevil.jar",
		"server.jar:ads",
		"start.sh",
		"missing.jar",
	}
	for _, bad := range badCases {
		if _, err := ValidateLaunchFilePath(dir, bad, ".jar", true); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}

	outside := t.TempDir()
	extJar := filepath.Join(outside, "ext.jar")
	_ = os.WriteFile(extJar, []byte("x"), 0o644)
	if err := os.Symlink(extJar, filepath.Join(dir, "link.jar")); err == nil {
		if _, verr := ValidateLaunchFilePath(dir, "link.jar", ".jar", true); verr == nil {
			t.Fatal("expected symlink jar to be rejected")
		}
	} else if runtime.GOOS != "windows" || !strings.Contains(strings.ToLower(err.Error()), "privilege") {
		t.Fatal(err)
	}
}

func TestParseAndValidateCustomArgs(t *testing.T) {
	valid := `-Xms2G -Xmx4G -XX:+UseG1GC -Dusing.aikars.flags=https://mcflags.emc.gs "-DgeyserAdvertiseAddresses=1.2.3.4:19132"`
	toks, err := ParseAndValidateCustomArgs(valid)
	if err != nil {
		t.Fatalf("legitimate JVM args rejected: %v", err)
	}
	if len(toks) != 5 {
		t.Fatalf("got %d tokens (%v), want 5", len(toks), toks)
	}

	badCases := []string{
		"-XX:OnError=cmd.exe",
		"-XX:OnOutOfMemoryError=\"calc.exe\"",
		"-javaagent:evil.jar",
		"-agentlib:jdwp=transport=dt_socket",
		"-agentpath:/tmp/evil.so",
		"-cp /tmp/evil Main",
		"-jar /tmp/evil.jar",
		"@/tmp/args.txt",
		"-Xmx4G; whoami",
		"-Xmx4G && id",
		"-Xmx4G\n-XX:OnError=sh",
		"MainClass",
		"-Dfoo=\"unterminated",
		"-Xmx4G $(id)",
	}
	for _, bad := range badCases {
		if _, err := ParseAndValidateCustomArgs(bad); err == nil {
			t.Fatalf("expected unsafe custom arg %q to be rejected", bad)
		}
	}
}
