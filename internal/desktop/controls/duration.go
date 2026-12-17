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
	ToolbarGroup().FocusGroup(gui.Horizontal).Children(func() {
		for index, filter := range durations {
			active := index == selected
			button := gui.ButtonBase().Label(filter.label).AccessSelected(active).Disabled(disabled).Style(style.PaddingX(10), Segment(func() bool { return active }))
			button.Children(func() { gui.Text(filter.label).Style(style.FontSize(13), style.TextColor(style.Palette.Text)) })
			button.OnClick(func() {
				if !active {
					choose(index)
				}
			})
		}
	})
}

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

func DurationMenu(selected int, disabled bool, choose func(int)) {
	title := DurationLabel(selected)
	if selected == 0 {
		title = "全部时长"
	}
	button := gui.ButtonBase().Key("duration-menu").Label(title).AccessSelected(selected != 0).Disabled(disabled).Style(style.Height(34), style.Radius(17), style.Background(style.Palette.Surface), style.PaddingX(12), style.Gap(8), style.Align(style.Center), BrowseInteraction)
	button.Children(func() {
		gui.Text(title).Style(style.FontSize(13), style.TextColor(style.Palette.Text))
		gui.Text("⌄").Style(Caption)
	})
	button.PopoverMenuButton(func(m *gui.Menu) {
		for i, filter := range durations {
			m.Item(filter.label).Radio(i == selected).OnClick(func() { choose(i) })
		}
	}, gui.PopoverMenuButtonOptions{Panel: Panel})
}
