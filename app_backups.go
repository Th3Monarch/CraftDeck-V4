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
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/backup"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
)

// ── Backups ───────────────────────────────────────────────

func (a *App) ListBackups(serverID string) ([]model.BackupInfo, error) {
	inst, ok := a.store.Get(serverID)
	if !ok {
		return nil, errors.New("servidor no encontrado")
	}
	return backup.List(inst.Dir), nil
}

func (a *App) CreateBackup(serverID string) (model.BackupInfo, error) {
	done, err := a.beginOp("backup:"+serverID, "ya hay un backup o restauración en curso para este servidor")
	if err != nil {
		return model.BackupInfo{}, err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return model.BackupInfo{}, errors.New("servidor no encontrado")
	}

	var hooks *backup.SaveHooks
	if a.runner.IsRunning(serverID) {
		hooks = &backup.SaveHooks{
			Prepare: func() {
				_ = a.runner.SendCommand(serverID, "save-off")
				_ = a.runner.SendCommand(serverID, "save-all flush")
				time.Sleep(1500 * time.Millisecond)
			},
			Resume: func() {
				_ = a.runner.SendCommand(serverID, "save-on")
			},
		}
	}

	info, _, err := backup.Create(inst.Dir, hooks)
	return info, err
}

func (a *App) RestoreBackup(serverID, backupName string) error {
	done, err := a.beginOp("backup:"+serverID, "ya hay un backup o restauración en curso para este servidor")
	if err != nil {
		return err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return backup.Restore(inst.Dir, backupName, a.runner.IsRunning(serverID))
}

func (a *App) DeleteBackup(serverID, backupName string) error {
	done, err := a.beginOp("backup:"+serverID, "ya hay un backup o restauración en curso para este servidor")
	if err != nil {
		return err
	}
	defer done()

	inst, ok := a.store.Get(serverID)
	if !ok {
		return errors.New("servidor no encontrado")
	}
	return backup.Delete(inst.Dir, backupName)
}

