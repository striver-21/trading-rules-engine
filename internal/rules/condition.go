package rules

import (
	"fmt"
	"strings"
)

// Condition is a predicate over a price event and the recent price history
// of its symbol. Implementations must be immutable and safe for concurrent use.
type Condition interface {
	Eval(ev PriceEvent, hist Series) bool
	String() string
}

// Op is a comparison operator.
type Op string

// Supported operators.
const (
	OpGT Op = ">"
	OpGE Op = ">="
	OpLT Op = "<"
	OpLE Op = "<="
	OpEQ Op = "=="
)

// ParseOp validates an operator string.
func ParseOp(s string) (Op, error) {
	switch Op(s) {
	case OpGT, OpGE, OpLT, OpLE, OpEQ:
		return Op(s), nil
	}
	return "", fmt.Errorf("unknown operator %q (want one of > >= < <= ==)", s)
}

// Apply evaluates "a op b". Equality on floats is exact and mainly useful for
// integer-valued fields such as volume.
func (o Op) Apply(a, b float64) bool {
	switch o {
	case OpGT:
		return a > b
	case OpGE:
		return a >= b
	case OpLT:
		return a < b
	case OpLE:
		return a <= b
	case OpEQ:
		return a == b
	}
	return false
}

// Compare is "field op value".
type Compare struct {
	Field Field
	Op    Op
	Value float64
}

// Eval implements Condition.
func (c Compare) Eval(ev PriceEvent, _ Series) bool {
	return c.Op.Apply(c.Field.Get(ev), c.Value)
}

func (c Compare) String() string {
	return fmt.Sprintf("%s %s %s", c.Field, c.Op, formatNum(c.Value))
}

// Between is "low <= field <= high" (inclusive on both ends).
type Between struct {
	Field Field
	Low   float64
	High  float64
}

// Eval implements Condition.
func (b Between) Eval(ev PriceEvent, _ Series) bool {
	v := b.Field.Get(ev)
	return v >= b.Low && v <= b.High
}

func (b Between) String() string {
	return fmt.Sprintf("%s between %s and %s", b.Field, formatNum(b.Low), formatNum(b.High))
}

// SMA compares the event price against the simple moving average of the last
// Period closes, shifted by OffsetPct percent:
//
//	price op sma(period) * (1 + offset_pct/100)
//
// It is false until Period closes have been observed for the symbol.
type SMA struct {
	Period    int
	Op        Op
	OffsetPct float64
}

// Eval implements Condition.
func (s SMA) Eval(ev PriceEvent, hist Series) bool {
	avg, ok := hist.SMA(s.Period)
	if !ok {
		return false
	}
	return s.Op.Apply(ev.Price, avg*(1+s.OffsetPct/100))
}

func (s SMA) String() string {
	if s.OffsetPct == 0 {
		return fmt.Sprintf("price %s sma(%d)", s.Op, s.Period)
	}
	return fmt.Sprintf("price %s sma(%d) %+.2f%%", s.Op, s.Period, s.OffsetPct)
}

// And is true when every child condition is true. The loader rejects an empty And.
type And []Condition

// Eval implements Condition.
func (a And) Eval(ev PriceEvent, hist Series) bool {
	for _, c := range a {
		if !c.Eval(ev, hist) {
			return false
		}
	}
	return len(a) > 0
}

func (a And) String() string { return joinConds(a, " AND ") }

// Or is true when at least one child condition is true.
type Or []Condition

// Eval implements Condition.
func (o Or) Eval(ev PriceEvent, hist Series) bool {
	for _, c := range o {
		if c.Eval(ev, hist) {
			return true
		}
	}
	return false
}

func (o Or) String() string { return joinConds(o, " OR ") }

func joinConds(cs []Condition, sep string) string {
	parts := make([]string, len(cs))
	for i, c := range cs {
		parts[i] = c.String()
	}
	return "(" + strings.Join(parts, sep) + ")"
}

func formatNum(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%g", v)
}
