package desktop

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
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
	place := gui.Placement{}
	if v.RealContent {
		place = gui.Placement{Side: gui.SideTop, Align: style.Center, Offset: seekHeight + playerBarTop + playerBarGap + 8}
	}
	gui.Popover(anchor, open, func(panel gui.Element) {
		panel.Key(key)
		if open != v.danmakuOpen {
			panel.FocusGroup(gui.Vertical)
		}
		if !v.RealContent {
			panel.Style(controls.Panel)
			content()
			return
		}
		panel.Style(style.BorderWidth(0), style.Padding(6))
		if open == v.danmakuOpen {
			panel.Style(style.Padding(10, 16))
		}
		playerGlass(panel, 17, .86)
		c := gui.Current()
		theme := gui.DarkTheme()
		theme.TextMuted = style.Hex("#d1d1d6")
		gui.Themed(func() *gui.Theme {
			return theme.WithPreferences(c.Preferences()).WithAccent(c.Theme().Accent)
		}).Style(style.Background(style.Transparent), style.Overflow(style.Scroll)).Children(content)
	}, place)
}

func playerMenuRow(width float32, playing func() bool) gui.Element {
	button := gui.ButtonBase().Style(style.Width(width), style.Height(32), style.Radius(11), style.PaddingX(10), style.Gap(6),
		style.Align(style.Center), style.Justify(style.Start), style.Dynamic(func() style.Attr {
			if playing() {
				return style.Background(style.RGBA(255, 255, 255, .15))
			}
			return style.Background(style.Transparent)
		}), style.Hover(style.Background(style.RGBA(255, 255, 255, .20))), style.Pressed(style.Background(style.RGBA(255, 255, 255, .28))))
	button.Children(func() {
		gui.Text(func() string {
			if playing() {
				return "✓"
			}
			return ""
		}).Style(style.Width(15), style.FontWeight(style.Bold))
	})
	return button
}

func (v *View) transportIcon(key string, label func() string, icon func() *gui.SVG) gui.Element {
	if !v.RealContent {
		return gui.Button(label).Key(key).Style(style.Height(32), style.MinWidth(48))
	}
	button := gui.ButtonBase().Key(key).Label(label).Style(style.Size(32), style.Radius(14), style.Hover(style.Background(style.RGBA(255, 255, 255, .16))), style.Pressed(style.Background(style.RGBA(255, 255, 255, .25))))
	button.Children(func() { gui.Icon(icon).Style(style.Size(18), style.TextColor(style.Hex("#ffffff"))) })
	return v.playbackButton(button)
}

func (v *View) menuButton(key string, label func() string) gui.Element {
	if !v.RealContent {
		return gui.Button(label).Key(key).Style(style.Height(32))
	}
	button := gui.ButtonBase().Key(key).Label(label).Style(style.Height(32), style.PaddingX(4), style.MinWidth(28), style.Radius(14), style.Hover(style.Background(style.RGBA(255, 255, 255, .16))), style.Pressed(style.Background(style.RGBA(255, 255, 255, .25))))
	button.Children(func() {
		gui.Text(label).Style(style.FontSize(13), style.FontWeight(550), style.TextColor(style.Hex("#ffffff")))
	})
	return v.playbackButton(button)
}

