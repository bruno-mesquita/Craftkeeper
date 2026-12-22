# CLAUDE.md — Craftkeeper

Painel self-hosted e leve para gerenciar game servers (Minecraft primeiro) em containers Docker.
Backend Go, frontend HTML + Vanilla JS (ES modules, Web Components) + Tailwind CSS v4, tudo
embutido num único binário Linux amd64. Alternativa ao Crafty Controller / Pterodactyl.

- **Fonte de verdade:** [`docs/SPEC.md`](docs/SPEC.md) (spec v1.3). Não duplicar aqui.
- **Decisões e estado:** [`MEMORY.md`](MEMORY.md). É grande (~80 KB): não ler inteiro. Ler "Host
  de produção" e "Pendências"; listar as decisões com `grep -noE '\*\*D[0-9]+ · [^*]*' MEMORY.md`
  e abrir só as da área em que vai mexer. Atualizar ao tomar decisão arquitetural, descobrir fato
  do host ou concluir/avançar uma fase.

Conversa com o usuário em **português**. Código, identificadores, comentários e docs técnicas
(`docs/*.md`) em **inglês**.

---

## ⚠️ Esta máquina É a produção (`mesquita-server`)

O repositório vive no próprio servidor que roda Crafty e os servidores Minecraft reais.

**Proibido sem autorização explícita do usuário (na conversa atual):**

- Parar, reiniciar, recriar ou modificar o container do Crafty ou qualquer container Minecraft.
- Ler/alterar/mover/apagar dados em `/home/bruno-mesquita/docker/`.
- `docker network *`, `docker system prune`, `docker volume rm`, `docker rm`/`stop`/`kill`
  em qualquer container não criado pelo painel.
- Instalar pacotes (apt, snap, Go, Node), editar `/etc`, units systemd, firewall, Tailscale,
  grupos de usuário (inclusive adicionar alguém ao grupo `docker`).
- Bind em portas já usadas (ver MEMORY.md) ou em `0.0.0.0` por padrão.

**Permitido:** container efêmero de build/test (`docker run --rm golang:<tag>`), e
containers de teste criados por você na sessão.
Testes de integração Docker usam label `craftkeeper.managed=true` **e** nome com prefixo
`craftkeeper-test-`, e limpam só o que criaram.

**Atenção:** o usuário `bruno-mesquita` está no grupo `docker` (verificado em 2026-12-22), então
nenhum `sudo` barra um comando errado: `docker stop`/`rm` daqui derruba servidor com gente
jogando. A lista acima vale também para os containers `craftkeeper-*` de produção, apesar da label
`craftkeeper.managed=true`: só os `craftkeeper-test-*` são descartáveis. Leitura (`docker ps`,
`logs`, `stats`, `inspect` com `--format`) é livre; não imprimir o env dos containers (pode conter
a key do CurseForge).

---

## Comandos

Go **não** está instalado no host. Tudo roda em container pinado via `Makefile`:

| Alvo | O que faz |
|---|---|
| `make check LOG=.cache/claude-check.log` | gofmt + vet + test + build num só passo (use este) |
| `make build` | `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/craftkeeper ./cmd/panel` dentro de `golang:<tag exata>` |
| `make test` | `go test ./...` (com `-race` exige CGO; rodar race em alvo separado se necessário) |
| `make vet` / `make fmt` | `go vet ./...` / `gofmt -l -w .` |
| `make css` | Tailwind v4 **standalone CLI** (binário pinado + SHA-256 em `tools/`, gitignored) gera `web/assets/css/app.css`, que é **commitado** |
| `make run` | Não usar aqui: porta 8090 e containers são da produção. Instância de dev abaixo |

Rode os alvos Go direto, sem `sudo`. O `LOG=` é necessário porque `.cache/last-run.log` fica com
dono root depois de um `sudo make …` do usuário, e aí o alvo falha no `tee`. Se o usuário disser
que rodou o check, a saída está em `.cache/last-run.log`; a do deploy, em `.cache/deploy.log`.
`make check` não olha JavaScript: usar `node --check` nos arquivos alterados e a skill `verify-ui`.

Para testar a UI, usar a skill `verify-ui`. Instância isolada manual (sem Docker: com o socket real, os servidores de produção
apareceriam como órfãos removíveis, D47):
`DATA_DIR=$(mktemp -d) LISTEN=127.0.0.1:8099 DOCKER_SOCKET=/nonexistent ./bin/craftkeeper`

`sudo` não funciona dentro do Claude Code (sem TTY). O deploy (`sudo make deploy`) é sempre do
usuário, num terminal próprio. O container de build roda como o usuário do host e guarda caches em
`.cache/` (gitignored). Versões exatas de Go e Tailwind ficam no topo do Makefile.

---

## Stack (fixa — não trocar sem registrar decisão no MEMORY.md)

