package runner

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shirou/gopsutil/v4/process"

	"minecraft-server-manager/internal/java"
	"minecraft-server-manager/internal/model"
	"minecraft-server-manager/internal/safefs"
)

// EULARequiredPrefix marks errors returned when a server cannot start because eula.txt is not accepted.
const EULARequiredPrefix = "EULA_REQUIRED:"

// ErrEULANotAccepted is returned by Start/StartWithExtraArgs when eula.txt is missing or not explicitly set to eula=true.
var ErrEULANotAccepted = errors.New(EULARequiredPrefix + " debes aceptar el EULA de Minecraft (https://aka.ms/MinecraftEULA) antes de iniciar el servidor")

// IsEULAAccepted checks serverDir/eula.txt safely (without following symlinks or matching comments).
func IsEULAAccepted(serverDir string) (bool, error) {
	if _, err := safefs.CheckNoSymlinkPath(serverDir, "eula.txt"); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(serverDir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	raw, err := root.ReadFile("eula.txt")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	accepted := false
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(key), "eula") {
			accepted = strings.EqualFold(strings.TrimSpace(val), "true")
		}
	}
	return accepted, nil
}

// WriteEULAAccepted records explicit user acceptance of the Minecraft EULA in serverDir/eula.txt
// without following symlinks and using atomic replacement inside os.Root.
func WriteEULAAccepted(serverDir string) error {
	if _, err := safefs.CheckNoSymlinkPath(serverDir, "eula.txt"); err != nil {
		return err
	}
	root, err := os.OpenRoot(serverDir)
	if err != nil {
		return err
	}
	defer root.Close()
	content := "# EULA accepted explicitly by user via CraftDeck\n# https://aka.ms/MinecraftEULA\neula=true\n"
	_, err = safefs.WriteFileAtomicInRoot(root, "eula.txt", strings.NewReader(content), 4096, 0o644)
	return err
}

// EventCallbacks decouples runner from Wails runtime for easy unit testing.
type EventCallbacks struct {
	OnConsole func(model.ConsoleEvent)
	OnStatus  func(model.ServerStatus)
	OnExit    func(serverID string, intentional bool, exitErr error)
}

type runningServer struct {
	mu          sync.RWMutex
	instance    model.ServerInstance
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	proc        *process.Process
	running     bool
	stopping    bool
	intentional bool
	startedAt   time.Time
	players     map[string]bool
	console     *ConsoleBuffer
	exitMessage string
	doneCh      chan struct{}
}

// Manager supervises multiple Minecraft server processes concurrently.
type Manager struct {
	mu           sync.RWMutex
	servers      map[string]*runningServer
	cb           EventCallbacks
	windowHidden atomic.Bool
}

// SetWindowHidden throttles background telemetry polling when minimized to System Tray to save CPU & battery.
func (m *Manager) SetWindowHidden(hidden bool) {
	m.windowHidden.Store(hidden)
}

// Forget removes a stopped server's in-memory entry and console buffer to prevent memory leaks on deletion.
func (m *Manager) Forget(serverID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rs, ok := m.servers[serverID]; ok {
		rs.mu.RLock()
		isRunning := rs.running
		rs.mu.RUnlock()
		if !isRunning {
			delete(m.servers, serverID)
		}
	}
}

// NewManager creates a multi-instance process manager.
func NewManager(cb EventCallbacks) *Manager {
	return &Manager{
		servers: make(map[string]*runningServer),
		cb:      cb,
	}
}

// BuildJVMArgs produces the JVM argument slice based on memory, preset, and launch mode.
func BuildJVMArgs(inst model.ServerInstance) []string {
	return BuildJVMArgsWithExtra(inst, nil)
}

