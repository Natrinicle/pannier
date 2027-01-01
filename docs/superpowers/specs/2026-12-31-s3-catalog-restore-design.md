# S3 Catalog and First-Run Restore

as_of: 2026-12-31
status: approved 2026-12-31
unique phrase: `Pannier S3 catalog includes schedules vault Kopia password split-unlock LUKS 2026-12-31`

A talented builder can plan from this document without the conversation
that produced it. Product code waits until the operator approves this
file.

## Intent

A replacement Pannier, on a stock OS, pointed at the original cell's S3
bucket with the original ingest keys, must **read what was backed up**
and **bring it back**. The bag is self-describing. Schedules come back
with the bags. The engine password is **not** in the bucket; it lives in
the operator's secret vault and is typed in at first-run so the new
instance can open the data.

This is the Velero "point at the same bucket, get the catalog" idea,
extended: Velero's bucket holds Backup objects and **not** Schedule
objects, and it restores Kubernetes API objects. Pannier restores
everything it bags (docker, LXC, host paths, dumps, control-plane
capture, self-config), and the catalog **includes schedules**.

## Why

Self-include today is a Kopia/restic snapshot of redacted YAML. That
snapshot is unreadable until the engine is already connected. Locked
Packs are unique chunks you cannot `kopia repository connect`. First-run
with ingest keys therefore has nothing to List that looks like a cell.

A GET-able catalog prefix beside the packs breaks that chicken-egg.

## Goals

1. After a successful house bag (and after a live PATCH of schedule,
   selection, dumps, or remotes), Pannier Puts **new** catalog objects
   under `{remote.Prefix}catalog/` using ingest List+Put.
2. `pannierd --setup` prompts for endpoint, bucket, optional prefix,
   access key, secret key. It Lists `{prefix}catalog/`, Gets the newest
   objects, and reconstructs: redacted cell YAML, **schedules**, bag
   index, parcel kinds, restore order.
3. First-run then prompts for the **engine repository password** (the
   operator pastes it from their vault). Pannier writes it to
   `localRepo.passwordFile` mode 0600. Ingest keys never derive that
   password.
4. With catalog + password, the new instance opens the engine (Live
   Engine Repo: connect. Locked Packs: copy listed packs into a local
   repo directory, then connect locally) and can restore **every
   restorable parcel kind** Pannier bags, not only Kubernetes API
   objects.
5. After the catalog is readable, first-run offers **[1] this terminal**
   or **[2] web console**. Both surfaces share the same catalog and the
   same restore ladder.

## Non-goals

- Shipping Velero, a Velero plugin, or Velero CRDs.
- Putting the engine password, ingest secret bytes, LUKS passphrases, or
  console password in the S3 catalog.
- Overwriting catalog keys (Object Lock / write-only prefixes must stay
  append-only).
- HeadObject or DeleteObject from the cell. Steward/`pannier-maint` is
  still the only deleter.
- Automated live etcd data-dir restore. Control plane stays a sourced
  sequence; write-beside under `$DATADIR/restore/<bag>/` is allowed;
  `pathInside` still refuses `/var/lib/etcd`.
- In-cluster PVC/workload discover (still a stub). Namespace rows still
  record intended scope.
- Start-test restore into live secondary containers (v1).
- Applying dump overwrite or creating a second live database volume
  (the picker asks; `POST /v1/restore` stays under DataDir).
- `pannierd` installing kopia/restic/borg packages. LookPath only.
- Locked Packs copy-back for restic or borg (kopia only).
- OpenRC/busybox cron install on Alpine.
- Implementing DualKeyWell split-unlock in this change.
- Svelte console rewrite.
- Real AWS SDK. Keep the existing path-style HTTP SigV4 client; add Get.

## Anti-goals

- A "working" first-run that lists packs but cannot name bags, parcel
  kinds, or schedules.
- A catalog that is itself a Kopia snapshot (same chicken-egg).
- Deriving the Kopia/restic/borg password from the ingest secret so
  anyone with List+Get can decrypt the engine.
- Treating Locked Packs as a Velero Backup Storage Location (those need
  Get+Delete and in-place metadata mutate).
- Employer, customer, or cluster names in this tree.

## Constraints

