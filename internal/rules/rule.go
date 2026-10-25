package rules

import (
	"fmt"
	"slices"
)

// Side is the direction of a trade.
type Side string

// Trade sides.
const (
	Buy  Side = "buy"
	Sell Side = "sell"
)

// Action is what a rule does when it fires.
type Action struct {
	Side     Side
	Quantity float64
}

// Rule pairs a condition with an action for a set of symbols. Rules are
// immutable once loaded; activation state is tracked by the engine, not here.
type Rule struct {
	Name        string
	Description string
	Symbols     []string // empty means "any symbol"
	Condition   Condition
	Action      Action
	Enabled     bool
}

// AppliesTo reports whether the rule is scoped to the symbol.
func (r *Rule) AppliesTo(symbol string) bool {
	return len(r.Symbols) == 0 || slices.Contains(r.Symbols, symbol)
}

// Matches reports whether the rule should fire for the event.
func (r *Rule) Matches(ev PriceEvent, hist Series) bool {
	return r.AppliesTo(ev.Symbol) && r.Condition != nil && r.Condition.Eval(ev, hist)
}

// Validate checks structural invariants that the JSON loader also enforces.
func (r *Rule) Validate() error {
	if r.Name == "" {
		return fmt.Errorf("rule has no name")
	}
	if r.Condition == nil {
		return fmt.Errorf("rule %q has no condition", r.Name)
	}
	if r.Action.Side != Buy && r.Action.Side != Sell {
		return fmt.Errorf("rule %q: side must be %q or %q, got %q", r.Name, Buy, Sell, r.Action.Side)
	}
	if r.Action.Quantity <= 0 {
		return fmt.Errorf("rule %q: quantity must be > 0", r.Name)
	}
	return nil
}
