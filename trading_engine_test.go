package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRuleEngineAddRule tests adding a rule to the engine
func TestRuleEngineAddRule(t *testing.T) {
	engine := NewRuleEngine(100, 2)

	rule := NewRule("Test Rule", "A test rule")
	engine.AddRule(rule)

	retrieved := engine.GetRule(rule.ID)
	assert.NotNil(t, retrieved)
	assert.Equal(t, rule.Name, retrieved.Name)
}

// TestRuleEngineListRules tests listing all rules
func TestRuleEngineListRules(t *testing.T) {
	engine := NewRuleEngine(100, 2)

	rule1 := NewRule("Rule 1", "First rule")
	rule2 := NewRule("Rule 2", "Second rule")

	engine.AddRule(rule1)
	engine.AddRule(rule2)

	rules := engine.ListRules()
	assert.Equal(t, 2, len(rules))
}

// TestRuleEngineRemoveRule tests removing a rule
func TestRuleEngineRemoveRule(t *testing.T) {
	engine := NewRuleEngine(100, 2)

	rule := NewRule("Test Rule", "A test rule")
	engine.AddRule(rule)

	engine.RemoveRule(rule.ID)

	retrieved := engine.GetRule(rule.ID)
	assert.Nil(t, retrieved)
}

// TestRuleEvaluation tests rule evaluation logic
func TestRuleEvaluation(t *testing.T) {
	engine := NewRuleEngine(100, 2)

	rule := NewRule("Buy on Dip", "Buy when price falls below 150")
	rule.Conditions = []Condition{
		{
			Field:    "price",
			Operator: "less_than",
			Value:    150.0,
		},
	}
	rule.Active = true
	engine.AddRule(rule)

	// Test event that should NOT trigger the rule
	event1 := NewPriceEvent("AAPL", 160.0, 1000000)
	assert.False(t, engine.evaluateRule(rule, event1))

	// Test event that SHOULD trigger the rule
	event2 := NewPriceEvent("AAPL", 145.0, 1000000)
	assert.True(t, engine.evaluateRule(rule, event2))
}

// TestBacktestRun tests running a backtest
func TestBacktestRun(t *testing.T) {
	engine := NewRuleEngine(100, 2)
	bt := NewBacktester(engine)

	// Create historical data
	startDate := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	endDate := time.Date(2023, 1, 10, 0, 0, 0, 0, time.UTC)

	events := make([]PriceEvent, 0)
	price := 100.0
	currentTime := startDate

	for currentTime.Before(endDate) {
		event := PriceEvent{
			ID:        "",
			Symbol:    "AAPL",
			Price:     price,
			Volume:    1000000,
			Timestamp: currentTime,
		}
		events = append(events, event)

		price = price * (0.98 + 0.04)
		currentTime = currentTime.Add(24 * time.Hour)
	}

	bt.AddHistoricalData("AAPL", events)

	// Create rule
	rule := NewRule("Simple Rule", "Buy when price < 110")
	rule.Conditions = []Condition{
		{
			Field:    "price",
			Operator: "less_than",
			Value:    110.0,
		},
	}
	rule.Actions = []Action{
		{
			Type:   "buy",
			Assets: []string{"AAPL"},
			Params: map[string]interface{}{
				"quantity": 1.0,
			},
		},
	}

	// Run backtest
	result := bt.Run([]*Rule{rule}, startDate, endDate, 10000.0)

	require.NotNil(t, result)
	assert.Equal(t, "AAPL", result.TradeHistory[0].Trade.Symbol)
	assert.Greater(t, result.Trades, 0)
}

// TestBacktestMetrics tests backtest metrics calculation
func TestBacktestMetrics(t *testing.T) {
	profitLosses := []float64{100, 50, -30, 200, -50}

	sharpe := calculateSharpeRatio(profitLosses)
	assert.Greater(t, sharpe, 0.0)

	maxDD := calculateMaxDrawdown(profitLosses)
	assert.Greater(t, maxDD, 0.0)
}

// TestConditionEvaluation tests condition evaluation
func TestConditionEvaluation(t *testing.T) {
	engine := NewRuleEngine(100, 2)

	// Test price > condition
	cond1 := Condition{
		Field:    "price",
		Operator: "greater_than",
		Value:    150.0,
	}
	event1 := NewPriceEvent("AAPL", 160.0, 1000000)
	assert.True(t, engine.evaluateCondition(cond1, event1))

	event2 := NewPriceEvent("AAPL", 140.0, 1000000)
	assert.False(t, engine.evaluateCondition(cond1, event2))

	// Test price < condition
	cond2 := Condition{
		Field:    "price",
		Operator: "less_than",
		Value:    150.0,
	}
	assert.True(t, engine.evaluateCondition(cond2, event2))
	assert.False(t, engine.evaluateCondition(cond2, event1))

	// Test volume condition
	cond3 := Condition{
		Field:    "volume",
		Operator: "greater_than",
		Value:    int64(500000),
	}
	assert.True(t, engine.evaluateCondition(cond3, event1))
}

// TestTradeExecution tests trade creation and execution
func TestTradeExecution(t *testing.T) {
	engine := NewRuleEngine(100, 1)
	engine.Start()
	defer engine.Stop()

	// Create and add a rule
	rule := NewRule("Test Rule", "Test")
	rule.Conditions = []Condition{
		{
			Field:    "price",
			Operator: "less_than",
			Value:    150.0,
		},
	}
	rule.Actions = []Action{
		{
			Type:   "buy",
			Assets: []string{"AAPL"},
			Params: map[string]interface{}{
				"quantity": 10.0,
			},
		},
	}
	rule.Active = true
	engine.AddRule(rule)

	// Process event that triggers rule
	event := NewPriceEvent("AAPL", 140.0, 1000000)
	engine.ProcessPriceEvent(event)

	// Wait for processing
	time.Sleep(500 * time.Millisecond)

	// Check trades
	trades := engine.GetExecutedTrades()
	require.Greater(t, len(trades), 0)
	assert.Equal(t, "AAPL", trades[0].Symbol)
	assert.Equal(t, "buy", trades[0].Side)
	assert.Equal(t, "executed", trades[0].Status)
}

// BenchmarkRuleEvaluation benchmarks rule evaluation
func BenchmarkRuleEvaluation(b *testing.B) {
	engine := NewRuleEngine(1000, 4)

	rule := NewRule("Bench Rule", "Benchmark")
	rule.Conditions = []Condition{
		{
			Field:    "price",
			Operator: "greater_than",
			Value:    100.0,
		},
	}

	event := NewPriceEvent("AAPL", 150.0, 1000000)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		engine.evaluateRule(rule, event)
	}
}

// BenchmarkEventProcessing benchmarks event processing throughput
func BenchmarkEventProcessing(b *testing.B) {
	engine := NewRuleEngine(10000, 4)
	engine.Start()
	defer engine.Stop()

	rule := NewRule("Bench", "Benchmark")
	rule.Active = true
	engine.AddRule(rule)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		event := NewPriceEvent("AAPL", 100.0+float64(i%100), int64(1000000))
		engine.ProcessPriceEvent(event)
	}

	// Wait for processing
	time.Sleep(time.Second)
}
