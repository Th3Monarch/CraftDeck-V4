package java

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/model"
	"github.com/Th3Monarch/CraftDeck-V4/v4/internal/version"
)

var versionLineRe = regexp.MustCompile(`version "([^"]+)"`)

// DetectAll scans PATH, JAVA_HOME, CraftDeck managed runtimes, and standard JDK directories.
func DetectAll() []model.JavaInstallation {
	managedDir, _ := ManagedRuntimesDir()
	return DetectAllIn(managedDir)
}

// DetectAllIn scans PATH, JAVA_HOME, the provided managed runtimes directory (when non-empty),
// and standard OS JDK directories without falling back to global CRAFTDECK_HOME.
func DetectAllIn(runtimesDir string) []model.JavaInstallation {
	candidates := make([]string, 0, 16)
	seen := make(map[string]bool)

	addCandidate := func(p string) {
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		if runtime.GOOS != "windows" {
			if resolved, rerr := filepath.EvalSymlinks(abs); rerr == nil {
				abs = resolved
			}
		}
		key := strings.ToLower(abs)
		if runtime.GOOS != "windows" {
			key = abs
		}
		if seen[key] {
			return
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			return
		}
		seen[key] = true
		candidates = append(candidates, abs)
	}

	exeName := "java"
	if runtime.GOOS == "windows" {
		exeName = "java.exe"
	}

	var defaultPath string
	if pathJava, err := exec.LookPath(exeName); err == nil {
		if resolved, err := filepath.EvalSymlinks(pathJava); err == nil {
			pathJava = resolved
		}
		defaultPath = strings.ToLower(pathJava)
		addCandidate(pathJava)
	}

	if javaHome := os.Getenv("JAVA_HOME"); javaHome != "" {
		addCandidate(filepath.Join(javaHome, "bin", exeName))
	}

	// Scan the explicitly provided managed runtimes directory (if any).
	managedDir := strings.TrimSpace(runtimesDir)
	managedLower := ""
	if managedDir != "" {
		if absM, err := filepath.Abs(managedDir); err == nil {
			if runtime.GOOS != "windows" {
				if resolved, rerr := filepath.EvalSymlinks(absM); rerr == nil {
					absM = resolved
				}
			}
			managedLower = strings.ToLower(absM)
		}
		if entries, err := os.ReadDir(managedDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					if bin := findJavaBinaryInDir(filepath.Join(managedDir, e.Name())); bin != "" {
						addCandidate(bin)
					}
				}
			}
		}
	}

	// Scan common Windows or Linux JDK install roots
	if runtime.GOOS == "windows" {
		roots := []string{
			filepath.Join(os.Getenv("ProgramFiles"), "Eclipse Adoptium"),
			filepath.Join(os.Getenv("ProgramFiles"), "Java"),
			filepath.Join(os.Getenv("ProgramFiles"), "Microsoft"),
			filepath.Join(os.Getenv("ProgramFiles"), "Zulu"),
			filepath.Join(os.Getenv("ProgramFiles"), "Amazon Corretto"),
			filepath.Join(os.Getenv("ProgramFiles"), "BellSoft"),
			filepath.Join(os.Getenv("ProgramFiles"), "Semeru"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Eclipse Adoptium"),
		}
		for _, root := range roots {
			entries, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() {
					addCandidate(filepath.Join(root, e.Name(), "bin", exeName))
				}
			}
		}
	} else if runtime.GOOS == "linux" {
		roots := []string{
			"/usr/lib/jvm",
			"/usr/lib64/jvm",
			"/usr/java",
			"/opt/jdk",
			"/opt",
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			roots = append(roots,
				filepath.Join(home, ".sdkman", "candidates", "java"),
				filepath.Join(home, ".jdks"),
			)
		}
		for _, root := range roots {
			entries, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
					addCandidate(filepath.Join(root, e.Name(), "bin", exeName))
				}
			}
		}
	} else if runtime.GOOS == "darwin" {
		roots := []string{
			"/Library/Java/JavaVirtualMachines",
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			roots = append(roots, filepath.Join(home, "Library", "Java", "JavaVirtualMachines"))
		}
		for _, root := range roots {
			entries, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
					addCandidate(filepath.Join(root, e.Name(), "Contents", "Home", "bin", exeName))
				}
			}
		}
	}

	results := make([]model.JavaInstallation, 0, len(candidates))
	for _, path := range candidates {
		inst, ok := ProbeBinary(path)
		if !ok {
			continue
		}
		if defaultPath != "" && strings.ToLower(path) == defaultPath {
			inst.IsDefault = true
		}
		if managedLower != "" && strings.HasPrefix(strings.ToLower(path), managedLower) {
			inst.IsManaged = true
		}
		results = append(results, inst)
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].MajorVersion != results[j].MajorVersion {
			return results[i].MajorVersion > results[j].MajorVersion
		}
		return results[i].IsDefault && !results[j].IsDefault
	})

	return results
}

