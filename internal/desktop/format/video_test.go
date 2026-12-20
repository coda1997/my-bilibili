package format

import (
	"testing"
	"time"
)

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

func TestTimeAndCounts(t *testing.T) {
	for d, want := range map[time.Duration]string{-1: "00:00", 65 * time.Second: "01:05", time.Hour + time.Second: "1:00:01"} {
		if got := Clock(d); got != want {
			t.Errorf("%s: got %s, want %s", d, got, want)
		}
	}
	if got := HistoryTime(3*time.Second, time.Hour); got != "0:03 / 60:00" {
		t.Error(got)
	}
	for n, want := range map[int64]string{0: "0 播放", 9999: "9999 播放", 10000: "1.0万 播放", 123000000: "1.2亿 播放"} {
		if got := ViewCount(n); got != want {
			t.Errorf("%d: got %s, want %s", n, got, want)
		}
	}
}
