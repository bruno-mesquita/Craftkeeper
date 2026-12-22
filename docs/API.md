# REST API — v1

Base path: `/api/v1`. JSON in and out (`Content-Type: application/json`). This document is a
contract: a different backend implementation (e.g. Rust) must behave identically.
Status: **implemented and covered by contract tests** (`internal/presentation/http/api_test.go`)
unless marked *planned*.

## Conventions

- Timestamps: RFC 3339, UTC (`2026-11-17T12:00:00Z`). IDs: opaque strings.
- Request bodies: a single JSON object, max 64 KiB, unknown fields rejected.
- Authentication: `craftkeeper_session` cookie (`HttpOnly`, `SameSite=Strict`, `Secure` under TLS),
  set by login.
- CSRF: every authenticated non-GET request must send `X-CSRF-Token: <csrf_token>` (returned by
  login and `/auth/me`). In addition, all cross-origin state-changing requests are rejected
  (`Sec-Fetch-Site`/`Origin` check) with `403` plain text.
- All API responses carry `Cache-Control: no-store`.

### Errors

```json
{ "error": { "code": "validation_failed", "message": "must be 3 to 32 characters", "field": "username" } }
```

`field` is present only for `validation_failed`.

| Status | `code` | Meaning |
|---|---|---|
| 400 | `curseforge_key_invalid` | CurseForge refused the API key (when saving it, or the stored one) |
| 400 | `invalid_json` | Body is not one valid JSON object, or has unknown fields |
| 401 | `unauthenticated` | Missing, expired or revoked session |
| 401 | `invalid_credentials` | Wrong username/password (never says which) |
| 403 | `csrf_invalid` | Missing or wrong `X-CSRF-Token` |
| 403 | `setup_token_invalid` | Wrong setup token |
| 404 | `not_found` | Unknown endpoint or resource |
| 409 | `setup_completed` | Setup already done |
| 409 | `server_running` | The server must be stopped (memory/CPU limits, restore, version change, world reset/import) |
| 409 | `server_busy` | The server is being created, starting or restarting; retry shortly |
| 409 | `backup_in_progress` | A backup or restore of this server is in progress |
| 409 | `backup_not_ready` | The backup is still being made, or failed |
| 409 | `container_missing` | The server's container no longer exists; only deletion works |
| 409 | `container_not_managed` | The container no longer carries this server's labels; the panel refuses to touch it |
| 409 | `port_in_use` | The game port is taken on the host when starting |
| 409 | `modpack_server` | The server runs a modpack (ZIP scripts or a catalog pack), which chooses the game version and owns its mods |
| 409 | `curseforge_not_configured` | CurseForge needs an API key; none is saved (Settings) |
| 409 | `mods_unsupported` | The server's software has no mod loader (vanilla, Pumpkin) |
| 409 | `software_incompatible` | A version change to software of another family (Pumpkin ↔ the others): settings, player lists and world would not follow |
| 409 | `auto_pause_unsupported` | The server's software cannot pause while empty (Pumpkin) |
| 409 | `mod_incompatible` | A mod to install is declared incompatible with an installed or planned one |
| 413 | `payload_too_large` | Body over 64 KiB |
| 422 | `validation_failed` | Field-level validation error |
| 422 | `modpack_unsupported` | The modpack version needs a loader other than Fabric, Forge or NeoForge, or no Minecraft release |
| 422 | `invalid_world` | The archive holds no Minecraft world (`level.dat`) |
| 429 | `rate_limited` | Too many failed logins; retry after the window |
| 500 | `internal_error` | Unexpected server error (details only in logs) |
| 500 | `backup_failed` | The automatic backup before a version change, world reset/import or a mod update that asked for one failed; nothing was changed |
| 502 | `docker_error` | Docker rejected the operation (details only in logs) |
| 503 | `docker_unavailable` | The Docker daemon cannot be reached |
| 503 | `installer_unavailable` | An official version source (Mojang, Fabric, Forge, NeoForge) cannot be reached |
| 503 | `account_lookup_unavailable` | Mojang cannot be reached to look up a player account or skin |
| 503 | `modrinth_unavailable` | Modrinth cannot be reached, or a downloaded mod failed its size or SHA-512 check |
| 503 | `curseforge_unavailable` | CurseForge cannot be reached or sent an invalid answer |

## Objects

**User**
```json
{ "id": "string", "username": "admin", "role": "admin", "created_at": "2026-11-17T12:00:00Z" }
```

**Session**
```json
{ "user": { /* User */ }, "csrf_token": "string" }
```

## Endpoints

### `GET /health` — public
`200 {"status":"ok"}`

### `GET /setup` — public
`200 {"required": true|false}`

### `POST /setup` — public, only while setup is required
Body: `{"token": "...", "username": "...", "password": "..."}`.
The one-time token is printed to the service log at startup while setup is pending.
Username: 3–32 chars of `[A-Za-z0-9._-]`, case-insensitive unique. Password: 12–256.
`201 {"user": User}` · `403 setup_token_invalid` · `409 setup_completed` · `422`.

### `POST /auth/login` — public
Body: `{"username": "...", "password": "..."}`.
`200 Session` + `Set-Cookie` · `401 invalid_credentials` · `429 rate_limited`.

### `POST /auth/logout` — auth + CSRF
`204`, clears the cookie and deletes the session.

### `GET /auth/me` — auth
`200 Session`.

### `POST /auth/password` — auth + CSRF
Body: `{"current_password": "...", "new_password": "..."}`.
`204`; every other session of the user is revoked · `401 invalid_credentials` · `422`.

### `GET /system/stats` — auth
Cached for 2 s. Network totals exclude `lo`, `veth*`, `docker*`, `br-*`, `virbr*`.
```json
{
  "collected_at": "2026-11-17T12:00:00.123Z",
  "cpu": { "cores": 12, "usage_percent": 7.5 },
  "memory": { "total_bytes": 0, "used_bytes": 0, "available_bytes": 0 },
  "disk": { "path": "/var/lib/craftkeeper", "total_bytes": 0, "used_bytes": 0, "free_bytes": 0 },
  "network": { "rx_bytes": 0, "tx_bytes": 0, "rx_bytes_per_second": 0, "tx_bytes_per_second": 0 }
}
```

