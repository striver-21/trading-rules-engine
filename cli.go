package main

import (
	"flag"
	"fmt"
	"log"
	"strings"
	"time"
)

// CLIFlags holds parsed command-line arguments
type CLIFlags struct {
	Command        string
	RuleName       string
	RuleDesc       string
	Symbol         string
	Operation      string // create, list, activate, deactivate, delete
	BacktestStart  string
	BacktestEnd    string
	BacktestSymbol string
	BacktestPrice  float64
	ShowMetrics    bool
}

// ParseFlags parses command-line arguments
func ParseFlags() *CLIFlags {
	flags := &CLIFlags{}

	flag.StringVar(&flags.Command, "cmd", "help", "Command: create-rule, list-rules, activate, deactivate, delete-rule, backtest, help")
	flag.StringVar(&flags.RuleName, "name", "", "Rule name")
	flag.StringVar(&flags.RuleDesc, "desc", "", "Rule description")
	flag.StringVar(&flags.Symbol, "symbol", "", "Asset symbol (e.g., AAPL)")
	flag.StringVar(&flags.Operation, "op", "", "Operation type: buy, sell")
	flag.StringVar(&flags.BacktestStart, "start", "", "Backtest start date (YYYY-MM-DD)")
	flag.StringVar(&flags.BacktestEnd, "end", "", "Backtest end date (YYYY-MM-DD)")
	flag.StringVar(&flags.BacktestSymbol, "bt-symbol", "AAPL", "Symbol for backtest")
	flag.Float64Var(&flags.BacktestPrice, "bt-price", 0, "Price threshold for backtest rule")
	flag.BoolVar(&flags.ShowMetrics, "metrics", false, "Show metrics during run")

	flag.Parse()
	return flags
}

// ExecuteCommand executes the specified CLI command
func ExecuteCommand(flags *CLIFlags, engine *RuleEngine) {
	switch strings.ToLower(flags.Command) {
	case "create-rule":
		createRuleCommand(flags, engine)
	case "list-rules":
		listRulesCommand(engine)
	case "activate":
		activateRuleCommand(flags, engine)
	case "deactivate":
		deactivateRuleCommand(flags, engine)
	case "delete-rule":
		deleteRuleCommand(flags, engine)
	case "backtest":
		backtestCommand(flags, engine)
	case "help", "":
		showHelp()
	default:
		fmt.Println("Unknown command:", flags.Command)
		showHelp()
	}
}

// createRuleCommand creates a new rule
func createRuleCommand(flags *CLIFlags, engine *RuleEngine) {
	if flags.RuleName == "" || flags.Symbol == "" || flags.Operation == "" {
		fmt.Println("Error: create-rule requires -name, -symbol, and -op flags")
		return
	}

	rule := NewRule(flags.RuleName, flags.RuleDesc)
	rule.Conditions = []Condition{
		{
			Field:    "price",
			Operator: "greater_than",
			Value:    100.0,
		},
	}

	rule.Actions = []Action{
		{
			Type:   flags.Operation,
			Assets: []string{flags.Symbol},
			Params: map[string]interface{}{
				"quantity": 1.0,
			},
		},
	}

	engine.AddRule(rule)
	fmt.Printf("Rule created: %s (ID: %s)\n", rule.Name, rule.ID)
}

// listRulesCommand lists all rules
func listRulesCommand(engine *RuleEngine) {
	rules := engine.ListRules()
	if len(rules) == 0 {
		fmt.Println("No rules found")
		return
	}

	fmt.Printf("\n%-36s %-20s %-10s %-30s\n", "ID", "Name", "Active", "Description")
	fmt.Println(strings.Repeat("-", 96))

	for _, rule := range rules {
		active := "No"
		if rule.Active {
			active = "Yes"
		}
		fmt.Printf("%-36s %-20s %-10s %-30s\n", rule.ID, rule.Name, active, rule.Description)
	}
	fmt.Println()
}

// activateRuleCommand activates a rule
func activateRuleCommand(flags *CLIFlags, engine *RuleEngine) {
	if flags.RuleName == "" {
		fmt.Println("Error: activate requires -name flag")
		return
	}

	rules := engine.ListRules()
	for _, rule := range rules {
		if rule.Name == flags.RuleName {
			rule.Active = true
			fmt.Printf("Rule activated: %s\n", rule.Name)
			return
		}
	}

	fmt.Printf("Rule not found: %s\n", flags.RuleName)
}

// deactivateRuleCommand deactivates a rule
func deactivateRuleCommand(flags *CLIFlags, engine *RuleEngine) {
	if flags.RuleName == "" {
		fmt.Println("Error: deactivate requires -name flag")
		return
	}

	rules := engine.ListRules()
	for _, rule := range rules {
		if rule.Name == flags.RuleName {
			rule.Active = false
			fmt.Printf("Rule deactivated: %s\n", rule.Name)
			return
		}
	}

	fmt.Printf("Rule not found: %s\n", flags.RuleName)
}

// deleteRuleCommand deletes a rule
func deleteRuleCommand(flags *CLIFlags, engine *RuleEngine) {
	if flags.RuleName == "" {
		fmt.Println("Error: delete-rule requires -name flag")
		return
	}

	rules := engine.ListRules()
	for _, rule := range rules {
		if rule.Name == flags.RuleName {
			engine.RemoveRule(rule.ID)
			fmt.Printf("Rule deleted: %s\n", rule.Name)
			return
		}
	}

	fmt.Printf("Rule not found: %s\n", flags.RuleName)
}

