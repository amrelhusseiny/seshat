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

`stable` is a moving tag. For a deployment that must upgrade deliberately,
replace it with an explicit release such as `ghcr.io/amrelhusseiny/seshat:26.12.0`
and change that value when you are ready to upgrade.

Open `http://localhost:5230` and create the owner account. That account is the
only one: Seshat is a single-user notebook, so there is no member list or
registration flow after setup.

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
| `--memo-content-compression` | `MEMOS_MEMO_CONTENT_COMPRESSION` | `true` | Store SQLite memo content compressed at rest; reads, search and exports see plain text |
| `--backup-before-migrate` | `MEMOS_BACKUP_BEFORE_MIGRATE` | `true` | Snapshot SQLite databases before a schema migration |
| `--backup-dir` | `MEMOS_BACKUP_DIR` | `<data>/backups` | Where pre-migration and manual snapshots are written |
| `--backup-retention` | `MEMOS_BACKUP_RETENTION` | `3` | Number of automatic snapshots to keep |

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
| `memos_prod.db` | Memos, the owner account, tasks, events and settings | Back this up |
| `memory.db` | Projections, derived memories, dreams, audit trail | Rebuilt from sources, or restored from a bundle |
| `memory.db.key` | Encrypts provider keys saved in the interface | Re-enter the keys if lost |
| `assets/` | Locally stored attachment files | Back this up when `STORAGE` uses local storage |

Instances created before the storage default changed store attachment bytes in
`memos_prod.db`; new installations use local storage under `assets/`. Either
way, copy the whole data directory. If the instance uses external object
storage, back that up separately. If `--dsn` points outside `--data`, that
database file is not part of the directory copy.

`backups/` holds automatic and manual snapshots. It is intentionally excluded
from the instance's local-storage size, but it is part of the data volume: keep
it on persistent storage and include it in off-host backups.

Back up `memory.db.key` with the same care as the databases: without it, keys
saved in **Memory → Settings** must be entered again. It is not in the database,
so a copied or exported `memory.db` alone cannot disclose them.

Stop the server and copy the whole data directory for a consistent backup. For a
running SQLite instance, `memos db backup --data <dir>` writes a consistent
snapshot of both databases, the key and local attachments to
`<data>/backups/manual-<timestamp>`. Restore it with the server stopped:

```sh
memos db restore --data <dir> --from <data>/backups/manual-<timestamp>
```

The server holds an exclusive lock on `<data>/.memos.lock` while it runs; the
restore command refuses while that lock is held. Existing files are moved to
`backups/pre-restore-<timestamp>` rather than deleted. Add `--skip-assets` to a
backup when attachment bytes are in S3 or another external store. While the server runs, the owner can use
**Settings → Export memos** for a consistent account archive that also carries
the portable memory bundle.

## Storage and export size

On SQLite, memo bodies are compressed at rest by default. The stored row is a
small self-describing zstd envelope, the same way a file format keeps a magic
header; the API, search, CEL/filter expressions, exports and imports always see
the original Markdown. Compression is skipped for short bodies and for content
that would not shrink by at least 16 bytes, so small notes stay plain `TEXT`.
MySQL and PostgreSQL keep plain text.

The setting only changes new writes. Rows created before it was enabled remain
plain text until you compact:

```sh
# Stop the server first: VACUUM needs exclusive access.
memos db compact --data /var/opt/memos
```

`db compact` rewrites content that is still plain, checkpoints the write-ahead
log, refreshes the query planner and vacuums the file. It prints how many memos
it scanned and rewrote and the database size before and after. Updates are
compare-and-swap, so a concurrent edit is never overwritten.

Turn compression off with `--memo-content-compression=false`. Existing
compressed rows still read correctly; leave them in place or expand them:

```sh
memos db compact --data /var/opt/memos --decompress
```

Expand before moving the data directory to an **upstream Memos** build or an
older Seshat release, because those binaries read the row as literal text.
Exports are unaffected: they are always plain Markdown and import into either
project. `--vacuum=false` skips the checkpoint and vacuum if you only want to
rewrite content.

