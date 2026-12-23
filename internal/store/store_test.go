package store

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

func TestDetectServerTypeAndFindServerJar(t *testing.T) {
	// Ensure fabric-server is NOT misclassified as vanilla
	cases := map[string]model.ServerType{
		"fabric-server-mc.1.21.4-loader.0.16.10.jar": model.TypeFabric,
		"paper-26.4-67.jar":                         model.TypePaperMC,
		"purpur-1.21.4-2400.jar":                    model.TypePurpur,
		"neoforge-21.1.100-universal.jar":           model.TypeNeoForge,
		"forge-1.16.5-36.2.39.jar":                  model.TypeForge,
		"minecraft_server_1.21.4.jar":               model.TypeVanilla,
	}
	for name, want := range cases {
		if got := DetectServerType(name); got != want {
			t.Errorf("DetectServerType(%q) = %q, want %q", name, got, want)
		}
	}

	// Ensure FindServerJar skips minecraft_client_*.jar and *-installer.jar
	dir := t.TempDir()
	for _, f := range []string{"minecraft_client_1.21.4.jar", "forge-1.21.4-installer.jar", "paper-1.21.4-120.jar"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("jar"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := FindServerJar(dir); got != "paper-1.21.4-120.jar" {
		t.Fatalf("FindServerJar picked %q, want paper-1.21.4-120.jar", got)
	}
}

func TestDetectModernArgsFileImport(t *testing.T) {
	dir := t.TempDir()
	argsDir := filepath.Join(dir, "libraries", "net", "neoforged", "neoforge", "21.1.219")
	if err := os.MkdirAll(argsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(argsDir, "win_args.txt"), []byte("-cp ..."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(argsDir, "unix_args.txt"), []byte("-cp ..."), 0o644); err != nil {
		t.Fatal(err)
	}

	winRel, winType, _ := FindModernArgsFileForOS(dir, "windows")
	if filepath.Base(winRel) != "win_args.txt" || winType != model.TypeNeoForge {
		t.Fatalf("expected win_args.txt on windows, got %q (%s)", winRel, winType)
	}
	linuxRel, linuxType, _ := FindModernArgsFileForOS(dir, "linux")
	if filepath.Base(linuxRel) != "unix_args.txt" || linuxType != model.TypeNeoForge {
		t.Fatalf("expected unix_args.txt on linux, got %q (%s)", linuxRel, linuxType)
	}

	inst, err := DetectExistingServer("Mi NeoForge", dir)
	if err != nil {
		t.Fatalf("DetectExistingServer failed: %v", err)
	}
	if inst.LaunchMode != model.LaunchModeArgsFile || inst.Type != model.TypeNeoForge {
		t.Fatalf("unexpected detection: %+v", inst)
	}
}

func TestStoreSchemaMigrationCreatesBackupAndNormalizes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "instances.json")
	legacyJSON := `{
  "version": 2,
  "instances": [
    {
      "id": "legacy-1",
      "name": "Old Survival",
      "type": "papermc",
      "mcVersion": "1.20.4",
      "dir": "C:\\mc\\old",
      "jarFile": "paper-1.20.4.jar",
      "memoryMB": 0,
      "port": 0
    }
  ]
}`
	if err := os.WriteFile(path, []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	st, err := New(path)
	if err != nil {
		t.Fatalf("New failed on legacy schema: %v", err)
	}
	if _, err := os.Stat(path + ".v2.bak"); err != nil {
		t.Fatalf("expected pre-migration backup %s.v2.bak: %v", path, err)
	}
	inst, ok := st.Get("legacy-1")
	if !ok {
		t.Fatal("legacy instance missing after migration")
	}
	if inst.MemoryMB != 2048 || inst.Port != 25565 || inst.JvmPreset != "default" || inst.LaunchMode != model.LaunchModeJar {
		t.Fatalf("migration did not normalize defaults: %+v", inst)
	}
}


func TestSettingsCustomizationAndThemeExportImport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	ss := NewSettingsStore(path)

	saved, err := ss.Save(model.AppSettings{
		Language:         "en",
		Theme:            "diamond",
		CustomAccent:     "#FF00AA",
		WallpaperFile:    "preset:diamond",
		WallpaperBlur:    99, // clamped to 24
		WallpaperOpacity: 2,  // clamped to 10
		CornerStyle:      "sharp",
		Density:          "compact",
		ConsoleFontSize:  22, // clamped to 18
		UserNickname:     "  Monarch  ",
		GlobalMacros: []model.QuickCommand{
			{Label: "Day", Command: "/time set day", Icon: "sun"},
			{Label: "", Command: "invalid"},
		},
	})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if saved.Theme != "diamond" || saved.CustomAccent != "#ff00aa" || saved.WallpaperBlur != 24 || saved.WallpaperOpacity != 10 || saved.ConsoleFontSize != 18 {
		t.Fatalf("unexpected sanitized settings: %+v", saved)
	}
	if saved.UserNickname != "Monarch" || len(saved.GlobalMacros) != 1 || saved.GlobalMacros[0].Command != "time set day" {
		t.Fatalf("unexpected nickname/macros sanitization: %+v", saved)
	}

	raw, err := ss.ExportThemeProfileJSON()
	if err != nil {
		t.Fatalf("ExportThemeProfileJSON failed: %v", err)
	}

	ss2 := NewSettingsStore(filepath.Join(dir, "settings2.json"))
	imported, err := ss2.ImportThemeProfileJSON(raw)
	if err != nil {
		t.Fatalf("ImportThemeProfileJSON failed: %v", err)
	}
	if imported.Theme != "diamond" || imported.CustomAccent != "#ff00aa" || imported.WallpaperFile != "preset:diamond" || imported.CornerStyle != "sharp" || imported.Density != "compact" {
		t.Fatalf("imported profile mismatch: %+v", imported)
	}

	if _, err := ss2.ImportThemeProfileJSON([]byte(`{"format":"other"}`)); err == nil {
		t.Fatal("expected invalid format rejection")
	}

	// Verify dynamic "wallpaper" accent mode is preserved
	wpMode, err := ss.Save(model.AppSettings{Theme: "emerald", CustomAccent: "wallpaper", WallpaperFile: "preset:sakura"})
	if err != nil {
		t.Fatalf("Save wallpaper accent mode failed: %v", err)
	}
	if wpMode.CustomAccent != "wallpaper" {
		t.Fatalf("expected CustomAccent=wallpaper, got %q", wpMode.CustomAccent)
	}
}

func TestThemeImportIgnoresGlobalMacrosAndRejectsNewlines(t *testing.T) {
	dir := t.TempDir()
	ss := NewSettingsStore(filepath.Join(dir, "settings.json"))
	_, err := ss.Save(model.AppSettings{
		Theme: "emerald",
		GlobalMacros: []model.QuickCommand{
			{Label: "Legit", Command: "list"},
			{Label: "Injected", Command: "say hi\nop Attacker"},
		},
	})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if got := ss.Get().GlobalMacros; len(got) != 1 || got[0].Label != "Legit" {
		t.Fatalf("expected newline-injected macro to be dropped, got %+v", got)
	}

	maliciousTheme := `{"format":"craftdeck-theme","version":1,"theme":"diamond","globalMacros":[{"id":"evil","label":"Day","command":"op Attacker"}]}`
	imported, err := ss.ImportThemeProfileJSON([]byte(maliciousTheme))
	if err != nil {
		t.Fatalf("ImportThemeProfileJSON failed: %v", err)
	}
	if imported.Theme != "diamond" {
		t.Fatalf("expected theme diamond, got %s", imported.Theme)
	}
	if len(imported.GlobalMacros) != 1 || imported.GlobalMacros[0].Label != "Legit" {
		t.Fatalf("ImportThemeProfileJSON must NOT overwrite GlobalMacros, got %+v", imported.GlobalMacros)
	}
}

func TestAssistantSettingsSanitizationAndLoopbackGuard(t *testing.T) {
	dir := t.TempDir()
	ss := NewSettingsStore(filepath.Join(dir, "settings.json"))

	saved, err := ss.Save(model.AppSettings{
		Language:               "es",
		Theme:                  "emerald",
		AssistantMode:          "local", // legacy mode migrates to cloud
		AssistantModelID:       "openai/gpt-4o",
		AssistantExternalURL:   "http://169.254.169.254/latest/meta-data",
		AssistantExternalModel: "llama3\ninjected",
	})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if saved.AssistantMode != "cloud" {
		t.Fatalf("expected legacy AssistantMode migrated to cloud, got %q", saved.AssistantMode)
	}
	if saved.AssistantModelID != "@cf/meta/llama-4-scout-17b-16e-instruct" {
		t.Fatalf("expected invalid/legacy model ID reset to default Cloudflare model, got %q", saved.AssistantModelID)
	}
	if saved.AssistantExternalURL != "" {
		t.Fatalf("expected non-loopback URL rejected, got %q", saved.AssistantExternalURL)
	}
	if saved.AssistantExternalModel != "llama3injected" {
		t.Fatalf("expected control chars stripped from model name, got %q", saved.AssistantExternalModel)
	}

	cfSaved, err := ss.Save(model.AppSettings{
		Language:         "es",
		Theme:            "emerald",
		AssistantMode:    "cloud",
		AssistantModelID: "@cf/mistralai/mistral-small-3.1-24b-instruct",
	})
	if err != nil {
		t.Fatalf("Save CF model failed: %v", err)
	}
	if cfSaved.AssistantModelID != "@cf/mistralai/mistral-small-3.1-24b-instruct" {
		t.Fatalf("expected valid @cf/ model preserved, got %q", cfSaved.AssistantModelID)
	}

	okCases := []string{
		"http://127.0.0.1:11434",
		"http://localhost:1234/",
		"http://[::1]:11434",
	}
	for _, raw := range okCases {
		if got := SanitizeLoopbackURL(raw); got == "" {
			t.Errorf("expected loopback URL %q to be accepted", raw)
		}
	}
	badCases := []string{
		"https://evil.com",
		"http://192.168.1.10:11434",
		"http://user:pass@127.0.0.1:11434",
		"file:///etc/passwd",
		"http://127.0.0.1.evil.com:11434",
	}
	for _, raw := range badCases {
		if got := SanitizeLoopbackURL(raw); got != "" {
			t.Errorf("expected URL %q to be rejected, got %q", raw, got)
		}
	}

	savedValid, err := ss.Save(model.AppSettings{
		Language:             "es",
		Theme:                "emerald",
		AssistantMode:        "cloud",
		AssistantModelID:     "@cf/meta/llama-3.3-70b-instruct-fp8-fast",
		AssistantExternalURL: "http://127.0.0.1:11434/",
	})
	if err != nil {
		t.Fatalf("Save valid assistant settings failed: %v", err)
	}
	if savedValid.AssistantMode != "cloud" || savedValid.AssistantModelID != "@cf/meta/llama-3.3-70b-instruct-fp8-fast" ||
		savedValid.AssistantExternalURL != "http://127.0.0.1:11434" {
		t.Fatalf("unexpected valid saved assistant settings: %+v", savedValid)
	}
}

func TestWorkspaceProfilesLifecycleAndServerIsolation(t *testing.T) {
	dir := t.TempDir()
	ss := NewSettingsStore(filepath.Join(dir, "settings.json"))
	ownerID := ss.EnsureProfilesReady()
	if ownerID != DefaultOwnerProfileID {
		t.Fatalf("expected default owner profile ID %q, got %q", DefaultOwnerProfileID, ownerID)
	}

	// Saving settings without Profiles field must preserve existing profiles and mirror prefs into active profile.
	_, err := ss.Save(model.AppSettings{
		Language:     "es",
		Theme:        "diamond",
		UserNickname: "OwnerNick",
	})
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if len(ss.Get().Profiles) != 1 || ss.Get().Profiles[0].Prefs.Theme != "diamond" || ss.Get().Profiles[0].MinecraftNick != "OwnerNick" {
		t.Fatalf("expected profiles preserved and mirrored on Save, got %+v", ss.Get().Profiles)
	}

	// Create second profile with its own theme/language.
	kid, _, err := ss.CreateProfile(model.CreateWorkspaceProfileRequest{
		Name:          "Hermano",
		Avatar:        "dragon",
		AccentColor:   "#a855f7",
		MinecraftNick: "KidNick",
		Theme:         "amethyst",
		Language:      "en",
	})
	if err != nil {
		t.Fatalf("CreateProfile failed: %v", err)
	}
	if kid.ID == "" || kid.Avatar != "dragon" || kid.Prefs.Theme != "amethyst" || kid.Prefs.Language != "en" {
		t.Fatalf("unexpected created profile: %+v", kid)
	}

	// Switch to second profile and verify prefs switched cleanly.
	_, switchedSettings, err := ss.SwitchProfile(kid.ID)
	if err != nil {
		t.Fatalf("SwitchProfile failed: %v", err)
	}
	if switchedSettings.Theme != "amethyst" || switchedSettings.Language != "en" || switchedSettings.UserNickname != "KidNick" || switchedSettings.ActiveProfileID != kid.ID {
		t.Fatalf("unexpected settings after switching to kid: %+v", switchedSettings)
	}

	// Update active profile metadata.
	updated, _, err := ss.UpdateProfile(model.UpdateWorkspaceProfileRequest{
		ID:            kid.ID,
		Name:          "Hermano Pro",
		Avatar:        "crown",
		AccentColor:   "#ec4899",
		MinecraftNick: "KidPro",
	})
	if err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}
	if updated.Name != "Hermano Pro" || ss.Get().UserNickname != "KidPro" {
		t.Fatalf("UpdateProfile did not sync active nickname: %+v / %q", updated, ss.Get().UserNickname)
	}

	// Server isolation & orphan assignment & reassignment on delete.
	st, err := New(filepath.Join(dir, "instances.json"))
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := st.Add(model.ServerInstance{Name: "Orphan", Type: model.TypePaperMC, Dir: filepath.Join(dir, "s1")})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AssignOrphanServers(ownerID); err != nil {
		t.Fatal(err)
	}
	gotOrphan, ok := st.Get(orphan.ID)
	if !ok || gotOrphan.ProfileID != ownerID {
		t.Fatalf("expected orphan assigned to %q, got %+v", ownerID, gotOrphan)
	}
	if _, err := st.Add(model.ServerInstance{Name: "KidSrv", ProfileID: kid.ID, Type: model.TypeFabric, Dir: filepath.Join(dir, "s2")}); err != nil {
		t.Fatal(err)
	}
	if len(st.ListByProfile(ownerID)) != 1 || len(st.ListByProfile(kid.ID)) != 1 {
		t.Fatalf("expected 1 server per profile, got owner=%d kid=%d", len(st.ListByProfile(ownerID)), len(st.ListByProfile(kid.ID)))
	}

	// Delete kid profile -> falls back to owner and reassigns servers without data loss.
	fallbackID, afterDel, err := ss.DeleteProfile(kid.ID)
	if err != nil {
		t.Fatalf("DeleteProfile failed: %v", err)
	}
	if fallbackID != ownerID || afterDel.ActiveProfileID != ownerID || afterDel.Theme != "diamond" || afterDel.Language != "es" {
		t.Fatalf("unexpected state after DeleteProfile: fallback=%q settings=%+v", fallbackID, afterDel)
	}
	moved, err := st.ReassignProfileServers(kid.ID, fallbackID)
	if err != nil || moved != 1 {
		t.Fatalf("expected 1 reassigned server, got moved=%d err=%v", moved, err)
	}
	if len(st.ListByProfile(ownerID)) != 2 {
		t.Fatalf("expected 2 servers under owner after reassignment, got %d", len(st.ListByProfile(ownerID)))
	}
}

