// Package backtest replays historical price events through a set of rules
// synchronously and reports P&L, drawdown and Sharpe ratio.
//
// The simulation model is deliberately simple and is spelled out here so the
// numbers can be interpreted honestly:
//
//   - Long-only, at most one open position per symbol. A buy signal while
//     already long, a sell signal while flat, and a buy that cash cannot cover
//     are ignored and counted.
//   - Fills happen at the close price of the event with no slippage or
//     commission.
//   - A sell closes min(signal quantity, position quantity) and produces one
//     round trip with realized P&L.
//   - Equity is marked to market at the last seen close after every event.
//     Returns, drawdown and Sharpe are computed from that equity curve.
//   - Rules are evaluated in file order; events in (timestamp, symbol) order.
package backtest

import (
	"errors"
	"fmt"
	"time"

	"github.com/striver-21/trading-rules-engine/internal/marketdata"
	"github.com/striver-21/trading-rules-engine/internal/rules"
)

// Config controls a backtest run.
type Config struct {
	InitialCapital float64
	// PeriodsPerYear is used to annualize the Sharpe ratio. 252 (trading days)
	// is the default and is correct for daily bars.
	PeriodsPerYear int
	// MaxHistory bounds the number of closes retained per symbol for
	// indicator conditions. Default 200.
	MaxHistory int
}

func (c Config) withDefaults() Config {
	if c.PeriodsPerYear <= 0 {
		c.PeriodsPerYear = 252
	}
	if c.MaxHistory <= 0 {
		c.MaxHistory = 200
	}
	return c
}

// Fill is one executed order.
type Fill struct {
	Time     time.Time  `json:"time"`
	Rule     string     `json:"rule"`
	Symbol   string     `json:"symbol"`
	Side     rules.Side `json:"side"`
	Quantity float64    `json:"quantity"`
	Price    float64    `json:"price"`
}

// RoundTrip is a buy matched with the sell that closed (part of) it.
type RoundTrip struct {
	Symbol     string    `json:"symbol"`
	EntryTime  time.Time `json:"entry_time"`
	ExitTime   time.Time `json:"exit_time"`
	EntryRule  string    `json:"entry_rule"`
	ExitRule   string    `json:"exit_rule"`
	Quantity   float64   `json:"quantity"`
	EntryPrice float64   `json:"entry_price"`
	ExitPrice  float64   `json:"exit_price"`
	PnL        float64   `json:"pnl"`
}

// EquityPoint is the marked-to-market account value after the last event at
// Time.
type EquityPoint struct {
	Time   time.Time `json:"time"`
	Equity float64   `json:"equity"`
}

// Result is the outcome of a run.
type Result struct {
	Start          time.Time `json:"start"`
	End            time.Time `json:"end"`
	Events         int       `json:"events"`
	Symbols        int       `json:"symbols"`
	Rules          int       `json:"rules"`
	InitialCapital float64   `json:"initial_capital"`
	FinalEquity    float64   `json:"final_equity"`
	TotalReturn    float64   `json:"total_return"`
	TotalReturnPct float64   `json:"total_return_pct"`

	Fills      []Fill      `json:"fills"`
	RoundTrips []RoundTrip `json:"round_trips"`
	Winning    int         `json:"winning"`
	Losing     int         `json:"losing"`
	WinRatePct float64     `json:"win_rate_pct"` // winning / round trips; 0 when there are none

	OpenPositions     int `json:"open_positions"`
	IgnoredInPosition int `json:"ignored_in_position"` // buy while already long
	IgnoredFlat       int `json:"ignored_flat"`        // sell while flat
	IgnoredNoCash     int `json:"ignored_no_cash"`     // buy exceeding cash

	MaxDrawdown    float64       `json:"max_drawdown"`
	MaxDrawdownPct float64       `json:"max_drawdown_pct"`
	Sharpe         float64       `json:"sharpe"` // annualized, risk-free rate 0
	PeriodsPerYear int           `json:"periods_per_year"`
	Equity         []EquityPoint `json:"equity"`
}

type position struct {
	quantity   float64
	entryPrice float64
	entryTime  time.Time
	entryRule  string
}

