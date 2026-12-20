package browse

import (
	"slices"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/navigation"
	"my-bilibili/internal/desktop/components/video"
)

type Bookmark struct {
	Anchor, Focus catalog.VideoID
	offset, pitch float32
	Columns       int
}

type grid struct {
	scroll        *gui.ScrollState
	pitch, height float32
	columns       int
	visible       bool
	opening       catalog.VideoID
	restore       *Bookmark
	focusFallback bool
	batch         uint64
	list          bool
	cards         []catalog.Summary
	covers        video.Images
	open          func(catalog.Entry) error
}

type CardOptions struct {
	Wake        func()
	Actions     *video.Actions
	OpenCreator func(int64) error
	Progress    map[catalog.VideoID]video.Progress
}

func (g *grid) Opening() (Bookmark, catalog.Summary, video.Covers) {
	mark := g.Bookmark()
	mark.Focus = g.opening
	if i := g.Index(g.opening); i >= 0 {
		return mark, g.cards[i], g.covers
	}
	return mark, catalog.Summary{}, nil
}

func (g *grid) Restore(mark Bookmark)    { g.restore = &mark }
func (g *grid) List() bool               { return g.list }
func (g *grid) Offset() float32          { return g.scroll.Y() }
func (g *grid) Cards() []catalog.Summary { return slices.Clone(g.cards) }

func (g *grid) Hide() {
	g.visible, g.focusFallback = false, false
	g.restore = nil
}

func (g *grid) resetLayout() {
	g.batch++
	g.scroll = gui.NewScrollState()
	g.restore = nil
}

func (g *grid) Index(id catalog.VideoID) int {
	return slices.IndexFunc(g.cards, func(card catalog.Summary) bool { return card.ID == id })
}

func (g *grid) Bookmark() Bookmark {
	mark := Bookmark{pitch: g.pitch, Columns: g.columns}
	if g.scroll != nil && g.pitch > 0 && g.columns > 0 && len(g.cards) > 0 {
		offset := g.scroll.Y()
		row := min(max(0, int((offset-video.GridTop)/g.pitch)), (len(g.cards)-1)/g.columns)
		if offset >= video.GridTop+float32(row+1)*g.pitch-video.Gap && (row+1)*g.columns < len(g.cards) {
			row++
		}
		mark.Anchor = g.cards[row*g.columns].ID
		mark.offset = offset - video.GridTop - float32(row)*g.pitch
	}
	return mark
}

func (g *grid) NearbyCoverIDs() []string {
	if !g.visible || g.scroll == nil || g.columns <= 0 || g.pitch <= 0 {
		return nil
	}
	bottom := g.scroll.Y() + g.height
	for i := 0; i < len(g.cards); i += g.columns {
		if video.GridTop+float32(i/g.columns)*g.pitch < bottom {
			continue
		}
		var ids []string
		for _, card := range g.cards[i:min(i+g.columns, len(g.cards))] {
			if card.CoverID != "" {
				ids = append(ids, card.CoverID)
			}
		}
		return ids
	}
	return nil
}

func (g *grid) VisibleCoverIDs() []string {
	var ids []string
	if !g.visible || g.scroll == nil || g.columns == 0 {
		return ids
	}
	offset := g.scroll.Y()
	for index, card := range g.cards {
		top := video.GridTop + float32(index/g.columns)*g.pitch
		if top-offset < g.height && top+g.pitch-video.Gap > offset &&
			card.CoverID != "" && !slices.Contains(ids, card.CoverID) && len(ids) < 20 {
			ids = append(ids, card.CoverID)
		}
	}
	return ids
}

func (g *grid) renderGrid(label string, width, height float32, closing bool, options CardOptions, onError func(catalog.Code)) {
	columns, cardWidth, cardHeight, coverHeight := video.Dimensions(width, g.list)
	pitch := cardHeight + video.Gap
	if g.scroll == nil {
		g.scroll = gui.NewScrollState()
	}
	navigation.WakeOnScroll(g.scroll, options.Wake)
	mark := g.restore
	if mark == nil && g.columns != 0 && (columns != g.columns || pitch != g.pitch) {
		previous := g.Bookmark()
		mark = &previous
	}
	g.visible, g.height, g.pitch, g.columns = true, height, pitch, columns
	g.restore = nil
	focus := -1
	if mark != nil {
		focus = g.Index(mark.Focus)
		g.focusFallback = mark.Focus != "" && focus == -1
		if anchor := g.Index(mark.Anchor); anchor >= 0 {
			if mark.Columns == columns && (mark.pitch == pitch || focus < 0) {
				offset := mark.offset
				if offset > 0 && pitch != mark.pitch {
					offset *= (pitch - video.Gap) / (mark.pitch - video.Gap)
				}
				g.scroll.ScrollTo(0, video.GridTop+float32(anchor/columns)*pitch+offset)
			} else {
				target := anchor
				if focus >= 0 {
					target = focus
				}
				g.scroll.ScrollTo(0, float32(target/columns)*pitch)
			}
		}
	}
	grid := gui.ScrollView().Key("client-recommendation-grid").Style(style.Width(width), style.Height(height), style.Padding(video.GridTop, video.Padding, video.Padding, video.Padding),
		style.Gap(video.Gap)).TrackScroll(g.scroll).Label(label)
	if g.focusFallback {
		g.focusFallback = false
		grid.AutoFocus()
	}
	grid.Children(func() {
		for start := 0; start < len(g.cards); start += columns {
			gui.Row().Style(style.Gap(video.Gap), style.Height(cardHeight), style.Shrink(0)).Children(func() {
				for index := start; index < min(start+columns, len(g.cards)); index++ {
					card := g.cards[index]
					thumb := cardWidth
					if g.list {
						thumb = 192
					}
					options.Actions.Wrap(card, cardWidth, cardHeight, thumb, func() {
						g.card(options, onError, card, cardWidth, cardHeight, coverHeight, closing, index == focus)
					})
				}
			})
		}
	})
}

func (g *grid) card(options CardOptions, onError func(catalog.Code), card catalog.Summary, width, height, coverHeight float32, closing, focus bool) {
	batch := g.batch
	item := video.Card{Summary: card, Images: g.covers, Progress: options.Progress[card.ID], OpenCreator: options.OpenCreator}.
		Render(width, height, coverHeight, g.list, options.Actions != nil).Disabled(closing || g.open == nil)
	if focus {
		item.AutoFocus(gui.FocusOptions{PreventScroll: true})
	}
	item.OnClick(func() {
		if !g.visible || g.batch != batch || g.open == nil {
			return
		}
		g.opening = card.ID
		err := g.open(catalog.Entry{Kind: catalog.BVEntry, ID: string(card.ID)})
		g.opening = ""
		// Opening a card can retire its batch when the session has expired.
		if g.batch == batch && onError != nil {
			onError(feedback.ContentCode(err))
		}
	})
}
