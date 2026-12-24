# CraftDeck Core — Separated Release & Versioning Policy

This repository (`github.com/Th3Monarch/CraftDeck-V4/v4`) hosts both **CraftDeck Desktop** (Wails app) and the reusable **CraftDeck Core** Go module (`pkg/craftdeck`). Their release pipelines are intentionally separated so publishing a Core Go module prerelease never builds Desktop installers, triggers SignPath signing, or alters Desktop `/releases/latest`.

## 1. Version Coherence

| Artifact | Value Today | On Core-only Tag (`v4.2.2-core.1`) | On Full Desktop + Core Tag (`v4.3.0`) |
|---|---|---|---|
| **Go module path** (`go.mod`) | `github.com/Th3Monarch/CraftDeck-V4/v4` | Unchanged | Unchanged |
| **Go module tag** (Git) | `v4.2.1` (latest stable) | `v4.2.2-core.1` | `v4.3.0` |
| **Core API `SystemInfo.CoreVersion`** | `4.2.1` (in-repo) | `4.2.2-core.1` (resolved from `debug.ReadBuildInfo()` in external consumers) | `4.3.0` (resolved from `debug.ReadBuildInfo()`) |
| **Desktop `buildinfo.Version`** | `4.2.1` | Remains `4.2.1` | Bumped to `4.3.0` |
| **Desktop `wails.json` `productVersion`** | `4.2.1` | Remains `4.2.1` | Bumped to `4.3.0` |
| **Desktop updater (`/releases/latest`)** | Tracks `v4.2.1` | **Untouched** (no Desktop release created) | Tracks `v4.3.0` (`prerelease: false`) |

> **Local `replace` / `go.work` consumers:** when an external consumer builds against a local path `replace` (or an unversioned `go.work` checkout whose build info reports `""` or `"(devel)"`), `SystemInfo.CoreVersion` appends `-dev` (e.g. `4.2.1-dev`) so local builds are never mistaken for published releases. Desktop itself always continues reporting `4.2.1`.

## 2. Pipeline Separation Matrix

| Git Event / Ref | `release.yml` (Desktop) | `core-ci.yml` (Go Core) | `releases/latest` |
|---|---|---|---|
| Push / PR to `main` | Builds Windows + Linux (no release) | Native Win/Linux/macOS (`-race`) + external consumer | Untouched |
| Tag `v*-core.*` (e.g. `v4.2.2-core.1`) | **Excluded** at trigger, job, SignPath, and publish levels | **Runs** full matrix + `-race` + external consumer (`cancel-in-progress: false`) | **Untouched** |
| Tag `v*-beta.*` / `v*-rc.*` (Desktop prerelease) | Builds & publishes with `prerelease: true` | **Runs** full matrix + `-race` + external consumer | **Untouched** (marked prerelease) |
| Stable tag `v4.X.Y` (e.g. `v4.3.0`) | Builds Windows + Linux, optional SignPath, publishes with `prerelease: false` | **Runs** full matrix + `-race` + external consumer | Updated to `v4.X.Y` |
| Non-`v` tag (e.g. `core-1.0.0`) | Not triggered | Not triggered | Untouched |

Automated verification lives in `internal/buildinfo/release_policy_test.go`.

## 3. Publishing a Core Prerelease (`v4.2.2-core.1`)

Do **not** bump `buildinfo.Version`, `wails.json`, `frontend/package.json`, `craftdeck.nsi`, or `scripts/build-linux.sh` for a Core-only prerelease.

1. Ensure the target commit on `main` has passed `Core Multiplatform CI` across Windows, Linux, and macOS.
2. Create and push the annotated tag (only when explicitly authorized):
   ```powershell
   git tag -a v4.2.2-core.1 -m "CraftDeck Core v4.2.2-core.1 (read-only Go API prerelease)"
   git push origin v4.2.2-core.1
   ```
3. Confirm in GitHub Actions:
   - `Core Multiplatform CI` triggers and completes green on `v4.2.2-core.1`.
   - `Build & Release CraftDeck` (`release.yml`) does **not** trigger.
   - GitHub `/releases/latest` remains at the latest stable Desktop release (`v4.2.1`).
4. Validate external consumption without `replace`:
   ```powershell
   $env:GOPROXY = "https://proxy.golang.org,direct"
   go get github.com/Th3Monarch/CraftDeck-V4/v4@v4.2.2-core.1
   ```
   (Or run the external consumer verification harness script with `-Version v4.2.2-core.1`.)

When a future full Desktop release (e.g. `v4.3.0`) is tagged, Go SemVer naturally orders `v4.3.0 > v4.2.2-core.1`, so external consumers upgrade cleanly.
