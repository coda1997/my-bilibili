package navigation

import (
	"time"

	"my-bilibili/internal/catalog"
)

var durations = [...]struct {
	label      string
	start, end time.Duration
}{
	{"全部", 0, 0},
	{"10 分钟内", 0, 10 * time.Minute},
	{"10–30 分钟", 10 * time.Minute, 30 * time.Minute},
	{"30 分钟以上", 30 * time.Minute, 0},
}

const DurationCount = len(durations)

func DurationLabel(index int) string { return durations[index].label }

func FilterDuration(cards []catalog.Summary, index int) []catalog.Summary {
	if index == 0 {
		return cards
	}
	filter := durations[index]
	var matches []catalog.Summary
	for _, card := range cards {
		if card.Duration > 0 && card.Duration >= filter.start && (filter.end == 0 || card.Duration < filter.end) {
			matches = append(matches, card)
		}
	}
	return matches
}
