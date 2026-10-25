package engine

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/striver-21/trading-rules-engine/internal/rules"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func buyBelow(name string, level float64) rules.Rule {
	return rules.Rule{
		Name: name, Symbols: []string{"ACME"}, Enabled: true,
		Condition: rules.Compare{Field: rules.FieldPrice, Op: rules.OpLT, Value: level},
		Action:    rules.Action{Side: rules.Buy, Quantity: 10},
	}
}

func event(price float64) rules.PriceEvent {
	return rules.PriceEvent{Symbol: "ACME", Price: price, Volume: 1000, Timestamp: time.Unix(0, 0).UTC()}
}

func TestStopDrainsEverythingAccepted(t *testing.T) {
	m := NewMetrics()
	e := New(Config{Workers: 3, Buffer: 128, Metrics: m, Logger: quiet()})
	require.NoError(t, e.AddRule(buyBelow("buy", 150)))
	e.Start()

	const n = 100
	for i := range n {
		require.NoError(t, e.Submit(event(100+float64(i%10))))
	}
	e.Stop()

	trades := e.Executed()
	require.Len(t, trades, n, "every accepted event must be evaluated and its trade executed before Stop returns")
	seen := make(map[uint64]bool, n)
	for _, tr := range trades {
		assert.Equal(t, "buy", tr.Rule)
		assert.Equal(t, rules.Buy, tr.Side)
		assert.Equal(t, "ACME", tr.Symbol)
		assert.InDelta(t, 10, tr.Quantity, 0)
		assert.False(t, tr.ExecutedAt.IsZero())
		assert.False(t, seen[tr.ID], "trade IDs are unique")
		seen[tr.ID] = true
	}
	assert.InDelta(t, n, testutil.ToFloat64(m.eventsProcessed), 0, "processed counts evaluation, not enqueue")
	assert.InDelta(t, n, testutil.ToFloat64(m.tradesGenerated), 0)
	assert.InDelta(t, n, testutil.ToFloat64(m.tradesExecuted), 0)
	assert.InDelta(t, 0, testutil.ToFloat64(m.eventsDropped), 0)
	assert.InDelta(t, 0, testutil.ToFloat64(m.tradesDropped), 0)
}

func TestSubmitLifecycleErrors(t *testing.T) {
	e := New(Config{Logger: quiet()})
	assert.ErrorIs(t, e.Submit(event(1)), ErrNotStarted)

	e.Start()
	e.Start() // idempotent
	require.NoError(t, e.Submit(event(1)))

	e.Stop()
	e.Stop() // idempotent
	assert.ErrorIs(t, e.Submit(event(1)), ErrStopped)
}

func TestStopWithoutStart(t *testing.T) {
	e := New(Config{Logger: quiet()})
	e.Stop()
	assert.ErrorIs(t, e.Submit(event(1)), ErrNotStarted)
}

// Many producers submit while Stop runs concurrently. Under -race this proves
// Submit never sends on the closed channel and Stop never closes the trade
// channel while a worker could still send on it.
func TestConcurrentSubmitAndStop(t *testing.T) {
	m := NewMetrics()
	e := New(Config{Workers: 4, Buffer: 16, Metrics: m, Logger: quiet()})
	require.NoError(t, e.AddRule(buyBelow("buy", 1e9)))
	e.Start()

	const producers = 8
	var accepted atomic.Int64
	var wg sync.WaitGroup
	firstSubmitted := make(chan struct{})
	var once sync.Once
	for p := range producers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 2000 {
				err := e.Submit(event(float64(p*10000 + i)))
				switch {
				case err == nil:
					accepted.Add(1)
					once.Do(func() { close(firstSubmitted) })
				case errors.Is(err, ErrBufferFull):
					runtime.Gosched()
				case errors.Is(err, ErrStopped):
					return
				default:
					t.Errorf("unexpected error: %v", err)
					return
				}
			}
		}()
	}

	<-firstSubmitted
	e.Stop()
	wg.Wait()

	dropped := int64(testutil.ToFloat64(m.tradesDropped))
	assert.Len(t, e.Executed(), int(accepted.Load()-dropped))
	assert.InDelta(t, float64(accepted.Load()), testutil.ToFloat64(m.eventsProcessed), 0)
	assert.Positive(t, accepted.Load())
}

func TestBufferFullIsReportedAndCounted(t *testing.T) {
	// A blocking Clock stalls the single worker inside process(), so the
	// 1-slot buffer fills deterministically without any sleeps.
	entered := make(chan struct{})
	release := make(chan struct{})
	var blocked atomic.Bool
	clock := func() time.Time {
		if blocked.CompareAndSwap(false, true) {
			close(entered)
			<-release
		}
		return time.Unix(0, 0)
	}
	m := NewMetrics()
	e := New(Config{Workers: 1, Buffer: 1, Metrics: m, Logger: quiet(), Clock: clock})
	e.Start()

	require.NoError(t, e.Submit(event(1))) // taken by the worker, which blocks in Clock
	<-entered
	require.NoError(t, e.Submit(event(2)))               // fills the buffer
	assert.ErrorIs(t, e.Submit(event(3)), ErrBufferFull) // dropped
	assert.InDelta(t, 1, testutil.ToFloat64(m.eventsDropped), 0)

	close(release)
	e.Stop()
	assert.InDelta(t, 2, testutil.ToFloat64(m.eventsProcessed), 0)
}

