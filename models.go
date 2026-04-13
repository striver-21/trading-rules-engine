package main

import (
	"time"

	"github.com/google/uuid"
)

// Rule defines a trading rule that triggers trades based on conditions
type Rule struct {
	ID          string
	Name        string
	Description string
	Conditions  []Condition
	Actions     []Action
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Condition represents a condition that must be met for a rule to trigger
type Condition struct {
	Field    string        // e.g., "price", "rsi", "volume"
	Operator string        // e.g., "greater_than", "less_than", "equal", "between"
	Value    interface{}   // Value or threshold to compare against
	Duration time.Duration // Optional: time window for the condition
}

// Action represents an action to take when a rule triggers
type Action struct {
	Type   string                 // e.g., "buy", "sell", "alert"
	Assets []string               // Symbols to apply this action to
	Params map[string]interface{} // Additional parameters (quantity, limit_price, etc.)
}

// PriceEvent represents a price update event for an asset
type PriceEvent struct {
	ID        string
	Symbol    string
	Price     float64
	Volume    int64
	Timestamp time.Time
}

// Trade represents a completed or pending trade
type Trade struct {
	ID         string
	RuleID     string
	Symbol     string
	Side       string // "buy" or "sell"
	Quantity   float64
	Price      float64
	Status     string // "pending", "executed", "failed"
	CreatedAt  time.Time
	ExecutedAt *time.Time
	Error      string
}

// TradeWithMetrics includes trade data and evaluation metrics
type TradeWithMetrics struct {
	Trade       Trade
	EntryPrice  float64
	ExitPrice   float64
	ProfitLoss  float64
	Duration    time.Duration
	RuleMatched string
}

// BacktestResult represents the result of a backtest
type BacktestResult struct {
	ID                 string
	StartDate          time.Time
	EndDate            time.Time
	InitialCapital     float64
	FinalCapital       float64
	TotalReturn        float64
	TotalReturnPercent float64
	Trades             int
	WinningTrades      int
	LosingTrades       int
	WinRate            float64
	MaxDrawdown        float64
	SharpeRatio        float64
	TradeHistory       []TradeWithMetrics
	CompletedAt        time.Time
}

// NewRule creates a new rule with a UUID
func NewRule(name, description string) *Rule {
	return &Rule{
		ID:          uuid.New().String(),
		Name:        name,
		Description: description,
		Conditions:  []Condition{},
		Actions:     []Action{},
		Active:      false,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
}

// NewPriceEvent creates a new price event
func NewPriceEvent(symbol string, price float64, volume int64) *PriceEvent {
	return &PriceEvent{
		ID:        uuid.New().String(),
		Symbol:    symbol,
		Price:     price,
		Volume:    volume,
		Timestamp: time.Now(),
	}
}

// NewTrade creates a new trade
func NewTrade(ruleID, symbol, side string, quantity, price float64) *Trade {
	return &Trade{
		ID:        uuid.New().String(),
		RuleID:    ruleID,
		Symbol:    symbol,
		Side:      side,
		Quantity:  quantity,
		Price:     price,
		Status:    "pending",
		CreatedAt: time.Now(),
	}
}

// NewBacktestResult creates a new backtest result
func NewBacktestResult(startDate, endDate time.Time, initialCapital float64) *BacktestResult {
	return &BacktestResult{
		ID:             uuid.New().String(),
		StartDate:      startDate,
		EndDate:        endDate,
		InitialCapital: initialCapital,
		FinalCapital:   initialCapital,
		TradeHistory:   []TradeWithMetrics{},
	}
}