// BuildJVMArgsWithExtra prepends validated extra JVM flags (e.g. Geyser NetherNet properties) before -jar/@argsFile.
func BuildJVMArgsWithExtra(inst model.ServerInstance, extraArgs []string) []string {
	mem := inst.MemoryMB
	if mem < 512 {
		mem = 2048
	}
	memFlagMax := fmt.Sprintf("-Xmx%dM", mem)
	memFlagMin := fmt.Sprintf("-Xms%dM", mem)

	var args []string
	switch inst.JvmPreset {
	case "aikar":
		// Aikar's recommended G1GC flags for Paper/Purpur
		args = []string{
			memFlagMin, memFlagMax,
			"-XX:+UseG1GC",
			"-XX:+ParallelRefProcEnabled",
			"-XX:MaxGCPauseMillis=200",
			"-XX:+UnlockExperimentalVMOptions",
			"-XX:+DisableExplicitGC",
			"-XX:+AlwaysPreTouch",
			"-XX:G1NewSizePercent=30",
			"-XX:G1MaxNewSizePercent=40",
			"-XX:G1HeapRegionSize=8M",
			"-XX:G1ReservePercent=20",
			"-XX:G1HeapWastePercent=5",
			"-XX:G1MixedGCCountTarget=4",
			"-XX:InitiatingHeapOccupancyPercent=15",
			"-XX:G1MixedGCLiveThresholdPercent=90",
			"-XX:G1RSetUpdatingPauseTimePercent=5",
			"-XX:SurvivorRatio=32",
			"-XX:+PerfDisableSharedMem",
			"-XX:MaxTenuringThreshold=1",
		}
	case "custom":
		if parsed, err := model.ParseAndValidateCustomArgs(inst.CustomArgs); err == nil && len(parsed) > 0 {
			args = parsed
		} else {
			args = []string{memFlagMax}
		}
	default:
		args = []string{memFlagMax}
	}

	if len(extraArgs) > 0 {
		overrideKeys := make(map[string]bool, len(extraArgs))
		cleaned := make([]string, 0, len(extraArgs))
		for _, flag := range extraArgs {
			f := strings.TrimSpace(flag)
			if f == "" {
				continue
			}
			if strings.HasPrefix(f, "-D") {
				if eq := strings.IndexByte(f, '='); eq > 2 {
					overrideKeys[f[:eq]] = true
				}
			}
			cleaned = append(cleaned, f)
		}
		if len(overrideKeys) > 0 {
			dedup := make([]string, 0, len(args))
			for _, existing := range args {
				if strings.HasPrefix(existing, "-D") {
					if eq := strings.IndexByte(existing, '='); eq > 2 && overrideKeys[existing[:eq]] {
						continue
					}
				}
				dedup = append(dedup, existing)
			}
			args = dedup
		}
		// Deduplicate within extraArgs itself (last wins) while keeping every flag strictly before -jar / @argsFile.
		seenExtra := make(map[string]int, len(cleaned))
		for _, f := range cleaned {
			key := f
			if strings.HasPrefix(f, "-D") {
				if eq := strings.IndexByte(f, '='); eq > 2 {
					key = f[:eq]
				}
			}
			if idx, exists := seenExtra[key]; exists {
				args[idx] = f
				continue
			}
			seenExtra[key] = len(args)
			args = append(args, f)
		}
	}

	if inst.LaunchMode == model.LaunchModeArgsFile && inst.ArgsFile != "" {
		argsFile := inst.ArgsFile
		// Automatically translate win_args.txt <-> unix_args.txt when a server is moved between Windows and Linux
		if runtime.GOOS != "windows" && strings.EqualFold(filepath.Base(argsFile), "win_args.txt") {
			candidate := filepath.Join(filepath.Dir(argsFile), "unix_args.txt")
			if safeCand, err := model.ValidateLaunchFilePath(inst.Dir, candidate, ".txt", true); err == nil {
				argsFile = safeCand
			}
		} else if runtime.GOOS == "windows" && strings.EqualFold(filepath.Base(argsFile), "unix_args.txt") {
			candidate := filepath.Join(filepath.Dir(argsFile), "win_args.txt")
			if safeCand, err := model.ValidateLaunchFilePath(inst.Dir, candidate, ".txt", true); err == nil {
				argsFile = safeCand
			}
		}
		args = append(args, "@"+argsFile, "nogui")
	} else {
		args = append(args, "-jar", inst.JarFile, "nogui")
	}
	return args
}

