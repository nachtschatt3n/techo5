package mic

import (
	"log/slog"
	"time"
)

const (
	helperRetryFirst    = 10 * time.Second
	helperRetryMax      = 10 * time.Minute
	helperFailureWindow = time.Hour
	helperFailureLimit  = 5
)

// helperRecovery is owned by the capture loop (under Source.mu), like canceller.
// Only launch and the silent probe run in a worker. An unbuffered result transfers
// ownership of the helper, so canceling an obsolete attempt cannot leak a child.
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
		slog.Warn("echo cancellation helper recovery stopped; staying on built-in until WebRTC is selected again or the daemon restarts", "failures", len(r.failures), "window", helperFailureWindow)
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

// poll never waits for a worker. Launching during playback is safe: only a
// successfully probed helper can be adopted, and only after the reference tail.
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
				// A running process is not proof of a working protocol. Exercise both
				// 10 ms WebRTC chunks before offering it to the capture loop.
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