func TestRuleSnapshotActivation(t *testing.T) {
	m := NewMetrics()
	e := New(Config{Workers: 1, Metrics: m, Logger: quiet()})
	require.NoError(t, e.AddRule(buyBelow("a", 150)))
	require.NoError(t, e.AddRule(buyBelow("b", 150)))
	disabled := buyBelow("c", 150)
	disabled.Enabled = false
	require.NoError(t, e.AddRule(disabled))
	assert.Error(t, e.AddRule(rules.Rule{Name: "bad"}), "invalid rules are rejected")

	assert.InDelta(t, 2, testutil.ToFloat64(m.activeRules), 0, "gauge counts active rules only")
	require.NoError(t, e.SetActive("b", false))
	assert.InDelta(t, 1, testutil.ToFloat64(m.activeRules), 0)
	assert.ErrorContains(t, e.SetActive("missing", true), "not found")

	status := e.Rules()
	require.Len(t, status, 3)
	assert.Equal(t, []string{"a", "b", "c"}, []string{status[0].Rule.Name, status[1].Rule.Name, status[2].Rule.Name}, "insertion order")
	assert.True(t, status[0].Active)
	assert.False(t, status[1].Active)
	assert.False(t, status[2].Active)

	e.Start()
	require.NoError(t, e.Submit(event(100)))
	e.Stop()
	trades := e.Executed()
	require.Len(t, trades, 1, "only the active rule fires")
	assert.Equal(t, "a", trades[0].Rule)

	e.RemoveRule("a")
	e.RemoveRule("never-added")
	assert.Len(t, e.Rules(), 2)
	assert.InDelta(t, 0, testutil.ToFloat64(m.activeRules), 0)
}

func TestSMAConditionSeesPerSymbolHistory(t *testing.T) {
	// One worker keeps event order deterministic.
	e := New(Config{Workers: 1, Logger: quiet()})
	require.NoError(t, e.AddRule(rules.Rule{
		Name: "breakout", Enabled: true,
		Condition: rules.SMA{Period: 3, Op: rules.OpGT},
		Action:    rules.Action{Side: rules.Buy, Quantity: 1},
	}))
	e.Start()
	for _, p := range []float64{100, 100, 110} { // SMA(3) = 103.33 on the third event
		require.NoError(t, e.Submit(event(p)))
	}
	require.NoError(t, e.Submit(rules.PriceEvent{Symbol: "OTHER", Price: 1000})) // no history yet
	e.Stop()

	trades := e.Executed()
	require.Len(t, trades, 1)
	assert.Equal(t, "ACME", trades[0].Symbol)
	assert.InDelta(t, 110, trades[0].Price, 0)
}

func TestRunStopsOnContextCancel(t *testing.T) {
	e := New(Config{Logger: quiet()})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()

	// Run has started the engine once a Submit is accepted.
	for e.Submit(event(1)) != nil {
		runtime.Gosched()
	}
	cancel()
	assert.ErrorIs(t, <-done, context.Canceled)
	assert.ErrorIs(t, e.Submit(event(1)), ErrStopped)
}

func TestExecutorHookAndRegister(t *testing.T) {
	var hooked atomic.Int32
	m := NewMetrics()
	reg := prometheus.NewRegistry()
	require.NoError(t, m.Register(reg))
	assert.Error(t, m.Register(reg), "double registration is reported, not panicked")

	e := New(Config{Metrics: m, Logger: quiet(), Executor: func(*Trade) { hooked.Add(1) }})
	require.NoError(t, e.AddRule(buyBelow("buy", 150)))
	e.Start()
	require.NoError(t, e.Submit(event(100)))
	e.Stop()
	assert.Equal(t, int32(1), hooked.Load())

	families, err := reg.Gather()
	require.NoError(t, err)
	names := make([]string, 0, len(families))
	for _, f := range families {
		names = append(names, f.GetName())
	}
	assert.Contains(t, names, "trading_engine_events_processed_total")
	assert.Contains(t, names, "trading_engine_active_rules")
	assert.NotContains(t, names, "trading_engine_executed_trades_total", "no gauge pretending to be a counter")
}

// BenchmarkEngineThroughput measures end-to-end events per second through the
// worker pool with back-pressure: a full buffer makes the producer yield and
// retry rather than drop, so the rate reflects evaluation plus execution.
func BenchmarkEngineThroughput(b *testing.B) {
	for _, workers := range []int{1, 4} {
		b.Run("workers="+itoa(workers), func(b *testing.B) {
			e := New(Config{Workers: workers, Buffer: 4096, Logger: quiet()})
			if err := e.AddRule(rules.Rule{
				Name: "bench", Enabled: true,
				Condition: rules.And{
					rules.SMA{Period: 20, Op: rules.OpLT, OffsetPct: -1},
					rules.Compare{Field: rules.FieldVolume, Op: rules.OpGT, Value: 500},
				},
				Action: rules.Action{Side: rules.Buy, Quantity: 1},
			}); err != nil {
				b.Fatal(err)
			}
			e.Start()
			ev := event(100)
			i := 0
			for b.Loop() {
				ev.Price = 100 + float64(i%50)
				i++
				for e.Submit(ev) != nil {
					runtime.Gosched()
				}
			}
			e.Stop()
		})
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
