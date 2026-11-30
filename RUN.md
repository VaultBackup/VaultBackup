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
| `database.backup_type` | `full` (default), `schema`, or `incremental` (**files only**) |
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
| `-type` | *(empty)* | Override backup type for this run only (`full`, `schema`, or `incremental` for **files** engine). `differential` / `log` (PITR) are not implemented yet. |
| `-restore` | — | Restore from local path or destination object key |
| `-restore-out` | work dir | Output path for restored payload |
| `-self-update` | false | Download latest agent binary from license server |

Examples:

```bash
./vaultbackup-agent -config /etc/vaultbackup/config.yaml -once -type full
./vaultbackup-agent -config /etc/vaultbackup/config.yaml -once -type incremental   # files engine only
./vaultbackup-agent -restore backups/agent/backup-files-full-….tar.gz -restore-out /tmp/restored.tar.gz
```

## Files incremental

1. Set `database.type: files` and point `database.uri` at a folder (or `file:/path`).
2. Run a **full** backup once — agent writes `files-baseline.json` under `work_dir`.
3. Schedule or run `-type incremental` to pack only changed files (mtime/size).
4. Catalog chain updates via `chain.json` + sidecar `.manifest.json` objects.

## Catalog & restore

| Artifact | Location | Purpose |
|----------|----------|---------|
| Payload | destination | Encrypted or plain dump |
| Manifest | `<payload>.manifest.json` | Engine, kind, size, chain id |
| Chain | agent work dir `chain.json` | Last full / incremental key and sequence (files incremental uses `files-baseline.json`) |

Restore: CLI `-restore` or Web UI Stored backups → Restore. Decrypts `.vbenc` when encryption is enabled.

## License

After install, the user enters **AGENT_LICENSE_TOKEN**. The agent binds the device and checks in periodically. Without a valid token (and accepted EULA), backups are blocked.

## Support

See [docs/SUPPORT.md](docs/SUPPORT.md) and [CAPABILITIES.md](CAPABILITIES.md).
