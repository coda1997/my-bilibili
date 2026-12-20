package video

import (
	"time"

	"my-bilibili/internal/desktop/design/basic"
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
	basic.OverlayProgress(width, fraction)
}
