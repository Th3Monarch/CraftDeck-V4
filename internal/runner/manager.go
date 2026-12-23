package runner

import (
	"bufio"
	"context"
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

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/java"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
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
	leaseLock   *safefs.FileLock
	leasePath   string
}

// Manager supervises multiple Minecraft server processes concurrently.
type Manager struct {
	mu           sync.RWMutex
	servers      map[string]*runningServer
	starting     map[string]bool
	cb           EventCallbacks
	windowHidden atomic.Bool
	leaseDir     string
	runtimesDir  string
	ownerApp     string
	inspector    ProcessInspector
}

// SetRuntimesDir isolates managed Java runtime discovery during server launch
// so Options.DataDir controls the runtime directory instead of global CRAFTDECK_HOME.
func (m *Manager) SetRuntimesDir(dir string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runtimesDir = strings.TrimSpace(dir)
}

// RuntimesDir returns the configured managed Java runtimes directory (empty means global default).
func (m *Manager) RuntimesDir() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.runtimesDir
}

// SetLeaseConfig enables cross-process exclusive ServerLease locks and metadata files.
func (m *Manager) SetLeaseConfig(leaseDir, ownerApp string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.leaseDir = strings.TrimSpace(leaseDir)
	if strings.TrimSpace(ownerApp) != "" {
		m.ownerApp = strings.TrimSpace(ownerApp)
	}
}

