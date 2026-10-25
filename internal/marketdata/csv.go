// Package marketdata loads price events from CSV files and replays them.
package marketdata

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/striver-21/trading-rules-engine/internal/rules"
)

// CSV columns, in order. The header row is required.
var columns = []string{"date", "symbol", "open", "high", "low", "close", "volume"}

// LoadCSV reads daily OHLCV bars from path and returns them sorted by
// (timestamp, symbol).
func LoadCSV(path string) ([]rules.PriceEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	evs, err := ReadCSV(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return evs, nil
}

// ReadCSV parses bars with the columns date,symbol,open,high,low,close,volume.
// Dates are YYYY-MM-DD (interpreted as UTC) or RFC 3339 timestamps.
func ReadCSV(r io.Reader) ([]rules.PriceEvent, error) {
	cr := csv.NewReader(r)
	cr.TrimLeadingSpace = true
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("reading header: %w", err)
	}
	for i := range header {
		header[i] = strings.ToLower(strings.TrimSpace(header[i]))
	}
	if !slices.Equal(header, columns) {
		return nil, fmt.Errorf("unexpected header %v, want %v", header, columns)
	}

	var out []rules.PriceEvent
	for line := 2; ; line++ {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		ev, err := parseRecord(rec)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		out = append(out, ev)
	}
	if len(out) == 0 {
		return nil, errors.New("no data rows")
	}
	SortEvents(out)
	return out, nil
}

// SortEvents orders events by timestamp, then symbol, so replay is
// deterministic regardless of input order.
func SortEvents(evs []rules.PriceEvent) {
	slices.SortStableFunc(evs, func(a, b rules.PriceEvent) int {
		if c := a.Timestamp.Compare(b.Timestamp); c != 0 {
			return c
		}
		return strings.Compare(a.Symbol, b.Symbol)
	})
}

func parseRecord(rec []string) (rules.PriceEvent, error) {
	var ev rules.PriceEvent
	if len(rec) != len(columns) {
		return ev, fmt.Errorf("want %d columns, got %d", len(columns), len(rec))
	}
	ts, err := parseTime(rec[0])
	if err != nil {
		return ev, err
	}
	ev.Timestamp = ts
	ev.Symbol = strings.TrimSpace(rec[1])
	if ev.Symbol == "" {
		return ev, errors.New("empty symbol")
	}
	floats := []*float64{&ev.Open, &ev.High, &ev.Low, &ev.Price}
	for i, dst := range floats {
		v, err := strconv.ParseFloat(strings.TrimSpace(rec[2+i]), 64)
		if err != nil {
			return ev, fmt.Errorf("%s: %w", columns[2+i], err)
		}
		if v <= 0 {
			return ev, fmt.Errorf("%s must be > 0, got %g", columns[2+i], v)
		}
		*dst = v
	}
	if ev.Low > ev.High {
		return ev, fmt.Errorf("low %g > high %g", ev.Low, ev.High)
	}
	vol, err := strconv.ParseInt(strings.TrimSpace(rec[6]), 10, 64)
	if err != nil {
		return ev, fmt.Errorf("volume: %w", err)
	}
	if vol < 0 {
		return ev, fmt.Errorf("volume must be >= 0, got %d", vol)
	}
	ev.Volume = vol
	return ev, nil
}

func parseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q: want YYYY-MM-DD or RFC 3339", s)
	}
	return t, nil
}
