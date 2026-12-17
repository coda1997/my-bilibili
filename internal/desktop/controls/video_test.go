package controls

import (
	"testing"
	"time"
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

func TestPublicationDateUsesLocalDates(t *testing.T) {
	now := time.Date(2026, 3, 10, 0, 1, 0, 0, time.FixedZone("local", 8*3600))
	for days, want := range map[int]string{0: "今天", 1: "昨天", 2: "2 天前", 7: "3 月 3 日", 70: "2025 年 12 月 30 日"} {
		stamp := now.AddDate(0, 0, -days)
		if got, exact := PublicationDate(stamp.Unix(), now); got != want || exact != stamp.Format("2006-01-02 15:04") {
			t.Errorf("%d days ago: %q, %q", days, got, exact)
		}
	}
	if short, exact := PublicationDate(0, now); short != "" || exact != "" {
		t.Fatal("missing date shown")
	}
}
