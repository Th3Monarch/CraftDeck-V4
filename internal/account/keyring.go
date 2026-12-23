// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package account

// storedSession holds the minimal credentials persisted in OS secure storage (never in settings.json).
type storedSession struct {
	RefreshToken string `json:"refresh_token"`
	UserID       string `json:"user_id"`
	Email        string `json:"email"`
}

// sessionStore abstracts OS-backed encrypted credential persistence.
type sessionStore interface {
	Load() (*storedSession, error)
	Save(s storedSession) error
	Clear() error
	BackendName() string
	StorageWarning() string
}