### `GET /system/containers` — auth
Metrics of containers labelled `craftkeeper.managed=true` only (other containers on the host are
never listed). Cached for 2 s. Containers that are not running are listed with zero metrics.
`cpu_percent` uses 100 per core (a container using two full cores reports 200). CPU and network
rates are computed between samples, so the first sample of a container reports 0.
`memory.used_bytes` excludes reclaimable page cache, like `docker stats`.
`server_id` is the `craftkeeper.server_id` label (empty string when absent).
`containers` is always an array (empty when there are none).
```json
{
  "collected_at": "2026-11-17T12:00:00.123Z",
  "containers": [
    {
      "id": "64-char hex", "name": "craftkeeper-srv-1", "server_id": "1", "state": "running",
      "cpu_percent": 12.5,
      "memory": { "used_bytes": 0, "limit_bytes": 0 },
      "network": { "rx_bytes": 0, "tx_bytes": 0, "rx_bytes_per_second": 0, "tx_bytes_per_second": 0 },
      "block_io": { "read_bytes": 0, "write_bytes": 0 }
    }
  ]
}
```
Errors: `503 docker_unavailable` when the Docker daemon cannot be reached.

### `DELETE /system/containers/{id}` — auth + CSRF
Stops and force-removes an orphan container: labelled `craftkeeper.managed=true` whose
`craftkeeper.server_id` has no server record. Bind-mounted files are kept. A container of a
registered server is refused (`409 container_not_managed`; use `DELETE /servers/{id}`).
`204` · `404` (not a managed container) · `409` · `502` · `503`.

### `GET /dashboard` — auth
```json
{
  "docker": { "reachable": true },
  "servers": { "total": 2, "running": 1, "stopped": 1 },
  "recent_events": [
    { "id": 2, "created_at": "...", "action": "auth.login", "target": "admin", "ip": "127.0.0.1", "success": true,
      "user": "admin", "server_id": null, "server_name": null }
  ]
}
```
`recent_events` holds the 10 newest audit events (**AuditEvent**, see `GET /audit`).
`servers.running` counts running, starting and restarting servers; `servers.stopped` counts
stopped and crashed ones; servers whose container
is missing, or whose status is unknown, are only in `total`.

