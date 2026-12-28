# taskus

The production section of Mapus («Производство»): the task board of the team
and the service quality, shown at `https://mapus.ai/production` (test:
`https://t.mapus.ai/production`). It was «Мастерская» at `/workshop` until
20.12.2026; nginx sends the old address to the new one with a 301.

A service of its own: no code, database or bus shared with Mapus (only the
shared style sheet, below). The source of
truth is GitHub, read through the GitHub App `mapus-taskus` (read only). State
lives in memory; after a restart the service loads everything again.

Plan and decisions: [mapus-ai/mapus `todo/plans/3286-taskus.md`](https://github.com/mapus-ai/mapus/blob/main/todo/plans/3286-taskus.md),
issue [mapus-ai/mapus#3286](https://github.com/mapus-ai/mapus/issues/3286). Tasks
and plans of taskus live in `mapus-ai/mapus` with the label `service:Taskus`.
Rules for agents: [AGENTS.md](AGENTS.md).

## Layout

| Path | What |
|---|---|
| `cmd/taskus` | entry point: config, logger, servers, shutdown |
| `internal/config` | YAML config, `TASKUS_<SECTION>__<KEY>` overrides, secret files |
| `internal/server` | Echo app: page, assets, health, security headers, limits |
| `internal/board` | the project board: GraphQL reads, counters, hidden cards, `/api/board` |
| `internal/quality` | quality reports of mapus `man/quality/reports`: the index block, the series, report pages, `/api/quality`; the daily series from Prometheus of buddy (`prometheus.go`, mapus#3303) |
| `internal/face` | the state of the Chernoff face of the board (mapus#3416): numbers of the board, quality and the site with levels, events, `/api/status` |
| `internal/site` | the health of mapus.ai for the face, from Prometheus of buddy: errors, page latency, last release |
| `internal/metrics` | Prometheus registry on a separate listener |
| `internal/sitecss` | the address of the shared style sheet of mapus, numbered by its contents |
| `web/` | the page: Svelte 5 + Vite + TypeScript; `web/dist` is embedded into the binary |
| `deploy/` | runtime image, compose project and `stand.sh` for buddy |
| `.github/workflows/ci.yml` | checks on every PR; a release per commit on `main` |

## Run locally

```bash
(cd web && npm ci && npm run build)   # without it the page is a placeholder
go run ./cmd/taskus -config deploy/config.t.yml
# http://127.0.0.1:8080/production, metrics on :9090/metrics
```

`cd web && npm run dev` serves the page with hot reload and proxies the JSON to
the local service.

## Checks

```bash
go vet ./... && go test -race ./...
golangci-lint run          # v2, config .golangci.yml
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
(cd web && npm run check && npm test)
```

Tests never touch the network: GitHub answers come from fixtures.

## Shared style sheet

Fonts (Onest), colours, the grid and the text roles of the page come from the
shared style sheet of mapus, `static/css/site.css` (plan
[3309](https://github.com/mapus-ai/mapus/blob/main/todo/plans/3309-redesign.md),
mapus#3311): the home page of mapus and the production section look as one. The
components keep only their own rules.

- `web/index.html` links `/static/css/site.css`; Vite leaves the address alone.
- nginx and browsers keep `/static` for a long time, keyed by the full address.
  So the server answers the page with `/static/css/<number>/site.css`, where
  the number is the CRC-32 of the file the stand of mapus serves (nginx drops
  it): `deploy/compose.yml` mounts `static/css` of the stand's mapus read only
  (`/opt/sites/mapus.ai/t/static/css` on t, `.../www/static/css` on prod), and
  `internal/sitecss` takes the sum again when the file changes. `/healthz`
  shows the address in `site_css`.
- If the file cannot be read, the page
  links the plain address and the log says so once.
- On a deploy mapus goes first: the production section links a file the stand must
  already have.
- `npm run dev` proxies `/static` to mapus.ai.

## Configuration

Defaults in `internal/config`, then the YAML file (`-config` or `TASKUS_CONFIG`),
then environment `TASKUS_<SECTION>__<KEY>`. Unknown keys in the file are an
error. Secrets are never config values: the config names a file, and the
service refuses a secret file that anyone but its owner can read.

## The face

The board header and the page `/production/face` (menu «Лицо») draw a
Chernoff face with [chernoff-faces](https://github.com/juks/chernoff-faces),
style `line`, variant `clean`. It blinks, glances aside and yawns when tired
(`life: true`); not in a hidden tab, out of view or under reduced motion.
`internal/face` counts its state every
`face.interval` (5 s) from the stores in memory and sends it only when it
changed:

- the `status` event of `/production/events`, right after `snapshot` and on
  every change; the same JSON at `GET /production/api/status` (ETag, 503 with
  `Retry-After` before the first count);
- `face.event` events: `task.done`, `bug.opened`, `urgent.opened`,
  `quality.up`, `quality.down`, each with a valence from −1 to 1. They are
  one-off: not repeated after a snapshot. The page answers them with a short
  reaction; the component's damper drops frequent events, close repetitions
  and a number swinging up and down (its README, «Reactions to events»).

Hidden cards are not counted, private ones never reach the board: the state
carries numbers only, no titles or card numbers (`face_test.go`).

**A page left open for days.** The board and the page of the face hold the
stream through `web/src/lib/live.ts`. EventSource comes back only from a drop
it is told about; a computer that slept or a network that changed leave a
connection that looks open and says nothing. So a stream without a word for
60 s (the server pings every 25 s) is opened again, in a hidden tab too, and
at once when the tab is back in view. Until it speaks the visible page polls,
and every request has a limit of 20 s: one that hung used to stop the polls.
A change that does not fit the board opens the stream anew as well — it then
starts with the whole board.

The health of the site (`internal/site`) is `errors_percent`, `page_p99`
(the 99th percentile, no other one stands in for it) and `deploy_hours`: gauges `mapus_web_*` of the stand `face.site_env` (`prod`), read
every `face.site_interval` (1 min) from `quality.prometheus_url`.

- A share of errors of few requests is not believed: it is counted over at
  least 200 requests, so one failure in a quiet quarter of an hour is 0.5 % at
  most; under 20 requests nothing is known.
- No series, or five minutes without an answer, is `null`: the feature keeps
  its place, the face fades and the page says «нет данных».

Levels (`ok`, `warn`, `crit`) come from `face.levels`; a list in the file
replaces the defaults whole:

```yaml
face:
  interval: 5s
  levels:
    - {code: quality_index, warn: 65, crit: 55, lower_is_worse: true}
    - {code: open_bugs, warn: 180, crit: 250}
```

Which number moves which feature is `web/src/lib/face.ts`.

## Build and deploy

CI builds on a GitHub-hosted runner. On `main` it publishes the release
`taskus-<commit sha>`: the static binary `taskus-linux-amd64` with the page
inside, `deploy.tar.gz` (this `deploy/` directory) and `SHA256SUMS`.

A stand on buddy is a directory (`/opt/sites/taskus-t`, later `/opt/sites/taskus`)
with `.env` and `stand.sh`:

```bash
sudo /opt/sites/taskus-t/stand.sh deploy <commit-sha>   # or: deploy main
sudo /opt/sites/taskus-t/stand.sh status
sudo /opt/sites/taskus-t/stand.sh rollback
```

**Threat model.** `stand.sh` runs as root and replaces itself from the release
it deploys, and the release is whatever CI built from `main`. So everything
merged into `main` becomes root code on buddy at the next deploy. Hence:

- `main` is protected: changes land only through a pull request with green
  `web` and `go` checks and a yes from the reviewer (QA); no force push or
  deletion, and the rule binds administrators too;
- the actions of the workflow are pinned by commit;
- the repository is public: nothing secret goes into the code, pull requests,
  CI logs or releases. The app key lives only on buddy, tokens are made at
  run time and never printed.

`stand.sh` takes an installation token of the app narrowed to Contents: read on
this repository, downloads the release, checks `SHA256SUMS`, builds the runtime
image (distroless, the binary copied in) and restarts the container. The
runner never connects to the server; there is no compiler on the server.

| Stand | Directory | Container | Port | Metrics |
|---|---|---|---|---|
| t | `/opt/sites/taskus-t` | `taskus-t` | `127.0.0.1:8096` | `127.0.0.1:9196` |
| prod | `/opt/sites/taskus` | `taskus` | `127.0.0.1:8095` | `127.0.0.1:9195` |

nginx sends `/production` of the site to the container; its config lives in the
Mapus repository (`deploy/ansible/roles/nginx_buddy`, the path per stand is
`taskus_base_path`).

**The base path is baked into the build**: `base` of `web/vite.config.ts`
(read by `web/src/lib/base.ts`) and `base_path` of `deploy/config.*.yml` say
the same, and nginx of the stand must send that path. A release on
`/production` goes to a stand only after nginx of that stand serves
`/production`; `stand.sh` reads the path from the release's config, so a
rollback to a release on `/workshop` checks its own address (nginx then needs
the old path back).

**A new stand** (prod is `/opt/sites/taskus`): the directory `root:root 0750`,
`.env` from `deploy/stand.env.example` with the stand's values (`root 0600`),
and `stand.sh` taken once from the release (`deploy.tar.gz`); after that every
`stand.sh deploy` replaces itself. The key is copied by `stand.sh` into
`secrets/` of the stand (uid of the container, `0600`) and mounted read only.
nginx is configured in the Mapus repository; the stand answers on its
loopback port before that.

**GraphQL budget.** The installation has 5000 points an hour for both
stands. A reload of the board costs 3 points per 100 cards (18 at 574
cards); the done counters cost 8 more and are read at most every
`board.counters_interval` (5 min). With t at 45 s and prod at 60 s:
t ≈ 61 × 18 + 12 × 8 ≈ 1190 (24 %), prod ≈ 49 × 18 + 12 × 8 ≈ 970 (19 %),
together ≈ 43 % — under the half kept free for everything else. Another
100 cards add 3 points a reload. The quality reports are read through REST,
not GraphQL.

**Daily quality series.** Between the weekly reports the chart takes the
daily index from Prometheus of buddy (`quality.prometheus_url`, mapus#3303).
The container never sees Prometheus itself: it asks a narrow nginx server on
the host (`host.docker.internal:9391`) that lets in only the subnet of the
stand's network (pinned by `stand.sh`, `TASKUS_SUBNET`), only `GET` of
`/api/v1/query` and `/api/v1/query_range`, only a bare `mapus_quality_*`
or `mapus_web_*` name with `time`, `start`, `end`, `step`, and adds the Prometheus password
itself. Six requests a reload. Prometheus not reachable — the last daily
series stays, and without one the chart lives on the reports.
