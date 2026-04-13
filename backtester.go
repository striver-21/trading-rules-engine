package main

import (
	"log"
	"sort"
	"time"
)

// Backtester runs historical simulations of trading rules
type Backtester struct {
	priceHistory map[string][]PriceEvent // symbol -> sorted price events
	engine       *RuleEngine
}

// NewBacktester creates a new backtester
func NewBacktester(engine *RuleEngine) *Backtester {
	return &Backtester{
		priceHistory: make(map[string][]PriceEvent),
		engine:       engine,
	}
}

// AddHistoricalData adds historical price data for a symbol
func (bt *Backtester) AddHistoricalData(symbol string, events []PriceEvent) {
	// Sort events by timestamp
	sorted := make([]PriceEvent, len(events))
	copy(sorted, events)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Timestamp.Before(sorted[j].Timestamp)
	})

	bt.priceHistory[symbol] = sorted
	log.Printf("Added %d historical events for %s", len(sorted), symbol)
}

// Run executes a backtest on the given date range with rules
func (bt *Backtester) Run(rules []*Rule, startDate, endDate time.Time, initialCapital float64) *BacktestResult {
	result := NewBacktestResult(startDate, endDate, initialCapital)

	log.Printf("Starting backtest from %s to %s", startDate.Format("2006-01-02"), endDate.Format("2006-01-02"))

	// Clear previous trades from engine
	bt.engine.mu.Lock()
	bt.engine.executedTrades = make([]Trade, 0)
	bt.engine.mu.Unlock()

	// Add rules to engine
	for _, rule := range rules {
		rule.Active = true
		bt.engine.AddRule(rule)
	}

	// Start engine
	bt.engine.Start()
	defer bt.engine.Stop()

	// Replay historical events
	eventCount := 0
	for symbol, events := range bt.priceHistory {
		for _, event := range events {
			// Only process events within the date range
			if event.Timestamp.Before(startDate) || event.Timestamp.After(endDate) {
				continue
			}

			bt.engine.ProcessPriceEvent(&event)
			eventCount++

			// Allow some time for events to be processed
			time.Sleep(time.Millisecond)
		}
	}

	log.Printf("Replayed %d events", eventCount)

	// Allow time for all trades to be processed
	time.Sleep(time.Second)

	// Calculate results
	bt.calculateResults(result)

	result.CompletedAt = time.Now()
	return result
}

// calculateResults computes backtest metrics
func (bt *Backtester) calculateResults(result *BacktestResult) {
	trades := bt.engine.GetExecutedTrades()
	result.Trades = len(trades)

	if len(trades) == 0 {
		result.TotalReturn = 0
		result.TotalReturnPercent = 0
		result.WinRate = 0
		result.MaxDrawdown = 0
		result.SharpeRatio = 0
		return
	}

	// Group trades by symbol and match buy/sell pairs
	var profitLosses []float64
	profits := 0
	losses := 0

	buyTrades := make(map[string][]*Trade)
	for i := range trades {
		if trades[i].Side == "buy" {
			buyTrades[trades[i].Symbol] = append(buyTrades[trades[i].Symbol], &trades[i])
		}
	}

	for i := range trades {
		if trades[i].Side == "sell" {
			if buyList, ok := buyTrades[trades[i].Symbol]; ok && len(buyList) > 0 {
				buyTrade := buyList[0]
				buyList = buyList[1:]
				buyTrades[trades[i].Symbol] = buyList

				// Calculate P&L for this pair
				cost := buyTrade.Price * buyTrade.Quantity
				revenue := trades[i].Price * trades[i].Quantity
				pnl := revenue - cost

				profitLosses = append(profitLosses, pnl)

				if pnl > 0 {
					profits++
				} else {
					losses++
				}

				result.FinalCapital += pnl
			}
		}
	}

	result.WinningTrades = profits
	result.LosingTrades = losses

	if result.Trades > 0 {
		result.WinRate = float64(profits) / float64(profits+losses) * 100
	}

	result.TotalReturn = result.FinalCapital - result.InitialCapital
	result.TotalReturnPercent = (result.TotalReturn / result.InitialCapital) * 100

	// Calculate Sharpe Ratio (simplified)
	if len(profitLosses) > 0 {
		result.SharpeRatio = calculateSharpeRatio(profitLosses)
	}

	// Calculate Maximum Drawdown
	result.MaxDrawdown = calculateMaxDrawdown(profitLosses)
}

// calculateSharpeRatio computes Sharpe ratio from P&L data
func calculateSharpeRatio(returns []float64) float64 {
	if len(returns) == 0 {
		return 0
	}

	// Calculate mean return
	var sum float64
	for _, r := range returns {
		sum += r
	}
	mean := sum / float64(len(returns))

	// Calculate standard deviation
	var variance float64
	for _, r := range returns {
		variance += (r - mean) * (r - mean)
	}
	stdDev := (variance / float64(len(returns))) // population std dev (not sample)

	if stdDev == 0 {
		return 0
	}

	// Sharpe Ratio = mean return / std dev (assuming 0 risk-free rate)
	return mean / stdDev
}

// calculateMaxDrawdown computes the maximum drawdown from P&L data
func calculateMaxDrawdown(returns []float64) float64 {
	if len(returns) == 0 {
		return 0
	}

	maxDrawdown := 0.0
	peak := 0.0
	cumulative := 0.0

	for _, ret := range returns {
		cumulative += ret
		if cumulative > peak {
			peak = cumulative
		}
		drawdown := peak - cumulative
		if drawdown > maxDrawdown {
			maxDrawdown = drawdown
		}
	}

	return maxDrawdown
}
