# Deploy

Seshat is one Go binary with the web interface embedded at build time. It needs
a writable data directory and, by default, no external database.

## Docker

The release images live at `ghcr.io/amrelhusseiny/seshat`. The repository's
[`scripts/compose.yaml`](../scripts/compose.yaml) is a one-service example:

```bash
docker run -d \
  --name seshat \
  -p 5230:5230 \
  -v ~/.memos:/var/opt/memos \
  ghcr.io/amrelhusseiny/seshat:stable
```

Open `http://localhost:5230` and create the first account. That account is the
administrator; later accounts are ordinary members until an administrator
changes their role.

To build an image from a checkout, build the frontend first. The Go binary
embeds `server/frontend/dist`, so building it before the SPA leaves the
placeholder page inside:

```bash
cd web && pnpm install && pnpm release && cd ..
docker build -t seshat \
  -f scripts/Dockerfile \
  --build-arg VERSION="$(bash scripts/release_version.sh development-version)" \
  --build-arg COMMIT="$(git rev-parse HEAD)" .
```

## From source

Requires Go 1.27 and Node 24 with pnpm 11:

```bash
cd web && pnpm install && pnpm release && cd ..
go build -o seshat ./cmd/memos
./seshat --port 8081 --data ~/.seshat
```

`go build` embeds version and commit metadata. `go run` needs
`-buildvcs=true` for the same metadata.

## Configuration

Flags map to `MEMOS_*` environment variables with dashes replaced by
underscores, so `--log-level` is `MEMOS_LOG_LEVEL`.

| Flag | Environment | Default | Meaning |
| --- | --- | --- | --- |
| `--port` | `MEMOS_PORT` | `8081` | HTTP port |
| `--data` | `MEMOS_DATA` | `/var/opt/memos` if writable, else the working directory | Data directory |
| `--driver` | `MEMOS_DRIVER` | `sqlite` | `sqlite`, `mysql` or `postgres` |
| `--dsn` | `MEMOS_DSN` | `<data>/memos_prod.db` | Database source name |
| `--instance-url` | `MEMOS_INSTANCE_URL` | empty | Canonical external URL, used in links, SSO callbacks and MCP origin checks |
| `--demo` | `MEMOS_DEMO` | `false` | Demo mode; uses `memos_demo.db` and a fixed secret |
| `--log-level` | `MEMOS_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `--rate-limit` | `MEMOS_RATE_LIMIT` | `true` | Request rate limiting |

Set `MEMOS_INSTANCE_URL` whenever the instance is behind a proxy or a public
hostname. SSO sign-in rejects a callback whose origin does not match it.

AI provider credentials are managed in **Memory → Settings** and encrypted at
rest. The environment variables `MEMORY_EMBEDDING_API_KEY`,
`MEMORY_EXTRACTION_API_KEY` and `MEMORY_DREAM_API_KEY` remain supported as a
fallback when no key is saved in the interface. The optional Hindsight engine is
selected with `MEMOS_MEMORY_ENGINE=hindsight` and its own `HINDSIGHT_*`
variables; see [Memory → External engine](memory.md#external-memory-engine-optional).

The full list, including email, storage and memory tuning, is in
[Declarative configuration](design/declarative-configuration.md).

## Data directory

| File | Contents | Recoverable |
| --- | --- | --- |
| `memos_prod.db` | Memos, users, tasks, events and settings | Back this up |
| `memory.db` | Projections, derived memories, dreams, audit trail | Rebuilt from sources, or restored from a bundle |
| `memory.db.key` | Encrypts provider keys saved in the interface | Re-enter the keys if lost |

Back up `memory.db.key` with the same care as the databases: without it, keys
saved in **Memory → Settings** must be entered again. It is not in the database,
so a copied or exported `memory.db` alone cannot disclose them.

Stop the server and copy the whole data directory for a consistent backup. If
the instance uses external object storage, back that up separately. While the
server runs, an administrator can use **Settings → Export memos** for a
consistent account archive that also carries the portable memory bundle.

## Reverse proxy

Terminate TLS at the proxy and forward to the port Seshat listens on. Keep the
original host and forwarding headers:

```caddy
notes.example.com {
  reverse_proxy 127.0.0.1:8081
}
```

```nginx
server {
  listen 443 ssl;
  server_name notes.example.com;

  location / {
    proxy_pass http://127.0.0.1:8081;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_http_version 1.1;
  }
}
```

Seshat trusts forwarded client addresses only from loopback and private
networks by default. Use `--trusted-proxies` (for example
`--trusted-proxies=10.0.0.0/8`) when the proxy reaches the app from another
address; otherwise rate limits see the proxy as every client.

## Upgrades

Stop the server, back up the data directory, replace the binary or image, and
start it again. The Memos schema and the memory schema migrate on startup. A
failed memory migration stops startup with a clear error instead of serving a
half-initialized memory layer; restoring the backup is safe.

Coming from a release before v0.31.0, run the upstream v0.31.0 release once
first; see [the migration notes](../store/migration/README.md).

## Demo mode

`--demo` seeds a small notebook, uses `memos_demo.db` and accepts the built-in
demo account. It also uses a fixed JWT secret, so never expose demo mode on a
network you do not control. The public demo banner links to this page.
