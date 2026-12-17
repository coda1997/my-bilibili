// Package covers presents normalized covers with one bounded worker and cache.
package covers

import (
	"context"
	"errors"
	"image"
	"math"
	"slices"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

const pendingLimit = 20
const bitmapLimit = 12
const avatarLimit = 12

type State struct {
	Generation                       uint64
	Cached, Pending, Active, Workers int
	Error                            catalog.Code
	Closed                           bool
}

type bitmapEntry struct {
	bitmap *gui.Bitmap
	order  uint64
}

type avatarSlot struct {
	id  string
	box gui.Element
}

type request struct {
	id      string
	episode uint64
	ctx     context.Context
	cancel  context.CancelFunc
}

type result struct {
	request  request
	cover    catalog.Cover
	err      error
	consumed chan struct{}
}

// Presenter is UI-thread-only. Start owns the waiting worker, SetVisible changes
// intent, and Tick accepts results and submits work. Render never requests data.
type Presenter struct {
	source          catalog.CoverSource
	ctx             context.Context
	cancel          context.CancelFunc
	started, closed bool
	retiring        bool
	generation, age uint64
	visible, wanted []string
	episodes        map[string]uint64
	attempted       map[string]uint64
	failures        map[string]catalog.Code
	cache           map[string]bitmapEntry
	avatars         map[string]bitmapEntry
	slots           []*avatarSlot
	visibleAvatars  []string
	cacheVersion    *gui.Signal[uint64]
	pending         []string
	active          *request
	requests        chan request
	results         chan result
	done            chan struct{}
	makeBitmap      func(image.Image) *gui.Bitmap
}

func New(source catalog.CoverSource) (*Presenter, error) {
	if source == nil {
		return nil, catalog.Invalid
	}
	return &Presenter{source: source, episodes: map[string]uint64{}, attempted: map[string]uint64{},
		failures: map[string]catalog.Code{}, cache: map[string]bitmapEntry{}, avatars: map[string]bitmapEntry{},
		requests: make(chan request, 1), results: make(chan result, 1), done: make(chan struct{}),
		makeBitmap: gui.NewBitmap}, nil
}

func (p *Presenter) Start(ctx context.Context) error {
	if p.closed {
		return catalog.Closed
	}
	if ctx == nil {
		return catalog.Invalid
	}
	if p.started {
		return nil
	}
	p.started = true
	p.ctx, p.cancel = context.WithCancel(ctx)
	go p.work(p.ctx, p.source)
	return nil
}

func (p *Presenter) SetVisible(ids []string) error {
	return p.setVisible(ids, nil)
}

// SetViewport samples mounted avatar positions after layout. Cover requests
// take priority and keep their own cache budget. Both use the same worker.
func (p *Presenter) SetViewport(ids []string, showAvatars bool) error {
	if !showAvatars {
		return p.SetVisible(ids)
	}
	var avatars []string
	for _, slot := range p.slots {
		shown := slot.box.Shown()
		if shown.W > 0 && shown.H > 0 && !slices.Contains(avatars, slot.id) {
			avatars = append(avatars, slot.id)
			if len(avatars) == avatarLimit {
				break
			}
		}
	}
	return p.setVisible(ids, avatars)
}

func (p *Presenter) setVisible(ids, avatars []string) error {
	if p.closed {
		return catalog.Closed
	}
	if len(ids) > pendingLimit {
		return catalog.Invalid
	}
	visible := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != "" && !slices.Contains(visible, id) {
			visible = append(visible, id)
		}
	}
	if slices.Equal(visible, p.visible) && slices.Equal(avatars, p.visibleAvatars) {
		return nil
	}
	p.generation++
	p.visible = visible
	p.visibleAvatars = avatars
	p.wanted = slices.Concat(visible[:min(len(visible), bitmapLimit)], avatars)
	episodes, attempted, failures := map[string]uint64{}, map[string]uint64{}, map[string]catalog.Code{}
	for _, id := range p.wanted {
		if old := p.episodes[id]; old != 0 {
			episodes[id], attempted[id], failures[id] = old, p.attempted[id], p.failures[id]
		} else {
			episodes[id] = p.generation
		}
	}
	p.episodes, p.attempted, p.failures = episodes, attempted, failures
	p.notifyViews()
	if p.active != nil && p.episodes[p.active.id] != p.active.episode {
		p.active.cancel()
	}
	p.queue()
	return nil
}

