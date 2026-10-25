package marketdata

import (
	"context"
	"time"

	"github.com/striver-21/trading-rules-engine/internal/rules"
)

// Replay feeds events to emit in order, one every interval, looping over the
// slice until ctx is cancelled. It is used by the serve command to drive the
// live engine from committed sample data. The returned error is ctx.Err().
func Replay(ctx context.Context, events []rules.PriceEvent, interval time.Duration, emit func(rules.PriceEvent)) error {
	if len(events) == 0 {
		<-ctx.Done()
		return ctx.Err()
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	i := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			emit(events[i])
			i = (i + 1) % len(events)
		}
	}
}
