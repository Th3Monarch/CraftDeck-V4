package model

// ServerType represents a supported Minecraft server loader.
type ServerType string

const (
	TypeVanilla  ServerType = "vanilla"
	TypePaperMC  ServerType = "papermc"
	TypePurpur   ServerType = "purpur"
	TypeFabric   ServerType = "fabric"
	TypeForge    ServerType = "forge"
	TypeNeoForge ServerType = "neoforge"
	TypeUnknown  ServerType = "unknown"
)

// LaunchMode indicates how the server JVM should be started.
type LaunchMode string

const (
	LaunchModeJar      LaunchMode = "jar"
	LaunchModeArgsFile LaunchMode = "args_file"
)

// AutomationConfig controls per-server auto-restart, scheduled backups, and Discord notifications.
type AutomationConfig struct {
	AutoRestart           bool   `json:"autoRestart"`
	BackupIntervalMinutes int    `json:"backupIntervalMinutes"` // 0 = disabled
	BackupRetentionCount  int    `json:"backupRetentionCount"`  // 0 = unlimited
	DiscordWebhookURL     string `json:"discordWebhookUrl"`
	NotifyStartStop       bool   `json:"notifyStartStop"`
	NotifyCrash           bool   `json:"notifyCrash"`
	NotifyBackup          bool   `json:"notifyBackup"`
}

// AppSettings stores global user preferences in %APPDATA%/MinecraftServerManager/settings.json.
type AppSettings struct {
	Language       string `json:"language"`       // "es" | "en"
	Theme          string `json:"theme"`          // "emerald" | "amethyst" | "redstone" | "light"
	MinimizeToTray bool   `json:"minimizeToTray"` // true by default
	CheckUpdates   bool   `json:"checkUpdates"`
}

// ServerInstance represents a managed local Minecraft server profile.
type ServerInstance struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Icon       string           `json:"icon"` // Custom icon key (e.g. "emerald", "grass", "anvil", "portal")
	Dir        string           `json:"dir"`
	Type       ServerType       `json:"type"`
	MCVersion  string           `json:"mcVersion"`
	Build      string           `json:"build"`
	LaunchMode LaunchMode       `json:"launchMode"`
	JarFile    string           `json:"jarFile"`
	ArgsFile   string           `json:"argsFile"`
	Port       int              `json:"port"`
	MemoryMB   int              `json:"memoryMB"`
	JvmPreset  string           `json:"jvmPreset"`  // "default", "aikar", "custom"
	CustomArgs string           `json:"customArgs"` // Used when JvmPreset == "custom"
	JavaPath   string           `json:"javaPath"`   // Empty = auto-select compatible JDK
	Automation AutomationConfig `json:"automation"`
	CreatedAt  string           `json:"createdAt"`
}

// CreateServerRequest defines the payload from the new-server wizard.
type CreateServerRequest struct {
	Name        string     `json:"name"`
	Icon        string     `json:"icon"`
	Dir         string     `json:"dir"`
	Type        ServerType `json:"type"`
	MCVersion   string     `json:"mcVersion"`
	Build       string     `json:"build"`
	MemoryMB    int        `json:"memoryMB"`
	JvmPreset   string     `json:"jvmPreset"`
	JavaPath    string     `json:"javaPath"`
	Port        int        `json:"port"`
	OnlineMode  bool       `json:"onlineMode"`
	AcceptEULA  bool       `json:"acceptEula"`
	DownloadCli bool       `json:"downloadClient"`
}

// VersionEntry represents a selectable Minecraft version.
type VersionEntry struct {
	ID      string `json:"id"`
	Type    string `json:"type"` // "release", "snapshot", "old_beta", "old_alpha"
	MinJava int    `json:"minJava"`
	RecJava int    `json:"recJava"`
}

// BuildEntry represents a selectable build or loader version for a server type.
type BuildEntry struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Channel     string `json:"channel"`     // "stable", "recommended", "latest", "beta", "alpha"
	Recommended bool   `json:"recommended"`
}

// DownloadProgress is emitted via Wails events during server/Java installation.
type DownloadProgress struct {
	Phase      string  `json:"phase"`      // "downloading", "verifying", "installing", "configuring", "done", "canceled", "error"
	Message    string  `json:"message"`
	Progress   float64 `json:"progress"`   // 0.0 to 1.0 (-1 for indeterminate)
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
	SpeedBps   float64 `json:"speedBps"`
}

