package main

import (
	"log"
	"os"
	"time"
)

func main() {
	// Initialize metrics
	InitMetrics()

	// Start metrics server
	metricsAddr := os.Getenv("METRICS_ADDR")
	if metricsAddr == "" {
		metricsAddr = ":9090"
	}
	StartMetricsServer(metricsAddr)
	log.Printf("Metrics server started at %s", metricsAddr)

	// Create rule engine with event buffering and worker goroutines
	engine := NewRuleEngine(1000, 4)

	// Parse and execute CLI command
	flags := ParseFlags()
	ExecuteCommand(flags, engine)

	// If running a real-time interactive mode (not CLI commands)
	// Uncomment the following to start the engine
	/*
		engine.Start()
		defer engine.Stop()

		// Simulate market data
		go simulateMarketData(engine)

		// Let it run for a bit
		time.Sleep(10 * time.Second)
	*/
}

// simulateMarketData generates simulated market data for demonstration
func simulateMarketData(engine *RuleEngine) {
	symbols := []string{"AAPL", "GOOGL", "MSFT", "TSLA"}
	prices := map[string]float64{
		"AAPL":  150.0,
		"GOOGL": 2800.0,
		"MSFT":  300.0,
		"TSLA":  200.0,
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		for _, symbol := range symbols {
			// Simulate random price movement
			change := 0.98 + (0.04 * float64(time.Now().UnixNano()%100) / 100)
			prices[symbol] = prices[symbol] * change

			event := NewPriceEvent(symbol, prices[symbol], 1000000)
			engine.ProcessPriceEvent(event)
		}

		// Update metrics
		UpdateMetrics(engine)
	}
}
