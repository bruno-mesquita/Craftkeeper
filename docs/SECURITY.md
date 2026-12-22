# Security

The panel controls Docker on a production host, so access to it is close to root access on
that host. This document describes the threat model and the controls in place. Decision
numbers (`Dnn`) refer to [`../MEMORY.md`](../MEMORY.md).

## Threat model

- **Network exposure.** The panel listens only on explicit addresses: `127.0.0.1` and the
  Tailscale address by default. `0.0.0.0` is refused (D2). Game ports are public by design;
  the panel is not.
- **Docker is root-equivalent.** The service user needs the `docker` group to manage servers
  (D10). Anyone who controls the panel process controls the host. The panel therefore never
  passes shell commands to the host and acts only on containers it created.
- **Shared host.** Crafty and its Minecraft servers run on the same machine and must never be
  affected.
- **Game servers are untrusted.** Server files, mods and console output are treated as hostile
  input (symlinks, zip slip, oversized output).

## Authentication

- One administrator, created by the initial setup. Setup requires a one-time token printed in
  the service log at start, and is closed once an admin exists (D11).
- Passwords: 12–256 characters, Argon2id (m=19 MiB, t=2, p=1), at most 2 hashes at a time;
  verification rejects absurd stored parameters (D13).
- Login rate limit: 5 failures per username and 20 per IP in 15 minutes.
- Sessions: 128-bit random token in the cookie, only its SHA-256 is stored; 7-day absolute and
  24-hour idle expiry (D9). Cookie `HttpOnly`, `SameSite=Strict`, `Secure` under TLS.
- No default password; no password is ever logged.

## Request protection

- **CSRF**, two layers (D12): `http.CrossOriginProtection` (`Sec-Fetch-Site` / `Origin`) on the
  whole API, and an `X-CSRF-Token` tied to the session on every authenticated mutating request.
- **WebSocket** (D29): `Origin` must match `Host`; the session cookie is required and
  revalidated every 60 s and before each console command; per-user and global connection
  limits, 4 KiB messages, bounded queues, write deadlines (D28).
- **Input**: JSON bodies limited to 64 KiB with unknown fields rejected; every field validated
  in the domain; uploads, editor content, archives and listings have fixed limits (D33).
