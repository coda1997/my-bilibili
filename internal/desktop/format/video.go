package format

import (
	"fmt"
	"time"
)

func Clock(d time.Duration) string {
	seconds := int(max(time.Duration(0), d) / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func ViewCount(n int64) string { return ShortCount(n) + " 播放" }

func ShortCount(n int64) string {
	if n >= 100000000 {
		return fmt.Sprintf("%.1f亿", float64(n)/1e8)
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1f万", float64(n)/1e4)
	}
	return fmt.Sprintf("%d", n)
}

func PublicationDate(stamp int64, now time.Time) (short, exact string) {
	if stamp <= 0 {
		return "", ""
	}
	date := time.Unix(stamp, 0).In(now.Location())
	exact = date.Format("2006-01-02 15:04")
	if date.Year() != now.Year() {
		return date.Format("2006 年 1 月 2 日"), exact
	}
	days := now.YearDay() - date.YearDay()
	switch {
	case days == 0:
		return "今天", exact
	case days == 1:
		return "昨天", exact
	case days > 1 && days < 7:
		return fmt.Sprintf("%d 天前", days), exact
	default:
		return date.Format("1 月 2 日"), exact
	}
}

// History uses elapsed minutes even for a recording over an hour long.
func HistoryTime(position, duration time.Duration) string {
	clock := func(value time.Duration) string {
		seconds := int(max(value, 0) / time.Second)
		return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	}
	return clock(position) + " / " + clock(duration)
}
