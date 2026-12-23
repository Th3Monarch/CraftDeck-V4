package model

// ServerType represents a supported Minecraft server loader.
type ServerType string

const (
	TypeVanilla  ServerType = "vanilla"
	TypePaperMC  ServerType = "papermc"
	TypePurpur   ServerType = "purpur"
	TypeFolia    ServerType = "folia"
	TypeSpigot   ServerType = "spigot"
	TypeFabric   ServerType = "fabric"
	TypeQuilt    ServerType = "quilt"
	TypeForge    ServerType = "forge"
	TypeNeoForge ServerType = "neoforge"
	TypeArclight ServerType = "arclight"
	TypeMohist   ServerType = "mohist"
	TypeUnknown  ServerType = "unknown"
)

// LaunchMode indicates how the server JVM should be started.
type LaunchMode string

const (
	LaunchModeJar      LaunchMode = "jar"
	LaunchModeArgsFile LaunchMode = "args_file"
)

// QuickCommand represents a customizable console macro button.
type QuickCommand struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Command string `json:"command"`
	Icon    string `json:"icon"`
}

// MediaUploadResult returns the stored filename and inline data URL of an uploaded customization image.
type MediaUploadResult struct {
	FileName string `json:"fileName"`
	DataURL  string `json:"dataUrl"`
}

