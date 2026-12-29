package player

import (
	"fmt"
	"reflect"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	danmakuview "my-bilibili/internal/desktop/danmaku"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/playback"
)

type playerMount struct {
	progress      func() float32
	inline        gui.Rect
	expanded      gui.Rect
	shortcuts     func() bool
	window        *gui.Context
	current       *gui.Signal[playerPresentation]
	visible       *gui.Signal[bool]
	hovered       bool
	videoPressed  *gui.Signal[bool]
	controls      gui.Element
	letterbox     float32
	position      *gui.Signal[time.Duration]
	seekDeadline  time.Time
	width, height float32
}

// Keep the toolbar title until the shrinking picture clears the inline title.
func (m *playerMount) titleInToolbar() bool {
	return m.current.Get().theater || m.progress != nil && m.progress()*(m.expanded.H-m.inline.H-m.inline.Y) > 14
}

type playerPresentation struct {
	app.State
	full, real, theater, retryDanmaku bool
	comments, danmakuVisible          bool
	presented                         bool
	result                            *WatchResult
	engagement                        EngagementState
	canEngage                         bool
	danmaku                           *danmakuview.View
	seekEpoch                         uint64
	actionError                       playback.ErrorCode
	contentError                      catalog.Code
	danmakuError                      catalog.Code
	prefetchError                     catalog.Code
	danmakuActionError                catalog.Code
}

func (v *View) presentation(state app.State) playerPresentation {
	state.Playback.Position = 0
	var result *WatchResult
	comments := false
	if v.Panel != nil {
		result = v.Panel.Result
		comments = v.Panel.ShowComments
	}
	return playerPresentation{
		engagement: v.Engagement, canEngage: v.Engage != nil,
		State: state, presented: v.presented, theater: v.theater, comments: comments, result: result, full: v.Fullscreen(), real: v.RealContent, retryDanmaku: v.RetryDanmaku != nil,
		danmaku: v.Danmaku, danmakuVisible: v.Danmaku != nil && v.Danmaku.Settings().Visible, seekEpoch: v.seekEpoch, actionError: v.lastError, contentError: v.lastContentError,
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
		v.mount.current.Peek().Video.ID != state.Video.ID || v.mount.current.Peek().SelectedPart != state.SelectedPart || !v.now().Before(v.pendingClick)) {
		v.clearClick()
	}
	mount := &playerMount{shortcuts: shortcuts, window: window, position: gui.NewSignal(state.Playback.Position)}
	v.mount = mount
	v.controlsHeld = false
	v.partsOpen, v.speedOpen = gui.NewSignal(false), gui.NewSignal(false)
	v.danmakuOpen, v.qualityOpen = gui.NewSignal(false), gui.NewSignal(false)
	v.lineOpen = gui.NewSignal(false)
	v.modeOpen = gui.NewSignal(false)
	v.engagementDialog = gui.NewSignal(catalog.EngagementAction(0))
	v.seek = sliderState{value: gui.NewSignal(seekSample(state))}
	v.volume = sliderState{value: gui.NewSignal(state.Volume)}
	v.sample(state)
	mount.current = gui.NewSignalFunc(v.presentation(state), func(previous, next playerPresentation) bool {
		return previous.danmaku == next.danmaku && reflect.DeepEqual(previous, next)
	})
	if v.PicturePresented != nil && !v.presented {
		basic.AwaitPicture(func() bool {
			frame := mount.current.Get()
			return !frame.presented && frame.PlaybackPart != "" && !Closed(frame.State)
		}, v.PicturePresented, func() {
			v.presented = true
			frame := mount.current.Peek()
			frame.presented = true
			mount.current.Set(frame)
		})
	}
	mount.visible = gui.NewSignal(v.overlayVisible(state))
	mount.videoPressed = gui.NewSignal(!v.pendingClick.IsZero())
	gui.OnCleanup(func() {
		if v.mount == mount {
			v.clearClick()
			v.seek.pressed, v.volume.pressed, v.controlsHeld = false, false, false
			v.mount = nil
		}
	})
	if v.ClosePicture != nil {
		v.player(width, height, false, false)
		v.shortcuts(shortcuts)
		return
	}
	if v.RealContent {
		// A 32 pt dead band keeps small resize corrections in the same layout.
		if !v.columnsKnown {
			v.wide = width >= 1000
			v.columnsKnown = true
		} else if width >= 1016 || width < 984 {
			v.wide = width >= 1016
		}
		mount.progress = basic.TheaterProgress(v.theater, func() bool { return mount.current.Get().theater })
		mount.expanded = gui.Rect{W: width, H: height}
	}
	type layout struct{ full, real, theater, trailing, live bool }
	gui.DynamicOn(func() layout {
		frame := mount.current.Get()
		live := frame.Video.IsLive()
		return layout{frame.full, frame.real, frame.theater, frame.real && !frame.full && !live && v.wide && (v.Panel != nil || len(frame.Video.Parts) > 1), live}
	}, func(page layout) {
		mount.inline = inlinePicture(width, height, page.trailing, v.Panel != nil && !page.live)
		// The wide page scrolls the picture with the description. The
		// compact page scrolls only the details below the picture.
		if page.trailing && v.Panel != nil && v.Panel.trailing && v.Panel.pageScroll != nil {
			mount.inline.Y -= basic.ScrollOffset(v.Panel.pageScroll)
		}
		switch {
		case page.full:
			v.player(width, height, true, true)
		case page.theater:
			gui.Show(func() bool { return mount.progress() < 1 }, func() {
				v.realPage(width, height, page.trailing, page.live)
			})
			v.player(width, height, false, true)
		case page.real:
			v.realPage(width, height, page.trailing, page.live)
		default:
			v.previewPage(width, height)
		}
	})
	v.shortcuts(shortcuts)
}

