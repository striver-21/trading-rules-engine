// Package rules defines the data model for the trading rules engine: price
// events, the Condition interface and its implementations, rules, and a strict
// JSON loader for rule files.
package rules

import (
	"fmt"
	"time"
)

// PriceEvent is one bar (or tick) for a symbol. Price is the closing/last
// price; Open, High and Low are optional and are zero for tick data.
type PriceEvent struct {
	Symbol    string
	Timestamp time.Time
	Open      float64
	High      float64
	Low       float64
	Price     float64
	Volume    int64
}

// Series is a window of recent closing prices for one symbol, oldest first,
// including the price of the event currently being evaluated.
type Series []float64

// SMA returns the simple moving average of the last period values. ok is false
// when fewer than period values are available.
func (s Series) SMA(period int) (avg float64, ok bool) {
	if period <= 0 || len(s) < period {
		return 0, false
	}
	var sum float64
	for _, v := range s[len(s)-period:] {
		sum += v
	}
	return sum / float64(period), true
}

// Field selects a numeric attribute of a PriceEvent.
type Field string

// Supported fields.
const (
	FieldPrice  Field = "price"
	FieldOpen   Field = "open"
	FieldHigh   Field = "high"
	FieldLow    Field = "low"
	FieldVolume Field = "volume"
)

// ParseField validates a field name. "close" is accepted as an alias of "price".
func ParseField(s string) (Field, error) {
	switch Field(s) {
	case FieldPrice, FieldOpen, FieldHigh, FieldLow, FieldVolume:
		return Field(s), nil
	case "close":
		return FieldPrice, nil
	}
	return "", fmt.Errorf("unknown field %q (want price, open, high, low or volume)", s)
}

// Get extracts the field value from the event as a float64.
func (f Field) Get(ev PriceEvent) float64 {
	switch f {
	case FieldOpen:
		return ev.Open
	case FieldHigh:
		return ev.High
	case FieldLow:
		return ev.Low
	case FieldVolume:
		return float64(ev.Volume)
	default:
		return ev.Price
	}
}