// IconInspectResult describes an image chosen from disk before conversion.
type IconInspectResult struct {
	Path      string `json:"path"`
	FileName  string `json:"fileName"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Format    string `json:"format"`
	SizeBytes int64  `json:"sizeBytes"`
}

// IconConvertPreview returns the live converted PNG preview and byte size for the converter modal.
type IconConvertPreview struct {
	TargetSize int    `json:"targetSize"`
	FitMode    string `json:"fitMode"`
	PixelArt   bool   `json:"pixelArt"`
	DataURL    string `json:"dataUrl"`
	OutBytes   int    `json:"outBytes"`
}

// AutomationConfig controls per-server auto-restart, scheduled backups, and Discord notifications.
type AutomationConfig struct {
	AutoRestart           bool   `json:"autoRestart"`
	BackupIntervalMinutes int    `json:"backupIntervalMinutes"` // 0 = disabled
	BackupRetentionCount  int    `json:"backupRetentionCount"`  // 0 = unlimited
	DiscordWebhookURL     string `json:"discordWebhookUrl"`
	NotifyStartStop       bool   `json:"notifyStartStop"`
	NotifyCrash           bool   `json:"notifyCrash"`
	NotifyBackup          bool   `json:"notifyBackup"`
	DiscordUsername       string `json:"discordUsername,omitempty"`
	DiscordAvatarURL      string `json:"discordAvatarUrl,omitempty"`
	DiscordColorHex       string `json:"discordColorHex,omitempty"`
	MsgStart              string `json:"msgStart,omitempty"`
	MsgStop               string `json:"msgStop,omitempty"`
	MsgCrash              string `json:"msgCrash,omitempty"`
	MsgBackup             string `json:"msgBackup,omitempty"`
}

// MotdTemplate stores a reusable server MOTD template (supports {name} placeholder).
type MotdTemplate struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Content string `json:"content"`
}

// AppSettings stores global user preferences in %APPDATA%/MinecraftServerManager/settings.json.
type AppSettings struct {
	Language           string         `json:"language"`           // "es" | "en" | "pt" | "fr" | "de"
	Theme              string         `json:"theme"`              // "emerald" | "amethyst" | "redstone" | "diamond" | "netherite" | "oled" | "light"
	MinimizeToTray     bool           `json:"minimizeToTray"`     // true by default
	CheckUpdates       bool           `json:"checkUpdates"`
	CustomAccent       string         `json:"customAccent"`       // Optional #RRGGBB override
	WallpaperFile      string         `json:"wallpaperFile"`      // Filename in media/
	WallpaperBlur      int            `json:"wallpaperBlur"`      // 0..24 px
	WallpaperOpacity   int            `json:"wallpaperOpacity"`   // 10..85 %
	CornerStyle        string         `json:"cornerStyle"`        // "rounded" | "sharp" | "pill"
	Density            string         `json:"density"`            // "comfortable" | "compact"
	ConsoleFontSize    int            `json:"consoleFontSize"`    // 11..18 px
	ReduceMotion       bool           `json:"reduceMotion"`
	UserNickname       string         `json:"userNickname"`       // Optional Minecraft username
	DashboardTitle     string         `json:"dashboardTitle"`     // Optional custom Home title
	SoundEnabled        bool           `json:"soundEnabled"`       // Studio SFX console & event alerts
	SoundVolume         int            `json:"soundVolume"`        // 5..100 %
	NotifyOnStart       bool           `json:"notifyOnStart"`      // Server ready ("Done! For help")
	NotifyOnStop        bool           `json:"notifyOnStop"`
	NotifyOnPlayerJoin  bool           `json:"notifyOnPlayerJoin"`
	NotifyOnPlayerLeave bool           `json:"notifyOnPlayerLeave"`
	NotifyOnChat        bool           `json:"notifyOnChat"`
	NotifyOnError       bool           `json:"notifyOnError"`
	NotifyOnWarn        bool           `json:"notifyOnWarn"`
	NotifyOnLag         bool           `json:"notifyOnLag"`
	NotifyOnCommand     bool           `json:"notifyOnCommand"`
	NotifyOnCrash       bool           `json:"notifyOnCrash"`
	CurseForgeAPIKey       string         `json:"curseForgeApiKey,omitempty"`
	GlobalMacros           []QuickCommand `json:"globalMacros,omitempty"`
	MotdTemplates          []MotdTemplate `json:"motdTemplates,omitempty"`
	AssistantMode          string         `json:"assistantMode,omitempty"`          // "cloud" | "instant" | "external"
	AssistantModelID       string         `json:"assistantModelId,omitempty"`       // Cloudflare Workers AI model ID (default "@cf/meta/llama-4-scout-17b-16e-instruct")
	AssistantExternalURL   string          `json:"assistantExternalUrl,omitempty"`   // Strictly loopback URL, e.g. http://127.0.0.1:11434
	AssistantExternalModel string          `json:"assistantExternalModel,omitempty"` // Model name for Ollama/LM Studio
	DiscordEnabled         bool            `json:"discordEnabled"`
	DiscordShowServerName  bool            `json:"discordShowServerName"`
	DiscordShowPlayerCount bool            `json:"discordShowPlayerCount"`
	DiscordProfile         *DiscordProfile `json:"discordProfile,omitempty"`
	UpdateChannel          string             `json:"updateChannel,omitempty"`          // "stable" | "beta"
	AccountProfile         *AccountProfile    `json:"accountProfile,omitempty"`         // Public metadata only; zero tokens
	ShowLegacyTunnels      bool               `json:"showLegacyTunnels"`                // Feature flag keeping Pinggy/playit available as legacy optional tabs
	ActiveProfileID        string             `json:"activeProfileId,omitempty"`        // Active Netflix-style workspace profile ID
	Profiles               []WorkspaceProfile `json:"profiles,omitempty"`               // Family/workspace sub-profiles under the single CraftDeck Cloud account
}

// WorkspaceProfilePrefs holds the portable, per-profile UI and alert preferences.
type WorkspaceProfilePrefs struct {
	Language           string         `json:"language"`
	Theme              string         `json:"theme"`
	CustomAccent       string         `json:"customAccent,omitempty"`
	WallpaperFile      string         `json:"wallpaperFile,omitempty"`
	WallpaperBlur      int            `json:"wallpaperBlur"`
	WallpaperOpacity   int            `json:"wallpaperOpacity"`
	CornerStyle        string         `json:"cornerStyle"`
	Density            string         `json:"density"`
	ConsoleFontSize    int            `json:"consoleFontSize"`
	ReduceMotion       bool           `json:"reduceMotion"`
	DashboardTitle     string         `json:"dashboardTitle,omitempty"`
	SoundEnabled        bool           `json:"soundEnabled"`
	SoundVolume         int            `json:"soundVolume"`
	NotifyOnStart       bool           `json:"notifyOnStart"`
	NotifyOnStop        bool           `json:"notifyOnStop"`
	NotifyOnPlayerJoin  bool           `json:"notifyOnPlayerJoin"`
	NotifyOnPlayerLeave bool           `json:"notifyOnPlayerLeave"`
	NotifyOnChat        bool           `json:"notifyOnChat"`
	NotifyOnError       bool           `json:"notifyOnError"`
	NotifyOnWarn        bool           `json:"notifyOnWarn"`
	NotifyOnLag         bool           `json:"notifyOnLag"`
	NotifyOnCommand     bool           `json:"notifyOnCommand"`
	NotifyOnCrash       bool           `json:"notifyOnCrash"`
	GlobalMacros       []QuickCommand `json:"globalMacros,omitempty"`
	MotdTemplates      []MotdTemplate `json:"motdTemplates,omitempty"`
}

// WorkspaceProfile represents a Netflix-style sub-profile sharing a single CraftDeck Cloud account.
type WorkspaceProfile struct {
	ID            string                `json:"id"`
	Name          string                `json:"name"`
	Avatar        string                `json:"avatar"`
	AccentColor   string                `json:"accentColor"`
	MinecraftNick string                `json:"minecraftNick,omitempty"`
	IsOwner       bool                  `json:"isOwner,omitempty"`
	CreatedAt     string                `json:"createdAt"`
	LastUsedAt    string                `json:"lastUsedAt,omitempty"`
	Prefs         WorkspaceProfilePrefs `json:"prefs"`
}

// WorkspaceProfileSummary enriches a WorkspaceProfile with live server counts for the selector UI.
type WorkspaceProfileSummary struct {
	WorkspaceProfile
	ServerCount  int `json:"serverCount"`
	RunningCount int `json:"runningCount"`
}

// WorkspaceProfilesState describes all profiles and the shared CraftDeck Cloud account header info.
type WorkspaceProfilesState struct {
	ActiveProfileID string                    `json:"activeProfileId"`
	Profiles        []WorkspaceProfileSummary `json:"profiles"`
	AccountLoggedIn bool                      `json:"accountLoggedIn"`
	AccountName     string                    `json:"accountName,omitempty"`
	AccountEmail    string                    `json:"accountEmail,omitempty"`
	AccountAvatar   string                    `json:"accountAvatar,omitempty"`
}

// CreateWorkspaceProfileRequest defines the payload to add a new workspace sub-profile.
type CreateWorkspaceProfileRequest struct {
	Name          string `json:"name"`
	Avatar        string `json:"avatar"`
	AccentColor   string `json:"accentColor"`
	MinecraftNick string `json:"minecraftNick"`
	Theme         string `json:"theme"`
	Language      string `json:"language"`
}

// UpdateWorkspaceProfileRequest defines the payload to edit a workspace sub-profile.
type UpdateWorkspaceProfileRequest struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Avatar        string `json:"avatar"`
	AccentColor   string `json:"accentColor"`
	MinecraftNick string `json:"minecraftNick"`
}

// WorkspaceSwitchResult is returned when switching the active workspace profile.
type WorkspaceSwitchResult struct {
	Profile  WorkspaceProfile       `json:"profile"`
	Settings AppSettings            `json:"settings"`
	Servers  []ServerInstance       `json:"servers"`
	State    WorkspaceProfilesState `json:"state"`
}

// AccountProfile stores public CraftDeck Cloud account metadata (tokens are stored strictly in OS secure storage).
type AccountProfile struct {
	ID                string   `json:"id"`
	Email             string   `json:"email,omitempty"`
	Username          string   `json:"username,omitempty"`
	DisplayName       string   `json:"displayName,omitempty"`
	AvatarURL         string   `json:"avatarUrl,omitempty"`
	MinecraftUUID     string   `json:"minecraftUuid,omitempty"`
	MinecraftUsername string   `json:"minecraftUsername,omitempty"`
	DiscordID         string   `json:"discordId,omitempty"`
	DiscordUsername   string   `json:"discordUsername,omitempty"`
	Role              string   `json:"role,omitempty"`
	Badges            []string `json:"badges,omitempty"`
	Plan              string   `json:"plan,omitempty"`
	AIQuotaTier       string   `json:"aiQuotaTier,omitempty"`
	BetaChannel       bool     `json:"betaChannel,omitempty"`
	LastSyncAt        string   `json:"lastSyncAt,omitempty"`
}

// AccountStatus describes the desktop app's live CraftDeck Cloud authentication state.
type AccountStatus struct {
	LoggedIn       bool            `json:"loggedIn"`
	LoginPending   bool            `json:"loginPending"`
	PortalURL      string          `json:"portalUrl"`
	Profile        *AccountProfile `json:"profile,omitempty"`
	LastSyncAt     string          `json:"lastSyncAt,omitempty"`
	StorageBackend string          `json:"storageBackend"`
	StorageWarning string          `json:"storageWarning,omitempty"`
}

// CloudSyncResult reports the outcome of a lightweight Cloud Preferences push or pull.
type CloudSyncResult struct {
	Direction string      `json:"direction"` // "push" | "pull"
	SyncedAt  string      `json:"syncedAt"`
	Settings  AppSettings `json:"settings"`
}

// DiscordProfile stores public profile info retrieved from Discord OAuth2 PKCE or local IPC (never stores access tokens).
type DiscordProfile struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	GlobalName   string `json:"globalName,omitempty"`
	AvatarHash   string `json:"avatarHash,omitempty"`
	AvatarURL    string `json:"avatarUrl,omitempty"`
	AccentColor  int    `json:"accentColor,omitempty"`
	ConnectedVia string `json:"connectedVia,omitempty"` // "oauth" | "ipc"
	ConnectedAt  string `json:"connectedAt,omitempty"`
}

// DiscordPresenceState reflects the live Rich Presence payload sent to Discord Desktop via local IPC.
type DiscordPresenceState struct {
	IPCConnected   bool   `json:"ipcConnected"`
	Enabled        bool   `json:"enabled"`
	Details        string `json:"details,omitempty"`
	State          string `json:"state,omitempty"`
	LargeImageText string `json:"largeImageText,omitempty"`
	StartTimestamp int64  `json:"startTimestamp,omitempty"`
	ServerName     string `json:"serverName,omitempty"`
	PlayersOnline  int    `json:"playersOnline,omitempty"`
	MaxPlayers     int    `json:"maxPlayers,omitempty"`
}

// DiscordStatus bundles the user's connected Discord profile, privacy toggles, and live Rich Presence state.
type DiscordStatus struct {
	ClientID        string               `json:"clientId"`
	LoggedIn        bool                 `json:"loggedIn"`
	Profile         *DiscordProfile      `json:"profile,omitempty"`
	Presence        DiscordPresenceState `json:"presence"`
	Enabled         bool                 `json:"enabled"`
	ShowServerName  bool                 `json:"showServerName"`
	ShowPlayerCount bool                 `json:"showPlayerCount"`
}

// ServerInstance represents a managed local Minecraft server profile.
type ServerInstance struct {
	ID            string               `json:"id"`
	ProfileID     string               `json:"profileId,omitempty"`    // Owner workspace profile ID; reassigned to active profile on future .craftdeck import
	Name          string               `json:"name"`
	Icon          string           `json:"icon"`                   // Custom built-in icon key (e.g. "emerald", "grass")
	CustomIcon    string           `json:"customIcon,omitempty"`   // Uploaded custom icon file in media/
	CustomBanner  string           `json:"customBanner,omitempty"` // Uploaded custom card banner file in media/
	AccentColor   string           `json:"accentColor,omitempty"`  // Optional #RRGGBB per-server accent
	Tags          []string         `json:"tags,omitempty"`         // User-defined custom labels/groups
	QuickCommands []QuickCommand   `json:"quickCommands,omitempty"`
	Dir           string           `json:"dir"`
	Type          ServerType       `json:"type"`
	MCVersion     string           `json:"mcVersion"`
	Build         string           `json:"build"`
	LaunchMode    LaunchMode       `json:"launchMode"`
	JarFile       string           `json:"jarFile"`
	ArgsFile      string           `json:"argsFile"`
	Port          int              `json:"port"`
	MemoryMB      int              `json:"memoryMB"`
	JvmPreset     string           `json:"jvmPreset"`  // "default", "aikar", "custom"
	CustomArgs    string           `json:"customArgs"` // Used when JvmPreset == "custom"
	JavaPath      string               `json:"javaPath"`   // Empty = auto-select compatible JDK
	Automation    AutomationConfig     `json:"automation"`
	Connect       *ConnectServerConfig `json:"connect,omitempty"`
	CreatedAt     string               `json:"createdAt"`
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

// SystemInfo exposes host memory, platform, tray capability, and default directories to the UI.
type SystemInfo struct {
	AppVersion       string `json:"appVersion"`
	TotalRAMMB       int    `json:"totalRamMB"`
	RecommendedMaxMB int    `json:"recommendedMaxMB"`
	DefaultBaseDir   string `json:"defaultBaseDir"`
	Platform          string `json:"platform"`
	TraySupported     bool   `json:"traySupported"`
	ConnectLabEnabled bool   `json:"connectLabEnabled"`
}

// ── v4.0 Modrinth Addons ──────────────────────────────────

// AddonProject represents a Modrinth or CurseForge search result (mod or plugin).
type AddonProject struct {
	ID                 string   `json:"id"`
	Slug               string   `json:"slug"`
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	Author             string   `json:"author"`
	IconURL            string   `json:"iconUrl"`
	Downloads          int64    `json:"downloads"`
	Categories         []string `json:"categories"`
	ProjectType        string   `json:"projectType"` // "mod" | "plugin"
	Source             string   `json:"source"`      // "modrinth" | "curseforge"
	WebsiteURL         string   `json:"websiteUrl,omitempty"`
	ManualDownloadOnly bool     `json:"manualDownloadOnly,omitempty"`
	GameVersionHint    string   `json:"gameVersionHint,omitempty"`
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

// AddonCapabilities describes what addon kinds and exact sub-loaders a server supports.
type AddonCapabilities struct {
	SupportsMods    bool     `json:"supportsMods"`
	SupportsPlugins bool     `json:"supportsPlugins"`
	IsHybrid        bool     `json:"isHybrid"`
	ModLoader       string   `json:"modLoader"`     // e.g. "forge", "neoforge", "fabric", "quilt", ""
	PluginLoaders   []string `json:"pluginLoaders"` // e.g. ["spigot", "bukkit", "paper"]
	SupportsGeyser  bool     `json:"supportsGeyser"`
}

// ManualDependency reports a required dependency whose author disabled automated downloads.
type ManualDependency struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// AddonInstallResult reports the installed file and any auto-installed required dependencies.
type AddonInstallResult struct {
	FileName           string             `json:"fileName"`
	Dependencies       []string           `json:"dependencies"`
	ManualDependencies []ManualDependency `json:"manualDependencies,omitempty"`
}

// ── v4.0 Networking & Tunnels ─────────────────────────────

// VirtualNetAddress represents an auto-detected mesh VPN / Virtual LAN interface (Tailscale, ZeroTier, Radmin, Hamachi).
type VirtualNetAddress struct {
	Provider string `json:"provider"` // "Tailscale" | "ZeroTier" | "Radmin VPN" | "Hamachi"
	IP       string `json:"ip"`
	Address  string `json:"address"`
}

// NetworkInfo summarizes local LAN connectivity, virtual VPN interfaces, Bedrock/Geyser port, and port availability for a server.
type NetworkInfo struct {
	Port             int                 `json:"port"`
	LocalAddress     string              `json:"localAddress"`
	LanIP            string              `json:"lanIp"`
	LanAddress       string              `json:"lanAddress"`
	PortAvailable    bool                `json:"portAvailable"`
	ServerListening  bool                `json:"serverListening"`
	GeyserDetected   bool                `json:"geyserDetected"`
	BedrockPort      int                 `json:"bedrockPort"`
	UPnPActive       bool                `json:"upnpActive"`
	UPnPExternal     string              `json:"upnpExternal"`
	VirtualAddresses []VirtualNetAddress `json:"virtualAddresses"`
}

// TunnelProviderInfo describes availability of a tunnel provider (pinggy, playit).
type TunnelProviderInfo struct {
	ID              string `json:"id"` // "pinggy" | "playit"
	Installed       bool   `json:"installed"`
	NeedsReinstall  bool   `json:"needsReinstall"`
	SupportsBedrock bool   `json:"supportsBedrock"`
	Detail          string `json:"detail"`
}

// TunnelStatus describes the live state of the active tunnel agent and its binding to a server port.
type TunnelStatus struct {
	Provider        string   `json:"provider"` // "pinggy" | "playit" | ""
	ServerID        string   `json:"serverId"`
	ServerName      string   `json:"serverName"`
	Port            int      `json:"port"`
	ServerListening bool     `json:"serverListening"`
	ActiveConns     int      `json:"activeConns"`
	SupportsBedrock bool     `json:"supportsBedrock"`
	Installed       bool     `json:"installed"`
	NeedsReinstall  bool     `json:"needsReinstall"`
	Running         bool     `json:"running"`
	ClaimURL        string   `json:"claimUrl"`
	PublicAddress   string   `json:"publicAddress"`
	StatusMessage   string   `json:"statusMessage"`
	Hint            string   `json:"hint"`
	RecentLogs      []string `json:"recentLogs"`
}

// VPNPeer represents a friend or device visible on a Tailscale mesh network.
type VPNPeer struct {
	Name   string `json:"name"`
	IP     string `json:"ip"`
	OS     string `json:"os"`
	Online bool   `json:"online"`
	Relay  string `json:"relay"`
}

// VPNProviderStatus summarizes live installation, connectivity, addresses, and peers for Tailscale or Radmin VPN.
type VPNProviderStatus struct {
	ID              string    `json:"id"` // "tailscale" | "radmin"
	Name            string    `json:"name"`
	Installed       bool      `json:"installed"`
	Connected       bool      `json:"connected"`
	StateLabel      string    `json:"stateLabel"` // "connected" | "disconnected" | "needs_login" | "not_installed"
	IP              string    `json:"ip"`
	JavaAddress     string    `json:"javaAddress"`
	MagicDNS        string    `json:"magicDns"`
	MagicDNSAddress string    `json:"magicDnsAddress"`
	BedrockAddress  string    `json:"bedrockAddress"`
	PortReachable   bool      `json:"portReachable"`
	Peers           []VPNPeer `json:"peers"`
	Detail          string    `json:"detail"`
}

// FirewallStatus reports whether CraftDeck firewall inbound rules exist for the server's ports.
type FirewallStatus struct {
	JavaPort       int    `json:"javaPort"`
	JavaRuleOK     bool   `json:"javaRuleOk"`
	GeyserDetected bool   `json:"geyserDetected"`
	BedrockPort    int    `json:"bedrockPort"`
	BedrockRuleOK  bool   `json:"bedrockRuleOk"`
	Backend        string `json:"backend,omitempty"`
	ManualCommand  string `json:"manualCommand,omitempty"`
	CanAutoApply   bool   `json:"canAutoApply,omitempty"`
}

// VPNOverview bundles Tailscale, Radmin VPN, Windows Firewall status, and winget availability for a server.
type VPNOverview struct {
	Tailscale       VPNProviderStatus `json:"tailscale"`
	Radmin          VPNProviderStatus `json:"radmin"`
	Firewall        FirewallStatus    `json:"firewall"`
	WingetAvailable bool              `json:"wingetAvailable"`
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
	InstallerURL   string `json:"installerUrl,omitempty"`
	InstallerName  string `json:"installerName,omitempty"`
	ChecksumsURL   string `json:"checksumsUrl,omitempty"`
	CanAutoUpdate  bool   `json:"canAutoUpdate"`
	UpdateMode     string `json:"updateMode,omitempty"` // "nsis" | "portable" | "appimage" | "manual"
	Channel        string `json:"channel,omitempty"`
	IsPrerelease   bool   `json:"isPrerelease,omitempty"`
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

// ── v4.0 Modpacks ─────────────────────────────────────────

// ModpackVersionOption represents one selectable published release of a remote Modpack.
type ModpackVersionOption struct {
	ID            string     `json:"id"`
	VersionNumber string     `json:"versionNumber"`
	MCVersion     string     `json:"mcVersion"`
	ServerType    ServerType `json:"serverType"`
	DatePublished string     `json:"datePublished,omitempty"`
	HasServerPack bool       `json:"hasServerPack,omitempty"`
	FileName      string     `json:"fileName,omitempty"`
}

// ModpackMeta summarizes an inspected local (.mrpack/.zip) or remote Modrinth/CurseForge modpack.
type ModpackMeta struct {
	Name              string                 `json:"name"`
	Version           string                 `json:"version"`
	VersionID         string                 `json:"versionId,omitempty"`
	MCVersion         string                 `json:"mcVersion"`
	ServerType        ServerType             `json:"serverType"`
	LoaderVersion     string                 `json:"loaderVersion"`
	ModCount          int                    `json:"modCount"`
	Source            string                 `json:"source"` // "modrinth" | "curseforge" | "local"
	Format            string                 `json:"format"` // "mrpack" | "cf-manifest" | "cf-serverpack"
	HasServerPack     bool                   `json:"hasServerPack"`
	Summary           string                 `json:"summary"`
	IconURL           string                 `json:"iconUrl"`
	WebsiteURL        string                 `json:"websiteUrl"`
	ManualWarning     string                 `json:"manualWarning,omitempty"`
	AvailableVersions []ModpackVersionOption `json:"availableVersions,omitempty"`
}

// CreateFromModpackRequest configures creating a brand new server instance from a modpack.
type CreateFromModpackRequest struct {
	Name            string `json:"name"`
	Dir             string `json:"dir"`
	Icon            string `json:"icon"`
	Source          string `json:"source"` // "modrinth" | "curseforge" | "local"
	ProjectID       string `json:"projectId"`
	VersionID       string `json:"versionId,omitempty"`
	TargetMCVersion string `json:"targetMcVersion,omitempty"`
	TargetLoader    string `json:"targetLoader,omitempty"`
	LocalFilePath   string `json:"localFilePath"`
	MemoryMB        int    `json:"memoryMB"`
	Port            int    `json:"port"`
	OnlineMode      bool   `json:"onlineMode"`
	AcceptEULA      bool   `json:"acceptEula"`
	JavaPath        string `json:"javaPath"`
}

// ModpackInstallResult reports the result of creating or applying a modpack.
type ModpackInstallResult struct {
	Instance         *ServerInstance    `json:"instance,omitempty"`
	InstalledFiles   int                `json:"installedFiles"`
	OverridesApplied int                `json:"overridesApplied"`
	BackupFile       string             `json:"backupFile,omitempty"`
	ManualMods       []ManualDependency `json:"manualMods,omitempty"`
}

// ModpackSearchPage returns a paginated slice of remote Modpacks along with total hit counts.
type ModpackSearchPage struct {
	Items   []AddonProject `json:"items"`
	Total   int            `json:"total"`
	Offset  int            `json:"offset"`
	HasMore bool           `json:"hasMore"`
}

// ── v4.1 Lightweight AI Assistant (Cloudflare Workers AI + Instant Guide) ──

// AssistantFreeModel describes a Cloudflare Workers AI model selectable in CraftDeck's assistant.
type AssistantFreeModel struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Provider      string `json:"provider"`
	ContextLength int    `json:"contextLength"`
	Recommended   bool   `json:"recommended"`
}

// AssistantAction represents a safe, structured UI action pill attached to an assistant reply.
type AssistantAction struct {
	Type   string `json:"type"` // "open_wizard" | "navigate_tab" | "open_settings" | "install_java" | "run_diagnostics"
	Label  string `json:"label"`
	Target string `json:"target,omitempty"`
	Value  string `json:"value,omitempty"`
}

// AssistantChatMessage represents one turn in the conversation history.
type AssistantChatMessage struct {
	Role    string `json:"role"` // "user" | "assistant"
	Content string `json:"content"`
}

// AssistantChatRequest carries a user prompt and lightweight UI context to the assistant backend.
type AssistantChatRequest struct {
	RequestID    string                 `json:"requestId"`
	Message      string                 `json:"message"`
	History      []AssistantChatMessage `json:"history,omitempty"`
	ServerID     string                 `json:"serverId,omitempty"`
	ActiveTab    string                 `json:"activeTab,omitempty"`
	Language     string                 `json:"language,omitempty"`
	ModeOverride string                 `json:"modeOverride,omitempty"` // Optional "cloud" | "instant" | "external"
	ModelID      string                 `json:"modelId,omitempty"`      // Optional Cloudflare Workers AI model override
}

// AssistantProposalDetail is one human-readable key/value row shown inside a confirmation card.
type AssistantProposalDetail struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// AssistantProposal represents a validated, user-confirmable action proposed by the assistant.
type AssistantProposal struct {
	ID           string                    `json:"id"`
	Kind         string                    `json:"kind"` // "create_server"|"server_power"|"update_properties"|"update_server_config"|"manage_player"|"tunnel_control"|"create_backup"|"send_command"
	Title        string                    `json:"title"`
	Summary      string                    `json:"summary"`
	ConfirmLabel string                    `json:"confirmLabel"`
	Danger       bool                      `json:"danger,omitempty"`
	ServerID     string                    `json:"serverId,omitempty"`
	ServerName   string                    `json:"serverName,omitempty"`
	Details      []AssistantProposalDetail `json:"details,omitempty"`
	Params       map[string]string         `json:"params,omitempty"`
}

// AssistantExecutionResult reports the outcome of an executed AssistantProposal.
type AssistantExecutionResult struct {
	OK             bool            `json:"ok"`
	Message        string          `json:"message"`
	CreatedServer  *ServerInstance `json:"createdServer,omitempty"`
	RefreshServers bool            `json:"refreshServers,omitempty"`
	RefreshActive  bool            `json:"refreshActive,omitempty"`
	SelectServerID string          `json:"selectServerId,omitempty"`
	NavigateTab    string          `json:"navigateTab,omitempty"`
}

// AssistantQuotaInfo reports the active CraftDeck AI quota tier returned by the official proxy.
type AssistantQuotaInfo struct {
	Authenticated  bool   `json:"authenticated"`
	Tier           string `json:"tier"`
	Role           string `json:"role,omitempty"`
	Plan           string `json:"plan,omitempty"`
	DailyLimit     int    `json:"dailyLimit,omitempty"`
	RemainingToday int    `json:"remainingToday,omitempty"`
}

// AssistantChunkEvent streams incremental assistant response text and final actions over Wails events.
type AssistantChunkEvent struct {
	RequestID string              `json:"requestId"`
	Delta     string              `json:"delta"`
	Done      bool                `json:"done"`
	ModeUsed  string              `json:"modeUsed"` // "cloud" | "instant" | "external"
	ModelUsed string              `json:"modelUsed,omitempty"`
	Actions   []AssistantAction   `json:"actions,omitempty"`
	Proposal  *AssistantProposal  `json:"proposal,omitempty"`
	Quota     *AssistantQuotaInfo `json:"quota,omitempty"`
	Error     string              `json:"error,omitempty"`
	Warning   string              `json:"warning,omitempty"`
}

// AssistantLocalProvider describes a detected loopback OpenAI-compatible server (Ollama / LM Studio).
type AssistantLocalProvider struct {
	Name      string   `json:"name"`
	BaseURL   string   `json:"baseUrl"`
	Reachable bool     `json:"reachable"`
	Models    []string `json:"models,omitempty"`
}

// AssistantStatus reports the active mode, selected Cloudflare AI model, and legacy cache size.
type AssistantStatus struct {
	Mode             string              `json:"mode"` // "cloud" | "instant" | "external"
	ModelID          string              `json:"modelId"`
	ExternalURL      string              `json:"externalUrl,omitempty"`
	ExternalModel    string              `json:"externalModel,omitempty"`
	LegacyCacheBytes int64               `json:"legacyCacheBytes"`
	Quota            *AssistantQuotaInfo `json:"quota,omitempty"`
}

// ── CraftDeck Connect ─────────────────────────────────────

// ConnectPortSpec describes one required port/protocol mapping for a Minecraft server session.
type ConnectPortSpec struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"` // "TCP" | "UDP"
	Role     string `json:"role"`     // "java" | "bedrock_signal" | "bedrock_udp" | "bedrock_raknet"
}

