package controls

import (
	"math"
	"strconv"
	"strings"

	gui "github.com/egoist/mygo/ui"
)

func StepSlider(value *gui.Signal[float64], minimum, maximum, step float64) gui.Element {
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
		next := minimum + math.Round((target-minimum)/step)*step
		if next > maximum {
			next -= step
		}
		scale := math.Pow10(max(decimals(minimum), decimals(step)))
		next = math.Round(next*scale) / scale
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