// JavaInstallation describes a detected local Java binary.
type JavaInstallation struct {
	Path         string `json:"path"`
	Version      string `json:"version"`
	MajorVersion int    `json:"majorVersion"`
	Vendor       string `json:"vendor"`
	IsDefault    bool   `json:"isDefault"`
	IsManaged    bool   `json:"isManaged"` // True if installed inside CraftDeck's portable runtimes/
}

// JavaCheckResult summarizes Java compatibility for a given MC version.
type JavaCheckResult struct {
	MCVersion     string             `json:"mcVersion"`
	MinJava       int                `json:"minJava"`
	RecJava       int                `json:"recJava"`
	Compatible    bool               `json:"compatible"`
	SelectedPath  string             `json:"selectedPath"`
	SelectedMajor int                `json:"selectedMajor"`
	Message       string             `json:"message"`
	Installations []JavaInstallation `json:"installations"`
}

// ConsoleLine represents one line of server stdout/stderr or user command.
type ConsoleLine struct {
	Seq       uint64 `json:"seq"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"` // "info", "warn", "error", "command"
	Text      string `json:"text"`
}

// ConsoleEvent is emitted to the frontend whenever new console lines arrive.
type ConsoleEvent struct {
	ServerID string        `json:"serverId"`
	Lines    []ConsoleLine `json:"lines"`
}

// ServerStatus describes the live runtime state and metrics of a server.
type ServerStatus struct {
	ServerID      string   `json:"serverId"`
	Running       bool     `json:"running"`
	Stopping      bool     `json:"stopping"`
	PID           int32    `json:"pid"`
	UptimeSec     int64    `json:"uptimeSec"`
	UptimeDisplay string   `json:"uptimeDisplay"`
	CPUPercent    float64  `json:"cpuPercent"`
	MemoryUsedMB  float64  `json:"memoryUsedMB"`
	MemoryAllocMB int      `json:"memoryAllocMB"`
	Players       []string `json:"players"`
	PlayerCount   int      `json:"playerCount"`
	ExitMessage   string   `json:"exitMessage"`
}

// WhitelistEntry maps to Minecraft's whitelist.json entries.
type WhitelistEntry struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// OpEntry maps to Minecraft's ops.json entries.
type OpEntry struct {
	UUID                string `json:"uuid"`
	Name                string `json:"name"`
	Level               int    `json:"level"`
	BypassesPlayerLimit bool   `json:"bypassesPlayerLimit"`
}

// BanEntry maps to Minecraft's banned-players.json and banned-ips.json entries.
type BanEntry struct {
	UUID    string `json:"uuid,omitempty"`
	Name    string `json:"name,omitempty"`
	IP      string `json:"ip,omitempty"`
	Created string `json:"created"`
	Source  string `json:"source"`
	Expires string `json:"expires"`
	Reason  string `json:"reason"`
}

// PlayerLists groups whitelist, ops, and bans for a server.
type PlayerLists struct {
	Whitelist     []WhitelistEntry `json:"whitelist"`
	Ops           []OpEntry        `json:"ops"`
	BannedPlayers []BanEntry       `json:"bannedPlayers"`
	BannedIPs     []BanEntry       `json:"bannedIps"`
}

// BackupInfo describes a zip backup stored in a server's backups directory.
type BackupInfo struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	SizeDisplay string `json:"sizeDisplay"`
	Date        string `json:"date"`
}

// SystemInfo exposes host memory and default directories to the UI.
type SystemInfo struct {
	AppVersion       string `json:"appVersion"`
	TotalRAMMB       int    `json:"totalRamMB"`
	RecommendedMaxMB int    `json:"recommendedMaxMB"`
	DefaultBaseDir   string `json:"defaultBaseDir"`
}

// ── v4.0 Modrinth Addons ──────────────────────────────────

// AddonProject represents a Modrinth search result (mod or plugin).
type AddonProject struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	IconURL     string   `json:"iconUrl"`
	Downloads   int64    `json:"downloads"`
	Categories  []string `json:"categories"`
	ProjectType string   `json:"projectType"` // "mod" | "plugin"
}

