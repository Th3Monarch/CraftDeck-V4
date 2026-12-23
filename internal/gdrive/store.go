// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package gdrive

// storedSession holds Google Drive OAuth credentials in OS secure storage (never in settings.json).
type storedSession struct {
	RefreshToken       string `json:"refresh_token,omitempty"`
	Email              string `json:"email,omitempty"`
	DisplayName        string `json:"display_name,omitempty"`
	AvatarURL          string `json:"avatar_url,omitempty"`
	CustomClientID     string `json:"custom_client_id,omitempty"`
	CustomClientSecret string `json:"custom_client_secret,omitempty"`
}

// sessionStore abstracts OS-backed encrypted credential persistence.
type sessionStore interface {
	Load() (*storedSession, error)
	Save(s storedSession) error
	Clear() error
	BackendName() string
	StorageWarning() string
}
