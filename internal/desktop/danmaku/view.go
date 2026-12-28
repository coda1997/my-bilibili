// Package danmakuview owns retained text and controls for a media-time timeline.
// View and its methods belong to the UI thread; drawing never advances time.
package danmakuview

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/danmaku"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/playback"
)

type ItemState struct {
	Index                         int
	Mode                          danmaku.Mode
	Lane                          int
	Progress, X, Y, Width, Height float64
}

type State struct {
	Generation, Revision uint64
	Position             time.Duration
	Width, Height        float64
	Lanes                int
	Settings             danmaku.Settings
	Stats                danmaku.Stats
	Active, Layouts      int
	Items                []ItemState
	Error                danmaku.ErrorCode
	Closed               bool
}

type layoutKey struct {
	generation, revision uint64
	index                int
	fontSize             float64
}

type shapedText struct {
	layout        *gui.TextLayout
	width, height float32
}

type paintItem struct {
	layout           *gui.TextLayout
	x, y, top        float32
	at, life         time.Duration
	origin, distance float64
	color            style.Color
}

type preparedFrame struct {
	scrolling  bool
	position   time.Duration
	lineHeight float32
	shadow     style.Color
	items      []paintItem
}

type overlayMount struct {
	window      *gui.Context
	bottomInset float32
	surface     gui.Element
	sample      playback.Snapshot
	frame       preparedFrame
	size        *gui.Signal[gui.Size]
	failed      *gui.Signal[bool]
	motion      *gui.FrameLoop
	clock       danmakuClock
}

type View struct {
	timeline                            *danmaku.Timeline
	layouts                             map[layoutKey]shapedText
	state                               State
	entryError, configError, frameError danmaku.ErrorCode
	closed                              bool
	shape                               func(*gui.Context, string, gui.Font) shapedText
	mount                               *overlayMount
	controls                            *controlBindings
}

func New() *View {
	return &View{
		timeline: danmaku.New(),
		state:    State{Settings: danmaku.DefaultSettings(), Items: []ItemState{}},
		shape:    shapeText,
	}
}

func shapeText(window *gui.Context, text string, font gui.Font) shapedText {
	const lineHeight = 1.25
	var layout *gui.TextLayout
	if window != nil {
		params := gui.TextLayout{}.Params
		params.Text = text
		params.Style.Size, params.Style.Weight = font.Size, font.Weight
		params.Style.Lang, params.Style.LineHeight = font.Lang, lineHeight
		layout = window.TextSystem().Layout(params)
	} else {
		layout = gui.ShapeText(text, style.Of(style.FontSize(font.Size), style.FontWeight(font.Weight), style.LineHeight(lineHeight)), 0)
	}
	if layout == nil {
		return shapedText{}
	}
	return shapedText{layout: layout, width: layout.Width, height: layout.Height}
}

func (v *View) Reset(generation uint64) error {
	previous := v.state.Generation
	if err := v.timeline.Reset(generation); err != nil {
		return err
	}
	if generation > previous {
		v.entryError, v.configError, v.frameError = danmaku.NoError, danmaku.NoError, danmaku.NoError
		v.retire()
	}
	return nil
}

func (v *View) SetEntries(generation uint64, entries []danmaku.Entry) error {
	if err := v.timeline.SetEntries(generation, entries); err != nil {
		if err == danmaku.Invalid && generation > 0 && generation == v.state.Generation {
			v.entryError = danmaku.Invalid
			v.setError()
		}
		return err
	}
	v.entryError = danmaku.NoError
	v.retire()
	return nil
}

func (v *View) SetUnavailable(generation uint64) error {
	if err := v.SetEntries(generation, nil); err != nil {
		return err
	}
	v.entryError = danmaku.Unavailable
	v.setError()
	return nil
}

func (v *View) Settings() danmaku.Settings { return v.timeline.Settings() }

func (v *View) Configure(settings danmaku.Settings) error {
	previous := v.Settings()
	if err := v.timeline.Configure(settings); err != nil {
		if err == danmaku.Invalid {
			v.configError = danmaku.Invalid
			v.setError()
		}
		return err
	}
	v.configError = danmaku.NoError
	if settings != previous {
		v.retire()
		if v.controls != nil {
			v.controls.update(settings)
		}
	} else {
		v.setError()
	}
	return nil
}

