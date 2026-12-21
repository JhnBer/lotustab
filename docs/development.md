# Development

Run commands from the repo root.

## Build

Needs Go 1.25+ and [Wails v3](https://wails.io/): `go install github.com/wailsapp/wails/v3/cmd/wails3@latest`.

Version comes from the latest git tag (`v0.1.0` → `0.1.0`); override with `APP_VERSION=0.1.0`.

```bash
wails3 dev                              # local app
wails3 task package                     # macOS .app → bin/lotustab.app
wails3 task darwin:package:dmg          # macOS .dmg → bin/lotustab.dmg
wails3 task darwin:package:universal    # Intel + Apple Silicon .app
wails3 task birthday                    # days since the first commit 🎂 (because I always forget and I'm too lazy to count)
```

On Windows and Linux, `wails3 task package` builds that platform's installer instead of a `.app`.

## Agent skills

Skills live in `.agents/skills/`. `.claude/skills` is a relative symlink to it, so Claude Code reads the same files.

macOS and Linux need no setup. On Windows, turn on Developer Mode (or use an administrator terminal), then run once in PowerShell:

```powershell
git config core.symlinks true
Remove-Item .claude/skills
git checkout -- .claude/skills
```

Without this, Git for Windows may check the link out as a plain text file.

## Example database

A local PostgreSQL for trying the client lives in [`.docker/compose.yaml`](../.docker/docker-compose.yaml). It is not part of the app. The password below is only for this container.

```bash
docker compose -f .docker/docker-compose.yaml up -d
```

```bash
docker compose -f .docker/docker-compose.yaml down
```

Connect in LotusTab with:

| Field | Value |
| --- | --- |
| Host | `localhost` |
| Port | `5432` |
| User | `postgres` |
| Password | `postgres` |
| Database | `lotustab` |
| SSL mode | `prefer` |

`down -v` deletes the volume and the data in it:

```bash
docker compose -f .docker/docker-compose.yaml down -v
```

## Seed

[`scripts/seed.go`](../scripts/seed.go) is a separate program in its own module, so it is not compiled into LotusTab. Names and emails come from [gofakeit](https://github.com/brianvoe/gofakeit). It connects with the same defaults as the Compose file and rebuilds the demo tables:

- `users` — 250 rows, unique email, name, active, flexible `settings` jsonb, created_at
- `sessions` — zero to three per user
- `products` — 120 rows, sku, name, price, stock
- `orders` — 800 rows, foreign key to `users`, status, amount
- `order_items` — one to four products on each order

Running it again drops those tables and inserts the rows once more.

```bash
go run -C scripts .
```

Override the connection with `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`, and `PGSSLMODE`.

## Tests

Unit tests need no database:

```bash
go test ./internal/...          # or: wails3 task test
```

Query editor completion (`frontend/src/features/editor/sql/`) has its own tests, run by Node 22.18+ without extra packages:

```bash
npm --prefix frontend test
```

### Integration tests

Files with the `integration` build tag run against a real database and are skipped by a plain `go test`. Test names start with `TestIntegration`.

[`internal/app/integration_postgres_test.go`](../internal/app/integration_postgres_test.go) checks what happens when the connection drops: it runs queries through `QueryService` the way the query tab does and kills the app's session with `pg_terminate_backend`. It checks that:

- an SQL error is not treated as a lost connection;
- a write or script interrupted on the server is not run again (row counts stay right) and reports `connection lost; the statement may have been executed on the server`;
- an open transaction is rolled back;
- table reads work again after all sessions are killed;
- a query timeout and a cancel give their own messages.

Start the Compose PostgreSQL and run:

```bash
docker compose -f .docker/docker-compose.yaml up -d
go test -tags integration -count=1 -run Integration -v ./internal/...   # or: wails3 task test:integration
```

It connects with `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, and `PGDATABASE`, with the same defaults as the Compose file (`127.0.0.1:5432`, `postgres` / `postgres`, `lotustab`). If your container listens on another port:

```bash
PGPORT=5433 wails3 task test:integration
```

The user needs `CREATEDB`. The test creates its own database `lotustab_it`, kills only sessions in that database, and drops it at the end, so other data on the server is not touched. The password goes to an in-memory keychain, not the system one. A run takes about 6 seconds.

[`internal/drivers/mysql/integration_import_test.go`](../internal/drivers/mysql/integration_import_test.go) checks SQL import against MySQL: `DELIMITER` blocks, gzip, stop vs. continue on error, cancel, and that session settings from the script (`FOREIGN_KEY_CHECKS=0`, an open `BEGIN`) do not leak into pooled connections. It is skipped unless `MYSQL_HOST` is set; it creates and drops `lotustab_import_it`:

```bash
docker run -d --rm --name lotustab-mysql -e MYSQL_ROOT_PASSWORD=test -p 127.0.0.1:13306:3306 mysql:8.4
MYSQL_HOST=127.0.0.1 MYSQL_PORT=13306 MYSQL_PASSWORD=test go test -tags integration -count=1 -run Integration -v ./internal/drivers/mysql/
```

`TestIntegrationSessionState` in each driver package checks that `USE`, `SET` and temporary tables from a script do not reach later queries, and that connections to other databases are reused. PostgreSQL and MySQL use the variables above. ClickHouse is skipped unless `CLICKHOUSE_HOST` is set:

```bash
docker run -d --rm --name lotustab-clickhouse -p 127.0.0.1:19000:9000 clickhouse/clickhouse-server:22.8-alpine
CLICKHOUSE_HOST=127.0.0.1 CLICKHOUSE_PORT=19000 go test -tags integration -count=1 -run Integration -v ./internal/drivers/clickhouse/
```

## Screenshots

Shots of the Vue UI, one file per scenario, locale, and theme. The catalog in [`frontend/src/shots/catalog.ts`](../frontend/src/shots/catalog.ts) says how to open a screen. A file in [`frontend/src/shots/scenarios/`](../frontend/src/shots/scenarios/) lists which screens to take. Language and theme are not stored there.

From the repo root, every language in `LOCALE_OPTIONS`, both themes, and every scenario:

```bash
pnpm --dir frontend shots:locales
```

`--scenario` and `--theme` still narrow that run. `--all-locales` cannot be combined with `--locale`.

```bash
pnpm --dir frontend shots -- --list
pnpm --dir frontend shots -- --scenario dialogs --locale en --theme light
```

`--scenario`, `--locale`, and `--theme` take comma-separated names. An unknown name is an error. `--live` rereads `public.products` and the table list from the Compose Postgres before shooting; if that container is not running, the command stops. Pictures go to `showcase/screenshots/generated/<scenario>/<shot>/<locale>-<light|dark>.webp`.

An export entry can set `database` and `tables` (`schema.name`). With `tables`, the dialog shows those checkboxes instead of exporting the whole database. `connectionTint: true` turns on colored connection headers for that shot. The settings pages do not tint their own header.

### Videos

Screen recordings of the same Vue UI: a video opens a shot from the catalog, then a player clicks and types through it with a drawn cursor. One mp4 per video, locale, and theme. Needs `ffmpeg`.

```bash
pnpm --dir frontend videos:locales                                   # everything
pnpm --dir frontend videos -- --list
pnpm --dir frontend videos -- --video export --locale en --theme dark
```

`--scenario`, `--video`, `--locale`, and `--theme` take comma-separated names, as for shots. Videos go to `showcase/videos/generated/<scenario>/<video>/<locale>-<light|dark>.mp4`, 1920×1200 at 30 fps: the window is that size and the page is zoomed 1.2×, so the layout matches the 1600×1000 screenshots.

A file in [`frontend/src/shots/videos/`](../frontend/src/shots/videos/) lists the videos and their steps (types in [`video.ts`](../frontend/src/shots/video.ts)). Steps find elements by id, by ARIA role with an i18n key (`{ role: "button", key: "common.save" }`), or by text that is the same in every language, so one script records all locales. `pick` opens a select and chooses an entry by position or text. A value can be a function of `{ locale, theme }`, for example to switch to another language.

The fake backend for videos is [`frontend/src/shots/videoBackend.ts`](../frontend/src/shots/videoBackend.ts): saving and testing a connection, export and import with progress events. Hosts, users, and files there are made up, because the videos are published. With `video=1` in the URL the mock also lists MySQL and ClickHouse and pins both demo connections.

When a step fails, the error names the step and the path of a screenshot taken at that moment.

### Combine two screenshots

```bash
pnpm --dir frontend compose
```

Open <http://localhost:9334>. Pick a folder of generated shots and a language and theme for each side, select the area, set the split angle, then download or copy the PNG. The page lives in [`frontend/scripts/compose/`](../frontend/scripts/compose/) and is not part of the app build.

In animation mode, add slides, set how long each one holds and how it wipes into the next, then download an mp4 (needs `ffmpeg`). A slide is a screenshot or a video: folders under `video/` are the generated recordings. A video slide plays from Start to End (empty: to the end), then holds its last frame. **Split** shows a second language or theme on the same slide, cut along the split angle, like the picture mode.

The camera pans and zooms the crop over time. With no keys, the crop stays where it is. **+ Camera key** (or `K`) stores the current crop at the playhead; after the first key, dragging the crop adds or updates a key at the playhead. The lane under the player shows the slides, the zoom curve, and the keys: click to move the playhead, drag a ◆ to move a key. **To next key** sets how the camera moves from the key at or before the playhead to the next one (`hold` jumps). `Space` plays, `←`/`→` step one frame. The output keeps the size of the first key (or the crop), so set **Output width**, for example 1080.