func (v *View) transport(width float32, partsMenu bool) {
	current := v.mount.current
	white := style.RGB(242, 245, 249)
	secondary := style.RGB(187, 196, 210)
	disabled := func() bool { return !usable(current.Get().State) }
	closing := func() bool { return closed(current.Get().State) }
	multiPart := func() bool { return !v.RealContent || len(current.Get().Video.Parts) > 1 }
	v.seekControl(width)
	row := gui.Row().Style(style.Gap(6), style.Align(style.Center))
	if v.RealContent {
		row.Style(style.Width(width), style.Wrap(true))
		if width < 690 {
			row.Style(style.Gap(2))
		}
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
		v.transportIcon("play-toggle", toggle, func() *gui.SVG {
			if current.Get().DesiredPlaying {
				return pauseIcon
			}
			return playIcon
		}).Tooltip(v.words("Play or pause (Space)", "播放或暂停（空格）")).
			Disabled(disabled).OnClick(func() { v.action(v.Player.Toggle) })
		gui.Show(multiPart, func() {
			nextDisabled := func() bool {
				frame := current.Get()
				parts := frame.Video.Parts
				return len(parts) == 0 || frame.SelectedPart == parts[len(parts)-1].ID || !partsReady(frame.State)
			}
			v.transportIcon("next-part", func() string { return v.words("Next", "下一集") }, func() *gui.SVG { return nextIcon }).Tooltip(v.words("Next part", "播放下一集")).
				Disabled(nextDisabled).OnClick(func() { v.action(v.Player.NextPart) })
		})
		gui.Text(func() string {
			position := time.Duration(v.seek.value.Get() * float64(time.Second))
			return controls.Clock(position) + " / " + controls.Clock(current.Get().Playback.Duration)
		}).Style(style.FontSize(12), style.TextColor(white))
		gui.Box().Style(style.Grow(1))
		if partsMenu {
			gui.Show(multiPart, func() {
				parts := v.menuButton("parts-menu", func() string { return v.words("Parts", "分集") }).Tooltip(v.words("Choose a part", "选择分集")).
					Disabled(func() bool { return !partsReady(current.Get().State) })
				v.popup(parts, v.partsOpen, "parts-popup", func() { v.partButtons(true, 240, parts.Focused()) })
			})
		}
		speedLabel := v.words("Playback speed", "播放速度")
		speed := v.menuButton("speed-menu", func() string { return strconv.FormatFloat(current.Get().Rate, 'f', -1, 64) + "×" }).
			Style(style.Height(32), style.MinWidth(36)).Label(speedLabel).Tooltip(speedLabel).Disabled(disabled)
		v.popup(speed, v.speedOpen, "speed-popup", func() {
			gui.Column().Style(style.Gap(4)).Children(func() {
				for _, rate := range []float64{.5, .75, 1, 1.25, 1.5, 2} {
					key := strconv.FormatFloat(rate, 'f', -1, 64)
					selected := func() bool { return rate == current.Get().Rate }
					var button gui.Element
					if v.RealContent {
						button = playerMenuRow(110, selected)
						button.Children(func() { gui.Text(key + "×") })
					} else {
						button = gui.Button(key+"×").Style(style.Width(110), style.Height(32))
					}
					button.Key("speed-" + key).Label(v.words("Set speed "+key+"×", "设置速度 "+key+"×")).AccessSelected(selected).OnClick(func() {
						v.speedOpen.Set(false)
						v.action(func() error { return v.Player.SetRate(rate) })
					})
					if speed.Focused() && rate == current.Peek().Rate {
						button.AutoFocus()
					}
				}
			})
		})
		if v.RealContent {
			v.danmakuMenu(current, closing)
			v.quality(width < 690)
		}
		mute := func() string {
			if current.Get().Volume == 0 {
				return v.words("Unmute", "恢复音量")
			}
			return v.words("Mute", "静音")
		}
		gui.Row().Style(style.Align(style.Center), style.Gap(3), style.Shrink(0)).Children(func() {
			v.transportIcon("mute-toggle", mute, func() *gui.SVG {
				if current.Get().Volume == 0 {
					return muteIcon
				}
				return volumeIcon
			}).Tooltip(v.words("Mute or restore volume (M)", "静音或恢复音量（M）")).
				Disabled(disabled).OnClick(func() { v.action(v.Player.ToggleMute) })
			controls.PlayerSlider(v.volume.value, 0, 1, .05).Key("volume-slider").Style(style.Width(min(80, max(48, width-540))), style.MinWidth(48), style.Height(28)).Label(v.words("Volume", "音量")).
				Disabled(disabled).OnPointer(v.volume.capture).OnChange(func() {
				if usable(current.Peek().State) {
					v.action(func() error { return v.Player.SetVolume(v.volume.value.Peek()) })
				}
			})
		})
		full := v.words("Fullscreen", "全屏")
		if current.Peek().full {
			full = v.words("Exit full", "退出全屏")
		}
		if v.RealContent && !current.Peek().full {
			label := "剧场模式"
			if v.theater {
				label = "退出剧场模式"
			}
			v.transportIcon("theater-toggle", func() string { return label }, func() *gui.SVG { return theaterIcon }).Tooltip(label + " (T)").Disabled(closing).OnClick(v.toggleTheater)
		}
		v.transportIcon("fullscreen-toggle", func() string { return full }, func() *gui.SVG {
			if current.Get().full {
				return shrinkIcon
			}
			return expandIcon
		}).Tooltip(v.words("Toggle fullscreen (F)", "切换全屏（F）")).
			Disabled(closing).OnClick(func() { v.fullscreen(!v.Fullscreen()) })
	})
	if !v.RealContent {
		gui.Row().Style(style.Width(width), style.Gap(8), style.Align(style.Center)).Children(func() {
			gui.Text(func() string {
				frame := current.Get()
				return "Playing: " + v.partTitle(frame.State, frame.PlaybackPart)
			}).Key("playback-part").Style(style.FontSize(11), style.TextColor(secondary), style.SingleLine(true), style.Grow(1))
			v.danmakuMenu(current, closing)
		})
		return
	}
	gui.Show(func() bool {
		frame := current.Get()
		return frame.SelectedQuality != frame.PlaybackQuality
	}, func() {
		gui.Row().Style(style.Width(width), style.Gap(8), style.Align(style.Center)).Children(func() {
			gui.Text(func() string {
				frame := current.Get()
				if frame.PlaybackQuality == "" {
					return "实际画质：待确认"
				}
				return "实际画质：" + qualityName(frame.State, frame.PlaybackQuality)
			}).Key("playback-quality").Style(style.FontSize(11), style.TextColor(secondary))

			gui.Text(func() string {
				frame := current.Get()
				return "请求画质：" + qualityName(frame.State, frame.SelectedQuality)
			}).Key("selected-quality").Style(style.FontSize(11), style.TextColor(white))
		})
	})
}

