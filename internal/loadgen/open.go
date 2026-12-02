package loadgen

import (
	"context"
	"sync"
	"time"
)



func Open(ctx context.Context, rate float64, d time.Duration, send func(due time.Time)) int {
	every := time.Duration(float64(time.Second) / rate)
	start := time.Now()
	var wg sync.WaitGroup
	defer wg.Wait()
	for n := 0; ; n++ {
		due := start.Add(time.Duration(n) * every)
		if due.Sub(start) >= d {
			return n
		}
		select {
		case <-time.After(time.Until(due)):
		case <-ctx.Done():
			return n
		}
		wg.Go(func() { send(due) })
	}
}
