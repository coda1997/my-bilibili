package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/controls"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/playback"
)

func (v *View) popup(anchor gui.Element, open *gui.Signal[bool], key string, content func()) {
	anchor.HasPopup(gui.PopupMenu).OnClick(func() {
		if open.Peek() {
			v.setMenu(nil)
		} else {
			v.setMenu(open)
		}
		v.clearClick()
		v.active()
	})
	gui.Popover(anchor, open, func(panel gui.Element) {
		panel.Key(key)
		content()
	})
}

func (v *View) transport(width float32, partsMenu bool) {
	mount := v.mount
	current := mount.current
	white := style.RGB(242, 245, 249)
	secondary := style.RGB(187, 196, 210)
	disabled := func() bool { return !usable(current.Get().State) }
	closing := func() bool { return closed(current.Get().State) }
	multiPart := func() bool { return !v.RealContent || len(current.Get().Video.Parts) > 1 }
	v.seekControl(width)
	row := gui.Row().Style(style.Gap(6), style.Align(style.Center))
	if v.RealContent {
		row.Style(style.Width(width), style.Wrap(true))
	}
	row.Children(func() {
		toggle := func() string {
			frame := current.Get()
			if frame.DesiredPlaying {
				return v.words("Pause", "暂停")
			}
			if v.RealContent && frame.Playback.State == playback.Ended {
				return "重新播放"
			}
			return v.words("Play", "播放")
		}
		gui.Button(toggle).Key("play-toggle").Style(style.Height(32), style.MinWidth(48)).Tooltip(v.words("Play or pause (Space)", "播放或暂停（空格）")).
			Disabled(disabled).OnClick(func() { v.action(v.Player.Toggle) })
		gui.Show(multiPart, func() {
			nextDisabled := func() bool {
				frame := current.Get()
				parts := frame.Video.Parts
				return len(parts) == 0 || frame.SelectedPart == parts[len(parts)-1].ID || !partsReady(frame.State)
			}
			gui.Button(v.words("Next", "下一集")).Key("next-part").Style(style.Height(32), style.MinWidth(44)).Tooltip(v.words("Next part", "播放下一集")).
				Disabled(nextDisabled).OnClick(func() { v.action(v.Player.NextPart) })
		})
		gui.Text(func() string {
			return clockText(mount.position.Get()) + " / " + clockText(current.Get().Playback.Duration)
		}).Style(style.FontSize(12), style.TextColor(white))
		gui.Box().Style(style.Grow(1))
		if partsMenu {
			gui.Show(multiPart, func() {
				parts := gui.Button(v.words("Parts", "分集")).Key("parts-menu").Style(style.Height(32)).Tooltip(v.words("Choose a part", "选择分集")).
					Disabled(func() bool { return !partsReady(current.Get().State) })
				v.popup(parts, v.partsOpen, "parts-popup", func() { v.partButtons(true, 240) })
			})
		}
		speedLabel := v.words("Playback speed", "播放速度")
		speed := gui.Button(func() string { return strconv.FormatFloat(current.Get().Rate, 'f', -1, 64) + "×" }).Key("speed-menu").
			Style(style.Height(32), style.MinWidth(48)).Label(speedLabel).Tooltip(speedLabel).Disabled(disabled)
		v.popup(speed, v.speedOpen, "speed-popup", func() {
			gui.Column().Style(style.Gap(4)).Children(func() {
				for _, rate := range []float64{.5, .75, 1, 1.25, 1.5, 2} {
					key := strconv.FormatFloat(rate, 'f', -1, 64)
					gui.Button(key+"×").Key("speed-"+key).Label(v.words("Set speed "+key+"×", "设置速度 "+key+"×")).
						Style(style.Width(110), style.Height(32)).AccessSelected(func() bool { return rate == current.Get().Rate }).OnClick(func() {
						v.speedOpen.Set(false)
						v.action(func() error { return v.Player.SetRate(rate) })
					})
				}
			})
		})
		if v.RealContent {
			v.quality()
		}
		mute := func() string {
			if current.Get().Volume == 0 {
				return v.words("Unmute", "恢复音量")
			}
			return v.words("Mute", "静音")
		}
		gui.Button(mute).Key("mute-toggle").Style(style.Height(32)).Tooltip(v.words("Mute or restore volume (M)", "静音或恢复音量（M）")).
			Disabled(disabled).OnClick(func() { v.action(v.Player.ToggleMute) })
		controls.StepSlider(v.volume.value, 0, 1, .05).Key("volume-slider").Style(style.Width(80), style.Height(28)).Label(v.words("Volume", "音量")).
			Disabled(disabled).OnPointer(v.volume.capture).OnChange(func() {
			if usable(current.Peek().State) {
				v.action(func() error { return v.Player.SetVolume(v.volume.value.Peek()) })
			}
		})
		full := v.words("Fullscreen", "全屏")
		if current.Peek().full {
			full = v.words("Exit full", "退出全屏")
		}
		gui.Button(full).Key("fullscreen-toggle").Style(style.Height(32)).Tooltip(v.words("Toggle fullscreen (F)", "切换全屏（F）")).
			Disabled(closing).OnClick(func() { v.fullscreen(!v.Fullscreen()) })
	})
	gui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		gui.Text(func() string {
			frame := current.Get()
			return v.words("Playing: ", "正在播放：") + v.partTitle(frame.State, frame.PlaybackPart)
		}).Key("playback-part").Style(style.FontSize(11), style.TextColor(secondary), style.SingleLine(true), style.Grow(1))
		gui.DynamicOn(func() *danmakuview.View { return current.Get().danmaku }, func(overlay *danmakuview.View) {
			if overlay == nil {
				return
			}
			menu := gui.Button(v.words("Danmaku", "弹幕")).Key("danmaku-menu").Style(style.Height(32)).
				Tooltip(v.words("Show or configure danmaku", "显示或设置弹幕")).Disabled(closing)
			v.popup(menu, v.danmakuOpen, "danmaku-popup", func() {
				overlay.Controls(closing, func() {
					v.clearClick()
					v.active()
					v.Refresh()
				})
			})
		})
	})
	if v.RealContent {
		gui.Row().Style(style.Width(width), style.Wrap(true), style.Gap(12)).Children(func() {
			gui.Text(func() string {
				frame := current.Get()
				if frame.PlaybackQuality == "" {
					return "实际画质：待确认"
				}
				return "实际画质：" + qualityName(frame.State, frame.PlaybackQuality)
			}).Key("playback-quality").Style(style.FontSize(11), style.TextColor(secondary))
			gui.Show(func() bool {
				frame := current.Get()
				return frame.SelectedQuality != frame.PlaybackQuality
			}, func() {
				gui.Text(func() string {
					frame := current.Get()
					return "请求画质：" + qualityName(frame.State, frame.SelectedQuality)
				}).Key("selected-quality").Style(style.FontSize(11), style.TextColor(white))
			})
		})
	}
}

