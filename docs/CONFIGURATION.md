# Configuration

The panel reads environment variables only. Under systemd they come from
`/etc/craftkeeper/config.env` (template: `deployments/config.env.example`).
Invalid values stop startup with an explanatory error.

| Variable | Default | Description |
|---|---|---|
| `LISTEN` | `127.0.0.1:8090` | Comma-separated `host:port` list. Each host must be an explicit IP (an empty host such as `:8090`, which would bind every interface, is rejected). All addresses are bound before serving; if any fails, the process exits. |
| `DATA_DIR` | `/var/lib/craftkeeper` | Absolute path. Holds `database.sqlite` (plus WAL files). Must be writable; checked at startup. Disk metrics report this filesystem. |
| `DOCKER_SOCKET` | `/var/run/docker.sock` | Absolute path to the Docker Engine socket. Unreachable Docker is a warning, not a fatal error. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. `debug` logs every HTTP request. |
| `SECURE_COOKIE` | `false` | `true` or `false`. When `true` the session cookie is always `Secure`; set it when HTTPS is terminated by a proxy on loopback (`tailscale serve`, see `INSTALL.md`). Without it, only requests that reach the panel over TLS get a `Secure` cookie. Forwarding headers are never trusted. |
| `INTEGRATION_TOKEN` | *(empty)* | Bearer token of the read-only `GET /api/v1/integration/summary` (`API.md`), for local tools such as the homelab dashboard. At least 32 characters (`openssl rand -hex 32`). Empty disables the endpoint. Keep it only in the root-owned `EnvironmentFile`. |
| `DISCORD_STATUS_WEBHOOK` | *(empty)* | Discord webhook URL (`https://discord.com/api/webhooks/<id>/<token>`; `discordapp.com`, `ptb.` and `canary.` also accepted) of a channel where the panel keeps one status message up to date: every server, online/starting/offline/asleep (auto-pause), players online, and the address to join (built from the public address in Settings; without it, no address is shown). Edited every minute; posted again only if it is deleted. Servers being created are left out. Empty disables it. The URL holds the webhook's token: keep it only in the root-owned `EnvironmentFile`. See "Discord status board" below. |
| `GAME_PORTS` | `25601-25700` | Inclusive range (`first-last`, or one port) of host TCP ports given to game servers, within 1024–65535. Must not include a panel port. A new server gets the first port of the range that no server uses and that can be bound right now, unless one is requested. |

## Discord status board

1. In Discord: the channel's *Edit Channel → Integrations → Webhooks → New Webhook*; name it,
   then *Copy Webhook URL*. Let `@everyone` read but not send messages in the channel.
2. In the panel: Settings → *Public address* (e.g. `minecraft.example.com`), so the message
   shows `host:port` for each server.
3. Add `DISCORD_STATUS_WEBHOOK=<url>` to `/etc/craftkeeper/config.env` and restart the panel.
   The message appears within a minute; the log says `discord status board enabled`, and warns
   once if Discord refuses the updates.

To move the board to another channel, change the URL and delete the old message. The message
ID is kept in the `settings` table (`status_board_message_id`).

## Recommended production values (mesquita-server)

HTTPS through `tailscale serve` (the panel listens on loopback only, so there is no plain-HTTP
path around TLS):

```env
LISTEN=127.0.0.1:8090
SECURE_COOKIE=true
```

Without HTTPS (plain HTTP over Tailscale, which WireGuard already encrypts; the cookie is not
`Secure`): `LISTEN=127.0.0.1:8090,100.126.54.17:8090`.

Port 8080 is already used on this host. Do not use `0.0.0.0`.

## Fixed values (not configurable)

| Setting | Value |
|---|---|
| Game server data | `<DATA_DIR>/servers/<server id>`, mounted as `/data` in the container (`/pumpkin` for Pumpkin); deleted servers kept (when files are not deleted) in `servers/.deleted/<id>-<unix time>` |
| Backups | `<DATA_DIR>/backups/<server id>/<backup id>.zip`, same disk as the servers (download them to keep copies elsewhere); a restore moves the replaced files to `servers/.deleted/<id>-<unix time>-pre-restore` |
| Backup disk reserve | 2 GiB of free space is always left; one archive written at a time; a running game must confirm `save-all flush` within 60 s |
| Backup schedule | every 0 (off)–720 hours per server, keeping 0 (all)–100 scheduled backups; checked every minute |
| Game port bind address | `0.0.0.0` (all interfaces). Internet exposure still depends on the router's port forwarding. |
| Game server images | `itzg/minecraft-server` release 2026.11.0, one per Java version, each pinned by digest and pulled the first time a server needs it: `-java8` (Minecraft ≤ 1.16.5), `-java17` (1.17–1.20.4), `-java21` (1.20.5–1.21.x), Java 25 (26.x and `LATEST`). Pumpkin: `ghcr.io/pumpkin-mc/pumpkin` 0.3.0 (Minecraft 26.4) |
| Server types | Vanilla, Fabric, Forge, NeoForge, Pumpkin (experimental). Modded and Pumpkin servers pin the exact Minecraft release and build at creation (the game image never upgrades the loader by itself) |
| Version sources | HTTPS, read by the panel to list versions and cached for 1 hour: `piston-meta.mojang.com` (vanilla list only), `meta.fabricmc.net`, `maven.minecraftforge.net` + `files.minecraftforge.net`, `maven.neoforged.net`. 15 s timeout, 8 MiB per response. The game image downloads the server and loader from the same official hosts on first start, so the host needs outbound HTTPS to them |
| Game container policy | runs as the panel's uid:gid (never root: `1000:1000` when the panel itself runs as root), which owns the server's data directory; no capabilities; `no-new-privileges` (servers with auto-pause: `NET_RAW` and no `no-new-privileges`, D77); no swap; 2048 PIDs; logs `json-file` 3 × 10 MB; restart `unless-stopped`; graceful stop timeout 60 s; default bridge network |
| Crash loop | 3 automatic restarts (restart policy) within 10 minutes: the panel stops the server and marks it `crashed` until the next start |
| Server memory limit | 512–16384 MB (JVM heap = 75 % of it) |
| Server CPU limit | 0.5 core up to the number of host CPUs |
| Session absolute lifetime | 7 days |
| Session idle timeout | 24 hours |
| Login rate limit | 5 failures per username / 20 per IP, per 15-minute window |
| Password length | 12–256 |
| Argon2id | m=19 MiB, t=2, p=1; at most 2 concurrent hashes |
| JSON request body limit | 64 KiB |
| Metrics cache | 2 seconds |
