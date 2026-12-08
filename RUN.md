# Running the VaultBackup Agent

**Version:** 1.3.0+  
**Install:** https://backup.enadoctemp.workers.dev/install  
**Capabilities:** see [CAPABILITIES.md](CAPABILITIES.md)

## Quick start

1. Download the binary for your OS from the install page.
2. Accept the EULA in the Web UI on first run.
3. Paste a Desktop Agent token from the console.
4. Configure database + destination, test both, save, run once.

## Config keys (high level)

| Key | Notes |
|-----|-------|
| `name` | Agent display name |
| `schedule` | Cron (e.g. `0 3 * * *`) |
| `work_dir` | Local working directory |
| `database.type` / `database.uri` / `database.backup_type` | Engine + connection + type (`full`, `schema`, `incremental` files-only, `log`/`wal`/`binlog`/`oplog` shipping) |
| `destination.mode` | `local`, `s3`, `azure`, `webdav`, `sftp` |
| `license.token` / env `AGENT_LICENSE_TOKEN` | License binding |
| Config file format | **JSON** (default path still named `config.yaml` for history; contents must be JSON or sealed JSON envelope) |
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

| Engine | Types | Env / URI |
|--------|-------|-----------|
| PostgreSQL | `log`, `wal` | `PG_WAL_ARCHIVE` or `?archive_dir=` |
| MySQL / MariaDB | `log`, `binlog` | `MY_BINLOG_ARCHIVE` or `?archive_dir=` |
| SQL Server | `log` | `MSSQL_LOG_ARCHIVE` or `?archive_dir=` |
| MongoDB | `log`, `oplog` | `MONGO_OPLOG_ARCHIVE` or `?archive_dir=` |

Restore is **operator-driven**: restore full base, extract archive, apply with engine tools (`pg_wal` / `mysqlbinlog` / `RESTORE LOG` / `mongorestore --oplogReplay`). The agent writes `RESTORE-NOTES.txt` next to extracted log archives.

## Retention

`retention` (count) and optional `retention_policy` (`daily` / `weekly` / `monthly` / `yearly` / `keep`). Never deletes `agent.key`, logs, or history.

## Support

See [docs/SUPPORT.md](docs/SUPPORT.md) and [docs/DOWNLOADS.md](docs/DOWNLOADS.md).
