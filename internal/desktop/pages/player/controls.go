package player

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
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
	"my-bilibili/internal/playback"
)

func (v *View) popup(anchor gui.Element, open *gui.Signal[bool], key string, content func()) {
	anchor.HasPopup(gui.PopupMenu).OnClick(func() {
		if open.Peek() {
			v.setMenu(nil)
		} else {
			// A popup can consume Space and close before the next client tick.
			if v.Player.State().AwaitingNextVideo {
				v.action(v.Player.Pause)
			}
			v.setMenu(open)
		}
		v.clearClick()
		v.active()
	})
	place := gui.Placement{}
	if v.RealContent {
		place = gui.Placement{Side: gui.SideTop, Align: style.Center, Offset: seekHeight + playerBarTop + playerBarGap + 8}
	}
	basic.Popover(anchor, open, basic.PopupOptions{Key: key, Media: true, Menu: open != v.danmakuOpen && open != v.modeOpen, Placement: place}, content)
}

func (v *View) transportIcon(key string, label func() string, icon func() *gui.SVG) gui.Element {
	if !v.RealContent {
		return basic.Button(label, basic.SecondaryAction).Key(key).Style(style.MinWidth(48))
	}
	return v.PlaybackButton(basic.MediaIconButton(key, label, icon))
}

func (v *View) menuButton(key string, label func() string) gui.Element {
	if !v.RealContent {
		return basic.Button(label, basic.SecondaryAction).Key(key)
	}
	return v.PlaybackButton(basic.MediaButton(key, label))
}

func (v *View) playButton(disabled func() bool) {
	current := v.mount.current
	videoPressed := v.mount.videoPressed
	toggle := func() string {
		frame := current.Get()
		if frame.AwaitingNextVideo {
			return "取消连播"
		}
		if frame.DesiredPlaying {
			return v.words("Pause", "暂停")
		}
		if v.RealContent && frame.Playback.State == playback.Ended {
			return "重新播放"
		}
		return v.words("Play", "播放")
	}
	v.transportIcon("play-toggle", toggle, func() *gui.SVG {
		if current.Get().DesiredPlaying || current.Get().AwaitingNextVideo {
			return basic.PauseIcon
		}
		return basic.PlayIcon
	}).Style(basic.MediaPress(videoPressed)).Tooltip(v.words("Play or pause (Space)", "播放或暂停（空格）")).
		Disabled(disabled).OnClick(func() { v.TogglePlayback() })
}

func liveStatusText(status catalog.LiveStatus) string {
	switch status {
	case catalog.LiveStreaming:
		return "直播中"
	case catalog.LiveRound:
		return "轮播中"
	default:
		return "未开播"
	}
}

func lineByID(state app.State, id app.LineID) (app.StreamLine, bool) {
	for _, line := range state.Lines {
		if line.ID == id {
			return line, true
		}
	}
	return app.StreamLine{}, false
}

func lineName(state app.State, id app.LineID) string {
	if id == "" {
		return "默认线路"
	}
	if line, ok := lineByID(state, id); ok {
		return line.Label
	}
	return "暂不可用"
}

func (v *View) lineMenu(compact bool) {
	current := v.mount.current
	disabled := func() bool { return !lineReady(current.Get().State) }
	menu := v.menuButton("line-menu", func() string {
		frame := current.Get()
		if frame.PlaybackLine == "" {
			return "线路"
		}
		label := lineName(frame.State, frame.PlaybackLine)
		if compact {
			label = strings.TrimPrefix(label, "HLS ")
			label = strings.TrimPrefix(label, "FLV ")
		}
		return strings.TrimSpace(label)
	}).Label("线路").Tooltip("切换直播线路").Disabled(disabled)
	v.popup(menu, v.lineOpen, "line-popup", func() {
		gui.Column().Style(style.Gap(4)).Children(func() {
			focus := menu.Focused()
			choices := gui.NewMemoFunc(func() []app.StreamLine { return current.Get().Lines }, slices.Equal[[]app.StreamLine])
			gui.Dynamic(func() {
				for index, choice := range choices.Get() {
					label := func() string {
						frame := current.Get()
						switch choice.ID {
						case frame.PlaybackLine:
							return choice.Label + " · 当前线路"
						case frame.SelectedLine:
							return choice.Label + " · 已请求"
						}
						return choice.Label
					}
					button := basic.MediaMenuRow(188, func() bool { return choice.ID == current.Get().PlaybackLine })
					button.Children(func() {
						basic.Text(choice.Label).Style(basic.Emphasis, style.SingleLine(true)).TooltipTruncated()
						basic.Spacer()
						gui.Show(func() bool {
							frame := current.Get()
							return choice.ID == frame.SelectedLine && choice.ID != frame.PlaybackLine
						}, func() { basic.Text("已请求").Style(basic.Caption) })
					})
					button.Key(fmt.Sprintf("line-%d", index)).Label(label).
						AccessSelected(func() bool { return choice.ID == current.Get().SelectedLine }).Disabled(disabled).OnClick(func() {
						v.lineOpen.Set(false)
						v.action(func() error { return v.Player.SelectLine(choice.ID) })
					})
					if focus && choice.ID == current.Peek().SelectedLine {
						button.AutoFocus()
					}
				}
			})
		})
	})
}