- **Headers**: `Content-Security-Policy` with `script-src 'self'` (no inline scripts) and
  `frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
  `X-Frame-Options: DENY`, `Cross-Origin-Opener-Policy: same-origin`, `Cache-Control: no-store`
  on the API.
- **Errors**: clients get a code and a generic message; Docker and internal details stay in the
  log.

## Docker

- Engine API through a small allowlist of endpoints; no SDK, no `exec`, no arbitrary commands
  (D5). Console input is written to the game's stdin (D25).
- Before acting on a container the panel inspects it and requires `craftkeeper.managed=true`
  **and** a `craftkeeper.server_id` that matches the database (D22). Metrics and lists are
  filtered by label in the daemon and checked again in the client (D17).
- A container that disappeared or changed labels is only forgotten, never touched (D23).
- Game containers: run as the panel's uid:gid (never root), `CapDrop ALL`, `no-new-privileges`,
  no swap, PID limit 2048, bounded logs, default bridge network (D21).
- Exception, only for servers with auto-pause on (D77): the image's wake-up listener (`knockd`)
  sniffs the game port and gets raw sockets from its file capability, so those containers get
  `CapAdd NET_RAW` and run **without** `no-new-privileges` (a file capability is ignored under
  it). Still non-root with every other capability dropped; the trade-off is that set-uid programs
  of the image (e.g. `sudo`) could become uid 0 inside the container, with no capability but
  `NET_RAW`. Off by default, turned on per server.
- Images are pinned by digest, so the daemon verifies their content (D19, D45).
- Pumpkin servers run the project's own image (`ghcr.io/pumpkin-mc/pumpkin`) under the same policy
  (D79). They are created with its telemetry and Bedrock listener off; deleting `pumpkin.toml`
  brings the game's defaults (both on) back. The Bedrock port is never published.

## Filesystem

- Every server file operation goes through `os.Root` on that server's directory: `..`,
  absolute paths and symlinks that escape are rejected by the kernel-backed root (D30).
- Symlinks are listed but never followed out, not editable, and skipped by zip and extraction.
- Archive extraction rejects the whole zip on any unsafe entry and limits entries and real
  uncompressed bytes (D33).
- Writes are atomic (temporary file, `fsync`, rename) and keep the original mode (D31, D32).
- Backups are stored outside the file manager's reach; restore extracts into a staging
  directory first (D36, D40). A 2 GiB disk reserve is always kept (D39).

## Version sources

The installers read version lists from fixed official HTTPS endpoints (Mojang, Fabric, Forge,
NeoForge) with the host's CA store, a 15 s timeout and an 8 MiB limit. Every value is checked
against strict patterns before it reaches a container environment, and modded servers pin
exact versions so nothing changes on restart (D43, D44).

## Mods (Modrinth)

The mods service talks to `api.modrinth.com` and downloads only from `cdn.modrinth.com`
(redirects elsewhere are refused). Modrinth IDs, file names, hashes and sizes are validated
before use; each jar is at most 256 MiB, verified against its published SHA-512 and size while
it streams into a temporary file that is renamed into `mods/` only after the check (D32), and
2 GiB of disk stay free. Icons are proxied by the panel (raster formats only, no SVG, at most
256 KiB) so the CSP keeps `img-src 'self' data:`. Mods are third-party code that runs in the
game container with its restrictions (D21); the panel cannot vouch for them (D64–D67).

## Discord status board

When `DISCORD_STATUS_WEBHOOK` is set, the panel sends one message a minute to Discord: server
names, game/version, status, player counts and `public_host:port`. Nothing else leaves the
host, and nothing is read back except the message ID. The URL is accepted only on Discord's
hosts with the webhook path shape; redirects are not followed. It holds the webhook token, so
it is never logged, and errors drop it (`*url.Error` repeats the URL). Names are escaped as
markdown and the message disables every mention (`allowed_mentions.parse = []`).

## Modpacks (Modrinth, CurseForge)

The panel only reads catalog metadata (`api.modrinth.com`, `api.curseforge.com`); the game image
downloads and installs the pack inside the container. Every value that reaches the container's
environment is validated against the catalogs' formats first: Modrinth IDs (8 base62
characters), CurseForge IDs (digits) and slugs (`[a-z0-9_-]`). Icons are proxied from
`cdn.modrinth.com` / `media.forgecdn.net` only, with the mod icon rules.

The CurseForge API key is entered in Settings, checked with CurseForge, and stored in the
SQLite `settings` table (the database file is readable only by the panel user). The API returns
only whether a key is saved and its last 4 characters. Containers of CurseForge packs receive it
as `CF_API_KEY` in their environment, which `docker inspect` shows to anyone with Docker access
(root-equivalent anyway). Removing the key does not change existing containers until a pack
update recreates them. Saving and removing the key are audited (`settings.curseforge_key`).

## Service hardening

The systemd unit runs as a dedicated `craftkeeper` user with `NoNewPrivileges`,
`ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`, no capabilities,
`MemoryDenyWriteExecute`, a `@system-service` syscall filter, restricted address families and
`UMask=0027`. Data lives in `StateDirectory=/var/lib/craftkeeper` (mode 0750). See
[`INSTALL.md`](INSTALL.md).

## Audit

Administrative actions are written to `audit_log` with user, IP, target and outcome: logins,
setup, password change, server create/start/stop/restart/kill/update/delete, console commands,
file changes and backup actions. The most recent events appear on the dashboard.

## Known gaps

- **No TLS of its own.** HTTPS comes from a local proxy (`tailscale serve`, or Cloudflare
  Tunnel for a public domain) with `SECURE_COOKIE=true`. Proxy headers are never trusted, so
  every client appears as `127.0.0.1`; a public domain must therefore sit behind Cloudflare
  Access (INSTALL.md §8c), or the global login limit could be exhausted by anyone.
- **Single administrator.** There are no roles yet.
- **Same-tick edits.** An in-place write with the same size in the same mtime tick is not
  detected by the editor's version check (D35); atomic panel writes are not affected.

## Reporting

This is a personal project. Report problems privately to the repository owner rather than in a
public issue.
