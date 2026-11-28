//go:build !dot && !spot && !panel

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// Diagnostic, not for merging: where Rainbow's card is on a Show 5, over a long reply, with and without
// a timer ringing over the start of it.
func TestDiagRainbowCardAfterRing(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().Screen().TurnStyle("rainbow"); err != nil {
		t.Fatal(err)
	}
	reply := "The Persian Empire, founded by Cyrus the Great around 550 BC, built one of the first road systems designed for communication. The Royal Road ran about 2,700 kilometres from Susa to Sardis, and royal couriers changed horses at relay stations along it."
	heard := "Tell me something interesting about the Persian Empire."
	for _, ringFor := range []time.Duration{0, 2400 * time.Millisecond} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, showWide, showHigh)))
		start := time.Date(2026, time.November, 28, 15, 0, 0, 0, time.Local)
		for at := time.Duration(0); at <= 6*time.Second; at += 50 * time.Millisecond {
			s := scene{now: start.Add(at), since: start, phase: "idle", cue: "replying", heard: heard, reply: reply, said: 0.2}
			if at > 300*time.Millisecond && at < 300*time.Millisecond+ringFor {
				s.ring = ringState{timer: "test"}
			}
			r.draw(s)
			if at%(500*time.Millisecond) == 0 {
				t.Logf("ring=%v at=%v captionsAt=%v night=%v rainbowHere=%v", ringFor, at, r.captionsAt, nightNow(s.now), rainbowHere(s))
			}
		}
		if !r.captionsTapped(image.Pt(463, 277)) {
			t.Errorf("ring=%v: a tap at 463,277 missed the card at %v", ringFor, r.captionsAt)
		}
	}
}
