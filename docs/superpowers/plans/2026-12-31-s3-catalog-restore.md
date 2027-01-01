# S3 Catalog and First-Run Restore Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A replacement Pannier pointed at the original cell's S3 (or `file://`) bag with ingest keys can List+Get a GET-able catalog (including schedules), paste the vault engine password, and restore every parcel Pannier bags write-beside under DataDir.

**Architecture:** Keep the path-style HTTP SigV4 client. Add `ObjectStore.Get` (still no Head/Delete). New `internal/catalog` encodes append-only timestamped JSON under relative key prefix `catalog/`. Pipeline Puts after off-side copy; PATCH Puts then writes YAML. `--setup` is restore-only: remap this-host paths, write password/ingest files 0600, hydrate `bags.json`, copy-back Locked Packs for kopia only.

**Tech Stack:** Go module `pannier.dev`, existing `pannierd` + embed HTML/JS, `file://` FileStore and HTTP S3, engines as subprocesses (fake in tests), systemd user timers when present.

**Spec:** `docs/superpowers/specs/2026-12-31-s3-catalog-restore-design.md`

## Global Constraints

- Module `pannier.dev`. Engines stay subprocesses. Do not import `github.com/kopia/kopia`.
- One house destination. `ValidateCell` still rejects extra remotes and non-empty `satchels`.
- Ingest IAM stays ListBucket + PutObject + GetObject, no DeleteObject (`configs/iam-ingest.json`).
- Object Lock / Locked Packs: **new keys only**. Never overwrite, never delete catalog objects.
- Pack-copy ignores keys whose relative path starts with `catalog/`. Packs keep today's prefix layout.
- Redact before any catalog Put, same rules as `config.Redact`: secret **paths** stay, inline keys become `***`, no `maintenanceCreds` on a cell.
- Console password is still `PANNIER_PASSWORD` or a generated file. It is not the engine password.
- Public tree stays generic. No employer, customer, or cluster names.
- `--setup` is restore-only. Empty `catalog/` fails closed. Do not bootstrap a new cell from `--setup`.
- Catalog Put failure fails the operation. Best-effort catalog is not allowed.
- Engine binary is not installed by pannierd. LookPath only (skip for `fake`).
- Locked Packs copy-back is kopia only. restic/borg restore from Live Engine Repo.
- This spec's restore bar is write-beside under DataDir. `pathInside` still refuses `/var/lib/etcd`.
- Signed commits: `gpg-git-commit -C <repo> --title '…' -- -F msgfile`. Never `--no-gpg-sign`. Title Case subjects. Stage only the task's files on this dirty tree.
- Verify: `go test ./...` from the repo root.

## Review Focus

- List GET (`/bucket?list-type=2`) mixed with object GET (`/bucket/{prefix}{key}`): object Get must return bytes, not ListBucket XML. Task 1 `TestHTTPStoreGetVsList`.
- Same-second catalog Put under Object Lock: second object uses `-2`, never overwrite. Task 2 `TestObjectKeyCollision`.
- `--setup` on a packs-only prefix: fail closed, do not write `config.Default()` YAML. Task 5 `TestSetupEmptyCatalogFailsClosed`.
- HTTP Get of a body larger than roundTrip's 8MiB cap: Get must stream; truncated success is a bug. Task 1 `TestHTTPStoreGetStreamsPastEightMiB`.
- Named dump `dumpMode=overwrite` with target `/var/lib/etcd`: still 400 via `pathInside`. Task 6 `TestRestoreDumpModeStaysUnderDataDir`.

## File map

