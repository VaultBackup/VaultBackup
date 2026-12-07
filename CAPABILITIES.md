# VaultBackup Agent — capability matrix

**Version:** 1.3.0+  
**Downloads:** https://backup.enadoctemp.workers.dev/install  
**Windows MSI:** https://backup.enadoctemp.workers.dev/download/windows-msi  

This document is the **source of truth** for what the desktop agent can do. Marketing copy and the Web UI should not claim more than this matrix.

## Platforms

| OS | Arch | Package |
|----|------|---------|
| Windows | amd64, arm64 | EXE + MSI (amd64) |
| Linux | amd64, arm64 | binary (+ optional .deb script) |
| macOS | amd64, arm64 | binary (codesign optional) |

## License / control plane

- Token from console → device bind → 72h check-in grace
- EULA gate (`terms_accepted` / `terms_version`) blocks UI run-once, schedule, and `-once` until accepted
- Self-update from license server (`-self-update`)

## Database / source engines

| Type | Built-in / tool | full | schema-only | Notes |
|------|-----------------|------|-------------|-------|
| postgres / cockroach | pure-Go or `pg_dump` | yes | yes | Logical SQL dump; postgres also **log/wal** archive shipping |
| mysql / mariadb | pure-Go or `mysqldump` | yes | yes | `--single-transaction` when native; **log/binlog** archive shipping |
| sqlite | file copy / `sqlite3 .backup` | yes | N/A | |
| mongodb | pure-Go or `mongodump` | yes | N/A | **log/oplog** archive shipping |
| redis | pure-Go or `redis-cli --rdb` | yes | N/A | |
| mssql | pure-Go / sqlcmd path | yes | yes | Logical; **log** archive shipping |
| oracle | RMAN (host `rman`) / expdp / exp | yes | limited | Prefer `ORACLE_BACKUP=rman` or URI `?mode=rman`; else Data Pump |
| files | tree copy + tar.gz; **incremental** (mtime/size) | yes | N/A | Baseline in work dir `files-baseline.json` |
| quickbooks / sage50 / access | file / native helpers | yes | N/A | Office desktop |
| as400 | SSH SAVLIB/SAVOBJ or `file:.savf` | yes | N/A | Needs SSH authority on IBM i; not full BRMS |
| command / custom | Allowlisted argv; shell off by default | yes | your script | `VAULTBACKUP_ALLOW_SHELL_COMMAND=1` for shell |

Not claimed as full enterprise coverage for AS/400 BRMS/SAVSYS or Oracle physical RMAN fleets.

### Oracle details

| Mode | Trigger | Requirements |
|------|---------|--------------|
| **RMAN** | `ORACLE_BACKUP=rman`, URI `?mode=rman` / `?backup_type=rman`, config `backup_type=rman`/`native` | `rman` on PATH; optional `ORACLE_RMAN_SCRIPT` (`{out}` placeholder) |
| **Data Pump** | default / `ORACLE_BACKUP=expdp` | `expdp` + DIRECTORY (`ORACLE_DIRECTORY`, default `DATA_PUMP_DIR`) |
| **Classic exp** | fallback / `ORACLE_BACKUP=exp` | `exp` on PATH |

URI: `oracle://user:pass@host:1521/ORCL` or EZCONNECT / TNS (`ORACLE_HOME`, `ORACLE_SID`, `TNS_ADMIN`). Optional: `ORACLE_SCHEMAS`, `ORACLE_PARALLEL`, `ORACLE_COMPRESSION`.

### IBM i / AS/400 details

| Mode | URI | Notes |
|------|-----|--------|
| **SSH SAVLIB / SAVOBJ** | `as400-ssh://user:pass@host/LIB1,LIB2` or `ibmi-ssh://…` | Query: `objects=`, `savsec=1`, `savcfg=1`, `key=`, `port=` |
| **Local save file** | `file:/path/to/lib.savf` or a directory path | Copies/gzips `.savf` or tar.gz of a tree |

Requires SSH authority on IBM i for remote saves. Not BRMS / SAVSYS.

## Backup catalog & restore

Every successful backup writes a **sidecar catalog** object:

| Artifact | Location | Purpose |
|----------|----------|---------|
| Payload | destination (`*.sql.gz`, `*.vbenc`, …) | Encrypted or plain dump |
| Manifest | `<payload>.manifest.json` | Engine, kind, size, chain id, restore notes |
| Chain state | agent work dir `chain.json` | Last full key / sequence (foundation for incremental & PITR) |

**Supported `backup_type` today:** `full` (default), `schema` / `schema-only`, **`incremental` for the `files` engine only** (mtime/size baseline in `files-baseline.json`), Oracle **`rman`** / `native`, and **log shipping** for PostgreSQL (`log`/`wal`), MySQL/MariaDB (`log`/`binlog`), SQL Server (`log`), and MongoDB (`log`/`oplog`) via engine-native archive directories.

**Log / PITR foundation:** archive-directory shipping packs **new** native log artifacts into a tar.gz (catalog `kind=log`, `log_pos` high-water):

