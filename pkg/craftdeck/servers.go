// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeck

import (
	"context"
	"fmt"
	"strings"
)

// ServerService exposes read-only server inventory and cross-process runtime status queries.
type ServerService struct {
	app *App
}

// List returns servers belonging to the active profile (plus any orphan servers with no ProfileID).
// If no active profile is configured, all servers are returned.
func (s *ServerService) List(ctx context.Context) ([]Server, error) {
	if err := checkContext(ctx, s.app.engine.IsClosed()); err != nil {
		return nil, err
	}
	activeProfile := strings.TrimSpace(s.app.engine.Settings().ActiveProfileID())
	all := s.app.engine.Store().List()
	out := make([]Server, 0, len(all))
	for _, inst := range all {
		if activeProfile == "" || inst.ProfileID == activeProfile || strings.TrimSpace(inst.ProfileID) == "" {
			out = append(out, serverFromModel(inst))
		}
	}
	return out, nil
}

// ListAll returns all configured servers across every workspace profile.
func (s *ServerService) ListAll(ctx context.Context) ([]Server, error) {
	if err := checkContext(ctx, s.app.engine.IsClosed()); err != nil {
		return nil, err
	}
	all := s.app.engine.Store().List()
	out := make([]Server, len(all))
	for i, inst := range all {
		out[i] = serverFromModel(inst)
	}
	return out, nil
}

// Get returns a single server by ID or ErrNotFound.
func (s *ServerService) Get(ctx context.Context, serverID string) (Server, error) {
	if err := checkContext(ctx, s.app.engine.IsClosed()); err != nil {
		return Server{}, err
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return Server{}, fmt.Errorf("%w: empty server id", ErrNotFound)
	}
	inst, ok := s.app.engine.Store().Get(id)
	if !ok {
		return Server{}, fmt.Errorf("%w: server %q", ErrNotFound, id)
	}
	return serverFromModel(inst), nil
}

// Status returns the observed runtime status and cross-process ownership for a server.
func (s *ServerService) Status(ctx context.Context, serverID string) (ServerStatus, error) {
	if err := checkContext(ctx, s.app.engine.IsClosed()); err != nil {
		return ServerStatus{}, err
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return ServerStatus{}, fmt.Errorf("%w: empty server id", ErrNotFound)
	}
	inst, ok := s.app.engine.Store().Get(id)
	if !ok {
		return ServerStatus{}, fmt.Errorf("%w: server %q", ErrNotFound, id)
	}
	obs := s.app.engine.ObserveServerStatus(inst)
	return serverStatusFromModel(obs.ServerStatus, string(obs.Ownership), obs.OwnerApp), nil
}

// AllStatuses returns observed runtime statuses keyed by server ID for all registered servers.
func (s *ServerService) AllStatuses(ctx context.Context) (map[string]ServerStatus, error) {
	if err := checkContext(ctx, s.app.engine.IsClosed()); err != nil {
		return nil, err
	}
	all := s.app.engine.Store().List()
	out := make(map[string]ServerStatus, len(all))
	for _, inst := range all {
		obs := s.app.engine.ObserveServerStatus(inst)
		out[inst.ID] = serverStatusFromModel(obs.ServerStatus, string(obs.Ownership), obs.OwnerApp)
	}
	return out, nil
}

// ConsoleHistory returns buffered console lines observed by this Core instance.
func (s *ServerService) ConsoleHistory(ctx context.Context, serverID string) ([]ConsoleLine, error) {
	if err := checkContext(ctx, s.app.engine.IsClosed()); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(serverID)
	if id == "" {
		return nil, fmt.Errorf("%w: empty server id", ErrNotFound)
	}
	inst, ok := s.app.engine.Store().Get(id)
	if !ok {
		return nil, fmt.Errorf("%w: server %q", ErrNotFound, id)
	}
	return consoleLinesFromModel(s.app.engine.Runner().GetConsoleLines(inst.ID)), nil
}
