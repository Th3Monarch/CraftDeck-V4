// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>
//
// CraftDeck is free software: you can redistribute it and/or modify it under
// the terms of the GNU General Public License as published by the Free Software
// Foundation, either version 3 of the License, or (at your option) any later
// version. See LICENSE and TRADEMARK.md for terms and reserved brand assets.


package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/connect"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/java"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/network"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/scheduler"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/serverfiles"
)

// ── Network, UPnP, playit.gg & Discord ────────────────────

// resolveServerPorts reads the live server-port from server.properties (syncing inst.Port if drifted)
// and detects GeyserMC Bedrock UDP port (default 19132) if installed in plugins/.
func (a *App) resolveServerPorts(inst model.ServerInstance) (javaPort int, bedrockPort int, geyserDetected bool) {
	javaPort = inst.Port
	if javaPort <= 0 || javaPort > 65535 {
		javaPort = 25565
	}
	if props, err := serverfiles.LoadProperties(inst.Dir); err == nil {
		if rawPort := strings.TrimSpace(props["server-port"]); rawPort != "" {
			if p, perr := strconv.Atoi(rawPort); perr == nil && p > 0 && p <= 65535 {
				javaPort = p
				if inst.Port != p {
					inst.Port = p
					_ = a.store.Update(inst)
				}
			}
		}
	}

	bedrockPort = 19132
	pluginsDir := filepath.Join(inst.Dir, "plugins")
	if entries, err := os.ReadDir(pluginsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if strings.Contains(low, "geyser") && strings.HasSuffix(low, ".jar") {
				geyserDetected = true
				break
			}
		}
	}
	if geyserDetected {
		if rawCfg, err := os.ReadFile(filepath.Join(pluginsDir, "Geyser-Spigot", "config.yml")); err == nil {
			inBedrock := false
			for _, line := range strings.Split(string(rawCfg), "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "#") {
					continue
				}
				if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
					inBedrock = strings.HasPrefix(trimmed, "bedrock:")
					continue
				}
				if inBedrock && strings.HasPrefix(trimmed, "port:") {
					val := strings.TrimSpace(strings.TrimPrefix(trimmed, "port:"))
					if idx := strings.Index(val, "#"); idx >= 0 {
						val = strings.TrimSpace(val[:idx])
					}
					if bp, berr := strconv.Atoi(val); berr == nil && bp > 0 && bp <= 65535 {
						bedrockPort = bp
					}
					break
				}
			}
		}
	}
	return javaPort, bedrockPort, geyserDetected
}

func (a *App) GetNetworkInfo(serverID string) (model.NetworkInfo, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.NetworkInfo{}, errors.New("servidor no encontrado")
	}
	javaPort, bedrockPort, geyser := a.resolveServerPorts(inst)
	return a.network.GetNetworkInfo(javaPort, bedrockPort, geyser), nil
}

func (a *App) OpenUPnPPort(serverID string) (string, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	javaPort, _, _ := a.resolveServerPorts(inst)
	return a.network.OpenUPnP(a.ctx, javaPort)
}

func (a *App) CloseUPnPPort(serverID string) error {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	javaPort, _, _ := a.resolveServerPorts(inst)
	return a.network.CloseUPnP(a.ctx, javaPort)
}

// ── CraftDeck Connect ─────────────────────────────────────

var errConnectDisabled = errors.New("CraftDeck Connect está deshabilitado en esta compilación (define CRAFTDECK_ENABLE_CONNECT=1 para habilitarlo)")

func (a *App) isConnectEnabled() bool {
	return strings.TrimSpace(os.Getenv("CRAFTDECK_ENABLE_CONNECT")) == "1"
}

func (a *App) requireConnectEnabled() error {
	if !a.isConnectEnabled() {
		return errConnectDisabled
	}
	return nil
}

func disabledConnectStatus(serverID string) model.ConnectSessionStatus {
	return model.ConnectSessionStatus{
		ServerID: serverID,
		Active:   false,
		State:    "disabled",
	}
}

func (a *App) GetConnectStatus(serverID string) model.ConnectSessionStatus {
	if !a.isConnectEnabled() {
		return disabledConnectStatus(serverID)
	}
	return a.connect.GetStatus(serverID)
}

func (a *App) DiagnoseConnect(serverID, customGateway string) (model.ConnectNetworkReport, error) {
	if err := a.requireConnectEnabled(); err != nil {
		return model.ConnectNetworkReport{}, err
	}
	return a.connect.Diagnose(a.ctx, serverID, customGateway)
}

func (a *App) ShareServerConnect(req model.ConnectShareRequest) (model.ConnectSessionStatus, error) {
	if err := a.requireConnectEnabled(); err != nil {
		return disabledConnectStatus(req.ServerID), err
	}
	return a.connect.Share(a.ctx, req)
}

