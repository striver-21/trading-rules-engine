package rules

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validFile = `{
  "rules": [
    {
      "name": "buy-dip",
      "description": "d",
      "symbols": ["ACME"],
      "condition": {"type": "and", "conditions": [
        {"type": "sma", "period": 10, "op": "<", "offset_pct": -1.5},
        {"field": "volume", "op": ">", "value": 1000000}
      ]},
      "action": {"side": "buy", "quantity": 20}
    },
    {
      "name": "exit",
      "enabled": false,
      "condition": {"type": "or", "conditions": [
        {"type": "sma", "period": 10, "op": ">", "offset_pct": 1},
        {"type": "between", "field": "close", "low": 0, "high": 34}
      ]},
      "action": {"side": "sell", "quantity": 20}
    }
  ]
}`

func TestParseValid(t *testing.T) {
	rs, err := Parse(strings.NewReader(validFile))
	require.NoError(t, err)
	require.Len(t, rs, 2)

	buy := rs[0]
	assert.Equal(t, "buy-dip", buy.Name)
	assert.Equal(t, []string{"ACME"}, buy.Symbols)
	assert.True(t, buy.Enabled, "enabled defaults to true")
	assert.Equal(t, Action{Side: Buy, Quantity: 20}, buy.Action)
	and, ok := buy.Condition.(And)
	require.True(t, ok)
	require.Len(t, and, 2)
	assert.Equal(t, SMA{Period: 10, Op: OpLT, OffsetPct: -1.5}, and[0])
	assert.Equal(t, Compare{Field: FieldVolume, Op: OpGT, Value: 1_000_000}, and[1])

	exit := rs[1]
	assert.False(t, exit.Enabled)
	assert.Nil(t, exit.Symbols)
	or, ok := exit.Condition.(Or)
	require.True(t, ok)
	assert.Equal(t, Between{Field: FieldPrice, Low: 0, High: 34}, or[1], "close is an alias for price")
}

// Regression: volume thresholds come from JSON as numbers and must compare
// against the int64 Volume field.
func TestVolumeConditionFromJSONMatches(t *testing.T) {
	c, err := ParseCondition([]byte(`{"field":"volume","op":">=","value":500000}`))
	require.NoError(t, err)
	assert.True(t, c.Eval(PriceEvent{Volume: 500_000}, nil))
	assert.False(t, c.Eval(PriceEvent{Volume: 499_999}, nil))
}

func TestParseErrors(t *testing.T) {
	rule := func(cond, action string) string {
		return `{"rules":[{"name":"r","condition":` + cond + `,"action":` + action + `}]}`
	}
	buy := `{"side":"buy","quantity":1}`
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty rules", `{"rules":[]}`, "no rules"},
		{"unknown top-level key", `{"rules":[],"extra":1}`, "unknown field"},
		{"unknown rule key", `{"rules":[{"name":"r","typo":1}]}`, "unknown field"},
		{"missing name", `{"rules":[{"condition":{"field":"price","op":">","value":1},"action":` + buy + `}]}`, "missing name"},
		{"duplicate name", `{"rules":[` +
			`{"name":"r","condition":{"field":"price","op":">","value":1},"action":` + buy + `},` +
			`{"name":"r","condition":{"field":"price","op":">","value":1},"action":` + buy + `}]}`, "duplicate"},
		{"missing condition", `{"rules":[{"name":"r","action":` + buy + `}]}`, "missing condition"},
		{"unknown condition type", rule(`{"type":"rsi","period":14}`, buy), "unknown condition type"},
		{"condition without type or field", rule(`{"op":">","value":1}`, buy), "no type"},
		{"unknown field", rule(`{"field":"rsi","op":">","value":1}`, buy), "unknown field"},
		{"unknown op", rule(`{"field":"price","op":"gt","value":1}`, buy), "unknown operator"},
		{"compare without value", rule(`{"field":"price","op":">"}`, buy), "needs a value"},
		{"between missing bounds", rule(`{"type":"between","field":"price","low":1}`, buy), "needs low and high"},
		{"between inverted", rule(`{"type":"between","field":"price","low":5,"high":1}`, buy), "low 5 > high 1"},
		{"sma zero period", rule(`{"type":"sma","period":0,"op":">"}`, buy), "period > 0"},
		{"sma bad op", rule(`{"type":"sma","period":3,"op":"~"}`, buy), "unknown operator"},
		{"and empty", rule(`{"type":"and","conditions":[]}`, buy), "at least one child"},
		{"or child invalid", rule(`{"type":"or","conditions":[{"field":"nope","op":">","value":1}]}`, buy), "unknown field"},
		{"bad side", rule(`{"field":"price","op":">","value":1}`, `{"side":"short","quantity":1}`), "side must be"},
		{"zero quantity", rule(`{"field":"price","op":">","value":1}`, `{"side":"buy","quantity":0}`), "quantity must be > 0"},
		{"trailing data", `{"rules":[{"name":"r","condition":{"field":"price","op":">","value":1},"action":` + buy + `}]} {}`, "trailing"},
		{"not json", `rules:`, "invalid character"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tc.in))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestLoadFileMissing(t *testing.T) {
	_, err := LoadFile(t.TempDir() + "/missing.json")
	assert.Error(t, err)
}