- HTTP: `net/http` + `http.ServeMux` com padrões Go 1.22+ (`POST /api/v1/servers/{id}/start`). Sem router externo.
- SQLite: `modernc.org/sqlite` (pure Go, CGO desligado). WAL + `busy_timeout`. Migrations SQL versionadas e embutidas.
- Senhas: `golang.org/x/crypto/argon2` (Argon2id).
- WebSocket: `github.com/gorilla/websocket`, **somente** atrás do adapter em `internal/infrastructure/websocket`. Nunca implementar framing/handshake.
- Docker: Engine API via `net/http` sobre unix socket. **Sem** SDK oficial do Docker.
- Logs: `log/slog`.
- Frontend: HTML, ES modules, Web Components, Fetch, WebSocket nativos, SVG inline, Tailwind v4 (`@theme` para tokens).
- **Proibido:** React, Vue, Angular, Svelte, shadcn/ui, Bootstrap, jQuery, Node/npm em runtime, Vite, Webpack, PostCSS, CDN público. Tudo servido via `embed`, funcionando offline.

Antes de adicionar qualquer dependência Go nova: justificar (stdlib não resolve?), preferir pure-Go, registrar no MEMORY.md.

---

## Arquitetura

Clean Architecture por **camada** (não por feature — ver MEMORY.md D8):

```
cmd/panel/main.go                # único composition root: lê config, monta adapters, injeta
internal/domain/                 # entidades, value objects, regras, erros. Zero imports de infra.
internal/application/<feature>/  # casos de uso; define as interfaces (ports) que consome
internal/infrastructure/         # docker, sqlite, filesystem, metrics, websocket — implementa ports
internal/presentation/http/      # handlers, rotas, middlewares, validação, JSON
internal/presentation/websocket/ # transporte WS, mensagens versionadas
migrations/                      # NNNN_descricao.sql, embutidas
web/                             # frontend embutido
deployments/systemd/
docs/
```

Regra de dependência: `domain` ← `application` ← `infrastructure` / `presentation`.
`presentation` nunca chama `infrastructure` diretamente; passa por `application`.

### SOLID sem cerimônia

- Interfaces pequenas, **definidas no pacote que as consome**.
- Não criar interface para algo com uma implementação e sem necessidade real de substituição ou teste.
- DI por construtor (`NewX(deps...)`). Sem estado global mutável, sem `init()` com efeitos, sem singletons.
- Nada de factories/registries/generics "para o futuro". Abstração nasce quando o segundo caso aparece (exceção: os ports exigidos pela spec — ContainerRuntime, repositórios, adapter WS).

---

## Contratos estáveis (migração futura para Rust)

São contratos públicos; mudar exige atualizar a doc correspondente **e** os testes de contrato:

- REST JSON em `/api/v1/...` → `docs/API.md`. Erro padrão: `{"error":{"code":"snake_case","message":"..."}}`.
- Mensagens WebSocket `{"version":1,"type":"...","channel":"...","payload":{...}}` → `docs/WEBSOCKET.md`.
- Schema SQLite → migrations são append-only; nunca editar migration já aplicada.
- Nunca vazar tipos/formatos específicos de Go (ex.: `time.Duration` cru, nomes de erro Go) nos contratos. Datas em RFC 3339 UTC; IDs como string.

---

## Checklist de segurança (todo handler / feature)

- Autenticação + autorização; CSRF (header de token) em todo método mutante.
- Validar input e limitar tamanho de body (`http.MaxBytesReader`), uploads e mensagens WS.
- Filesystem: usar `os.Root` (Go 1.24+) para confinar ao diretório do servidor; bloquear traversal e symlink escape; testar.
- Docker: allowlist de operações; só agir em containers com `craftkeeper.managed=true` **e** `craftkeeper.server_id` conhecido no banco. Nunca repassar comando shell arbitrário ao host.
- Login com rate limit; sem senha padrão; endpoint de setup inacessível depois de concluído.
- Cookies `HttpOnly`, `SameSite=Strict`, `Secure` quando servido sob TLS.
- Auditar ações administrativas (audit_log).
- Headers de segurança (CSP sem `unsafe-inline` para script, `X-Content-Type-Options`, `Referrer-Policy`, `frame-ancestors 'none'`).

## Eficiência

Goroutines com dono e ciclo de vida claros (cancelamento por `context`); canais e filas
**bounded**; streaming para arquivos/backups/logs (nunca carregar diretório inteiro em RAM);
write deadlines no WS; métricas com cache curto; shutdown gracioso. Medir consumo real em vez
de prometer números.

---

## Fluxo de trabalho

1. Uma fase por vez (spec §17). Fase atual e próximos passos: MEMORY.md.
2. Antes de editar: ler o código envolvido e as decisões da área; reusar o que existe.
3. Toda feature vem com testes (unit + contrato HTTP/WS quando tocar API). `make check` deve passar antes de declarar pronto.
4. Ao terminar: atualizar MEMORY.md (implementado / testado / não verificado ao vivo) e a doc em `docs/` afetada.
5. Commits/pushes só quando o usuário pedir, direto na `main`: `feat:`/`fix:` com o código, depois `docs:` com docs e MEMORY.md.

### Skills e agente do projeto (`.claude/`)

- `craftkeeper-feature` — tudo o que cada tipo de mudança arrasta junto (rota, migration, audit, config, UI). Usar em toda feature.
- `diagnose-game-server` — investigar em produção, só leitura, servidor que caiu, reiniciou, travou ou não conecta.
- `verify-ui` — abrir o painel num navegador headless, isolado da produção, e conferir telas e erros. Usar em toda mudança em `web/`.
- Agente `craftkeeper-reviewer` — revisão só leitura do diff contra as regras deste arquivo. Oferecer antes do commit de mudança que toque segurança, Docker, arquivos ou contratos.
