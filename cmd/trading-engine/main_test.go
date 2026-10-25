package main

import (
	"bytes"
	"context"
	"flag"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "rewrite golden files")

const (
	sampleRules = "../../examples/rules.json"
	sampleData  = "../../examples/sample_prices.csv"
)

// TestBacktestSampleGolden pins the output of the README example to the
// committed sample data. Regenerate with: go test ./cmd/... -run Golden -update
func TestBacktestSampleGolden(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"backtest", "-rules", sampleRules, "-data", sampleData}, &out, &errOut)
	require.NoError(t, err, errOut.String())

	golden := filepath.Join("testdata", "backtest_sample.golden")
	if *update {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(golden, out.Bytes(), 0o644))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err, "run with -update to create the golden file")
	assert.Equal(t, string(want), out.String())
}

func TestBacktestJSONAndFlags(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"backtest", "-rules", sampleRules, "-data", sampleData, "-format", "json", "-capital", "2500"}, &out, &errOut)
	require.NoError(t, err)
	assert.Contains(t, out.String(), `"initial_capital": 2500`)
	assert.Contains(t, out.String(), `"round_trips": [`)

	out.Reset()
	err = run(t.Context(), []string{"backtest", "-rules", sampleRules, "-data", sampleData, "-trades=false"}, &out, &errOut)
	require.NoError(t, err)
	assert.NotContains(t, out.String(), "Round trips:")
	assert.Contains(t, out.String(), "Round trips       ")
}

func TestRulesCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"rules", "-rules", sampleRules}, &out, &errOut)
	require.NoError(t, err)
	assert.Contains(t, out.String(), "acme-buy-pullback  [enabled]  [ACME]")
	assert.Contains(t, out.String(), "when   (price < sma(10) -1.50% AND volume > 1000000)")
	assert.Contains(t, out.String(), "disabled-example  [disabled]  any symbol")
}

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no command", nil, "usage:"},
		{"unknown command", []string{"frobnicate"}, `unknown command "frobnicate"`},
		{"backtest missing flags", []string{"backtest"}, "needs -rules and -data"},
		{"rules missing flag", []string{"rules"}, "needs -rules"},
		{"serve missing flags", []string{"serve"}, "needs -rules and -data"},
		{"unknown flag", []string{"backtest", "-bogus"}, "flag provided but not defined"},
		{"positional arg", []string{"rules", "-rules", sampleRules, "extra"}, `unexpected argument "extra"`},
		{"bad format", []string{"backtest", "-rules", sampleRules, "-data", sampleData, "-format", "xml"}, `unknown format "xml"`},
		{"help flag", []string{"backtest", "-h"}, "-rules"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := run(t.Context(), tc.args, &out, &errOut)
			assert.ErrorIs(t, err, errUsage)
			assert.Contains(t, errOut.String(), tc.want)
		})
	}

	var out, errOut bytes.Buffer
	require.NoError(t, run(t.Context(), []string{"help"}, &out, &errOut))
	assert.Contains(t, out.String(), "commands:")
}

func TestRuntimeErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run(t.Context(), []string{"backtest", "-rules", "nope.json", "-data", sampleData}, &out, &errOut)
	require.Error(t, err)
	assert.NotErrorIs(t, err, errUsage)

	err = run(t.Context(), []string{"backtest", "-rules", sampleRules, "-data", sampleData, "-capital", "0"}, &out, &errOut)
	assert.ErrorContains(t, err, "initial capital")

	err = run(t.Context(), []string{"serve", "-rules", sampleRules, "-data", sampleData, "-log-level", "loud"}, &out, &errOut)
	assert.ErrorContains(t, err, "invalid log level")
}

// syncBuffer lets the test read stderr while serve is still writing to it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestServeExposesMetricsAndShutsDown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stderr := &syncBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "-rules", sampleRules, "-data", sampleData,
			"-addr", "127.0.0.1:0", "-interval", "1ms", "-workers", "2"}, io.Discard, stderr)
	}()

	// The bound address is logged once the listener is up.
	addrRe := regexp.MustCompile(`msg="metrics server listening" addr=(\S+)`)
	var addr string
	deadline := time.Now().Add(10 * time.Second)
	for addr == "" {
		if m := addrRe.FindStringSubmatch(stderr.String()); m != nil {
			addr = m[1]
			break
		}
		select {
		case err := <-done:
			t.Fatalf("serve exited early: %v\n%s", err, stderr.String())
		default:
		}
		require.True(t, time.Now().Before(deadline), "listener never came up:\n%s", stderr.String())
		time.Sleep(5 * time.Millisecond)
	}

	client := &http.Client{Timeout: 2 * time.Second}
	resp := httpGet(t, client, "http://"+addr+"/healthz")
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	// Wait until at least one event has been processed, bounded by the deadline.
	processed := regexp.MustCompile(`(?m)^trading_engine_events_processed_total ([1-9]\d*)`)
	var body string
	for !processed.MatchString(body) {
		require.True(t, time.Now().Before(deadline), "no events processed:\n%s", body)
		resp := httpGet(t, client, "http://"+addr+"/metrics")
		raw, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.NoError(t, err)
		body = string(raw)
		time.Sleep(5 * time.Millisecond)
	}
	assert.Contains(t, body, "trading_engine_active_rules 4")
	assert.Contains(t, body, "trading_engine_trades_executed_total")
	assert.Contains(t, body, "go_goroutines")

	cancel()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not shut down after cancel")
	}
	assert.Contains(t, stderr.String(), "engine stopped")
}

// httpGet performs a GET with a context so the request cannot outlive the test.
func httpGet(t *testing.T, c *http.Client, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	require.NoError(t, err)
	resp, err := c.Do(req)
	require.NoError(t, err)
	return resp
}