// ConnectInterfaceInfo summarizes an active OS network interface.
type ConnectInterfaceInfo struct {
	Name         string `json:"name"`
	IPv4         string `json:"ipv4,omitempty"`
	IPv6         string `json:"ipv6,omitempty"`
	IsGlobalIPv6 bool   `json:"isGlobalIpv6"`
	IsVirtual    bool   `json:"isVirtual"`
}

// ConnectNetworkReport holds the result of local network and router protocol discovery.
type ConnectNetworkReport struct {
	Interfaces         []ConnectInterfaceInfo `json:"interfaces"`
	LocalIPv4          string                 `json:"localIpv4"`
	LocalIPv6          string                 `json:"localIpv6,omitempty"`
	HasGlobalIPv6      bool                   `json:"hasGlobalIpv6"`
	GatewayIPv4        string                 `json:"gatewayIpv4"`
	WANIPv4            string                 `json:"wanIpv4,omitempty"`
	WANClass           string                 `json:"wanClass"` // "PUBLIC_CANDIDATE" | "SHARED_POSSIBLE_CGNAT" | "PRIVATE_UPSTREAM_NAT" | "OTHER_NONPUBLIC" | "UNKNOWN"
	PossibleCGNAT      bool                   `json:"possibleCgnat"`
	PossibleDoubleNAT  bool                   `json:"possibleDoubleNat"`
	UPnPAvailable      bool                   `json:"upnpAvailable"`
	UPnPService        string                 `json:"upnpService,omitempty"`
	NATPMPAvailable    bool                   `json:"natPmpAvailable"`
	PCPAvailable       bool                   `json:"pcpAvailable"`
	ActiveMappingProto string                 `json:"activeMappingProto,omitempty"` // "upnp" | "pcp" | "natpmp" | ""
	STUNReachable      bool                   `json:"stunReachable"`
	STUNPublicIPv4     string                 `json:"stunPublicIpv4,omitempty"`
	STUNLocalUDPPort   int                    `json:"stunLocalUdpPort,omitempty"`
	STUNMappedPort1    int                    `json:"stunMappedPort1,omitempty"`
	STUNMappedPort2    int                    `json:"stunMappedPort2,omitempty"`
	STUNUDPRemapped    bool                   `json:"stunUdpRemapped"`
	STUNSymmetricNAT   bool                   `json:"stunSymmetricNat"`
	STUNSocketScope    string                 `json:"stunSocketScope,omitempty"` // "ephemeral_outbound_only"
	LatencyMs          int                    `json:"latencyMs,omitempty"`
	Warnings           []string               `json:"warnings"`
	InspectedAt        string                 `json:"inspectedAt"`
}

