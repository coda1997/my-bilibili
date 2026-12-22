package main

import (
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	playerview "my-bilibili/internal/desktop/pages/player"
)

// A visit owns at most one read per panel. Only the UI thread publishes its
// immutable result, after the worker has stopped writing it. Retirement cancels
// both reads through the same context as the video and joins them before reuse.
type watchRead struct {
	done   chan struct{}
	result *playerview.WatchResult
}

func (r *watchRead) finished() bool { return r.done == nil || channelDone(r.done) }

func (a *clientApplication) syncWatch(g *clientScope, v *clientVideo, state app.State) {
	if a.backend.verify != nil || state.DetailPhase != app.DetailReady || !a.shell.PlayerVisible() || v.player.Fullscreen() || v.player.Theater() {
		return
	}
	panel := v.player.Panel
	if panel == nil {
		return
	}
	read := &v.related
	if panel.ShowComments {
		read = &v.comments
	}
	if read.done == nil {
		read.done = make(chan struct{})
		comments := panel.ShowComments
		video := state.Video
		go func() {
			defer close(read.done)
			result := &playerview.WatchResult{}
			var err error
			if comments {
				result.Comments, err = g.catalog.Comments(v.ctx, video.ArchiveID)
			} else {
				result.Videos, err = g.catalog.Related(v.ctx, video.ID)
			}
			if err != nil {
				result.Error = catalog.FailureCode(err)
			}
			read.result = result
		}()
		return
	}
	if read.finished() && v.ctx.Err() == nil {
		panel.Result = read.result
	}
}

func (a *clientApplication) watchPanel(g *clientScope, v *clientVideo) *playerview.WatchPanel {
	if a.backend.verify != nil {
		return nil
	}
	return &playerview.WatchPanel{
		Covers:  scopeCoverView{g},
		Restore: a.core.lastRequest.related,
		Open: func(entry catalog.Entry) error {
			if a.mounted != v || !a.shell.PlayerVisible() || !a.core.accepts(v.navigation) {
				return catalog.Canceled
			}
			previous := *a.core.lastRequest
			s := v.session.State()
			previous.card = catalog.Summary{ID: s.Video.ID, Title: s.Video.Title, Creator: s.Video.Creator, AvatarID: s.Video.AvatarID, CoverID: s.Video.CoverID}
			previous.related = v.player.Panel.Position()
			if s.PlaybackPart != "" && !s.Resuming && s.ResumeError == catalog.None {
				previous.options = app.Options{InitialPart: s.PlaybackPart, StartAt: s.Playback.Position, Autoplay: s.DesiredPlaying}
			}
			if err := a.core.OpenEntry(entry); err != nil {
				return err
			}
			a.core.lastRequest.previous = &previous
			return nil
		},
		Retry: func(comments bool) {
			if a.mounted != v || !a.shell.PlayerVisible() || !a.core.accepts(v.navigation) {
				return
			}
			read := &v.related
			if comments {
				read = &v.comments
			}
			if read.finished() && read.result != nil && read.result.Error != catalog.None {
				*read = watchRead{}
			}
		},
	}
}
