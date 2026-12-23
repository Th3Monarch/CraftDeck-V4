// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeck

import "github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"

// ServerType represents a supported Minecraft server engine.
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

// Server is the public, UI-neutral DTO describing a managed Minecraft server.
type Server struct {
	ID         string     `json:"id"`
	ProfileID  string     `json:"profileId,omitempty"`
	Name       string     `json:"name"`
	Dir        string     `json:"dir"`
	Type       ServerType `json:"type"`
	MCVersion  string     `json:"mcVersion"`
	Build      string     `json:"build"`
	LaunchMode LaunchMode `json:"launchMode"`
	JarFile    string     `json:"jarFile"`
	ArgsFile   string     `json:"argsFile"`
	Port       int        `json:"port"`
	MemoryMB   int        `json:"memoryMB"`
	JvmPreset  string     `json:"jvmPreset"`
	CustomArgs string     `json:"customArgs"`
	JavaPath   string     `json:"javaPath"`
	Tags       []string   `json:"tags,omitempty"`
	CreatedAt  string     `json:"createdAt"`
}

// ServerStatus describes the observed runtime state, metrics, and cross-process ownership of a server.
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
	Ownership     string   `json:"ownership"`
	OwnerApp      string   `json:"ownerApp,omitempty"`
}

// ConsoleLine represents a single server console line.
type ConsoleLine struct {
	Seq       uint64 `json:"seq"`
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Text      string `json:"text"`
}

// JavaInstallation describes a detected local Java binary.
type JavaInstallation struct {
	Path         string `json:"path"`
	Version      string `json:"version"`
	MajorVersion int    `json:"majorVersion"`
	Vendor       string `json:"vendor"`
	IsDefault    bool   `json:"isDefault"`
	IsManaged    bool   `json:"isManaged"`
}

// JavaCheckResult summarizes Java compatibility for a given Minecraft version.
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

// DiagnosticIssue is an actionable server, console, or crash-report issue.
type DiagnosticIssue struct {
	ID          string `json:"id"`
	Severity    string `json:"severity"`
	Title       string `json:"title"`
	Explanation string `json:"explanation"`
	ActionType  string `json:"actionType"`
	ActionLabel string `json:"actionLabel"`
	ActionValue string `json:"actionValue"`
	SourceLine  string `json:"sourceLine"`
}

// SystemInfo summarizes host capabilities and resolved Core paths.
type SystemInfo struct {
	CoreVersion      string `json:"coreVersion"`
	TotalRAMMB       int    `json:"totalRamMB"`
	RecommendedMaxMB int    `json:"recommendedMaxMB"`
	ServersDir       string `json:"serversDir"`
	Platform         string `json:"platform"`
	Arch             string `json:"arch"`
}

func serverFromModel(in model.ServerInstance) Server {
	var tags []string
	if len(in.Tags) > 0 {
		tags = make([]string, len(in.Tags))
		copy(tags, in.Tags)
	}
	return Server{
		ID:         in.ID,
		ProfileID:  in.ProfileID,
		Name:       in.Name,
		Dir:        in.Dir,
		Type:       ServerType(in.Type),
		MCVersion:  in.MCVersion,
		Build:      in.Build,
		LaunchMode: LaunchMode(in.LaunchMode),
		JarFile:    in.JarFile,
		ArgsFile:   in.ArgsFile,
		Port:       in.Port,
		MemoryMB:   in.MemoryMB,
		JvmPreset:  in.JvmPreset,
		CustomArgs: in.CustomArgs,
		JavaPath:   in.JavaPath,
		Tags:       tags,
		CreatedAt:  in.CreatedAt,
	}
}

func serverStatusFromModel(in model.ServerStatus, ownership, ownerApp string) ServerStatus {
	var players []string
	if len(in.Players) > 0 {
		players = make([]string, len(in.Players))
		copy(players, in.Players)
	}
	if ownership == "" {
		ownership = OwnerStopped
	}
	return ServerStatus{
		ServerID:      in.ServerID,
		Running:       in.Running,
		Stopping:      in.Stopping,
		PID:           in.PID,
		UptimeSec:     in.UptimeSec,
		UptimeDisplay: in.UptimeDisplay,
		CPUPercent:    in.CPUPercent,
		MemoryUsedMB:  in.MemoryUsedMB,
		MemoryAllocMB: in.MemoryAllocMB,
		Players:       players,
		PlayerCount:   in.PlayerCount,
		ExitMessage:   in.ExitMessage,
		Ownership:     ownership,
		OwnerApp:      ownerApp,
	}
}

func consoleLinesFromModel(in []model.ConsoleLine) []ConsoleLine {
	if len(in) == 0 {
		return []ConsoleLine{}
	}
	out := make([]ConsoleLine, len(in))
	for i, l := range in {
		out[i] = ConsoleLine{
			Seq:       l.Seq,
			Timestamp: l.Timestamp,
			Level:     l.Level,
			Text:      l.Text,
		}
	}
	return out
}

func javaInstallationsFromModel(in []model.JavaInstallation) []JavaInstallation {
	if len(in) == 0 {
		return []JavaInstallation{}
	}
	out := make([]JavaInstallation, len(in))
	for i, j := range in {
		out[i] = JavaInstallation{
			Path:         j.Path,
			Version:      j.Version,
			MajorVersion: j.MajorVersion,
			Vendor:       j.Vendor,
			IsDefault:    j.IsDefault,
			IsManaged:    j.IsManaged,
		}
	}
	return out
}

func javaCheckFromModel(in model.JavaCheckResult) JavaCheckResult {
	return JavaCheckResult{
		MCVersion:     in.MCVersion,
		MinJava:       in.MinJava,
		RecJava:       in.RecJava,
		Compatible:    in.Compatible,
		SelectedPath:  in.SelectedPath,
		SelectedMajor: in.SelectedMajor,
		Message:       in.Message,
		Installations: javaInstallationsFromModel(in.Installations),
	}
}

func diagnosticIssuesFromModel(in []model.DiagnosticIssue) []DiagnosticIssue {
	if len(in) == 0 {
		return []DiagnosticIssue{}
	}
	out := make([]DiagnosticIssue, len(in))
	for i, d := range in {
		out[i] = DiagnosticIssue{
			ID:          d.ID,
			Severity:    d.Severity,
			Title:       d.Title,
			Explanation: d.Explanation,
			ActionType:  d.ActionType,
			ActionLabel: d.ActionLabel,
			ActionValue: d.ActionValue,
			SourceLine:  d.SourceLine,
		}
	}
	return out
}
