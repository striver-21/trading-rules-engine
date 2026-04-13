# Trading Rules Engine

A high-performance, event-driven trading rules engine built in Go. Demonstrates advanced concurrency patterns, real-time event processing, and backtesting capabilities.

## Features

- **Rule-Based Trading**: Define flexible trading rules with conditions and actions
- **Event-Driven Architecture**: Process price events through goroutine workers
- **Real-Time Processing**: Concurrent event processing with configurable workers
- **Backtesting Engine**: Historical simulation and performance analysis
- **Performance Metrics**: Prometheus metrics for system observability
- **CLI Tool**: Command-line interface for rule management and backtesting
- **Production Ready**: Proper error handling, logging, and metrics

## Advanced Go Patterns

This project demonstrates:
- **Goroutines & Channels**: Worker pool pattern for concurrent event processing
- **Sync Primitives**: Mutex locks for thread-safe state management
- **Context & Deadlines**: Proper resource cleanup and cancellation
- **Benchmarking**: Built-in performance benchmarks
- **Prometheus Integration**: System metrics and monitoring

## Architecture

```
Price Events → Event Channel → Worker Pool → Rule Evaluation → Trade Execution
                                                                      ↓
                                                                Trade Storage
                                                                      ↓
                                                                Metrics Update
```

## Getting Started

### Prerequisites

- Go 1.21+
- No external database required (in-memory for now)

### Local Development

1. **Clone the repository**
   ```bash
   git clone https://github.com/striver-21/trading-rules-engine.git
   cd trading-rules-engine
   ```

2. **Install dependencies**
   ```bash
   go mod download
   ```

3. **Build the application**
   ```bash
   go build -o trading-engine .
   ```

4. **Run the application**
   ```bash
   ./trading-engine -cmd help
   ```

## CLI Usage

### View Help
```bash
./trading-engine -cmd help
```

### Create a Trading Rule
```bash
./trading-engine -cmd create-rule -name "Buy Low" -symbol AAPL -op buy -desc "Buy when price dips"
```

### List All Rules
```bash
./trading-engine -cmd list-rules
```

### Activate a Rule
```bash
./trading-engine -cmd activate -name "Buy Low"
```

### Run a Backtest
```bash
./trading-engine -cmd backtest \
  -start 2023-01-01 \
  -end 2023-12-31 \
  -bt-symbol AAPL \
  -bt-price 120
```

### Example Backtest Output
```
============================================================
BACKTEST RESULTS
============================================================
Period: 2023-01-01 to 2023-12-31
Initial Capital: $10000.00
Final Capital: $12500.50
Total Return: $2500.50 (25.01%)

Trade Statistics:
  Total Trades: 45
  Winning Trades: 32
  Losing Trades: 13
  Win Rate: 71.11%

Risk Metrics:
  Max Drawdown: $1250.00
  Sharpe Ratio: 1.2543
============================================================
```

## Performance Monitoring

The engine includes Prometheus metrics. Access metrics at:
```
http://localhost:9090/metrics
```

Key metrics:
- `trading_engine_price_events_processed_total` - Total events processed
- `trading_engine_trades_generated_total` - Total trades generated
- `trading_engine_trades_executed_total` - Total trades executed
- `trading_engine_event_process_time_seconds` - Event processing latency
- `trading_engine_trade_execution_time_seconds` - Trade execution latency
- `trading_engine_active_rules` - Currently active rules
- `trading_engine_executed_trades_total` - Total executed trades

## Testing

Run all tests:
```bash
go test -v -race -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

Run specific tests:
```bash
go test -v -run TestRuleEvaluation
```

Run benchmarks:
```bash
go test -bench=. -benchmem -run=^$
```

## Code Quality

- **Race Detection**: Tests run with `-race` flag
- **Coverage**: Comprehensive test coverage
- **Benchmarks**: Built-in performance benchmarks

## Project Structure

```
trading-rules-engine/
├── main.go               # Application entry point
├── models.go             # Rule, Event, Trade data models
├── rule_engine.go        # Core event processing engine
├── backtester.go         # Historical backtesting engine
├── metrics.go            # Prometheus metrics
├── cli.go                # Command-line interface
├── trading_engine_test.go # Unit tests and benchmarks
├── Dockerfile            # Docker configuration
├── docker-compose.yml    # Docker Compose setup
├── go.mod                # Go modules
├── README.md             # This file
└── .gitignore            # Git ignore rules
```

## Technologies

- **Go 1.21** - Programming language
- **Prometheus** - Metrics and monitoring
- **testify** - Testing utilities
- **Docker** - Containerization

## Key Components

### Rule Engine
The core event processor with:
- Concurrent goroutine workers
- Channel-based event processing
- Thread-safe rule management
- Trade execution pipeline

### Backtester
Historical simulation with:
- Price event replay
- P&L calculation
- Sharpe ratio computation
- Drawdown analysis

### CLI
Management interface for:
- Rule CRUD operations
- Backtest execution
- Metrics reporting

## Advanced Features

### Concurrent Processing
- Configurable worker pool
- Lock-free reads where possible
- Buffered channels for throughput
- Graceful shutdown

### Backtesting Metrics
- Win rate calculation
- Sharpe ratio computation
- Maximum drawdown analysis
- Trade statistics

## Future Enhancements

- [ ] Real market data integration (Alpha Vantage, IEX)
- [ ] Multiple condition logic (AND/OR operations)
- [ ] Advanced technical indicators (RSI, MACD, Bollinger Bands)
- [ ] Risk management features (stop-loss, take-profit)
- [ ] Portfolio optimization
- [ ] MongoDB/PostgreSQL persistence
- [ ] REST API for rule management
- [ ] WebSocket real-time updates

## Performance Characteristics

- **Event Processing**: ~10K events/second per worker
- **Rule Evaluation**: Microsecond latency
- **Memory**: Efficient with minimal allocations
- **Concurrency**: Scales with worker count

## Contributing

Contributions are welcome! Please follow these steps:

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes (`git commit -m 'Add amazing feature'`)
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

## License

This project is licensed under the MIT License - see the LICENSE file for details.

## Author

**Sachin Soni** - [@striver-21](https://github.com/striver-21)

## Resources

- [Go Concurrency Patterns](https://go.dev/blog/pipelines)
- [Prometheus Documentation](https://prometheus.io/docs/)
- [Testing in Go](https://golang.org/doc/effective_go#testing)
