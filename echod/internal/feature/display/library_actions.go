//go:build !dot && !spot

package display

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
)

// The music library's action for Home Assistant: library_show puts the library up on a tab, as the Now
// Playing page's Library button and then a tap on the tab do, so that a voice assistant can answer
// "show me the queue" on the screen it was asked at. It answers with the tab it put up and whether
// Music Assistant is playing here, which the queue is the queue of. Registered with the Show's other
// actions (Display.Actions in night_show.go).

// libraryNoQueue is what library_show says when it was asked for the queue with nothing of Music
// Assistant's playing here: there is no queue to show, so the library is up as the Library button opens
// it instead.
const libraryNoQueue = "nothing is playing from Music Assistant here, so there is no queue: the library is up instead"

// libraryShowTabs are library_show's tab names, and the tab each opens. library is the library as it was
// left, as the Library button opens it.
var libraryShowTabs = map[string]int{
	"library": libLeft, "artists": libArtists, "albums": libAlbums, "playlists": libPlaylists,
	"tracks": libTracks, "radio": libRadio, "search": libSearch, "podcasts": libPodcasts,
	"audiobooks": libAudiobooks, "favorites": libFavorites, "recent": libRecent, "queue": libQueue,
}

// libraryShowNames is the tab names in the order the action's help gives them.
const libraryShowNames = "library, queue, search, favorites, recent, artists, albums, playlists, tracks, radio, podcasts or audiobooks"

// libraryAnswer is what library_show says: the tab it put up, whether Music Assistant is playing on this
// device (so the queue is this device's), and a note when it put up something other than what was asked.
type libraryAnswer struct {
	Tab     string `json:"tab"`
	Playing bool   `json:"playing"`
	Note    string `json:"note,omitempty"`
}

// libMAPlaying is whether this device's page is a Music Assistant track, or another of Home Assistant's
// players followed, whose queue the Queue button opens (queueShown); a variable for the tests.
var libMAPlaying = func() bool {
	rd := home.Get().Radio()
	return rd.MA || rd.Followed
}

func (d *Display) libraryActions() []*esphome.Action {
	return []*esphome.Action{{
		Name: "library_show",
		Args: []esphome.Arg{
			{Name: "tab", Type: esphome.ArgString, Example: "queue",
				Description: libraryShowNames + "; empty is library"},
		},
		Answers: true,
		Run:     func(c esphome.Call) (any, error) { return d.libraryShow(c.String("tab")) },
	}}
}

// libraryShow is the library_show action.
func (d *Display) libraryShow(tab string) (any, error) {
	name := strings.ToLower(strings.TrimSpace(tab))
	if name == "" {
		name = "library"
	}
	at, ok := libraryShowTabs[name]
	if !ok {
		return nil, fmt.Errorf("library: no tab %q; use %s", tab, libraryShowNames)
	}
	if _, set := libClient(); !set {
		return nil, errors.New("library: Music Assistant is not set up on this device")
	}
	a := libraryAnswer{Tab: name, Playing: libMAPlaying()}
	if at == libQueue && !a.Playing {
		at, a.Tab, a.Note = libLeft, "library", libraryNoQueue
	}
	slog.Info("screen: music library asked for", "tab", a.Tab)
	d.reopenLibraryOn(at)
	return a, nil
}