| File | Responsibility |
|------|----------------|
| `internal/s3/packcopy.go` | `ObjectStore.Get`; FileStore Get; CopyMissing skip `catalog/`; new `CopyBack` |
| `internal/s3/http.go` | HTTP Get streams object body; List stays query `list-type=2` |
| `internal/catalog/*.go` | Cell/bags schema 1, keys, Newest, Encode/Decode, Build, Put, Apply |
| `internal/pipeline/backup.go` | Publish catalog after off-side copy when Remotes non-empty |
| `internal/pipeline/bags.go` | `LoadBags`/`SaveBags` (moved out of `server` so pipeline can merge history without an import cycle) |
| `internal/server/server.go` | PATCH Put-then-Write; `restoreReq.DumpMode`; call `pipeline.SaveBags` |
| `internal/setup/*.go` | `--setup` Answers, Run, Prompt, timers, TTY picker |
| `cmd/pannierd/main.go` | `-setup` before default-YAML write |
| `web/app.js`, `web/index.html` | overwrite vs new radios for `db.dump` |
| `docs/SPLIT-KEY-S3.md`, `docs/PLAN.md`, `docs/ARCHITECTURE.md` | Catalog prefix, vault password, split-unlock note |

Do not implement DualKeyWell, start-test live restore, PVC discover, Svelte, AWS SDK, OpenRC, or Listen Bind/Allow From.

---

### Task 1: ObjectStore.Get

**Files:**
- Modify: `internal/s3/packcopy.go` (`ObjectStore`, `FileStore`)
- Modify: `internal/s3/http.go` (`HTTPStore`)
- Modify: `internal/s3/http_test.go`
- Modify: `internal/s3/packcopy_test.go`
- Test: those `*_test.go` files

**Interfaces:**
- Consumes: existing `ObjectStore.List/Put`, `safeJoin`, `HTTPStore.prefix` (keys relative to `Options.Prefix`)
- Produces: `Get(ctx context.Context, key string) (io.ReadCloser, error)` on `ObjectStore`. Caller closes. Missing key: wrapped `os.ErrNotExist` (FileStore) or HTTP 404 error (HTTPStore). Still no Head, no Delete. `CopyMissing` still must not call Get.

- [ ] **Step 1: Write the failing tests**

`TestFileStoreGetRoundTrip`: Put `catalog/x.json` `"hi"`, Get, read `"hi"`, close. Get `missing` → `os.IsNotExist`.

`TestHTTPStoreGetVsList`: httptest stores objects. GET with `list-type=2` returns ListBucket XML of keys. GET `/bag/cell/catalog/a.json` (no list query) returns the object body `{"k":1}`. Put then Get then List. Fail if any method is HEAD or DELETE. Fail if object Get unmarshals as `ListBucketResult`.

`TestHTTPStoreGetStreamsPastEightMiB`: store a 9MiB body (`9<<20` bytes of `'A'`). Get must return exactly that length. Expected fail today: `roundTrip` uses `io.LimitReader(..., 8<<20)`.

`TestFileStoreRejectsDotDot` already exists for Put; add Get `../escape` must error without reading outside Root.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/s3/ -count=1 -run 'TestFileStoreGetRoundTrip|TestHTTPStoreGetVsList|TestHTTPStoreGetStreamsPastEightMiB'`

Expected: FAIL compile (`Get` undefined) or FAIL 9MiB length.

- [ ] **Step 3: Implement `Get`**

On `ObjectStore`:

```go
Get(ctx context.Context, key string) (io.ReadCloser, error)
```

FileStore: `safeJoin` then `os.Open`.

HTTPStore: do **not** call `roundTrip`. Sign GET of `"/"+bucket+"/"+prefix+trim(key)` with `emptyPayloadHash`, `client.Do`, on non-2xx drain+close and return `fmt.Errorf("s3 GET … HTTP %d")`. On 2xx return `res.Body` (caller closes). Do not `ReadAll`. List remains GET `"/"+bucket` with `list-type=2`.

Update the `ObjectStore` comment: Get exists for catalog and copy-back; CopyMissing still List+Put only.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/s3/ -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/s3/packcopy.go internal/s3/http.go internal/s3/http_test.go internal/s3/packcopy_test.go
gpg-git-commit -C "${HOME}/repos/home/pannier" --title 'Add ObjectStore Get' -- -F /tmp/pannier-msg.txt
```

Message body: catalog restore and Locked Packs copy-back need Get without Head or Delete.

---

### Task 2: Catalog types and keys

**Files:**
- Create: `internal/catalog/catalog.go`
- Create: `internal/catalog/keys.go`
- Create: `internal/catalog/codec.go`
- Test: `internal/catalog/catalog_test.go`

