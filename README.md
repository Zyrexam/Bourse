# Bourse

A self-contained exchange. Orders come in over a signed REST API, a matching engine pairs them, every event goes to Kafka, a double-entry ledger books the trades in Postgres, and market data streams out over WebSocket and HTTP. Go 1.27. No floats anywhere in money. Prices are integer counts of the smallest unit, cents.

## How it works

Order flow:

1. The gateway checks a signed request, checks the account has funds, and places a hold.
2. The gateway sends the order to the engine over gRPC.
3. The engine writes the input to a write-ahead journal, synced to disk, before it touches a book.
4. The engine matches the order and returns events. A publisher reads those events back from the journal and publishes them to Kafka.
5. The ledger consumes Kafka, books each trade as a double-entry transaction in Postgres, and releases holds.
6. Market data consumes the same Kafka stream and serves book depth, trades, and one-minute candles.

The journal is the source of truth. The engine can snapshot, restart, replay, and restore from backup. Nothing is written to Kafka twice because the journal is the outbox.

## Services

Each service is one binary in `cmd/`, backed by a package in `internal/`. Engine, publisher, ledger, and gateway have separate admin ports for health, metrics, and pprof, never public.

| Binary | Default ports | Role |
|---|---|---|
| `engine` | gRPC `:9083`, admin `:8083` | Matching engine. One goroutine per symbol. Journal and snapshots in `DATA_DIR`. `engine backup`, `engine restore`, `engine check`, `engine drill`. |
| `publisher` | admin `:8085` | Follows the engine journal. Publishes `Execution` and `Deposit` to Kafka `executions` and `deposits`. |
| `ledger` | admin `:8082` | Consumes Kafka. Double-entry booking in Postgres. `ledger deposit`, `ledger check`. |
| `gateway` | `:8080`, admin `:8084` | Public REST. Signed API keys. Rate limiting. Balances and holds. |
| `marketdata` | `:8081` | WebSocket `/v1/stream`, book depth, trades, candles. Serves the live page. |
| `journal` | | CLI. Prints journal entries, checks every record. |
| `bourse` | | CLI. Trader toolbox. Orders to the engine, signed gateway requests, `proxy`, `flood`, `burst`, `events`, `watch`. |
| `bots` | | Market maker and taker on every symbol through the gateway. |
| `loadgen` | | Load generator through the gateway. `make load-accounts`. |
| `healthcheck` | | `healthcheck URL`, exits nonzero unless HTTP 200. For container checks. |

Supporting packages: `book`, `market`, `money`, `auth`, `ledger`, `journal`, `publish`, `ratelimit`, `migrate`, `obs`, `config`, `pgtest`, `bots`, `loadgen`. `gen/bourse/v1` is generated protobuf. `web` is the embedded live page. `deploy` is the container stack.

## Instruments

Three listed instruments, priced in cents, two decimals.

| Symbol | Tick size | Lot size |
|---|---|---|
| `ACME` | 1 | 1 |
| `GLBX` | 5 | 10 |
| `NOVA` | 1 | 1 |

## Requirements

- Go 1.27.1.
- Postgres, for `gateway`, `ledger`, and `money`.
- Kafka, for `publisher`, `ledger`, `gateway`, and `marketdata`.
- Docker, for the `deploy` stack.
- `buf`, for regenerating protobuf.
- Make.

The engine itself runs standalone with no Postgres and no Kafka.

## Build

```sh
go build ./...
make build
```

`make build` writes binaries to `bin/`. Protobuf:

```sh
make proto
```

`buf lint`, then `buf generate`, writing `gen/bourse/v1`. `proto/bourse/v1/engine.proto` defines `EngineService`. `proto/bourse/v1/events.proto` defines `Execution` and `Deposit`.

## Run

Postgres-dependent tests skip themselves when no Postgres is reachable. Start dependencies first.

```sh
cp .env.example .env
make up
make run
```

`make up` runs `docker compose up -d --wait`. `make run` starts `engine`, `publisher`, `ledger`, `gateway`, and `marketdata` in one terminal. Ctrl-C stops all.

Full stack in containers, behind Caddy on `http://localhost`, with Prometheus, Grafana, and Jaeger:

```sh
make images
make deploy
```

`make images` builds `bourse`. `make deploy` runs `docker compose --profile exchange up -d --wait`. `make backup` copies snapshot and sealed journals to the backups volume. `make drill` restores and checks. `make down` stops and removes volumes.

## Configuration

Configuration is environment variables. Each binary's `-h` lists its settings. `.env` is loaded by Make.

`.env.example`:

```sh
POSTGRES_PASSWORD=bourse
ACCOUNTS_URL=postgres://bourse:bourse@localhost:5432/accounts
LEDGER_URL=postgres://bourse:bourse@localhost:5432/ledger
```

`ACCOUNTS_URL` and `LEDGER_URL` are secrets. The `bourse` defaults above are local development only. No real secrets live in this repo.