// SetProcessInspector overrides OS process inspection (primarily for unit tests).
func (m *Manager) SetProcessInspector(insp ProcessInspector) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if insp == nil {
		m.inspector = gopsutilInspector{}
		return
	}
	m.inspector = insp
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
		servers:   make(map[string]*runningServer),
		starting:  make(map[string]bool),
		cb:        cb,
		ownerApp:  "core",
		inspector: gopsutilInspector{},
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
	if m.starting == nil {
		m.starting = make(map[string]bool)
	}
	if m.starting[inst.ID] {
		m.mu.Unlock()
		return ErrAlreadyRunning
	}
	if existing, ok := m.servers[inst.ID]; ok {
		existing.mu.RLock()
		isRunning := existing.running
		existing.mu.RUnlock()
		if isRunning {
			m.mu.Unlock()
			return ErrAlreadyRunning
		}
	}
	m.starting[inst.ID] = true
	leaseDir := m.leaseDir
	runtimesDir := m.runtimesDir
	ownerApp := m.ownerApp
	insp := m.inspector
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.starting, inst.ID)
		m.mu.Unlock()
	}()

	var (
		acquiredLock *safefs.FileLock
		leasePath    string
		canonDir     = canonicalServerDir(inst.Dir)
	)
	if leaseDir != "" && canonDir != "" {
		fl, lerr := safefs.TryAcquireFileLock(dirLockPath(leaseDir, canonDir))
		if lerr != nil {
			if errors.Is(lerr, safefs.ErrLockBusy) {
				return fmt.Errorf("%w: administrado por otra instancia de CraftDeck", ErrAlreadyRunning)
			}
			return fmt.Errorf("no se pudo adquirir bloqueo del servidor: %w", lerr)
		}
		acquiredLock = fl
		if existingPath, existingLease, ok := findMatchingLease(leaseDir, inst.ID, canonDir); ok {
			if snap, alive := insp.Inspect(existingLease.JavaPID); alive &&
				VerifyProcessIdentity(snap, existingLease.JavaCreateTimeMs, existingLease.JavaExe, existingLease.CmdlineHash) {
				_ = acquiredLock.Unlock()
				return fmt.Errorf("%w: proceso Java activo (PID %d)", ErrAlreadyRunning, existingLease.JavaPID)
			}
			_ = os.Remove(existingPath)
		}
		leasePath = leaseFilePath(leaseDir, inst.ID)
	}
	unlockOnErr := func() {
		if acquiredLock != nil {
			_ = acquiredLock.Unlock()
			acquiredLock = nil
		}
	}

	if _, err := os.Stat(inst.Dir); err != nil {
		unlockOnErr()
		return errors.New("la carpeta del servidor no existe")
	}

	// Require explicit EULA acceptance (never silently overwrite eula.txt to eula=true).
	eulaOK, eulaErr := IsEULAAccepted(inst.Dir)
	if eulaErr != nil {
		unlockOnErr()
		return fmt.Errorf("error verificando eula.txt: %w", eulaErr)
	}
	if !eulaOK {
		unlockOnErr()
		return ErrEULANotAccepted
	}

	// Validate launch mode, jar/args file containment (no symlinks), and custom JVM args before exec.
	validatedInst, lerr := ValidateLaunchInstance(inst)
	if lerr != nil {
		unlockOnErr()
		return fmt.Errorf("configuración de lanzamiento inválida: %w", lerr)
	}
	inst = validatedInst

	javaCheck := checkJavaForLaunch(inst.MCVersion, inst.JavaPath, runtimesDir)
	if javaCheck.SelectedPath == "" {
		unlockOnErr()
		return errors.New("no se encontró Java instalado en el sistema")
	}

	args := BuildJVMArgsWithExtra(inst, extraArgs)
	cmd := exec.Command(javaCheck.SelectedPath, args...)
	cmd.Dir = inst.Dir
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "TERM=dumb")
	configureServerCmd(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		unlockOnErr()
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		unlockOnErr()
		return err
	}
	cmd.Stderr = cmd.Stdout

	if err := cmd.Start(); err != nil {
		unlockOnErr()
		return fmt.Errorf("error al iniciar Java: %w", err)
	}

	proc, _ := process.NewProcess(int32(cmd.Process.Pid))
	startedAt := time.Now()
	if leasePath != "" {
		javaPID := int32(cmd.Process.Pid)
		javaSnap, _ := insp.Inspect(javaPID)
		ownerSnap, _ := insp.Inspect(int32(os.Getpid()))
		createMs := javaSnap.CreateTimeMs
		if createMs <= 0 {
			createMs = startedAt.UnixMilli()
		}
		exe := javaSnap.Exe
		if exe == "" {
			exe = javaCheck.SelectedPath
		}
		cmdHash := ""
		if javaSnap.Cmdline != "" {
			cmdHash = sha256Hex(javaSnap.Cmdline)
		}
		_ = writeLeaseAtomic(leasePath, ServerLease{
			SchemaVersion:     LeaseSchemaVersion,
			ServerID:          inst.ID,
			CanonicalDir:      canonDir,
			OwnerApp:          ownerApp,
			OwnerPID:          int32(os.Getpid()),
			OwnerCreateTimeMs: ownerSnap.CreateTimeMs,
			JavaPID:           javaPID,
			JavaCreateTimeMs:  createMs,
			JavaExe:           exe,
			CmdlineHash:       cmdHash,
			StartedAt:         startedAt.UTC().Format(time.RFC3339),
			LogFile:           filepath.Join(inst.Dir, "logs", "latest.log"),
		})
	}

	rs := &runningServer{
		instance:  inst,
		cmd:       cmd,
		stdin:     stdin,
		proc:      proc,
		running:   true,
		startedAt: startedAt,
		players:   make(map[string]bool),
		console:   NewConsoleBuffer(5000),
		doneCh:    make(chan struct{}),
		leaseLock: acquiredLock,
		leasePath: leasePath,
	}
	m.mu.Lock()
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
	leasePath := rs.leasePath
	leaseLock := rs.leaseLock
	rs.leaseLock = nil
	rs.mu.Unlock()
	if leasePath != "" {
		_ = os.Remove(leasePath)
	}
	if leaseLock != nil {
		_ = leaseLock.Unlock()
	}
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

func checkJavaForLaunch(mcVersion, preferredPath, runtimesDir string) model.JavaCheckResult {
	if runtimesDir != "" {
		return java.CheckCompatibilityIn(mcVersion, preferredPath, runtimesDir)
	}
	return java.CheckCompatibility(mcVersion, preferredPath)
}

// Stop requests a graceful shutdown ("stop" command) with a 30s timeout, or kills immediately if force is true.
func (m *Manager) Stop(serverID string, force bool) error {
	return m.StopContext(context.Background(), serverID, force)
}