// ValidateLaunchInstance validates LaunchMode, JarFile/ArgsFile (contained, regular, no symlinks),
// and CustomArgs before starting the Java process.
func ValidateLaunchInstance(inst model.ServerInstance) (model.ServerInstance, error) {
	if err := model.ValidateLaunchMode(inst.LaunchMode); err != nil {
		return inst, err
	}
	if inst.JvmPreset == "custom" {
		if _, err := model.ParseAndValidateCustomArgs(inst.CustomArgs); err != nil {
			return inst, err
		}
	}
	if inst.LaunchMode == model.LaunchModeArgsFile {
		safeArgs, err := model.ValidateLaunchFilePath(inst.Dir, inst.ArgsFile, ".txt", true)
		if err != nil {
			return inst, err
		}
		inst.ArgsFile = safeArgs
		if runtime.GOOS != "windows" && strings.EqualFold(filepath.Base(safeArgs), "win_args.txt") {
			candidate := filepath.Join(filepath.Dir(safeArgs), "unix_args.txt")
			if safeCand, cerr := model.ValidateLaunchFilePath(inst.Dir, candidate, ".txt", true); cerr == nil {
				inst.ArgsFile = safeCand
			}
		} else if runtime.GOOS == "windows" && strings.EqualFold(filepath.Base(safeArgs), "unix_args.txt") {
			candidate := filepath.Join(filepath.Dir(safeArgs), "win_args.txt")
			if safeCand, cerr := model.ValidateLaunchFilePath(inst.Dir, candidate, ".txt", true); cerr == nil {
				inst.ArgsFile = safeCand
			}
		}
	} else {
		safeJar, err := model.ValidateLaunchFilePath(inst.Dir, inst.JarFile, ".jar", true)
		if err != nil {
			return inst, err
		}
		inst.JarFile = safeJar
	}
	return inst, nil
}

// Start launches a Minecraft server instance.
func (m *Manager) Start(inst model.ServerInstance) error {
	return m.StartWithExtraArgs(inst, nil)
}

// StartWithExtraArgs launches a Minecraft server instance with optional extra JVM flags (e.g. Geyser properties).
func (m *Manager) StartWithExtraArgs(inst model.ServerInstance, extraArgs []string) error {
	m.mu.Lock()
	if existing, ok := m.servers[inst.ID]; ok {
		existing.mu.RLock()
		isRunning := existing.running
		existing.mu.RUnlock()
		if isRunning {
			m.mu.Unlock()
			return errors.New("el servidor ya está en ejecución")
		}
	}

	if _, err := os.Stat(inst.Dir); err != nil {
		m.mu.Unlock()
		return errors.New("la carpeta del servidor no existe")
	}

	// Require explicit EULA acceptance (never silently overwrite eula.txt to eula=true).
	eulaOK, eulaErr := IsEULAAccepted(inst.Dir)
	if eulaErr != nil {
		m.mu.Unlock()
		return fmt.Errorf("error verificando eula.txt: %w", eulaErr)
	}
	if !eulaOK {
		m.mu.Unlock()
		return ErrEULANotAccepted
	}

	// Validate launch mode, jar/args file containment (no symlinks), and custom JVM args before exec.
	validatedInst, lerr := ValidateLaunchInstance(inst)
	if lerr != nil {
		m.mu.Unlock()
		return fmt.Errorf("configuración de lanzamiento inválida: %w", lerr)
	}
	inst = validatedInst

	javaCheck := java.CheckCompatibility(inst.MCVersion, inst.JavaPath)
	if javaCheck.SelectedPath == "" {
		m.mu.Unlock()
		return errors.New("no se encontró Java instalado en el sistema")
	}

	args := BuildJVMArgsWithExtra(inst, extraArgs)
	cmd := exec.Command(javaCheck.SelectedPath, args...)
	cmd.Dir = inst.Dir
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "TERM=dumb")
	configureServerCmd(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("error al iniciar Java: %w", err)
	}

	proc, _ := process.NewProcess(int32(cmd.Process.Pid))

	rs := &runningServer{
		instance:  inst,
		cmd:       cmd,
		stdin:     stdin,
		proc:      proc,
		running:   true,
		startedAt: time.Now(),
		players:   make(map[string]bool),
		console:   NewConsoleBuffer(5000),
		doneCh:    make(chan struct{}),
	}
	m.servers[inst.ID] = rs
	m.mu.Unlock()

	startLine := rs.console.Append(fmt.Sprintf("Iniciando %s (%s %s) con Java %d...", inst.Name, inst.Type, inst.MCVersion, javaCheck.SelectedMajor), "info")
	m.emitConsole(inst.ID, []model.ConsoleLine{startLine})
	m.emitStatus(m.buildStatus(rs))

	go m.readLoop(rs, stdout)
	go m.metricsLoop(rs)

	return nil
}

const (
	maxTrackedPlayers    = 256
	playerStatusThrottle = 500 * time.Millisecond
)

