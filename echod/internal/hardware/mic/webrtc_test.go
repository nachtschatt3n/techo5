package mic

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

func TestProcessGivesUpOnAHelperThatStopsAnswering(t *testing.T) {
	// sleep takes the block into its pipe and never writes a word back, which is what a wedged
	// helper looks like from here.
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
		t.Skip("no sleep to stand in for the helper:", err)
	}
	e := &external{cmd: cmd, in: in, out: bufio.NewReader(out)}
	go func() { _ = cmd.Wait() }()
	defer e.Close()

	done := make(chan error, 1)
	go func() {
		_, err := e.Process(make([]int16, 320), make([]int16, 320))
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Process returned a block the helper never sent")
		}
		if e.Healthy() {
			t.Error("a helper that was killed for stalling still reports healthy")
		}
	case <-time.After(helperStall + 5*time.Second):
		t.Fatal("Process is still waiting on a helper that will never answer")
	}
}

// This subprocess speaks exactly the C++ helper's fixed 320+320 -> 320 protocol.
func TestAECProtocolHelper(t *testing.T) {
	if os.Getenv("TECHO5_TEST_AEC") != "1" {
		return
	}
	mic, ref := make([]byte, 640), make([]byte, 640)
	for {
		if _, err := io.ReadFull(os.Stdin, mic); err != nil {
			os.Exit(0)
		}
		if _, err := io.ReadFull(os.Stdin, ref); err != nil {
			os.Exit(0)
		}
		if _, err := os.Stdout.Write(mic); err != nil {
			os.Exit(1)
		}
	}
}

func protocolHelper(t *testing.T) *external {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAECProtocolHelper$")
	cmd.Env = append(os.Environ(), "TECHO5_TEST_AEC=1")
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
	return e
}

func TestHelperRejectsNonProtocolFramesWithoutIO(t *testing.T) {
	e := protocolHelper(t)
	for _, n := range []int{0, 1, 173, 319, 321, 640} {
		if _, err := e.Process(make([]int16, n), make([]int16, n)); err == nil {
			t.Fatalf("accepted %d samples", n)
		}
		if !e.Healthy() {
			t.Fatalf("%d samples reached the wire and wedged the helper", n)
		}
	}
	mic, ref := make([]int16, 320), make([]int16, 320)
	for i := range mic {
		mic[i], ref[i] = int16(i-160), int16(160-i)
	}
	for range 10 {
		out, err := e.Process(mic, ref)
		if err != nil || !slices.Equal(out, mic) {
			t.Fatalf("framing lost: %v", err)
		}
	}
}

func TestStockShortReadDoesNotHangHelper(t *testing.T) {
	cfg, want, steps := nativeShortReadFixture()
	c := &scriptedNativeCapture{cfg: cfg, steps: steps}
	raw := make([]byte, len(want))
	n, _, err := readCaptured(c, raw, fixedCut(false), nil)
	if err != nil {
		t.Fatal(err)
	}
	mic := Mono(raw[:n])
	e := protocolHelper(t)
	out, err := e.Process(mic, make([]int16, len(mic)))
	if err != nil || !slices.Equal(out, mic) {
		t.Fatalf("short capture read wedged helper: %v", err)
	}
}
