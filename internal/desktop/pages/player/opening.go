package player

import (
	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
)

// OpeningPage precedes the session and also owns in-place navigation retry.
func OpeningPage(width, height float32, opening video.Opening, status func()) {
	layout := watchLayout{
		picture: func(w, h float32) {
			gui.Box().Key("client-detail-state").Role(gui.RoleGroup).Label("视频画面").
				Style(style.Width(w), style.Height(h), basic.VideoBackground, basic.VideoClip).Children(func() {
				poster(opening, w, h, nil)
				gui.Column().Style(style.Position(style.Absolute), style.Left(18), style.Top(18),
					style.Gap(7), style.Align(style.Start)).Children(status)
			})
		},
		info:  func(w float32) { openingInfo(opening, w) },
		panel: openingPanel,
	}
	layout.render(width, height, width >= 1000)
}

// LiveOpeningPage precedes a live session without mounting a VOD side panel.
func LiveOpeningPage(width, height float32, opening video.Opening, status func()) {
	layout := watchLayout{
		picture: func(w, h float32) {
			gui.Box().Key("client-detail-state").Role(gui.RoleGroup).Label("直播画面").
				Style(style.Width(w), style.Height(h), basic.VideoBackground, basic.VideoClip).Children(func() {
				poster(opening, w, h, nil)
				gui.Column().Style(style.Position(style.Absolute), style.Left(18), style.Top(18),
					style.Gap(7), style.Align(style.Start)).Children(status)
			})
		},
		info: func(w float32) { openingInfo(opening, w) },
	}
	layout.render(width, height, false)
}

// Keep the native surface mounted under the poster. Only subscribe to cached
// pixels until this visit has painted its first picture.
func poster(opening video.Opening, width, height float32, current *gui.Signal[playerPresentation]) {
	if opening.Images == nil {
		return
	}
	gui.DynamicOn(func() *gui.Bitmap {
		var detailID string
		if current != nil {
			frame := current.Get()
			if frame.presented || frame.Closing {
				return nil
			}
			detailID = frame.Video.CoverID
		}
		if id := opening.Card.CoverID; id != "" {
			if image := opening.Images.CachedCover(id); image != nil {
				return image
			}
		}
		if detailID != "" && detailID != opening.Card.CoverID {
			return opening.Images.CachedCover(detailID)
		}
		return nil
	}, func(bitmap *gui.Bitmap) {
		if bitmap == nil {
			return
		}
		w, h := min(width, height*16/9), min(height, width*9/16)
		box := gui.Box().PassThrough(true).Style(style.Position(style.Absolute), style.Left((width-w)/2), style.Top((height-h)/2),
			style.Width(w), style.Height(h), basic.VideoClip)
		opening.Origin.Poster(box)
		box.Children(func() {
			basic.Image(bitmap).Fit(gui.Contain).Style(style.Size(style.Fill)).Label("视频封面").PassThrough(true)
		})
	})
}

func openingInfo(opening video.Opening, width float32) {
	card := opening.Card
	if card.Title == "" {
		basic.Placeholder(width*.7, 22, 6)
	} else {
		basic.Text(card.Title).Key("video-title").Style(style.Width(width), basic.PageTitle, style.MaxLines(2)).TooltipTruncated()
	}
	images, _ := opening.Images.(creator.Avatars)
	gui.Row().Style(style.Width(width), style.Gap(10), style.Align(style.Center)).Children(func() {
		byline(images, card.Creator, card.AvatarID, 0, nil, width)
	})
}

func byline(images creator.Avatars, name, avatar string, id int64, open func(int64) error, width float32) {
	if name == "" {
		basic.Placeholder(36, 36, 18)
		basic.Placeholder(min(112, width-46), 14, 5)
		return
	}
	creator.Byline(images, name, avatar, id, open, width, 36, 10, basic.Headline)
}

// Only reveal the interactive tabs once the part count is known.
func openingPanel(width, height float32) {
	gui.Column().Style(style.Width(width), style.Height(height), style.Gap(14)).Children(func() {
		basic.Placeholder(width, 34, 17)
		thumb, row := video.CompactSize(width)
		for remaining := height - 48; remaining >= row; remaining -= row + 14 {
			gui.Row().Style(style.Width(width), style.Height(row), style.Gap(10), style.Align(style.Center)).Children(func() {
				basic.Placeholder(thumb, thumb*9/16, 10)
				gui.Column().Style(style.Gap(9)).Children(func() {
					basic.Placeholder(width-thumb-10, 13, 5)
					basic.Placeholder((width-thumb-10)*.6, 11, 5)
				})
			})
		}
	})
}