func (v *View) danmakuMenu(current *gui.Signal[playerPresentation], closing func() bool) {
	gui.DynamicOn(func() *danmakuview.View { return current.Get().danmaku }, func(overlay *danmakuview.View) {
		if overlay == nil {
			return
		}
		if v.RealContent {
			visible := func() bool { return current.Get().danmakuVisible }
			v.menuButton("danmaku-toggle", func() string {
				if visible() {
					return "弹幕 开"
				}
				return "弹幕 关"
			}).Label("切换弹幕").AccessSelected(visible).Tooltip("切换弹幕（D）").Disabled(closing).OnClick(v.toggleDanmaku)
		}
		menu := v.menuButton("danmaku-menu", func() string { return v.words("Danmaku", "设置") }).Label(v.words("Danmaku", "弹幕设置")).
			Tooltip(v.words("Show or configure danmaku", "弹幕设置")).Disabled(closing)
		if v.RealContent {
			menu.Children(func() {
				gui.Show(func() bool { return current.Get().danmakuError != catalog.None }, func() {
					gui.Box().Label("弹幕加载失败").Style(style.Position(style.Absolute), style.Top(3), style.Right(1),
						style.Size(6), style.Radius(3), style.Background(brand))
				})
			})
		}
		v.popup(menu, v.danmakuOpen, "danmaku-popup", func() {
			overlay.RenderControls(v.RealContent, closing, func() {
				v.clearClick()
				v.active()
				v.Refresh()
			})
			if v.RealContent {
				gui.Dynamic(func() { v.danmakuStatus(current.Get()) })
			}
		})
	})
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

func (v *View) seekTo(position time.Duration) {
	v.action(func() error {
		v.mount.seekDeadline = time.Time{}
		if err := v.Player.Seek(position); err != nil {
			return err
		}
		v.seek.value.Set(position.Seconds())
		v.mount.seekDeadline = v.now().Add(5 * time.Second)
		return nil
	})
}

// Native seeks are asynchronous. Keep only the controls at the latest
// requested position while playback and danmaku follow engine samples.
func (v *View) sampleSeek(state app.State) {
	mount := v.mount
	if !mount.seekDeadline.IsZero() {
		target := time.Duration(v.seek.value.Peek() * float64(time.Second))
		delta := state.Playback.Position - target
		fresh := state.Playback.Position != mount.position.Peek()
		arrived := delta == 0 || fresh && delta >= -250*time.Millisecond && delta <= 250*time.Millisecond
		if !arrived && v.now().Before(mount.seekDeadline) {
			return
		}
		mount.seekDeadline = time.Time{}
	}
	v.seek.sample(seekSample(state))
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
		slider := controls.StepSlider(v.seek.value, 0, bounds.maximum, .1).Key("seek-slider").Style(style.Width(width), style.Height(seekHeight)).
			Label(v.words("Seek position", "播放进度")).Disabled(func() bool { return !seekable(current.Get().State) }).
			OnPointer(v.seek.capture).OnChange(func() {
			if seekable(current.Peek().State) {
				position := time.Duration(max(0., min(bounds.maximum, v.seek.value.Peek())) * float64(time.Second))
				v.seekTo(position)
			}
		})
		if v.RealContent {
			v.seekHint(slider, width, bounds.maximum)
		}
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

func (v *View) quality(compact bool) {
	current := v.mount.current
	disabled := func() bool { return !qualityReady(current.Get().State) }
	menu := v.menuButton("quality-menu", func() string {
		frame := current.Get()
		if frame.PlaybackQuality == "" {
			return "画质"
		}
		label := qualityName(frame.State, frame.PlaybackQuality)
		if compact {
			label, _, _ = strings.Cut(label, "（")
			label, _, _ = strings.Cut(label, "(")
		}
		return strings.TrimSpace(label)
	}).Label("画质").Tooltip("选择画质").Disabled(disabled)
	v.popup(menu, v.qualityOpen, "quality-popup", func() {
		gui.Column().Style(style.Gap(4)).Children(func() {
			focus := menu.Focused()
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
					button := playerMenuRow(234, func() bool { return choice.ID == current.Get().PlaybackQuality })
					button.Children(func() {
						name, dimensions, _ := strings.Cut(choice.Label, "（")
						gui.Text(name).Style(style.FontWeight(style.Medium), style.SingleLine(true)).TooltipTruncated()
						gui.Show(func() bool {
							frame := current.Get()
							return choice.ID == frame.SelectedQuality && choice.ID != frame.PlaybackQuality
						}, func() { gui.Text("已请求").Style(controls.Caption) })
						gui.Box().Style(style.Grow(1))
						gui.Text(strings.TrimSuffix(dimensions, "）")).Style(controls.Caption, style.SingleLine(true))
					})
					button.Key(fmt.Sprintf("quality-%d", index)).Label(label).
						AccessSelected(func() bool { return choice.ID == current.Get().SelectedQuality }).Disabled(disabled).OnClick(func() {
						v.qualityOpen.Set(false)
						v.action(func() error { return v.Player.SelectQuality(choice.ID) })
					})
					if focus && choice.ID == current.Peek().SelectedQuality {
						button.AutoFocus()
					}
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
	gui.Column().Key("parts-panel").Style(style.Width(width), style.Padding(14), style.Gap(10), style.Radius(13), style.Background(background)).Children(func() {
		gui.Text(v.words("Parts", "分集")).Style(style.FontSize(16), style.FontWeight(style.Semibold), style.TextColor(text))
		v.partButtons(false, max(width-28, 1), false)
	})
}

func (v *View) partButtons(popup bool, width float32, focus bool) {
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
						if !v.RealContent {
							return title + " · playing"
						}
						switch current.Get().Playback.State {
						case playback.Playing:
							return title + " · 正在播放"
						case playback.Paused:
							return title + " · 已暂停"
						case playback.Ended:
							return title + " · 已播完"
						default:
							return title + " · 当前分集"
						}
					}
					if part.ID == selected.Get() {
						return title + v.words(" · requested", " · 已请求")
					}
					return title
				}
				var button gui.Element
				if popup && v.RealContent {
					button = playerMenuRow(width, func() bool { return part.ID == playing.Get() }).Label(label)
					button.Children(func() { gui.Text(label).Style(style.SingleLine(true)) })
				} else {
					button = gui.Button(label).Style(style.Height(36), style.MinWidth(220))
				}
				button.Key(key).Tooltip(label).AccessSelected(func() bool { return part.ID == selected.Get() }).Disabled(disabled)
				if v.RealContent && !popup {
					button.Style(style.Width(width), style.Radius(9), style.Dynamic(func() style.Attr {
						if part.ID == selected.Get() {
							return style.Of(style.Background(controls.Selection), style.TextColor(style.Palette.Text), style.FontWeight(style.Semibold))
						}
						return style.TextColor(style.Palette.Text)
					}))
				}
				if !popup {
					v.playbackButton(button)
				} else if focus && part.ID == current.Peek().SelectedPart {
					button.AutoFocus()
				}
				button.OnClick(func() {
					v.partsOpen.Set(false)
					v.action(func() error { return v.Player.SelectPart(part.ID) })
				})
			}
		})
	})
}

func (v *View) seekHint(slider gui.Element, width float32, seconds float64) {
	x := gui.NewSignal(float32(-1))
	slider.OnPointerMove(func(at, _ float32) { x.Set(at) }).OnHover(func(inside bool) {
		if !inside {
			x.Set(-1)
		}
	})
	gui.Show(func() bool { return x.Get() >= 0 && seekable(v.mount.current.Get().State) }, func() {
		// The slider thumb travels between the centers of its 20 pt end caps.
		gui.Text(func() string {
			fraction := max(float32(0), min(float32(1), (x.Get()-10)/max(1, width-20)))
			ticks := math.Round(float64(fraction) * seconds * 10)
			return controls.Clock(time.Duration(ticks) * 100 * time.Millisecond)
		}).Key("seek-hint").Style(style.Position(style.Absolute), style.Top(-26), style.Dynamic(func() style.Attr { return style.Left(12 + max(0, min(width-78, x.Get()-39))) }), style.Padding(5, 9), style.FontSize(13), style.TextColor(style.Hex("#ffffff")), style.Background(style.RGBA(10, 10, 14, .92)), style.Radius(6))
	})
}
