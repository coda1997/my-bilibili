package video

import (
	"testing"
)

func TestProgressUsesKnownDurationAndClampsPosition(t *testing.T) {
	for _, test := range []struct {
		progress Progress
		fraction float32
	}{
		{Progress{}, 0}, {Progress{Completed: true}, 0}, {Progress{Position: -2, Duration: 4}, 0},
		{Progress{Position: 1, Duration: 4}, .25}, {Progress{Position: 6, Duration: 4}, 1}, {Progress{Completed: true, Duration: 4}, 1},
	} {
		if got := test.progress.Fraction(); got != test.fraction {
			t.Errorf("%+v has fraction %v", test.progress, got)
		}
	}
}