func (v *View) sample(state app.State) {
	if !v.presented && state.DetailPhase == app.DetailReady {
		if v.PicturePresented != nil {
			v.presented = v.PicturePresented()
		} else {
			v.presented = state.Playback.State == playback.Playing || state.Playback.State == playback.Paused
		}
	}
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
	if state.Playback.Generation != v.generation || !Usable(state) {
		v.seek.pressed, v.volume.pressed = false, false
		v.clearClick()
	}
	v.resuming, v.qualityPart, v.generation = state.Resuming, state.PlaybackPart, state.Playback.Generation
}

const (
	playerBarInset = 10
	playerBarTop   = 5
	playerBarGap   = 2
	seekHeight     = 28
)

func (v *View) Refresh() {
	mount := v.mount
	if mount == nil {
		return
	}
	state := v.Player.State()
	previous := mount.current.Peek()
	if previous.Video.ID != state.Video.ID || previous.SelectedPart != state.SelectedPart {
		v.clearClick()
	}
	if previous.Video.ID != state.Video.ID || Closed(state) || v.Fullscreen() || v.theater {
		v.engagementDialog.Set(0)
	}
	if previous.danmakuError != v.DanmakuError || previous.prefetchError != v.DanmakuPrefetchError {
		v.lastDanmakuError = catalog.None
	}
	if !partsReady(state) || v.RealContent && len(state.Video.Parts) < 2 {
		v.partsOpen.Set(false)
	}
	if !Usable(state) {
		v.speedOpen.Set(false)
	}
	if !v.RealContent || Closed(state) {
		v.modeOpen.Set(false)
	}
	if v.Danmaku == nil || Closed(state) {
		v.danmakuOpen.Set(false)
	}
	if !v.RealContent || !qualityReady(state) || state.PlaybackPart != v.qualityPart || state.Playback.Generation != v.generation {
		v.qualityOpen.Set(false)
	}
	if !v.RealContent || !lineReady(state) || state.PlaybackPart != v.qualityPart || state.Playback.Generation != v.generation {
		v.lineOpen.Set(false)
	}
	if state.Playback.Duration != previous.Playback.Duration || state.Playback.Generation != v.generation ||
		state.PlaybackPart != v.qualityPart || !seekable(state) {
		v.seek.pressed = false
		mount.seekDeadline = time.Time{}
	}
	v.sample(state)
	v.sampleSeek(state)
	mount.position.Set(state.Playback.Position)
	v.volume.sample(state.Volume)
	mount.current.Set(v.presentation(state))
	mount.visible.Set(v.overlayVisible(state))
	if v.Danmaku != nil && !state.Resuming {
		var inset float32
		if v.RealContent && mount.visible.Peek() && (state.Playback.State == playback.Paused || state.Playback.State == playback.Ready) {
			// The controls can wrap in a narrow window. Only reserve the part
			// that overlaps the picture, leaving the black bars available.
			if overlap := mount.controls.LayoutBounds().H + playerBarInset - mount.letterbox; overlap > 0 {
				inset = overlap + 6
			}
		}
		v.Danmaku.RefreshWithInset(state.Playback, mount.width, mount.height, inset)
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
		style.Gap(18), basic.ContentBackground).Children(func() {
		gui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			gui.Box().Key("preview-cover").Style(style.Width(80), style.Height(45), basic.SubtleBackground).
				Role(gui.RoleImage).Label(func() string { return "Cover for " + current.Get().Video.Title }).Children(v.cover)
			gui.Column().Style(style.Gap(4)).Children(func() {
				basic.Text("LOCAL PREVIEW").Style(basic.Footnote, basic.BrandInk)
				basic.Text(func() string { return current.Get().Video.Title }).Key("video-title").Style(basic.LargeTitle)
				basic.Text(func() string { return current.Get().Video.Creator }).Style(basic.Secondary)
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
		basic.Text(func() string { return current.Get().Video.Description }).Key("video-description").Style(style.Width(content), basic.Reading, basic.SecondaryInk)
	})
}

// Use the same display aspect as the renderer, including non-square pixels.
// Until it arrives, use the playing quality even while a new choice resolves.
func DisplayAspect(state app.State) float64 {
	if s := state.Playback; s.DisplayWidth > 0 && s.DisplayHeight > 0 {
		return float64(s.DisplayWidth) / float64(s.DisplayHeight)
	} else if q, ok := qualityByID(state, state.PlaybackQuality); ok && q.Width > 0 && q.Height > 0 {
		return float64(q.Width) / float64(q.Height)
	}
	return 16.0 / 9
}

func fittedVideoSize(state app.State, width, height float32) gui.Size {
	aspect := DisplayAspect(state)
	return gui.Size{Width: min(width, float32(float64(height)*aspect)), Height: min(height, float32(float64(width)/aspect))}
}

func (v *View) player(width, height float32, fullscreen, partsMenu bool) {
	mount := v.mount
	moving := mount.progress != nil && !fullscreen
	viewport := func() gui.Rect {
		p := mount.progress()
		from, to := mount.inline, mount.expanded
		return gui.Rect{X: from.X * (1 - p), Y: from.Y * (1 - p), W: from.W + (to.W-from.W)*p, H: from.H + (to.H-from.H)*p}
	}
	video := gui.Box().Key("preview-video").Style(style.Width(width), style.Height(height), basic.VideoBackground).
		Role(gui.RoleGroup).Label(v.words("Video surface", "视频画面"))
	if moving {
		origin := mount.inline
		if v.theater {
			origin = mount.expanded
		}
		video.Style(basic.TheaterFrame(viewport, origin, mount.progress))
	}
	if v.ClosePicture != nil {
		// A focusable element cannot itself be a native drag handle.
		gui.Effect(func() { video.TabStop(!mount.visible.Get()) })
		gui.Watch(func() bool {
			return video.FocusVisible() || !video.Focused() && video.FocusWithin()
		}, func(held, _ bool) {
			v.controlsHeld = held
			mount.visible.Set(v.overlayVisible(mount.current.Peek().State))
		})
		video.OnHover(func(inside bool) {
			mount.hovered = inside
			mount.visible.Set(v.overlayVisible(mount.current.Peek().State))
		})
	} else {
		v.videoInput(video)
	}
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
			mount.letterbox = (height - h) / 2
			surface := gui.Box().Style(style.Position(style.Absolute), style.Width(w), style.Height(h))
			if moving {
				surface.Style(style.Left(0), style.Top(0), basic.FitPicture(viewport, w, h))
			} else {
				surface.Style(style.Left((width-w)/2), style.Top((height-h)/2))
			}
			surface.Children(func() {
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
		if v.ClosePicture != nil {
			gui.Box().DragWindow().Style(style.Position(style.Absolute), style.Width(width), style.Height(height))
			v.pictureControls(width)
			return
		}
		if v.RealContent && !v.presented {
			opening := v.opening
			if opening.Images == nil && v.Panel != nil {
				opening.Images = v.Panel.Covers
			}
			poster(opening, width, height, mount.current)
		}
		basic.MediaControls(mount.visible, func(bar gui.Element) {
			bar.Style(style.Left(0), style.Bottom(0), style.Width(width), style.Padding(12), style.Gap(7), basic.MediaBackground)
			innerWidth := width - 24
			if v.RealContent {
				innerWidth -= 2 * playerBarInset
				bar.Style(style.Left(playerBarInset), style.Bottom(playerBarInset), style.Width(width-2*playerBarInset), style.Padding(playerBarTop, 12, 8, 12), style.Gap(playerBarGap))
				if moving {
					bar.Style(style.Width(func() float32 { return viewport().W - 2*playerBarInset }))
				}
				basic.Surface(bar, basic.MediaOverlay)
			}
			bar.Children(func() {
				gui.DynamicOn(func() uint64 { return mount.current.Get().Playback.Generation }, func(generation uint64) {
					bar.Key(fmt.Sprintf("player-controls-%d", generation))
					v.transport(max(float32(1), innerWidth), partsMenu)
				})
			})
			mount.controls = bar
			var hovered, focused bool
			bar.OnHover(func(inside bool) {
				hovered = inside
				v.controlsHeld = hovered || focused
			})
			gui.Watch(bar.FocusWithin, func(inside, _ bool) {
				focused = inside
				v.controlsHeld = hovered || focused
			})
		})
		gui.Dynamic(func() { v.status(mount.current.Get(), width) })
	})
}
