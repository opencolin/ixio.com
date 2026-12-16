package update

import (
	"context"
	"errors"
	"testing"
)

// An Ixio build never asks upstream Magpie's feed or GitHub for a release:
// what they hold is genuinely signed, and Ixio would install it.
func TestUpdatesOffInIxio(t *testing.T) {
	updatesOff = true
	t.Cleanup(func() { updatesOff = false })
	t.Setenv("MAGPIE_UPDATE_FEED", "")
	for name, f := range map[string]func() (*Release, error){
		"Latest":       func() (*Release, error) { return Latest(context.Background()) },
		"LatestEvery":  func() (*Release, error) { return LatestEvery(context.Background(), "") },
		"LatestStable": func() (*Release, error) { return LatestStable(context.Background()) },
	} {
		if rel, err := f(); rel != nil || !errors.Is(err, ErrUpdatesOff) {
			t.Fatalf("%s: %v, %v", name, rel, err)
		}
	}
}
