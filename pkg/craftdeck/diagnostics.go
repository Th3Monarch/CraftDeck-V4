// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeck

import (
	"context"
	"fmt"
	"strings"
)

// DiagnosticsService analyzes server console output and crash reports.
type DiagnosticsService struct {
	app *App
}

// AnalyzeServer scans buffered console output (and the latest crash report when stopped)
// for actionable issues, reconciling Java version mismatches against this Core's Java runtimes.
func (s *DiagnosticsService) AnalyzeServer(ctx context.Context, serverID string) ([]DiagnosticIssue, error) {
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
	lines := s.app.engine.Runner().GetConsoleLines(inst.ID)
	return diagnosticIssuesFromModel(s.app.engine.AnalyzeInstance(inst, lines)), nil
}
