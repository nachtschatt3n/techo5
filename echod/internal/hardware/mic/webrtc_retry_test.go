package mic

import (
	"bufio"
	"errors"
	"os/exec"
	"testing"
	"time"
)

func TestHelperRetryBackoffAndHourlyLimit(t *testing.T) {
	r := newHelperRecovery()
	now := time.Unix(10000, 0)
	for i, delay := range []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second} {
		r.failed(now)
		if r.stopped || r.next.Sub(now) != delay {
			t.Fatalf("failure %d: stopped=%v delay=%v", i+1, r.stopped, r.next.Sub(now))
		}
		now = r.next
	}
	r.failed(now)
	if !r.stopped {
		t.Fatal("five failures in an hour must latch built-in")
	}
	if e := r.poll(now.Add(2*time.Hour), true); e != nil || r.attempt != nil {
		t.Fatal("gave up but started again")
	}
}

func TestHelperRetryWindowAndBackoffCap(t *testing.T) {
	r := newHelperRecovery()
	now := time.Unix(10000, 0)
	for i := 0; i < 12; i++ {
		r.failed(now)
		want := min(10*time.Second*time.Duration(1<<i), 10*time.Minute)
		if r.stopped || r.next.Sub(now) != want {
			t.Fatalf("failure %d: stopped=%v delay=%v want=%v", i, r.stopped, r.next.Sub(now), want)
		}
		now = now.Add(16 * time.Minute) // fewer than five failures in any rolling hour
	}
}

func TestHelperRetryStartsOffCaptureAndWaitsForIdle(t *testing.T) {
	r := newHelperRecovery()
	defer r.close()
	e := protocolHelper(t)
	release := make(chan struct{})
	entered := make(chan struct{})
	r.open = func() (*external, error) { close(entered); <-release; return e, nil }
	now := time.Unix(10000, 0)
	r.failed(now)
	r.poll(now.Add(9*time.Second), true)
	if r.attempt != nil {
		t.Fatal("retry started before backoff")
	}
	if got := r.poll(r.next, false); got != nil {
		t.Fatal("swapped during playback")
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("background launch did not start")
	}
	if got := r.poll(r.next, false); got != nil {
		t.Fatal("blocked startup changed engine")
	}
	close(release)
	aspTestAwait(t, func() bool { r.poll(r.next, false); return r.ready != nil })
	if len(r.failures) != 1 {
		t.Fatal("successful probe forgot recent failure budget")
	}
	if got := r.poll(r.next, true); got != e {
		t.Fatal("idle did not adopt prepared helper")
	}
	if r.ready != nil || r.attempt != nil {
		t.Fatal("adopted helper still owned by recovery")
	}
}

func TestHelperRetryFailureAndCancellation(t *testing.T) {
	t.Run("startup failure", func(t *testing.T) {
		r := newHelperRecovery()
		defer r.close()
		r.open = func() (*external, error) { return nil, errors.New("cannot start") }
		now := time.Unix(10000, 0)
		r.failed(now)
		now = r.next
		r.poll(now, true)
		aspTestAwait(t, func() bool { r.poll(now, true); return len(r.failures) == 2 })
		if r.next.Sub(now) != 20*time.Second {
			t.Fatal("startup failure did not back off")
		}
	})
	t.Run("selection changed during startup", func(t *testing.T) {
		r := newHelperRecovery()
		e := protocolHelper(t)
		release := make(chan struct{})
		entered := make(chan struct{})
		r.open = func() (*external, error) { close(entered); <-release; return e, nil }
		now := time.Unix(10000, 0)
		r.failed(now)
		r.poll(r.next, false)
		<-entered
		r.close()
		close(release)
		aspTestAwait(t, func() bool { return !e.Healthy() })
		if r.ready != nil || r.attempt != nil {
			t.Fatal("canceled launch retained a helper")
		}
	})
	t.Run("prepared helper dies during playback", func(t *testing.T) {
		r := newHelperRecovery()
		defer r.close()
		e := protocolHelper(t)
		r.ready = e
		e.broken.Store(true)
		now := time.Unix(10000, 0)
		if r.poll(now, false) != nil || r.ready != nil || len(r.failures) != 1 {
			t.Fatal("dead prepared helper not counted")
		}
	})
}

func TestCancellerRetriesAnIdleHelperExit(t *testing.T) {
	c := newCanceller()
	c.ext = protocolHelper(t)
	c.engine = "webrtc"
	c.recovery = newHelperRecovery()
	defer c.setEngine("builtin")
	c.ext.broken.Store(true)
	raw := rawFrame(0, false)
	c.apply(raw, Mono(raw))
	if c.ext != nil || c.engine != "builtin" || len(c.recovery.failures) != 1 {
		t.Fatal("helper exit while idle was not scheduled for recovery")
	}
}

func TestHelperRetryRejectsAStalledProbe(t *testing.T) {
	r := newHelperRecovery()
	defer r.close()
	cmd := exec.Command("sleep", "60")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	e := &external{cmd: cmd, in: in, out: bufio.NewReader(out)}
	go func() { _ = cmd.Wait(); e.broken.Store(true) }()
	t.Cleanup(e.Close)
	r.open = func() (*external, error) { return e, nil }
	now := time.Unix(10000, 0)
	r.failed(now)
	now = r.next
	r.poll(now, true)
	deadline := time.Now().Add(helperStall + 3*time.Second)
	for len(r.failures) < 2 && time.Now().Before(deadline) {
		if r.poll(now, true) != nil {
			t.Fatal("unresponsive helper adopted")
		}
		time.Sleep(time.Millisecond)
	}
	if len(r.failures) != 2 || r.next.Sub(now) != 20*time.Second || e.Healthy() {
		t.Fatal("stalled probe was not rejected and backed off")
	}
}

func TestCancellerRecoveryKeepsBuiltinThroughPlaybackTail(t *testing.T) {
	c := newCanceller()
	c.recovery = newHelperRecovery()
	defer c.setEngine("builtin")
	c.recovery.ready = protocolHelper(t)
	for i := range refHold/FrameSamples + 2 {
		raw := rawFrame(i, i == 0)
		c.apply(raw, Mono(raw))
		if i <= refHold/FrameSamples && c.engine != "builtin" {
			t.Fatal("switched during playback or its tail")
		}
	}
	if c.engine != "webrtc" {
		t.Fatal("did not switch at idle")
	}
	// A recovered process failing must count against the same hourly budget.
	c.recovery.failed(time.Now())
	c.ext.broken.Store(true)
	raw := rawFrame(100, false)
	c.apply(raw, Mono(raw))
	if len(c.recovery.failures) != 2 {
		t.Fatal("recovery reset the failure budget")
	}
}

func TestCancellerSchedulesRecoveryAfterInitialStartFailure(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	c := newCanceller()
	defer c.setEngine("builtin")
	if c.setEngine("webrtc") != "builtin" || c.recovery == nil || len(c.recovery.failures) != 1 {
		t.Fatal("initial failure did not schedule recovery")
	}
	c.setEngine("builtin")
	if c.recovery != nil {
		t.Fatal("explicit built-in selection retained recovery")
	}
}
