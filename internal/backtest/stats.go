package backtest

import "math"

// Returns converts an equity curve into simple per-period returns.
func Returns(equity []float64) []float64 {
	if len(equity) < 2 {
		return nil
	}
	out := make([]float64, 0, len(equity)-1)
	for i := 1; i < len(equity); i++ {
		prev := equity[i-1]
		if prev == 0 {
			out = append(out, 0)
			continue
		}
		out = append(out, equity[i]/prev-1)
	}
	return out
}

// Sharpe is the annualized Sharpe ratio of per-period returns with a zero
// risk-free rate: mean / sampleStdDev * sqrt(periodsPerYear). It returns 0
// when there are fewer than two returns, when the returns have no variance,
// or when the computation is not finite.
func Sharpe(returns []float64, periodsPerYear int) float64 {
	n := len(returns)
	if n < 2 || periodsPerYear <= 0 {
		return 0
	}
	var sum float64
	for _, r := range returns {
		sum += r
	}
	mean := sum / float64(n)
	var ss float64
	for _, r := range returns {
		d := r - mean
		ss += d * d
	}
	std := math.Sqrt(ss / float64(n-1))
	if std == 0 {
		return 0
	}
	s := mean / std * math.Sqrt(float64(periodsPerYear))
	if math.IsNaN(s) || math.IsInf(s, 0) {
		return 0
	}
	return s
}

// MaxDrawdown returns the largest peak-to-trough decline of an equity curve,
// in absolute terms and as a percentage of the peak.
func MaxDrawdown(equity []float64) (abs, pct float64) {
	if len(equity) == 0 {
		return 0, 0
	}
	peak := equity[0]
	for _, v := range equity {
		if v > peak {
			peak = v
		}
		dd := peak - v
		if dd > abs {
			abs = dd
			if peak != 0 {
				pct = dd / peak * 100
			}
		}
	}
	return abs, pct
}