// ProbeBinary executes `<javaPath> -version` and parses its version metadata.
func ProbeBinary(javaPath string) (model.JavaInstallation, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, javaPath, "-version")
	configureSilentCmd(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return model.JavaInstallation{}, false
	}

	text := string(out)
	verStr := ""
	if m := versionLineRe.FindStringSubmatch(text); m != nil {
		verStr = m[1]
	}
	major := ParseMajorVersion(verStr)
	if major == 0 {
		return model.JavaInstallation{}, false
	}

	vendor := detectVendor(text)
	return model.JavaInstallation{
		Path:         javaPath,
		Version:      verStr,
		MajorVersion: major,
		Vendor:       vendor,
	}, true
}

// ParseMajorVersion extracts the major Java version (e.g. "1.8.0_402" -> 8, "21.0.4" -> 21, "25.0.4" -> 25).
func ParseMajorVersion(ver string) int {
	if ver == "" {
		return 0
	}
	clean := strings.TrimSpace(ver)
	parts := strings.Split(clean, ".")
	if len(parts) == 0 {
		return 0
	}
	first, err := strconv.Atoi(stripNonDigits(parts[0]))
	if err != nil {
		return 0
	}
	if first == 1 && len(parts) > 1 {
		second, err := strconv.Atoi(stripNonDigits(parts[1]))
		if err == nil {
			return second
		}
	}
	return first
}

func stripNonDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			break
		}
	}
	return b.String()
}

func detectVendor(output string) string {
	lower := strings.ToLower(output)
	switch {
	case strings.Contains(lower, "temurin") || strings.Contains(lower, "adoptium"):
		return "Eclipse Temurin"
	case strings.Contains(lower, "microsoft"):
		return "Microsoft OpenJDK"
	case strings.Contains(lower, "zulu"):
		return "Azul Zulu"
	case strings.Contains(lower, "corretto"):
		return "Amazon Corretto"
	case strings.Contains(lower, "graal"):
		return "GraalVM"
	case strings.Contains(lower, "openjdk"):
		return "OpenJDK"
	default:
		return "Java"
	}
}

// CheckCompatibility checks installed Java runtimes against a Minecraft version.
func CheckCompatibility(mcVersion string, preferredPath string) model.JavaCheckResult {
	managedDir, _ := ManagedRuntimesDir()
	return CheckCompatibilityIn(mcVersion, preferredPath, managedDir)
}

// CheckCompatibilityIn checks Java runtimes using an explicit managed runtimes directory
// (when empty, global CRAFTDECK_HOME is not scanned).
func CheckCompatibilityIn(mcVersion, preferredPath, runtimesDir string) model.JavaCheckResult {
	minJava, recJava := version.JavaRequirement(mcVersion)
	installs := DetectAllIn(runtimesDir)

	res := model.JavaCheckResult{
		MCVersion:     mcVersion,
		MinJava:       minJava,
		RecJava:       recJava,
		Installations: installs,
	}

	if preferredPath != "" {
		if inst, ok := ProbeBinary(preferredPath); ok {
			res.SelectedPath = inst.Path
			res.SelectedMajor = inst.MajorVersion
			res.Compatible = inst.MajorVersion >= minJava
			if res.Compatible {
				res.Message = fmt.Sprintf("Java %d (%s) compatible con Minecraft %s", inst.MajorVersion, inst.Vendor, mcVersion)
			} else {
				res.Message = fmt.Sprintf("Java %d es antiguo para Minecraft %s (requiere Java %d+)", inst.MajorVersion, mcVersion, minJava)
			}
			return res
		}
	}

	// Pick best matching installation: exact recommended match first, then lowest >= minJava, then highest available.
	var best *model.JavaInstallation
	for i := range installs {
		inst := &installs[i]
		if inst.MajorVersion == recJava {
			best = inst
			break
		}
	}
	if best == nil {
		for i := range installs {
			inst := &installs[i]
			if inst.MajorVersion >= minJava {
				if best == nil || inst.MajorVersion < best.MajorVersion {
					best = inst
				}
			}
		}
	}
	if best == nil && len(installs) > 0 {
		best = &installs[0]
	}

	if best == nil {
		res.Compatible = false
		res.Message = fmt.Sprintf("No se detectó Java instalado. Minecraft %s requiere Java %d+.", mcVersion, minJava)
		return res
	}

	res.SelectedPath = best.Path
	res.SelectedMajor = best.MajorVersion
	res.Compatible = best.MajorVersion >= minJava
	if res.Compatible {
		res.Message = fmt.Sprintf("Java %d (%s) listo para Minecraft %s", best.MajorVersion, best.Vendor, mcVersion)
	} else {
		res.Message = fmt.Sprintf("Java %d instalado, pero Minecraft %s requiere Java %d+", best.MajorVersion, mcVersion, minJava)
	}
	return res
}
