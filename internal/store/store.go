package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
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

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/paths"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
)

const (
	CurrentSchemaVersion = 5
	defaultLockTimeout   = 5 * time.Second
)

// ErrStoreBusy is returned when a cross-process store lock cannot be acquired before timeout.
var ErrStoreBusy = safefs.ErrLockBusy

// ErrUnsupportedSchema is returned when attempting to write over a file created by a newer CraftDeck schema version.
var ErrUnsupportedSchema = errors.New("unsupported newer schema version")

var versionExtractRe = regexp.MustCompile(`(\d+\.\d+(?:\.\d+)?)`)

// Store persists managed server instances in a user-scoped JSON file.
type Store struct {
	mu                 sync.RWMutex
	filePath           string
	readOnly           bool
	lockTimeout        time.Duration
	lastHash           [32]byte
	hasFile            bool
	newerSchemaVersion int
	data               storeData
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

// New opens or initializes a read-write Store at filePath.
func New(filePath string) (*Store, error) {
	return openStore(filePath, false)
}

// NewReadOnly opens a Store at filePath without creating lock/backup files or writing migrations.
func NewReadOnly(filePath string) (*Store, error) {
	return openStore(filePath, true)
}

func openStore(filePath string, readOnly bool) (*Store, error) {
	s := &Store{
		filePath:    filePath,
		readOnly:    readOnly,
		lockTimeout: defaultLockTimeout,
		data: storeData{
			Version:   CurrentSchemaVersion,
			Instances: []model.ServerInstance{},
		},
	}
	if err := s.loadFromDiskLocked(!readOnly); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func readFileWithRetry(path string) ([]byte, error) {
	var lastErr error
	for i := 0; i < 4; i++ {
		raw, err := os.ReadFile(path)
		if err == nil {
			return raw, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		lastErr = err
		time.Sleep(15 * time.Millisecond)
	}
	return nil, lastErr
}

func (s *Store) loadFromDiskLocked(allowMigrateWrite bool) error {
	raw, err := readFileWithRetry(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.data = storeData{
				Version:   CurrentSchemaVersion,
				Instances: []model.ServerInstance{},
			}
			s.hasFile = false
			s.lastHash = [32]byte{}
			s.newerSchemaVersion = 0
		}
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
	if parsed.Version > CurrentSchemaVersion {
		// Refuse to downgrade or strip unknown fields from a newer Desktop/CLI version.
		s.newerSchemaVersion = parsed.Version
	} else {
		s.newerSchemaVersion = 0
	}
	if parsed.Version < CurrentSchemaVersion {
		if allowMigrateWrite && !s.readOnly {
			fl, lerr := safefs.AcquireFileLock(context.Background(), s.filePath+".lock", s.effectiveLockTimeout())
			if lerr != nil {
				return lerr
			}
			defer func() { _ = fl.Unlock() }()
			// Re-read under lock so we never overwrite a concurrent migration.
			if latestRaw, rerr := readFileWithRetry(s.filePath); rerr == nil {
				var latestParsed storeData
				if json.Unmarshal(latestRaw, &latestParsed) == nil {
					if latestParsed.Instances == nil {
						latestParsed.Instances = []model.ServerInstance{}
					}
					raw = latestRaw
					parsed = latestParsed
				}
			}
			if parsed.Version > CurrentSchemaVersion {
				s.newerSchemaVersion = parsed.Version
			} else if parsed.Version < CurrentSchemaVersion {
				bakPath := fmt.Sprintf("%s.v%d.bak", s.filePath, parsed.Version)
				_ = os.WriteFile(bakPath, raw, 0o600)
				migrateStoreData(&parsed)
				migrated = true
			}
		} else {
			// Read-only mode: normalize in memory only; never mutate disk or create .bak files.
			migrateStoreData(&parsed)
		}
	}
	s.data = parsed
	s.lastHash = sha256.Sum256(raw)
	s.hasFile = true
	if migrated {
		_ = s.saveLocked()
	}
	return nil
}

func (s *Store) effectiveLockTimeout() time.Duration {
	if s.lockTimeout > 0 {
		return s.lockTimeout
	}
	return defaultLockTimeout
}

func (s *Store) reloadIfChanged() {
	raw, err := readFileWithRetry(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.mu.RLock()
			hadFile := s.hasFile
			s.mu.RUnlock()
			if hadFile {
				s.mu.Lock()
				if _, serr := os.Stat(s.filePath); errors.Is(serr, os.ErrNotExist) {
					s.data = storeData{
						Version:   CurrentSchemaVersion,
						Instances: []model.ServerInstance{},
					}
					s.hasFile = false
					s.lastHash = [32]byte{}
				}
				s.mu.Unlock()
			}
		}
		return
	}
	sum := sha256.Sum256(raw)

	s.mu.RLock()
	unchanged := s.hasFile && sum == s.lastHash
	s.mu.RUnlock()
	if unchanged {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasFile && sum == s.lastHash {
		return
	}
	var parsed storeData
	if json.Unmarshal(raw, &parsed) != nil {
		return
	}
	if parsed.Instances == nil {
		parsed.Instances = []model.ServerInstance{}
	}
	if parsed.Version > CurrentSchemaVersion {
		s.newerSchemaVersion = parsed.Version
	} else {
		s.newerSchemaVersion = 0
		if parsed.Version < CurrentSchemaVersion {
			migrateStoreData(&parsed)
		}
	}
	s.data = parsed
	s.lastHash = sum
	s.hasFile = true
}

func (s *Store) withWriteLock(fn func() error) error {
	if s.readOnly {
		return errors.New("store is read-only")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fl, err := safefs.AcquireFileLock(context.Background(), s.filePath+".lock", s.effectiveLockTimeout())
	if err != nil {
		return err
	}
	defer func() { _ = fl.Unlock() }()
	if lerr := s.loadFromDiskLocked(false); lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
		return lerr
	}
	if s.newerSchemaVersion > CurrentSchemaVersion {
		return fmt.Errorf("%w: instances.json version %d exceeds supported %d", ErrUnsupportedSchema, s.newerSchemaVersion, CurrentSchemaVersion)
	}
	return fn()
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
	s.lastHash = sha256.Sum256(raw)
	s.hasFile = true
	return nil
}

// List returns a copy of all configured server instances.
func (s *Store) List() []model.ServerInstance {
	s.reloadIfChanged()
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.ServerInstance, len(s.data.Instances))
	copy(out, s.data.Instances)
	return out
}

// ListByProfile returns server instances owned by profileID (or all instances if profileID is empty).
func (s *Store) ListByProfile(profileID string) []model.ServerInstance {
	s.reloadIfChanged()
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
	return s.withWriteLock(func() error {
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
	})
}

// ReassignProfileServers moves all server instances from fromProfileID to toProfileID without deleting disk files.
func (s *Store) ReassignProfileServers(fromProfileID, toProfileID string) (int, error) {
	fromID := strings.TrimSpace(fromProfileID)
	toID := strings.TrimSpace(toProfileID)
	if fromID == "" || toID == "" || fromID == toID {
		return 0, nil
	}
	count := 0
	err := s.withWriteLock(func() error {
		for i := range s.data.Instances {
			if s.data.Instances[i].ProfileID == fromID {
				s.data.Instances[i].ProfileID = toID
				count++
			}
		}
		if count == 0 {
			return nil
		}
		return s.saveLocked()
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}

// CountByProfile returns a map of profileID to number of managed servers.
func (s *Store) CountByProfile() map[string]int {
	s.reloadIfChanged()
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
	s.reloadIfChanged()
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
	err := s.withWriteLock(func() error {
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
		return s.saveLocked()
	})
	if err != nil {
		return model.ServerInstance{}, err
	}
	return inst, nil
}

// Update replaces an existing instance by ID.
func (s *Store) Update(inst model.ServerInstance) error {
	return s.withWriteLock(func() error {
		for i := range s.data.Instances {
			if s.data.Instances[i].ID == inst.ID {
				sanitizeInstance(&inst)
				s.data.Instances[i] = inst
				return s.saveLocked()
			}
		}
		return fmt.Errorf("servidor no encontrado: %s", inst.ID)
	})
}

// Delete removes an instance profile from the store (does not delete files unless caller asks).
func (s *Store) Delete(id string) error {
	return s.withWriteLock(func() error {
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
	})
}

// Restore re-inserts a previously deleted ServerInstance preserving its original ID.
func (s *Store) Restore(inst model.ServerInstance) error {
	return s.withWriteLock(func() error {
		for _, existing := range s.data.Instances {
			if existing.ID == inst.ID {
				return nil
			}
		}
		sanitizeInstance(&inst)
		s.data.Instances = append(s.data.Instances, inst)
		return s.saveLocked()
	})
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
