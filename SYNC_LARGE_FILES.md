# Sync status

## On `main` (current)

| Item | Status |
|------|--------|
| Full `worker.js` | **Present** (~433 KB) — Cloudflare Worker source |
| Agent Go source `agent/` | Present |
| Embedded agent Web UI | `agent/internal/webui/` (mobile layout on `ui_shell.html`) |
| Mobile CSS reference | `ui/mobile.css` + `install-page.html` |
| Config examples | `config.example.yaml`, `agent/packaging/windows/config.example.json` |
| Platform agent binaries | Present (CI) |
| **Windows MSI** | **Present** — `vaultbackup-agent-windows-amd64.msi`, `vaultbackup-agent-1.2.3-x64.msi` |
| Docs | README, INSTALL, RUN, CAPABILITIES updated for MSI + downloads |

### UI mobile (2026-12-05)

| Surface | Repo status | Live |
|---------|-------------|------|
| Agent Web UI (`ui_shell.html`) | **On main** (commit `380b637`) — stack steps, 44px targets, iOS 16px inputs | Needs agent rebuild |
| Install page HTML | `install-page.html` on main | Needs `worker.js` embed + `wrangler deploy` |
| Console auth/header | CSS in `ui/mobile.css`; embed into `worker.js` FRONTEND_HTML | Needs `wrangler deploy` |

Patched `worker.js` (install + console mobile CSS) is prepared locally (~434 KB). Re-sync `worker.js` on main then:

```bash
npx wrangler deploy
```

## CI

`.github/workflows/build-agents.yml`:

- Ubuntu: builds all platform binaries, race-safe push
- Windows: WiX MSI build, race-safe push

## Live site

Public console: https://backup.enadoctemp.workers.dev/  
Install / downloads: https://backup.enadoctemp.workers.dev/install

After changing `worker.js` locally, deploy with:

```bash
npx wrangler deploy
```

Worker download routes (after deploying an MSI-aware `worker.js`):

| Route | Artifact |
|-------|----------|
| `/download/windows-msi` | `vaultbackup-agent-windows-amd64.msi` |
| `/download/windows-amd64` | `vaultbackup-agent-windows-amd64.exe` |
| `/download/windows-arm64` | `vaultbackup-agent-windows-arm64.exe` |
| `/download/darwin-arm64` | `vaultbackup-agent-darwin-arm64` |
| `/download/darwin-amd64` | `vaultbackup-agent-darwin-amd64` |
| `/download/linux-amd64` | `vaultbackup-agent-linux-amd64` |
| `/download/linux-arm64` | `vaultbackup-agent-linux-arm64` |

Binaries are served via `GH_TOKEN` (private repo read) or R2 objects under `agents/`.

## Optional / low priority

| Item | Notes |
|------|--------|
| Standalone `vaultbackup-agent-ui-enhanced.html` | Prefer embedded UI in the agent binary |
| Branding `icon.ico` in `agent/packaging/windows/` | CI can synthesize a minimal icon if missing; commit a real icon for production MSI |