func (m *Manager) readLoop(rs *runningServer, r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	var lastPlayerEmit time.Time

	for scanner.Scan() {
		text := CleanConsoleLine(scanner.Text())
		if strings.TrimSpace(text) == "" {
			continue
		}
		line := rs.console.Append(text, "")

		playerChanged := false
		if name, joined, ok := ParsePlayerEvent(text); ok {
			rs.mu.Lock()
			if joined {
				if rs.players[name] || len(rs.players) < maxTrackedPlayers {
					rs.players[name] = true
					playerChanged = true
				}
			} else if rs.players[name] {
				delete(rs.players, name)
				playerChanged = true
			}
			rs.mu.Unlock()
		}

		m.emitConsole(rs.instance.ID, []model.ConsoleLine{line})
		if playerChanged && time.Since(lastPlayerEmit) >= playerStatusThrottle {
			lastPlayerEmit = time.Now()
			m.emitStatus(m.buildStatus(rs))
		}
	}

	waitErr := rs.cmd.Wait()
	rs.mu.Lock()
	rs.running = false
	rs.stopping = false
	intentional := rs.intentional
	rs.players = make(map[string]bool)
	if waitErr != nil {
		rs.exitMessage = fmt.Sprintf("Proceso finalizado (%v)", waitErr)
	} else {
		rs.exitMessage = "Servidor detenido correctamente"
	}
	exitMsg := rs.exitMessage
	rs.mu.Unlock()
	close(rs.doneCh)

	endLine := rs.console.Append(exitMsg, "info")
	m.emitConsole(rs.instance.ID, []model.ConsoleLine{endLine})
	m.emitStatus(m.buildStatus(rs))
	if m.cb.OnExit != nil {
		go m.cb.OnExit(rs.instance.ID, intentional, waitErr)
	}
}

func (m *Manager) metricsLoop(rs *runningServer) {
	const activeInterval = 2 * time.Second
	const hiddenInterval = 15 * time.Second

	curInterval := activeInterval
	if m.windowHidden.Load() {
		curInterval = hiddenInterval
	}
	ticker := time.NewTicker(curInterval)
	defer ticker.Stop()

	for {
		select {
		case <-rs.doneCh:
			return
		case <-ticker.C:
			desired := activeInterval
			if m.windowHidden.Load() {
				desired = hiddenInterval
			}
			if desired != curInterval {
				curInterval = desired
				ticker.Reset(curInterval)
			}
			m.emitStatus(m.buildStatus(rs))
		}
	}
}

// Stop requests a graceful shutdown ("stop" command) with a 30s timeout, or kills immediately if force is true.
func (m *Manager) Stop(serverID string, force bool) error {
	rs, ok := m.getRunning(serverID)
	if !ok {
		return errors.New("el servidor no está en ejecución")
	}

	rs.mu.Lock()
	if !rs.running {
		rs.mu.Unlock()
		return errors.New("el servidor no está en ejecución")
	}
	rs.stopping = true
	rs.intentional = true
	doneCh := rs.doneCh
	cmd := rs.cmd
	rs.mu.Unlock()

	m.emitStatus(m.buildStatus(rs))

	if force {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-doneCh
		return nil
	}

	_ = m.SendCommand(serverID, "stop")

	select {
	case <-doneCh:
		return nil
	case <-time.After(30 * time.Second):
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		<-doneCh
		return nil
	}
}

// Restart cleanly stops and restarts a server.
func (m *Manager) Restart(inst model.ServerInstance) error {
	return m.RestartWithExtraArgs(inst, nil)
}

// RestartWithExtraArgs cleanly stops and restarts a server with optional extra JVM flags.
func (m *Manager) RestartWithExtraArgs(inst model.ServerInstance, extraArgs []string) error {
	if m.IsRunning(inst.ID) {
		if err := m.Stop(inst.ID, false); err != nil {
			return err
		}
		time.Sleep(800 * time.Millisecond)
	}
	return m.StartWithExtraArgs(inst, extraArgs)
}

// StopAll gracefully stops every running server (called on application exit).
func (m *Manager) StopAll() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.servers))
	for id, rs := range m.servers {
		rs.mu.RLock()
		if rs.running {
			ids = append(ids, id)
		}
		rs.mu.RUnlock()
	}
	m.mu.RUnlock()

	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(sid string) {
			defer wg.Done()
			_ = m.Stop(sid, false)
		}(id)
	}
	wg.Wait()
}

