package backtest

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReturns(t *testing.T) {
	assert.Nil(t, Returns(nil))
	assert.Nil(t, Returns([]float64{100}))
	assert.InDeltaSlice(t, []float64{0.1, -0.1}, Returns([]float64{100, 110, 99}), 1e-12)
	assert.Equal(t, []float64{0}, Returns([]float64{0, 5}), "zero previous equity yields a zero return, not Inf")
}

func TestSharpe(t *testing.T) {
	// Hand-computed: mean 0.0125, sample std sqrt(8.75e-4/3) = 0.0170783,
	// ratio 0.731925, annualized by sqrt(252) = 11.6191.
	got := Sharpe([]float64{0.01, 0.02, -0.01, 0.03}, 252)
	assert.InDelta(t, 11.6191, got, 1e-3)

	// Sanity: the standard deviation really is a square root (the old code
	// divided by the variance). With mean 1 and variance 4 the ratio is 0.5.
	assert.InDelta(t, 0.5, Sharpe([]float64{-1, 3, -1, 3, -1, 3}, 1), 0.05)

	tests := []struct {
		name    string
		returns []float64
		periods int
	}{
		{"nil", nil, 252},
		{"single", []float64{0.1}, 252},
		{"constant has no variance", []float64{0.01, 0.01, 0.01}, 252},
		{"all zero", []float64{0, 0, 0}, 252},
		{"nan input", []float64{math.NaN(), 0.1, 0.2}, 252},
		{"inf input", []float64{math.Inf(1), 0.1, 0.2}, 252},
		{"zero periods", []float64{0.1, 0.2}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Sharpe(tc.returns, tc.periods)
			assert.Equal(t, 0.0, got)
			assert.False(t, math.IsNaN(got))
		})
	}
}

func TestMaxDrawdown(t *testing.T) {
	abs, pct := MaxDrawdown([]float64{100, 120, 90, 130, 104})
	assert.InDelta(t, 30, abs, 1e-12)
	assert.InDelta(t, 25, pct, 1e-12)

	abs, pct = MaxDrawdown([]float64{100, 110, 120})
	assert.Equal(t, 0.0, abs, "monotonic rise has no drawdown")
	assert.Equal(t, 0.0, pct)

	abs, pct = MaxDrawdown(nil)
	assert.Equal(t, 0.0, abs)
	assert.Equal(t, 0.0, pct)
}
