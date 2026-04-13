package main

import (
	"log"
	"sync"
	"time"
)

// RuleEngine processes events and evaluates rules
type RuleEngine struct {
	rules          map[string]*Rule
	priceEvents    chan *PriceEvent
	trades         chan *Trade
	executedTrades []Trade
	mu             sync.RWMutex
	stopped        bool
	eventBuffer    int
	workerCount    int
}

// NewRuleEngine creates a new rule engine
func NewRuleEngine(eventBuffer int, workerCount int) *RuleEngine {
	return &RuleEngine{
		rules:          make(map[string]*Rule),
		priceEvents:    make(chan *PriceEvent, eventBuffer),
		trades:         make(chan *Trade, eventBuffer),
		executedTrades: make([]Trade, 0),
		eventBuffer:    eventBuffer,
		workerCount:    workerCount,
	}
}

// AddRule adds a new rule to the engine
func (re *RuleEngine) AddRule(rule *Rule) {
	re.mu.Lock()
	defer re.mu.Unlock()
	re.rules[rule.ID] = rule
	log.Printf("Rule added: %s", rule.Name)
}

// RemoveRule removes a rule from the engine
func (re *RuleEngine) RemoveRule(ruleID string) {
	re.mu.Lock()
	defer re.mu.Unlock()
	delete(re.rules, ruleID)
	log.Printf("Rule removed: %s", ruleID)
}

// GetRule retrieves a rule by ID
func (re *RuleEngine) GetRule(ruleID string) *Rule {
	re.mu.RLock()
	defer re.mu.RUnlock()
	return re.rules[ruleID]
}

// ListRules returns all rules
func (re *RuleEngine) ListRules() []*Rule {
	re.mu.RLock()
	defer re.mu.RUnlock()
	rules := make([]*Rule, 0, len(re.rules))
	for _, rule := range re.rules {
		rules = append(rules, rule)
	}
	return rules
}

// Start starts the rule engine and begins processing events
func (re *RuleEngine) Start() {
	re.mu.Lock()
	if re.stopped {
		re.stopped = false
	}
	re.mu.Unlock()

	log.Printf("Starting rule engine with %d workers", re.workerCount)

	// Start worker goroutines for processing price events
	for i := 0; i < re.workerCount; i++ {
		go re.eventProcessor()
	}

	// Start trade executor
	go re.tradeExecutor()
}

// Stop stops the rule engine
func (re *RuleEngine) Stop() {
	re.mu.Lock()
	re.stopped = true
	re.mu.Unlock()

	close(re.priceEvents)
	close(re.trades)
	log.Println("Rule engine stopped")
}

// ProcessPriceEvent processes a price event
func (re *RuleEngine) ProcessPriceEvent(event *PriceEvent) {
	re.mu.RLock()
	stopped := re.stopped
	re.mu.RUnlock()

	if stopped {
		log.Println("Engine is stopped, ignoring event")
		return
	}

	select {
	case re.priceEvents <- event:
		metricsPriceEventsProcessed.Inc()
	default:
		log.Println("Price event buffer full, event dropped")
		metricsEventDropped.Inc()
	}
}

// eventProcessor is a worker that processes price events and evaluates rules
func (re *RuleEngine) eventProcessor() {
	for event := range re.priceEvents {
		if event == nil {
			break
		}

		start := time.Now()

		// Get active rules (with RLock to avoid deadlock)
		re.mu.RLock()
		rulesSnapshot := make([]*Rule, 0, len(re.rules))
		for _, rule := range re.rules {
			if rule.Active {
				rulesSnapshot = append(rulesSnapshot, rule)
			}
		}
		re.mu.RUnlock()

		// Evaluate each rule against the event
		for _, rule := range rulesSnapshot {
			if re.evaluateRule(rule, event) {
				re.executeRuleActions(rule, event)
			}
		}

		// Record processing time
		metricsEventProcessTime.Observe(time.Since(start).Seconds())
	}
}

// evaluateRule checks if a rule's conditions are met
func (re *RuleEngine) evaluateRule(rule *Rule, event *PriceEvent) bool {
	for _, condition := range rule.Conditions {
		if !re.evaluateCondition(condition, event) {
			return false
		}
	}
	return len(rule.Conditions) > 0
}

// evaluateCondition checks a single condition against a price event
func (re *RuleEngine) evaluateCondition(cond Condition, event *PriceEvent) bool {
	switch cond.Field {
	case "price":
		if price, ok := cond.Value.(float64); ok {
			switch cond.Operator {
			case "greater_than":
				return event.Price > price
			case "less_than":
				return event.Price < price
			case "equal":
				return event.Price == price
			}
		}
	case "volume":
		if vol, ok := cond.Value.(int64); ok {
			return event.Volume > vol
		}
	}
	return false
}

// executeRuleActions executes the actions defined in a rule
func (re *RuleEngine) executeRuleActions(rule *Rule, event *PriceEvent) {
	for _, action := range rule.Actions {
		for _, symbol := range action.Assets {
			if symbol == event.Symbol {
				re.createTrade(rule, action, event)
			}
		}
	}
}

// createTrade creates a trade based on rule action
func (re *RuleEngine) createTrade(rule *Rule, action Action, event *PriceEvent) {
	quantity := 1.0
	if q, ok := action.Params["quantity"].(float64); ok {
		quantity = q
	}

	trade := NewTrade(rule.ID, event.Symbol, action.Type, quantity, event.Price)
	metricsTradesGenerated.Inc()

	select {
	case re.trades <- trade:
	default:
		log.Println("Trade buffer full, trade dropped")
		metricsEventDropped.Inc()
	}
}

// tradeExecutor processes trades from the trade channel
func (re *RuleEngine) tradeExecutor() {
	for trade := range re.trades {
		if trade == nil {
			break
		}

		start := time.Now()

		// Simulate trade execution
		trade.Status = "executed"
		now := time.Now()
		trade.ExecutedAt = &now

		re.mu.Lock()
		re.executedTrades = append(re.executedTrades, *trade)
		re.mu.Unlock()

		metricsTradesExecuted.Inc()
		metricsTradeExecutionTime.Observe(time.Since(start).Seconds())

		log.Printf("Trade executed: %s %s %.2f @ %.2f", trade.Side, trade.Symbol, trade.Quantity, trade.Price)
	}
}

// GetExecutedTrades returns all executed trades
func (re *RuleEngine) GetExecutedTrades() []Trade {
	re.mu.RLock()
	defer re.mu.RUnlock()

	trades := make([]Trade, len(re.executedTrades))
	copy(trades, re.executedTrades)
	return trades
}
