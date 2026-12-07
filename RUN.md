# Running the VaultBackup Agent

**Version:** 1.3.0+  
**Install:** https://backup.enadoctemp.workers.dev/install  
**Capabilities:** see [CAPABILITIES.md](CAPABILITIES.md)

## Quick start

1. Download the binary for your OS from the install page.
2. Accept the EULA in the Web UI (or config `terms_accepted` / `terms_version`).
3. Enter your **AGENT_LICENSE_TOKEN** (license code from the console).
4. Configure database + destination; run once or leave the schedule running.

## Config

Default path: `config.yaml` (override with `-config`).

Important keys:

| Key | Purpose |
|-----|---------|
| `name` | Agent display name |
| `work_dir` | Working directory for dumps, chain, baseline |
| `database.type` | Engine: `postgres`, `mysql`, `files`, … |
| `database.uri` | Connection string or path |
| `database.backup_type` | `full`, `schema`, `incremental` (files), `rman` (Oracle), `log`/`wal`/`binlog`/`oplog` (archive shipping) |
| `destination.mode` | `local`, `s3`, `azure`, `webdav`, `sftp` |
| `license.token` / env `AGENT_LICENSE_TOKEN` | License binding |
| `terms_accepted` / `terms_version` | EULA gate |

## CLI flags

| Flag | Default | Notes |
|------|---------|-------|
| `-config` | `config.yaml` | Config path |
| `-webui` | `127.0.0.1:8787` | Web UI listen address |
| `-webui-password` | env `WEBUI_PASSWORD` | Optional basic auth |
| `-webui-tls-cert` / `-webui-tls-key` | — | HTTPS for Web UI |
| `-no-webui` | false | Disable Web UI |
| `-once` | false | Run one backup then exit |
| `-type` | *(empty)* | Override: `full`, `schema`, `incremental` (files), `rman` (Oracle), `log`/`wal`/`binlog`/`oplog`. `differential` not implemented. |
| `-restore` | — | Restore from local path or destination object key |
| `-restore-out` | work dir | Output path for restored payload |
| `-self-update` | false | Download latest agent binary from license server |

Examples:

```bash
./vaultbackup-agent -config /etc/vaultbackup/config.yaml -once -type full
./vaultbackup-agent -config /etc/vaultbackup/config.yaml -once -type incremental   # files engine only
./vaultbackup-agent -config /etc/vaultbackup/config.yaml -once -type log           # postgres WAL / mysql binlog / mssql log / mongo oplog
./vaultbackup-agent -restore backups/agent/backup-files-full-….tar.gz -restore-out /tmp/restored.tar.gz
```

## Files incremental

1. Set `database.type: files` and point `database.uri` at a folder (or `file:/path`).
2. Run a **full** backup once — agent writes `files-baseline.json` under `work_dir`.
3. Schedule or run `-type incremental` to pack only changed files (mtime/size).
4. Catalog chain updates via `chain.json` + sidecar `.manifest.json` objects.

## PostgreSQL WAL log shipping (PITR foundation)

```bash
# Postgres must archive WAL into a directory the agent can read, e.g.:
# archive_command = 'test ! -f /var/lib/postgresql/archive/%f && cp %p /var/lib/postgresql/archive/%f'

export PG_WAL_ARCHIVE=/var/lib/postgresql/archive
# database.type: postgres
# database.backup_type: log
./vaultbackup-agent -config /etc/vaultbackup/config.yaml -once -type log
```

Or URI: `postgres://user:pass@127.0.0.1:5432/db?archive_dir=/var/lib/postgresql/archive`

Ship log backups on a schedule after regular full backups. Manifests use `kind=log` with `log_pos` (last segment name).

## Log shipping (PITR foundation)

Archive-directory shipping for continuous recovery. Always keep a prior **full** base.

| Engine | Env | URI | Type |
|--------|-----|-----|------|
| postgres | `PG_WAL_ARCHIVE` | `?archive_dir=` | `log` / `wal` |
| mysql | `MY_BINLOG_ARCHIVE` | `?archive_dir=` | `log` / `binlog` |
| mssql | `MSSQL_LOG_ARCHIVE` | `?archive_dir=` | `log` |
| mongodb | `MONGO_OPLOG_ARCHIVE` | `?archive_dir=` | `log` / `oplog` |

Example (Postgres):

```bash
export PG_WAL_ARCHIVE=/var/lib/postgresql/archive
# agent config: database.type=postgres, database.backup_type=log
```

Restore remains **operator-driven**: restore full → apply shipped logs with engine tools → set recovery target.

## Catalog & restore

| Artifact | Location | Purpose |
|----------|----------|---------|
| Payload | destination | Encrypted or plain dump |
| Manifest | `<payload>.manifest.json` | Engine, kind, size, chain id |
| Chain | agent work dir `chain.json` | Last full / incremental / log key and sequence |

Restore: CLI `-restore` or Web UI Stored backups → Restore. Decrypts `.vbenc` when encryption is enabled. WAL objects need operator recovery setup (see CAPABILITIES).

## License

After install, the user enters **AGENT_LICENSE_TOKEN**. The agent binds the device and checks in periodically. Without a valid token (and accepted EULA), backups are blocked.

## Support

See [docs/SUPPORT.md](docs/SUPPORT.md) and [CAPABILITIES.md](CAPABILITIES.md).

## Oracle (RMAN / Data Pump)

```bash
export ORACLE_HOME=/u01/app/oracle/product/19.0.0/dbhome_1
export ORACLE_SID=ORCL
./vaultbackup-agent -config /etc/vaultbackup/config.yaml -once

export ORACLE_BACKUP=rman
export ORACLE_RMAN_SCRIPT=/etc/vaultbackup/rman-full.rcv
./vaultbackup-agent -config /etc/vaultbackup/config.yaml -once
```

## IBM i / AS/400

```bash
# database.type: as400
# database.uri: as400-ssh://qsecofr:pass@ibmi.example.com/MYLIB,APPLIB?savsec=1
# database.uri: file:/mnt/ibmi/MYLIB.savf
```

SSH key auth: `as400-ssh://user@host/MYLIB?key=/path/id_rsa&port=22`.
