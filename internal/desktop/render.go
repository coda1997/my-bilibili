package desktop

import (
	"fmt"
	"reflect"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/playback"
)

var (
	ink    = style.RGB(28, 36, 47)
	muted  = style.RGB(106, 115, 128)
	accent = style.RGB(251, 114, 153)
)

type playerMount struct {
	window        *gui.Context
	current       *gui.Signal[playerPresentation]
	visible       *gui.Signal[bool]
	position      *gui.Signal[time.Duration]
	width, height float32
}

type playerPresentation struct {
	app.State
	full, real, retryDanmaku bool
	danmaku                  *danmakuview.View
	seekEpoch                uint64
	actionError              playback.ErrorCode
	contentError             catalog.Code
	danmakuError             catalog.Code
	prefetchError            catalog.Code
	danmakuActionError       catalog.Code
}

func (v *View) presentation(state app.State) playerPresentation {
	state.Playback.Position = 0
	return playerPresentation{
		State: state, full: v.Fullscreen(), real: v.RealContent, retryDanmaku: v.RetryDanmaku != nil,
		danmaku: v.Danmaku, seekEpoch: v.seekEpoch, actionError: v.lastError, contentError: v.lastContentError,
		danmakuError: v.DanmakuError, prefetchError: v.DanmakuPrefetchError, danmakuActionError: v.lastDanmakuError,
	}
}

func (v *View) Render() {
	window := gui.Current()
	tick := func() {
		v.Player.Tick()
		if v.AfterTick != nil {
			v.AfterTick()
		}
	}
	tick()
	gui.DynamicOn(window.Size().Get, func(size gui.Size) {
		v.RenderSized(window, size.Width, size.Height)
	})
	var cancel, poll func()
	poll = func() {
		tick()
		v.Refresh()
		if v.mount != nil {
			state := v.mount.current.Peek()
			if state.Closing || state.Playback.State != playback.Closed {
				cancel = window.After(playback.PollInterval, poll)
			}
		}
	}
	cancel = window.After(playback.PollInterval, poll)
	gui.OnCleanup(func() { cancel() })
}

// RenderSized presents a pane without pumping playback or source work. The
// client composition owns that pump, including while its window is minimized.
func (v *View) RenderSized(window *gui.Context, width, height float32) {
	v.render(window, max(width, 1), max(height, 1), nil)
}

func (v *View) render(window *gui.Context, width, height float32, shortcuts func() bool) {
	state := v.Player.State()
	if !v.pendingClick.IsZero() && (v.mount == nil || v.mount.window != window ||
		v.mount.current.Peek().Video.ID != state.Video.ID || !v.now().Before(v.pendingClick)) {
		v.clearClick()
	}
	mount := &playerMount{window: window, position: gui.NewSignal(state.Playback.Position)}
	v.mount = mount
	v.controlsHeld = false
	v.partsOpen, v.speedOpen = gui.NewSignal(false), gui.NewSignal(false)
	v.danmakuOpen, v.qualityOpen = gui.NewSignal(false), gui.NewSignal(false)
	v.seek = sliderState{value: gui.NewSignal(seekSample(state))}
	v.volume = sliderState{value: gui.NewSignal(state.Volume)}
	v.sample(state)
	mount.current = gui.NewSignalFunc(v.presentation(state), func(previous, next playerPresentation) bool {
		return previous.danmaku == next.danmaku && reflect.DeepEqual(previous, next)
	})
	mount.visible = gui.NewSignal(v.overlayVisible(state))
	gui.OnCleanup(func() {
		if v.mount == mount {
			v.clearClick()
			v.seek.pressed, v.volume.pressed, v.controlsHeld = false, false, false
			v.mount = nil
		}
	})
	type layout struct{ full, real, trailing bool }
	gui.DynamicOn(func() layout {
		frame := mount.current.Get()
		return layout{frame.full, frame.real, frame.real && !frame.full && width-24 >= 900 && len(frame.Video.Parts) > 1}
	}, func(page layout) {
		switch {
		case page.full:
			v.player(width, height, true, true)
		case page.real:
			v.realPage(width, height, page.trailing)
		default:
			v.previewPage(width, height)
		}
	})
	v.shortcuts(shortcuts)
}

