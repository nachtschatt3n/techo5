//go:build !dot && !spot

package display

import (
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
)

// library_show puts the library up on the tab asked for, as the Library button and a tap on the tab do,
// and says which tab is up and whether Music Assistant plays here. The queue with nothing of Music
// Assistant's playing is the library as the Library button opens it, and the answer says why.
func TestLibraryShowOpensTheTabAskedFor(t *testing.T) {
	noLibrary(t)
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	_ = config.Set().Dashboard().Mode(config.DashboardDrawn)
	was := libMAPlaying
	t.Cleanup(func() {
		_ = config.Set().Dashboard().Mode(config.DashboardOff)
		libLast.Store(nil)
		libMAPlaying = was
	})
	libLast.Store(nil)
	d := &Display{poke: make(chan struct{}, 1)}

	if _, err := d.libraryShow("queue"); err == nil || libUp(d) != nil {
		t.Fatalf("without Music Assistant set up it put the library up (err %v)", err)
	}

	sent := libFakeMA(t)
	libIsOwn = func(string) bool { return true }
	libQueueOf = func(string) string { return "up0a1b2c3d" }

	if _, err := d.libraryShow("lyrics"); err == nil || libUp(d) != nil {
		t.Fatalf("a tab that is none put the library up (err %v)", err)
	}

	playing := true
	libMAPlaying = func() bool { return playing }
	got, err := d.libraryShow(" Queue ")
	if err != nil {
		t.Fatal(err)
	}
	if a := got.(libraryAnswer); a.Tab != "queue" || !a.Playing || a.Note != "" {
		t.Errorf("the queue answered %+v", a)
	}
	if l := libUp(d); l == nil || l.tab != libQueue || !d.dash {
		t.Fatalf("the queue put up %+v (dashboard up %v)", libUp(d), d.dash)
	}
	waitUntil(t, "the queue asked for", func() bool { return asked(sent(), "player_queues/get", "player_queues/items") })

	got, err = d.libraryShow("favorites")
	if err != nil {
		t.Fatal(err)
	}
	if a := got.(libraryAnswer); a.Tab != "favorites" {
		t.Errorf("favorites answered %+v", a)
	}
	if l := libUp(d); l == nil || l.tab != libFavorites || len(l.stack) != 0 {
		t.Errorf("favorites put up %+v", l)
	}

	setLibUp(d, nil)
	libLast.Store(nil)
	playing = false
	got, err = d.libraryShow("queue")
	if err != nil {
		t.Fatal(err)
	}
	if a := got.(libraryAnswer); a.Tab != "library" || a.Playing || a.Note != libraryNoQueue {
		t.Errorf("the queue with nothing playing answered %+v", a)
	}
	if l := libUp(d); l == nil || l.tab != libArtists {
		t.Errorf("the queue with nothing playing put up %+v, not the library", l)
	}

	got, err = d.libraryShow("")
	if err != nil {
		t.Fatal(err)
	}
	if a := got.(libraryAnswer); a.Tab != "library" || a.Note != "" {
		t.Errorf("no tab answered %+v", a)
	}
}