- Module `pannier.dev`. Engines stay subprocesses. Do not import
  `github.com/kopia/kopia`.
- One house destination. `ValidateCell` still rejects extra remotes and
  non-empty `satchels`.
- Ingest IAM stays ListBucket + PutObject + GetObject, no DeleteObject
  (`configs/iam-ingest.json`). Catalog Get uses GetObject already
  allowed there.
- Object Lock / Locked Packs: **new keys only**. Latest catalog is the
  newest timestamped object under `{prefix}catalog/`, chosen by List.
- Pack-copy ignores keys whose relative path starts with `catalog/`.
  Packs keep today's prefix layout.
- Redact before any catalog Put, same rules as `config.Redact`: secret
  **paths** stay, inline keys become `***`, no `maintenanceCreds` on a
  cell.
- Console password is still `PANNIER_PASSWORD` or a generated file. It
  is not the engine password.
- Public tree stays generic. Tailscale may appear as an extra Bind
  example, not as a product brand.
- Stock restore hosts: Debian, Ubuntu, Red Hat, Alpine. Nothing else
  preinstalled.

## First-run sequence

Four steps, terminal-first:

1. **Install** — operator installs `pannier` (sketched `apt install
   pannier`; binary on PATH is enough for this spec).
2. **Point at the bag** — `pannierd --setup` asks for S3 endpoint,
   bucket, optional prefix, access key, secret key. Keys are list+get
   (and put, once this instance becomes a cell). Empty Allow From later
   still means anyone who can reach a bound address; setup itself binds
   loopback until Listen is configured.
3. **Read the catalog** — List `{prefix}catalog/`, Get newest
   `cell-*.json`, `bags-*.json`, `schedules` field inside the cell
   object. Show bag count, parcel kinds, and cron lines. If there are
   no `catalog/` objects (empty bucket, or packs only), fail closed:
   this prefix is not a catalog-aware Pannier bag. Do not start a new
   cell from `--setup`.
4. **Restore** — prompt for engine repository password from the vault.
   Write password file. Offer [1] TTY or [2] web console. Restore ladder
   (same picker on both): Whole House; Kubernetes (control plane and
   etcd, then restart orchestration — sourced sequence, not a live-dir
   button); PVCs then start containers; then per-namespace rows and
   per-named dumps (dumps are house-level names, not namespace-keyed).
   A named dump asks overwrite vs new instance (new = new volume and
   disk). This spec **asks**; restore still writes beside under
   DataDir. Live apply of overwrite/new volume is later. Space
   toggles, Enter runs (TTY). Checkboxes plus Restore Selected (web).

Listen Bind / Allow From is **not** this spec. Setup leaves loopback on
(`127.0.0.1` and `::1` as one row) until that work lands.

## Catalog objects

Well-known prefix: `{remote.Prefix}catalog/` (no extra slash if Prefix
is empty: `catalog/`).

Objects are JSON, UTF-8, unique keys:

| Key | When | Body |
|-----|------|------|
| `catalog/{utc}-cell.json` | after a bag's off-side copy succeeds, and after PATCH of schedule, selection, dumps, remotes, engine, or localRepo paths | Cell snapshot |
| `catalog/{utc}-bags.json` | after that bag's pack-copy or live sync-to/`restic copy` succeeds | Index of bags this cell has written |

`{utc}` is `YYYYMMDDTHHMMSSZ`. If two Puts would share a second, append
`-2`, `-3`. Never overwrite, never delete.

### Cell snapshot

```json
{
  "kind": "pannier.catalog.cell",
  "schema": 1,
  "filedAt": "2026-12-31T21:00:00Z",
  "engine": "kopia",
  "offside": "lockedPacks",
  "endpoint": "s3.example.com",
  "bucket": "example-pannier-packs",
  "prefix": "cell-a",
  "schedule": {
    "backup": "0 2 * * *",
    "packcopy": "30 2 * * *",
    "check": "0 4 * * 0",
    "maint": "0 5 * * 0"
  },
  "selection": {},
  "dumps": [],
  "restoreOrder": [
    "pannier.self",
    "k8s.etcd",
    "k8s.controlplane",
    "host.path",
    "lxc.instance",
    "docker.container",
    "db.dump",
    "k8s.pvc"
  ],
  "cell": {}
}
```

