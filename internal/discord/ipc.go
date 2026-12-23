// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package discord

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

const (
	opHandshake uint32 = 0
	opFrame     uint32 = 1
	opClose     uint32 = 2
	maxFrameLen uint32 = 4 * 1024 * 1024
)

type ipcTransport interface {
	io.ReadWriteCloser
}

func writeFrame(w io.Writer, opcode uint32, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var header [8]byte
	binary.LittleEndian.PutUint32(header[0:4], opcode)
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(raw)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

func readFrame(r io.Reader) (uint32, []byte, error) {
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	opcode := binary.LittleEndian.Uint32(header[0:4])
	length := binary.LittleEndian.Uint32(header[4:8])
	if length > maxFrameLen {
		return 0, nil, errors.New("discord IPC frame exceeded max size")
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, nil, err
	}
	return opcode, buf, nil
}

type readyFrame struct {
	Cmd  string `json:"cmd"`
	Evt  string `json:"evt"`
	Data struct {
		User struct {
			ID         string `json:"id"`
			Username   string `json:"username"`
			GlobalName string `json:"global_name"`
			Avatar     string `json:"avatar"`
		} `json:"user"`
	} `json:"data"`
}

func sendClearActivity(conn io.Writer) error {
	nonce := fmt.Sprintf("cd-clear-%d", time.Now().UnixNano())
	return writeFrame(conn, opFrame, map[string]any{
		"cmd": "SET_ACTIVITY",
		"args": map[string]any{
			"pid": os.Getpid(),
		},
		"nonce": nonce,
	})
}

func sendSetActivity(conn io.Writer, pres model.DiscordPresenceState) error {
	activity := map[string]any{
		"details": pres.Details,
		"state":   pres.State,
		"assets": map[string]any{
			"large_image": LargeImageKey,
			"large_text":  pres.LargeImageText,
		},
	}
	if pres.StartTimestamp > 0 {
		activity["timestamps"] = map[string]any{
			"start": pres.StartTimestamp,
		}
	}
	nonce := fmt.Sprintf("cd-act-%d", time.Now().UnixNano())
	return writeFrame(conn, opFrame, map[string]any{
		"cmd": "SET_ACTIVITY",
		"args": map[string]any{
			"pid":      os.Getpid(),
			"activity": activity,
		},
		"nonce": nonce,
	})
}

func (s *Service) runIPCLoop(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	s.stepIPC()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.syncCh:
			s.stepIPC()
		case <-ticker.C:
			s.stepIPC()
		}
	}
}

func (s *Service) stepIPC() {
	var cfg model.AppSettings
	if s.hooks.GetSettings != nil {
		cfg = s.hooks.GetSettings()
	}

	var snap ActivitySnapshot
	if s.hooks.BuildSnapshot != nil {
		snap = s.hooks.BuildSnapshot()
	}
	details, state, largeText := FormatPresence(snap.Language, snap, cfg.DiscordShowServerName, cfg.DiscordShowPlayerCount)
	startTS := snap.StartedAtUnix
	if startTS <= 0 {
		startTS = s.sessionStart
	}
	pres := model.DiscordPresenceState{
		Enabled:        cfg.DiscordEnabled,
		Details:        details,
		State:          state,
		LargeImageText: largeText,
		StartTimestamp: startTS,
		ServerName:     snap.ServerName,
		PlayersOnline:  snap.PlayersOnline,
		MaxPlayers:     snap.MaxPlayers,
	}

	s.mu.Lock()
	conn := s.ipcConn
	s.lastPresence = pres
	s.lastPresence.IPCConnected = s.ipcConnected
	s.mu.Unlock()

	if !cfg.DiscordEnabled {
		if conn != nil {
			_ = sendClearActivity(conn)
			_ = conn.Close()
			s.mu.Lock()
			s.ipcConn = nil
			s.ipcConnected = false
			s.lastSentKey = ""
			s.lastPresence.IPCConnected = false
			s.mu.Unlock()
			s.emitStatus()
		}
		return
	}

	if conn == nil {
		newConn, err := dialDiscordIPC()
		if err != nil {
			return
		}
		if err := writeFrame(newConn, opHandshake, map[string]any{
			"v":         1,
			"client_id": s.clientID,
		}); err != nil {
			_ = newConn.Close()
			return
		}
		op, body, err := readFrame(newConn)
		if err != nil || op == opClose {
			_ = newConn.Close()
			return
		}
		var ready readyFrame
		if json.Unmarshal(body, &ready) == nil && ready.Evt == "READY" && ready.Data.User.ID != "" {
			// Populate profile automatically from Discord Desktop IPC if user has not logged in yet.
			if s.hooks.GetSettings != nil && s.hooks.SaveSettings != nil {
				cur := s.hooks.GetSettings()
				if cur.DiscordProfile == nil || cur.DiscordProfile.ID == "" {
					cur.DiscordProfile = &model.DiscordProfile{
						ID:           ready.Data.User.ID,
						Username:     ready.Data.User.Username,
						GlobalName:   ready.Data.User.GlobalName,
						AvatarHash:   ready.Data.User.Avatar,
						AvatarURL:    BuildAvatarURL(ready.Data.User.ID, ready.Data.User.Avatar),
						ConnectedVia: "ipc",
						ConnectedAt:  time.Now().UTC().Format(time.RFC3339),
					}
					_, _ = s.hooks.SaveSettings(cur)
				}
			}
		}
		s.mu.Lock()
		s.ipcConn = newConn
		s.ipcConnected = true
		s.lastSentKey = ""
		s.lastPresence.IPCConnected = true
		s.mu.Unlock()
		conn = newConn
		s.emitStatus()
	}

	key := fmt.Sprintf("%s|%s|%s|%d", pres.Details, pres.State, pres.LargeImageText, pres.StartTimestamp)
	s.mu.Lock()
	alreadySent := s.lastSentKey == key
	s.mu.Unlock()
	if alreadySent {
		return
	}

	if err := sendSetActivity(conn, pres); err != nil {
		_ = conn.Close()
		s.mu.Lock()
		s.ipcConn = nil
		s.ipcConnected = false
		s.lastSentKey = ""
		s.lastPresence.IPCConnected = false
		s.mu.Unlock()
		s.emitStatus()
		return
	}

	// Drain optional non-blocking reply? Some Discord builds send SET_ACTIVITY ACK; keep it simple without blocking forever.
	s.mu.Lock()
	s.lastSentKey = key
	s.mu.Unlock()
	s.emitStatus()
}