func (p *Presenter) queue() {
	p.pending = nil
	for _, id := range p.wanted {
		if p.cache[id].bitmap == nil && p.avatars[id].bitmap == nil && p.attempted[id] != p.episodes[id] {
			p.pending = append(p.pending, id)
			if len(p.pending) == pendingLimit {
				break
			}
		}
	}
}

func (p *Presenter) RetryVisible() error {
	if p.closed {
		return catalog.Closed
	}
	if !p.started || p.active != nil {
		return catalog.Invalid
	}
	p.generation++
	for _, id := range p.wanted {
		p.episodes[id] = p.generation
		delete(p.attempted, id)
		delete(p.failures, id)
	}
	p.notifyViews()
	p.queue()
	return nil
}

func safeCode(err error) catalog.Code {
	var code catalog.Code
	if errors.As(err, &code) {
		switch code {
		case catalog.Invalid, catalog.Unsupported, catalog.Canceled, catalog.Timeout, catalog.Network,
			catalog.InvalidResponse, catalog.Unavailable, catalog.Restricted, catalog.LoginRequired,
			catalog.SessionExpired, catalog.VerificationRequired, catalog.RateLimited,
			catalog.ServiceUnavailable, catalog.QualityUnavailable, catalog.Closed:
			return code
		}
	}
	return catalog.Unavailable
}

func (p *Presenter) accept(value result) {
	defer close(value.consumed)
	defer value.request.cancel()
	p.active = nil
	id := value.request.id
	if p.closed || value.request.ctx.Err() != nil || p.episodes[id] != value.request.episode {
		p.queue()
		return
	}
	defer p.notifyViews()
	if value.err != nil {
		p.failures[id] = safeCode(value.err)
		return
	}
	cover := value.cover
	if cover.Width < 1 || cover.Width > 320 || cover.Height < 1 || cover.Height > 180 ||
		len(cover.RGBA) != cover.Width*cover.Height*4 {
		p.failures[id] = catalog.InvalidResponse
		return
	}
	cache, limit := p.cache, bitmapLimit
	if slices.Contains(p.visibleAvatars, id) {
		cache, limit = p.avatars, avatarLimit
	}
	if len(cache) >= limit {
		oldest := ""
		var age uint64
		for key, entry := range cache {
			if !slices.Contains(p.wanted, key) && (oldest == "" || entry.order < age) {
				oldest, age = key, entry.order
			}
		}
		delete(cache, oldest)
	}
	p.age++
	bitmap := p.makeBitmap(&image.RGBA{Pix: cover.RGBA, Stride: cover.Width * 4, Rect: image.Rect(0, 0, cover.Width, cover.Height)})
	cache[id] = bitmapEntry{bitmap: bitmap, order: p.age}
	delete(p.failures, id)
}

func (p *Presenter) notifyViews() {
	if p.cacheVersion != nil {
		p.cacheVersion.Set(p.cacheVersion.Peek() + 1)
	}
}

func (p *Presenter) Tick() {
	if !p.started || p.closed {
		return
	}
	if p.ctx.Err() != nil {
		p.Close()
		return
	}
	select {
	case value := <-p.results:
		p.accept(value)
		if len(p.pending) == 0 {
			p.queue()
		}
	default:
	}
	if p.active == nil && len(p.pending) > 0 {
		id := p.pending[0]
		p.pending = p.pending[1:]
		ctx, cancel := context.WithCancel(p.ctx)
		value := request{id: id, episode: p.episodes[id], ctx: ctx, cancel: cancel}
		p.attempted[id] = value.episode
		p.active = &value
		p.requests <- value
	}
}