- `offside` is `lockedPacks` or `liveRepo` after `NormalizeOffside`.
- `cell` is `config.Redact` of the YAML as JSON (same fields as
  `config.File`, including `schedule`). Inline secrets already `***`.
  Do not add a password field.
- `restoreOrder` is the default ladder. A future schema bump may extend
  it; readers ignore unknown kinds.
- `selection` and `dumps` at the top level duplicate `cell` for readers
  that should not parse the whole YAML. They must match `cell`.

### Bags index

```json
{
  "kind": "pannier.catalog.bags",
  "schema": 1,
  "filedAt": "2026-12-31T21:00:00Z",
  "bags": [
    {
      "id": "bag-house-20261231T210000Z",
      "started": "2026-12-31T21:00:00Z",
      "parcels": 12,
      "contents": [
        {"id": "self", "kind": "pannier.self", "name": "This Pannier"},
        {"id": "appdb", "kind": "db.dump", "name": "appdb"}
      ]
    }
  ]
}
```

`contents` uses the same `pipeline.Item` shape the console already
lists (`id`, `kind`, `name`, `note`, `sequence`, `paths`). Snapshot IDs
are optional; they may be absent until the engine is open.

Newest `cell-*.json` wins for config+schedules. Newest `bags-*.json`
wins for the bag list. A Get of an older object is allowed if the
operator names that timestamp.

## Engine password (vault)

The vault is the operator's store of record. Pannier does not call a
vault API in this spec.

- First-run **must** prompt for the repository password and write
  `localRepo.passwordFile`.
- Catalog and ingest keys must not be enough to decrypt engine bytes.
- Live Engine Repo: after the password file exists, `kopia repository
  connect` (or restic/borg equivalent) against the S3 destination using
  ingest keys + password. Existing rule: AWS keys in the environment,
  never `--access-key` on argv.
- Locked Packs: do **not** connect to the Object-Lock prefix as a Kopia
  repo. Copy catalog-listed pack keys into a new local repo directory
  (List+Get, skip `catalog/`), then connect to that local path with the
  password file.
- Console password and engine password are different secrets.

### Split-unlock (future; do not build now)

When DualKeyWell split unlock is added, the unlock kit **must** include:

1. The engine repository password (Kopia/restic/borg).
2. LUKS boot keys for **at least some of the servers** (enough to bring
   orchestration back).

Do not put LUKS material in the S3 catalog. Do not ship a kit that has
only the Kopia password. Day-to-day first-run still pastes from the
vault; the kit is the offline copy when the vault and the disks are
both unavailable.

## Restore after catalog

Restorable kinds today (`pipeline.RestorableKind`): `pannier.self`,
`db.dump`, `docker.container`, `lxc.instance`, `host.path`, `k8s.pvc`.
Sequence kinds: `k8s.etcd`, `k8s.controlplane` — write-beside plus the
sourced steps in `docs/K8S-RESTORE.md`.

This spec requires:

- Applying `pannier.self` + schedules from the catalog **before** the
  engine opens (YAML + cron on disk). Engine password fills
  `passwordFile` from the prompt, not from `cell`.
- Restoring selected parcels or the whole house using existing
  `POST /v1/restore` once the engine is open. Target stays under
  DataDir unless the operator chooses overwrite vs new instance for a
  named dump.
- One customer per namespace, one internal service per namespace, with
  multiple same-kind dumps in a namespace selectable independently.
- New database instance = new volume and disk.

Intended **eventual** outcome is a live cell. This spec's bar is: a new
Pannier is configured, scheduled, and able to restore every parcel the
catalog lists that the engine can open. Live start of containers,
automated etcd member replace, and PVC discover remain the existing
stubs / sourced sequences.

## HTTP S3 client

`internal/s3.ObjectStore` today is List+Put, no Head, no Delete. Add:

```go
Get(ctx context.Context, key string) (io.ReadCloser, error)
```

- Used for catalog objects and for Locked Packs copy-back.
- Still no Head and no Delete on this interface.
- `file://` FileStore implements Get the same way.
- Pack-copy (`CopyMissing`) does not call Get.

## Builder calls (settled here)