// ConnectEngineSupport describes Java/Bedrock/Crossplay/ViaVersion compatibility for one server engine.
type ConnectEngineSupport struct {
	ServerType            ServerType `json:"serverType"`
	Label                 string     `json:"label"`
	JavaSupported         bool       `json:"javaSupported"`
	BedrockSupported      bool       `json:"bedrockSupported"`
	CrossplaySupported    bool       `json:"crossplaySupported"`
	GeyserMethod          string     `json:"geyserMethod"` // "plugin" | "mod" | "unsupported"
	FloodgateSupported    bool       `json:"floodgateSupported"`
	ViaVersionSupported   bool       `json:"viaVersionSupported"`
	ViaBackwardsSupported bool       `json:"viaBackwardsSupported"`
	ViaRewindSupported    bool       `json:"viaRewindSupported"`
	Notes                 string     `json:"notes"`
}

// ConnectRelayConfig stores user-configured self-hosted FRP relay settings (never stores secret tokens in JSON).
type ConnectRelayConfig struct {
	Enabled       bool   `json:"enabled"`
	ServerAddr    string `json:"serverAddr,omitempty"`
	ServerPort    int    `json:"serverPort,omitempty"`
	FrpcPath      string `json:"frpcPath,omitempty"`
	ProfileDir    string `json:"profileDir,omitempty"`
	CertExpiresAt string `json:"certExpiresAt,omitempty"`
	CertValid     bool   `json:"certValid"`
}

