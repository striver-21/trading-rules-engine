// Package engine is the live, concurrent rule engine: price events go into a
// bounded channel, a pool of workers evaluates them against an immutable rule
// snapshot, and a single executor goroutine processes the resulting trades.
//
// Shutdown is orderly: Stop closes the input channel (under a lock, so a
// concurrent Submit can never send on a closed channel), waits for the workers
// to drain it, then closes the trade channel and waits for the executor. After
// Stop returns, every accepted event has been evaluated and every generated
// trade has been executed, which is what makes the engine testable without
// sleeps.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/striver-21/trading-rules-engine/internal/rules"
)

// Errors returned by Submit.
var (
	ErrStopped    = errors.New("engine stopped")
	ErrBufferFull = errors.New("event buffer full")
	ErrNotStarted = errors.New("engine not started")
)

// Trade is an order produced by a matching rule.
type Trade struct {
	ID         uint64
	Rule       string
	Symbol     string
	Side       rules.Side
	Quantity   float64
	Price      float64
	Time       time.Time // event time
	ExecutedAt time.Time
}

// Config configures an Engine.
type Config struct {
	Workers    int              // worker goroutines; default 4
	Buffer     int              // capacity of the event and trade channels; default 1024
	MaxHistory int              // closes retained per symbol for indicators; default 200
	Metrics    *Metrics         // optional; unregistered metrics are created when nil
	Logger     *slog.Logger     // optional; slog.Default() when nil
	Executor   func(*Trade)     // optional hook called by the executor goroutine
	Clock      func() time.Time // optional; time.Now when nil
}