**Interfaces:**
- Consumes: `config.File`, `config.Redact`, `config.Remote.NormalizeOffside`, `pipeline.Bag` / `pipeline.Item`, Task 1 `ObjectStore`
- Produces:

```go
const RelPrefix = "catalog/"
const KindCell = "pannier.catalog.cell"
const KindBags = "pannier.catalog.bags"
const Schema = 1

func DefaultRestoreOrder() []string // exact slice from the spec JSON restoreOrder
func IsCatalogKey(key string) bool  // strings.HasPrefix(key, RelPrefix)
func ObjectKey(kind string, t time.Time, existing []string) string
func Newest(keys []string, which string) string // which is "cell" or "bags"
func BuildCell(cfg config.File, now time.Time) CellSnapshot
func BuildBags(bags []pipeline.Bag, now time.Time) BagsIndex
func EncodeCell(CellSnapshot) ([]byte, error)
func DecodeCell([]byte) (CellSnapshot, error)
func EncodeBags(BagsIndex) ([]byte, error)
func DecodeBags([]byte) (BagsIndex, error)
func PutCell(ctx context.Context, st s3.ObjectStore, snap CellSnapshot) (key string, err error)
func PutBags(ctx context.Context, st s3.ObjectStore, idx BagsIndex) (key string, err error)
```

`ObjectKey("cell", t, existing)` → `catalog/YYYYMMDDTHHMMSSZ-cell.json`; if that key is in `existing`, `…Z-2-cell.json`, then `-3`. Same for `"bags"`. Never returns a key in `existing`.

`Newest`: among keys matching `catalog/{utc}[-N]-{which}.json`, pick latest UTC then highest N (`-cell.json` counts as N=1). Empty → `""`.

`CellSnapshot` / `BagsIndex` JSON tags match the spec (`kind`, `schema`, `filedAt`, `engine`, `offside`, `endpoint`, `bucket`, `prefix`, `schedule`, `selection`, `dumps`, `restoreOrder`, `cell`; bags: `bags` of `pipeline.Bag`). `offside` is `"lockedPacks"` or `"liveRepo"` after `NormalizeOffside`. `cell` is `config.Redact(cfg)` as JSON. No password field on the snapshot struct. Top-level `selection` and `dumps` must equal `cell.selection` / `cell.dumps`.

`PutCell`/`PutBags`: `st.List(ctx, RelPrefix)`, `ObjectKey` using `snap.FiledAt` / `idx.FiledAt` (not `time.Now()`), `st.Put`. Put error returns to caller.

- [ ] **Step 1: Write the failing tests**

`TestObjectKeyCollision`: existing `[]string{"catalog/20261231T210000Z-cell.json"}`, `t = 2026-12-31T21:00:00Z` → `catalog/20261231T210000Z-2-cell.json`. Third call with both keys present → `-3`. Assert neither returned key equals the first.

`TestNewestPicksLatestTimestamp`: keys include `catalog/20261231T200000Z-cell.json` and `catalog/20261231T210000Z-2-cell.json` plus a bags key; `Newest(keys, "cell")` is the 21:00 `-2` object.

`TestEncodeCellRedactsInlineSecretsNotPaths`: File with `IngestCreds.AccessKey="SECRETVALUE"`, `AccessKeyFile="/var/lib/pannier/ingest.access"`, `LocalRepo.PasswordFile="/var/lib/pannier/repository.password"`. `EncodeCell(BuildCell(cfg, now))` JSON contains `"***"` and the two paths, must not contain `SECRETVALUE`, must not contain a `"password":` field.

`TestDecodeRoundTripSchema1`: encode/decode cell and bags; `kind`/`schema` match; unknown extra JSON field on decode is ignored (use a raw `{"kind":"pannier.catalog.cell","schema":1,"filedAt":"2026-12-31T21:00:00Z","engine":"kopia","offside":"lockedPacks","restoreOrder":["pannier.self"],"cell":{},"future":true}`).