These are not operator decisions. A plan should follow them.

1. **`--setup` is restore-only.** Empty prefix (no `catalog/` objects)
   fails: say this bag was not written by a catalog-aware Pannier, or
   the prefix is empty. Do not bootstrap a brand-new cell from
   `--setup`. New cells keep today's default YAML / `make run`.
2. **Remap this-host paths.** Keep from the catalog: engine kind,
   offside mode, remote endpoint/bucket/prefix/region/TLS/objectLock/
   liveRepo, schedule, selection, dumps, restoreOrder. Rewrite to this
   machine: `dataDir`, `localRepo.path`, `passwordFile`, `kopiaConfig`,
   ingest cred files (written from the keys typed at setup). Engine
   `binary` is LookPath of the engine name unless the operator passes
   one. Original host paths in `selection.hostPaths` stay as recorded
   (they may not exist on a stock box; restore of `host.path` then
   fails that row).
3. **Engine binary is not installed by pannierd.** `--setup` LookPaths
   `kopia` / `restic` / `borg` from the catalog `engine`. Missing
   binary is a hard error that names the engine. Distro packages may
   Depend on it later; that is packaging, not this daemon.
4. **Catalog Put is after off-side bytes for that bag.** A bags index
   object is Put only once pack-copy (Locked Packs) or live `sync-to` /
   `restic copy` (Live Engine Repo) has succeeded for that run. A cell
   snapshot from a **PATCH** (schedule/selection/dumps/remotes) is Put
   immediately; it does not wait for a bag.
5. **Catalog Put failure fails the operation.** A successful local bag
   or PATCH that cannot Put catalog JSON is a failed run. Disaster
   restore trusts the bucket; best-effort catalog is not allowed.
6. **Schedules on disk + systemd when present.** Restore writes YAML
   `schedule` and installs/enables the existing systemd timer units
   when systemd is running. If systemd is absent (Alpine/busybox),
   write YAML and print the four cron lines with a warning; do not
   invent OpenRC in this spec.
7. **Dumps stay house-level named parcels.** `config.Dump` has no
   namespace field. The restore picker lists dumps by name next to
   namespace rows. Do not infer dump-to-namespace maps. Multiple
   postgres dumps in one namespace are separate named dumps.
8. **Locked Packs copy-back is kopia.** restic pack-copy is live-repo
   only in this tree; borg has no pack transfer. restic/borg first-run
   from Locked Packs is a non-goal. Those engines restore from a Live
   Engine Repo destination.
9. **This spec's restore bar is write-beside.** The picker must ask
   overwrite vs new instance for a named dump (new volume and disk is
   the adopted meaning of "new"). Applying overwrite, creating a
   second live database volume, and starting containers are **not**
   this spec (existing v1 start-test / live restore). `POST /v1/restore`
   still writes under DataDir. Success: wipe data dir, `--setup`, paste
   password, restore `self` plus one `db.dump` beside, schedules match.

## What the builder still decides

- Exact Go types and package split (`internal/catalog` vs extending
  `pipeline` + `s3`).
- How `--setup` stores ingest keys on disk (mode 0600 files, same
  `Creds` shape as remotes).
- Copy-back chunking and resume for Locked Packs (must be restartable;
  skip keys already on disk).
- Whether `--setup` can run against `file://` for tests (it should).
- ncurses vs a simpler TTY questionnaire for `--setup` (full ncurses
  house editor is later; this spec only needs the four-step prompt).

## Current tree (do not regress)

- `pannierd` + embed HTML/JS. Fake engine default for `make run`.
- House bag, one remote, satchels rejected.
- Self-include still snapshots redacted YAML into the engine **and**
  now also Puts catalog JSON.
- Control-plane capture write-beside; never live etcd data-dir.
- Dirty working tree may already contain house-only + capture work.
  This spec does not require publishing that tree.

## Success

On a throwaway MinIO (`file://` or HTTP), run a bag (pack-copy or
live sync must succeed first), wipe the data dir, run `pannierd
--setup` with the same ingest keys, paste the engine password, and
see: schedules match, bag list matches, `self` plus a `db.dump`
restore beside under the new DataDir, without talking to the original
process. Missing catalog or missing engine binary must fail closed.
