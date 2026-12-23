// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package account

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func TestSyncPayloadExcludesSecretsAndLocalFiles(t *testing.T) {
	src := model.AppSettings{
		Language:             "pt",
		Theme:                "amethyst",
		CustomAccent:         "#7c3aed",
		WallpaperFile:        "custom-local-123.webp",
		WallpaperBlur:        12,
		WallpaperOpacity:     40,
		CornerStyle:          "sharp",
		Density:              "compact",
		ConsoleFontSize:      15,
		ReduceMotion:         true,
		CurseForgeAPIKey:     "SUPER_SECRET_KEY",
		AssistantMode:        "external",
		AssistantExternalURL: "http://127.0.0.1:11434",
		AssistantModelID:     "@cf/meta/llama-4-scout-17b-16e-instruct",
		GlobalMacros:         []model.QuickCommand{{ID: "m1", Label: "Day", Command: "time set day", Icon: "sun"}},
	}

	payload := BuildSyncPayload(src)
	if payload.WallpaperPreset != "" {
		t.Fatalf("expected non-preset local wallpaper to be excluded, got %q", payload.WallpaperPreset)
	}
	if payload.AssistantMode != "cloud" {
		t.Fatalf("expected external loopback mode to normalize to cloud, got %q", payload.AssistantMode)
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) == "" || bytesContains(raw, "SUPER_SECRET_KEY") || bytesContains(raw, "custom-local-123.webp") || bytesContains(raw, "11434") {
		t.Fatalf("secret or local filename leaked into sync payload: %s", string(raw))
	}

	// Preset wallpapers must round-trip cleanly while preserving local secrets
	src.WallpaperFile = "preset:nether"
	presetPayload := BuildSyncPayload(src)
	if presetPayload.WallpaperPreset != "preset:nether" {
		t.Fatalf("expected preset wallpaper to be synced, got %q", presetPayload.WallpaperPreset)
	}

	dst := model.AppSettings{
		Language:         "es",
		Theme:            "emerald",
		CurseForgeAPIKey: "KEEP_LOCAL_KEY",
	}
	merged := ApplySyncPayload(dst, presetPayload)
	if merged.CurseForgeAPIKey != "KEEP_LOCAL_KEY" {
		t.Fatalf("expected local CurseForgeAPIKey to stay untouched, got %q", merged.CurseForgeAPIKey)
	}
	if merged.Language != "pt" || merged.Theme != "amethyst" || merged.WallpaperFile != "preset:nether" || len(merged.GlobalMacros) != 1 {
		t.Fatalf("unexpected merged settings: %+v", merged)
	}
}

func bytesContains(b []byte, sub string) bool {
	return len(sub) > 0 && len(b) >= len(sub) && stringIndex(string(b), sub) >= 0
}

func stringIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestSecureSessionStorageRoundTrip(t *testing.T) {
	st := &osSessionStore{filePath: filepath.Join(t.TempDir(), "test.session")}
	want := storedSession{
		RefreshToken: "rt_test_1234567890",
		UserID:       "00000000-0000-0000-0000-000000000001",
		Email:        "player@example.com",
	}
	if err := st.Save(want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	got, err := st.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got == nil || got.RefreshToken != want.RefreshToken || got.UserID != want.UserID || got.Email != want.Email {
		t.Fatalf("unexpected session loaded: %+v", got)
	}
	if err := st.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	after, err := st.Load()
	if err != nil || after != nil {
		t.Fatalf("expected nil session after Clear, got %+v err=%v", after, err)
	}
}

func TestCompleteLoginAndProfileFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/auth/v1/user":
			if r.Header.Get("Authorization") != "Bearer valid-jwt" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":"user-123","email":"steve@craftdeck.test"}`))
		case "/rest/v1/profiles":
			_, _ = w.Write([]byte(`[{"id":"user-123","username":"Steve","display_name":"Steve Builder","role":"beta_tester","badges":["early"],"plan":"free","ai_quota_tier":"standard","beta_channel":true}]`))
		case "/rest/v1/user_preferences_sync":
			_, _ = w.Write([]byte(`[{"updated_at":"2026-12-20T20:00:00Z"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	savedCfg := model.AppSettings{Language: "es", Theme: "emerald"}
	svc := &Service{
		hooks: Hooks{
			GetSettings: func() model.AppSettings { return savedCfg },
			SaveSettings: func(next model.AppSettings) (model.AppSettings, error) {
				savedCfg = next
				return next, nil
			},
		},
		portalBaseURL:  srv.URL,
		supabaseURL:    srv.URL,
		publishableKey: "sb_publishable_test",
		store:          &osSessionStore{filePath: filepath.Join(t.TempDir(), "test.session")},
		httpClient:     srv.Client(),
		allowTestHTTP:  true,
	}

	if err := svc.CompleteLoginWithTokens(context.Background(), "valid-jwt", "rt_abc", 0); err != nil {
		t.Fatalf("CompleteLoginWithTokens failed: %v", err)
	}
	st := svc.Status()
	if !st.LoggedIn || st.Profile == nil || st.Profile.DisplayName != "Steve Builder" || !st.Profile.BetaChannel {
		t.Fatalf("unexpected account status: %+v", st)
	}
	if savedCfg.UpdateChannel != "beta" {
		t.Fatalf("expected UpdateChannel=beta synced from profile, got %q", savedCfg.UpdateChannel)
	}
}

func TestSyncPayloadRoundTripsWorkspaceProfilesWithoutLeakingSecrets(t *testing.T) {
	src := model.AppSettings{
		Language:         "es",
		Theme:            "emerald",
		CurseForgeAPIKey: "TOP_SECRET_CF_KEY",
		ActiveProfileID:  "default",
		Profiles: []model.WorkspaceProfile{
			{
				ID:          "default",
				Name:        "Manuel",
				Avatar:      "nb_cube3d",
				AccentColor: "#22c55e",
				IsOwner:     true,
				CreatedAt:   "2026-12-22T00:00:00Z",
				Prefs: model.WorkspaceProfilePrefs{
					Language:      "es",
					Theme:         "emerald",
					WallpaperFile: "local-secret-file.webp",
				},
			},
			{
				ID:            "prof-kid1",
				Name:          "Hermano",
				Avatar:        "dragon",
				AccentColor:   "#a855f7",
				MinecraftNick: "LittleSteve",
				CreatedAt:     "2026-12-22T01:00:00Z",
				Prefs: model.WorkspaceProfilePrefs{
					Language:      "en",
					Theme:         "amethyst",
					WallpaperFile: "preset:amethyst",
				},
			},
		},
	}

	payload := BuildSyncPayload(src)
	if len(payload.Profiles) != 2 {
		t.Fatalf("expected 2 synced profiles, got %d", len(payload.Profiles))
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if bytesContains(raw, "TOP_SECRET_CF_KEY") || bytesContains(raw, "local-secret-file.webp") {
		t.Fatalf("secret or local filename leaked in profiles sync payload: %s", string(raw))
	}
	if payload.Profiles[1].Prefs.WallpaperPreset != "preset:amethyst" {
		t.Fatalf("expected preset wallpaper preserved, got %q", payload.Profiles[1].Prefs.WallpaperPreset)
	}

	dst := model.AppSettings{
		Language:         "es",
		Theme:            "emerald",
		CurseForgeAPIKey: "LOCAL_KEY_STAY",
		ActiveProfileID:  "default",
		Profiles: []model.WorkspaceProfile{
			{
				ID:          "default",
				Name:        "Manuel",
				Avatar:      "nb_cube3d",
				AccentColor: "#22c55e",
				IsOwner:     true,
				Prefs: model.WorkspaceProfilePrefs{
					Language:      "es",
					Theme:         "emerald",
					WallpaperFile: "my-local-wallpaper.webp",
				},
			},
		},
	}
	merged := ApplySyncPayload(dst, payload)
	if merged.CurseForgeAPIKey != "LOCAL_KEY_STAY" {
		t.Fatalf("expected local CurseForgeAPIKey preserved, got %q", merged.CurseForgeAPIKey)
	}
	if len(merged.Profiles) != 2 {
		t.Fatalf("expected remote profile merged into local profiles, got %d", len(merged.Profiles))
	}
	if merged.Profiles[0].Prefs.WallpaperFile != "my-local-wallpaper.webp" {
		t.Fatalf("expected local non-preset wallpaper preserved for existing profile, got %q", merged.Profiles[0].Prefs.WallpaperFile)
	}
	if merged.Profiles[1].Prefs.WallpaperFile != "preset:amethyst" || merged.Profiles[1].MinecraftNick != "LittleSteve" {
		t.Fatalf("unexpected merged remote profile: %+v", merged.Profiles[1])
	}
}

func TestSoundPreferencesSyncRoundTripAndLegacySafety(t *testing.T) {
	src := model.AppSettings{
		Language:            "es",
		Theme:               "emerald",
		SoundEnabled:        true,
		SoundVolume:         85,
		NotifyOnStart:       true,
		NotifyOnStop:        false,
		NotifyOnPlayerJoin:  true,
		NotifyOnPlayerLeave: true,
		NotifyOnChat:        false,
		NotifyOnError:       true,
		NotifyOnWarn:        true,
		NotifyOnLag:         false,
		NotifyOnCommand:     true,
	}
	payload := BuildSyncPayload(src)
	dst := model.AppSettings{Language: "es", Theme: "emerald", SoundVolume: 70}
	merged := ApplySyncPayload(dst, payload)
	if merged.SoundVolume != 85 || merged.NotifyOnStop || !merged.NotifyOnWarn || merged.NotifyOnChat || merged.NotifyOnLag || !merged.NotifyOnCommand {
		t.Fatalf("sound sync round-trip mismatch: %+v", merged)
	}

	// Legacy remote payload without SoundVolume (0) must NOT clobber new local sound flags.
	legacyRemote := SyncedPreferences{
		Language:     "en",
		Theme:        "diamond",
		SoundEnabled: true,
		SoundVolume:  0,
	}
	preserved := ApplySyncPayload(merged, legacyRemote)
	if preserved.SoundVolume != 85 || !preserved.NotifyOnWarn || !preserved.NotifyOnCommand {
		t.Fatalf("legacy payload clobbered local sound prefs: %+v", preserved)
	}
}

func TestMotdTemplatesSyncRoundTrip(t *testing.T) {
	src := model.AppSettings{
		Language: "es",
		Theme:    "emerald",
		MotdTemplates: []model.MotdTemplate{
			{ID: "t1", Name: "Survival", Content: "§a§l{name}\n§7Bienvenidos"},
		},
	}
	payload := BuildSyncPayload(src)
	merged := ApplySyncPayload(model.AppSettings{Language: "es", Theme: "emerald"}, payload)
	if len(merged.MotdTemplates) != 1 || merged.MotdTemplates[0].Name != "Survival" || merged.MotdTemplates[0].Content != "§a§l{name}\n§7Bienvenidos" {
		t.Fatalf("MOTD templates sync round-trip mismatch: %+v", merged.MotdTemplates)
	}
}
