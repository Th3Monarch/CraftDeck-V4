package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/paths"
	"minecraft-server-manager/internal/safefs"
)

const CurrentSchemaVersion = 5

var versionExtractRe = regexp.MustCompile(`(\d+\.\d+(?:\.\d+)?)`)

// Store persists managed server instances in a user-scoped JSON file.
type Store struct {
	mu       sync.RWMutex
	filePath string
	data     storeData
}

type storeData struct {
	Version   int                    `json:"version"`
	Instances []model.ServerInstance `json:"instances"`
}

// DefaultStorePath returns the platform config path for instances.json.
func DefaultStorePath() (string, error) {
	dir, err := paths.AppConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "instances.json"), nil
}

// New opens or initializes a Store at filePath.
func New(filePath string) (*Store, error) {
	s := &Store{
		filePath: filePath,
		data: storeData{
			Version:   CurrentSchemaVersion,
			Instances: []model.ServerInstance{},
		},
	}
	if err := s.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		return err
	}
	var parsed storeData
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	if parsed.Instances == nil {
		parsed.Instances = []model.ServerInstance{}
	}
	migrated := false
	if parsed.Version < CurrentSchemaVersion {
		// Create an automatic pre-migration safety backup before upgrading the schema.
		bakPath := fmt.Sprintf("%s.v%d.bak", s.filePath, parsed.Version)
		_ = os.WriteFile(bakPath, raw, 0o600)
		migrateStoreData(&parsed)
		migrated = true
	}
	s.data = parsed
	if migrated {
		_ = s.saveLocked()
	}
	return nil
}

func migrateStoreData(d *storeData) {
	for i := range d.Instances {
		inst := &d.Instances[i]
		if inst.MemoryMB < 512 {
			inst.MemoryMB = 2048
		}
		if inst.Port <= 0 || inst.Port > 65535 {
			inst.Port = 25565
		}
		if inst.JvmPreset == "" {
			inst.JvmPreset = "default"
		}
		if inst.LaunchMode == "" {
			if inst.ArgsFile != "" {
				inst.LaunchMode = model.LaunchModeArgsFile
			} else {
				inst.LaunchMode = model.LaunchModeJar
			}
		}
		if inst.CreatedAt == "" {
			inst.CreatedAt = time.Now().Format(time.RFC3339)
		}
		sanitizeInstance(inst)
	}
	d.Version = CurrentSchemaVersion
}

func sanitizeInstance(inst *model.ServerInstance) {
	inst.AccentColor = SanitizeHexColor(inst.AccentColor)
	inst.QuickCommands = SanitizeQuickCommands(inst.QuickCommands)
	inst.Automation.DiscordColorHex = SanitizeHexColor(inst.Automation.DiscordColorHex)
	inst.Automation.DiscordUsername = strings.TrimSpace(inst.Automation.DiscordUsername)
	if len(inst.Automation.DiscordUsername) > 80 {
		inst.Automation.DiscordUsername = inst.Automation.DiscordUsername[:80]
	}
	if len(inst.Tags) > 0 {
		seen := make(map[string]struct{}, len(inst.Tags))
		clean := make([]string, 0, len(inst.Tags))
		for _, rawTag := range inst.Tags {
			if len(clean) >= 8 {
				break
			}
			tag := strings.TrimSpace(rawTag)
			if tag == "" {
				continue
			}
			if len(tag) > 24 {
				tag = tag[:24]
			}
			low := strings.ToLower(tag)
			if _, dup := seen[low]; dup {
				continue
			}
			seen[low] = struct{}{}
			clean = append(clean, tag)
		}
		inst.Tags = clean
	} else {
		inst.Tags = nil
	}
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = safefs.RestrictPrivatePath(dir, true)
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".instances-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_ = safefs.RestrictPrivatePath(tmp, false)
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := safefs.ReplaceFile(tmp, s.filePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = safefs.RestrictPrivatePath(s.filePath, false)
	return nil
}

// List returns a copy of all configured server instances.
func (s *Store) List() []model.ServerInstance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.ServerInstance, len(s.data.Instances))
	copy(out, s.data.Instances)
	return out
}

// ListByProfile returns server instances owned by profileID (or all instances if profileID is empty).
func (s *Store) ListByProfile(profileID string) []model.ServerInstance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if strings.TrimSpace(profileID) == "" {
		out := make([]model.ServerInstance, len(s.data.Instances))
		copy(out, s.data.Instances)
		return out
	}
	out := make([]model.ServerInstance, 0, len(s.data.Instances))
	for _, inst := range s.data.Instances {
		if inst.ProfileID == profileID {
			out = append(out, inst)
		}
	}
	return out
}

