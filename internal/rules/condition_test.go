package rules

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConditionEval(t *testing.T) {
	ev := PriceEvent{Symbol: "ACME", Open: 100, High: 105, Low: 95, Price: 102, Volume: 1_500_000}
	hist := Series{100, 101, 102} // SMA(3) = 101

	yes := Compare{Field: FieldPrice, Op: OpGT, Value: 1}
	no := Compare{Field: FieldPrice, Op: OpLT, Value: 1}

	tests := []struct {
		name string
		cond Condition
		want bool
	}{
		{"price > below", Compare{FieldPrice, OpGT, 100}, true},
		{"price > at boundary", Compare{FieldPrice, OpGT, 102}, false},
		{"price >= at boundary", Compare{FieldPrice, OpGE, 102}, true},
		{"price < above", Compare{FieldPrice, OpLT, 100}, false},
		{"price <= at boundary", Compare{FieldPrice, OpLE, 102}, true},
		{"price ==", Compare{FieldPrice, OpEQ, 102}, true},
		{"volume > with float threshold", Compare{FieldVolume, OpGT, 1_000_000}, true},
		{"volume < honours operator", Compare{FieldVolume, OpLT, 1_000_000}, false},
		{"volume == exact", Compare{FieldVolume, OpEQ, 1_500_000}, true},
		{"low field", Compare{FieldLow, OpLT, 96}, true},
		{"high field", Compare{FieldHigh, OpGE, 105}, true},
		{"open field", Compare{FieldOpen, OpEQ, 100}, true},
		{"unknown op is false", Compare{FieldPrice, Op("!="), 1}, false},

		{"between inside", Between{FieldPrice, 100, 110}, true},
		{"between inclusive low", Between{FieldPrice, 102, 110}, true},
		{"between inclusive high", Between{FieldPrice, 90, 102}, true},
		{"between outside", Between{FieldPrice, 103, 110}, false},
		{"between on volume", Between{FieldVolume, 1_000_000, 2_000_000}, true},

		{"sma above", SMA{Period: 3, Op: OpGT}, true},                             // 102 > 101
		{"sma below", SMA{Period: 3, Op: OpLT}, false},                            // 102 < 101
		{"sma positive offset", SMA{Period: 3, Op: OpGT, OffsetPct: 1}, false},    // 102 > 102.01
		{"sma negative offset", SMA{Period: 3, Op: OpLT, OffsetPct: -0.5}, false}, // 102 < 100.495
		{"sma uses last n only", SMA{Period: 1, Op: OpEQ}, true},                  // SMA(1) = 102
		{"sma insufficient history", SMA{Period: 4, Op: OpGT}, false},
		{"sma zero period", SMA{Period: 0, Op: OpGT}, false},

		{"and all true", And{yes, yes}, true},
		{"and one false", And{yes, no}, false},
		{"and empty is false", And{}, false},
		{"or one true", Or{no, yes}, true},
		{"or none true", Or{no, no}, false},
		{"or empty is false", Or{}, false},
		{"nested", And{Or{no, SMA{Period: 3, Op: OpGT}}, Between{FieldLow, 90, 96}}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.cond.Eval(ev, hist))
		})
	}
}

func TestSeriesSMA(t *testing.T) {
	tests := []struct {
		name   string
		s      Series
		period int
		want   float64
		ok     bool
	}{
		{"exact window", Series{1, 2, 3}, 3, 2, true},
		{"last n of longer series", Series{10, 1, 2, 3}, 3, 2, true},
		{"too short", Series{1, 2}, 3, 0, false},
		{"empty", nil, 1, 0, false},
		{"zero period", Series{1}, 0, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.s.SMA(tc.period)
			assert.Equal(t, tc.ok, ok)
			assert.InDelta(t, tc.want, got, 1e-12)
		})
	}
}

func TestParseFieldAndOp(t *testing.T) {
	f, err := ParseField("close")
	require.NoError(t, err)
	assert.Equal(t, FieldPrice, f)
	_, err = ParseField("rsi")
	assert.Error(t, err)

	op, err := ParseOp(">=")
	require.NoError(t, err)
	assert.Equal(t, OpGE, op)
	_, err = ParseOp("gt")
	assert.Error(t, err)
}

func TestConditionString(t *testing.T) {
	c := And{
		SMA{Period: 10, Op: OpLT, OffsetPct: -1.5},
		Or{Compare{FieldVolume, OpGT, 1_000_000}, Between{FieldPrice, 0, 34.5}},
	}
	assert.Equal(t, "(price < sma(10) -1.50% AND (volume > 1000000 OR price between 0 and 34.5))", c.String())
	assert.Equal(t, "price > sma(5)", SMA{Period: 5, Op: OpGT}.String())
	assert.Equal(t, "volume >= 1.5", Compare{FieldVolume, OpGE, 1.5}.String())
}

func TestRuleMatches(t *testing.T) {
	r := Rule{Name: "r", Symbols: []string{"ACME"}, Condition: Compare{FieldPrice, OpGT, 0}}
	assert.True(t, r.Matches(PriceEvent{Symbol: "ACME", Price: 1}, nil))
	assert.False(t, r.Matches(PriceEvent{Symbol: "OTHER", Price: 1}, nil), "symbol filter")

	anySym := Rule{Name: "r", Condition: Compare{FieldPrice, OpGT, 0}}
	assert.True(t, anySym.Matches(PriceEvent{Symbol: "OTHER", Price: 1}, nil))

	noCond := Rule{Name: "r"}
	assert.False(t, noCond.Matches(PriceEvent{Symbol: "ACME", Price: 1}, nil))
}

func BenchmarkConditionEval(b *testing.B) {
	cond := And{
		SMA{Period: 20, Op: OpLT, OffsetPct: -1.5},
		Compare{FieldVolume, OpGT, 1_000_000},
		Or{Between{FieldLow, 90, 100}, Compare{FieldHigh, OpGT, 104}},
	}
	ev := PriceEvent{Symbol: "ACME", Open: 100, High: 105, Low: 95, Price: 97, Volume: 1_500_000}
	hist := make(Series, 200)
	for i := range hist {
		hist[i] = 100 + float64(i%7)
	}
	var hits int
	for b.Loop() {
		if cond.Eval(ev, hist) {
			hits++
		}
	}
	_ = hits
}
