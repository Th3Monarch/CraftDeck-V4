// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Manuel Guia (Th3Monarch) <craftdeckv4@gmail.com>

package model

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/safefs"
)

// ValidateLaunchMode ensures mode belongs to the allowed server launch modes.
func ValidateLaunchMode(mode LaunchMode) error {
	switch mode {
	case "", LaunchModeJar, LaunchModeArgsFile:
		return nil
	default:
		return fmt.Errorf("modo de lanzamiento no permitido: %q", mode)
	}
}

// ValidateLaunchFilePath ensures rawPath is a safe relative path without leading '-',
// traversal, absolute roots, colons, or symlinks, and optionally matches requiredExt
// and points to an existing regular file strictly inside serverDir.
func ValidateLaunchFilePath(serverDir, rawPath, requiredExt string, mustExist bool) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		if mustExist {
			return "", errors.New("falta el archivo de lanzamiento del servidor")
		}
		return "", nil
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", fmt.Errorf("nombre de archivo de lanzamiento inválido: %q", rawPath)
	}
	rel, err := safefs.ValidateRelPath(trimmed)
	if err != nil {
		return "", fmt.Errorf("ruta de lanzamiento no permitida (%q): %w", rawPath, err)
	}
	if requiredExt != "" && !strings.EqualFold(path.Ext(rel), requiredExt) {
		return "", fmt.Errorf("extensión no permitida en archivo de lanzamiento (%q; se esperaba %s)", rawPath, requiredExt)
	}
	if strings.TrimSpace(serverDir) != "" {
		full, err := safefs.CheckNoSymlinkPath(serverDir, rel)
		if err != nil {
			return "", fmt.Errorf("ruta de lanzamiento insegura (%q): %w", rawPath, err)
		}
		if mustExist {
			fi, lerr := os.Lstat(full)
			if lerr != nil {
				return "", fmt.Errorf("no se encontró el archivo de lanzamiento %q: %w", rel, lerr)
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("el archivo de lanzamiento no puede ser un enlace simbólico: %q", rel)
			}
			if !fi.Mode().IsRegular() {
				return "", fmt.Errorf("el archivo de lanzamiento no es un archivo regular: %q", rel)
			}
		}
	}
	return filepath.FromSlash(rel), nil
}

// dangerousJVMFlagPrefixes lists JVM flags capable of arbitrary code execution,
// agent loading, arbitrary argfile inclusion, or classpath/entrypoint hijacking.
var dangerousJVMFlagPrefixes = []string{
	"-javaagent",
	"-agentlib",
	"-agentpath",
	"-xrun",
	"-xbootclasspath",
	"--patch-module",
	"-xx:onerror",
	"-xx:onoutofmemoryerror",
	"-xx:compilecommandfile",
	"-xx:errorfile",
}

var dangerousJVMExactFlags = map[string]bool{
	"-cp":          true,
	"-classpath":   true,
	"--class-path": true,
	"-jar":         true,
	"-m":           true,
	"--module":     true,
}

func tokenizeArgs(raw string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	var quote rune
	escaped := false

	for _, r := range raw {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			inToken = true
			continue
		}
		if quote == 0 {
			switch r {
			case '\\':
				cur.WriteRune(r)
				inToken = true
			case '"', '\'':
				quote = r
				inToken = true
			case ' ', '\t':
				if inToken {
					tokens = append(tokens, cur.String())
					cur.Reset()
					inToken = false
				}
			default:
				cur.WriteRune(r)
				inToken = true
			}
		} else {
			if r == '\\' && quote == '"' {
				escaped = true
				continue
			}
			if r == quote {
				quote = 0
				continue
			}
			cur.WriteRune(r)
			inToken = true
		}
	}
	if escaped || quote != 0 {
		return nil, errors.New("comillas sin cerrar en argumentos JVM personalizados")
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

// ParseAndValidateCustomArgs tokenizes JVM custom args without a shell and rejects
// shell metacharacters, argfiles (@...), and dangerous code-execution/agent flags.
// Legitimate memory, GC, Forge/FML, and Geyser properties are preserved verbatim.
func ParseAndValidateCustomArgs(raw string) ([]string, error) {
	if strings.ContainsAny(raw, "\x00\r\n") {
		return nil, errors.New("los argumentos JVM no pueden contener saltos de línea ni bytes nulos")
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if strings.ContainsAny(trimmed, ";|&`<>") || strings.Contains(trimmed, "$(") {
		return nil, errors.New("los argumentos JVM no pueden contener metacaracteres de shell")
	}

	tokens, err := tokenizeArgs(trimmed)
	if err != nil {
		return nil, err
	}
	for _, tok := range tokens {
		if strings.HasPrefix(tok, "@") {
			return nil, fmt.Errorf("no se permiten archivos de argumentos (@...) en argumentos personalizados: %q", tok)
		}
		low := strings.ToLower(tok)
		if dangerousJVMExactFlags[low] {
			return nil, fmt.Errorf("argumento JVM bloqueado por seguridad: %q", tok)
		}
		for _, prefix := range dangerousJVMFlagPrefixes {
			if low == prefix || strings.HasPrefix(low, prefix+":") || strings.HasPrefix(low, prefix+"=") {
				return nil, fmt.Errorf("argumento JVM bloqueado por seguridad: %q", tok)
			}
		}
		if !strings.HasPrefix(tok, "-") {
			return nil, fmt.Errorf("argumento posicional no permitido en argumentos JVM personalizados: %q", tok)
		}
	}
	return tokens, nil
}

// ValidateManifestLaunchConfig validates untrusted launch fields from a .craftdeck manifest.
func ValidateManifestLaunchConfig(m CraftDeckManifest) error {
	if err := ValidateLaunchMode(m.LaunchMode); err != nil {
		return err
	}
	if strings.TrimSpace(m.JarFile) != "" {
		if _, err := ValidateLaunchFilePath("", m.JarFile, ".jar", false); err != nil {
			return err
		}
	}
	if strings.TrimSpace(m.ArgsFile) != "" {
		if _, err := ValidateLaunchFilePath("", m.ArgsFile, ".txt", false); err != nil {
			return err
		}
	}
	if strings.TrimSpace(m.CustomArgs) != "" {
		if _, err := ParseAndValidateCustomArgs(m.CustomArgs); err != nil {
			return err
		}
	}
	return nil
}

// UntrustedLaunchWarnings returns human-readable launch configuration items that
// warrant explicit user review before importing a .craftdeck package.
func UntrustedLaunchWarnings(m CraftDeckManifest) []string {
	var warnings []string
	if strings.TrimSpace(m.CustomArgs) != "" {
		warnings = append(warnings, fmt.Sprintf("customArgs: %s", strings.TrimSpace(m.CustomArgs)))
	}
	if m.LaunchMode == LaunchModeArgsFile || strings.TrimSpace(m.ArgsFile) != "" {
		warnings = append(warnings, fmt.Sprintf("argsFile (%s): %s", m.LaunchMode, strings.TrimSpace(m.ArgsFile)))
	}
	if strings.TrimSpace(m.JarFile) != "" && strings.Contains(strings.ReplaceAll(m.JarFile, "\\", "/"), "/") {
		warnings = append(warnings, fmt.Sprintf("jarFile: %s", strings.TrimSpace(m.JarFile)))
	}
	if len(m.QuickCommands) > 0 {
		warnings = append(warnings, fmt.Sprintf("quickCommands: %d", len(m.QuickCommands)))
	}
	return warnings
}
