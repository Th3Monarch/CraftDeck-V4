// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package safefs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrFileTooLarge is returned by WriteFileAtomicInRoot when the stream exceeds maxBytes.
var ErrFileTooLarge = errors.New("el archivo excede el límite máximo de tamaño permitido")

// ValidateRelPath normalizes raw to a clean slash-separated relative path and rejects
// empty values, ".", leading slashes, NUL bytes, colons (drive letters and NTFS ADS),
// and any "." or ".." path segments.
func ValidateRelPath(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\\", "/")
	if strings.ContainsRune(s, '\x00') {
		return "", fmt.Errorf("ruta inválida con byte nulo: %q", raw)
	}
	if strings.ContainsRune(s, ':') {
		return "", fmt.Errorf("ruta con ':' no permitida: %q", raw)
	}
	if strings.HasPrefix(s, "/") {
		return "", fmt.Errorf("ruta absoluta no permitida: %q", raw)
	}
	for strings.HasPrefix(s, "./") {
		s = strings.TrimPrefix(s, "./")
	}
	s = strings.TrimRight(s, "/")
	if s == "" || s == "." {
		return "", fmt.Errorf("ruta relativa vacía o inválida: %q", raw)
	}
	parts := strings.Split(s, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		if p == "." || p == ".." {
			return "", fmt.Errorf("segmento de ruta no permitido (%q): %q", p, raw)
		}
		cleanParts = append(cleanParts, p)
	}
	if len(cleanParts) == 0 {
		return "", fmt.Errorf("ruta relativa inválida: %q", raw)
	}
	return strings.Join(cleanParts, "/"), nil
}

// SamePathPrefix reports whether target is strictly inside base (OS case sensitivity aware).
func SamePathPrefix(base, target string) bool {
	b := filepath.Clean(base)
	t := filepath.Clean(target)
	sep := string(os.PathSeparator)
	if runtime.GOOS == "windows" {
		bl := strings.ToLower(b)
		tl := strings.ToLower(t)
		if !strings.HasSuffix(bl, sep) {
			bl += sep
		}
		return strings.HasPrefix(tl, bl)
	}
	if !strings.HasSuffix(b, sep) {
		b += sep
	}
	return strings.HasPrefix(t, b)
}

// CheckNoSymlinkPath verifies that relSlash stays strictly within rootDir and that
// no existing path component (ancestor directory or target file, including dangling
// symlinks) under rootDir is a symbolic link. Returns the resolved absolute target path.
func CheckNoSymlinkPath(rootDir, relSlash string) (string, error) {
	cleanRel, err := ValidateRelPath(relSlash)
	if err != nil {
		return "", err
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("directorio raíz no accesible: %w", err)
	}

	cur := realRoot
	for _, seg := range strings.Split(cleanRel, "/") {
		cur = filepath.Join(cur, seg)
		fi, lerr := os.Lstat(cur)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) {
				break
			}
			return "", lerr
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("enlace simbólico bloqueado por seguridad: %q", cleanRel)
		}
	}

	joined := filepath.Join(realRoot, filepath.FromSlash(cleanRel))
	if !SamePathPrefix(realRoot, joined) {
		return "", fmt.Errorf("ruta fuera del directorio autorizado: %q", relSlash)
	}
	return joined, nil
}

// MkdirAllInRoot creates relSlash and its parent directories relative to root,
// rejecting any existing component that is a symlink or non-directory.
func MkdirAllInRoot(root *os.Root, relSlash string) error {
	if relSlash == "" || relSlash == "." {
		return nil
	}
	cleanRel, err := ValidateRelPath(relSlash)
	if err != nil {
		return err
	}
	cur := ""
	for _, seg := range strings.Split(cleanRel, "/") {
		if cur == "" {
			cur = seg
		} else {
			cur = cur + "/" + seg
		}
		if mkErr := root.Mkdir(cur, 0o755); mkErr != nil && !errors.Is(mkErr, os.ErrExist) {
			return mkErr
		}
		fi, lerr := root.Lstat(cur)
		if lerr != nil {
			return lerr
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("enlace simbólico bloqueado por seguridad: %q", cur)
		}
		if !fi.IsDir() {
			return fmt.Errorf("se esperaba un directorio pero existe un archivo: %q", cur)
		}
	}
	return nil
}

func randomTempSuffix() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return ".cdtmp-" + hex.EncodeToString(b[:]), nil
}

// WriteFileAtomicInRoot writes r to relSlash strictly inside root via a unique sibling
// temp file, rejects symlinks at any ancestor or target path, enforces maxBytes when > 0,
// syncs to disk, and atomically renames into place.
func WriteFileAtomicInRoot(root *os.Root, relSlash string, r io.Reader, maxBytes int64, perm os.FileMode) (int64, error) {
	cleanRel, err := ValidateRelPath(relSlash)
	if err != nil {
		return 0, err
	}
	parent := path.Dir(cleanRel)
	if parent != "." {
		if err := MkdirAllInRoot(root, parent); err != nil {
			return 0, err
		}
	}
	if fi, lerr := root.Lstat(cleanRel); lerr == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return 0, fmt.Errorf("enlace simbólico bloqueado por seguridad: %q", cleanRel)
		}
		if fi.IsDir() {
			return 0, fmt.Errorf("el destino es un directorio: %q", cleanRel)
		}
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return 0, lerr
	}

	suffix, err := randomTempSuffix()
	if err != nil {
		return 0, err
	}
	tmpRel := suffix
	if parent != "." {
		tmpRel = parent + "/" + suffix
	}

	f, err := root.OpenFile(tmpRel, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
	if err != nil {
		return 0, err
	}
	cleanupTmp := func() {
		_ = root.Remove(tmpRel)
	}

	src := r
	if maxBytes > 0 {
		src = io.LimitReader(r, maxBytes+1)
	}
	n, copyErr := io.Copy(f, src)
	if copyErr != nil {
		_ = f.Close()
		cleanupTmp()
		return n, copyErr
	}
	if maxBytes > 0 && n > maxBytes {
		_ = f.Close()
		cleanupTmp()
		return n, ErrFileTooLarge
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanupTmp()
		return n, err
	}
	if err := f.Close(); err != nil {
		cleanupTmp()
		return n, err
	}

	// Re-verify target is still not a symlink immediately before rename.
	if fi, lerr := root.Lstat(cleanRel); lerr == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			cleanupTmp()
			return n, fmt.Errorf("enlace simbólico bloqueado por seguridad: %q", cleanRel)
		}
		if fi.IsDir() {
			cleanupTmp()
			return n, fmt.Errorf("el destino es un directorio: %q", cleanRel)
		}
	} else if !errors.Is(lerr, os.ErrNotExist) {
		cleanupTmp()
		return n, lerr
	}

	if err := root.Rename(tmpRel, cleanRel); err != nil {
		cleanupTmp()
		return n, err
	}
	return n, nil
}
