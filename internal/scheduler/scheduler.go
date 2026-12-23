package scheduler

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/backup"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

const (
	ColorGreen = 0x22C55E
	ColorBlue  = 0x3B82F6
	ColorAmber = 0xF59E0B
	ColorRed   = 0xEF4444
)

// Hooks decouple the scheduler from concrete store/runner implementations for easy testing.
type Hooks struct {
	ListServers   func() []model.ServerInstance
	GetServer     func(id string) (model.ServerInstance, bool)
	IsRunning     func(id string) bool
	StartServer   func(id string) error
	CreateBackup  func(id string) (model.BackupInfo, error)
	NotifyUI      func(level, message string)
}

// Service runs periodic backup tasks with retention pruning, crash auto-restart with loop guard,
// and asynchronous Discord webhook notifications.
type Service struct {
	hooks Hooks

	mu          sync.Mutex
	stopCh      chan struct{}
	lastBackup  map[string]time.Time
	crashTimes  map[string][]time.Time
	startedOnce bool
}

// New creates a new automation scheduler.
func New(hooks Hooks) *Service {
	return &Service{
		hooks:      hooks,
		stopCh:     make(chan struct{}),
		lastBackup: make(map[string]time.Time),
		crashTimes: make(map[string][]time.Time),
	}
}

// Start begins the background 30-second automation loop.
func (s *Service) Start() {
	s.mu.Lock()
	if s.startedOnce {
		s.mu.Unlock()
		return
	}
	s.startedOnce = true
	s.mu.Unlock()

	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				s.tickScheduledBackups()
			}
		}
	}()
}

// Stop halts background automation timers.
func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

func (s *Service) tickScheduledBackups() {
	if s.hooks.ListServers == nil || s.hooks.CreateBackup == nil {
		return
	}
	now := time.Now()
	for _, inst := range s.hooks.ListServers() {
		intervalMin := inst.Automation.BackupIntervalMinutes
		if intervalMin <= 0 {
			continue
		}
		if s.hooks.IsRunning != nil && !s.hooks.IsRunning(inst.ID) {
			continue
		}

		s.mu.Lock()
		last, exists := s.lastBackup[inst.ID]
		if !exists {
			// Anchor timer when first seen running so it doesn't backup immediately on boot
			s.lastBackup[inst.ID] = now
			s.mu.Unlock()
			continue
		}
		due := now.Sub(last) >= time.Duration(intervalMin)*time.Minute
		if due {
			s.lastBackup[inst.ID] = now
		}
		s.mu.Unlock()

		if due {
			go s.runBackupAndPrune(inst)
		}
	}
}

func discordOpts(cfg model.AutomationConfig) DiscordEmbedOptions {
	return DiscordEmbedOptions{
		Username:  cfg.DiscordUsername,
		AvatarURL: cfg.DiscordAvatarURL,
		ColorHex:  cfg.DiscordColorHex,
	}
}

func (s *Service) runBackupAndPrune(inst model.ServerInstance) {
	info, err := s.hooks.CreateBackup(inst.ID)
	if err != nil {
		return
	}
	if inst.Automation.BackupRetentionCount > 0 {
		PruneBackups(inst.Dir, inst.Automation.BackupRetentionCount)
	}
	if s.hooks.NotifyUI != nil {
		s.hooks.NotifyUI("info", fmt.Sprintf("Backup programado creado para %s (%s)", inst.Name, info.SizeDisplay))
	}
	if inst.Automation.NotifyBackup && inst.Automation.DiscordWebhookURL != "" {
		desc := FormatTemplate(
			inst.Automation.MsgBackup,
			"Archivo: `{file}` ({size})",
			map[string]string{
				"server": inst.Name,
				"file":   info.Name,
				"size":   info.SizeDisplay,
			},
		)
		_ = SendDiscordEmbedCustom(
			context.Background(),
			inst.Automation.DiscordWebhookURL,
			fmt.Sprintf("💾 Backup completado · %s", inst.Name),
			desc,
			ColorBlue,
			discordOpts(inst.Automation),
		)
	}
}

// PruneBackups deletes the oldest backup zip files exceeding keepCount.
func PruneBackups(serverDir string, keepCount int) int {
	if keepCount <= 0 {
		return 0
	}
	list := backup.List(serverDir)
	if len(list) <= keepCount {
		return 0
	}
	removed := 0
	for _, b := range list[keepCount:] {
		if err := backup.Delete(serverDir, b.Name); err == nil {
			removed++
		}
	}
	return removed
}

