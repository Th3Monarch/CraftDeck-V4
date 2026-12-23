// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

//go:build !windows

package craftdeckpkg

// RegisterFileAssociation is a no-op on non-Windows platforms (handled by .desktop/MIME packaging).
func RegisterFileAssociation(_ string) (bool, error) {
	return false, nil
}
