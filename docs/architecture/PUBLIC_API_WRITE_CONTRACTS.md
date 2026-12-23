# CraftDeck Core — Future Public Write API Contracts

**Status:** Design specification only (NOT yet implemented in `pkg/craftdeck`).  
`pkg/craftdeck` remains strictly **read-only** until the readiness gates below are green on all target OSes.

## 1. Readiness Gate (Required Before Exposing Writes)

- [ ] `.github/workflows/core-ci.yml` passing natively on `ubuntu-latest`, `macos-latest`, and `windows-latest` with **`CGO_ENABLED=1 go test -race`**.
- [ ] A `v4.x.y` tag published containing `pkg/craftdeck` and `internal/core`.
- [ ] Standalone external consumer verified **without `replace`** against the tagged GitHub module.
- [ ] Explicit `Options.ReadOnly` mode preserved (defaults safe; never silently mutates on schema mismatch unless caller opts in).

## 2. Proposed Service Contracts

All methods accept `context.Context`, validate inputs inside Core, never prompt on stdin/stdout, and return typed sentinel errors (`ErrNotFound`, `ErrInvalidPath`, `ErrAlreadyRunning`, `ErrNotRunning`, `ErrBusy`, `ErrConfirmationRequired`, `ErrUnsupportedPlatform`, `ErrUnsupportedSchema`, `ErrOperationCanceled`, `ErrClosed`).

### `ServerService` (write/lifecycle additions)

```go
type CreateServerRequest struct {
    Name       string     `json:"name"`
    Dir        string     `json:"dir"`
    Type       ServerType `json:"type"`
    MCVersion  string     `json:"mcVersion"`
    Build      string     `json:"build"`
    MemoryMB   int        `json:"memoryMB"`
    JvmPreset  string     `json:"jvmPreset"`
    JavaPath   string     `json:"javaPath"`
    Port       int        `json:"port"`
    OnlineMode bool       `json:"onlineMode"`
    AcceptEULA bool       `json:"acceptEula"`
}

type StartOptions struct {
    AcceptEULA bool `json:"acceptEula"`
}

type StopOptions struct {
    Force   bool          `json:"force"`
    Timeout time.Duration `json:"timeout"` // defaults to 30s graceful stop
}

type ImportServerRequest struct {
    Name string `json:"name"`
    Dir  string `json:"dir"`
}

type UpdateServerRequest struct {
    ID         string   `json:"id"`
    Name       string   `json:"name,omitempty"`
    Port       int      `json:"port,omitempty"`
    MemoryMB   int      `json:"memoryMB,omitempty"`
    JvmPreset  string   `json:"jvmPreset,omitempty"`
    CustomArgs string   `json:"customArgs,omitempty"`
    JavaPath   string   `json:"javaPath,omitempty"`
    Tags       []string `json:"tags,omitempty"`
}

type DeleteOptions struct {
    DeleteFiles bool `json:"deleteFiles"`
    Confirm     bool `json:"confirm"` // required when DeleteFiles == true
}

func (s *ServerService) Create(ctx context.Context, req CreateServerRequest) (Server, error)
func (s *ServerService) Import(ctx context.Context, req ImportServerRequest) (Server, error)
func (s *ServerService) UpdateConfig(ctx context.Context, req UpdateServerRequest) (Server, error)
func (s *ServerService) AcceptEULA(ctx context.Context, serverID string) error
func (s *ServerService) Start(ctx context.Context, serverID string, opts StartOptions) error
func (s *ServerService) Stop(ctx context.Context, serverID string, opts StopOptions) error
func (s *ServerService) SendCommand(ctx context.Context, serverID, command string) error
func (s *ServerService) Delete(ctx context.Context, serverID string, opts DeleteOptions) error
```