| Engine | Types | Env / URI | Artifact |
|--------|-------|-----------|----------|
| postgres | `log`, `wal` | `PG_WAL_ARCHIVE` or `?archive_dir=` | `.wal.tar.gz` (24-hex WAL segments) |
| mysql / mariadb | `log`, `binlog` | `MY_BINLOG_ARCHIVE` or `?archive_dir=` | `.binlog.tar.gz` (`mysql-bin.*` / `binlog.*`) |
| mssql | `log` | `MSSQL_LOG_ARCHIVE` or `?archive_dir=` | `.trn.tar.gz` (`*.trn` / log `*.bak`) |
| mongodb | `log`, `oplog` | `MONGO_OPLOG_ARCHIVE` or `?archive_dir=` | `.oplog.tar.gz` (`oplog*.bson`) |

True end-to-end recovery still needs a prior full/base and engine-native recovery (operator-driven). SQL table-level incrementals remain cloud-console only.

**Reserved:** `differential`.

**Restore:**

- CLI: `-restore <local-or-remote-key> [-restore-out path]` — downloads if needed, decrypts `.vbenc`, prints manifest hints when present.
- Web UI / API: `POST /api/backups/get` with `{ "key": "…" }` — downloads into work dir; decrypts when encrypted; returns `notes` from the manifest when available.
- List: `GET /api/backups` omits `.manifest.json` sidecars and includes `chain` summary + `manifest_key` per object.

PITR recovery model for postgres log objects: restore a full/base, extract shipped WAL segments for `restore_command` / `pg_wal`, set recovery target, start Postgres in recovery. Files incrementals restore by extracting changed paths over a prior full tree.

## Console vs desktop agent

| Capability | Cloud console (Worker) | Desktop agent |
|------------|------------------------|---------------|
| Engines | Postgres, MySQL/MariaDB, MongoDB, Redis, Cockroach, Turso (public hosts) | + Oracle (RMAN/expdp), AS/400, files, QuickBooks, etc. (local/private) |
| Full / schema | Yes | Yes |
| Incremental | **Table/collection fingerprint** (PG/MySQL/MariaDB/Mongo) | **Files only** (mtime/size baseline) |
| Differential | Table-level (same engines) | Not implemented |
| PITR (WAL/binlog/oplog) | **Not implemented** | **Archive shipping** for Postgres WAL, MySQL binlog, SQL Server log, Mongo oplog; restore-to-time is operator-driven |
| Storage | Managed R2 or BYOB S3 | Direct: local, S3, Azure, WebDAV, SFTP |

Cloud incremental/differential are **not** point-in-time recovery. Restore order is: full base, then chain members. Agent files incrementals restore changed paths over a prior full tree.

### PostgreSQL WAL / log shipping

1. Configure Postgres `archive_command` (or a copy job) to drop completed segments into a directory the agent can read.
2. Set `PG_WAL_ARCHIVE=/path/to/archive` or `database.uri` with `?archive_dir=/path/to/archive`.
3. Run `backup_type: log` (or `-type log`) on a **postgres** engine after at least one **full** backup for a useful recovery base.
4. Agent packs **new** 24-hex WAL files into `.wal.tar.gz`, updates `chain.json` (`last_log_pos`), and writes a `kind=log` manifest with time range + notes.

Restore (operator): restore full base → extract WAL segments for `restore_command` / `pg_wal` → set `recovery_target_time` or LSN → start Postgres in recovery.


### MySQL / MariaDB binlog shipping

1. Flush/archive binlogs into a directory the agent can read (`mysql-bin.******` or `binlog.******`).
2. Set `MY_BINLOG_ARCHIVE=/path` or URI `?archive_dir=/path`.
3. Run `backup_type: log` or `binlog` on a **mysql** engine after a full base.
4. Agent packs new binlog files into `.binlog.tar.gz` and updates chain `last_log_pos`.

### SQL Server log shipping

1. Schedule `BACKUP LOG` (or a copy job) into a directory of `.trn` / log `.bak` files.
2. Set `MSSQL_LOG_ARCHIVE=/path` or URI `?archive_dir=/path`.
3. Run `backup_type: log` on **mssql** after a full base.

### MongoDB oplog shipping

1. Drop `mongodump --oplog` (or equivalent) artifacts into a directory (`oplog.bson`, `oplog-*.bson`).
2. Set `MONGO_OPLOG_ARCHIVE=/path` or URI `?archive_dir=/path`.
3. Run `backup_type: log` or `oplog` on **mongodb** after a full base.


## Destinations (direct upload)

Backup data is written **directly** to your storage. The Worker is used for **license / control plane only** — not as a transit path for dump bytes.

| Mode | Notes |
|------|--------|
| `local` | Folder on disk |
| `s3` | AWS S3 + S3-compatible (R2, B2, MinIO, Wasabi); multipart large files |
| `azure` | Azure Blob (Shared Key); block upload for large files |
| `webdav` | WebDAV with large-file fallbacks (Nextcloud chunked / Content-Range / SabreDAV PATCH) |
| `sftp` | SFTP (password or key file) |

Aliases: `r2`, `b2`, `minio`, `wasabi` → `s3`; `azureblob` → `azure`.