func (v *View) transport(width float32, partsMenu bool) {
	current := v.mount.current
	disabled := func() bool { return !Usable(current.Get().State) }
	closing := func() bool { return Closed(current.Get().State) }
	multiPart := func() bool { return !v.RealContent || len(current.Get().Video.Parts) > 1 }
	gui.DynamicOn(func() bool { return current.Get().Video.IsLive() }, func(live bool) {
		if !live {
			v.seekControl(width)
		}
		row := gui.Row().Style(style.Gap(6), style.Align(style.Center))
		if v.RealContent {
			row.Style(style.Width(style.Fill), style.Wrap(true))
			if width < 690 {
				row.Style(style.Gap(2))
			}
		}
		row.Children(func() {
			v.playButton(disabled)
			if live {
				v.transportIcon("live-refresh", func() string { return "刷新直播" }, func() *gui.SVG { return basic.RefreshIcon }).
					Tooltip("刷新直播流").Disabled(func() bool {
					s := current.Get().State
					return Closed(s) || s.ResolvingPart != ""
				}).OnClick(v.RefreshLive)
				basic.Text(func() string {
					frame := current.Get()
					if frame.Video.Live == nil {
						return "直播"
					}
					status := liveStatusText(frame.Video.Live.Status)
					if frame.Video.Live.Online > 0 {
						return status + " · " + format.ShortCount(frame.Video.Live.Online) + " 人气"
					}
					return status
				}).Key("live-status-caption").Style(basic.MediaCaption)
				basic.Spacer()
				if v.RealContent {
					v.quality(width < 800)
					v.lineMenu(width < 800)
				}
			} else {
				gui.Show(multiPart, func() {
					nextDisabled := func() bool {
						frame := current.Get()
						parts := frame.Video.Parts
						return len(parts) == 0 || frame.SelectedPart == parts[len(parts)-1].ID || !partsReady(frame.State)
					}
					v.transportIcon("next-part", func() string { return v.words("Next", "下一集") }, func() *gui.SVG { return basic.NextIcon }).Tooltip(v.words("Next part", "播放下一集")).
						Disabled(nextDisabled).OnClick(func() { v.action(v.Player.NextPart) })
				})
				basic.Text(func() string {
					position := time.Duration(v.seek.value.Get() * float64(time.Second))
					duration := current.Get().Playback.Duration
					if v.RealContent && duration <= 0 {
						return format.Clock(position) + " / --:--"
					}
					return format.Clock(position) + " / " + format.Clock(duration)
				}).Style(basic.MediaCaption)
				basic.Spacer()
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
								button = basic.MediaMenuRow(110, selected)
								button.Children(func() { basic.Text(key + "×") })
							} else {
								button = basic.Button(key+"×", basic.SecondaryAction).Style(style.Width(110))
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
					v.modeMenu(closing)
					v.danmakuMenu(current, closing)
					v.quality(width < 800)
				}
			}
			v.volumeControl(min(80, max(48, width-540)), disabled)
			if v.PictureInPicture != nil {
				v.transportIcon("picture-toggle", func() string { return "画中画" }, func() *gui.SVG { return basic.PictureIcon }).
					Tooltip("画中画（P）").Disabled(func() bool { return !CanFloat(current.Get().State) }).OnClick(v.PictureInPicture)
			}
			full := v.words("Fullscreen", "全屏")
			if current.Peek().full {
				full = v.words("Exit full", "退出全屏")
			}
			if v.RealContent && !current.Peek().full {
				label := "剧场模式"
				if v.theater {
					label = "退出剧场模式"
				}
				v.transportIcon("theater-toggle", func() string { return label }, func() *gui.SVG { return basic.TheaterIcon }).Tooltip(label + " (T)").Disabled(closing).OnClick(v.ToggleTheater)
			}
			v.transportIcon("fullscreen-toggle", func() string { return full }, func() *gui.SVG {
				if current.Get().full {
					return basic.ShrinkIcon
				}
				return basic.ExpandIcon
			}).Tooltip(v.words("Toggle fullscreen (F)", "切换全屏（F）")).
				Disabled(closing).OnClick(func() { v.fullscreen(!v.Fullscreen()) })
		})
		if !v.RealContent {
			gui.Row().Style(style.Width(width), style.Gap(8), style.Align(style.Center)).Children(func() {
				basic.Text(func() string {
					frame := current.Get()
					return "Playing: " + v.partTitle(frame.State, frame.PlaybackPart)
				}).Key("playback-part").Style(basic.MediaSecondary, style.SingleLine(true), style.Grow(1))
				if !live {
					v.danmakuMenu(current, closing)
				}
			})
			return
		}
		gui.Show(func() bool {
			frame := current.Get()
			return frame.SelectedQuality != frame.PlaybackQuality || live && frame.SelectedLine != "" && frame.SelectedLine != frame.PlaybackLine
		}, func() {
			gui.Row().Style(style.Width(width), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				gui.Show(func() bool {
					frame := current.Get()
					return frame.SelectedQuality != frame.PlaybackQuality
				}, func() {
					basic.Text(func() string {
						frame := current.Get()
						if frame.PlaybackQuality == "" {
							return "实际画质：待确认"
						}
						return "实际画质：" + qualityName(frame.State, frame.PlaybackQuality)
					}).Key("playback-quality").Style(basic.MediaSecondary)

					basic.Text(func() string {
						frame := current.Get()
						return "请求画质：" + qualityName(frame.State, frame.SelectedQuality)
					}).Key("selected-quality").Style(basic.Footnote, basic.OnMedia)
				})
				gui.Show(func() bool {
					frame := current.Get()
					return live && frame.SelectedLine != "" && frame.SelectedLine != frame.PlaybackLine
				}, func() {
					basic.Text(func() string {
						frame := current.Get()
						return "请求线路：" + lineName(frame.State, frame.SelectedLine)
					}).Key("selected-line").Style(basic.Footnote, basic.OnMedia)
				})
			})
		})
	})
}

