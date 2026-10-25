package backtest

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/striver-21/trading-rules-engine/internal/marketdata"
	"github.com/striver-21/trading-rules-engine/internal/rules"
)

func day(d int) time.Time { return time.Date(2024, 1, d, 0, 0, 0, 0, time.UTC) }

func bar(sym string, d int, price float64) rules.PriceEvent {
	return rules.PriceEvent{Symbol: sym, Timestamp: day(d), Open: price, High: price, Low: price, Price: price, Volume: 1000}
}

func buyBelow(name, sym string, level, qty float64) rules.Rule {
	return rules.Rule{
		Name: name, Symbols: []string{sym}, Enabled: true,
		Condition: rules.Compare{Field: rules.FieldPrice, Op: rules.OpLT, Value: level},
		Action:    rules.Action{Side: rules.Buy, Quantity: qty},
	}
}

func sellAbove(name, sym string, level, qty float64) rules.Rule {
	return rules.Rule{
		Name: name, Symbols: []string{sym}, Enabled: true,
		Condition: rules.Compare{Field: rules.FieldPrice, Op: rules.OpGT, Value: level},
		Action:    rules.Action{Side: rules.Sell, Quantity: qty},
	}
}

func TestRunPairsBuysWithSells(t *testing.T) {
	events := []rules.PriceEvent{
		bar("ACME", 1, 100), // no signal
		bar("ACME", 2, 95),  // buy 10 @ 95
		bar("ACME", 3, 90),  // buy signal ignored: already long
		bar("ACME", 4, 110), // sell 10 @ 110 -> +150
		bar("ACME", 5, 112), // sell signal ignored: flat
		bar("ACME", 6, 94),  // buy 10 @ 94
		bar("ACME", 7, 93),  // buy signal ignored: already long; marked at 93
	}
	rs := []rules.Rule{
		buyBelow("buy", "ACME", 96, 10),
		sellAbove("sell", "ACME", 105, 10),
	}
	res, err := Run(Config{InitialCapital: 10_000}, rs, events)
	require.NoError(t, err)

	assert.Equal(t, 7, res.Events)
	assert.Equal(t, 1, res.Symbols)
	assert.Equal(t, 2, res.Rules)
	assert.Equal(t, day(1), res.Start)
	assert.Equal(t, day(7), res.End)

	require.Len(t, res.Fills, 3)
	assert.Equal(t, Fill{Time: day(2), Rule: "buy", Symbol: "ACME", Side: rules.Buy, Quantity: 10, Price: 95}, res.Fills[0])
	assert.Equal(t, Fill{Time: day(4), Rule: "sell", Symbol: "ACME", Side: rules.Sell, Quantity: 10, Price: 110}, res.Fills[1])
	assert.Equal(t, Fill{Time: day(6), Rule: "buy", Symbol: "ACME", Side: rules.Buy, Quantity: 10, Price: 94}, res.Fills[2])

	require.Len(t, res.RoundTrips, 1)
	assert.Equal(t, RoundTrip{
		Symbol: "ACME", EntryTime: day(2), ExitTime: day(4), EntryRule: "buy", ExitRule: "sell",
		Quantity: 10, EntryPrice: 95, ExitPrice: 110, PnL: 150,
	}, res.RoundTrips[0])
	assert.Equal(t, 1, res.Winning)
	assert.Equal(t, 0, res.Losing)
	assert.InDelta(t, 100, res.WinRatePct, 1e-12)

	assert.Equal(t, 2, res.IgnoredInPosition)
	assert.Equal(t, 1, res.IgnoredFlat)
	assert.Equal(t, 0, res.IgnoredNoCash)
	assert.Equal(t, 1, res.OpenPositions)

	// Cash 10000 - 950 + 1100 - 940 = 9210, plus 10 shares marked at 93.
	assert.InDelta(t, 9210+930, res.FinalEquity, 1e-9)
	assert.InDelta(t, 140, res.TotalReturn, 1e-9)
	assert.InDelta(t, 1.4, res.TotalReturnPct, 1e-9)

	wantEquity := []float64{10000, 10000, 9950, 10150, 10150, 10150, 10140}
	require.Len(t, res.Equity, len(wantEquity))
	for i, p := range res.Equity {
		assert.Equal(t, day(i+1), p.Time)
		assert.InDelta(t, wantEquity[i], p.Equity, 1e-9, "equity[%d]", i)
	}
	// Peak 10150 -> 10140 is the only drawdown after the 10000 -> 9950 dip.
	assert.InDelta(t, 50, res.MaxDrawdown, 1e-9)
	assert.InDelta(t, 0.5, res.MaxDrawdownPct, 1e-9)
	assert.Equal(t, 252, res.PeriodsPerYear)
	assert.NotZero(t, res.Sharpe)
}

func TestRunIsDeterministicRegardlessOfInputOrder(t *testing.T) {
	var events []rules.PriceEvent
	for d := 1; d <= 20; d++ {
		events = append(events, bar("ACME", d, 100+float64(d%7)*3), bar("ZED", d, 50-float64(d%5)*2))
	}
	rs := []rules.Rule{
		buyBelow("buy-acme", "ACME", 103, 5), sellAbove("sell-acme", "ACME", 112, 5),
		buyBelow("buy-zed", "ZED", 45, 10), sellAbove("sell-zed", "ZED", 49, 10),
	}
	sorted, err := Run(Config{InitialCapital: 5_000}, rs, events)
	require.NoError(t, err)
	require.NotEmpty(t, sorted.RoundTrips)

	shuffled := slices.Clone(events)
	slices.Reverse(shuffled)
	shuffled[3], shuffled[17] = shuffled[17], shuffled[3]
	reversed, err := Run(Config{InitialCapital: 5_000}, rs, shuffled)
	require.NoError(t, err)

	assert.Equal(t, sorted, reversed)
	assert.Equal(t, 2, sorted.Symbols)
	// Both symbols share one equity curve with one point per distinct timestamp.
	assert.Len(t, sorted.Equity, 20)
}