func (a *App) StopServerConnect(serverID string) model.ConnectSessionStatus {
	if !a.isConnectEnabled() {
		return disabledConnectStatus(serverID)
	}
	return a.connect.Stop(serverID)
}

func (a *App) SaveConnectConfig(serverID string, cfg model.ConnectServerConfig) (model.ServerInstance, error) {
	if err := a.requireConnectEnabled(); err != nil {
		return model.ServerInstance{}, err
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ServerInstance{}, errors.New("servidor no encontrado")
	}
	clean := connect.SanitizeConfig(cfg)
	inst.Connect = &clean
	if err := a.store.Update(inst); err != nil {
		return model.ServerInstance{}, err
	}
	return inst, nil
}

func (a *App) GetConnectCompatibilityMatrix() []model.ConnectEngineSupport {
	if !a.isConnectEnabled() {
		return nil
	}
	return connect.CompatibilityMatrix()
}

func (a *App) InstallConnectCompatPlugin(serverID, plugin string) (string, error) {
	if err := a.requireConnectEnabled(); err != nil {
		return "", err
	}
	done, err := a.beginOp("connect-compat:"+serverID+":"+plugin, "el plugin de compatibilidad ya se está instalando")
	if err != nil {
		return "", err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	support := connect.EngineSupportFor(inst.Type)
	key := strings.ToLower(strings.TrimSpace(plugin))
	switch key {
	case "geyser":
		if !support.CrossplaySupported || support.GeyserMethod != "plugin" {
			return "", fmt.Errorf("%s no soporta Geyser como plugin de Paper/Spigot (%s)", support.Label, support.Notes)
		}
		files, err := a.modrinth.InstallGeyserCrossplay(a.ctx, inst)
		if err != nil {
			return "", err
		}
		return strings.Join(files, ", "), nil
	case "viaversion", "viabackwards", "viarewind":
		if key == "viaversion" && !support.ViaVersionSupported {
			return "", fmt.Errorf("%s no soporta el plugin ViaVersion", support.Label)
		}
		if key == "viabackwards" && !support.ViaBackwardsSupported {
			return "", fmt.Errorf("%s no soporta el plugin ViaBackwards", support.Label)
		}
		if key == "viarewind" && !support.ViaRewindSupported {
			return "", fmt.Errorf("%s no soporta el plugin ViaRewind", support.Label)
		}
		res, err := a.modrinth.InstallByKind(a.ctx, inst, "plugins", key)
		if err != nil {
			return "", err
		}
		return res.FileName, nil
	default:
		return "", fmt.Errorf("plugin de compatibilidad no reconocido: %s", plugin)
	}
}

func (a *App) ProvisionConnectRelay(serverID, publicIP string, controlPort int) (model.ConnectRelayConfig, error) {
	if err := a.requireConnectEnabled(); err != nil {
		return model.ConnectRelayConfig{}, err
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.ConnectRelayConfig{}, errors.New("servidor no encontrado")
	}
	cfg := connect.DefaultConfig()
	if inst.Connect != nil {
		cfg = connect.SanitizeConfig(*inst.Connect)
	}
	jp, bp, _ := a.resolveServerPorts(inst)
	ports := connect.RequiredPorts(cfg.Edition, jp, bp, cfg.Transport)
	baseDir, err := os.UserConfigDir()
	if err != nil {
		return model.ConnectRelayConfig{}, err
	}
	outDir := filepath.Join(baseDir, "MinecraftServerManager", "connect-relay", fmt.Sprintf("%s-%d", serverID, time.Now().Unix()))
	res, err := connect.ProvisionRelayProfiles(publicIP, controlPort, ports, outDir)
	if err != nil {
		return model.ConnectRelayConfig{}, err
	}
	cfg.Relay.Enabled = true
	cfg.Relay.ServerAddr = strings.TrimSpace(publicIP)
	if controlPort <= 0 || controlPort > 65535 {
		controlPort = connect.DefaultRelayPort
	}
	cfg.Relay.ServerPort = controlPort
	cfg.Relay.ProfileDir = res.RootDir
	cfg.Relay.CertExpiresAt = res.CertExpiresAt.UTC().Format(time.RFC3339)
	cfg.Relay.CertValid = true
	inst.Connect = &cfg
	_ = a.store.Update(inst)
	return cfg.Relay, nil
}

func (a *App) VerifyConnectRelayBinary(serverID, binaryPath string) (string, error) {
	if err := a.requireConnectEnabled(); err != nil {
		return "", err
	}
	inst, ok := a.store.Get(serverID)
	if !ok {
		return "", errors.New("servidor no encontrado")
	}
	if inst.Connect == nil || inst.Connect.Relay.ProfileDir == "" {
		return "", errors.New("genera primero los perfiles privados de CraftDeck Relay")
	}
	return connect.VerifyFRPConfig(a.ctx, inst.Connect.Relay.ProfileDir, binaryPath)
}

func (a *App) DownloadOfficialFRPBinary() (string, error) {
	if err := a.requireConnectEnabled(); err != nil {
		return "", err
	}
	baseDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dest := filepath.Join(baseDir, "MinecraftServerManager", "tools", "frp")
	frpcPath, _, err := connect.DownloadOfficialFRP(a.ctx, dest)
	return frpcPath, err
}

func (a *App) AnalyzeConnectPilotCSV(csvContent string) (model.ConnectPilotReport, error) {
	if err := a.requireConnectEnabled(); err != nil {
		return model.ConnectPilotReport{}, err
	}
	return connect.AnalyzePilotCSV(strings.NewReader(csvContent))
}

func (a *App) ConfirmConnectExternalJoin(serverID, edition string) model.ConnectSessionStatus {
	if !a.isConnectEnabled() {
		return disabledConnectStatus(serverID)
	}
	return a.connect.MarkExternalVerified(serverID, edition)
}

func (a *App) GetTunnelStatus() model.TunnelStatus {
	return a.network.ActiveTunnelStatus()
}

func (a *App) ListTunnelProviders() []model.TunnelProviderInfo {
	return a.network.ListTunnelProviders()
}

func (a *App) InstallTunnelProvider(provider string) error {
	done, err := a.beginOp("tunnel-install:"+provider, "el proveedor de túnel ya se está instalando")
	if err != nil {
		return err
	}
	defer done()
	return a.network.InstallTunnelProvider(a.ctx, provider)
}

func (a *App) StartTunnel(provider string, serverID string) error {
	port := 25565
	serverName := ""
	if inst, ok := a.store.Get(serverID); ok {
		port, _, _ = a.resolveServerPorts(inst)
		serverName = inst.Name
	}
	return a.network.StartTunnel(provider, serverID, serverName, port)
}

func (a *App) StopTunnel() {
	a.network.StopAllTunnels()
}

func (a *App) ResetPlayitLink() error {
	return a.network.ResetPlayitLink()
}

func (a *App) DownloadPlayitAgent() error {
	return a.InstallTunnelProvider("playit")
}

func (a *App) StartPlayitTunnel() error {
	return a.network.StartTunnel("playit", "", "", 25565)
}

func (a *App) StopPlayitTunnel() {
	a.network.StopAllTunnels()
}

// ── Private Mesh VPN (Tailscale / Radmin VPN) & Windows Firewall ──

func (a *App) GetVPNOverview(serverID string) (model.VPNOverview, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.VPNOverview{}, errors.New("servidor no encontrado")
	}
	javaPort, bedrockPort, geyser := a.resolveServerPorts(inst)
	return a.network.GetVPNOverview(javaPort, bedrockPort, geyser), nil
}

