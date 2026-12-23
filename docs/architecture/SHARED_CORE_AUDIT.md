# CraftDeck Shared Core — Gap Audit & Phase 1 Decisions

**Status:** Phase 1 & initial Phase 2 read-only facade implemented (no commits, no CLI repo created).  
**Base audited:** `CraftDeck-V4` `v4.2.1` against the Shared Core architecture pack.

## 1. Gap Audit: Current Architecture vs Target

| Area | Before This Change | Target (`CLI/docs/architecture`) | Current Status |
|---|---|---|---|
| **Go module path & SIV** | `module minecraft-server-manager` (not importable from another repo) | Canonical GitHub module path with Go SIV `/v4` for existing `v4.x.y` tags | **Done:** normalized to `github.com/Th3Monarch/CraftDeck-V4/v4` across `go.mod`, 90 Go files (213 imports), and release build scripts (`scripts/build-installer.ps1`, `scripts/build-linux.sh`). |
| **Wails coupling** | Wails imported only in `main.go`, `app.go`, `app_packages.go`, `app_servers.go`; zero Wails imports in `internal/*` | `pkg/craftdeck` and `internal/*` free of Wails and desktop UI | **Verified:** `pkg/craftdeck` has zero dependencies on `github.com/wailsapp/wails` or `internal/tray`. |
| **Shared data home override** | `internal/paths.AppConfigDir()` used only `os.UserConfigDir()` | Shared `CRAFTDECK_HOME` env override (and explicit `Options.DataDir`) | **Done:** `paths.EnvHome = "CRAFTDECK_HOME"` supported with unit tests; default Windows/Linux/macOS paths unchanged. |
| **Diagnostics composition** | `analyzeInstanceDiagnostics` duplicated crash-dir gating and Java mismatch reconciliation in `app_servers.go` | Shared Core service callable without Desktop | **Done:** extracted `diagnostics.AnalyzeServer` and reused by both `App` and `pkg/craftdeck`. |
| **Public Core API** | No `pkg/` directory; external repos cannot import `internal/*` | `pkg/craftdeck` facade with UI-neutral DTOs, errors, events, and `context.Context` | **Phase 1 done:** minimal read-only vertical slice (`New`, `Close`, `SystemInfo`, `Servers`, `Java`, `Diagnostics`). No stub services added for unmigrated domains. |
| **Frontend contracts** | Wails bindings generated in `frontend/wailsjs/*` | 100% unchanged during Core extraction | **Preserved:** zero signature changes on Desktop `*App`. |
| **Store concurrency** | `internal/store` uses in-process `sync.RWMutex` only | Cross-process file locking with timeout & `ErrStoreBusy` | **Deferred (Phase 6):** documented with `shortcut:` comment in `pkg/craftdeck/craftdeck.go`. |
| **Process lifecycle** | `internal/runner.Manager` tracks child processes in memory | Cross-process `ServerLease` + PID/start-time identity verification | **Deferred (Phase 6):** write/lifecycle APIs intentionally withheld until locking & leases exist. |
| **Desktop delegation** | Desktop `App` owns `store.Store`, `runner.Manager`, and services directly | Desktop `NewApp` wraps `pkg/craftdeck.App` | **Deferred (Phase 3):** avoided opening a duplicate `store.Store` inside Desktop before write APIs are exposed. |

## 2. Module Reusability Classification

### Reusable without Wails (direct Core engines)
- `internal/paths`, `internal/version`, `internal/model`, `internal/safefs`, `internal/safenet`
- `internal/store` (single-process safe today; needs cross-process file lock for concurrent Desktop + CLI writes)
- `internal/runner` (in-memory process control today; needs `ServerLease` for cross-process control)
- `internal/java`, `internal/diagnostics`, `internal/downloader`, `internal/updater`
- `internal/backup`, `internal/craftdeckpkg`, `internal/files`, `internal/serverfiles`, `internal/worlds`, `internal/media`
- `internal/modrinth`, `internal/curseforge`, `internal/modpacks`
- `internal/network`, `internal/connect`, `internal/scheduler`

### Reusable only via UI-neutral adapters (OAuth/browser/events/prompts)
- `internal/account`, `internal/gdrive`, `internal/discord` — require explicit browser URL handling and credential/event adapters.
- `internal/assistant` — requires runtime snapshot injection, auth token provider, and streaming event callback.

### Desktop-only (must stay outside Core)
- `main.go`, `app*.go` (Wails lifecycle, window/dialogs, `EventsEmit`, `BrowserOpenURL`)
- `internal/tray`
- `frontend/` (Vite + TypeScript + `wailsjs/`)
- `cmd/craftdeck-relay` (separate auxiliary relay binary; not CraftDeckCLI)

## 3. Key Technical Decisions

1. **Go SIV `/v4` suffix (`github.com/Th3Monarch/CraftDeck-V4/v4`):** Existing git tags `v4.0.0`–`v4.2.1` require `/v4` in `module` so external Go modules can resolve releases with `go get`.
2. **Minimal read-only facade first (no stub bloat):** `pkg/craftdeck` implements only `Servers` (read), `Java` (detect/check), `Diagnostics`, and `SystemInfo`, plus typed sentinel errors, `Logger`, and `EventHandler` contracts. Write/control services (`Start`, `Stop`, `Create`, `Delete`, `Installers`, `Addons`, `Backups`, `Worlds`, `Network`) are added incrementally once contracts and locking are ready.
3. **Non-destructive `craftdeck.New`:** Opening Core never calls `EnsureProfilesReady()` or `AssignOrphanServers()`, guaranteeing read-only consumers never mutate existing `instances.json` or `settings.json`.
4. **No duplicate `store.Store` in Desktop:** Desktop keeps owning its single `store.Store` until Phase 3 exposes write APIs and transfers ownership cleanly to `pkg/craftdeck.App`.
5. **No schema or data changes:** `instances.json` (schema v5) and `settings.json` (schema v8) formats remain untouched. `frontend/package.json` (`minecraft-server-manager-ui`) is npm-only and left unchanged.

## 4. Next Incremental Phases

1. **Publish module-path tag:** Review and tag the next `v4.x.y` release after validating CI builds (`build-windows` and `build-linux`).
2. **Cross-process safety (Phase 6 prerequisite for writes):** Add OS file locks (`ErrStoreBusy`) in `internal/store` and `ServerLease` with PID/start-time verification in `internal/runner`.
3. **Expand `pkg/craftdeck` write & domain APIs (Phase 4):** Servers CRUD/lifecycle, Java install, installers, addons/modpacks, backups/packages, worlds/files, network/connect.
4. **Migrate Desktop delegation (Phase 3):** Have `NewApp` construct `pkg/craftdeck.App` and delegate use cases one domain at a time while preserving `frontend/wailsjs/*`.
5. **Create `CraftDeckCLI` repository (Phase 5):** Separate Go + Cobra repo importing only `github.com/Th3Monarch/CraftDeck-V4/v4/pkg/craftdeck`.
