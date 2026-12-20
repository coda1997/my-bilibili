package navigation

import gui "github.com/egoist/mygo/ui"

// WakeOnScroll schedules demand collection on the next owner tick, including
// kinetic and keyboard scrolling inside retained views.
func WakeOnScroll(scroll *gui.ScrollState, wake func()) {
	if wake != nil {
		gui.Effect(func() {
			_ = scroll.Y()
			wake()
		})
	}
}