`TestIsCatalogKey`: `catalog/x` true, `p/pxxx` false, `catalog` false.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/catalog/ -count=1`

Expected: FAIL package not found or undefined names.

- [ ] **Step 3: Implement the package**

`filedAt` is UTC. `BuildCell` takes endpoint/bucket/prefix/engine from `cfg.Remotes[0]` when present, else empty strings. `engine` from `cfg.Engine`. Do not add `Password` to `CellSnapshot`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/catalog/ ./internal/s3/ -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

Subject: `Add Catalog JSON Schema`. Body: append-only timestamped cell and bags objects under `catalog/` so ingest Get can see schedules without opening Kopia.

---

### Task 3: Publish catalog after off-side copy and on PATCH

**Files:**
- Create: `internal/pipeline/bags.go` (move `LoadBags`/`SaveBags` from `server`; `SaveBags` returns `error`)
- Modify: `internal/pipeline/backup.go` (`Pipeline`, end of `backupLocked`)
- Modify: `internal/pipeline/backup_test.go`
- Modify: `internal/server/server.go` (`patchConfig`, replace local `saveBags`/`LoadBags` with `pipeline.*`)
- Modify: `internal/server/server_test.go`
- Modify: `cmd/pannierd/main.go` (`runOneshot` `backup`: `pipeline.SaveBags` after successful `BackupAll`)
- Test: those tests

**Interfaces:**
- Consumes: Task 2 `PutCell`/`PutBags`/`BuildCell`/`BuildBags`; `config.Remote.ObjectDest`; `s3.OpenWith`
- Produces:

```go
// Pipeline field
OpenStore func(config.Remote) (s3.ObjectStore, error) // nil → ObjectDest + s3.OpenWith

func (p *Pipeline) publishCatalog(ctx context.Context, bags []pipeline.Bag) error
```

`publishCatalog`: if `len(p.Cfg.Remotes)==0`, return nil. Load prior bags from `$DATADIR/bags.json` (`LoadBags`), prepend this run, cap 50 (same as today's console). `BuildCell`/`BuildBags` on that slice (the newest `bags-*.json` is the full index the cell has written, not only this run). `OpenStore`, `PutCell`, `PutBags`. Any Put error fails the backup. Do not `SaveBags` here unless the test also needs the local file; `runBackup` already saves after `BackupAll` returns — if publish failed, `BackupAll` errors and the HTTP handler still must not treat the run as success (`LastErr` set). For `-run backup`, add `SaveBags` in `runOneshot` after a successful `BackupAll` so oneshot e2e has `bags.json`.

Call **after** steps 10–11 (pack-copy / live sync) and after `res.Contents = AttachSnapshots(...)` so the bags index has snapshot IDs, **before** `return res, nil`. Retention/check may already have run; do not move them. If publish fails, `backupLocked` returns that error (local snapshots may exist; the run is still failed).

`patchConfig`: after `ValidateCell`, if remotes non-empty, `PutCell` then `config.Write`. Put failure → 500, do not Write. Write failure after Put → 500 (extra catalog object is allowed; Object Lock is append-only).

- [ ] **Step 1: Write the failing tests**

`TestBackupPutsCatalogAfterOffside`: TempDir `file://` remote, fake engine, `SelfInclude: true`, seed `$DATADIR/bags.json` with one older bag id `bag-old`. `Backup` succeeds. `List(ctx, "catalog/")` contains one `*-cell.json` and one `*-bags.json`. Decode cell: `schedule.backup` matches cfg. Decode bags: `len==2`, `bags[0].id == res.ID`, `bags[1].id == "bag-old"`, contents include `pannier.self`.

`TestBackupNoRemotesSkipsCatalog`: existing `TestBackupFakeCell` still passes with zero catalog Puts (no remotes).

`TestBackupCatalogPutFailureFailsRun`: `OpenStore` returns a stub whose `Put` returns `errors.New("denied")`. `Backup` error contains `"denied"`.

