package version

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	semverRe   = regexp.MustCompile(`^(\d+)\.(\d+)(?:\.(\d+))?(?:-(.+))?$`)
	snapshotRe = regexp.MustCompile(`^(\d{2})w(\d{2})([a-z])$`)
)

// Parsed represents a comparable Minecraft version (supports legacy 1.x.y, CalVer 26.x.y, and snapshots).
type Parsed struct {
	Raw        string
	Major      int
	Minor      int
	Patch      int
	PreRelease string
	IsSnapshot bool
	SnapYear   int
	SnapWeek   int
	SnapLetter string
	Valid      bool
}

// Parse parses a Minecraft version string.
func Parse(raw string) Parsed {
	s := strings.TrimSpace(raw)
	p := Parsed{Raw: s}

	if m := semverRe.FindStringSubmatch(s); m != nil {
		p.Major, _ = strconv.Atoi(m[1])
		p.Minor, _ = strconv.Atoi(m[2])
		if m[3] != "" {
			p.Patch, _ = strconv.Atoi(m[3])
		}
		p.PreRelease = m[4]
		p.Valid = true
		return p
	}

	if m := snapshotRe.FindStringSubmatch(s); m != nil {
		p.IsSnapshot = true
		p.SnapYear, _ = strconv.Atoi(m[1])
		p.SnapWeek, _ = strconv.Atoi(m[2])
		p.SnapLetter = m[3]
		p.Valid = true
		return p
	}

	return p
}

// Compare returns >0 if a > b, <0 if a < b, and 0 if equal.
// Handles both legacy 1.x.y and 2026+ CalVer (26.x.y > 1.21.x > 1.9.x).
func Compare(a, b string) int {
	pa := Parse(a)
	pb := Parse(b)

	if pa.Valid && !pb.Valid {
		return 1
	}
	if !pa.Valid && pb.Valid {
		return -1
	}
	if !pa.Valid && !pb.Valid {
		return strings.Compare(a, b)
	}

	// Numeric versions rank above raw weekly snapshots when mixed without release dates.
	if pa.IsSnapshot != pb.IsSnapshot {
		if pa.IsSnapshot {
			return -1
		}
		return 1
	}

	if pa.IsSnapshot && pb.IsSnapshot {
		if pa.SnapYear != pb.SnapYear {
			return compareInt(pa.SnapYear, pb.SnapYear)
		}
		if pa.SnapWeek != pb.SnapWeek {
			return compareInt(pa.SnapWeek, pb.SnapWeek)
		}
		return strings.Compare(pa.SnapLetter, pb.SnapLetter)
	}

	if pa.Major != pb.Major {
		return compareInt(pa.Major, pb.Major)
	}
	if pa.Minor != pb.Minor {
		return compareInt(pa.Minor, pb.Minor)
	}
	if pa.Patch != pb.Patch {
		return compareInt(pa.Patch, pb.Patch)
	}

	// Stable release (empty PreRelease) > pre-release (rc/pre/beta/alpha)
	if pa.PreRelease == "" && pb.PreRelease != "" {
		return 1
	}
	if pa.PreRelease != "" && pb.PreRelease == "" {
		return -1
	}
	return comparePreRelease(pa.PreRelease, pb.PreRelease)
}

func comparePreRelease(a, b string) int {
	if a == b {
		return 0
	}
	ra := preRank(a)
	rb := preRank(b)
	if ra != rb {
		return compareInt(ra, rb)
	}
	na := trailingNumber(a)
	nb := trailingNumber(b)
	if na != nb {
		return compareInt(na, nb)
	}
	return strings.Compare(a, b)
}

func preRank(s string) int {
	lower := strings.ToLower(s)
	switch {
	case strings.Contains(lower, "rc"):
		return 3
	case strings.Contains(lower, "pre"):
		return 2
	case strings.Contains(lower, "beta"):
		return 1
	default:
		return 0
	}
}

func trailingNumber(s string) int {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == len(s) {
		return 0
	}
	n, _ := strconv.Atoi(s[i:])
	return n
}

func compareInt(a, b int) int {
	if a > b {
		return 1
	}
	if a < b {
		return -1
	}
	return 0
}

// SortDesc sorts a slice of Minecraft versions from newest to oldest.
func SortDesc(versions []string) {
	sort.SliceStable(versions, func(i, j int) bool {
		return Compare(versions[i], versions[j]) > 0
	})
}

// JavaRequirement returns (minimum Java major version, recommended Java major version) for a MC version.
func JavaRequirement(mcVersion string) (int, int) {
	p := Parse(mcVersion)
	if !p.Valid {
		return 21, 21
	}

	if p.IsSnapshot {
		switch {
		case p.SnapYear >= 26:
			return 25, 25
		case p.SnapYear >= 24:
			return 21, 21
		case p.SnapYear >= 22:
			return 17, 17
		default:
			return 8, 17
		}
	}

	// CalVer Minecraft 26.1+ requires Java 25
	if p.Major >= 26 {
		return 25, 25
	}

	// Legacy 1.x series
	if p.Major == 1 {
		switch {
		case p.Minor >= 21:
			return 21, 21
		case p.Minor == 20 && p.Patch >= 5:
			return 21, 21
		case p.Minor >= 18:
			return 17, 17
		case p.Minor == 17:
			return 16, 17
		default:
			return 8, 8
		}
	}

	return 21, 21
}

// IsModernArgsVersion returns true for Minecraft versions where Forge/NeoForge use
// --installServer and @libraries/.../win_args.txt (1.17+ and 26.x+).
func IsModernArgsVersion(mcVersion string) bool {
	p := Parse(mcVersion)
	if !p.Valid {
		return true
	}
	if p.Major >= 26 {
		return true
	}
	if p.Major == 1 && p.Minor >= 17 {
		return true
	}
	return false
}