func (slider *sliderState) capture(event gui.PointerEvent) {
	switch event.Kind {
	case gui.PointerPress:
		slider.pressed = event.Button == 0
	case gui.PointerCancel, gui.PointerRelease:
		slider.pressed = false
	}
}

func seekLimit(duration time.Duration) float64 {
	if duration <= 0 {
		return 1
	}
	return duration.Seconds()
}

func seekSample(state app.State) float64 {
	return max(0., min(seekLimit(state.Playback.Duration), state.Playback.Position.Seconds()))
}

func (v *View) seekControl(width float32) {
	current := v.mount.current
	type limits struct {
		maximum float64
		epoch   uint64
	}
	gui.DynamicOn(func() limits {
		frame := current.Get()
		return limits{seekLimit(frame.Playback.Duration), frame.seekEpoch}
	}, func(bounds limits) {
		controls.StepSlider(v.seek.value, 0, bounds.maximum, .1).Key("seek-slider").Style(style.Width(width), style.Height(28)).
			Label(v.words("Seek position", "播放进度")).Disabled(func() bool { return !seekable(current.Get().State) }).
			OnPointer(v.seek.capture).OnChange(func() {
			if seekable(current.Peek().State) {
				position := time.Duration(max(0., min(bounds.maximum, v.seek.value.Peek())) * float64(time.Second))
				v.action(func() error { return v.Player.Seek(position) })
			}
		})
	})
}

