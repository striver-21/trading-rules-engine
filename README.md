# Trading Rules Engine

A small Go project: rules written in JSON are evaluated against price bars, either
synchronously in a deterministic backtester or concurrently in a live engine that
exposes Prometheus metrics. It is a portfolio piece for exploring Go concurrency
and testing; the sample rules are illustrative, not a trading strategy.

## Architecture

```
  examples/rules.json                 examples/sample_prices.csv
          |                                     |
    rules.LoadFile                       marketdata.LoadCSV
   (strict JSON ->                     (OHLCV rows -> events,
    Condition tree)                     sorted by time, symbol)
          |                                     |
          +----------------+--------------------+
                           |
        +------------------+-------------------+
        |                                      |
  backtest.Run                           engine.Engine
  single goroutine                       Submit -> [events chan] -> N workers -> [trades chan] -> executor
  for each event (sorted):                 workers read an immutable rule snapshot (atomic.Pointer)
    append close to symbol history         per-symbol close history under a mutex, copied per event
    evaluate rules in file order           Stop: close(events) -> wait workers -> close(trades) -> wait executor
    buy/sell -> fills, round trips         after Stop returns every accepted event has been processed
    mark equity to market                      |
        |                                 /metrics, /healthz
  text or JSON report
```

Packages: `internal/rules` (model, conditions, loader), `internal/marketdata`
(CSV, replay feed), `internal/backtest`, `internal/engine`, and the CLI in
`cmd/trading-engine`.

## Run it

```sh
go run ./cmd/trading-engine backtest -rules examples/rules.json -data examples/sample_prices.csv
go run ./cmd/trading-engine rules    -rules examples/rules.json
go run ./cmd/trading-engine serve    -rules examples/rules.json -data examples/sample_prices.csv -addr :9090
```

`examples/sample_prices.csv` is **synthetic sample data**: 60 trading days of
generated daily OHLCV for two fictional tickers (ACME, GLOBEX). Output of the
first command, exactly as produced on that data (a golden test in
`cmd/trading-engine` fails if this drifts):

```
Backtest 2024-01-02 to 2024-03-27: 120 events, 2 symbols, 4 rules
Initial capital       10000.00
Final equity           9977.80  (open positions marked at last close: 0)
Total return            -22.20  (-0.22%)
Max drawdown            390.00  (3.84% of peak)
Sharpe (annualized, 252 periods/yr, rf=0) -0.1041

Fills             8
Round trips       4  (3 winning, 1 losing, win rate 75.00%)
Ignored signals   47  (buy while long: 15, sell while flat: 32, insufficient cash: 0)

Fills:
  2024-01-16  buy  ACME       20.00 @     96.27  acme-buy-pullback
  2024-01-24  sell ACME       20.00 @    101.66  acme-sell-reversion
  2024-02-15  buy  ACME       20.00 @    101.07  acme-buy-pullback
  2024-02-27  sell ACME       20.00 @    103.82  acme-sell-reversion
  2024-03-05  buy  GLOBEX    100.00 @     37.34  globex-buy-dip
  2024-03-18  sell GLOBEX    100.00 @     33.44  globex-exit
  2024-03-19  buy  GLOBEX    100.00 @     35.32  globex-buy-dip
  2024-03-27  sell GLOBEX    100.00 @     37.37  globex-exit

Round trips:
  ACME    2024-01-16 -> 2024-01-24     20.00 @     96.27 ->    101.66  pnl    +107.80  acme-buy-pullback / acme-sell-reversion
  ACME    2024-02-15 -> 2024-02-27     20.00 @    101.07 ->    103.82  pnl     +55.00  acme-buy-pullback / acme-sell-reversion
  GLOBEX  2024-03-05 -> 2024-03-18    100.00 @     37.34 ->     33.44  pnl    -390.00  globex-buy-dip / globex-exit
  GLOBEX  2024-03-19 -> 2024-03-27    100.00 @     35.32 ->     37.37  pnl    +205.00  globex-buy-dip / globex-exit
```

Yes, the sample rules lose 0.22% on the sample data. The point of the backtester
is that the number is real and reproducible, not that it is good.

Add `-format json` for machine-readable output (includes the equity curve),
`-capital` to change the starting cash, `-trades=false` to hide the fill list.

## Rule file

```json
{
  "rules": [
    {
      "name": "acme-buy-pullback",
      "symbols": ["ACME"],
      "condition": {
        "type": "and",
        "conditions": [
          {"type": "sma", "period": 10, "op": "<", "offset_pct": -1.5},
          {"field": "volume", "op": ">", "value": 1000000}
        ]
      },
      "action": {"side": "buy", "quantity": 20}
    }
  ]
}
```

| condition | JSON | meaning |
|---|---|---|
| compare | `{"field": "price", "op": ">", "value": 100}` | `field op value`; fields: `price` (alias `close`), `open`, `high`, `low`, `volume`; ops: `> >= < <= ==` |
| between | `{"type": "between", "field": "low", "low": 30, "high": 35}` | inclusive range |
| sma | `{"type": "sma", "period": 20, "op": "<", "offset_pct": -3}` | `price op SMA(period) * (1 + offset_pct/100)`; false until `period` closes exist |
| and / or | `{"type": "and", "conditions": [...]}` | nest freely; an empty list is rejected |

