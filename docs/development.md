# Development

Everything you need to build, test and release Seshat. The repository
conventions — layering, file naming, frontend rules — live in
[`AGENTS.md`](../AGENTS.md); this page is the command reference and the two
things that surprise newcomers: the embedded frontend and the required build
version.

## Prerequisites

| Tool | Version | Used for |
| --- | --- | --- |
| Go | 1.27.4 | Backend |
| Node | 24 or newer | Frontend |
| pnpm | 11.0.1 | Frontend dependencies (`packageManager` in `web/package.json`) |
| buf | current | Regenerating protobuf outputs |

SQLite is embedded; MySQL and PostgreSQL are only needed if you test those
drivers. Testcontainers spins up databases for the store suite.

## Run the app

Two processes: the Go API and Vite.

```bash
# Terminal 1 — API on :8081, data in ./.devdata
go run -buildvcs=true ./cmd/memos --port 8081 --data ./.devdata

# Terminal 2 — Vite on :3001, proxying /api to :8081
cd web
pnpm install
pnpm dev
```

Open http://localhost:3001. `-buildvcs=true` lets the binary derive its CalVer
version from Git; a plain `go run` would report `unknown`.

Set `DEV_PROXY_SERVER` if the API is not on `http://localhost:8081`.

## The embedded frontend

`server/frontend/dist/` is baked into the binary with `go:embed`. The repository
tracks a placeholder `index.html` there so the backend compiles without Node.
Only a **release** build replaces it with the real SPA:

```bash
cd web
pnpm build     # writes web/dist — for previewing the bundle
pnpm release   # writes ../server/frontend/dist — what the Go build embeds
```

If you `go build` before `pnpm release`, the binary serves the placeholder page.
That is the usual cause of "No embeddable frontend found."

After building, restore the tracked placeholder before committing:

```bash
git checkout -- server/frontend/dist/index.html
```

Generated assets under `server/frontend/dist/` are ignored; the placeholder is
the only tracked file.

## Build a binary

```bash
cd web && pnpm install && pnpm release && cd ..
go build -o seshat ./cmd/memos
./seshat --port 8081 --data ~/.seshat
```

`go build` embeds VCS metadata by itself. When the build has no `.git` (a
tarball, a CI checkout without history), inject the version instead:

```bash
go build -ldflags "-X github.com/usememos/memos/internal/version.Version=26.12.0 \
  -X github.com/usememos/memos/internal/version.Commit=$(git rev-parse HEAD)" \
  -o seshat ./cmd/memos
```

## Build the Docker image

The image build **does not** build the frontend: `.dockerignore` excludes
`web/`, and the Dockerfile expects `server/frontend/dist` to be ready. `VERSION`
is required:

```bash
cd web && pnpm install && pnpm release && cd ..

docker build -t seshat \
  -f scripts/Dockerfile \
  --build-arg VERSION="$(bash scripts/release_version.sh development-version)" \
  --build-arg COMMIT="$(git rev-parse HEAD)" .

docker run -d --name seshat -p 5230:5230 -v ~/.memos:/var/opt/memos seshat
```

`scripts/release_version.sh development-version` prints `YY.MM.D-dev.<sha7>`
from the HEAD commit date. A release build passes the tag instead.

## Test

```bash
go test ./...                         # Everything, including store drivers
go test -v -race ./server/...         # HTTP surface with the race detector
go test -v -race ./core/...           # Business rules
go test -v -run TestFoo ./core/memory # One package, one test
```

```bash
cd web
pnpm lint        # tsc --noEmit + Biome
pnpm test        # Vitest
```

The store suite uses Testcontainers for MySQL and PostgreSQL. MariaDB shares the
MySQL driver; run it with:

```bash
DRIVER=mysql MYSQL_VARIANT=mariadb go test -v ./store/test/...
```

Other checks CI runs:

```bash
go mod tidy -go=1.27.4     # must produce no diff
go fix -diff ./...         # modernization check
golangci-lint run          # depguard layering, goimports, style
```

## Protobuf

The API is defined once in `proto/`, and both the Go and TypeScript clients are
generated from it.

```bash
cd proto
buf lint
buf format -w
buf generate
```

Never hand-edit `proto/gen/` or `web/src/types/proto/`. Change the `.proto`
source, regenerate, and commit both outputs. A breaking API change must be
recorded in `proto/api/CHANGELOG.md`.

## Database changes

Schema changes need three migrations — SQLite, MySQL and PostgreSQL — plus the
matching `LATEST.sql` for each driver. Fresh-install SQL and incremental
migrations must stay equivalent. The memory subsystem is separate: its migrations
are embedded in `core/memory/migrations/` and only touch `memory.db`.

## Repository layout

| Path | Holds |
| --- | --- |
| `cmd/memos/` | CLI, flags, startup |
| `server/` | HTTP bootstrap and transports; `server/api/` handlers, `server/mcp/` MCP |
| `core/` | Business rules, including `core/memory/` |
| `store/` | Store facade and per-driver implementations |
| `markdown/`, `filter/`, `provider/` | Markdown engine, CEL filters, configured backends |
| `proto/` | API and storage protos; generated outputs |
| `web/` | React SPA |
| `docs/` | Guides and design records |

Imports point downward only: `cmd` → `server` → `core` → `store` →
{`provider`, `markdown`, `filter`} → `internal`. `depguard` enforces it.

## Release

Releases use calendar versioning: `YY.MM.N`, with `YY.MM.N-rc.K` for release
candidates and no `v` prefix. Pushing a tag starts
`.github/workflows/release.yml`, which builds the frontend once, embeds it in the
image, and publishes the image and binaries.

```bash
bash scripts/release_version.sh development-version   # current dev version
bash scripts/release_version.sh version 26.12.0       # parse a tag
git tag 26.12.0 && git push origin 26.12.0
```

The release workflow validates the tag, runs the upgrade smoke test against the
previous image, and publishes `amrelhusseiny/seshat` plus a `stable` tag for
stable releases. When no earlier supported tag exists, the smoke test uses the
v0.31.0 baseline image so the first release still exercises an upgrade. The test
now checks memo content, attachment bytes, saved settings, memory, the memory
credential key and a stored provider credential, not just that the process
starts.

## Working on memory

- The architecture overview is `core/memory/doc.go`; the phase history and
  deviations are in the
  [implementation tracker](design/memory-implementation-tracker.md).
- `memory.db` is independent of the Memos schema. It is opened and migrated at
  startup; a failure stops startup with a clear error rather than leaving memory
  half-enabled.
- Provider work goes through the gateway in `core/memory/provider`; never call a
  vendor API from a handler.
- Jobs are durable and re-check the source version before dispatch. A change
  that skips that check will send stale text to a provider.
- Audit writes are append-only, enforced by database triggers. Do not add an
  update or delete path.
- Sanitization happens before storage and before any provider call. A new
  detector needs a test with a real-looking value and a false-positive check.

Run the focused suites while working:

```bash
go test -v -race ./core/memory/... ./server/api/...
go test -v -race ./server/mcp/...
```