// retire publishes an empty prepared frame immediately, including when a
// mutation happens after the surface was built but before observation. The
// zero geometry and position are valid model inputs, so Frame cannot fail.
func (v *View) retire() {
	v.layouts = nil
	if v.mount != nil {
		v.mount.stopMotion()
		v.mount.frame = preparedFrame{}
		v.mount.surface.Repaint()
	}
	frame, _ := v.timeline.Frame(playback.Snapshot{}, 0, 0)
	v.state = frameState(frame)
	v.setError()
}

func frameState(frame danmaku.Frame) State {
	return State{
		Generation: frame.Generation, Revision: frame.Revision, Position: frame.Position,
		Width: frame.Width, Height: frame.Height, Lanes: frame.Lanes,
		Settings: frame.Settings, Stats: frame.Stats, Closed: frame.Closed, Items: []ItemState{},
	}
}

func (v *View) setError() {
	switch {
	case v.configError != danmaku.NoError:
		v.state.Error = v.configError
	case v.entryError != danmaku.NoError:
		v.state.Error = v.entryError
	default:
		v.state.Error = v.frameError
	}
}

func positive(value float32) bool {
	return value > 0 && !math.IsNaN(float64(value)) && !math.IsInf(float64(value), 0)
}

// A fallback glyph can exceed the schedule's em estimate. Remember just
// the rejected width until the lane has space or the entry leaves the frame.
func (v *View) layout(window *gui.Context, key layoutKey, item danmaku.Item) shapedText {
	text, cached := v.layouts[key]
	if cached && (text.layout != nil || item.MaxWidth > 0 && float64(text.width) > item.MaxWidth) {
		return text
	}
	return v.shape(window, item.Text, gui.Font{Size: float32(key.fontSize), Weight: 600, Lang: "zh-Hans"})
}

func (v *View) prepare(snapshot playback.Snapshot, width, height float32) preparedFrame {
	if snapshot.State == playback.Closed {
		v.Close()
	}
	usableHeight := height
	if v.mount != nil && v.mount.bottomInset > 0 {
		usableHeight = max(0, height-v.mount.bottomInset)
	}
	frame, err := v.timeline.Frame(snapshot, float64(width), float64(usableHeight))
	items := v.state.Items[:0]
	v.state = frameState(frame)
	if !frame.Closed && err == nil {
		v.state.Height = float64(height)
	}
	v.frameError = danmaku.NoError
	if err != nil {
		v.layouts = nil
		v.frameError = danmaku.Invalid
		v.setError()
		return preparedFrame{}
	}

	prepared := preparedFrame{
		position:   frame.Position,
		lineHeight: float32(frame.LineHeight),
		shadow:     style.RGBA(0, 0, 0, float32(frame.Settings.Opacity)),
		items:      make([]paintItem, 0, len(frame.Items)),
	}
	v.state.Items = items
	// Usually only the time changed. Keep the existing cache when the
	// complete set of visible keys survives the sample.
	active := v.layouts
	reuse := len(active) == len(frame.Items)
	if reuse {
		for _, item := range frame.Items {
			if _, ok := active[layoutKey{frame.Generation, frame.Revision, item.Index, frame.Settings.FontSize}]; !ok {
				reuse = false
				break
			}
		}
	}
	if !reuse {
		active = make(map[layoutKey]shapedText, len(frame.Items))
	}
	var window *gui.Context
	if v.mount != nil {
		window = v.mount.window
	}
	for _, item := range frame.Items {
		key := layoutKey{frame.Generation, frame.Revision, item.Index, frame.Settings.FontSize}
		text := v.layout(window, key, item)
		if item.MaxWidth > 0 && positive(text.width) && float64(text.width) > item.MaxWidth {
			v.state.Stats.Overflow++
			active[key] = shapedText{width: text.width}
			continue
		}
		if text.layout == nil || !positive(text.width) || !positive(text.height) {
			v.frameError = danmaku.Unavailable
			delete(active, key)
			continue
		}
		active[key] = text
		w, h := float64(text.width), float64(text.height)
		origin, distance := (frame.Width-w)/2, 0.0
		switch item.Mode {
		case danmaku.ScrollRTL:
			origin, distance = frame.Width, -(frame.Width + w)
		case danmaku.ScrollLTR:
			origin, distance = -w, frame.Width+w
		}
		prepared.scrolling = prepared.scrolling || distance != 0
		x := origin + item.Progress*distance
		y := item.Top + (frame.LineHeight-h)/2
		v.state.Items = append(v.state.Items, ItemState{
			Index: item.Index, Mode: item.Mode, Lane: item.Lane, Progress: item.Progress,
			X: x, Y: y, Width: w, Height: h,
		})
		prepared.items = append(prepared.items, paintItem{
			layout: text.layout, x: float32(x), y: float32(y), top: float32(item.Top),
			at: item.At, life: item.Lifetime, origin: origin, distance: distance,
			color: style.RGBA(uint8(item.Color>>16), uint8(item.Color>>8), uint8(item.Color), float32(frame.Settings.Opacity)),
		})
	}
	v.layouts = active
	v.state.Active, v.state.Layouts = len(prepared.items), len(prepared.items)
	v.setError()
	return prepared
}