func (v *View) volumeControl(width float32, disabled func() bool) {
	current := v.mount.current
	mute := func() string {
		if current.Get().Volume == 0 {
			return v.words("Unmute", "恢复音量")
		}
		return v.words("Mute", "静音")
	}
	gui.Row().Style(style.Align(style.Center), style.Gap(3), style.Shrink(0)).Children(func() {
		v.transportIcon("mute-toggle", mute, func() *gui.SVG {
			if current.Get().Volume == 0 {
				return basic.MuteIcon
			}
			return basic.VolumeIcon
		}).Tooltip(v.words("Mute or restore volume (M)", "静音或恢复音量（M）")).
			Disabled(disabled).OnClick(func() { v.ToggleMute() })
		basic.Slider(v.volume.value, 0, 1, .05).Key("volume-slider").Style(style.Width(width), style.MinWidth(48), style.Height(28)).Label(v.words("Volume", "音量")).
			Disabled(disabled).OnPointer(v.volume.capture).OnChange(func() {
			if Usable(current.Peek().State) {
				v.action(func() error { return v.Player.SetVolume(v.volume.value.Peek()) })
			}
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
			}).Label("切换弹幕").AccessSelected(visible).Tooltip("切换弹幕（D）").Disabled(closing).OnClick(v.ToggleDanmaku)
		}
		menu := v.menuButton("danmaku-menu", func() string { return v.words("Danmaku", "设置") }).Label(v.words("Danmaku", "弹幕设置")).
			Tooltip(v.words("Show or configure danmaku", "弹幕设置")).Disabled(closing)
		if v.RealContent {
			menu.Children(func() {
				gui.Show(func() bool { return current.Get().danmakuError != catalog.None }, func() {
					basic.NotificationDot("弹幕加载失败").Style(style.Position(style.Absolute), style.Top(3), style.Right(1))
				})
			})
		}
		v.popup(menu, v.danmakuOpen, "danmaku-popup", func() {
			// Leave room for a multi-line error and retry above the transport bar.
			compact := v.RealContent && v.mount.height+2*v.mount.letterbox < 380
			overlay.RenderControls(v.RealContent, compact, closing, func() {
				v.clearClick()
				v.active()
				v.Refresh()
			})
			if v.RealContent {
				gui.Dynamic(func() { v.danmakuStatus(current.Get(), danmakuview.ControlsWidth(compact)) })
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
		slider := basic.StepSlider(v.seek.value, 0, bounds.maximum, .1).Key("seek-slider").Style(style.Width(width), style.Height(seekHeight)).
			Label(v.words("Seek position", "播放进度")).Disabled(func() bool { return !seekable(current.Get().State) }).
			OnPointer(v.seek.capture).OnChange(func() {
			if seekable(current.Peek().State) {
				position := time.Duration(max(0., min(bounds.maximum, v.seek.value.Peek())) * float64(time.Second))
				v.seekTo(position)
			}
		})
		if v.RealContent {
			slider.Style(style.Width(style.Fill))
			v.seekHint(slider, bounds.maximum)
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
					button := basic.MediaMenuRow(234, func() bool { return choice.ID == current.Get().PlaybackQuality })
					button.Children(func() {
						name, dimensions, _ := strings.Cut(choice.Label, "（")
						basic.Text(name).Style(basic.Emphasis, style.SingleLine(true)).TooltipTruncated()
						gui.Show(func() bool {
							frame := current.Get()
							return choice.ID == frame.SelectedQuality && choice.ID != frame.PlaybackQuality
						}, func() { basic.Text("已请求").Style(basic.Caption) })
						basic.Spacer()
						basic.Text(strings.TrimSuffix(dimensions, "）")).Style(basic.Caption, style.SingleLine(true))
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
	gui.Column().Key("parts-panel").Style(style.Width(width), style.Padding(14), style.Gap(10), basic.GroupPanel).Children(func() {
		basic.Text(v.words("Parts", "分集")).Style(basic.Section)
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
					button = basic.MediaMenuRow(width, func() bool { return part.ID == playing.Get() }).Label(label)
					button.Children(func() {
						basic.Text(label).Style(style.SingleLine(true), style.Width(0), style.Grow(1)).TooltipTruncated()
					})
				} else {
					button = basic.Button(label, basic.SecondaryAction).Style(style.Height(36), style.MinWidth(220)).TooltipTruncated()
				}
				button.Key(key).AccessSelected(func() bool { return part.ID == selected.Get() }).Disabled(disabled)
				if v.RealContent && !popup {
					button.Style(style.Width(width), basic.Selectable(func() bool { return part.ID == selected.Get() }))
				}
				if !popup {
					v.PlaybackButton(button)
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

func (v *View) seekHint(slider gui.Element, seconds float64) {
	x := gui.NewSignal(float32(-1))
	slider.OnPointerMove(func(at, _ float32) { x.Set(at) }).OnHover(func(inside bool) {
		if !inside {
			x.Set(-1)
		}
	})
	gui.Show(func() bool { return x.Get() >= 0 && seekable(v.mount.current.Get().State) }, func() {
		// The slider thumb travels between the centers of its 20 pt end caps.
		basic.Text(func() string {
			fraction := max(float32(0), min(float32(1), (x.Get()-10)/max(1, slider.LayoutBounds().W-20)))
			ticks := math.Round(float64(fraction) * seconds * 10)
			return format.Clock(time.Duration(ticks) * 100 * time.Millisecond)
		}).Key("seek-hint").Style(style.Position(style.Absolute), style.Top(-26), style.Dynamic(func() style.Attr { return style.Left(12 + max(0, min(slider.LayoutBounds().W-78, x.Get()-39))) }), basic.Hint)
	})
}
