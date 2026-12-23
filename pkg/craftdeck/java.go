// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package craftdeck

import "context"

// JavaService exposes local Java runtime detection and Minecraft compatibility checks.
type JavaService struct {
	app *App
}

// Detect scans PATH, JAVA_HOME, this Core instance's managed runtimes directory, and standard JDK directories.
func (s *JavaService) Detect(ctx context.Context) ([]JavaInstallation, error) {
	if err := checkContext(ctx, s.app.engine.IsClosed()); err != nil {
		return nil, err
	}
	return javaInstallationsFromModel(s.app.engine.DetectJava()), nil
}

// CheckCompatibility evaluates whether preferredPath (or the best local runtime) satisfies mcVersion.
func (s *JavaService) CheckCompatibility(ctx context.Context, mcVersion, preferredPath string) (JavaCheckResult, error) {
	if err := checkContext(ctx, s.app.engine.IsClosed()); err != nil {
		return JavaCheckResult{}, err
	}
	return javaCheckFromModel(s.app.engine.CheckJavaCompatibility(mcVersion, preferredPath)), nil
}
