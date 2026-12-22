---
name: craftkeeper-feature
description: Use when adding or changing Craftkeeper behavior that touches a REST route, WebSocket message, migration, audit action, domain error, config variable, container policy or UI tab, and before declaring such a change done or committing it.
---

# Craftkeeper feature slice

A feature here crosses many files, and several registration points are not caught by the
compiler. Find the rows that apply before editing; go through them again before saying "done".

## Before editing

1. List the decisions: `grep -noE '\*\*D[0-9]+ · [^*]*' MEMORY.md`. Open the ones in the area.
   A change that contradicts one needs the user's agreement and a new decision.
2. Find the closest existing feature and copy its shape. The daily restart (D78) is a complete
   vertical slice: `git show 53447cb` (code) and `git show 8a4d6b5` (docs).

## What each change drags along

| You add or change | Also update |
|---|---|
| Migration | New `migrations/NNNN_*.sql` (never edit an old one); row count and table list in `internal/infrastructure/sqlite/store_test.go`; a test over an older database when existing rows are affected |
| REST route | Route in `presentation/http/api.go` with `requireAuth`; contract test (401, CSRF, 422, success); `docs/API.md` |
| Domain error | Mapping in `presentation/http/respond.go`; error table in `docs/API.md` |
| Audit action | Constant **and** `AuditActions` in `domain/audit.go`; label in `web/assets/js/activity.js`; action list in `docs/API.md`; set `ServerID` when it is about one server |
| WebSocket message | Hub test; `docs/WEBSOCKET.md` |
| Config variable | `internal/config` + test; `docs/CONFIGURATION.md`; `deployments/config.env.example` |
| New service or adapter | `cmd/panel/main.go`; `newServer` in `presentation/http/api_test.go`; component table in `docs/ARCHITECTURE.md` |
| Background goroutine | Start and shutdown order in `main.go`; "Lifecycles" in `docs/ARCHITECTURE.md` |
| Container env or policy | `docker/runtime_test.go`; `docs/SECURITY.md`. Existing containers keep the old settings until recreated: say so |
| Operation that replaces or deletes server data | Goes through `backups.Protect` (D61); respects `409 server_busy` |
| Anything that contacts or stops the game | Handles an auto-paused server (`View.Paused`, `servers.Wake`, D77) |
| Outbound HTTP | Fixed HTTPS host, timeout, response size limit, values validated in `domain`; `docs/SECURITY.md` |
| Tailwind classes | `make css`, and keep the regenerated `web/assets/css/app.css` |

## Prove it

```bash
make check LOG=.cache/claude-check.log
find web/assets/js -name '*.js' -print0 | xargs -0 -n1 node --check   # if JS changed
```

`make check` does not look at JavaScript. If the UI changed, use the `verify-ui` skill. New concurrency also deserves `go test -race` on its
package (needs `CGO_ENABLED=1`, which the Makefile turns off).

## Record it in MEMORY.md

- **Decision**, under "Decisões", next free number:
  `**Dnn · título** (origem, data) — motivo — consequência`.
- **State**, a section at the end with four separate bullets: **Implementado**, **Testes
  escritos**, **Testado** (command that ran, and its result), **Não verificado ao vivo** (exact
  steps for the user). Only the user's confirmation or evidence from the running service moves
  something to "Verificado de verdade".
- Update "Última atualização".