// OnServerStarted sends an optional Discord notification and anchors the backup timer.
func (s *Service) OnServerStarted(inst model.ServerInstance) {
	s.mu.Lock()
	s.lastBackup[inst.ID] = time.Now()
	s.mu.Unlock()

	if inst.Automation.NotifyStartStop && inst.Automation.DiscordWebhookURL != "" {
		desc := FormatTemplate(
			inst.Automation.MsgStart,
			"Tipo: **{type} {version}** · Puerto: `{port}`",
			map[string]string{
				"server":  inst.Name,
				"type":    string(inst.Type),
				"version": inst.MCVersion,
				"port":    fmt.Sprintf("%d", inst.Port),
			},
		)
		go func() {
			_ = SendDiscordEmbedCustom(
				context.Background(),
				inst.Automation.DiscordWebhookURL,
				fmt.Sprintf("🟢 Servidor iniciado · %s", inst.Name),
				desc,
				ColorGreen,
				discordOpts(inst.Automation),
			)
		}()
	}
}

// OnServerExited handles clean stop notifications or crash auto-restart with anti-loop protection.
func (s *Service) OnServerExited(serverID string, intentional bool, exitErr error) {
	if s.hooks.GetServer == nil {
		return
	}
	inst, ok := s.hooks.GetServer(serverID)
	if !ok {
		return
	}

	if intentional || exitErr == nil {
		if inst.Automation.NotifyStartStop && inst.Automation.DiscordWebhookURL != "" {
			desc := FormatTemplate(
				inst.Automation.MsgStop,
				"El servidor se detuvo correctamente.",
				map[string]string{"server": inst.Name},
			)
			go func() {
				_ = SendDiscordEmbedCustom(
					context.Background(),
					inst.Automation.DiscordWebhookURL,
					fmt.Sprintf("🔴 Servidor detenido · %s", inst.Name),
					desc,
					ColorAmber,
					discordOpts(inst.Automation),
				)
			}()
		}
		return
	}

	// Unexpected crash!
	if inst.Automation.NotifyCrash && inst.Automation.DiscordWebhookURL != "" {
		desc := FormatTemplate(
			inst.Automation.MsgCrash,
			"El proceso terminó inesperadamente: `{error}`",
			map[string]string{
				"server": inst.Name,
				"error":  fmt.Sprintf("%v", exitErr),
			},
		)
		go func() {
			_ = SendDiscordEmbedCustom(
				context.Background(),
				inst.Automation.DiscordWebhookURL,
				fmt.Sprintf("⚠️ Crash detectado · %s", inst.Name),
				desc,
				ColorRed,
				discordOpts(inst.Automation),
			)
		}()
	}

	if !inst.Automation.AutoRestart || s.hooks.StartServer == nil {
		return
	}

	if !s.AllowAutoRestart(serverID, time.Now()) {
		if s.hooks.NotifyUI != nil {
			s.hooks.NotifyUI("warn", fmt.Sprintf("Auto-reinicio pausado para %s (3 crashes en menos de 2 min).", inst.Name))
		}
		return
	}

	if s.hooks.NotifyUI != nil {
		s.hooks.NotifyUI("warn", fmt.Sprintf("%s se cerró inesperadamente. Reiniciando en 5 segundos...", inst.Name))
	}
	go func() {
		select {
		case <-s.stopCh:
			return
		case <-time.After(5 * time.Second):
			_ = s.hooks.StartServer(serverID)
		}
	}()
}

// AllowAutoRestart enforces a crash-loop guard: allows at most 3 restarts inside a rolling 2-minute window.
func (s *Service) AllowAutoRestart(serverID string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	cutoff := now.Add(-2 * time.Minute)
	prev := s.crashTimes[serverID]
	recent := make([]time.Time, 0, len(prev)+1)
	for _, ts := range prev {
		if ts.After(cutoff) {
			recent = append(recent, ts)
		}
	}
	if len(recent) >= 3 {
		s.crashTimes[serverID] = recent
		return false
	}
	recent = append(recent, now)
	s.crashTimes[serverID] = recent
	return true
}
