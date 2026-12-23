// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package store

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
)

func TestMain(m *testing.M) {
	if os.Getenv("CRAFTDECK_STORE_HELPER") == "1" {
		storePath := os.Getenv("CRAFTDECK_STORE_PATH")
		prefix := os.Getenv("CRAFTDECK_STORE_PREFIX")
		st, err := New(storePath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		for i := 0; i < 10; i++ {
			if _, err := st.Add(model.ServerInstance{
				Name:      fmt.Sprintf("%s-%d", prefix, i),
				Dir:       filepath.Join(filepath.Dir(storePath), fmt.Sprintf("%s-%d", prefix, i)),
				Type:      model.TypePaperMC,
				MCVersion: "1.21.4",
				Port:      25565,
			}); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(3)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestConcurrentTwoStoresNoLostUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instances.json")
	storeA, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	storeB, err := New(path)
	if err != nil {
		t.Fatal(err)
	}

	const perStore = 10
	var wg sync.WaitGroup
	errCh := make(chan error, perStore*2)

	for i := 0; i < perStore; i++ {
		wg.Add(2)
		go func(n int) {
			defer wg.Done()
			_, e := storeA.Add(model.ServerInstance{
				Name:      fmt.Sprintf("A-%d", n),
				Dir:       filepath.Join(t.TempDir(), "a"),
				Type:      model.TypePaperMC,
				MCVersion: "1.21.4",
				Port:      25565,
			})
			if e != nil {
				errCh <- e
			}
		}(i)
		go func(n int) {
			defer wg.Done()
			_, e := storeB.Add(model.ServerInstance{
				Name:      fmt.Sprintf("B-%d", n),
				Dir:       filepath.Join(t.TempDir(), "b"),
				Type:      model.TypeVanilla,
				MCVersion: "1.21.4",
				Port:      25566,
			})
			if e != nil {
				errCh <- e
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent Add failed: %v", e)
	}

	if got := len(storeA.List()); got != perStore*2 {
		t.Fatalf("storeA.List len = %d, want %d", got, perStore*2)
	}
	if got := len(storeB.List()); got != perStore*2 {
		t.Fatalf("storeB.List len = %d, want %d", got, perStore*2)
	}
}

func TestSettingsStoreReloadsAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	ssA, err := OpenSettingsStore(path, false)
	if err != nil {
		t.Fatal(err)
	}
	ssB, err := OpenSettingsStore(path, true)
	if err != nil {
		t.Fatal(err)
	}

	cfg := ssA.Get()
	cfg.Theme = "amethyst"
	if _, err := ssA.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if got := ssB.Get().Theme; got != "amethyst" {
		t.Fatalf("ssB.Get().Theme = %q, want amethyst", got)
	}
}

func TestStoreReturnsBusyWhenLockedExternally(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instances.json")
	st, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	st.lockTimeout = 80 * time.Millisecond

	fl, err := safefs.TryAcquireFileLock(path + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fl.Unlock() }()

	_, err = st.Add(model.ServerInstance{Name: "Blocked", Dir: t.TempDir(), Type: model.TypePaperMC, MCVersion: "1.21.4", Port: 25565})
	if !errors.Is(err, ErrStoreBusy) {
		t.Fatalf("expected ErrStoreBusy, got %v", err)
	}
}

func TestReadOnlyStoresNeverMutateAndReportCorruptSettings(t *testing.T) {
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instances.json")
	oldInst := []byte(`{"version":4,"instances":[]}`)
	if err := os.WriteFile(instPath, oldInst, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := NewReadOnly(instPath)
	if err != nil {
		t.Fatalf("NewReadOnly failed: %v", err)
	}
	if _, err := st.Add(model.ServerInstance{Name: "Nope"}); err == nil {
		t.Fatal("expected read-only Add to fail")
	}
	afterInst, _ := os.ReadFile(instPath)
	if !bytes.Equal(oldInst, afterInst) {
		t.Fatal("read-only Store mutated instances.json")
	}
	if _, err := os.Stat(instPath + ".v4.bak"); !os.IsNotExist(err) {
		t.Fatal("read-only Store created .v4.bak")
	}
	if _, err := os.Stat(instPath + ".lock"); !os.IsNotExist(err) {
		t.Fatal("read-only Store created .lock")
	}

	setPath := filepath.Join(dir, "settings.json")
	oldSet := []byte(`{"schemaVersion":7,"language":"en","theme":"diamond"}`)
	if err := os.WriteFile(setPath, oldSet, 0o600); err != nil {
		t.Fatal(err)
	}
	ss, err := OpenSettingsStore(setPath, true)
	if err != nil {
		t.Fatalf("OpenSettingsStore(readOnly) failed: %v", err)
	}
	if got := ss.Get().Theme; got != "diamond" {
		t.Fatalf("expected diamond, got %q", got)
	}
	afterSet, _ := os.ReadFile(setPath)
	if !bytes.Equal(oldSet, afterSet) {
		t.Fatal("read-only SettingsStore mutated settings.json")
	}
	if _, err := os.Stat(setPath + ".v7.bak"); !os.IsNotExist(err) {
		t.Fatal("read-only SettingsStore created .v7.bak")
	}

	corruptPath := filepath.Join(dir, "corrupt-settings.json")
	if err := os.WriteFile(corruptPath, []byte(`{not-json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenSettingsStore(corruptPath, true); err == nil {
		t.Fatal("expected OpenSettingsStore to fail on corrupt JSON")
	}
}

func TestStoreAndSettingsDetectSameSizeSameMtimeReplacement(t *testing.T) {
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instances.json")
	alpha := []byte(`{"version":5,"instances":[{"id":"s1","name":"Alpha","dir":"x","type":"vanilla","mcVersion":"1.21.4","port":25565,"memoryMB":2048,"jvmPreset":"default","launchMode":"jar","jarFile":"server.jar"}]}`)
	bravo := []byte(`{"version":5,"instances":[{"id":"s1","name":"Bravo","dir":"x","type":"vanilla","mcVersion":"1.21.4","port":25565,"memoryMB":2048,"jvmPreset":"default","launchMode":"jar","jarFile":"server.jar"}]}`)
	if len(alpha) != len(bravo) {
		t.Fatal("test fixture bytes must have equal length")
	}
	if err := os.WriteFile(instPath, alpha, 0o600); err != nil {
		t.Fatal(err)
	}
	origFI, err := os.Stat(instPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := NewReadOnly(instPath)
	if err != nil {
		t.Fatal(err)
	}
	tmpInst := filepath.Join(dir, "inst.tmp")
	if err := os.WriteFile(tmpInst, bravo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := safefs.ReplaceFile(tmpInst, instPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(instPath, origFI.ModTime(), origFI.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got, ok := st.Get("s1"); !ok || got.Name != "Bravo" {
		t.Fatalf("expected Bravo after same-size same-mtime replacement, got %+v ok=%v", got, ok)
	}

	setPath := filepath.Join(dir, "settings.json")
	emerald := []byte(`{"schemaVersion":8,"language":"es","theme":"emerald"}`)
	diamond := []byte(`{"schemaVersion":8,"language":"es","theme":"diamond"}`)
	if len(emerald) != len(diamond) {
		t.Fatal("test settings fixture bytes must have equal length")
	}
	if err := os.WriteFile(setPath, emerald, 0o600); err != nil {
		t.Fatal(err)
	}
	origSetFI, err := os.Stat(setPath)
	if err != nil {
		t.Fatal(err)
	}
	ss, err := OpenSettingsStore(setPath, true)
	if err != nil {
		t.Fatal(err)
	}
	tmpSet := filepath.Join(dir, "set.tmp")
	if err := os.WriteFile(tmpSet, diamond, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := safefs.ReplaceFile(tmpSet, setPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(setPath, origSetFI.ModTime(), origSetFI.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := ss.Get().Theme; got != "diamond" {
		t.Fatalf("expected diamond after same-size same-mtime replacement, got %q", got)
	}
}

func TestMultiProcessConcurrentStoreWrites(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "instances.json")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	var cmds []*exec.Cmd
	for _, prefix := range []string{"procA", "procB"} {
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(),
			"CRAFTDECK_STORE_HELPER=1",
			"CRAFTDECK_STORE_PATH="+storePath,
			"CRAFTDECK_STORE_PREFIX="+prefix,
		)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
	}
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("child process %d failed: %v", i, err)
		}
	}

	st, err := NewReadOnly(storePath)
	if err != nil {
		t.Fatal(err)
	}
	list := st.List()
	if len(list) != 20 {
		t.Fatalf("expected 20 instances from 2 concurrent OS processes, got %d", len(list))
	}
	countA, countB := 0, 0
	for _, inst := range list {
		if strings.HasPrefix(inst.Name, "procA-") {
			countA++
		} else if strings.HasPrefix(inst.Name, "procB-") {
			countB++
		}
	}
	if countA != 10 || countB != 10 {
		t.Fatalf("unexpected distribution: procA=%d procB=%d", countA, countB)
	}
}

func TestNewerSchemaVersionBlocksWritesWithoutCorruption(t *testing.T) {
	dir := t.TempDir()
	instPath := filepath.Join(dir, "instances.json")
	futureInst := []byte(`{"version":6,"futureFlag":true,"instances":[{"id":"f1","name":"Future","dir":"x","type":"vanilla","mcVersion":"1.21.4","port":25565,"memoryMB":2048,"jvmPreset":"default","launchMode":"jar","jarFile":"server.jar"}]}`)
	if err := os.WriteFile(instPath, futureInst, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := New(instPath)
	if err != nil {
		t.Fatalf("New on newer instances.json failed: %v", err)
	}
	if _, ok := st.Get("f1"); !ok {
		t.Fatal("expected readable instance from newer schema")
	}
	if _, err := st.Add(model.ServerInstance{Name: "Downgrade", Dir: "y", Type: model.TypeVanilla, MCVersion: "1.21.4", Port: 25566}); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("expected ErrUnsupportedSchema on Add, got %v", err)
	}
	if after, _ := os.ReadFile(instPath); !bytes.Equal(futureInst, after) {
		t.Fatal("newer instances.json was silently modified or downgraded")
	}

	setPath := filepath.Join(dir, "settings.json")
	futureSet := []byte(`{"schemaVersion":9,"futureSetting":"keep","language":"es","theme":"emerald"}`)
	if err := os.WriteFile(setPath, futureSet, 0o600); err != nil {
		t.Fatal(err)
	}
	ss, err := OpenSettingsStore(setPath, false)
	if err != nil {
		t.Fatalf("OpenSettingsStore on newer settings.json failed: %v", err)
	}
	cfg := ss.Get()
	cfg.Theme = "diamond"
	if _, err := ss.Save(cfg); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("expected ErrUnsupportedSchema on Save, got %v", err)
	}
	if after, _ := os.ReadFile(setPath); !bytes.Equal(futureSet, after) {
		t.Fatal("newer settings.json was silently modified or downgraded")
	}
}