| Variable | Binary | Default |
|---|---|---|
| `DATA_DIR` | `engine`, `publisher` | `var` |
| `GRPC_ADDR` | `engine` | `:9083` |
| `ADMIN_ADDR` | `engine` | `:8083` |
| `SNAPSHOT_EVERY` | `engine` | `100000` |
| `ADDR` | `gateway`, `marketdata` | `:8080`, `:8081` |
| `ENGINE_ADDR` | `gateway` | `localhost:9083` |
| `ACCOUNTS_URL` | `gateway`, `ledger` | secret |
| `LEDGER_URL` | `ledger` | secret |
| `KAFKA` | `gateway`, `publisher`, `ledger`, `marketdata` | `localhost:9092` |
| `INSTANCE_ID` | `gateway`, `ledger` | `gateway-1`, `ledger-1` |
| `RATE_LIMIT` | `gateway` | `10` requests per second per account |
| `DRAIN` | `gateway` | `10s` |
| `BOURSE_KEY` | `bourse`, `gateway`, `bots` | API key |
| `BOURSE_SECRET` | `bourse`, `gateway`, `bots` | API secret |
| `POSTGRES_PASSWORD` | compose | `bourse` |
| `POSTGRES_URL` | tests | `postgres://bourse:bourse@localhost:5432/` |

## API

### Gateway REST

Public on `:8080`. The gateway checks auth and funds before it sends anything to the engine.

Auth: signed requests. `gateway key ACCOUNT` creates an API key and prints `BOURSE_KEY` and `BOURSE_SECRET` once. `internal/auth` signs and verifies. Keys live in the `api_keys` table. Per-key token-bucket rate limiting returns `429`.

| Method | Path | Auth | Notes |
|---|---|---|---|
| `GET` | `/v1/instruments` | no | Symbols, decimals, tick size, lot size. |
| `POST` | `/v1/orders` | yes | Place an order. `201`. Idempotent on `client_order_id`. |
| `DELETE` | `/v1/orders/{symbol}/{id}` | yes | Cancel a resting order. Only the owning account. |
| `GET` | `/v1/balances` | yes | `available` and `held`, per asset. |

Order body:

```json
{
	"client_order_id": "a-1",
	"symbol": "GLBX",
	"side": "buy",
	"type": "limit",
	"time_in_force": "gtc",
	"price": "101.25",
	"qty": 300,
	"post_only": false
}
```

`client_order_id` is required. `side` is `buy` or `sell`. `type` is `limit` or `market`. `time_in_force` is `gtc`, `ioc`, or `fok`. `price` is a decimal string like `101.25`, empty for `market`. `qty` is shares. Unknown fields are rejected.

Response `201`:

```json
{
	"order_id": 3,
	"client_order_id": "a-1",
	"events": [
		{ "seq": 1, "kind": "accepted", "order_id": 3 },
		{ "seq": 2, "kind": "rested", "order_id": 3, "price": "101.25", "qty": 300 }
	]
}
```

Event kinds: `accepted`, `rejected`, `traded`, `rested`, `cancelled`. `reason` explains a rejection. Re-sending the same `client_order_id` with the same order replays the stored answer with `Idempotent-Replay: true`. Re-sending it with a different order returns `409`. `bourse` signs gateway requests, or use `bourse proxy`.

### Engine gRPC

`bourse.v1.EngineService` on `:9083`. `SubmitOrder`, `CancelOrder`, `ListInstruments`. Order `price` is a decimal string. `seq` numbers a symbol's events from one, with no gaps.

### Market data

`:8081`. `GET /v1/stream` WebSocket: snapshot, then numbered updates per symbol, book depth, trades, one-minute candles. The live page is served at `/`. `bourse watch GLBX` prints book, last trade, and lag once a second.

### Kafka

`executions`: `Execution`, ordered per symbol, `seq` no gaps. `deposits`: `Deposit`, single partition, offset is the sequence. `ledger` books both.

## CLI

```sh
bourse buy ACME 300 101.27
bourse sell ACME 500 market
bourse cancel ACME 3 buy
bourse events check
bourse watch GLBX
```

`ledger deposit alice USD 100000.00`. `ledger check`. `engine check`. `journal var/engine.journal`. `make bot-accounts`, `make run-bots`. `make load-accounts`, then `loadgen -rate 1000 -for 30s`.

## Tests

```sh
make test
go test ./...
make test-race
make fuzz
make bench
```

Tests needing Postgres are skipped unless `make up`, `POSTGRES_URL`, and valid `bourse` credentials. `make flow` runs the book throughput benchmark. `make profile` writes CPU and memory profiles. `make cpu PORT=8084` reads live pprof.

## Layout

```
cmd/          service and CLI entrypoints
internal/     packages
proto/        protobuf sources
gen/          generated protobuf, do not edit
web/          embedded live page
deploy/       compose, Caddy, Prometheus, Grafana, Jaeger, Postgres, Kafka
```

## Backups

`engine backup`, `engine restore`, `engine check`, `engine drill`, plus `make backup`, `make drill`. Snapshot and sealed journals are checksummed. `journal` verifies every record.