// Run executes the backtest. It mutates neither rs nor events.
func Run(cfg Config, rs []rules.Rule, events []rules.PriceEvent) (*Result, error) {
	cfg = cfg.withDefaults()
	if cfg.InitialCapital <= 0 {
		return nil, fmt.Errorf("initial capital must be > 0, got %g", cfg.InitialCapital)
	}
	if len(events) == 0 {
		return nil, errors.New("no price events")
	}
	active := make([]*rules.Rule, 0, len(rs))
	for i := range rs {
		if err := rs[i].Validate(); err != nil {
			return nil, err
		}
		if rs[i].Enabled {
			active = append(active, &rs[i])
		}
	}
	if len(active) == 0 {
		return nil, errors.New("no enabled rules")
	}

	ordered := make([]rules.PriceEvent, len(events))
	copy(ordered, events)
	marketdata.SortEvents(ordered)

	res := &Result{
		Start:          ordered[0].Timestamp,
		End:            ordered[len(ordered)-1].Timestamp,
		Events:         len(ordered),
		Rules:          len(active),
		InitialCapital: cfg.InitialCapital,
		PeriodsPerYear: cfg.PeriodsPerYear,
	}

	cash := cfg.InitialCapital
	history := make(map[string]rules.Series)
	lastPrice := make(map[string]float64)
	positions := make(map[string]*position)

	for _, ev := range ordered {
		hist := history[ev.Symbol]
		hist = append(hist, ev.Price)
		if len(hist) > cfg.MaxHistory {
			hist = hist[len(hist)-cfg.MaxHistory:]
		}
		history[ev.Symbol] = hist
		lastPrice[ev.Symbol] = ev.Price

		for _, r := range active {
			if !r.Matches(ev, hist) {
				continue
			}
			switch r.Action.Side {
			case rules.Buy:
				if _, open := positions[ev.Symbol]; open {
					res.IgnoredInPosition++
					continue
				}
				cost := r.Action.Quantity * ev.Price
				if cost > cash {
					res.IgnoredNoCash++
					continue
				}
				cash -= cost
				positions[ev.Symbol] = &position{
					quantity:   r.Action.Quantity,
					entryPrice: ev.Price,
					entryTime:  ev.Timestamp,
					entryRule:  r.Name,
				}
				res.Fills = append(res.Fills, Fill{
					Time: ev.Timestamp, Rule: r.Name, Symbol: ev.Symbol,
					Side: rules.Buy, Quantity: r.Action.Quantity, Price: ev.Price,
				})
			case rules.Sell:
				pos, open := positions[ev.Symbol]
				if !open {
					res.IgnoredFlat++
					continue
				}
				qty := min(r.Action.Quantity, pos.quantity)
				cash += qty * ev.Price
				res.RoundTrips = append(res.RoundTrips, RoundTrip{
					Symbol: ev.Symbol, EntryTime: pos.entryTime, ExitTime: ev.Timestamp,
					EntryRule: pos.entryRule, ExitRule: r.Name, Quantity: qty,
					EntryPrice: pos.entryPrice, ExitPrice: ev.Price,
					PnL: (ev.Price - pos.entryPrice) * qty,
				})
				res.Fills = append(res.Fills, Fill{
					Time: ev.Timestamp, Rule: r.Name, Symbol: ev.Symbol,
					Side: rules.Sell, Quantity: qty, Price: ev.Price,
				})
				pos.quantity -= qty
				if pos.quantity <= 0 {
					delete(positions, ev.Symbol)
				}
			}
		}

		equity := cash
		for sym, pos := range positions {
			equity += pos.quantity * lastPrice[sym]
		}
		pt := EquityPoint{Time: ev.Timestamp, Equity: equity}
		if n := len(res.Equity); n > 0 && res.Equity[n-1].Time.Equal(ev.Timestamp) {
			res.Equity[n-1] = pt
		} else {
			res.Equity = append(res.Equity, pt)
		}
	}

	res.Symbols = len(lastPrice)
	res.OpenPositions = len(positions)
	res.FinalEquity = res.Equity[len(res.Equity)-1].Equity
	res.TotalReturn = res.FinalEquity - res.InitialCapital
	res.TotalReturnPct = res.TotalReturn / res.InitialCapital * 100

	for _, rt := range res.RoundTrips {
		switch {
		case rt.PnL > 0:
			res.Winning++
		case rt.PnL < 0:
			res.Losing++
		}
	}
	if n := len(res.RoundTrips); n > 0 {
		res.WinRatePct = float64(res.Winning) / float64(n) * 100
	}

	curve := make([]float64, len(res.Equity))
	for i, p := range res.Equity {
		curve[i] = p.Equity
	}
	res.MaxDrawdown, res.MaxDrawdownPct = MaxDrawdown(curve)
	res.Sharpe = Sharpe(Returns(curve), cfg.PeriodsPerYear)
	return res, nil
}