func (p *Presenter) State() State {
	state := State{Generation: p.generation, Cached: len(p.cache), Pending: len(p.pending), Closed: p.closed}
	if p.started {
		select {
		case <-p.done:
		default:
			state.Workers = 1
			if p.active != nil || p.retiring {
				state.Active = 1
			}
		}
	}
	for _, id := range p.wanted {
		if code := p.failures[id]; code != catalog.None {
			state.Error = code
			break
		}
	}
	return state
}

func (p *Presenter) version() *gui.Signal[uint64] {
	if p.cacheVersion == nil {
		p.cacheVersion = gui.NewSignal(p.age)
	}
	return p.cacheVersion
}

func (p *Presenter) Avatar(id, name string, size float32, fallback func()) {
	if id == "" || p.closed {
		fallback()
		return
	}
	slot := &avatarSlot{id: id, box: gui.Box().Style(style.Size(size), style.Shrink(0))}
	p.slots = append(p.slots, slot)
	gui.OnCleanup(func() {
		if i := slices.Index(p.slots, slot); i >= 0 {
			p.slots = slices.Delete(p.slots, i, i+1)
		}
	})
	version := p.version()
	slot.box.Children(func() {
		gui.DynamicOn(func() *gui.Bitmap {
			version.Get()
			return p.avatars[id].bitmap
		}, func(bitmap *gui.Bitmap) {
			if bitmap == nil {
				fallback()
				return
			}
			gui.Avatar(name+"的头像", bitmap).Style(style.Size(size), style.Radius(size/2))
		})
	})
}

func (p *Presenter) Render(_ *gui.Context, id string, width, height float32) {
	if width <= 0 || height <= 0 || math.IsNaN(float64(width)) || math.IsNaN(float64(height)) ||
		math.IsInf(float64(width), 0) || math.IsInf(float64(height), 0) {
		return
	}
	version := p.version()
	type coverState struct {
		bitmap  *gui.Bitmap
		missing bool
	}
	gui.DynamicOn(func() coverState {
		version.Get()
		return coverState{p.cache[id].bitmap, id == "" || p.closed || p.failures[id] != catalog.None}
	}, func(state coverState) {
		slot := style.Of(style.Width(width), style.Height(height))
		if state.bitmap != nil {
			gui.Image(state.bitmap).Fit(gui.Contain).Style(slot).Label("视频封面")
			return
		}
		if !state.missing {
			gui.Box().Style(slot, style.Background(style.Palette.Surface))
			return
		}
		gui.Box().Style(slot, style.Background(style.Palette.Surface),
			style.Align(style.Center), style.Justify(style.Center)).Role(gui.RoleImage).Label("暂无封面").Children(func() {
			if !p.closed {
				gui.Text("暂无封面").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
		})
	})
}

func (p *Presenter) Close() {
	if p.closed {
		return
	}
	p.closed = true
	p.generation++
	p.retiring = p.active != nil
	if p.active != nil {
		p.active.cancel()
	}
	p.active, p.source = nil, nil
	p.visible, p.wanted, p.pending = nil, nil, nil
	p.avatars, p.slots, p.visibleAvatars = nil, nil, nil
	p.cache, p.episodes, p.attempted, p.failures = nil, nil, nil, nil
	p.notifyViews()
	p.cacheVersion = nil
	if p.cancel != nil {
		p.cancel()
	} else {
		close(p.done)
	}
	p.ctx, p.cancel = nil, nil
}

func (p *Presenter) Done() <-chan struct{} { return p.done }

func (p *Presenter) work(ctx context.Context, source catalog.CoverSource) {
	defer func() {
		select {
		case <-p.results:
		default:
		}
		select {
		case <-p.requests:
		default:
		}
		close(p.done)
	}()
	for {
		var value request
		select {
		case <-ctx.Done():
			return
		case value = <-p.requests:
		}
		out := result{request: value, consumed: make(chan struct{})}
		if err := value.ctx.Err(); err != nil {
			out.err = err
		} else {
			out.cover, out.err = source.Cover(value.ctx, value.id)
		}
		select {
		case <-ctx.Done():
			return
		case p.results <- out:
		}
		select {
		case <-ctx.Done():
			return
		case <-out.consumed:
		}
	}
}
