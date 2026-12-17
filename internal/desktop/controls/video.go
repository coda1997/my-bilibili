package controls

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

// Progress describes the actual resume target. A multi-part video's total
// duration isn't a substitute for the duration of the recorded part.
type Progress struct {
	Label              string
	Position, Duration time.Duration
	Completed          bool
}

func (p Progress) Fraction() float32 {
	if p.Duration <= 0 {
		return 0
	}
	if p.Completed {
		return 1
	}
	return float32(min(max(p.Position, 0), p.Duration)) / float32(p.Duration)
}

func (p Progress) Draw(width float32) {
	fraction := p.Fraction()
	if fraction <= 0 {
		return
	}
	gui.Box().PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Bottom(0), style.Width(width), style.Height(3), style.Background(style.RGBA(0, 0, 0, .55))).Children(func() {
		gui.Box().Style(style.Width(width*fraction), style.Height(3), style.Background(style.Palette.Accent))
	})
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