`TestPatchConfigPutThenWrite`: Server with `file://` remote. PATCH `{"schedule":{"backup":"0 3 * * *"}}` → YAML on disk has `0 3 * * *` and catalog cell object has the same. Stub Put error → 500 and YAML still the old schedule.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/pipeline/ ./internal/server/ -count=1 -run 'TestBackupPutsCatalog|TestBackupCatalogPut|TestPatchConfigPutThenWrite'`

Expected: FAIL

- [ ] **Step 3: Implement publish + PATCH**

Stub store for tests: List returns nil, Put returns the injected error, Get unused.

Do not Put catalog from packcopy-only oneshot unless that oneshot already has a successful off-side copy in this change; `-run backup` goes through `BackupAll` and is enough.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/pipeline/ ./internal/server/ ./internal/catalog/ -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

Subject: `Put Catalog After Off-Side Copy`. Body: disaster restore trusts the bucket, so a bag or PATCH that cannot Put catalog JSON is a failed run.

---

### Task 4: Apply remap and kopia CopyBack

**Files:**
- Create: `internal/catalog/apply.go`
- Modify: `internal/s3/packcopy.go` (`CopyBack`; CopyMissing skip `catalog/`)
- Test: `internal/catalog/apply_test.go`, `internal/s3/packcopy_test.go`

**Interfaces:**
- Consumes: Task 1 Get, Task 2 `CellSnapshot`
- Produces:

```go
type ApplyIn struct {
    DataDir, PasswordFile, IngestAccessFile, IngestSecretFile, EngineBinary string
}

func Apply(snap CellSnapshot, in ApplyIn) (config.File, error)

func CopyBack(ctx context.Context, src ObjectStore, destDir string) (Result, error)
```

`Apply` keeps: `engine`, remotes' endpoint/bucket/prefix/region/disableTLS/objectLock/liveRepo (no `maintenanceCreds`), `schedule`, `selection` (including `hostPaths` as recorded), `dumps`, `selfInclude`, `retention`. Sets `dataDir`, `listen` to `127.0.0.1:3477`, `localRepo.path` `$DATADIR/repo`, `passwordFile` from `in`, `kopiaConfig` `$DATADIR/kopia.config`, `binary` from `in` (may be empty). Ingest creds become file paths from `in`, inline keys empty. `ValidateCell` must succeed.

`CopyBack`: `src.List(ctx, "")`. Skip keys with prefix `catalog/`. Skip if dest file exists (`os.Stat` success). If `path.tmp` exists, remove it. `Get`, write tmp 0600, rename. Resume-safe. Do not Head. Do not Delete on src.

CopyMissing: if source key or RelPath starts with `catalog/`, `Skipped++` and do not `open`.

- [ ] **Step 1: Write the failing tests**

`TestApplyRemapsThisHostKeepsHostPaths`: snapshot cell with `dataDir: /old`, `localRepo.path: /old/repo`, `hostPaths: ["/var/lib/app"]`, engine kopia, offside lockedPacks. `Apply` with DataDir `/new`. Assert new paths, `selection.hostPaths` still `/var/lib/app`, engine kopia, no maintenanceCreds.

`TestCopyBackSkipsCatalogAndExisting`: FileStore src with `p-demo` and `catalog/x-cell.json` and destDir already containing `p-demo`. CopyBack Put count 0 for those; a new pack `p-new` is copied. Dest has no `catalog/` files. Second CopyBack skips `p-new` (Skipped includes it).

`TestCopyMissingIgnoresCatalogSourceKeys`: CopyMissing src includes `{Key:"catalog/sneak"}`; open must not be called for it.

`TestCopyBackLeavesTmpOnGetError`: Get fails mid-key; dest has no final file; `*.tmp` may exist but next CopyBack deletes tmp and retries — inject Get fail once then success; dest file equals body.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/catalog/ ./internal/s3/ -count=1 -run 'TestApplyRemaps|TestCopyBack|TestCopyMissingIgnoresCatalog'`

Expected: FAIL

- [ ] **Step 3: Implement Apply and CopyBack**

CopyBack dest paths use `safeJoin(destDir, key)`. Create destDir 0700.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/catalog/ ./internal/s3/ -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

Subject: `Remap Catalog Paths and Copy Back Packs`. Body: stock hosts need this-machine DataDir and a restartable kopia pack copy that never treats `catalog/` as blobs.