// ConnectServerConfig persists per-server CraftDeck Connect preferences.
type ConnectServerConfig struct {
	Mode            string             `json:"mode"`                      // "auto" | "direct" | "relay" | "lan" | "advanced"
	Edition         string             `json:"edition"`                   // "java" | "bedrock" | "crossplay"
	BackwardsCompat bool               `json:"backwardsCompat"`
	ForwardsCompat  bool               `json:"forwardsCompat"`
	Transport       string             `json:"transport"`                 // "nethernet" | "both" | "raknet"
	PreferIPv4Only  bool               `json:"preferIpv4Only"`
	CustomGateway   string             `json:"customGateway,omitempty"`
	SessionMinutes  int                `json:"sessionMinutes,omitempty"`
	Relay           ConnectRelayConfig `json:"relay"`
}

// ConnectShareRequest authorizes and starts a CraftDeck Connect sharing session.
type ConnectShareRequest struct {
	ServerID        string `json:"serverId"`
	Mode            string `json:"mode"`
	Edition         string `json:"edition"`
	AuthorizePorts  bool   `json:"authorizePorts"`
	SessionMinutes  int    `json:"sessionMinutes"`
	CustomGateway   string `json:"customGateway,omitempty"`
	Transport       string `json:"transport,omitempty"`
	PreferIPv4Only  bool   `json:"preferIpv4Only"`
	RelayServerIP   string `json:"relayServerIp,omitempty"`
	RelayServerPort int    `json:"relayServerPort,omitempty"`
	RelayFrpcPath   string `json:"relayFrpcPath,omitempty"`
}