func TestRunRespectsCash(t *testing.T) {
	events := []rules.PriceEvent{bar("ACME", 1, 100), bar("ACME", 2, 100)}
	rs := []rules.Rule{buyBelow("buy", "ACME", 101, 1)}
	res, err := Run(Config{InitialCapital: 50}, rs, events)
	require.NoError(t, err)
	assert.Empty(t, res.Fills)
	assert.Equal(t, 2, res.IgnoredNoCash)
	assert.InDelta(t, 50, res.FinalEquity, 1e-12)
	assert.Equal(t, 0.0, res.Sharpe)
	assert.Equal(t, 0.0, res.WinRatePct)
}

func TestRunPartialClose(t *testing.T) {
	events := []rules.PriceEvent{bar("ACME", 1, 90), bar("ACME", 2, 120), bar("ACME", 3, 130)}
	rs := []rules.Rule{
		buyBelow("buy", "ACME", 100, 10),
		sellAbove("sell-some", "ACME", 110, 4),
		// Second sell rule only fires on day 3.
		sellAbove("sell-rest", "ACME", 125, 10),
	}
	res, err := Run(Config{InitialCapital: 1_000}, rs, events)
	require.NoError(t, err)
	require.Len(t, res.RoundTrips, 3)
	assert.InDelta(t, 4, res.RoundTrips[0].Quantity, 1e-12)
	assert.InDelta(t, 120, res.RoundTrips[0].PnL, 1e-12) // 4 * (120 - 90)
	assert.InDelta(t, 4, res.RoundTrips[1].Quantity, 1e-12)
	assert.InDelta(t, 160, res.RoundTrips[1].PnL, 1e-12) // 4 * (130 - 90), sell-some fires again on day 3
	assert.InDelta(t, 2, res.RoundTrips[2].Quantity, 1e-12, "sell-rest closes only what is left")
	assert.InDelta(t, 80, res.RoundTrips[2].PnL, 1e-12)
	assert.Equal(t, 0, res.OpenPositions)
	assert.InDelta(t, 1000+120+160+80, res.FinalEquity, 1e-9)
}

func TestRunSMAHistoryIsBounded(t *testing.T) {
	events := []rules.PriceEvent{}
	for d := 1; d <= 10; d++ {
		events = append(events, bar("ACME", d, 100))
	}
	rs := []rules.Rule{{
		Name: "sma", Enabled: true,
		Condition: rules.SMA{Period: 5, Op: rules.OpGE},
		Action:    rules.Action{Side: rules.Buy, Quantity: 1},
	}}
	res, err := Run(Config{InitialCapital: 1_000, MaxHistory: 3}, rs, events)
	require.NoError(t, err)
	assert.Empty(t, res.Fills, "SMA(5) can never be computed with 3 closes of history")

	res, err = Run(Config{InitialCapital: 1_000}, rs, events)
	require.NoError(t, err)
	require.Len(t, res.Fills, 1)
	assert.Equal(t, day(5), res.Fills[0].Time, "fires on the first bar with 5 closes")
}

func TestRunSkipsDisabledRulesAndRejectsBadInput(t *testing.T) {
	events := []rules.PriceEvent{bar("ACME", 1, 90)}
	enabled := buyBelow("buy", "ACME", 100, 1)
	disabled := enabled
	disabled.Name = "off"
	disabled.Enabled = false

	res, err := Run(Config{InitialCapital: 1_000}, []rules.Rule{enabled, disabled}, events)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Rules)
	assert.Len(t, res.Fills, 1)

	_, err = Run(Config{InitialCapital: 1_000}, []rules.Rule{disabled}, events)
	assert.ErrorContains(t, err, "no enabled rules")
	_, err = Run(Config{InitialCapital: 1_000}, []rules.Rule{enabled}, nil)
	assert.ErrorContains(t, err, "no price events")
	_, err = Run(Config{InitialCapital: 0}, []rules.Rule{enabled}, events)
	assert.ErrorContains(t, err, "initial capital")
	_, err = Run(Config{InitialCapital: 1}, []rules.Rule{{Name: "bad"}}, events)
	assert.ErrorContains(t, err, "no condition")
}

func TestRunDoesNotMutateInputs(t *testing.T) {
	events := []rules.PriceEvent{bar("ACME", 2, 90), bar("ACME", 1, 95)}
	before := slices.Clone(events)
	_, err := Run(Config{InitialCapital: 1_000}, []rules.Rule{buyBelow("buy", "ACME", 100, 1)}, events)
	require.NoError(t, err)
	assert.Equal(t, before, events)
}

func BenchmarkRunSampleData(b *testing.B) {
	rs, err := rules.LoadFile("../../examples/rules.json")
	if err != nil {
		b.Fatal(err)
	}
	events, err := marketdata.LoadCSV("../../examples/sample_prices.csv")
	if err != nil {
		b.Fatal(err)
	}
	cfg := Config{InitialCapital: 10_000}
	for b.Loop() {
		if _, err := Run(cfg, rs, events); err != nil {
			b.Fatal(err)
		}
	}
}
