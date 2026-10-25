package marketdata

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/striver-21/trading-rules-engine/internal/rules"
)

const header = "date,symbol,open,high,low,close,volume\n"

func TestReadCSVSortsByTimestampThenSymbol(t *testing.T) {
	in := header +
		"2024-01-03,ACME,10,11,9,10.5,100\n" +
		"2024-01-02,ZED,20,21,19,20.5,200\n" +
		"2024-01-02,ACME,10,11,9,10.2,300\n" +
		"2024-01-03T15:30:00Z,ZED,20,22,19,21,400\n"
	evs, err := ReadCSV(strings.NewReader(in))
	require.NoError(t, err)
	require.Len(t, evs, 4)

	got := make([]string, len(evs))
	for i, ev := range evs {
		got[i] = ev.Timestamp.Format(time.RFC3339) + " " + ev.Symbol
	}
	assert.Equal(t, []string{
		"2024-01-02T00:00:00Z ACME",
		"2024-01-02T00:00:00Z ZED",
		"2024-01-03T00:00:00Z ACME",
		"2024-01-03T15:30:00Z ZED",
	}, got)

	first := evs[0]
	assert.Equal(t, rules.PriceEvent{
		Symbol: "ACME", Timestamp: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
		Open: 10, High: 11, Low: 9, Price: 10.2, Volume: 300,
	}, first)
}

func TestReadCSVErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty input", "", "reading header"},
		{"wrong header", "date,symbol,close\n2024-01-02,A,1\n", "unexpected header"},
		{"no rows", header, "no data rows"},
		{"bad date", header + "yesterday,A,1,1,1,1,1\n", "line 2: date"},
		{"bad float", header + "2024-01-02,A,x,1,1,1,1\n", "line 2: open"},
		{"non-positive price", header + "2024-01-02,A,1,1,1,0,1\n", "close must be > 0"},
		{"low above high", header + "2024-01-02,A,1,1,2,1,1\n", "low 2 > high 1"},
		{"bad volume", header + "2024-01-02,A,1,1,1,1,1.5\n", "volume"},
		{"negative volume", header + "2024-01-02,A,1,1,1,1,-1\n", "volume must be >= 0"},
		{"empty symbol", header + "2024-01-02,,1,1,1,1,1\n", "empty symbol"},
		{"wrong column count", header + "2024-01-02,A,1,1,1,1\n", "wrong number of fields"},
		{"error names the line", header + "2024-01-02,A,1,1,1,1,1\n2024-01-03,A,1,1,1,1,x\n", "line 3"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ReadCSV(strings.NewReader(tc.in))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestLoadCSVMissingFile(t *testing.T) {
	_, err := LoadCSV(t.TempDir() + "/nope.csv")
	assert.Error(t, err)
}

func TestReplayLoopsUntilCancelled(t *testing.T) {
	events := []rules.PriceEvent{{Symbol: "A"}, {Symbol: "B"}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var got []string
	err := Replay(ctx, events, time.Millisecond, func(ev rules.PriceEvent) {
		got = append(got, ev.Symbol)
		if len(got) == 3 {
			cancel()
		}
	})
	assert.ErrorIs(t, err, context.Canceled)
	require.GreaterOrEqual(t, len(got), 3)
	assert.Equal(t, []string{"A", "B", "A"}, got[:3], "wraps around to the start")
}

func TestReplayNoEventsWaitsForCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := Replay(ctx, nil, time.Millisecond, func(rules.PriceEvent) { t.Fatal("should not emit") })
	assert.ErrorIs(t, err, context.Canceled)
}
