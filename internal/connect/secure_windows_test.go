// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build windows

package connect

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsDACLAndDPAPIProtection(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "relay-acl")
	prov, err := provisionRelayProfilesLoopback(outDir, 7000, RequiredPorts(EditionCrossplay, 25565, 19132, TransportNetherNet))
	if err != nil {
		t.Fatal(err)
	}

	curUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	curSIDStr := curUser.User.Sid.String()

	checkOwnerOnlyDACL := func(path string) {
		t.Helper()
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatalf("GetNamedSecurityInfo(%s): %v", path, err)
		}
		ctrl, _, err := sd.Control()
		if err != nil {
			t.Fatalf("sd.Control(%s): %v", path, err)
		}
		if ctrl&windows.SE_DACL_PROTECTED == 0 {
			t.Fatalf("expected SE_DACL_PROTECTED on %s", path)
		}
		dacl, _, err := sd.DACL()
		if err != nil || dacl == nil {
			t.Fatalf("expected non-nil DACL on %s: %v", path, err)
		}
		if dacl.AceCount < 1 {
			t.Fatalf("expected at least 1 owner-only ACE on %s, got %d", path, dacl.AceCount)
		}
		for i := uint32(0); i < uint32(dacl.AceCount); i++ {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(dacl, i, &ace); err != nil {
				t.Fatalf("GetAce(%s, %d): %v", path, i, err)
			}
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			if sid.String() != curSIDStr {
				t.Fatalf("unexpected non-owner ACE SID on %s (ace %d/%d): got %s want %s", path, i, dacl.AceCount, sid.String(), curSIDStr)
			}
			t.Logf("ACL OK %s ace[%d]: sid=%s mask=0x%x flags=0x%x", filepath.Base(path), i, sid.String(), ace.Mask, ace.Header.AceFlags)
		}
	}

	checkOwnerOnlyDACL(prov.RootDir)
	checkOwnerOnlyDACL(prov.PublicNodeDir)
	checkOwnerOnlyDACL(prov.HostPCDir)
	checkOwnerOnlyDACL(filepath.Join(prov.PublicNodeDir, "relay.key"))
	checkOwnerOnlyDACL(filepath.Join(prov.PublicNodeDir, "session.token"))
	checkOwnerOnlyDACL(filepath.Join(prov.HostPCDir, "session.token"))
	checkOwnerOnlyDACL(filepath.Join(prov.HostPCDir, "session.token.dpapi"))

	// DPAPI blob must differ from plaintext and roundtrip cleanly via ReadHostToken.
	plainBytes, err := os.ReadFile(filepath.Join(prov.HostPCDir, "session.token"))
	if err != nil {
		t.Fatal(err)
	}
	cipherBytes, err := os.ReadFile(filepath.Join(prov.HostPCDir, "session.token.dpapi"))
	if err != nil {
		t.Fatal(err)
	}
	if string(cipherBytes) == string(plainBytes) {
		t.Fatal("session.token.dpapi must be DPAPI-encrypted, not plaintext")
	}
	// Remove plaintext session.token temporarily to confirm ReadHostToken uses DPAPI blob.
	if err := os.Remove(filepath.Join(prov.HostPCDir, "session.token")); err != nil {
		t.Fatal(err)
	}
	got, err := ReadHostToken(prov.HostPCDir)
	if err != nil {
		t.Fatalf("ReadHostToken(dpapi): %v", err)
	}
	if got != string(plainBytes) {
		t.Fatal("DPAPI token roundtrip mismatch")
	}
}
