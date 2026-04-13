package main

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	// Counters
	metricsPriceEventsProcessed = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "trading_engine_price_events_processed_total",
		Help: "Total number of price events processed",
	})

	metricsTradesGenerated = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "trading_engine_trades_generated_total",
		Help: "Total number of trades generated",
	})

	metricsTradesExecuted = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "trading_engine_trades_executed_total",
		Help: "Total number of trades executed",
	})

	metricsEventDropped = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "trading_engine_events_dropped_total",
		Help: "Total number of events dropped due to full buffers",
	})

	// Histograms
	metricsEventProcessTime = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "trading_engine_event_process_time_seconds",
		Help:    "Time to process a single price event",
		Buckets: prometheus.DefBuckets,
	})

	metricsTradeExecutionTime = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "trading_engine_trade_execution_time_seconds",
		Help:    "Time to execute a trade",
		Buckets: prometheus.DefBuckets,
	})

	// Gauges
	metricsActiveRules = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "trading_engine_active_rules",
		Help: "Number of currently active rules",
	})

	metricsExecutedTradesGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "trading_engine_executed_trades_total",
		Help: "Total number of executed trades",
	})
)

// InitMetrics registers all metrics
func InitMetrics() {
	prometheus.MustRegister(
		metricsPriceEventsProcessed,
		metricsTradesGenerated,
		metricsTradesExecuted,
		metricsEventDropped,
		metricsEventProcessTime,
		metricsTradeExecutionTime,
		metricsActiveRules,
		metricsExecutedTradesGauge,
	)
}

// StartMetricsServer starts the Prometheus metrics HTTP server
func StartMetricsServer(addr string) {
	http.Handle("/metrics", promhttp.Handler())
	server := &http.Server{Addr: addr}
	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			panic(err)
		}
	}()
}

// UpdateMetrics updates gauge metrics
func UpdateMetrics(engine *RuleEngine) {
	activeRulesCount := len(engine.ListRules())
	metricsActiveRules.Set(float64(activeRulesCount))

	executedTradesCount := len(engine.GetExecutedTrades())
	metricsExecutedTradesGauge.Set(float64(executedTradesCount))
}
