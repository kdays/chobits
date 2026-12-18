# Chobits

Chobits is the shared Go scaffold for KDays services. It is intentionally thin:
it standardizes infrastructure and project shape, while application business
code stays inside each service.

## Packages

- `app`: HTTP server lifecycle, signal handling, graceful shutdown, background workers.
- `cli`: cobra-based default CLI with extensible commands.
- `config`: YAML loading, `.env` loading, common config structs, path/env helpers.
- `convert`: string/numeric/bool conversion helpers for request/config/migration code.
- `di`: lightweight component registry for routers, handlers, and lifecycle collection.
- `logger`: `slog` setup with level and text/json formats.
- `database`: MySQL and SQLite openers for `database/sql`.
- `gormdb`: GORM openers on top of Chobits database config.
- `kdaysuc`: KDays internal user-center client, including resource-policy snapshots.
- `internalauth`: shared internal UC login flow and offline-signed breakglass credentials.
- `apppolicy`: first-party API-key snapshot, HMAC sign check, and path ACL.
- `cache`: multi-store cache manager with memory, Redis, and database drivers.
- `redis`: compatibility Redis client opener; prefer `cache` for cache use cases.
- `storage`: local/local-fallback/external/media-gateway multi-disk storage manager.
- `security`: HMAC request signing, nonce replay protection, CSRF, constant-time
  compare, and request body limit helpers.
- `token`: optional default login/access token service backed by `cache`.
- `buildinfo`: version/commit/build-time helpers for `cli` `version`.
- `response`: `{code,msg,data}` JSON envelope and pagination helpers.
- `migration`: `golang-migrate` helpers for MySQL/SQLite and file or embedded migrations.

## Intended Use

Applications should import these packages directly, for example
`github.com/kdays/chobits/cache` and `github.com/kdays/chobits/storage`,
instead of wrapping them with another project-local `cache` or `storage` package.
Project-local packages should be reserved for business-specific behavior.

Routers should receive a `*di.Container` instead of a long constructor argument
list. Register components during app bootstrap, then resolve only what each
router or handler needs.

The default CLI is cobra-based. `server` is the default command, `migrate`
provides `up`, `down`, `steps`, `force`, and `version`, and applications can add
debug/admin commands through `cli.Options.Commands` or `cli.Options.Configure`.
Set `cli.Options.AutoMigrate` to run `migrate up` before the HTTP server starts;
operators can skip that with `--skip-auto-migrate`. Pass `VersionText` (usually
`buildinfo.Text`) to add a `version` command.

`internalauth` provides the shared pieces for internal administrative login.
`UCClient` adapts the generic signed `kdaysuc` transport to the internal-admin
profile contract without changing the legacy `kdaysuc.UserInfo` API. `Flow`
starts and finishes the UC authorization-code login and returns a random
state nonce; the application must store that nonce in a short-lived HttpOnly
cookie and pass it back to `Finish`. Breakglass credentials are Ed25519-signed
identity assertions minted offline by the UC CLI and verified by applications
with only the public key. Neither mechanism grants permissions: applications
must still resolve the identity and enforce their local ACLs. Applications
should also audit breakglass use and, when their session store is available,
record the credential `jti` as a best-effort replay marker.

The cache package supports named stores with `memory`, `redis`, and `database`
drivers, one-time reads through `Take`, plus atomic counters through
`Increment`/`TTL` for simple rate-limit and retry counters. Redis uses Lua
scripts for take and increment-and-expire steps. Database-backed cache stores
receive a resolver from the app bootstrap layer, usually backed by
`database.Manager.DB`, so `cache` does not import `database` and package cycles
stay out of the scaffold.

The storage package exposes both `SaveUpload` and `SaveStream`. Prefer
`SaveStream` when a handler already has an `io.Reader` or when files may be
large enough that buffering the entire object in memory is undesirable. Apps can
mount local public assets with `storage.MountPublic(mux, "/uploads/", manager)`
instead of hardcoding URL prefixes to filesystem directories. The
`media-gateway` backend talks to KDays media gateway (`POST /v1/objects/*`) with
`Authorization: Bearer <app_id>:<secret>`; `URL(..., storage.WithSize("s"))`
appends `!s` as a CDN image variant. `OpenPath` is unsupported for remote disks.

`local-fallback` stores new uploads locally and records them in an atomic JSON
index. Indexed paths use the local URL; all other paths use the fallback CDN URL
without a network request. It is intended for disposable test uploads. Clearing
the local root and index and restarting the app restores all paths to the CDN.

```yaml
attachment:
  backend: local-fallback
  root_dir: ./storage/attachment
  public_base_url: /uploads/attachment/
  local_fallback:
    index_file: ./data/local-fallback-attachment.json
    public_base_url: https://cdn.example.com/
```

Configuration is YAML-first. `.env` is not a second config format; it is loaded
as environment variables before YAML values are finalized. By default Chobits
applies `CHOBITS_` overrides after YAML/defaults, using the YAML path in upper
snake case. For example `database.connections.default.mysql.dsn` maps to
`CHOBITS_DATABASE_CONNECTIONS_DEFAULT_MYSQL_DSN`. Projects can use their own
prefix with `config.WithEnvPrefix("NEXT")`.

## Build Tags

Chobits keeps optional heavy integrations out of default application binaries.
The default build supports MySQL, memory/database cache, the lightweight Redis
client, local and local-fallback storage, media-gateway storage, and external URL storage.

Use build tags only when the app needs the optional backend:

```sh
go test ./...
go test -tags sqlite ./...
```

- `sqlite`: enables SQLite openers, gorm SQLite support, and the migrate SQLite
  driver. Without it, SQLite entry points return an unsupported error.

Apps using Gin can usually add Gin's `nomsgpack` tag to production builds to
avoid pulling in the msgpack codec:

```sh
go build -tags nomsgpack ./cmd/server
```

When compiling an app against local Chobits changes, add a module `replace` such
as `replace github.com/kdays/chobits => ../../chobits`, or create a temporary
`go.work` containing both modules. Otherwise Go may build against the published
Chobits version instead of this checkout.

## Migration Direction

1. New projects start from `template/basic`.
2. Existing projects migrate shared infrastructure package by package.
3. Business handlers, repositories, domain models, and project-specific auth rules stay local.
