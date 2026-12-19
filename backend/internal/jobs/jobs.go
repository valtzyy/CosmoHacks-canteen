// Package jobs runs periodic background work inside the API process with a
// plain time.Ticker. No separate worker is needed at canteen scale.
package jobs

import (
	"context"
	"log/slog"
	"time"
)

type Job struct {
	Name string
	Run  func(context.Context) error
}

// Every runs all jobs once right away, then every interval until ctx ends.
func Every(ctx context.Context, interval time.Duration, log *slog.Logger, jobs ...Job) {
	runAll := func() {
		for _, j := range jobs {
			jctx, cancel := context.WithTimeout(ctx, interval)
			if err := j.Run(jctx); err != nil && ctx.Err() == nil {
				log.Error("job failed", "job", j.Name, "err", err)
			}
			cancel()
		}
	}
	runAll()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			runAll()
		}
	}
}
