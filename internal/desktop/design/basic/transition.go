package basic

import (
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	f "my-bilibili/internal/desktop/design/internal/foundation"
)

// A thumbnail instance, rather than a video ID, identifies the exact row
// clicked. A fresh row on Back can never pick up a departing poster.
type thumbnailKey struct{ element gui.Element }

func ThumbnailSource(el gui.Element) {
	el.Style(gui.Animate(&gui.Transition{Match: thumbnailKey{el}}))
}

type CoverOrigin struct {
	key    thumbnailKey
	window gui.Size
	until  time.Time
	lift   bool
}

func CaptureCover(el gui.Element) CoverOrigin {
	shown := el.Shown()
	if shown.Empty() {
		return CoverOrigin{}
	}
	c := gui.Current()
	if c.Preferences().ReduceMotion {
		return CoverOrigin{}
	}
	// Keep the hidden part of a scrolled thumbnail under the window toolbar.
	return CoverOrigin{key: thumbnailKey{el}, window: c.Size().Peek(), until: c.Now().Add(240 * time.Millisecond), lift: shown.Y == 0}
}

// The pending page and the mounted player share one deadline. MyGo picks up
// the last displayed rectangle on remount and lifts only the incoming image.
func (origin CoverOrigin) Poster(el gui.Element) {
	c := gui.Current()
	remaining := origin.until.Sub(c.Now())
	if remaining <= 0 || c.Size().Peek() != origin.window {
		return
	}
	el.Style(gui.Animate(&gui.Transition{Match: origin.key, Fly: origin.lift, ScaleContent: origin.lift,
		Animation: gui.Animation{Duration: remaining, Ease: gui.EaseOut}}))
}

// Observe paints without requesting extra frames while a video buffers.
func AwaitPicture(waiting, presented func() bool, reveal func()) {
	gui.Show(waiting, func() {
		gui.AfterFrame(func() {
			if presented() {
				reveal()
			}
		})
	})
}

func RestoreFocus(item gui.Element) {
	item.AutoFocus(gui.FocusOptions{PreventScroll: true})
	item.Children(func() {
		alpha := gui.NewAnimated(.85, gui.Animation{Duration: 600 * time.Millisecond, Ease: gui.EaseOut, NonMotion: true})
		gui.Box().PassThrough(true).Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Size(style.Fill),
			style.Radius(f.ItemRadius), style.BorderWidth(2), style.BorderColor(style.Palette.Accent), gui.LiveOpacity(alpha))
		alpha.Set(0)
	})
}