// InstalledAddon represents a local .jar (or .jar.disabled) inside mods/ or plugins/.
type InstalledAddon struct {
	FileName    string `json:"fileName"`
	DisplayName string `json:"displayName"`
	Enabled     bool   `json:"enabled"`
	Size        int64  `json:"size"`
	SizeDisplay string `json:"sizeDisplay"`
	ModifiedAt  string `json:"modifiedAt"`
	Folder      string `json:"folder"` // "mods" | "plugins"
}

// AddonInstallResult reports the installed file and any auto-installed required dependencies.
type AddonInstallResult struct {
	FileName     string   `json:"fileName"`
	Dependencies []string `json:"dependencies"`
}

// ── v4.0 Networking & Tunnels ─────────────────────────────

// NetworkInfo summarizes local LAN connectivity and port availability for a server.
type NetworkInfo struct {
	Port          int    `json:"port"`
	LocalAddress  string `json:"localAddress"`
	LanIP         string `json:"lanIp"`
	LanAddress    string `json:"lanAddress"`
	PortAvailable bool   `json:"portAvailable"`
	UPnPActive    bool   `json:"upnpActive"`
	UPnPExternal  string `json:"upnpExternal"`
}

// TunnelStatus describes the live state of the optional playit.gg tunnel agent.
type TunnelStatus struct {
	Installed     bool   `json:"installed"`
	Running       bool   `json:"running"`
	ClaimURL      string `json:"claimUrl"`
	PublicAddress string `json:"publicAddress"`
	StatusMessage string `json:"statusMessage"`
}

// ── v4.0 Worlds & Server Updater ──────────────────────────

// WorldSummary reports disk usage and world presence for a server.
type WorldSummary struct {
	LevelName    string `json:"levelName"`
	HasOverworld bool   `json:"hasOverworld"`
	HasNether    bool   `json:"hasNether"`
	HasEnd       bool   `json:"hasEnd"`
	OverworldMB  float64 `json:"overworldMB"`
	NetherMB     float64 `json:"netherMB"`
	EndMB        float64 `json:"endMB"`
	BackupsMB    float64 `json:"backupsMB"`
	TotalMB      float64 `json:"totalMB"`
	IconDataURL  string  `json:"iconDataUrl"` // data:image/png;base64,... if server-icon.png exists
}

// ServerUpdateInfo describes whether a newer build/version is available for an instance.
type ServerUpdateInfo struct {
	Supported      bool   `json:"supported"`
	HasUpdate      bool   `json:"hasUpdate"`
	CurrentVersion string `json:"currentVersion"`
	CurrentBuild   string `json:"currentBuild"`
	LatestVersion  string `json:"latestVersion"`
	LatestBuild    string `json:"latestBuild"`
	Message        string `json:"message"`
}

// AppUpdateInfo describes whether a newer CraftDeck release is available on GitHub.
type AppUpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	HasUpdate      bool   `json:"hasUpdate"`
	ReleaseURL     string `json:"releaseUrl"`
	ReleaseNotes   string `json:"releaseNotes"`
}

// ── v4.0 Diagnostics & File Explorer ──────────────────────

// DiagnosticIssue is an actionable detected server/console/crash issue.
type DiagnosticIssue struct {
	ID          string `json:"id"`
	Severity    string `json:"severity"` // "error" | "warn" | "info"
	Title       string `json:"title"`
	Explanation string `json:"explanation"`
	ActionType  string `json:"actionType"` // "change_port" | "install_java" | "increase_ram" | "open_addons" | "accept_eula" | "none"
	ActionLabel string `json:"actionLabel"`
	ActionValue string `json:"actionValue"` // e.g. "25" for Java 25, or mod name
	SourceLine  string `json:"sourceLine"`
}

// FileEntry describes a file or directory inside a server instance folder.
type FileEntry struct {
	Name        string `json:"name"`
	RelPath     string `json:"relPath"`
	IsDir       bool   `json:"isDir"`
	Size        int64  `json:"size"`
	SizeDisplay string `json:"sizeDisplay"`
	ModifiedAt  string `json:"modifiedAt"`
	Editable    bool   `json:"editable"`
}
