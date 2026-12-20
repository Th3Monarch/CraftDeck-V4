// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package discord

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestGeneratePKCE(t *testing.T) {
	verifier, challenge, state, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE failed: %v", err)
	}
	if len(verifier) < 43 || len(state) < 20 {
		t.Fatalf("unexpected PKCE lengths: verifier=%d state=%d", len(verifier), len(state))
	}
	sum := sha256.Sum256([]byte(verifier))
	want := base64.RawURLEncoding.EncodeToString(sum[:])
	if challenge != want {
		t.Fatalf("challenge mismatch: got %q want %q", challenge, want)
	}
}

func TestBuildAvatarURL(t *testing.T) {
	got := BuildAvatarURL("123456789012345678", "abcdef123")
	if got != "https://cdn.discordapp.com/avatars/123456789012345678/abcdef123.png?size=128" {
		t.Fatalf("unexpected avatar URL: %q", got)
	}
	fallback := BuildAvatarURL("1582125848331292769", "")
	if !strings.HasPrefix(fallback, "https://cdn.discordapp.com/embed/avatars/") || !strings.HasSuffix(fallback, ".png") {
		t.Fatalf("unexpected fallback avatar URL: %q", fallback)
	}
}

func TestFormatPresenceAllLanguagesAndPrivacy(t *testing.T) {
	snap := ActivitySnapshot{
		TotalServers:  2,
		RunningCount:  1,
		ServerName:    "SMP Amigos",
		ServerType:    "papermc",
		MCVersion:     "1.21.4",
		PlayersOnline: 3,
		MaxPlayers:    20,
	}
	cases := []struct {
		lang       string
		wantDetail string
		wantPlayer string
	}{
		{"es", "Administrando SMP Amigos", "3/20 jugadores"},
		{"en", "Hosting SMP Amigos", "3/20 players"},
		{"pt", "Gerenciando SMP Amigos", "3/20 jogadores"},
		{"fr", "Héberge SMP Amigos", "3/20 joueurs"},
		{"de", "Verwaltet SMP Amigos", "3/20 Spieler"},
	}
	for _, tc := range cases {
		d, st, lt := FormatPresence(tc.lang, snap, true, true)
		if d != tc.wantDetail || !strings.Contains(st, tc.wantPlayer) || !strings.Contains(lt, "PaperMC 1.21.4") {
			t.Errorf("[%s] unexpected presence: d=%q st=%q lt=%q", tc.lang, d, st, lt)
		}
		hidden, _, _ := FormatPresence(tc.lang, snap, false, false)
		if strings.Contains(hidden, "SMP Amigos") {
			t.Errorf("[%s] server name leaked when showServerName=false: %q", tc.lang, hidden)
		}
	}
}

func TestIPCFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	in := map[string]any{"v": 1, "client_id": DefaultClientID}
	if err := writeFrame(&buf, opHandshake, in); err != nil {
		t.Fatalf("writeFrame failed: %v", err)
	}
	op, payload, err := readFrame(&buf)
	if err != nil {
		t.Fatalf("readFrame failed: %v", err)
	}
	if op != opHandshake || !strings.Contains(string(payload), DefaultClientID) {
		t.Fatalf("unexpected frame: op=%d payload=%q", op, string(payload))
	}
}
