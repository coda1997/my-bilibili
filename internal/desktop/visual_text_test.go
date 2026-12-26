package desktop

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/design/basic"
)

// Button children are absent from AccessAll. Find their layout boxes, then
// check the painted text as well: Find alone ignores clips inside the button.
func auditCardText(ui *gui.Tester, img *image.RGBA, label string, card catalog.Summary) error {
	button, ok := ui.AccessByRole(gui.RoleButton, label)
	if !ok || button.Bounds.Empty() {
		return fmt.Errorf("missing card %q", label)
	}
	title, ok := ui.Find(card.Title)
	if !ok {
		return fmt.Errorf("missing title %q", card.Title)
	}
	author, ok := ui.Find(card.Creator)
	if !ok {
		return fmt.Errorf("missing author %q", card.Creator)
	}
	if _, row := ui.AccessByRole(gui.RoleListItem, card.Title); row {
		// The search row's label shadows its title in Find. Only the title
		// paints to the right of the cover and above the byline.
		cover, hasCover := ui.Find("Synthetic cover")
		avatar, hasAvatar := ui.Find("Synthetic avatar")
		if !hasCover || !hasAvatar {
			return fmt.Errorf("missing search card landmarks for %q", card.Title)
		}
		left := cover.X + cover.W
		title = gui.Rect{X: left, Y: title.Y, W: title.X + title.W - left, H: avatar.Y - title.Y}
	}
	if !title.Intersect(author).Empty() {
		return fmt.Errorf("%q title %v overlaps author %v", label, title, author)
	}
	// Measure the same strings without container clips on this host. Font
	// fallback can reserve space for missing glyphs without painting them.
	reference := gui.NewTester(func() {
		gui.Column().Style(basic.ContentBackground).Children(func() {
			basic.Text(card.Title, basic.VideoTitle)
			basic.Text(card.Creator, basic.Caption)
		})
	}, 320, 80)
	defer reference.Close()
	unclipped := reference.Image()
	for _, text := range []struct {
		name string
		box  gui.Rect
	}{
		{card.Title, title},
		{card.Creator, author},
	} {
		r := text.box
		visible := button.Bounds.Intersect(r)
		if visible.Empty() || r.W-visible.W > .01 || r.H-visible.H > .01 {
			return fmt.Errorf("%q outside card %v: %v", text.name, button.Bounds, r)
		}
		box, ok := reference.Find(text.name)
		want := textInk(unclipped, box)
		if !ok || want.Empty() {
			return fmt.Errorf("no reference ink for %q", text.name)
		}
		ink := textInk(img, r)
		// Fractional placement and antialiasing can move either edge a pixel.
		if ink.Empty() || ink.Dx()+2 < want.Dx() || ink.Dy()+2 < want.Dy() {
			return fmt.Errorf("%q missing or clipped: ink %v in %v, unclipped size %v", text.name, ink, r, want.Size())
		}
	}
	return nil
}

func textInk(img *image.RGBA, box gui.Rect) image.Rectangle {
	area := image.Rect(int(box.X), int(box.Y), int(box.X+box.W), int(box.Y+box.H)).Intersect(img.Bounds())
	background := int(img.RGBAAt(area.Min.X, area.Min.Y).G)
	var ink image.Rectangle
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if delta := int(img.RGBAAt(x, y).G) - background; delta < -45 || delta > 45 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return ink
}

func TestVisualAuditCardText(t *testing.T) {
	normal := visualCards()[0]
	// Reproduce the narrow ink of a digits-only fallback even on CJK hosts.
	narrow := normal
	narrow.Title, narrow.Creator = "01", "02"
	for _, tc := range []struct {
		name                   string
		card                   catalog.Summary
		title                  bool
		authorWidth, authorTop float32
		want                   string
	}{
		{"intact", normal, true, 120, 40, ""},
		{"narrow intact", narrow, true, 120, 40, ""},
		{"narrow clipped", narrow, true, 6, 40, "missing or clipped"},
		{"missing title", normal, false, 120, 40, "missing title"},
		{"clipped author", normal, true, 18, 40, "missing or clipped"},
		{"overlap", normal, true, 120, 12, "overlaps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card := tc.card
			label := visualCardLabel(card)
			ui := gui.NewTester(func() {
				basic.Action(basic.Card).Label(label).Style(style.Size(180, 80), basic.ContentBackground).Children(func() {
					if tc.title {
						basic.Text(card.Title, basic.VideoTitle).Style(style.Position(style.Absolute), style.Top(8))
					}
					gui.Box().Style(style.Position(style.Absolute), style.Top(tc.authorTop), style.Width(tc.authorWidth), style.Overflow(style.Clip)).Children(func() {
						basic.Text(card.Creator, basic.Caption).Style(style.Width(120), style.SingleLine(true))
					})
				})
			}, 200, 100)
			defer ui.Close()
			if err := auditLeaves(ui, image.Pt(200, 100)); err != nil {
				t.Fatalf("fixture changed the accessible button: %v", err)
			}
			err := auditCardText(ui, ui.Image(), label, card)
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("card audit: %v, want %q", err, tc.want)
			}
		})
	}
}

func TestVisualAuditSearchRowLabelCannotReplaceTitle(t *testing.T) {
	card := visualCards()[0]
	ui := gui.NewTester(func() {
		gui.Box().Role(gui.RoleListItem).Label(card.Title).Style(style.Size(240, 90)).Children(func() {
			basic.Action(basic.Card).Label("播放视频").Style(style.Size(240, 90), basic.ContentBackground).Children(func() {
				gui.Box().Label("Synthetic cover").Style(style.Size(80, 80))
				gui.Row().Style(style.Position(style.Absolute), style.Left(90), style.Top(50)).Children(func() {
					gui.Box().Label("Synthetic avatar").Style(style.Size(24))
					basic.Text(card.Creator, basic.Caption)
				})
			})
		})
	}, 260, 100)
	defer ui.Close()
	if _, ok := ui.Find(card.Title); !ok {
		t.Fatal("fixture must retain the row label")
	}
	if err := auditCardText(ui, ui.Image(), "播放视频", card); err == nil || !strings.Contains(err.Error(), card.Title+`" missing or clipped`) {
		t.Fatalf("expected the missing painted title, got %v", err)
	}
}

func TestVisualAuditDuplicateCaption(t *testing.T) {
	const caption = "正在加载…"
	ui := gui.NewTester(func() {
		gui.Box().Style(style.Width(54), style.Overflow(style.Clip)).Children(func() {
			gui.Box().Style(style.Width(160)).Children(func() { basic.LoadingLabel(caption) })
		})
	}, 200, 80)
	defer ui.Close()
	spinner, ok := ui.AccessByRole(gui.RoleProgress, caption)
	text, found := ui.AccessByRole(gui.RoleText, caption)
	if !ok || !found || text.Bounds.Empty() || !text.Bounds.Intersect(spinner.Bounds).Empty() {
		t.Fatalf("expected distinct spinner and partially visible caption: %v %v", spinner.Bounds, text.Bounds)
	}
	if err := auditLeaves(ui, image.Pt(200, 80)); err == nil || !strings.Contains(err.Error(), caption+`" clipped`) {
		t.Fatalf("expected a clipped caption, got %v", err)
	}
}
