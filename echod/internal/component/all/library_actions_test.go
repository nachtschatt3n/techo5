//go:build !dot && !spot

package all

import (
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

// library_show is on the devices that draw the music library.
func TestTheLibraryActionRegisters(t *testing.T) {
	var got []string
	for _, a := range component.Default().Actions() {
		got = append(got, a.Name)
	}
	if !slices.Contains(got, "library_show") {
		t.Error("action library_show is not registered on this device")
	}
}