func (v *View) sample(state app.State) {
	if state.PlaybackPart != v.qualityPart {
		v.lastDanmakuError = catalog.None
	}
	if state.Resuming && !v.resuming {
		v.seekEpoch++
		v.seek.pressed = false
	}
	if v.lastActivity.IsZero() || state.Playback.Generation != v.generation {
		v.active()
	}
	if state.Playback.Generation != v.generation || !usable(state) {
		v.seek.pressed, v.volume.pressed = false, false
		v.clearClick()
	}
	v.resuming, v.qualityPart, v.generation = state.Resuming, state.PlaybackPart, state.Playback.Generation
}

func (v *View) Refresh() {
	mount := v.mount
	if mount == nil {
		return
	}
	state := v.Player.State()
	if !partsReady(state) || v.RealContent && len(state.Video.Parts) < 2 {
		v.partsOpen.Set(false)
	}
	if !usable(state) {
		v.speedOpen.Set(false)
	}
	if v.Danmaku == nil || closed(state) {
		v.danmakuOpen.Set(false)
	}
	if !v.RealContent || !qualityReady(state) || state.PlaybackPart != v.qualityPart || state.Playback.Generation != v.generation {
		v.qualityOpen.Set(false)
	}
	if state.Playback.Duration != mount.current.Peek().Playback.Duration {
		v.seek.pressed = false
	}
	v.sample(state)
	mount.position.Set(state.Playback.Position)
	v.seek.sample(seekSample(state))
	v.volume.sample(state.Volume)
	mount.current.Set(v.presentation(state))
	mount.visible.Set(v.overlayVisible(state))
	if v.Danmaku != nil && !state.Resuming {
		v.Danmaku.Refresh(state.Playback, mount.width, mount.height)
	}
}

func (v *View) cover() {
	mount := v.mount
	type cover struct {
		ready bool
		id    string
	}
	gui.DynamicOn(func() cover {
		frame := mount.current.Get()
		return cover{frame.DetailPhase == app.DetailReady, frame.Video.CoverID}
	}, func(image cover) {
		if image.ready && v.Cover != nil {
			v.Cover(mount.window, image.id)
		}
	})
}

func (v *View) previewPage(width, height float32) {
	current := v.mount.current
	content := max(float32(1), width-48)
	gui.ScrollView().Key("preview-page").Style(style.Width(width), style.Height(height), style.Padding(24),
		style.Gap(18), style.Background(style.RGB(246, 247, 250))).Children(func() {
		gui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			gui.Box().Key("preview-cover").Style(style.Width(80), style.Height(45), style.Background(style.RGB(225, 229, 236))).
				Role(gui.RoleImage).Label(func() string { return "Cover for " + current.Get().Video.Title }).Children(v.cover)
			gui.Column().Style(style.Gap(4)).Children(func() {
				gui.Text("LOCAL PREVIEW").Style(style.FontSize(11), style.TextColor(accent))
				gui.Text(func() string { return current.Get().Video.Title }).Key("video-title").Style(style.FontSize(23), style.TextColor(ink))
				gui.Text(func() string { return current.Get().Video.Creator }).Style(style.FontSize(13), style.TextColor(muted))
			})
		})
		if content >= 1000 {
			playerWidth := content - 280
			gui.Row().Key("wide-layout").Style(style.Gap(20), style.Align(style.Start)).Children(func() {
				v.player(playerWidth, playerWidth*9/16, false, true)
				v.parts(260)
			})
		} else {
			v.player(content, content*9/16, false, true)
			v.parts(content)
		}
		gui.Text(func() string { return current.Get().Video.Description }).Key("video-description").Style(style.Width(content), style.FontSize(14), style.TextColor(muted))
	})
}