func (v *View) draw(frame preparedFrame) func(*gui.Painter, gui.Rect) {
	return func(p *gui.Painter, rect gui.Rect) {
		// mygo may retain an outgoing callback. This is the only mutable state
		// consulted by painting, and both Close and paint belong to the UI owner.
		if v.closed {
			return
		}
		p.Clip(rect, 0, func() {
			for _, item := range frame.items {
				if item.at > frame.position {
					continue
				}
				lane := gui.Rect{X: rect.X, Y: rect.Y + item.top, W: rect.W, H: frame.lineHeight}
				p.Clip(lane, 0, func() {
					x, y := rect.X+item.x, rect.Y+item.y
					p.Text(item.layout, x+1, y+1, frame.shadow)
					p.Text(item.layout, x, y, item.color)
				})
			}
		})
	}
}

func (v *View) Render(c *gui.Context, snapshot playback.Snapshot, width, height float32) {
	if v.mount == nil || v.mount.window != c {
		// Shaped text belongs to the presenting window's text system.
		v.layouts = nil
	}
	mount := &overlayMount{window: c, sample: snapshot}
	v.mount = mount
	mount.frame = v.prepare(snapshot, width, height)
	mount.motion = gui.OnFrame(mount.advance)
	mount.motion.Stop()
	mount.size = gui.NewSignal(gui.Size{Width: float32(v.state.Width), Height: float32(v.state.Height)})
	mount.failed = gui.NewSignal(v.state.Error != danmaku.NoError)
	mount.surface = gui.Box().Key("danmaku-surface").Style(style.Position(style.Absolute), style.Left(0), style.Top(0),
		style.Width(func() float32 { return mount.size.Get().Width }), style.Height(func() float32 { return mount.size.Get().Height })).
		PassThrough(true).Label("Danmaku overlay").Draw(func(painter *gui.Painter, bounds gui.Rect) {
		v.draw(mount.frame)(painter, bounds)
	})
	gui.Show(mount.failed, func() {
		basic.Text("Danmaku unavailable").Key("danmaku-error").Style(style.Position(style.Absolute), style.Left(8), style.Top(8),
			basic.MediaError).PassThrough(true)
	})
	gui.OnCleanup(func() {
		mount.frame = preparedFrame{}
		if v.mount == mount {
			v.mount = nil
		}
	})
}

func (v *View) Refresh(snapshot playback.Snapshot, width, height float32) {
	v.RefreshWithInset(snapshot, width, height, 0)
}

// RefreshWithInset fits lanes above the controls while keeping the overlay
// aligned with the full picture for clipping and input.
func (v *View) RefreshWithInset(snapshot playback.Snapshot, width, height, bottomInset float32) {
	mount := v.mount
	if mount == nil {
		return
	}
	if mount.sample == snapshot && mount.bottomInset == bottomInset && float32(v.state.Width) == width && float32(v.state.Height) == height &&
		v.state.Error == danmaku.NoError && !mount.failed.Peek() {
		return
	}
	previous := v.state
	mount.bottomInset = bottomInset
	frame := v.prepare(snapshot, width, height)
	mount.update(snapshot, frame, previous, v.state)
	mount.size.Set(gui.Size{Width: float32(v.state.Width), Height: float32(v.state.Height)})
	mount.failed.Set(v.state.Error != danmaku.NoError)
	mount.surface.Repaint()
}

func (v *View) State() State {
	state := v.state
	state.Items = append([]ItemState{}, state.Items...)
	return state
}

func (v *View) Close() {
	if v.closed {
		return
	}
	v.closed = true
	if v.controls != nil {
		v.controls.closed.Set(true)
	}
	v.timeline.Close()
	v.entryError, v.configError, v.frameError = danmaku.NoError, danmaku.NoError, danmaku.NoError
	v.retire()
}