// backtestCommand runs a backtest
func backtestCommand(flags *CLIFlags, engine *RuleEngine) {
	if flags.BacktestStart == "" || flags.BacktestEnd == "" {
		fmt.Println("Error: backtest requires -start and -end flags (YYYY-MM-DD)")
		return
	}

	// Parse dates
	startDate, err := time.Parse("2006-01-02", flags.BacktestStart)
	if err != nil {
		fmt.Printf("Error parsing start date: %v\n", err)
		return
	}

	endDate, err := time.Parse("2006-01-02", flags.BacktestEnd)
	if err != nil {
		fmt.Printf("Error parsing end date: %v\n", err)
		return
	}

	// Create a test rule
	rule := NewRule("Backtest Rule", "Automatic backtest rule")
	rule.Active = true
	rule.Conditions = []Condition{
		{
			Field:    "price",
			Operator: "less_than",
			Value:    flags.BacktestPrice,
		},
	}
	rule.Actions = []Action{
		{
			Type:   "buy",
			Assets: []string{flags.BacktestSymbol},
			Params: map[string]interface{}{
				"quantity": 10.0,
			},
		},
	}

	// Run backtest
	bt := NewBacktester(engine)

	// Generate historical data for demonstration
	generateHistoricalData(bt, flags.BacktestSymbol, startDate, endDate)

	result := bt.Run([]*Rule{rule}, startDate, endDate, 10000.0)

	// Print results
	printBacktestResults(result)
}

// generateHistoricalData generates mock historical price data
func generateHistoricalData(bt *Backtester, symbol string, startDate, endDate time.Time) {
	events := make([]PriceEvent, 0)
	price := 100.0
	currentTime := startDate

	for currentTime.Before(endDate) {
		// Simulate price movement
		price = price * (0.98 + (0.04 * float64(currentTime.Day()%10) / 10))

		event := PriceEvent{
			ID:        "",
			Symbol:    symbol,
			Price:     price,
			Volume:    1000000,
			Timestamp: currentTime,
		}

		events = append(events, event)
		currentTime = currentTime.Add(24 * time.Hour)
	}

	bt.AddHistoricalData(symbol, events)
	log.Printf("Generated %d historical events", len(events))
}

// printBacktestResults prints backtest results in a formatted way
func printBacktestResults(result *BacktestResult) {
	fmt.Println("\n" + strings.Repeat("=", 60))
	fmt.Println("BACKTEST RESULTS")
	fmt.Println(strings.Repeat("=", 60))

	fmt.Printf("Period: %s to %s\n", result.StartDate.Format("2006-01-02"), result.EndDate.Format("2006-01-02"))
	fmt.Printf("Initial Capital: $%.2f\n", result.InitialCapital)
	fmt.Printf("Final Capital: $%.2f\n", result.FinalCapital)
	fmt.Printf("Total Return: $%.2f (%.2f%%)\n", result.TotalReturn, result.TotalReturnPercent)

	fmt.Printf("\nTrade Statistics:\n")
	fmt.Printf("  Total Trades: %d\n", result.Trades)
	fmt.Printf("  Winning Trades: %d\n", result.WinningTrades)
	fmt.Printf("  Losing Trades: %d\n", result.LosingTrades)
	fmt.Printf("  Win Rate: %.2f%%\n", result.WinRate)

	fmt.Printf("\nRisk Metrics:\n")
	fmt.Printf("  Max Drawdown: $%.2f\n", result.MaxDrawdown)
	fmt.Printf("  Sharpe Ratio: %.4f\n", result.SharpeRatio)

	fmt.Println(strings.Repeat("=", 60) + "\n")
}

// showHelp displays help information
func showHelp() {
	fmt.Println("\nTrading Rules Engine CLI")
	fmt.Println(strings.Repeat("=", 60))
	fmt.Println("\nUsage: trading-engine [command] [flags]")

	fmt.Println("\nCommands:")
	fmt.Println("  create-rule    Create a new trading rule")
	fmt.Println("  list-rules     List all rules")
	fmt.Println("  activate       Activate a rule by name")
	fmt.Println("  deactivate     Deactivate a rule by name")
	fmt.Println("  delete-rule    Delete a rule by name")
	fmt.Println("  backtest       Run a backtest with historical data")
	fmt.Println("  help           Show this help message")

	fmt.Println("\nFlags:")
	fmt.Println("  -cmd string         Command to execute")
	fmt.Println("  -name string        Rule name")
	fmt.Println("  -desc string        Rule description")
	fmt.Println("  -symbol string      Asset symbol (e.g., AAPL)")
	fmt.Println("  -op string          Operation: buy, sell")
	fmt.Println("  -start string       Backtest start date (YYYY-MM-DD)")
	fmt.Println("  -end string         Backtest end date (YYYY-MM-DD)")
	fmt.Println("  -bt-symbol string   Symbol for backtest (default: AAPL)")
	fmt.Println("  -bt-price float     Price threshold for backtest rule")
	fmt.Println("  -metrics            Show metrics during execution")

	fmt.Println("\nExamples:")
	fmt.Println("  trading-engine -cmd create-rule -name \"Buy Low\" -symbol AAPL -op buy")
	fmt.Println("  trading-engine -cmd list-rules")
	fmt.Println("  trading-engine -cmd activate -name \"Buy Low\"")
	fmt.Println("  trading-engine -cmd backtest -start 2023-01-01 -end 2023-12-31 -bt-symbol AAPL -bt-price 120")
	fmt.Println()
}