// AssignOrphanServers assigns any server with an empty ProfileID to defaultProfileID and saves atomically.
func (s *Store) AssignOrphanServers(defaultProfileID string) error {
	target := strings.TrimSpace(defaultProfileID)
	if target == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i := range s.data.Instances {
		if strings.TrimSpace(s.data.Instances[i].ProfileID) == "" {
			s.data.Instances[i].ProfileID = target
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

// ReassignProfileServers moves all server instances from fromProfileID to toProfileID without deleting disk files.
func (s *Store) ReassignProfileServers(fromProfileID, toProfileID string) (int, error) {
	fromID := strings.TrimSpace(fromProfileID)
	toID := strings.TrimSpace(toProfileID)
	if fromID == "" || toID == "" || fromID == toID {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for i := range s.data.Instances {
		if s.data.Instances[i].ProfileID == fromID {
			s.data.Instances[i].ProfileID = toID
			count++
		}
	}
	if count == 0 {
		return 0, nil
	}
	if err := s.saveLocked(); err != nil {
		return 0, err
	}
	return count, nil
}

// CountByProfile returns a map of profileID to number of managed servers.
func (s *Store) CountByProfile() map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := make(map[string]int)
	for _, inst := range s.data.Instances {
		counts[inst.ProfileID]++
	}
	return counts
}

// Get finds a server instance by ID.
func (s *Store) Get(id string) (model.ServerInstance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, inst := range s.data.Instances {
		if inst.ID == id {
			return inst, true
		}
	}
	return model.ServerInstance{}, false
}

// Add appends a new server instance and persists it.
func (s *Store) Add(inst model.ServerInstance) (model.ServerInstance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inst.ID == "" {
		inst.ID = generateID()
	}
	if inst.CreatedAt == "" {
		inst.CreatedAt = time.Now().Format(time.RFC3339)
	}
	if inst.MemoryMB <= 0 {
		inst.MemoryMB = 2048
	}
	if inst.Port <= 0 || inst.Port > 65535 {
		inst.Port = 25565
	}
	if inst.JvmPreset == "" {
		inst.JvmPreset = "default"
	}
	sanitizeInstance(&inst)
	s.data.Instances = append(s.data.Instances, inst)
	if err := s.saveLocked(); err != nil {
		return model.ServerInstance{}, err
	}
	return inst, nil
}

// Update replaces an existing instance by ID.
func (s *Store) Update(inst model.ServerInstance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Instances {
		if s.data.Instances[i].ID == inst.ID {
			sanitizeInstance(&inst)
			s.data.Instances[i] = inst
			return s.saveLocked()
		}
	}
	return fmt.Errorf("servidor no encontrado: %s", inst.ID)
}

// Delete removes an instance profile from the store (does not delete files unless caller asks).
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	filtered := make([]model.ServerInstance, 0, len(s.data.Instances))
	found := false
	for _, inst := range s.data.Instances {
		if inst.ID == id {
			found = true
			continue
		}
		filtered = append(filtered, inst)
	}
	if !found {
		return fmt.Errorf("servidor no encontrado: %s", id)
	}
	s.data.Instances = filtered
	return s.saveLocked()
}

// Restore re-inserts a previously deleted ServerInstance preserving its original ID.
func (s *Store) Restore(inst model.ServerInstance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.data.Instances {
		if existing.ID == inst.ID {
			return nil
		}
	}
	sanitizeInstance(&inst)
	s.data.Instances = append(s.data.Instances, inst)
	return s.saveLocked()
}

// DetectExistingServer inspects a folder to auto-fill type, version, and launch mode when importing.
func DetectExistingServer(name, dir string) (model.ServerInstance, error) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return model.ServerInstance{}, errors.New("la carpeta seleccionada no existe")
	}

	inst := model.ServerInstance{
		ID:        generateID(),
		Name:      strings.TrimSpace(name),
		Dir:       filepath.Clean(dir),
		Type:      model.TypeUnknown,
		Port:      25565,
		MemoryMB:  2048,
		JvmPreset: "default",
		CreatedAt: time.Now().Format(time.RFC3339),
	}
	if inst.Name == "" {
		inst.Name = filepath.Base(inst.Dir)
	}

	// 1. Check for modern Forge / NeoForge win_args.txt inside libraries/
	if argsFile, sType, ver := FindModernArgsFile(inst.Dir); argsFile != "" {
		inst.LaunchMode = model.LaunchModeArgsFile
		inst.ArgsFile = argsFile
		inst.Type = sType
		inst.MCVersion = ver
		return inst, nil
	}

	// 2. Check for server JAR using specific priority (never picking client or installer JARs).
	jarFile := FindServerJar(inst.Dir)
	if jarFile == "" {
		return model.ServerInstance{}, errors.New("no se encontró un archivo .jar de servidor ni instalación Forge/NeoForge en esa carpeta")
	}

	inst.LaunchMode = model.LaunchModeJar
	inst.JarFile = jarFile
	inst.Type = DetectServerType(jarFile)
	inst.MCVersion = DetectVersionFromName(jarFile)
	return inst, nil
}

