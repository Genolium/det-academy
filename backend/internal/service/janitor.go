package service

import (
	"context"
	"log"
	"time"
)

// ExpiredDataCleaner is implemented by storage backends that prune expired
// tokens, assignments, and rate/limit counters in the background.
type ExpiredDataCleaner interface {
	CleanupExpiredData(ctx context.Context) (int64, error)
}

// RunJanitor periodically prunes expired tokens, stale unconsumed practice
// assignments, and old counter windows until ctx is cancelled.
func RunJanitor(ctx context.Context, store any) {
	cleaner, ok := store.(ExpiredDataCleaner)
	if !ok {
		return
	}

	runOnce := func() {
		runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		removed, err := cleaner.CleanupExpiredData(runCtx)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("[Janitor] cleanup failed: %v", err)
			}
			return
		}
		if removed > 0 {
			log.Printf("[Janitor] pruned %d expired rows", removed)
		}
	}

	initialTimer := time.NewTimer(30 * time.Second)
	select {
	case <-ctx.Done():
		initialTimer.Stop()
		return
	case <-initialTimer.C:
		runOnce()
	}

	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce()
		}
	}
}
