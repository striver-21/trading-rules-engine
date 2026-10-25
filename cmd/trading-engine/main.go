// Command trading-engine runs rule-based backtests over CSV price data and
// serves a live engine with Prometheus metrics.
//
//	trading-engine backtest -rules examples/rules.json -data examples/sample_prices.csv
//	trading-engine rules    -rules examples/rules.json
//	trading-engine serve    -rules examples/rules.json -data examples/sample_prices.csv -addr :9090
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/striver-21/trading-rules-engine/internal/backtest"
	"github.com/striver-21/trading-rules-engine/internal/engine"
	"github.com/striver-21/trading-rules-engine/internal/marketdata"
	"github.com/striver-21/trading-rules-engine/internal/rules"
)

const usage = `usage: trading-engine <command> [flags]

commands:
  backtest   replay a CSV of price bars through a rule file and report P&L
  rules      validate a rule file and print the parsed rules
  serve      run the live engine on a replayed feed and expose /metrics

run "trading-engine <command> -h" for the flags of a command.

environment (flags take precedence): RULES_FILE, DATA_FILE, METRICS_ADDR,
ENGINE_WORKERS, ENGINE_BUFFER, LOG_LEVEL
`

// errUsage marks errors that should print usage and exit 2.
var errUsage = errors.New("usage")

func main() { os.Exit(realMain()) }

// realMain returns the process exit code so deferred cleanup runs before exit.
func realMain() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		return 2
	default:
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
}

// run dispatches a command. ctx cancellation ends the serve command.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return errUsage
	}
	switch args[0] {
	case "backtest":
		return runBacktest(args[1:], stdout, stderr)
	case "rules":
		return runRules(args[1:], stdout, stderr)
	case "serve":
		return runServe(ctx, args[1:], stderr)
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
	return errUsage
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return errUsage
		}
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(fs.Output(), "unexpected argument %q\n", fs.Arg(0))
		return errUsage
	}
	return nil
}

func runBacktest(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("backtest", stderr)
	rulesPath := fs.String("rules", envOr("RULES_FILE", ""), "rule file (JSON)")
	dataPath := fs.String("data", envOr("DATA_FILE", ""), "price data (CSV: date,symbol,open,high,low,close,volume)")
	capital := fs.Float64("capital", 10_000, "initial capital")
	format := fs.String("format", "text", "output format: text or json")
	showTrades := fs.Bool("trades", true, "list fills and round trips in text output")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *rulesPath == "" || *dataPath == "" {
		fmt.Fprintln(stderr, "backtest needs -rules and -data")
		return errUsage
	}

	rs, err := rules.LoadFile(*rulesPath)
	if err != nil {
		return err
	}
	events, err := marketdata.LoadCSV(*dataPath)
	if err != nil {
		return err
	}
	res, err := backtest.Run(backtest.Config{InitialCapital: *capital}, rs, events)
	if err != nil {
		return err
	}
	switch *format {
	case "json":
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	case "text":
		printResult(stdout, res, *showTrades)
		return nil
	}
	fmt.Fprintf(stderr, "unknown format %q\n", *format)
	return errUsage
}

func printResult(w io.Writer, r *backtest.Result, showTrades bool) {
	const day = "2006-01-02"
	fmt.Fprintf(w, "Backtest %s to %s: %d events, %d symbols, %d rules\n",
		r.Start.Format(day), r.End.Format(day), r.Events, r.Symbols, r.Rules)
	fmt.Fprintf(w, "Initial capital   %12.2f\n", r.InitialCapital)
	fmt.Fprintf(w, "Final equity      %12.2f  (open positions marked at last close: %d)\n", r.FinalEquity, r.OpenPositions)
	fmt.Fprintf(w, "Total return      %+12.2f  (%+.2f%%)\n", r.TotalReturn, r.TotalReturnPct)
	fmt.Fprintf(w, "Max drawdown      %12.2f  (%.2f%% of peak)\n", r.MaxDrawdown, r.MaxDrawdownPct)
	fmt.Fprintf(w, "Sharpe (annualized, %d periods/yr, rf=0) %.4f\n", r.PeriodsPerYear, r.Sharpe)
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Fills             %d\n", len(r.Fills))
	fmt.Fprintf(w, "Round trips       %d  (%d winning, %d losing, win rate %.2f%%)\n",
		len(r.RoundTrips), r.Winning, r.Losing, r.WinRatePct)
	fmt.Fprintf(w, "Ignored signals   %d  (buy while long: %d, sell while flat: %d, insufficient cash: %d)\n",
		r.IgnoredInPosition+r.IgnoredFlat+r.IgnoredNoCash, r.IgnoredInPosition, r.IgnoredFlat, r.IgnoredNoCash)
	if !showTrades {
		return
	}
	if len(r.Fills) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Fills:")
		for _, f := range r.Fills {
			fmt.Fprintf(w, "  %s  %-4s %-7s %8.2f @ %9.2f  %s\n",
				f.Time.Format(day), f.Side, f.Symbol, f.Quantity, f.Price, f.Rule)
		}
	}
	if len(r.RoundTrips) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Round trips:")
		for _, rt := range r.RoundTrips {
			fmt.Fprintf(w, "  %-7s %s -> %s  %8.2f @ %9.2f -> %9.2f  pnl %+10.2f  %s / %s\n",
				rt.Symbol, rt.EntryTime.Format(day), rt.ExitTime.Format(day),
				rt.Quantity, rt.EntryPrice, rt.ExitPrice, rt.PnL, rt.EntryRule, rt.ExitRule)
		}
	}
}