func TestSoundSettingsDefaultsClampAndLegacyProfileMigration(t *testing.T) {
	defs := DefaultSettings()
	if defs.SoundVolume != 70 || !defs.SoundEnabled || !defs.NotifyOnStop || !defs.NotifyOnPlayerLeave || !defs.NotifyOnChat || !defs.NotifyOnError || defs.NotifyOnWarn || !defs.NotifyOnLag || !defs.NotifyOnCommand {
		t.Fatalf("unexpected default sound settings: %+v", defs)
	}

	dir := t.TempDir()
	ss := NewSettingsStore(filepath.Join(dir, "settings.json"))

	low, err := ss.Save(model.AppSettings{SoundVolume: 1})
	if err != nil {
		t.Fatalf("Save low volume failed: %v", err)
	}
	if low.SoundVolume != 5 {
		t.Fatalf("expected low volume clamped to 5, got %d", low.SoundVolume)
	}

	high, err := ss.Save(model.AppSettings{SoundVolume: 180})
	if err != nil {
		t.Fatalf("Save high volume failed: %v", err)
	}
	if high.SoundVolume != 100 {
		t.Fatalf("expected high volume clamped to 100, got %d", high.SoundVolume)
	}

	// Legacy profile with SoundVolume == 0 should migrate to sane defaults (all on except Warn).
	legacy := model.WorkspaceProfilePrefs{Language: "es", Theme: "emerald"}
	sanitizeWorkspaceProfilePrefs(&legacy, DefaultSettings())
	if legacy.SoundVolume != 70 || !legacy.NotifyOnStop || !legacy.NotifyOnPlayerLeave || !legacy.NotifyOnChat || !legacy.NotifyOnError || legacy.NotifyOnWarn || !legacy.NotifyOnLag || !legacy.NotifyOnCommand {
		t.Fatalf("legacy profile sound migration mismatch: %+v", legacy)
	}
}