func (c Config) withDefaults() Config {
	if c.Workers <= 0 {
		c.Workers = 4
	}
	if c.Buffer <= 0 {
		c.Buffer = 1024
	}
	if c.MaxHistory <= 0 {
		c.MaxHistory = 200
	}
	if c.Metrics == nil {
		c.Metrics = NewMetrics()
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	if c.Clock == nil {
		c.Clock = time.Now
	}
	return c
}

// ruleSet is an immutable snapshot swapped atomically on every change, so
// workers read rules without taking a lock and activation flags are never
// written in place.
type ruleSet struct {
	byName map[string]*rules.Rule
	state  map[string]bool
	order  []string      // insertion order
	active []*rules.Rule // derived: rules whose state is true, in order
}

// Engine is safe for concurrent use.
type Engine struct {
	cfg Config
	log *slog.Logger

	rules  atomic.Pointer[ruleSet]
	ruleMu sync.Mutex // serializes writers of rules; readers are lock-free

	events chan rules.PriceEvent
	trades chan *Trade

	inputMu sync.RWMutex // guards closed and the close(events)
	closed  bool
	started atomic.Bool

	workers  sync.WaitGroup
	executor sync.WaitGroup

	histMu  sync.Mutex
	history map[string]rules.Series

	tradeSeq atomic.Uint64
	execMu   sync.Mutex
	executed []Trade
}

// New creates an engine. Call Start (or Run) before Submit.
func New(cfg Config) *Engine {
	cfg = cfg.withDefaults()
	e := &Engine{
		cfg:     cfg,
		log:     cfg.Logger,
		events:  make(chan rules.PriceEvent, cfg.Buffer),
		trades:  make(chan *Trade, cfg.Buffer),
		history: make(map[string]rules.Series),
	}
	e.rules.Store(&ruleSet{byName: map[string]*rules.Rule{}, state: map[string]bool{}})
	return e
}

// AddRule adds (or replaces, by name) a rule. The rule starts active unless
// rule.Enabled is false.
func (e *Engine) AddRule(r rules.Rule) error {
	if err := r.Validate(); err != nil {
		return err
	}
	e.mutateRules(func(rs *ruleSet) {
		if _, exists := rs.byName[r.Name]; !exists {
			rs.order = append(rs.order, r.Name)
		}
		rc := r
		rs.byName[r.Name] = &rc
		rs.state[r.Name] = r.Enabled
	})
	return nil
}

// RemoveRule deletes a rule; it is a no-op for unknown names.
func (e *Engine) RemoveRule(name string) {
	e.mutateRules(func(rs *ruleSet) {
		if _, ok := rs.byName[name]; !ok {
			return
		}
		delete(rs.byName, name)
		delete(rs.state, name)
		rs.order = slices.DeleteFunc(rs.order, func(n string) bool { return n == name })
	})
}

// SetActive activates or deactivates a rule by name.
func (e *Engine) SetActive(name string, active bool) error {
	var err error
	e.mutateRules(func(rs *ruleSet) {
		if _, ok := rs.byName[name]; !ok {
			err = fmt.Errorf("rule %q not found", name)
			return
		}
		rs.state[name] = active
	})
	return err
}

// RuleStatus is a read-only view of one rule and its activation state.
type RuleStatus struct {
	Rule   rules.Rule
	Active bool
}

// Rules lists rules in insertion order.
func (e *Engine) Rules() []RuleStatus {
	rs := e.rules.Load()
	out := make([]RuleStatus, 0, len(rs.order))
	for _, n := range rs.order {
		out = append(out, RuleStatus{Rule: *rs.byName[n], Active: rs.state[n]})
	}
	return out
}

// mutateRules copies the current set, applies fn, rebuilds the active slice
// and swaps the pointer. Writers are serialized by ruleMu; readers never block.
func (e *Engine) mutateRules(fn func(*ruleSet)) {
	e.ruleMu.Lock()
	defer e.ruleMu.Unlock()
	old := e.rules.Load()
	next := &ruleSet{
		byName: make(map[string]*rules.Rule, len(old.byName)+1),
		state:  make(map[string]bool, len(old.state)+1),
		order:  slices.Clone(old.order),
	}
	for k, v := range old.byName {
		next.byName[k] = v
	}
	for k, v := range old.state {
		next.state[k] = v
	}
	fn(next)
	for _, n := range next.order {
		if next.state[n] {
			next.active = append(next.active, next.byName[n])
		}
	}
	e.rules.Store(next)
	e.cfg.Metrics.activeRules.Set(float64(len(next.active)))
}

// Start launches the worker pool and the executor. It is idempotent.
func (e *Engine) Start() {
	if !e.started.CompareAndSwap(false, true) {
		return
	}
	e.log.Info("engine starting", "workers", e.cfg.Workers, "buffer", e.cfg.Buffer)
	for i := range e.cfg.Workers {
		e.workers.Add(1)
		go e.worker(i)
	}
	e.executor.Add(1)
	go e.runExecutor()
}

// Run starts the engine, blocks until ctx is cancelled, then performs an
// orderly Stop. It returns ctx.Err().
func (e *Engine) Run(ctx context.Context) error {
	e.Start()
	<-ctx.Done()
	e.Stop()
	return ctx.Err()
}

// Submit enqueues an event without blocking. It returns ErrBufferFull if the
// input buffer is full (the event is dropped and counted) and ErrStopped
// after Stop.
func (e *Engine) Submit(ev rules.PriceEvent) error {
	if !e.started.Load() {
		return ErrNotStarted
	}
	e.inputMu.RLock()
	defer e.inputMu.RUnlock()
	if e.closed {
		return ErrStopped
	}
	select {
	case e.events <- ev:
		return nil
	default:
		e.cfg.Metrics.eventsDropped.Inc()
		return ErrBufferFull
	}
}

// Stop closes the input, waits for workers to drain it, closes the trade
// channel and waits for the executor. It is idempotent and safe to call
// concurrently with Submit.
func (e *Engine) Stop() {
	e.inputMu.Lock()
	if e.closed {
		e.inputMu.Unlock()
		return
	}
	e.closed = true
	close(e.events)
	e.inputMu.Unlock()

	if !e.started.Load() {
		return
	}
	e.workers.Wait()
	close(e.trades)
	e.executor.Wait()
	e.log.Info("engine stopped", "trades_executed", len(e.Executed()))
}

func (e *Engine) worker(id int) {
	defer e.workers.Done()
	for ev := range e.events {
		e.process(ev)
	}
	e.log.Debug("worker exiting", "worker", id)
}

func (e *Engine) process(ev rules.PriceEvent) {
	start := e.cfg.Clock()
	hist := e.appendHistory(ev)
	rs := e.rules.Load()
	for _, r := range rs.active {
		if !r.Matches(ev, hist) {
			continue
		}
		t := &Trade{
			ID:       e.tradeSeq.Add(1),
			Rule:     r.Name,
			Symbol:   ev.Symbol,
			Side:     r.Action.Side,
			Quantity: r.Action.Quantity,
			Price:    ev.Price,
			Time:     ev.Timestamp,
		}
		e.cfg.Metrics.tradesGenerated.Inc()
		// Only workers send on trades, and Stop closes it only after all
		// workers have returned, so this send cannot hit a closed channel.
		select {
		case e.trades <- t:
		default:
			e.cfg.Metrics.tradesDropped.Inc()
			e.log.Warn("trade buffer full, dropping trade", "rule", r.Name, "symbol", ev.Symbol)
		}
	}
	e.cfg.Metrics.eventsProcessed.Inc()
	e.cfg.Metrics.eventLatency.Observe(e.cfg.Clock().Sub(start).Seconds())
}

// appendHistory records the close and returns a private copy of the recent
// closes of the symbol so conditions never observe concurrent appends.
func (e *Engine) appendHistory(ev rules.PriceEvent) rules.Series {
	e.histMu.Lock()
	defer e.histMu.Unlock()
	h := e.history[ev.Symbol]
	h = append(h, ev.Price)
	if len(h) > e.cfg.MaxHistory {
		h = h[len(h)-e.cfg.MaxHistory:]
	}
	e.history[ev.Symbol] = h
	return slices.Clone(h)
}

func (e *Engine) runExecutor() {
	defer e.executor.Done()
	for t := range e.trades {
		start := e.cfg.Clock()
		t.ExecutedAt = start
		if e.cfg.Executor != nil {
			e.cfg.Executor(t)
		}
		e.execMu.Lock()
		e.executed = append(e.executed, *t)
		e.execMu.Unlock()
		e.cfg.Metrics.tradesExecuted.Inc()
		e.cfg.Metrics.tradeLatency.Observe(e.cfg.Clock().Sub(start).Seconds())
		e.log.Info("trade executed", "id", t.ID, "rule", t.Rule, "side", t.Side,
			"symbol", t.Symbol, "qty", t.Quantity, "price", t.Price)
	}
}

// Executed returns a copy of all executed trades in execution order.
func (e *Engine) Executed() []Trade {
	e.execMu.Lock()
	defer e.execMu.Unlock()
	return slices.Clone(e.executed)
}