// ConnectEvent is emitted over Wails events ("connect:event") and stored in session history.
type ConnectEvent struct {
	Event            string            `json:"event"` // INSPECTED | PLAN | MAPPED_UNVERIFIED | PROFILES_ONLY | FRP_CONFIG_VALID | REVIEW_CLEANUP | CLOSED | ERROR | ...
	ServerID         string            `json:"serverId"`
	Timestamp        string            `json:"timestamp"`
	Message          string            `json:"message"`
	InternetVerified bool              `json:"internetVerified"`
	Details          map[string]string `json:"details,omitempty"`
}

// ConnectSessionStatus exposes the live connectivity state of a server instance.
type ConnectSessionStatus struct {
	ServerID           string            `json:"serverId"`
	Active             bool              `json:"active"`
	Mode               string            `json:"mode"`
	MethodUsed         string            `json:"methodUsed"` // "direct" | "relay" | "lan" | "ipv6" | ""
	Edition            string            `json:"edition"`
	State              string            `json:"state"` // idle | server_started | port_busy | ports_mapped_unverified | local_available | external_pending | java_verified | bedrock_verified | crossplay_verified | relay_required | failed
	ServerRunning      bool              `json:"serverRunning"`
	PID                int32             `json:"pid"`
	LocalIPv4          string            `json:"localIpv4"`
	PublicIP           string            `json:"publicIp,omitempty"`
	PublicIPMasked     string            `json:"publicIpMasked,omitempty"`
	GatewayIPv4        string            `json:"gatewayIpv4,omitempty"`
	JavaPort           int               `json:"javaPort"`
	BedrockPort        int               `json:"bedrockPort"`
	IPv6Available      bool              `json:"ipv6Available"`
	IPv6Address        string            `json:"ipv6Address,omitempty"`
	UPnPStatus         string            `json:"upnpStatus"`   // "available" | "unavailable" | "active" | "unknown"
	PCPStatus          string            `json:"pcpStatus"`    // "available" | "unavailable" | "active" | "unknown"
	NATPMPStatus       string            `json:"natPmpStatus"` // "available" | "unavailable" | "active" | "unknown"
	PossibleCGNAT      bool              `json:"possibleCgnat"`
	PossibleDoubleNAT  bool              `json:"possibleDoubleNat"`
	LatencyMs          int               `json:"latencyMs,omitempty"`
	LastExternalCheck              string            `json:"lastExternalCheck,omitempty"`
	ExternalVerified               bool              `json:"externalVerified"`
	ExternalVerificationSource     string            `json:"externalVerificationSource,omitempty"` // "" | "manual_declaration"
	SessionID                      string            `json:"sessionId,omitempty"`
	JavaExternalConfirmed          bool              `json:"javaExternalConfirmed"`
	BedrockExternalConfirmed       bool              `json:"bedrockExternalConfirmed"`
	CrossplaySimultaneousConfirmed bool              `json:"crossplaySimultaneousConfirmed"`
	STUNSummary                    string            `json:"stunSummary,omitempty"`
	GeyserTargetMCVersion          string            `json:"geyserTargetMcVersion,omitempty"`
	ActiveMappings                 []ConnectPortSpec `json:"activeMappings"`
	GeyserInstalled    bool              `json:"geyserInstalled"`
	FloodgateInstalled bool              `json:"floodgateInstalled"`
	ViaInstalled       []string          `json:"viaInstalled"`
	JavaFlags          []string          `json:"javaFlags"`
	RelayConfigured    bool              `json:"relayConfigured"`
	RelayRunning       bool              `json:"relayRunning"`
	Warnings           []string          `json:"warnings"`
	LastError          string            `json:"lastError,omitempty"`
	RecentEvents       []ConnectEvent    `json:"recentEvents"`
}