### `GET /audit?server_id=&action=&failed=true&before=&limit=` — auth
The audit log, newest first. All parameters are optional: `server_id` (events about that
server, including a deleted one), `action` (one of the actions below), `failed=true|false`
(only unsuccessful events), `before` (only events with a smaller `id`; pass the previous
page's `next_before`) and `limit` (1–200, default 50).
```json
{
  "events": [
    { "id": 41, "created_at": "2026-11-18T12:00:00Z", "action": "server.console_command", "target": "list",
      "ip": "127.0.0.1", "success": true, "user": "admin", "server_id": "ABCDEFGHIJKLMNOPQRSTUVWXYZ",
      "server_name": "Survival" }
  ],
  "next_before": 41
}
```
**AuditEvent:** `user` is the username, `null` for the panel itself (crash loop, scheduled
backups) or an unknown user (failed login). `server_id` is `null` for events not about one
server and for events recorded before migration `0006_audit_server` (their target names the
server). `server_name` is the server's **current** name, `null` once it is deleted.
`next_before` is `null` on the last page. Errors: `422 validation_failed` (`field`: `limit`,
`before`, `action`, `server_id` or `failed`).

Audit actions: `auth.setup`, `auth.login`, `auth.logout`, `auth.password_change`,
`server.create`, `server.update`, `server.start`, `server.stop`, `server.restart`,
`server.kill`, `server.delete` (target: server name), `server.crash_loop` (no user; see
Servers), `server.oom` (no user; the kernel killed the server for exceeding its memory limit; target: `<name>: <n> MB limit`), `server.version_change`, `server.auto_pause` (target: `<name>: on|off`), `server.restart_schedule` (target: `<name>: <HH:MM> <time zone>` or `<name>: off`; the daily restart itself is a `server.restart` without a user), `server.migrate` (historical: containers recreated once after the rename to Craftkeeper), `world.reset`, `world.import` (see World), `server.console_command` (target: the command typed in the console, at most 200
bytes; commands the panel sends itself for backups and player lists are not recorded as
console commands), `container.delete`, `modpack.*`, `file.*`, `backup.*`, `whitelist.*`,
`player.*`, `ip.*` (see their sections).

## Servers

Game servers run in Docker containers labelled `craftkeeper.managed=true` and
`craftkeeper.server_id=<id>`. Before acting on a container the panel checks both labels against
its database; other containers on the host are never listed or touched.

**Server**
```json
{
  "id": "26 characters [A-Z2-7]", "name": "Survival", "description": "",
  "game": "minecraft", "loader": "forge", "version": "1.20.1", "loader_version": "47.3.0",
  "status": "running", "failure": "",
  "memory_mb": 2048, "cpu_cores": 1.5, "port": 25601,
  "container_id": "64-char hex", "created_at": "...", "updated_at": "...",
  "crash": null, "modpack": null, "auto_pause": false, "paused": false
}
```
`status` is read from Docker on every request, never stored:
`running`, `starting` (running, health check not passed yet), `stopped`, `crashed` (stopped by
the panel after a crash loop, see below), `restarting`,
`missing` (container gone or no longer labelled for this server), `unknown` (Docker unreachable),
`creating` (the panel is still pulling the image and creating the container; `container_id` is
empty) and `create_failed` (the background creation failed; `failure` says why, nothing but the
record is left, and only `DELETE` works). `failure` is empty in every other status. Servers
whose creation did not finish are removed when the panel restarts.
`cpu_cores` is a number (0.5 = half a core); it is stored with 0.001-core precision.
`loader` (the server software) is `vanilla`, `fabric`, `forge`, `neoforge` or `pumpkin`. `version` is the Minecraft release
(`"LATEST"` only for vanilla: it follows the newest release on every start). `loader_version`
is the exact loader or Pumpkin build installed (empty for vanilla); it never changes by itself.
`modpack` is the catalog modpack the server runs, or `null` (see Modpacks):
`{"source": "modrinth"|"curseforge", "project_id", "slug", "version_id", "name", "version_name"}`.
The pack then sets `loader` and `version`, and `loader_version` is empty (the pack pins it).
`auto_pause`: the game image freezes the game while nobody plays and wakes it when a player
connects (see `PUT /servers/{id}/auto-pause`). `paused` is `true` while it is frozen: the status
stays `running`, nobody is playing, and the panel does not ping the game (the connection would
wake it). Always `false` without `auto_pause` or when the server is not `running`.

**Crash loop.** Containers restart by themselves after a crash (`unless-stopped`). When the
restart policy restarts a server's container 3 times within 10 minutes, the panel stops it,
records `crash` = `{"at": "RFC 3339", "restarts": 3}` and audits `server.crash_loop` (no user;
target `<server name>: <n> restarts`). While its container stays stopped, the server's status
is `crashed`, which behaves like `stopped` everywhere (start, limits, backups, restore, player
lists). The record survives panel restarts and is cleared by the next successful `start` or
`restart`; `crash` is `null` otherwise. The game's own report, if it wrote one, is the newest
file in `crash-reports/` (Files API).

An `{id}` that is not a valid server ID answers `404 not_found` without any lookup.

### `GET /servers` — auth
`200 {"servers": [Server]}`, ordered by name. Always an array. When Docker is unreachable the
list is still returned, with status `unknown`.

### `POST /servers` — auth + CSRF
Body: `{"name", "description"?, "loader"?, "version"?, "loader_version"?, "modpack"?, "memory_mb", "cpu_cores", "port"?, "accept_eula", "start"?}`.
- `name`: 1–48 printable characters, no surrounding spaces, unique (case-insensitive).
- `description`: up to 500 characters.
- `loader`: `vanilla` (default), `fabric`, `forge`, `neoforge` or `pumpkin`.
- `version`: vanilla: `"LATEST"` (default) or a release such as `"1.21.4"`. Others: required,
  a release the software supports (see Installers).
- `loader_version`: not for vanilla; a build listed for that release. Omitted: the recommended build
  is chosen and stored.
- `memory_mb`: 512–16384. `cpu_cores`: 0.5 up to the number of host CPUs.
- `port`: within the configured game port range; omitted or `0` picks the first free one.
- `accept_eula`: must be `true` (the Minecraft EULA).
- `start`: `true` starts the server as soon as its container exists. Default `false`.
- `modpack`: `{"source", "project_id", "version_id"}`, a version listed by
  `GET /modpacks/{source}/{project}/versions`. It replaces `loader`, `version` and
  `loader_version` (sending any of them is `422`): the panel reads the version from its catalog
  and the game image downloads and installs the pack on the first start (follow it in the
  console). `404` (unknown project or version) · `409 curseforge_not_configured` · `422
  modpack_unsupported` · `400 curseforge_key_invalid` · `503 modrinth_unavailable|curseforge_unavailable`.

The input, the port and (for modded servers) the official version lists (cached for 1 hour) are
checked before answering; the server is then recorded and returned with status `creating`.
In the background the panel pulls the pinned game image for the release's Java version if
needed (the first creation can take minutes), creates the data directory and a **stopped**
container, then becomes `stopped` (or starts, with `start`). If that fails, the directory and
container are removed and the server shows `create_failed`. Forge and NeoForge run their
installer on the first start. Poll `GET /servers/{id}` (or the list) to follow it.
`202 Server` · `422` (`field` names the input) · `503 installer_unavailable` (modded only).

### `GET /servers/{id}` — auth
`200 Server` · `404`.

### `PATCH /servers/{id}` — auth + CSRF
Body: any of `{"name", "description", "memory_mb", "cpu_cores"}`. Name and description can
change at any time; limits only while the server is stopped. A new memory limit sets the heap
on the next start.
`200 Server` · `404` · `409 server_running` · `409 server_busy` (creating) ·
`409 container_missing` (also `create_failed`) · `422`.

### `PUT /servers/{id}/auto-pause` — auth + CSRF
Body `{"enabled": bool}` (required). Turns auto-pause on or off for a **stopped** server; it
applies from the next start. It lives in the container's configuration, so the container is
replaced like in a version change (same game, port, limits, directory and crash record; any
failure keeps the old one). The same value as now changes nothing. With auto-pause the game
freezes 10 minutes after a start without players and 1 hour after the last one leaves, and
resumes on the next connection attempt (the player's first attempt may time out). The
container then gets `NET_RAW` and runs without `no-new-privileges` (see SECURITY.md).
Audit `server.auto_pause`.
`200 Server` · `404` · `409 server_running` · `409 server_busy` (creating or being replaced) ·
`409 container_missing` · `409 auto_pause_unsupported` · `422` · `502` · `503`.

### `GET /servers/{id}/restart-schedule` — auth
`200 RestartSchedule`:
`{"enabled": bool, "time": "HH:MM"|null, "timezone": string|null, "next_run_at": RFC3339|null}`.
`time` and `timezone` are `null` for a server whose schedule was never set; they are kept
while it is off. `next_run_at` is `null` while it is off. `404`.

### `PUT /servers/{id}/restart-schedule` — auth + CSRF
Body `{"enabled": bool, "time": "HH:MM", "timezone": "<IANA name>"}` (all required; 24-hour
`time`, `timezone` such as `America/Sao_Paulo`; the host runs in UTC, so the client sends its
own zone). Allowed in any status. Every day at `time` in `timezone`, a **running** server
gets chat warnings (`tellraw`, yellow, English) 5 minutes, 1 minute and 10 seconds before, then
a `restart` like `POST /servers/{id}/restart` (the game saves; a `paused` game is woken first),
recorded as `server.restart` without a user. A server not running at warning or restart time
is left alone until the next day. During the countdown no backup, restore or protected change
of the server starts (`409 server_busy`; scheduled backups run after); a backup or restore
already running delays the countdown until it ends. A countdown that cannot start within
30 minutes of `time` (panel down, long backup) is skipped until the next day; one starting
late still gives the full 5 minutes. Saving the schedule cancels a countdown in progress.
Audit `server.restart_schedule`.
`200 RestartSchedule` · `404` · `422` (`enabled`, `time`, `timezone`).

### `POST /servers/{id}/start|stop|restart|kill` — auth + CSRF
`stop` and `restart` ask the game to save and stop, and kill it after 60 s; a `paused` game is
woken first (at most 10 s) so that it can save. `kill` stops it
immediately (unsaved changes are lost). Starting a running server or stopping/killing a
stopped one is not an error.
`200 Server` · `404` · `409 server_busy` (creating) · `409 container_missing` (also
`create_failed`) · `409 container_not_managed` · `409 port_in_use` (start) · `502` · `503`.

### `DELETE /servers/{id}?delete_files=true|false` — auth + CSRF
Stops the server gracefully (waking a `paused` game first), removes its container, then deletes its files and backups
(`delete_files=true`) or moves them to `servers/.deleted/<id>-<unix time>` and
`backups/.deleted/<id>-<unix time>` (default), and removes the record. A container that is already gone, or that no longer carries this server's
labels, is left alone and only forgotten. A `create_failed` server is just forgotten; one
still `creating` answers `409 server_busy`.
`204` · `404` · `409 server_busy` · `422` (invalid `delete_files`) · `502` · `503`.

## Installers

Version lists read from the official sources (Mojang, Fabric meta, Forge and NeoForge maven),
cached for 1 hour. A source that cannot be reached answers `503 installer_unavailable`.
Pumpkin's list is built into the panel: only the builds whose image it pins.

### `GET /installers/{loader}/versions` — auth
`200 {"versions": ["1.21.1", "1.20.1", …]}`: the Minecraft releases the loader supports, newest
first (no snapshots). For `vanilla` the list starts with `"LATEST"`. Always an array.
`404` unknown loader · `503 installer_unavailable`.

### `GET /installers/{loader}/versions/{minecraft}` — auth
`200 {"loader_versions": ["47.4.5", "47.3.0", …], "recommended": "47.3.0"}`, newest first.
Recommended: Fabric's newest stable loader; Forge's promoted build (`recommended`, else
`latest`); NeoForge's newest non-beta build (else the newest); Pumpkin's newest build.
`404` vanilla, unknown loader or release not supported · `503 installer_unavailable`.

## Files

The file manager of a server. Every operation is confined to the server's directory
(`<data dir>/servers/<id>`): paths are relative to it, `/`-separated, and `""` or `/` is its
root. A path with `..`, a backslash, NUL or control characters, longer than 1024 bytes or with
a segment over 255 bytes answers `422 validation_failed` (`field`: `path`, `from`, `to` or
`destination`). Symbolic links are listed but never followed outside the server directory
(`422`); they cannot be edited, and zip downloads and extractions skip them.

Writes are allowed while the server runs (the game may overwrite configuration files, and
changing world files while it runs can corrupt them). Uploads and edits are atomic: written to
a temporary file next to the target, then renamed. Files the panel creates belong to the user
the game container runs as. Every change is recorded in the audit log (`file.upload`,
`file.write`, `file.mkdir`, `file.rename`, `file.delete`, `file.extract`; target
`<server name>: /<path>`).

Transfers have no total time limit; a download or upload that makes no progress for 60 s is
dropped.

**FileEntry**
```json
{"name": "server.properties", "type": "file", "size": 1234, "modified_at": "2026-11-17T12:00:00Z"}
```
`type`: `file`, `dir` (size 0), `symlink` (size of the link itself) or `other` (devices,
sockets; never opened).

Errors common to these endpoints: `404 not_found` (server or path) · `409 not_a_directory` ·
`409 is_a_directory` · `422 validation_failed` · `507 insufficient_storage`.

### `GET /servers/{id}/files?path=<dir>` — auth
`200 {"path": "world", "entries": [FileEntry], "truncated": false}`. Directories first, then
by name. At most 10 000 entries; `truncated` is `true` when there are more.

### `GET /servers/{id}/files/download?path=<path>` — auth
A file is sent as `application/octet-stream` with `Content-Length`; a directory as a zip archive
(`application/zip`, entries prefixed with the directory's name, or `server/` for the root;
symlinks skipped; files changing during the download may be captured inconsistently). Both with
`Content-Disposition: attachment`. An error after the transfer started aborts the connection.

### `GET /servers/{id}/files/content?path=<file>` — auth
For the editor: `200 {"path", "content", "version", "size"}`. `version` is opaque.
`413 file_too_large` (over 1 MiB) · `415 not_text` (not UTF-8, or contains NUL) ·
`422` (symlink, special file or root).

### `PUT /servers/{id}/files/content` — auth + CSRF
Body `{"path", "content", "version"?}` (body up to ~6 MiB; `content` up to 1 MiB). Creates or
replaces the file; an existing file keeps its permissions. With `version`, the file must still
be at that version, else `409 file_changed` (also when it was deleted). Without `version` the
file is written unconditionally.
`200 {"version"}` · `409 file_changed` · `413 file_too_large`.

### `POST /servers/{id}/files/upload?path=<dir>&overwrite=true|false` — auth + CSRF
`multipart/form-data`; every part with a file name is saved in `<dir>` under its base name
(other fields are ignored). Streamed to disk, up to 10 GiB per request. Without
`overwrite=true` an existing file answers `409 file_exists` (files saved earlier in the same
request are kept).
`201 {"files": [FileEntry]}` · `400 invalid_multipart` · `409 file_exists` ·
`413 payload_too_large` · `422` (no file, invalid name, invalid `overwrite`).

### `POST /servers/{id}/files/directory` — auth + CSRF
Body `{"path"}`; the parent must exist. `204` · `409 file_exists`.

### `POST /servers/{id}/files/rename` — auth + CSRF
Body `{"from", "to"}`; also moves between directories. An existing `to` is never replaced
(`409 file_exists`); a directory cannot move into itself (`422`). `204`.

### `POST /servers/{id}/files/extract` — auth + CSRF
Body `{"path": "<zip file>", "destination": "<dir>", "overwrite"?: false}`. Entries are
validated like any path (an entry with `..` or an absolute name rejects the whole archive);
names without the zip UTF-8 flag are decoded as CP437, as the format specifies (so a byte
`0x15` becomes `§`, common in Minecraft world names); symlinks are skipped. Limits: 100 000 entries and 16 GiB actually decompressed. Conflicts are
checked before anything is written; a corrupt entry found midway leaves the entries already
written.
`200 {"entries": n}` · `409 file_exists` · `413 archive_too_large` · `422 invalid_archive`.

### Modpack scripts

Modpacks are imported through the existing file upload and ZIP extraction endpoints. Upload the
server-pack ZIP into the server root, then extract it into the root (overwrite is disabled by
default). The panel discovers regular `.sh` files inside the server directory; symlinks are
not followed. Create the server with the modpack's exact Minecraft version first because that
version selects the Java image used to run its scripts.

After extraction the web client looks for an `icon.png` in the scripts' directories, then the
root, and when no `server-icon.png` sits next to it, uploads a 64×64 PNG made from it as
`server-icon.png` in that directory (client only, through the same upload endpoint).

`GET /servers/{id}/modpack` returns `{ "supported", "scripts", "install_script", "start_script", "installed" }`.
`PUT /servers/{id}/modpack` accepts `{ "install_script", "start_script" }`; both paths must
refer to discovered shell scripts and the server must be stopped. They may be the same script
(packs whose single script both installs and starts the server); it then runs once per start. The chosen paths are stored
as server metadata inside the data directory and included in backups.

`POST /servers/{id}/modpack/install` starts the managed container. On its first start it runs
the selected installer as the container's unprivileged server user; after success it records
completion and immediately runs the selected startup script. Later starts run only the startup
script. Installer and game output use the existing Console stream. A failed installer does not
mark installation complete; the container stays idle to avoid an automatic restart loop. Stop
it, then start installation again to retry. This feature is available for servers
created after the modpack-capable container wrapper is installed; older containers remain
unchanged and report `supported: false`.

Scripts are executable code from the uploaded pack. The panel runs them only inside its
managed, resource-limited, non-root container; installation is an explicit user action.

### `DELETE /servers/{id}/files?path=<path>` — auth + CSRF
Deletes a file, a symlink (never its target) or a directory with everything inside. The root
cannot be deleted (`422`). `204`.

## Backups

A backup is a zip archive of the server's whole directory (directories and regular files;
symlinks and the panel's temporary files are skipped), stored in
`<data dir>/backups/<server id>/<backup id>.zip`, outside the file manager's reach. Backups
live on the same disk as the server: download them to keep a copy elsewhere.

- **Running server:** the panel sends `save-off` and `save-all flush` to the game console and
  waits (up to 60 s) for the game's `Saved the game`; the archive is written with saving
  paused and `save-on` is always sent afterwards. Players are told in the chat (gray
  `tellraw @a`): `[Backup] Starting server backup...`, then `[Backup] Backup complete.` or
  `[Backup] Backup failed; automatic saving is back on.`; a message that cannot be sent never
  fails the backup. These commands are covered by the `backup.create` audit event, not
  recorded as console commands.
- **Stopped server** (or its container is missing): archived directly. If the server is
  started during the backup, the backup fails (`server_busy`).
- A starting or restarting server answers `409 server_busy`; without Docker, `503`.
- One backup or restore per server at a time (`409 backup_in_progress`), and one archive is
  written at a time across all servers (others wait as `creating`).
- Disk reserve: a backup is refused (`507 insufficient_storage`) unless the free space minus
  2 GiB is at least the size of the server's files; a restore may decompress at most the free
  space minus 2 GiB.

Audit: `backup.create`, `backup.restore`, `backup.delete`, `backup.schedule_update` (target
`<server name>: <backup id>`, or the server name for the schedule). Scheduled backups and
retention are recorded without a user.

**Backup**
```json
{"id": "string", "kind": "manual", "status": "ready", "size_bytes": 123456, "failure": "",
 "created_at": "2026-11-17T12:00:00Z", "completed_at": "2026-11-17T12:01:30Z"}
```
`kind`: `manual` or `scheduled`. `status`: `creating` (queued or being written; `size_bytes`
0, `completed_at` null), `ready`, or `failed` (no archive). `failure`, set when failed:
`interrupted` (the panel stopped meanwhile), `save_timeout` (the game did not confirm its
save), `server_busy`, `insufficient_storage`, `docker_unavailable` or `error` (details in the
panel log).

**BackupSchedule**
```json
{"interval_hours": 24, "retain": 7, "next_run_at": "2026-11-18T12:00:00Z"}
```
`interval_hours`: 0 (off) to 720. `retain`: how many scheduled backups to keep, 0 (all) to
100; after each successful scheduled backup the older scheduled ones beyond `retain` and all
failed scheduled ones are deleted. Manual backups are never deleted automatically.
`next_run_at` is null while off. A due backup of a busy server (another backup, a restore,
starting) is retried every minute; any other refusal (e.g. no disk space) is stored as a failed
scheduled backup and the next run is one interval later. After the panel was down for longer
than an interval, one backup runs at startup.

Errors common to these endpoints: `404 not_found` (server or backup) · `503 docker_unavailable`.

### `GET /servers/{id}/backups` — auth
`200 {"backups": [Backup]}`, newest first.

### `POST /servers/{id}/backups` — auth + CSRF
Starts a manual backup. No body. Answers at once with `202 Backup` (`status: creating`); poll
the list until it is `ready` or `failed`.
`409 server_busy` · `409 backup_in_progress` · `507 insufficient_storage`.

### `GET /servers/{id}/backups/{backupID}/download` — auth
The archive as `application/zip` with `Content-Length` and
`Content-Disposition: attachment; filename=<server name>-<YYYYMMDD-HHMMSS>.zip` (UTC). An
error after the transfer started aborts the connection. `409 backup_not_ready`.

### `POST /servers/{id}/backups/{backupID}/restore` — auth + CSRF
Replaces the server's files with the backup; the server must be stopped. The backup is first
extracted next to the server; only then the current directory is moved to
`servers/.deleted/<id>-<unix time>-pre-restore` (recoverable by hand) and the restored one put
in its place, so a failure or a cancelled request leaves the server as it was. If the server
was started during the extraction, nothing is replaced (`409 server_running`). Restored files
belong to the game container's user, with modes 0640/0750. Can take minutes (no response
until done; the request may run up to 30 min).
`204` · `409 server_running` · `409 backup_not_ready` · `409 backup_in_progress` ·
`422 invalid_archive` · `507 insufficient_storage`.

### `DELETE /servers/{id}/backups/{backupID}` — auth + CSRF
Deletes the backup and its archive. `204` · `409 backup_in_progress` (being made, or a restore
of this server is running).

### `GET /servers/{id}/backups/schedule` — auth
`200 BackupSchedule` (off for a server that never had one).

### `PUT /servers/{id}/backups/schedule` — auth + CSRF
Body `{"interval_hours", "retain"}` (both required). The next run is one interval from now;
when only `retain` changes, the planned run is kept.
`200 BackupSchedule` · `422 validation_failed` (`interval_hours`, `retain`).

## Players

Whitelist, operators and ban lists of a Minecraft server. The lists are read from the game's
files (`whitelist.json`, `ops.json`, `banned-players.json`, `banned-ips.json`, and
`white-list` in `server.properties`), so they show what is on disk. Pumpkin keeps the lists in
`data/` and the settings in `pumpkin.toml` (`white_list`, `enforce_whitelist`,
`networking.java.online_mode`, `networking.java.max_players`, `op_permission_level`); as it
forgets `whitelist on|off` on restart, the panel also writes the switch to that file.

- **Running (or starting) server:** every change is sent to the game console (`whitelist
  on|off|add|remove`, `op`, `deop`, `ban`, `pardon`, `ban-ip`, `pardon-ip`), because the running game owns
  those files and rewrites them. The game resolves UUIDs; it may write its files a moment
  after the `204`. Only the player action is audited (e.g. `whitelist.add`), not the command.
- **Stopped server (or missing container):** the files are edited directly. The whitelist
  switch sets `white-list` and `enforce-whitelist` in `server.properties`, keeping its other
  lines. Adding a player or a player ban needs a UUID: offline-mode servers
  (`online-mode=false` in `server.properties`) get one computed by the panel; otherwise the
  account is looked up at Mojang (`api.mojang.com`) and stored with Mojang's UUID and name
  spelling. An unknown name is `422 validation_failed` (field `name`); Mojang unreachable or
  rate limiting is `503 account_lookup_unavailable`. Removals and IP bans never need a UUID.
  A new operator gets the level of `op-permission-level` (1–4, default 4) and
  `bypassesPlayerLimit: false`, like the game's `op` command.
- Restarting servers answer `409 server_busy`; without Docker, `503 docker_unavailable`.
- A list file that is not a valid JSON array is never overwritten: `422 validation_failed`
  (field is the file name).
- Removing something that is not on the list succeeds (idempotent). Names are matched
  case-insensitively.

Audit: `whitelist.toggle` (target `<server name>: on|off`), `whitelist.add`,
`whitelist.remove`, `player.op`, `player.deop`, `player.ban`, `player.pardon`, `ip.ban`,
`ip.pardon` (target
`<server name>: <player name or IP>`).

### `GET /servers/{id}/players` — auth
`200 {"whitelist": {"enabled": bool, "players": [{"uuid", "name"}]}, "ops": [{"uuid", "name",
"level": int}], "banned_players":
[{"uuid", "name", "created", "source", "expires", "reason"}], "banned_ips": [{"ip",
"created", "source", "expires", "reason"}]}`. `created`, `source` and `expires` are the
game's own strings (`expires` is `forever` for panel-made bans).

### `GET /servers/{id}/players/online` — auth
Who is connected, asked to the running game with the Minecraft Server List Ping (the
status request of the client's server list) on `127.0.0.1:<server port>`, 3 s timeout, never
cached. `200 {"online": int, "max": int, "players": [{"uuid", "name"}]}`. `players` is the
sample the game shares: vanilla lists at most 12 names and none with
`hide-online-players=true`, so it may be shorter than `online`; entries that are not real
players (formatted text, the zero UUID) are dropped. A `paused` server is not pinged (that
would wake it): it answers `{"online": 0, "max": <max-players of server.properties, 0 if
unreadable>, "players": []}`. `409 server_not_running` (stopped,
missing, creating…) · `503 game_unreachable` (container running but the game does not answer
yet, e.g. still loading the world) · `503 docker_unavailable`. Not audited.

### `PUT /servers/{id}/players/whitelist` — auth + CSRF
Body `{"enabled": bool}`. `204`.

### `POST` / `DELETE /servers/{id}/players/whitelist` — auth + CSRF
Body `{"name"}`: 1 to 16 letters, digits or underscores. `204` · `422 validation_failed` ·
`503 account_lookup_unavailable` (`POST` on a stopped online-mode server).

### `POST` / `DELETE /servers/{id}/players/ops` — auth + CSRF
Body `{"name"}`, as for the whitelist. `204` · `422 validation_failed` ·
`503 account_lookup_unavailable` (`POST` on a stopped online-mode server).

### `POST` / `DELETE /servers/{id}/players/bans` — auth + CSRF
Body `{"name", "reason"}` (`reason` optional, at most 200 characters, one line, ignored by
`DELETE`). `204` · `422 validation_failed`.

### `POST` / `DELETE /servers/{id}/players/ip-bans` — auth + CSRF
Body `{"ip", "reason"}` (IPv4 or IPv6; `reason` as above). `204` · `422 validation_failed`.

### `GET /players/{uuid}/avatar` — auth
Face of the account's skin (8×8 PNG, hat layer included) for the player lists; the UUID may
have hyphens or not. The panel fetches the profile from `sessionserver.mojang.com` and the
skin from `textures.minecraft.net` only. `200 image/png` with `Cache-Control: private,
max-age=86400` · `404 not_found` (no account, no custom skin, or an offline-mode UUID, which
is answered without contacting Mojang) · `422 validation_failed` (field `uuid`) ·
`503 account_lookup_unavailable`.

## World

Changes that can lose a world: the game version, resetting the world and importing another.
Each needs a **stopped** (or crashed) server and starts with a full backup of it, as a manual
backup (listed under Backups, never removed by retention), so a restore undoes it. Input is
checked before the backup; the change runs only if the backup succeeded (`500
backup_failed`, nothing changed) and the server is still stopped afterwards (`409
server_running`, the backup stays). Backups and restores of the server are refused meanwhile
(`409 backup_in_progress`). The requests are synchronous and may take minutes on big worlds.
Other errors: `409 server_running` · `409 server_busy` · `409 backup_in_progress` · `409
container_missing` · `507 insufficient_storage` (no room for the backup) · `503
docker_unavailable`.

The world directory is `level-name` from `server.properties` (`world` when unset), a path
inside the server directory. For Pumpkin, here and below, the file is `pumpkin.toml` and the
keys are `default_level_name` and `seed`. To download it, use `GET /servers/{id}/files/download?path=<it>`
(a zip of the folder).

### `POST /servers/{id}/version` — auth + CSRF
Body `{"loader", "version", "loader_version"}` as in `POST /servers` (`loader_version`
optional: the recommended build). Replaces the container with one for the new version, with
the same port, limits and files; the old container is only removed once the new one is
recorded, and any failure puts it back. Downgrades and loader changes are allowed (the game
cannot convert a world to an older version, and mods must match the loader: the UI warns),
but only within a family: Pumpkin on one side, everything else on the other.
A recorded crash loop is cleared. `200` with the server · `409 modpack_server` · `409 software_incompatible` · `422
validation_failed` · `503 installer_unavailable`. Audit `server.version_change` (target
`<server name>: <loader> <version> [<build>] → <loader> <version> [<build>]`).

### `POST /servers/{id}/world/reset` — auth + CSRF
Body `{"seed"}` (optional; at most 64 characters, one line, no backslash). Deletes the world
directory; the game generates a new one on the next start. With `seed`, `level-seed` in
`server.properties` is set to it first (`""` = random); without it the file is untouched.
`204` · `422 validation_failed` (field `seed`, or `level-name` when it points outside the
server). Audit `world.reset` (target `<server name>: <world directory>`).

### `POST /servers/{id}/world/import` — auth + CSRF
Body `{"path"}`: a `.zip` already uploaded to the server directory (`POST
/files/upload`). The archive holds the world at its root or in one top-level folder (a
`__MACOSX` folder is ignored); `level.dat` marks it. It is unpacked with the limits of
`files/extract` into a temporary folder and checked; the archive is deleted, then the server
is backed up and the world directory replaced. `204` · `422 invalid_world` (the archive and
the current world are kept) · `422 invalid_archive` · `413 archive_too_large` · `422
validation_failed` (field `path`). Worlds in the Bukkit layout (separate `world_nether`,
`world_the_end`) are not supported. Audit `world.import`.

## Mods

Mods of modded servers (Fabric, Forge, NeoForge) from [Modrinth](https://modrinth.com). The
jars in the server's `mods/` folder are the only state: nothing is stored in the database.
Modrinth identifies each file by its SHA-512, so a jar uploaded by hand appears too (with
`project`/`version` null when Modrinth does not know it). A disabled mod is renamed to
`<file>.disabled`, which the loaders skip. Mods may change while the server runs; the game
reads them on its next start. One mod operation per server at a time (`409 server_busy`).

Every endpoint answers `409 mods_unsupported` (vanilla), `409 modpack_server` (a configured
modpack owns the mods) and `409 server_busy` (being created). Downloads come only from
`https://cdn.modrinth.com/`, are at most 256 MiB each, are checked against the size and
SHA-512 Modrinth publishes while they stream (`503 modrinth_unavailable` on a mismatch, and no
file is kept), and must leave 2 GiB free on the disk (`507 insufficient_storage`). The panel
writes a downloaded file under a sanitized name (`[A-Za-z0-9._+-]`, ending in `.jar`).

Objects:

- **project** `{"id", "slug", "title", "description", "has_icon", "server_side", "downloads"}`
  (`server_side`: `required`, `optional`, `unsupported` or `unknown`).
- **version** `{"id", "project_id", "name", "number", "type", "published_at", "file_name",
  "size", "loaders": [], "game_versions": [], "dependencies": [{"project_id", "version_id",
  "kind"}]}` (`type`: `release`, `beta`, `alpha`; `kind`: `required`, `optional`,
  `incompatible`, `embedded`; either ID of a dependency may be `""`).
- **mod** `{"file", "enabled", "size", "modified_at", "project", "version", "update"}`:
  `project`/`version` null when Modrinth does not know the file; `update` is the newest
  version for the server's loader and Minecraft version when it is newer than the installed
  one, else null.

### `GET /servers/{id}/mods` — auth
`{"mods": [mod], "catalog_unavailable": false}` sorted by file name. When Modrinth cannot be
reached the files are still listed, with null `project`/`version`/`update` and
`catalog_unavailable: true`.

### `GET /servers/{id}/mods/search?q=&offset=` — auth
Mods for the server's loader and Minecraft version that run on servers (`server_side`
required or optional): by relevance, or by downloads when `q` is empty. Pages of 20.
`{"hits": [project], "offset", "total"}` · `422 validation_failed` (`q` over 100
characters, `offset` outside 0–10000) · `503 modrinth_unavailable`.

### `GET /servers/{id}/mods/projects/{project_id}/versions` — auth
The project's versions for the server's loader and Minecraft version, newest first.
`{"versions": [version]}` · `422 validation_failed` (field `project_id`: not an 8-character
Modrinth ID, or unknown project).

### `POST /servers/{id}/mods` — auth + CSRF
Body `{"project_id", "version_id"}` (`version_id` optional: the newest release, else the
newest version, for the server). Installs the mod and, breadth first, the `required`
dependencies whose project is not installed yet (enabled or disabled), each at its newest
compatible version; at most 32 files per request. Refused with `409 mod_incompatible` when a
mod involved declares an installed or planned one `incompatible` (or the reverse). All or
nothing: a failed download removes the files the request wrote. `200 {"installed":
["<file>", …], "updated": []}` (the mod first) · `422 validation_failed` (project already
installed; version of another project or not for this server; a dependency without a
compatible version; more than 32 files) · `409 file_exists` · `503 modrinth_unavailable`.
Audit `mod.install` per file (target `<server name>: <file>`).

### `POST /servers/{id}/mods/update` — auth + CSRF
Body `{"files": ["<file>", …], "backup": true|false}`; `files` empty or omitted updates every
mod that has an `update`. With `backup: true` (default `false`) a full backup of the server is
made first (as in [World](#world), but the server may be running: the backup is online). Then
it downloads each new version (a disabled mod stays
disabled) and new `required` dependencies, and removes the old files. Nothing to update:
`200` without a backup. `200 {"installed": ["<new dependency>", …], "updated": [{"from",
"to"}]}` · `422 validation_failed` (field `files`: not installed, or no update) · `409
mod_incompatible` · `500 backup_failed` · `503 modrinth_unavailable`. Audit `mod.update`
(target `<server name>: <old file> → <new file>`), `mod.install` for new dependencies.

### `PATCH /servers/{id}/mods/files/{file}` — auth + CSRF
Body `{"enabled": true|false}`. Renames `<name>.jar` ↔ `<name>.jar.disabled`.
`200 {"file": "<new name>", "enabled"}` · `404 not_found` · `409 file_exists` · `422
validation_failed` (field `file`: not a `.jar` or `.jar.disabled` name; field `enabled`
missing). Audit `mod.enable` / `mod.disable` (target `<server name>: <file before>`).

### `DELETE /servers/{id}/mods/files/{file}` — auth + CSRF
Deletes the mod file. `204` · `404 not_found` · `422 validation_failed`. Audit `mod.remove`.

### `GET /mods/icons/{project_id}` — auth (Modrinth packs use `GET /modpacks/modrinth/{id}/icon`)
The project's icon, fetched from `cdn.modrinth.com` (the client never passes a URL). Only
PNG, JPEG, GIF and WebP up to 256 KiB. `200` with the sniffed type and `Cache-Control:
private, max-age=86400` · `404 not_found` (no icon, or not a raster image) · `422
validation_failed` · `503 modrinth_unavailable`.

## Modpacks

Modpacks from **Modrinth** (no key) and **CurseForge** (needs an API key, see Settings) for a new
server (`POST /servers` with `modpack`). Only packs whose version runs Fabric, Forge or NeoForge
on a Minecraft release are offered. The panel only reads the catalogs: the game image
(`TYPE=MODRINTH` / `TYPE=AUTO_CURSEFORGE`) downloads the pack, installs its loader and files on
start, and when the pack version changes removes the previous version's files; the world is
never touched. Some CurseForge mods forbid downloads by third parties: the console lists them,
and the user uploads them to `downloads/` (Files) and starts the server again. A catalog pack
server has no Mods API (`409 modpack_server`) and no `POST /version` (`409 modpack_server`).

**ModpackVersion**: `{"id", "name", "type": "release"|"beta"|"alpha", "published_at",
"loader", "game_version"}`. Lists are newest first.

### `GET /modpacks/search?source=modrinth|curseforge&q=&offset=` — auth
`200 {"hits": [Project], "offset", "total"}` with `Project` as in Mods search (`id` is the
Modrinth project ID or the CurseForge mod ID; `server_side` is always `required` for
CurseForge). Most relevant first, or most downloaded/popular with an empty `q`. Pages of 20.
`422 validation_failed` (`source`, `q` over 100 characters, `offset` outside 0–9900) · `409
curseforge_not_configured` · `400 curseforge_key_invalid` · `503`.

### `GET /modpacks/{source}/{project}/versions` — auth
`200 {"versions": [ModpackVersion]}`. CurseForge server packs and unavailable files are left
out (the game image installs from the regular pack file; at most the 50 newest files are read).
`404` · `409 curseforge_not_configured` · `422 validation_failed` · `503`.

### `GET /modpacks/{source}/{project}/icon` — auth
The pack's icon from `cdn.modrinth.com` or `media.forgecdn.net`, with the same rules and
answers as `GET /mods/icons/{project_id}`.

### `GET /servers/{id}/modpack/versions` — auth
`200 {"modpack": {…}, "versions": [ModpackVersion]}` for a server with a catalog pack · `404`
(no catalog pack) · errors as above.

### `POST /servers/{id}/modpack/version` — auth + CSRF
Body `{"version_id"}`: another version of the server's pack. The server must be stopped; a full
backup is made first (as for `POST /version`), then the container is replaced with one for the
new version (same port, limits and files). The new version is installed on the next start; the
world is kept. A newer pack may need a newer Minecraft version (the world is upgraded by the
game); an older one may not load the world: the backup lets the user go back. `200 Server` ·
`404` (no catalog pack, or a version of another project) · `409
server_running|server_busy|curseforge_not_configured` · `422` (same version, invalid ID,
`modpack_unsupported`) · `500 backup_failed` · `503`. Audit `modpack.update` (target
`<server name>: <pack> <old version> → <new version>`).

## Settings

### `GET /settings/address` — auth
`200 {"host": "minecraft.example.com"|""}`: the host players use to reach the game servers;
the UI shows each server as `host:port`. `""` = none saved (the UI falls back to the host the
panel is browsed on).

### `PUT /settings/address` — auth + CSRF
Body `{"host"}`: a DNS name or IP address, without scheme or port (≤ 253); trimmed and
lowercased; `""` clears it. `200` as `GET` · `422 validation_failed`. Audit
`settings.public_address` (target = new host).

### `GET /settings/curseforge` — auth
`200 {"configured": bool, "hint": "last 4 characters"|""}`. The key itself is never returned.

### `PUT /settings/curseforge` — auth + CSRF
Body `{"api_key"}` (printable ASCII, no spaces, ≤ 128). The panel checks it with CurseForge
before saving it. `200` as `GET` · `400 curseforge_key_invalid` · `422 validation_failed` ·
`503 curseforge_unavailable`. Audit `settings.curseforge_key` (target `set`).

### `DELETE /settings/curseforge` — auth + CSRF
Forgets the key. `204`. Audit `settings.curseforge_key` (target `removed`). Containers created
before keep the key in their environment until they are recreated (a pack update).

## Integration

### `GET /integration/summary` — integration token
Read-only summary for local tools (the homelab dashboard). Authenticated only by
`Authorization: Bearer <INTEGRATION_TOKEN>` (see `CONFIGURATION.md`); a session cookie does not
open it and the token opens nothing else. When `INTEGRATION_TOKEN` is not set the endpoint
answers `404 not_found`. Not audited (read-only, polled).
Servers are listed like `GET /servers`, with fewer fields (`paused` included). `players` is `null` unless the server
is `running` and the game answered within 2 s (a `paused` server reports 0 players without being
pinged); `container` is `null` when metrics are
unavailable or the container is missing. `metrics_available` is `false` when Docker cannot be
reached; the summary is still `200`.
```json
{
  "collected_at": "2026-12-08T12:00:00.123Z",
  "metrics_available": true,
  "servers": [
    {
      "id": "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "name": "Survival", "loader": "fabric", "version": "1.21.1",
      "loader_version": "0.16.9", "status": "running", "port": 25601, "memory_mb": 4096, "cpu_cores": 2,
      "crash": null, "modpack": null, "paused": false,
      "players": { "online": 2, "max": 20 },
      "container": { "state": "running", "cpu_percent": 12.5, "memory": { "used_bytes": 0, "limit_bytes": 0 } }
    }
  ]
}
```
`401 unauthenticated` (missing or wrong token) · `404` (disabled).

## WebSocket

### `GET /ws` — auth
Live console and server status. Protocol, messages, limits and close codes:
[`WEBSOCKET.md`](WEBSOCKET.md). Handshake errors: `400 bad_handshake` ·
`401 unauthenticated` · `403 origin_not_allowed` · `429 too_many_connections` ·
`503 shutting_down`.
