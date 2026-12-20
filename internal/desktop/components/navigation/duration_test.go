package navigation

import (
	"slices"
	"testing"
	"time"

	"my-bilibili/internal/catalog"
)

func TestDurationIntervals(t *testing.T) {
	cards := []catalog.Summary{{Duration: 0}, {Duration: -1}, {Duration: 10*time.Minute - 1}, {Duration: 10 * time.Minute}, {Duration: 30*time.Minute - 1}, {Duration: 30 * time.Minute}}
	for index, want := range [][]catalog.Summary{cards, cards[2:3], cards[3:5], cards[5:]} {
		if got := FilterDuration(cards, index); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", DurationLabel(index), got, want)
		}
	}
}