// ConnectPilotMetric stores a success proportion and its Wilson 95% confidence interval.
type ConnectPilotMetric struct {
	Success      int       `json:"success"`
	Eligible     int       `json:"eligible"`
	Pct          float64   `json:"pct"`
	Wilson95Pct  []float64 `json:"wilson95Pct,omitempty"`
}

// ConnectPilotReport summarizes a reproducible multi-household field pilot CSV.
type ConnectPilotReport struct {
	EligibleSites              int                 `json:"eligibleSites"`
	DirectCrossplay            ConnectPilotMetric  `json:"directCrossplay"`
	DirectJava                 ConnectPilotMetric  `json:"directJava"`
	DirectBedrock              ConnectPilotMetric  `json:"directBedrock"`
	RelayRecovery              ConnectPilotMetric  `json:"relayRecovery"`
	RelayJava                  ConnectPilotMetric  `json:"relayJava"`
	RelayBedrock               ConnectPilotMetric  `json:"relayBedrock"`
	RescuedByRelay             int                 `json:"rescuedByRelay"`
	MissingRelayTests          int                 `json:"missingRelayTests"`
	HybridGlobal               *ConnectPilotMetric `json:"hybridGlobal,omitempty"`
	ObservedMinimumHybridPct   float64             `json:"observedMinimumHybridPct"`
}

