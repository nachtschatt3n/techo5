package mic

import (
	"log/slog"
	"sync"
	"time"
)

// shortReads counts capture reads that came back short and had to be assembled into a full
// block, and logs them at most once a minute, so it can be seen in the log whether a device's
// capture ever returns short reads (the case that wedged the fixed-frame echo helper before).
var shortReads struct {
	sync.Mutex
	count   int
	logged  time.Time
	pending int
}

// shortReadEvery is the least time between two log lines about short reads.
var shortReadEvery = time.Minute

func noteShortRead(first, want, reads int) {
	shortReads.Lock()
	defer shortReads.Unlock()
	shortReads.count++
	shortReads.pending++
	now := time.Now()
	if !shortReads.logged.IsZero() && now.Sub(shortReads.logged) < shortReadEvery {
		return
	}
	slog.Info("capture short read assembled", "first_bytes", first, "want_bytes", want,
		"reads", reads, "since_last_line", shortReads.pending, "total", shortReads.count)
	shortReads.logged = now
	shortReads.pending = 0
}