func qualityByID(state app.State, id app.QualityID) (app.Quality, bool) {
	for _, quality := range state.Qualities {
		if quality.ID == id {
			return quality, true
		}
	}
	return app.Quality{}, false
}

func qualityName(state app.State, id app.QualityID) string {
	if id == "" {
		return "默认画质"
	}
	if quality, ok := qualityByID(state, id); ok {
		return quality.Label
	}
	return "暂不可用"
}

func (v *View) quality() {
	current := v.mount.current
	disabled := func() bool { return !qualityReady(current.Get().State) }
	menu := gui.Button("画质").Key("quality-menu").Style(style.Height(32)).Tooltip("选择画质").Disabled(disabled)
	v.popup(menu, v.qualityOpen, "quality-popup", func() {
		gui.Column().Style(style.Gap(4)).Children(func() {
			choices := gui.NewMemoFunc(func() []app.Quality { return current.Get().Qualities }, slices.Equal[[]app.Quality])
			gui.Dynamic(func() {
				for index, choice := range choices.Get() {
					label := func() string {
						frame := current.Get()
						switch choice.ID {
						case frame.PlaybackQuality:
							return choice.Label + " · 当前播放"
						case frame.SelectedQuality:
							return choice.Label + " · 已请求"
						}
						return choice.Label
					}
					gui.Button(label).Key(fmt.Sprintf("quality-%d", index)).Style(style.Width(240), style.Height(32)).
						AccessSelected(func() bool { return choice.ID == current.Get().SelectedQuality }).Disabled(disabled).OnClick(func() {
						v.qualityOpen.Set(false)
						v.action(func() error { return v.Player.SelectQuality(choice.ID) })
					})
				}
			})
		})
	})
}

func (v *View) parts(width float32) {
	background, text := style.RGB(255, 255, 255), ink
	if v.RealContent {
		background, text = style.Palette.Surface, style.Palette.Text
	}
	gui.Column().Key("parts-panel").Style(style.Width(width), style.Padding(14), style.Gap(10), style.Background(background)).Children(func() {
		gui.Text(v.words("Parts", "分集")).Style(style.FontSize(16), style.TextColor(text))
		v.partButtons(false, max(width-28, 1))
	})
}

func (v *View) partButtons(popup bool, width float32) {
	current := v.mount.current
	parts := gui.NewMemoFunc(func() []catalog.Part { return current.Get().Video.Parts }, slices.Equal[[]catalog.Part])
	selected := gui.NewMemo(func() catalog.PartID { return current.Get().SelectedPart })
	playing := gui.NewMemo(func() catalog.PartID { return current.Get().PlaybackPart })
	disabled := gui.NewMemo(func() bool { return !partsReady(current.Get().State) })
	gui.Column().Style(style.Gap(6)).Children(func() {
		gui.Dynamic(func() {
			for index, part := range parts.Get() {
				key := "list-part-" + string(part.ID)
				if popup {
					key = "part-" + string(part.ID)
				}
				title := fmt.Sprintf("P%d · %s", index+1, part.Title)
				label := func() string {
					if part.ID == playing.Get() {
						return title + v.words(" · playing", " · 正在播放")
					}
					if part.ID == selected.Get() {
						return title + v.words(" · requested", " · 已请求")
					}
					return title
				}
				button := gui.Button(label).Key(key).Style(style.Height(36), style.MinWidth(220)).Tooltip(label).
					AccessSelected(func() bool { return part.ID == selected.Get() }).Disabled(disabled)
				if v.RealContent {
					button.Style(style.Width(width))
				}
				button.OnClick(func() {
					v.partsOpen.Set(false)
					v.action(func() error { return v.Player.SelectPart(part.ID) })
				})
			}
		})
	})
}