Export size is usually dominated by attachments, not notes. Two query options
on `GET /file/users/{username}/export` keep the archive small while remaining a
valid Memos export:

| Option | Effect |
| --- | --- |
| `attachments=0` | Write memos, tasks, events and the memory bundle without attachment bytes. Records keep their metadata, so the archive still imports. |
| `vectors=1` | Add memory chunks and vectors. They are rebuildable and only useful when the destination uses the same embedding provider; off by default. |
| `ids=<uid>,<uid>` | Export only those memos. UIDs that are not the owner's are ignored; an empty `ids` is a `400`. |
| `filter=<expression>` | Export only the owner's memos matching a memo-list filter, for example `"work" in tags`. |
| `ids` and `filter` | Combine as an intersection. A selected archive keeps the normal `memos/` and `attachments/` layout and imports into upstream Memos, but carries no memory bundle. |

A selected archive is the small export for "just these notes": only the chosen
memo records and their attachments are written, and `scope.kind` in the manifest
is `SELECTION` with the filter that produced it. Older readers ignore that
member and import the memos normally.

The ZIP writer uses deflate's best level. In a synthetic 300-memo test the
database fell from 864 KiB (plain rows) to 356 KiB after `db compact`, and an
account archive with one 5 MB attachment fell from 5.25 MB to 250 KB with
`attachments=0`. Real notes compress less than repeated synthetic text, and
already-compressed media does not compress at all.

## Search index

On SQLite, `content.contains(...)` filters and memo search use an FTS5 trigram
index (`memo_fts`) instead of scanning every row. The index stores Unicode-folded
text, and triggers keep it in step with inserts, content updates and deletes, so
there is no separate reindex step after an edit.

The index table and triggers are created by the `26.12` migration. A database
that predates it, or one restored from an older backup, has its rows indexed on
the next startup; the server logs `memo search index built` with the row count
and elapsed time. A crash during the build leaves the old marker in place, so
the next startup rebuilds it. The index lives in `memos_prod.db` and is included
in a normal backup.

Terms shorter than three characters and terms containing a NUL keep the
fold-and-scan path, because a trigram index cannot answer them. MySQL and
PostgreSQL also keep the scan path; the result set is the same on every driver.
See [Filter expressions](usage/filter-expressions.md#text) for the query
semantics.

No setting enables or disables the index. On a large archive, plan the first
startup after the upgrade as a maintenance task: the build holds the startup
while it scans the memo table, and the log line confirms when it is done.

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

Stop the server, run `memos db backup --data <dir>`, copy the data directory,
replace the binary or image, and start it again. The Memos schema and the memory
schema migrate on startup. SQLite databases are snapshotted automatically
before a schema change under `<data>/backups`; keep that directory with the data
it protects. If the snapshot cannot be written, startup stops rather than
migrating without a rollback copy. A failed memory migration stops startup with
a clear error instead of serving a half-initialized memory layer; restoring the
backup is safe.

On MySQL or PostgreSQL, automatic snapshots are not available. Run `mysqldump`
or `pg_dump` before the upgrade. MySQL commits DDL implicitly, so an interrupted
migration can leave partial schema changes behind an old version marker; restore
the dump rather than retrying blindly.

Rolling back means restoring the snapshot, not running the old binary against
migrated files: a database newer than the binary is rejected on purpose. If the
data was written with content compression, run `memos db compact --decompress`
before moving it to upstream Memos or an older Seshat release. The memory
database also rejects a schema newer than the binary.

Coming from a release before v0.31.0, run the upstream v0.31.0 release once
first; see [the migration notes](../store/migration/README.md). The `26.12`
migration removes the inherited `AI` instance setting and the provider keys it
held; enter provider credentials again in **Memory → Settings**.

## Demo mode

`--demo` seeds the inherited Memos demo content into `memos_demo.db` and uses a
fixed JWT secret. The seed creates several demonstration users but no known
password, and the single-user interface has one owner account and no Explore
feed, so it is not a ready-made public demo. Treat demo mode as a development
aid: never expose it on a network you do not control, and do not use it for a
real notebook.