// ── Portable .craftdeck Server Packages & Google Drive ─────

// ExportPackageOptions controls which sections of a server are packed into a .craftdeck archive.
type ExportPackageOptions struct {
	IncludeWorlds  bool `json:"includeWorlds"`
	IncludeAddons  bool `json:"includeAddons"`
	IncludeEngine  bool `json:"includeEngine"`
	IncludeLogs    bool `json:"includeLogs"`
	IncludeBackups bool `json:"includeBackups"`
}

// CraftDeckManifest is embedded at craftdeck-manifest.json inside every .craftdeck package.
// Strictly excludes machine-specific paths, webhooks, tokens, API keys, and profile IDs.
type CraftDeckManifest struct {
	Format            string               `json:"format"`
	Version           int                  `json:"version"`
	AppVersion        string               `json:"appVersion"`
	CreatedAt         string               `json:"createdAt"`
	Name              string               `json:"name"`
	Icon              string               `json:"icon,omitempty"`
	AccentColor       string               `json:"accentColor,omitempty"`
	Tags              []string             `json:"tags,omitempty"`
	ServerType        ServerType           `json:"serverType"`
	MCVersion         string               `json:"mcVersion"`
	Build             string               `json:"build,omitempty"`
	LaunchMode        LaunchMode           `json:"launchMode"`
	JarFile           string               `json:"jarFile,omitempty"`
	ArgsFile          string               `json:"argsFile,omitempty"`
	Port              int                  `json:"port"`
	MemoryMB          int                  `json:"memoryMB"`
	JvmPreset         string               `json:"jvmPreset,omitempty"`
	CustomArgs        string               `json:"customArgs,omitempty"`
	QuickCommands     []QuickCommand       `json:"quickCommands,omitempty"`
	Options           ExportPackageOptions `json:"options"`
	FileCount         int                  `json:"fileCount"`
	UncompressedBytes int64                `json:"uncompressedBytes"`
}

// PackageProgress streams export/import and Google Drive transfer progress to the UI.
type PackageProgress struct {
	Operation      string  `json:"operation"` // "export-local" | "export-drive" | "import-local" | "import-drive"
	Phase          string  `json:"phase"`     // "scanning" | "packing" | "uploading" | "downloading" | "extracting" | "installing-engine" | "done" | "canceled" | "error"
	Message        string  `json:"message"`
	Percent        float64 `json:"percent"` // 0..1 or -1 for indeterminate
	ProcessedBytes int64   `json:"processedBytes"`
	TotalBytes     int64   `json:"totalBytes"`
	ProcessedFiles int     `json:"processedFiles"`
	TotalFiles     int     `json:"totalFiles"`
	SpeedBps       float64 `json:"speedBps"`
}

// PackageExportResult summarizes a completed local or Google Drive .craftdeck export.
type PackageExportResult struct {
	Destination  string `json:"destination"` // "local" | "drive"
	LocalPath    string `json:"localPath,omitempty"`
	DriveFileID  string `json:"driveFileId,omitempty"`
	DriveWebLink string `json:"driveWebLink,omitempty"`
	FileName     string `json:"fileName"`
	SizeBytes    int64  `json:"sizeBytes"`
	FileCount    int    `json:"fileCount"`
}

// PackageInspectResult contains preview metadata from a selected local .craftdeck archive.
type PackageInspectResult struct {
	Path           string            `json:"path"`
	FileName       string            `json:"fileName"`
	SizeBytes      int64             `json:"sizeBytes"`
	Manifest       CraftDeckManifest `json:"manifest"`
	LaunchWarnings []string          `json:"launchWarnings,omitempty"`
}

// GoogleDriveStatus describes the desktop app's direct Google Drive OAuth2 connection state.
type GoogleDriveStatus struct {
	Connected       bool   `json:"connected"`
	LoginPending    bool   `json:"loginPending"`
	Configured      bool   `json:"configured"`
	AuthMode        string `json:"authMode"` // "portal" | "custom" | "none"
	HasCustomClient bool   `json:"hasCustomClient"`
	Email           string `json:"email,omitempty"`
	DisplayName     string `json:"displayName,omitempty"`
	AvatarURL       string `json:"avatarUrl,omitempty"`
	FolderName      string `json:"folderName"`
	StorageBackend  string `json:"storageBackend"`
	StorageWarning  string `json:"storageWarning,omitempty"`
	ClientIDHint    string `json:"clientIdHint,omitempty"`
}

// DriveStorageQuota reports the authenticated user's Google Drive storage capacity and free space.
type DriveStorageQuota struct {
	LimitBytes     int64 `json:"limitBytes"`     // 0 means unlimited
	UsageBytes     int64 `json:"usageBytes"`
	AvailableBytes int64 `json:"availableBytes"` // -1 means unlimited
}

// DrivePackageFile represents a .craftdeck server package stored in the user's Google Drive folder.
type DrivePackageFile struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	SizeBytes     int64  `json:"sizeBytes"`
	ModifiedAt    string `json:"modifiedAt"`
	WebViewLink   string `json:"webViewLink,omitempty"`
	ServerName    string `json:"serverName,omitempty"`
	ServerType    string `json:"serverType,omitempty"`
	MCVersion     string `json:"mcVersion,omitempty"`
	IncludeEngine bool   `json:"includeEngine"`
}
