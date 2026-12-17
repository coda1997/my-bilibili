package controls

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

var durations = [...]struct {
	label      string
	start, end time.Duration
}{
	{"全部", 0, 0},
	{"10 分钟内", 0, 10 * time.Minute},
	{"10–30 分钟", 10 * time.Minute, 30 * time.Minute},
	{"30 分钟以上", 30 * time.Minute, 0},
}

func DurationLabel(index int) string { return durations[index].label }

func FilterDuration(cards []catalog.Summary, index int) []catalog.Summary {
	if index == 0 {
		return cards
	}
	filter := durations[index]
	var matches []catalog.Summary
	for _, card := range cards {
		if card.Duration > 0 && card.Duration >= filter.start && (filter.end == 0 || card.Duration < filter.end) {
			matches = append(matches, card)
		}
	}
	return matches
}

func DurationFilters(selected int, disabled bool, choose func(int)) {
	for index, filter := range durations {
		active := index == selected
		button := gui.ButtonBase().Label(filter.label).AccessSelected(active).Disabled(disabled).Style(style.Height(29), style.PaddingX(10), style.Radius(15), style.Align(style.Center))
		color := style.Palette.Text
		if active {
			button.Style(style.Background(style.Palette.Text))
			color = style.Palette.Background
		} else {
			button.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
		}
		button.Children(func() { gui.Text(filter.label).Style(style.FontSize(13), style.TextColor(color)) })
		button.OnClick(func() {
			if !active {
				choose(index)
			}
		})
	}
}

func Clock(d time.Duration) string {
	seconds := int(max(time.Duration(0), d) / time.Second)
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func ViewCount(n int64) string {
	if n >= 100000000 {
		return fmt.Sprintf("%.1f 亿播放", float64(n)/1e8)
	}
	if n >= 10000 {
		return fmt.Sprintf("%.1f 万播放", float64(n)/1e4)
	}
	return fmt.Sprintf("%d 播放", n)
}
