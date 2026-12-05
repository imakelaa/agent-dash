package ui

import (
	"time"

	"github.com/imakelaa/agent-dash/internal/store"
)

// bucket counts the tool calls that started in one slice of time.
type bucket struct {
	calls int
	fails int // calls that failed
}

// activity splits the window ending at now into n equal buckets and counts
// the tool calls that started in each, oldest bucket first. tools must be
// in start order, as store.Agent keeps them. Calls that start after now
// (clock skew) count in the newest bucket.
func activity(tools []store.ToolCall, now time.Time, window time.Duration, n int) []bucket {
	bs := make([]bucket, n)
	start := now.Add(-window)
	size := window / time.Duration(n)
	for i := len(tools) - 1; i >= 0; i-- {
		c := tools[i]
		if c.Start.IsZero() {
			continue
		}
		if c.Start.Before(start) {
			break // the rest are older still
		}
		b := min(int(c.Start.Sub(start)/size), n-1)
		bs[b].calls++
		if c.Outcome == store.Failed {
			bs[b].fails++
		}
	}
	return bs
}