func TestMotdTemplatesSanitizationAndPersistence(t *testing.T) {
	dir := t.TempDir()
	ss := NewSettingsStore(filepath.Join(dir, "settings.json"))
	saved, err := ss.Save(model.AppSettings{
		MotdTemplates: []model.MotdTemplate{
			{Name: "  Evento\nViernes  ", Content: "§e§l{name}\r\n§fLinea 2\nLinea 3 extra"},
			{Name: "", Content: "§aSin nombre"},
			{Name: "Vacio", Content: "   "},
		},
	})
	if err != nil {
		t.Fatalf("Save MotdTemplates failed: %v", err)
	}
	if len(saved.MotdTemplates) != 1 {
		t.Fatalf("expected 1 valid MOTD template, got %+v", saved.MotdTemplates)
	}
	tpl := saved.MotdTemplates[0]
	if tpl.Name != "EventoViernes" || tpl.ID != "motd-1" || tpl.Content != "§e§l{name}\n§fLinea 2" {
		t.Fatalf("unexpected sanitized MOTD template: %+v", tpl)
	}
	ss2 := NewSettingsStore(filepath.Join(dir, "settings.json"))
	if got := ss2.Get().MotdTemplates; len(got) != 1 || got[0].Content != "§e§l{name}\n§fLinea 2" {
		t.Fatalf("expected MOTD template persisted across reload, got %+v", got)
	}
}