---

### Task 5: `pannierd --setup` restore-only

**Files:**
- Create: `internal/setup/setup.go`
- Create: `internal/setup/prompt.go`
- Create: `internal/setup/timers.go`
- Test: `internal/setup/setup_test.go`
- Modify: `cmd/pannierd/main.go`
- Uses: `pipeline.SaveBags` from Task 3 (do not re-export from `server`)

**Interfaces:**
- Consumes: Task 2 Newest/Decode/Put, Task 4 Apply/CopyBack, `s3.OpenWith`, `engine.New`, `exec.LookPath`
- Produces:

```go
type Answers struct {
    Endpoint, Bucket, Prefix, AccessKey, SecretKey string
    EnginePassword string
    Surface        string // "tty" or "web"
    DataDir        string
    EngineBinary   string // optional override
}

type Deps struct {
    Stdin      io.Reader
    Stdout     io.Writer
    LookPath   func(string) (string, error) // nil → exec.LookPath
    Systemd    func() bool                  // nil → /run/systemd/system exists
    OpenStore  func(s3.Options) (s3.ObjectStore, error)
    CopyBack   func(ctx context.Context, src s3.ObjectStore, destDir string) (s3.Result, error)
}

func Prompt(d Deps) (Answers, error)
func Run(ctx context.Context, a Answers, d Deps) (config.File, error)
func InstallTimers(sched config.Schedule, systemdPresent bool, out io.Writer) error
```

`Prompt` reads lines (not ncurses): endpoint, bucket, optional prefix, access key, secret key, then after catalog summary the engine password, then `[1] this terminal` / `[2] web console`. Tests inject `Answers` and skip Prompt.

`Run` sequence:

1. `OpenStore` with Answers (file:// allowed).
2. `List(ctx, catalog.RelPrefix)`. If no `*-cell.json`, return error containing `not a catalog-aware Pannier bag`. Do not call `config.Default` or `config.Write`.
3. Get `Newest` cell and bags. Decode.
4. If `engine != fake`, LookPath `string(engine)` (or `a.EngineBinary`). Missing → error naming the engine (`kopia`/`restic`/`borg`). Skip LookPath for fake.
5. If offside `lockedPacks` and engine is restic or borg → error saying Live Engine Repo is required (kopia only for copy-back).
6. Write `$DATADIR/repository.password` 0600 from `EnginePassword`. Write `$DATADIR/ingest.access` and `ingest.secret` 0600.
7. `Apply`, `config.Write($DATADIR/pannier.yaml)`, `pipeline.SaveBags` from the bags index (return write errors).
8. If kopia + lockedPacks: `CopyBack` into `localRepo.path`. If liveRepo: do **not** CopyBack and do **not** add `kopia repository connect s3` in this change (Repo stays the local path; live S3 connect is a later engine method). Fake e2e restores from hydrated `bags.json` on a fresh Fake. restic/borg + lockedPacks already failed in step 5.
9. `InstallTimers`: always print the four cron lines (`backup`/`packcopy`/`check`/`maint`). If systemd absent, also print a warning that OpenRC is not installed. If systemd present, best-effort enable of packaged `pannier-backup.timer`, `pannier-packcopy.timer`, `pannier-maint.timer`; failure prints the cron lines, does not fail `Run`. Check has no unit: always printed.

Do not call `Eng.Init` from `Run` (Init of an empty local kopia path would create a new repo). Parcel restore in this spec is Fake + bags.json, or kopia after CopyBack has filled `localRepo.path`.

`main.go`: `-setup` bool. If true, **do not** write default YAML when config is missing. Call `Prompt`+`Run` with `-data` / `PANNIER_DATA_DIR`. Surface `web` continues into existing Listen+HTTP. Surface `tty` does not start HTTP in this task (picker is Task 6); print bag count, parcel kinds, cron lines.

- [ ] **Step 1: Write the failing tests**

`TestSetupEmptyCatalogFailsClosed`: FileStore with only `p-demo`. `Run` errors with `catalog-aware`. DataDir has no `pannier.yaml`.

`TestSetupHydratesBagsAndPassword`: seed catalog cell+bags via Task 2 Put helpers (engine `fake`, schedule backup `0 2 * * *`, one bag with self + `db.dump` `appdb` and snapshot IDs). `Run` with password `vault-pw`. Assert `repository.password` mode 0600 contents `vault-pw`, YAML schedule matches, `bags.json` has the bag id and snapshot IDs, ingest files 0600, YAML `passwordFile` points at the file not the secret.

`TestSetupLookPathFakeSkipped`: engine fake, LookPath records calls — none for `kopia`.

`TestSetupLookPathMissingKopia`: engine kopia, LookPath returns not found → error names `kopia`.

`TestSetupResticLockedPacksRejected`: engine restic, offside lockedPacks → error, no YAML.

`TestInstallTimersNoSystemdPrintsCron`: `Systemd: false`, stdout contains `0 2 * * *` and a warning.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/setup/ -count=1`

Expected: FAIL

- [ ] **Step 3: Implement setup + main flag**

Keep Prompt a line questionnaire. `SaveBags` must create DataDir 0700 if needed.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/setup/ ./cmd/pannierd/ ./internal/server/ -count=1`

Expected: PASS (`go test ./cmd/pannierd/` may be empty besides compile)

- [ ] **Step 5: Commit**

Subject: `Add Restore-Only First-Run Setup`. Body: ingest keys read the catalog; the vault password opens the engine; an empty prefix must not become a new cell.

---

### Task 6: Dump overwrite vs new on the restore picker

**Files:**
- Modify: `internal/server/server.go` (`restoreReq`, `runRestore`)
- Modify: `internal/server/server_test.go`
- Modify: `internal/setup/picker.go` (create)
- Modify: `web/app.js`, `web/index.html`
- Test: `internal/setup/picker_test.go`, server tests

**Interfaces:**
- Consumes: existing `POST /v1/restore`, `pathInside`, Task 5 bags.json
- Produces:

```go
type restoreReq struct {
    BagID    string   `json:"bagId"`
    Items    []string `json:"items"`
    Target   string   `json:"target"`
    DumpMode string   `json:"dumpMode,omitempty"` // "overwrite" | "new" when any selected item is db.dump
}

func PickDumpMode(kind string, mode string) (string, error) // empty kind other than db.dump → "", db.dump requires overwrite|new
```

TTY (surface `tty` after setup): list parcels; named dumps ask overwrite vs new instance (print `new volume and disk`); space toggles, Enter runs. Web: for each `db.dump` row, radios overwrite / new; Restore Selected sends `dumpMode` (if mixed dumps, per-request mode is the selected dump's mode; restoring multiple dumps in one POST uses `"new"` unless every selected dump radio is overwrite — simpler pin: **one dumpMode for the request**, UI disables selecting two dumps with different modes). Still write under DataDir. Do not create a live second Postgres. Do not start containers.

`runRestore`: if any selected item `kind=="db.dump"` and `dumpMode` not `overwrite` or `new` → 400 `"dumpMode required: overwrite or new"`. Target default unchanged. `pathInside` unchanged. Add `DumpMode string \`json:"dumpMode,omitempty"\`` on `restoreOut` and echo the requested mode.

- [ ] **Step 1: Write the failing tests**

`TestRestoreDbDumpRequiresDumpMode`: bag with restorable `appdb` `db.dump`. POST without dumpMode → 400. POST `dumpMode=new` → 200, RESTORED under DataDir, `dumpMode` in JSON.

`TestRestoreDumpModeStaysUnderDataDir`: POST `target=/var/lib/etcd`, `dumpMode=overwrite` → 400 `data dir`.

`TestRestoreNonDumpNeedsNoDumpMode`: restore `self` only, no dumpMode, 200.

`TestPickDumpModeTTY`: stdin `new\n` for a dump named `appdb`; returned mode `new`. Invalid `live\n` then `overwrite\n` → `overwrite`.

Web: no JS test runner in tree — add a comment in `app.js` is not enough; assert HTML contains `id="dump-mode-new"` and `app.js` sends `dumpMode` by grepping in `TestRestoreWebMentionsDumpMode` reading `web/app.js` for the string `"dumpMode"` (server test or `internal/setup` is wrong package — put `TestWebSendsDumpMode` in `web/embed_test.go` reading `app.js`).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server/ ./internal/setup/ ./web/ -count=1 -run 'DumpMode|DumpModeTTY|WebSendsDumpMode'`

Expected: FAIL

- [ ] **Step 3: Implement picker + restoreReq**

Wire TTY Enter to `server` restore by constructing `restoreReq` and calling the same dest path helper (extract `restoreBag(ctx, bag, req, eng, repo, dataDir) restoreOut` from `runRestore` so TTY and HTTP share it).

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/server/ ./internal/setup/ ./web/ -count=1`

Expected: PASS

- [ ] **Step 5: Commit**

Subject: `Ask Dump Overwrite Versus New`. Body: the picker records new volume and disk vs overwrite; live apply stays v1 and writes still stay under DataDir.

---

### Task 7: E2E file:// bag → wipe → setup → restore + docs

**Files:**
- Create: `internal/setup/e2e_test.go`
- Modify: `docs/SPLIT-KEY-S3.md`, `docs/PLAN.md`, `docs/ARCHITECTURE.md`
- Modify: `cmd/pannierd/main.go` if e2e showed a flag wiring bug

**Interfaces:**
- Consumes: Tasks 1–6
- Produces: one integration test and docs that name the catalog prefix, vault password, and future split-unlock kit

- [ ] **Step 1: Write the failing e2e**

`TestE2EFileSetupRestoreSelfAndDump`:

1. DataDir A, fake engine, remote `file://`+$tmp/bag `cell`, dump `appdb` with command `["true"]` or a stdin snapshot via Backup (empty command fails — use `Command: []string{"echo", "sql"}` so dump-first succeeds on POSIX).
2. `Backup` succeeds; catalog keys exist.
3. Wipe DataDir A (remove all). New DataDir B. Same file:// options. `setup.Run` with password `vault-pw`, engine fake.
4. `Load` YAML: schedule matches; bags.json has snapshot IDs.
5. `engine.NewFake()` + `LoadBags` + restore `self` and `appdb` with `dumpMode=new` into B. `RESTORED` exists under `B/restore/<bag>/self` and `.../appdb`.
6. Original process is not running; no shared Fake memory (new `NewFake()`).
7. Subtest: missing catalog fails closed. Subtest: LookPath missing kopia fails closed (already Task 5; call `Run` with engine kopia in a cell JSON).

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/setup/ -count=1 -run TestE2EFileSetupRestoreSelfAndDump`

Expected: FAIL until wiring is complete; if already green, skip implement and still do docs.

- [ ] **Step 3: Fix gaps only if the e2e fails**

Fake PackCopy does not write pack files; catalog Put still runs after fake pack-copy success. Do not change Fake to write dest files unless e2e needs a kopia copy-back. Hydrate bags.json so restore uses snapshot IDs on a fresh Fake (`Restore` already writes RESTORED from `in.ID` without looking up memory).

Docs (fold into this task):

`docs/SPLIT-KEY-S3.md`: add a **Catalog** section: relative `catalog/` keys, List+Get ingest, schedules in the cell object, engine password not in the bucket, pack-copy ignores `catalog/`. Add **Split-unlock (future)**: kit must include the engine repository password **and** LUKS boot keys for at least some servers; do not put LUKS in S3; do not ship Kopia password only. Do not implement DualKeyWell.

`docs/PLAN.md`: v0 bullet for GET-able catalog + `--setup` restore-only.

`docs/ARCHITECTURE.md`: pipeline step 16 catalog Put; entry that first-run reads catalog then vault password.

No employer names.

- [ ] **Step 4: Run the full suite**

Run: `go test ./...`

Expected: PASS

- [ ] **Step 5: Commit**

Subject: `Prove Catalog Restore From a Fresh DataDir`. Body: wipe, `--setup`, vault password, self plus one dump beside is the bar; document the future LUKS split-unlock kit so it cannot ship Kopia-only.