func runRules(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("rules", stderr)
	rulesPath := fs.String("rules", envOr("RULES_FILE", ""), "rule file (JSON)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *rulesPath == "" {
		fmt.Fprintln(stderr, "rules needs -rules")
		return errUsage
	}
	rs, err := rules.LoadFile(*rulesPath)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%d rules in %s\n", len(rs), *rulesPath)
	for _, r := range rs {
		state := "enabled"
		if !r.Enabled {
			state = "disabled"
		}
		syms := "any symbol"
		if len(r.Symbols) > 0 {
			syms = fmt.Sprint(r.Symbols)
		}
		fmt.Fprintf(stdout, "\n%s  [%s]  %s\n", r.Name, state, syms)
		if r.Description != "" {
			fmt.Fprintf(stdout, "  %s\n", r.Description)
		}
		fmt.Fprintf(stdout, "  when   %s\n", r.Condition)
		fmt.Fprintf(stdout, "  then   %s %g\n", r.Action.Side, r.Action.Quantity)
	}
	return nil
}

func runServe(ctx context.Context, args []string, stderr io.Writer) error {
	fs := newFlagSet("serve", stderr)
	rulesPath := fs.String("rules", envOr("RULES_FILE", ""), "rule file (JSON)")
	dataPath := fs.String("data", envOr("DATA_FILE", ""), "price data CSV replayed in a loop as the live feed")
	addr := fs.String("addr", envOr("METRICS_ADDR", ":9090"), "HTTP listen address for /metrics and /healthz")
	workers := fs.Int("workers", envIntOr("ENGINE_WORKERS", 4), "worker goroutines")
	buffer := fs.Int("buffer", envIntOr("ENGINE_BUFFER", 1024), "event and trade channel capacity")
	interval := fs.Duration("interval", 250*time.Millisecond, "delay between replayed events")
	logLevel := fs.String("log-level", envOr("LOG_LEVEL", "info"), "debug, info, warn or error")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *rulesPath == "" || *dataPath == "" {
		fmt.Fprintln(stderr, "serve needs -rules and -data")
		return errUsage
	}
	logger, err := newLogger(stderr, *logLevel)
	if err != nil {
		return err
	}

	rs, err := rules.LoadFile(*rulesPath)
	if err != nil {
		return err
	}
	events, err := marketdata.LoadCSV(*dataPath)
	if err != nil {
		return err
	}

	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	metrics := engine.NewMetrics()
	if err := metrics.Register(reg); err != nil {
		return err
	}
	eng := engine.New(engine.Config{Workers: *workers, Buffer: *buffer, Metrics: metrics, Logger: logger})
	for _, r := range rs {
		if err := eng.AddRule(r); err != nil {
			return err
		}
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok\n")
	})
	// Listen synchronously so a bad address fails fast and the bound address
	// (useful with ":0") is known before the engine starts.
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", *addr)
	if err != nil {
		return fmt.Errorf("metrics server: %w", err)
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	srvErr := make(chan error, 1)
	go func() { srvErr <- srv.Serve(ln) }()
	logger.Info("metrics server listening", "addr", ln.Addr().String())

	eng.Start()
	feedDone := make(chan struct{})
	go func() {
		defer close(feedDone)
		_ = marketdata.Replay(ctx, events, *interval, func(ev rules.PriceEvent) {
			if err := eng.Submit(ev); err != nil {
				logger.Warn("event not accepted", "symbol", ev.Symbol, "err", err)
			}
		})
	}()
	logger.Info("replaying feed", "events", len(events), "interval", *interval, "rules", len(rs))

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-srvErr:
		stop()
		<-feedDone
		eng.Stop()
		return fmt.Errorf("metrics server: %w", err)
	}

	<-feedDone
	eng.Stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("metrics server shutdown: %w", err)
	}
	return nil
}

func newLogger(w io.Writer, level string) (*slog.Logger, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("invalid log level %q", level)
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: lvl})), nil
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envIntOr(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
