package basic

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
)

// Slider centers the track in the full hit area. A zero step is continuous.
func Slider(value *gui.Signal[float64], minimum, maximum, step float64) gui.Element {
	context := gui.Current()
	slider := StepSlider(value, minimum, maximum, step)
	if maximum <= minimum {
		return slider.Disabled(true)
	}
	return slider.Draw(func(p *gui.Painter, r gui.Rect) {
		const thumbWidth = 20 // StepSlider maps pointer positions between the end caps.
		fraction := float32(max(0, min(1, (value.Peek()-minimum)/(maximum-minimum))))
		filled := thumbWidth/2 + (r.W-thumbWidth)*fraction
		y := r.Y + r.H/2
		track := gui.Rect{X: r.X, Y: y - 2.5, W: r.W, H: 5}
		unfilled := style.RGBA(255, 255, 255, .30)
		if p.Preferences().HighContrast {
			unfilled = style.RGBA(255, 255, 255, .65)
		}
		p.Fill(track, unfilled, track.H/2)
		track.W = filled
		x := r.X + filled
		if context.Direction() == gui.RightToLeft {
			x = r.X + r.W - filled
			track.X = x
		}
		p.Fill(track, style.Palette.Accent, track.H/2)
		radius := float32(8)
		if p.Pressed() {
			radius = 10
		}
		thumb := gui.Rect{X: x - thumbWidth/2, Y: y - radius, W: thumbWidth, H: 2 * radius}
		p.Shadow(thumb, radius, 0, 1, 3, 0, style.RGBA(0, 0, 0, .28))
		p.Fill(thumb, style.RGB(255, 255, 255), radius)
	})
}

func StepSlider(value *gui.Signal[float64], minimum, maximum, step float64) gui.Element {
	if step <= 0 {
		return gui.Slider(value, minimum, maximum)
	}
	slider := gui.StepSlider(value, minimum, maximum, step)
	return slider.OnKey(func(event gui.KeyEvent) bool {
		if event.Mods != 0 || event.Key != gui.KeyPageUp && event.Key != gui.KeyPageDown {
			return false
		}
		page := max(step, (maximum-minimum)/10)
		if event.Key == gui.KeyPageDown {
			page = -page
		}
		current := value.Peek()
		target := max(minimum, min(maximum, current+page))
		// Compare decimal ticks, not the binary product (3 * 0.1 can exceed 0.3).
		scale := math.Pow10(max(decimals(minimum), decimals(step)))
		ticks := math.Round((target - minimum) / step)
		next := math.Round((minimum+ticks*step)*scale) / scale
		if next > maximum {
			next = math.Round((next-step)*scale) / scale
		}
		if next != current {
			value.Set(next)
			slider.SetChanged()
		}
		return true
	})
}

func decimals(value float64) int {
	_, fraction, _ := strings.Cut(strconv.FormatFloat(value, 'f', -1, 64), ".")
	return len(fraction)
}