`symbols` is optional (omit to apply to every symbol); `enabled: false` keeps a
rule in the file but out of the run. Unknown keys, unknown condition types,
duplicate names and invalid actions are errors at load time.

## What the backtest simulates

- Long only, at most one open position per symbol. A buy while long, a sell
  while flat, or a buy that cash cannot cover is ignored and counted.
- Fills at the close of the bar that triggered the rule; no slippage, no fees.
- A sell closes `min(rule quantity, position)` and yields one round trip.
- Equity is marked to market after every event. Max drawdown is the largest
  peak-to-trough drop of that curve. Sharpe is `mean / sample stddev` of
  per-period returns times `sqrt(252)`, risk-free rate 0, and is reported as
  0 when there are fewer than two returns or no variance.
- Events are sorted by (timestamp, symbol) and rules run in file order, so a
  run is a pure function of its inputs.

## Live engine and metrics

`serve` loads the rules, starts the worker pool and replays the CSV in a loop
as a stand-in feed (`-interval`, default 250ms). Shutdown is on SIGINT/SIGTERM
and is orderly: the feed stops, the engine drains, the HTTP server shuts down.

Metrics on `/metrics`:

```
trading_engine_events_processed_total   events fully evaluated (counted after evaluation, not on enqueue)
trading_engine_events_dropped_total     Submit rejected because the input buffer was full
trading_engine_trades_generated_total   rule matches
trading_engine_trades_dropped_total     trade buffer full
trading_engine_trades_executed_total    trades handled by the executor
trading_engine_active_rules             gauge of active (not disabled) rules
trading_engine_event_processing_seconds histogram
trading_engine_trade_execution_seconds  histogram
```

Configuration comes from flags, falling back to `RULES_FILE`, `DATA_FILE`,
`METRICS_ADDR`, `ENGINE_WORKERS`, `ENGINE_BUFFER`, `LOG_LEVEL` (see
`.env.example`). `docker compose up` builds a distroless image, runs `serve`
on :9090 and a Prometheus scraping it on :9091 (`prometheus.yml`).

## Tests and benchmarks

```sh
go test -race -count=1 ./...
go test -run '^$' -bench . -benchmem ./...
```

Tests do not sleep to synchronise: `Engine.Stop` guarantees everything accepted
has been processed, a blocking clock hook is used to fill a buffer
deterministically, and the serve test polls the real `/metrics` endpoint with a
deadline. The concurrent submit/stop test is the one that matters under `-race`.

Benchmark numbers from one run on a laptop (Intel i5-8250U, 1.6GHz base,
Windows, Go 1.26); treat them as indicative only:

```
BenchmarkConditionEval-8                     180.9 ns/op       0 B/op   0 allocs/op   # AND(SMA(20), compare, OR(between, compare)) over a 200-close series
BenchmarkRunSampleData-8                   431298 ns/op   20050 B/op  37 allocs/op   # full backtest of the 120-row sample
BenchmarkEngineThroughput/workers=1-8       11831 ns/op    1970 B/op   3 allocs/op   # submit -> evaluate -> execute, producer retries when the buffer is full
BenchmarkEngineThroughput/workers=4-8        9486 ns/op    2059 B/op   3 allocs/op
```

So roughly 85-105k events/s end to end. Four workers barely beat one because
each event takes a mutex to append to its symbol history and copies that
history (up to 200 floats) so conditions never see concurrent writes; that copy
is most of the allocation. A per-symbol ring buffer would remove it and is the
obvious next optimisation.

## Implemented / not implemented

Implemented: JSON rules with composable conditions (compare, between, SMA,
and/or), strict loader, CSV bar loader, deterministic long-only backtester with
fills, round trips, equity curve, drawdown and Sharpe, concurrent engine with
immutable rule snapshots and orderly shutdown, Prometheus metrics, text and JSON
reports, Docker image and compose stack, CI (vet, golangci-lint, race tests,
govulncheck).

Not implemented: short selling, position sizing beyond a fixed quantity,
slippage or commissions, indicators other than SMA (no RSI, EMA, MACD), any
real market data source (the live feed is a CSV replay), order routing or
broker integration, persistence, a REST API, and rule hot-reloading. The live
engine evaluates rules but does not track positions; only the backtester does.

## Layout

```
cmd/trading-engine/     CLI: backtest, rules, serve (+ golden test of the README output)
internal/rules/         PriceEvent, Condition interface and implementations, Rule, JSON loader
internal/marketdata/    CSV loader, deterministic sort, replay feed
internal/backtest/      synchronous simulation, Sharpe / drawdown
internal/engine/        worker-pool engine, rule snapshots, Prometheus metrics
examples/               rules.json and the synthetic sample_prices.csv
```

MIT licensed; see LICENSE.