Safety invariants:
- `Start`: refuses with `ErrAlreadyRunning` if local `starting`/`running` state **or** cross-process `ServerLease` / `dir-<hash>.lock` is active. Never auto-writes `eula=true`; returns `ErrConfirmationRequired` when EULA is not accepted and `opts.AcceptEULA == false`. Uses `Engine.RuntimesDir()` exclusively (never global `CRAFTDECK_HOME`).
- `Stop`: refuses with `ErrNotRunning` if not managed locally (or reports `Ownership == "external"` without killing another controller's process unless a future explicit takeover/IPC protocol exists).
- `Delete`: refuses with `ErrAlreadyRunning` if running or leased. If `DeleteFiles && !Confirm`, returns `ErrConfirmationRequired`. Reuses existing safe-delete validation (`validateSafeDeleteDir`) and reversible move-to-trash rollback.

### `InstallerService` (new)

```go
type VersionEntry struct {
    ID      string `json:"id"`
    Type    string `json:"type"`
    MinJava int    `json:"minJava"`
    RecJava int    `json:"recJava"`
}

type BuildEntry struct {
    ID          string `json:"id"`
    Label       string `json:"label"`
    Channel     string `json:"channel"`
    Recommended bool   `json:"recommended"`
}

func (s *InstallerService) ListVersions(ctx context.Context, serverType ServerType) ([]VersionEntry, error)
func (s *InstallerService) ListBuilds(ctx context.Context, serverType ServerType, mcVersion string) ([]BuildEntry, error)
func (s *InstallerService) Install(ctx context.Context, req CreateServerRequest) (Server, error)
```

- Emits typed `EventDownloadProgress` events via `EventHandler`.
- Honors `ctx` cancellation cleanly without registering partial servers in `instances.json`.

### `JavaService` (write addition)

```go
func (s *JavaService) InstallPortable(ctx context.Context, major int) (JavaInstallation, error)
```

- Strictly installs into `Engine.RuntimesDir()`, enforces SHA-256 verification and tar/zip-slip guards, and emits `EventDownloadProgress`.

### `BackupService` (new)

```go
type BackupInfo struct {
    Name        string `json:"name"`
    Size        int64  `json:"size"`
    SizeDisplay string `json:"sizeDisplay"`
    Date        string `json:"date"`
}

type RestoreOptions struct {
    Confirm bool `json:"confirm"`
}

func (s *BackupService) List(ctx context.Context, serverID string) ([]BackupInfo, error)
func (s *BackupService) Create(ctx context.Context, serverID string) (BackupInfo, error)
func (s *BackupService) Restore(ctx context.Context, serverID, backupName string, opts RestoreOptions) error
func (s *BackupService) Delete(ctx context.Context, serverID, backupName string, confirm bool) error
```

- `Restore` and `Delete` require `confirm == true` (else `ErrConfirmationRequired`).
- `Restore` refuses if server is running locally or externally leased (`ErrAlreadyRunning`).
- `Create` on a locally running server uses `save-off` / `save-all flush` / `save-on` hooks; on an externally running server refuses or requires stopped state until IPC exists.

## 3. Release & External Consumption Procedure (Without `replace`)

Once authorized to commit and publish:

1. Commit Core stabilization changes on a branch/PR in `CraftDeck-V4` and push.
2. Wait for **both** `.github/workflows/core-ci.yml` (`ubuntu-latest`, `macos-latest`, `windows-latest` + `CGO_ENABLED=1 go test -race`) and `.github/workflows/release.yml` (`build-windows`, `build-linux`) to pass with real GitHub Actions results.
3. Bump version metadata (e.g. `4.3.0`) and push annotated tag `v4.3.0`.
4. From a clean external Go module (no `replace` directive, no `go.work`):
   ```bash
   go get github.com/Th3Monarch/CraftDeck-V4/v4@v4.3.0
   go test ./...
   ```
5. Confirm `go list -deps` contains zero `wails`, `internal/tray`, `internal/updater`, `internal/backup`, `internal/downloader`, `internal/serverfiles`, or `godbus/dbus`.
6. Only then initialize the separate `CraftDeckCLI` repository consuming `github.com/Th3Monarch/CraftDeck-V4/v4/pkg/craftdeck`.