// FindModernArgsFile looks for Forge/NeoForge unix_args.txt (Linux/macOS) or win_args.txt (Windows) under libraries/.
func FindModernArgsFile(dir string) (relPath string, sType model.ServerType, ver string) {
	return FindModernArgsFileForOS(dir, runtime.GOOS)
}

// FindModernArgsFileForOS finds the modern Forge/NeoForge args file for the specified GOOS.
func FindModernArgsFileForOS(dir, goos string) (relPath string, sType model.ServerType, ver string) {
	argsName := "unix_args.txt"
	if goos == "windows" {
		argsName = "win_args.txt"
	}
	patterns := []struct {
		glob  string
		sType model.ServerType
	}{
		{filepath.Join(dir, "libraries", "net", "neoforged", "neoforge", "*", argsName), model.TypeNeoForge},
		{filepath.Join(dir, "libraries", "net", "minecraftforge", "forge", "*", argsName), model.TypeForge},
	}

	for _, p := range patterns {
		matches, err := filepath.Glob(p.glob)
		if err != nil || len(matches) == 0 {
			continue
		}
		// Pick last match alphabetically (usually newest)
		chosen := matches[len(matches)-1]
		rel, err := filepath.Rel(dir, chosen)
		if err != nil {
			rel = chosen
		}
		parentVer := filepath.Base(filepath.Dir(chosen))
		return rel, p.sType, DetectVersionFromName(parentVer)
	}
	return "", model.TypeUnknown, ""
}

// FindServerJar finds the best server JAR in dir, ignoring client/installer JARs.
func FindServerJar(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	var jars []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".jar") {
			continue
		}
		// Skip client and installer jars
		if strings.Contains(lower, "client") || strings.Contains(lower, "installer") {
			continue
		}
		jars = append(jars, name)
	}

	if len(jars) == 0 {
		return ""
	}

	// Priority order: specific loaders first, then generic server.jar, then fallback
	priorities := []string{
		"neoforge-",
		"folia-",
		"paper-",
		"purpur-",
		"spigot-",
		"arclight-",
		"mohist-",
		"quilt-server",
		"fabric-server",
		"forge-",
		"minecraft_server",
		"server.jar",
	}

	for _, prefix := range priorities {
		for _, j := range jars {
			if strings.HasPrefix(strings.ToLower(j), prefix) {
				return j
			}
		}
	}

	return jars[0]
}

// DetectServerType identifies the server loader from a JAR filename without misclassifying Fabric as Vanilla.
func DetectServerType(jarName string) model.ServerType {
	lower := strings.ToLower(jarName)
	switch {
	case strings.Contains(lower, "neoforge"):
		return model.TypeNeoForge
	case strings.Contains(lower, "quilt"):
		return model.TypeQuilt
	case strings.Contains(lower, "fabric"):
		return model.TypeFabric
	case strings.Contains(lower, "folia"):
		return model.TypeFolia
	case strings.Contains(lower, "purpur"):
		return model.TypePurpur
	case strings.Contains(lower, "paper"):
		return model.TypePaperMC
	case strings.Contains(lower, "spigot"):
		return model.TypeSpigot
	case strings.Contains(lower, "arclight"):
		return model.TypeArclight
	case strings.Contains(lower, "mohist"):
		return model.TypeMohist
	case strings.Contains(lower, "forge"):
		return model.TypeForge
	case strings.Contains(lower, "minecraft_server") || lower == "server.jar":
		return model.TypeVanilla
	default:
		return model.TypeUnknown
	}
}

// DetectVersionFromName extracts a likely MC version from a filename.
func DetectVersionFromName(name string) string {
	matches := versionExtractRe.FindAllString(name, -1)
	if len(matches) == 0 {
		return ""
	}
	return matches[0]
}

func generateID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("srv-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