func (a *App) ConnectTailscale() (string, error) {
	done, err := a.beginOp("vpn:tailscale-connect", "Tailscale ya se está conectando")
	if err != nil {
		return "", err
	}
	defer done()
	return network.ConnectTailscale()
}

func (a *App) DisconnectTailscale() error {
	return network.DisconnectTailscale()
}

func (a *App) LaunchRadminVPN() error {
	return network.LaunchRadminVPN()
}

func (a *App) InstallVPNProvider(provider string) error {
	done, err := a.beginOp("vpn:install:"+provider, "esta VPN ya se está instalando")
	if err != nil {
		return err
	}
	defer done()
	return network.InstallVPNProvider(a.ctx, provider)
}

func (a *App) AllowServerFirewall(serverID string) (model.FirewallStatus, error) {
	done, err := a.beginOp("firewall:"+serverID, "ya se están configurando las reglas del Firewall")
	if err != nil {
		return model.FirewallStatus{}, err
	}
	defer done()
	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.FirewallStatus{}, errors.New("servidor no encontrado")
	}
	javaPort, bedrockPort, geyser := a.resolveServerPorts(inst)
	javaCheck := java.CheckCompatibility(inst.MCVersion, inst.JavaPath)
	if err := network.AllowFirewallPorts(javaPort, bedrockPort, geyser, javaCheck.SelectedPath); err != nil {
		return model.FirewallStatus{}, err
	}
	return network.CheckFirewallRules(javaPort, bedrockPort, geyser), nil
}

func (a *App) TestVPNPort(ip string, port int) bool {
	return network.IsAddrListening(ip, port)
}

func (a *App) TestDiscordWebhook(webhookURL, serverName, botName, avatarURL, colorHex string) error {
	return scheduler.SendDiscordEmbedCustom(
		a.ctx,
		webhookURL,
		fmt.Sprintf("✅ Conexión exitosa · %s", serverName),
		"CraftDeck enviará alertas automáticas de este servidor aquí.",
		scheduler.ColorGreen,
		scheduler.DiscordEmbedOptions{
			Username:  botName,
			AvatarURL: avatarURL,
			ColorHex:  colorHex,
		},
	)
}