func (v *View) realPage(width, height float32, trailing bool) {
	current := v.mount.current
	content := max(float32(1), width-24)
	gui.ScrollView().Key("client-player-pane").Style(style.Width(width), style.Height(height), style.Padding(12),
		style.Gap(12), style.Background(style.Palette.Background)).Children(func() {
		gui.Row().Style(style.Width(content), style.Height(64), style.Gap(12), style.Align(style.Center)).Children(func() {
			gui.Box().Key("preview-cover").Style(style.Width(80), style.Height(45), style.Background(style.Palette.Surface)).
				Role(gui.RoleImage).Label("视频封面").Children(v.cover)
			gui.Column().Style(style.Width(max(content-92, 1)), style.Gap(3)).Children(func() {
				gui.Text("视频详情").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
				gui.Text(func() string { return current.Get().Video.Title }).Key("video-title").Style(style.Width(max(content-92, 1)), style.SingleLine(true), style.FontSize(18), style.TextColor(style.Palette.Text))
				gui.Text(func() string { return current.Get().Video.Creator }).Style(style.Width(max(content-92, 1)), style.SingleLine(true), style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			})
		})
		// Keep transport visible at the compact window minimum. The surface is
		// fitted inside this box, so limiting height never stretches the picture.
		if trailing {
			const trailingWidth = 240
			playerWidth := content - trailingWidth - 12
			playerHeight := min(playerWidth*9/16, max(float32(200), height-100))
			gui.Row().Style(style.Width(content), style.Gap(12), style.Align(style.Start)).Children(func() {
				v.player(playerWidth, playerHeight, false, false)
				v.parts(trailingWidth)
			})
		} else {
			playerHeight := min(content*9/16, max(float32(200), height-100))
			v.player(content, playerHeight, false, true)
		}
		gui.Text(func() string { return current.Get().Video.Description }).Key("video-description").Style(style.Width(content), style.FontSize(14), style.TextColor(style.Palette.TextMuted))
	})
}

// Use the same display aspect as the renderer, including non-square pixels.
// Until it arrives, use the playing quality even while a new choice resolves.
func fittedVideoSize(state app.State, width, height float32) gui.Size {
	w, h := float32(16), float32(9)
	if s := state.Playback; s.DisplayWidth > 0 && s.DisplayHeight > 0 {
		w, h = float32(s.DisplayWidth), float32(s.DisplayHeight)
	} else if q, ok := qualityByID(state, state.PlaybackQuality); ok && q.Width > 0 && q.Height > 0 {
		w, h = float32(q.Width), float32(q.Height)
	}
	return gui.Size{Width: min(width, height*w/h), Height: min(height, width*h/w)}
}

func (v *View) player(width, height float32, fullscreen, partsMenu bool) {
	mount := v.mount
	video := gui.Box().Key("preview-video").Style(style.Width(width), style.Height(height), style.Background(style.RGB(0, 0, 0))).
		Role(gui.RoleGroup).Label(v.words("Video surface", "视频画面"))
	v.videoInput(video)
	video.Children(func() {
		type surfaceKey struct {
			generation uint64
			retired    bool
			size       gui.Size
		}
		gui.DynamicOn(func() surfaceKey {
			frame := mount.current.Get()
			size := gui.Size{Width: width, Height: height}
			if fullscreen || frame.real {
				size = fittedVideoSize(frame.State, width, height)
			}
			snapshot := frame.Playback
			return surfaceKey{snapshot.Generation, snapshot.State == playback.Failed || snapshot.State == playback.Closed, size}
		}, func(key surfaceKey) {
			w, h := key.size.Width, key.size.Height
			mount.width, mount.height = w, h
			gui.Box().Style(style.Position(style.Absolute), style.Left((width-w)/2), style.Top((height-h)/2),
				style.Width(w), style.Height(h)).Children(func() {
				if v.Surface != nil {
					v.Surface(mount.window, w, h)
				}
				gui.DynamicOn(func() *danmakuview.View {
					frame := mount.current.Get()
					if frame.Resuming {
						return nil
					}
					return frame.danmaku
				}, func(overlay *danmakuview.View) {
					if overlay != nil {
						snapshot := mount.current.Peek().Playback
						snapshot.Position = mount.position.Peek()
						overlay.Render(mount.window, snapshot, w, h)
					}
				})
			})
		})
		gui.Show(mount.visible, func() {
			gui.DynamicOn(func() uint64 { return mount.current.Get().Playback.Generation }, func(generation uint64) {
				controls := gui.Column().Key(fmt.Sprintf("player-controls-%d", generation)).Style(style.Position(style.Absolute),
					style.Left(0), style.Bottom(0), style.Width(width), style.Padding(12), style.Gap(7), style.Background(style.RGBA(15, 18, 24, .92)))
				controls.Children(func() { v.transport(max(float32(1), width-24), partsMenu) })
				var hovered, focused bool
				controls.OnHover(func(inside bool) {
					hovered = inside
					v.controlsHeld = hovered || focused
				})
				gui.Watch(controls.FocusWithin, func(inside, _ bool) {
					focused = inside
					v.controlsHeld = hovered || focused
				})
			})
		})
		gui.Dynamic(func() { v.status(mount.current.Get(), width) })
	})
}
