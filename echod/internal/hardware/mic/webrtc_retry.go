package mic

import (
	"log/slog"
	"time"
)

// A WebRTC helper that failed is started again after helperRetryFirst, then after twice as long each
// time up to helperRetryMax. helperFailureLimit failures within helperFailureWindow stop it for good:
// a helper that keeps failing is not going to be fixed by starting it again, and the built-in filter
// it falls back on still works.
const (
	helperRetryFirst    = 10 * time.Second
	helperRetryMax      = 10 * time.Minute
	helperFailureWindow = time.Hour
	helperFailureLimit  = 5
)

// helperRecovery brings a WebRTC helper back after one failed, while the canceller runs the built-in
// filter in its place. It belongs to the capture loop, as the canceller does (under Source.mu), and
// never makes it wait: only starting the helper and trying it on a block of silence run on a goroutine
// of their own. That goroutine hands the helper over on an unbuffered channel, so an attempt the
// canceller no longer wants (the setting changed meanwhile) closes its helper rather than leaving it
// running.
type helperRecovery struct {
	open     func() (*external, error)
	failures []time.Time
	delay    time.Duration
	next     time.Time
	stopped  bool
	attempt  *helperAttempt
	ready    *external
}

type helperAttempt struct {
	done   chan struct{}
	result chan helperResult
}

type helperResult struct {
	ext *external
	err error
}

func newHelperRecovery() *helperRecovery {
	return &helperRecovery{open: func() (*external, error) { return startExternal("--ns", "low") }}
}

// failed counts a failure at now, and plans the next try or, past the limit, gives up.
func (r *helperRecovery) failed(now time.Time) {
	kept := r.failures[:0]
	for _, at := range r.failures {
		if now.Sub(at) < helperFailureWindow {
			kept = append(kept, at)
		}
	}
	r.failures = append(kept, now)
	if len(r.failures) >= helperFailureLimit {
		r.stopped = true
		slog.Warn("echo cancellation helper recovery stopped; the built-in filter stays until WebRTC is chosen again or the daemon restarts",
			"failures", len(r.failures), "window", helperFailureWindow)
		return
	}
	if r.delay == 0 {
		r.delay = helperRetryFirst
	} else {
		r.delay = min(r.delay*2, helperRetryMax)
	}
	r.next = now.Add(r.delay)
	slog.Info("echo cancellation helper restart scheduled", "after", r.delay, "failures", len(r.failures))
}

// poll is called with every block the canceller sees, and returns a helper to switch to, or nil. It
// never waits on the goroutine starting one. A helper may be started while something plays, since
// nothing uses it yet; it is handed over only once it has answered a block of silence and idle says
// nothing plays and the echo of what played has died away, so a reply or a song never changes
// canceller midway.
func (r *helperRecovery) poll(now time.Time, idle bool) *external {
	if r.stopped {
		return nil
	}
	if a := r.attempt; a != nil {
		select {
		case result := <-a.result:
			r.attempt = nil
			if result.err != nil {
				slog.Warn("echo cancellation helper restart failed", "err", result.err)
				r.failed(now)
			} else {
				r.ready = result.ext
			}
		default:
		}
	}
	if r.ready != nil {
		if !r.ready.Healthy() {
			go r.ready.Close()
			r.ready = nil
			slog.Warn("restarted echo cancellation helper exited before the idle switch")
			r.failed(now)
		} else if idle {
			e := r.ready
			r.ready = nil
			r.next = time.Time{}
			slog.Info("echo cancellation helper recovered; switching to webrtc while idle")
			return e
		}
	}
	if !r.stopped && r.attempt == nil && r.ready == nil && !r.next.IsZero() && !now.Before(r.next) {
		a := &helperAttempt{done: make(chan struct{}), result: make(chan helperResult)}
		r.attempt = a
		open := r.open
		slog.Info("echo cancellation helper restart", "backoff", r.delay, "failures", len(r.failures))
		go func() {
			e, err := open()
			if err == nil {
				// A helper that started has not yet shown it answers. One block of silence is both of
				// WebRTC's 10 ms halves, and Process's stall timer covers one that never answers.
				silent := make([]int16, FrameSamples)
				_, err = e.Process(silent, silent)
			}
			if err != nil && e != nil {
				e.Close()
				e = nil
			}
			select {
			case a.result <- helperResult{e, err}:
			case <-a.done:
				if e != nil {
					e.Close()
				}
			}
		}()
	}
	return nil
}

// close stops trying, and closes a helper started but not handed over. The canceller calls it when the
// engine is chosen again.
func (r *helperRecovery) close() {
	if r.attempt != nil {
		close(r.attempt.done)
		r.attempt = nil
	}
	if r.ready != nil {
		go r.ready.Close()
		r.ready = nil
	}
	r.stopped = true
}
