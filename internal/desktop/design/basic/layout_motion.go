package basic

import (
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

// The mount owns the timeline so a reversal starts at the current rectangle.
// Resizing creates a new mount already at the requested destination.
func TheaterProgress(initial bool, expanded func() bool) func() float32 {
	value := func(on bool) float32 {
		if on {
			return 1
		}
		return 0
	}
	progress := gui.NewAnimated(value(initial), gui.Animation{Duration: 200 * time.Millisecond, Ease: gui.EaseInOut})
	gui.Watch(expanded, func(next, _ bool) { progress.Set(value(next)) })
	return progress.Get
}

var AboveDetails = style.ZIndex(1)

func TheaterFrame(viewport func() gui.Rect, origin gui.Rect, progress func() float32) style.Attr {
	return style.Of(style.Position(style.Absolute), style.Left(0), style.Top(0), AboveDetails, style.Overflow(style.Clip), style.Dynamic(func() style.Attr {
		r := viewport()
		return style.Of(style.X(r.X-origin.X), style.Y(r.Y-origin.Y), style.Width(r.W), style.Height(r.H), style.Radius(13*(1-progress())))
	}))
}

// FitPicture scales the already mounted video and its danmaku together. The
// viewport may gain black bars while the image retains its aspect ratio.
func FitPicture(viewport func() gui.Rect, width, height float32) style.Attr {
	return gui.LivePose(func() style.Transform {
		r := viewport()
		return style.Transform{X: (r.W - width) / 2, Y: (r.H - height) / 2, Scale: min(r.W/width, r.H/height)}
	})
}

func RevealDetails(progress func() float32) style.Attr {
	return gui.LiveOpacity(func() float32 { return 1 - progress() })
}

// Sample a departing layout without subscribing the replacement to scrolling.
func ScrollOffset(scroll *gui.ScrollState) float32 { return gui.Untrack(scroll.Y) }

func AtScrollTarget(scroll *gui.ScrollState, y float32) bool {
	return ScrollOffset(scroll) == min(max(0, y), gui.Untrack(scroll.MaxY))
}

func Reflow() style.Attr {
	alpha := gui.NewAnimated(.78, gui.Animation{Duration: 140 * time.Millisecond, Ease: gui.EaseOut})
	alpha.Set(1)
	return gui.LiveOpacity(alpha)
}

// Keep the same keyed rail during a reversal. Its exit takes no layout
// space, so the cards are laid out once, at their destination width.
func SidebarTransition(visible func() bool, build func(gui.Element)) {
	c := gui.Current()
	gui.For(func() []bool {
		if visible() {
			return []bool{true}
		}
		return nil
	}, func(on bool) bool { return on }, func(bool) {
		rail := gui.Column().Style(style.ZIndex(1), style.Overflow(style.Clip))
		rail.Style(style.Dynamic(func() style.Attr {
			if c.Preferences().ReduceMotion {
				return style.Attr{}
			}
			// A departing rail with its own background keeps its labels legible above the new cards.
			return style.Of(style.Enter(style.X(-18), style.Opacity(0)),
				style.Exit(style.Background(f.Rail), style.Pose(style.Transform{XPercent: -100})),
				gui.Animate(&gui.Transition{Pose: true, Opacity: true, Animation: gui.Animation{Duration: 160 * time.Millisecond, Ease: gui.EaseOut}}))
		}))
		build(rail)
	})
}