// SendCommand writes a single-line command to a running server's stdin.
func (m *Manager) SendCommand(serverID, command string) error {
	if strings.ContainsAny(command, "\r\n\x00") {
		return errors.New("comando inválido: no se permiten saltos de línea ni caracteres de control")
	}
	clean := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(command), "/"))
	if clean == "" {
		return errors.New("comando vacío")
	}
	rs, ok := m.getRunning(serverID)
	if !ok {
		return errors.New("el servidor no está en ejecución")
	}

	rs.mu.Lock()
	if !rs.running || rs.stdin == nil {
		rs.mu.Unlock()
		return errors.New("el servidor no está en ejecución")
	}
	_, err := io.WriteString(rs.stdin, clean+"\n")
	rs.mu.Unlock()
	if err != nil {
		return fmt.Errorf("no se pudo enviar el comando: %w", err)
	}

	cmdLine := rs.console.Append("> "+clean, "command")
	m.emitConsole(serverID, []model.ConsoleLine{cmdLine})
	return nil
}

// HasRunningServers reports whether at least one server instance is currently running.
func (m *Manager) HasRunningServers() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, rs := range m.servers {
		rs.mu.RLock()
		r := rs.running
		rs.mu.RUnlock()
		if r {
			return true
		}
	}
	return false
}

// IsRunning returns whether a specific server instance is currently alive.
func (m *Manager) IsRunning(serverID string) bool {
	rs, ok := m.getRunning(serverID)
	if !ok {
		return false
	}
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	return rs.running
}

// GetStatus returns current live metrics and status for a server.
func (m *Manager) GetStatus(serverID string, allocMB int) model.ServerStatus {
	rs, ok := m.getRunning(serverID)
	if !ok {
		return model.ServerStatus{
			ServerID:      serverID,
			Running:       false,
			UptimeDisplay: "-",
			MemoryAllocMB: allocMB,
			Players:       []string{},
		}
	}
	return m.buildStatus(rs)
}

// GetConsoleLines returns buffered console lines for a server.
func (m *Manager) GetConsoleLines(serverID string) []model.ConsoleLine {
	rs, ok := m.getRunning(serverID)
	if !ok {
		return []model.ConsoleLine{}
	}
	return rs.console.All()
}

// ClearConsole clears the console buffer for a server.
func (m *Manager) ClearConsole(serverID string) {
	if rs, ok := m.getRunning(serverID); ok {
		rs.console.Clear()
	}
}

func (m *Manager) getRunning(serverID string) (*runningServer, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rs, ok := m.servers[serverID]
	return rs, ok
}

func (m *Manager) buildStatus(rs *runningServer) model.ServerStatus {
	rs.mu.RLock()
	running := rs.running
	stopping := rs.stopping
	startedAt := rs.startedAt
	allocMB := rs.instance.MemoryMB
	exitMsg := rs.exitMessage
	proc := rs.proc
	players := make([]string, 0, len(rs.players))
	for p := range rs.players {
		players = append(players, p)
	}
	rs.mu.RUnlock()

	sort.Strings(players)

	st := model.ServerStatus{
		ServerID:      rs.instance.ID,
		Running:       running,
		Stopping:      stopping,
		MemoryAllocMB: allocMB,
		Players:       players,
		PlayerCount:   len(players),
		ExitMessage:   exitMsg,
		UptimeDisplay: "-",
	}

	if running {
		uptime := int64(time.Since(startedAt).Seconds())
		if uptime < 0 {
			uptime = 0
		}
		st.UptimeSec = uptime
		st.UptimeDisplay = formatUptime(uptime)

		if proc != nil {
			st.PID = proc.Pid
			if cpuPct, err := proc.CPUPercent(); err == nil {
				st.CPUPercent = cpuPct
			}
			if memInfo, err := proc.MemoryInfo(); err == nil && memInfo != nil {
				st.MemoryUsedMB = float64(memInfo.RSS) / (1024 * 1024)
			}
		}
	}

	return st
}

func (m *Manager) emitConsole(serverID string, lines []model.ConsoleLine) {
	if m.cb.OnConsole != nil && len(lines) > 0 {
		m.cb.OnConsole(model.ConsoleEvent{
			ServerID: serverID,
			Lines:    lines,
		})
	}
}

func (m *Manager) emitStatus(status model.ServerStatus) {
	if m.cb.OnStatus != nil {
		m.cb.OnStatus(status)
	}
}

func formatUptime(sec int64) string {
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}
