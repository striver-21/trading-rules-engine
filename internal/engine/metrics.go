package engine

import (
	"github.com/prometheus/client_golang/prometheus"
)

// Metrics holds the Prometheus instruments of the engine. Create one with
// NewMetrics and register it on the registry you serve; unregistered metrics
// still work, which keeps tests independent of global state.
type Metrics struct {
	eventsProcessed prometheus.Counter
	eventsDropped   prometheus.Counter
	tradesGenerated prometheus.Counter
	tradesDropped   prometheus.Counter
	tradesExecuted  prometheus.Counter
	activeRules     prometheus.Gauge
	eventLatency    prometheus.Histogram
	tradeLatency    prometheus.Histogram
}

// NewMetrics creates unregistered metrics.
func NewMetrics() *Metrics {
	const ns = "trading_engine"
	return &Metrics{
		eventsProcessed: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: ns, Name: "events_processed_total",
			Help: "Price events fully evaluated against the active rule set.",
		}),
		eventsDropped: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: ns, Name: "events_dropped_total",
			Help: "Price events rejected because the input buffer was full.",
		}),
		tradesGenerated: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: ns, Name: "trades_generated_total",
			Help: "Trades produced by matching rules.",
		}),
		tradesDropped: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: ns, Name: "trades_dropped_total",
			Help: "Generated trades rejected because the trade buffer was full.",
		}),
		tradesExecuted: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: ns, Name: "trades_executed_total",
			Help: "Trades handed to the executor and completed.",
		}),
		activeRules: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: ns, Name: "active_rules",
			Help: "Rules currently active (added and not deactivated).",
		}),
		eventLatency: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: ns, Name: "event_processing_seconds",
			Help:    "Time to evaluate one price event against all active rules.",
			Buckets: prometheus.ExponentialBuckets(1e-6, 4, 10), // 1us .. ~260ms
		}),
		tradeLatency: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: ns, Name: "trade_execution_seconds",
			Help:    "Time spent in the trade executor per trade.",
			Buckets: prometheus.ExponentialBuckets(1e-6, 4, 10),
		}),
	}
}

// Register adds all instruments to reg.
func (m *Metrics) Register(reg prometheus.Registerer) error {
	for _, c := range m.collectors() {
		if err := reg.Register(c); err != nil {
			return err
		}
	}
	return nil
}

func (m *Metrics) collectors() []prometheus.Collector {
	return []prometheus.Collector{
		m.eventsProcessed, m.eventsDropped, m.tradesGenerated, m.tradesDropped,
		m.tradesExecuted, m.activeRules, m.eventLatency, m.tradeLatency,
	}
}