// StopContext requests a graceful shutdown respecting ctx cancellation/deadlines.
func (m *Manager) StopContext(ctx context.Context, serverID string, force bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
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
		select {
		case <-doneCh:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	_ = m.SendCommand(serverID, "stop")

	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	select {
	case <-doneCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-doneCh:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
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
	_ = m.StopAllContext(context.Background())
}

// StopAllContext gracefully stops every running server while respecting ctx cancellation/deadlines.
func (m *Manager) StopAllContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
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
	if len(ids) == 0 {
		return ctx.Err()
	}

	done := make(chan struct{})
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(sid string) {
			defer wg.Done()
			_ = m.StopContext(ctx, sid, false)
		}(id)
	}
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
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
	return m.ObserveStatus(serverID, "", allocMB).ServerStatus
}

// ObserveStatus reports live status plus cross-process ownership using ServerLease
// and multi-factor OS process verification (never PID alone).
func (m *Manager) ObserveStatus(serverID, serverDir string, allocMB int) ObservedStatus {
	if rs, ok := m.getRunning(serverID); ok {
		st := m.buildStatus(rs)
		if st.Running {
			m.mu.RLock()
			owner := m.ownerApp
			m.mu.RUnlock()
			return ObservedStatus{
				ServerStatus: st,
				Ownership:    OwnerManaged,
				OwnerApp:     owner,
			}
		}
		return ObservedStatus{
			ServerStatus: st,
			Ownership:    OwnerStopped,
		}
	}

	m.mu.RLock()
	leaseDir := m.leaseDir
	insp := m.inspector
	m.mu.RUnlock()

	if leaseDir != "" {
		canonDir := canonicalServerDir(serverDir)
		if lp, lease, ok := findMatchingLease(leaseDir, serverID, canonDir); ok {
			lockDir := lease.CanonicalDir
			if lockDir == "" {
				lockDir = canonDir
			}
			snap, alive := insp.Inspect(lease.JavaPID)
			if alive && VerifyProcessIdentity(snap, lease.JavaCreateTimeMs, lease.JavaExe, lease.CmdlineHash) {
				ownership := OwnerOrphaned
				if lockDir != "" {
					if fl, lerr := safefs.TryAcquireFileLock(dirLockPath(leaseDir, lockDir)); errors.Is(lerr, safefs.ErrLockBusy) {
						ownership = OwnerExternal
					} else if fl != nil {
						_ = fl.Unlock()
					}
				}
				uptime := int64(0)
				uptimeDisp := "-"
				if started, perr := time.Parse(time.RFC3339, lease.StartedAt); perr == nil {
					uptime = int64(time.Since(started).Seconds())
					if uptime < 0 {
						uptime = 0
					}
					uptimeDisp = formatUptime(uptime)
				}
				return ObservedStatus{
					ServerStatus: model.ServerStatus{
						ServerID:      serverID,
						Running:       true,
						PID:           lease.JavaPID,
						UptimeSec:     uptime,
						UptimeDisplay: uptimeDisp,
						CPUPercent:    snap.CPUPercent,
						MemoryUsedMB:  float64(snap.MemoryRSSBytes) / (1024 * 1024),
						MemoryAllocMB: allocMB,
						Players:       []string{},
					},
					Ownership: ownership,
					OwnerApp:  lease.OwnerApp,
				}
			}
			// Stale lease: remove only if no live controller holds the directory lock.
			if lockDir != "" {
				if fl, lerr := safefs.TryAcquireFileLock(dirLockPath(leaseDir, lockDir)); lerr == nil {
					_ = os.Remove(lp)
					_ = fl.Unlock()
				}
			} else {
				_ = os.Remove(lp)
			}
		}
	}

	return ObservedStatus{
		ServerStatus: model.ServerStatus{
			ServerID:      serverID,
			Running:       false,
			UptimeDisplay: "-",
			MemoryAllocMB: allocMB,
			Players:       []string{},
		},
		Ownership: OwnerStopped,
	}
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
