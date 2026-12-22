---
name: diagnose-game-server
description: Use when a Minecraft server managed by Craftkeeper restarts by itself, crashes, lags, runs out of memory, does not start, looks offline or cannot be reached by players, or when the panel service itself misbehaves in production.
---

# Diagnose a game server in production

People may be playing right now. Diagnosis is **read-only**: `docker ps`, `inspect`, `logs`,
`stats` and `journalctl`. No `exec`, `restart`, `stop`, `update` or `rm`; propose the fix and let
the user apply it in the panel or authorize it.

## Collect

These work without sudo. Host and logs are in UTC; the user is probably not.

```bash
docker ps -a --filter label=craftkeeper.managed=true \
  --format '{{.Names}}\t{{.Status}}\t{{.Label "craftkeeper.server_id"}}'
C=craftkeeper-<id in lowercase>
SINCE='2026-01-31 18:00'   # start of the incident

docker inspect "$C" --format 'status={{.State.Status}} exit={{.State.ExitCode}} oom={{.State.OOMKilled}} restarts={{.RestartCount}} started={{.State.StartedAt}} mem={{.HostConfig.Memory}}'
docker stats --no-stream "$C"
journalctl -k --since "$SINCE" --no-pager | grep "Memory cgroup out of memory"
journalctl -u docker --since "$SINCE" --no-pager | grep "restarting container"
journalctl -u craftkeeper --since "$SINCE" --no-pager | tail -50
docker logs -t --since "${SINCE/ /T}:00Z" "$C" 2>&1 \
  | grep -nE "Starting minecraft server|Done \(|Stopping (the )?server|Can't keep up|watchdog|Crash report|OutOfMemory"
```

Never print a container's full `inspect` or its `.Config.Env`: it may hold the CurseForge key.
Server files (`crash-reports/`, `logs/`) are in `/var/lib/craftkeeper/servers/<id>`, readable only
with sudo; ask the user to open them in the panel's Files tab.

## Read the evidence

| Evidence | Meaning |
|---|---|
| Kernel OOM line, exit 255, game log cut mid-line | Container limit exceeded. The kernel kills `java`, not PID 1, so `OOMKilled=false` proves nothing. Heap is 75% of the limit; the rest must fit metaspace, native buffers and threads. Raise memory in Resources |
| `OutOfMemoryError` in the game log | Java heap is full; a different problem from the one above |
| `exit=0` on a running container | Always 0 while running. The real code is `exitCode=` in the docker journal |
| `manualRestart=false` | Docker's restart policy acted: the process died by itself |
| "Stopping server" before the restart | Clean stop: someone, the daily restart (D78) or a deploy of the container |
| `server restarted on schedule` in the panel journal | Daily restart, expected |
| Status `crashed` in the panel | Crash guard stopped it: 3 restarts in 10 min (D54). Look for the first error, often a missing mod dependency |
| "Can't keep up" with minutes or hours behind, auto-pause on | The game waking from a pause, not lag (D77) |
| "Can't keep up" with a few seconds, repeated while people play | Real lag: compare CPU and memory in `docker stats` |
| Running and healthy, friends cannot join | Network: ask for the address used, then check the published port (25601–25700), router forwarding, DNS and `ufw`. Cloudflare Tunnel serves only the panel |

Match timestamps between sources before naming a cause. Say which line proves it; if none does,
say what is still a hypothesis and which command would settle it.

## Afterwards

If the cause was new, add a short incident section to `MEMORY.md` (symptom, cause, how to
recognise it) and a row to the table above.
