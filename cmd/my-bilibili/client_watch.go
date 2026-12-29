package main

import (
	"time"

	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	playerview "my-bilibili/internal/desktop/pages/player"
	"my-bilibili/internal/playback"
)

// Related videos are shared by the side panel and automatic continuation.
type watchRead struct {
	done   chan struct{}
	result *playerview.WatchResult
}

func (r *watchRead) finished() bool { return r.done == nil || channelDone(r.done) }

func (a *clientApplication) syncWatch(g *clientScope, v *clientVideo, state app.State) {
	if a.backend.verify != nil || v.live || state.Video.IsLive() || state.DetailPhase != app.DetailReady || v.retiring {
		return
	}
	panel := v.player.Panel
	if panel == nil {
		return
	}
	visible := a.shell.PlayerVisible()
	if visible {
		a.syncEngagement(g, v, state.Video)
	}
	panelVisible := visible && !v.player.Fullscreen() && !v.player.Theater()
	// Check before consuming completions: a write pending at EOF must cancel
	// continuation even if its receipt is ready on this same tick.
	if state.AwaitingNextVideo && (a.picture != nil || v.player.BlocksCommands() || panel.BlocksContinuation()) {
		v.session.CancelNextVideo()
		v.nextVideoAt = time.Time{}
	} else if state.AwaitingNextVideo && visible {
		v.readRelated(g, state.Video)
		a.advanceRelated(v, state.Video.ID, time.Now())
	} else {
		v.nextVideoAt = time.Time{}
	}
	v.syncComments(g, state.Video.ArchiveID, panelVisible && panel.ShowComments)
	if v.retiring || !panelVisible || panel.ShowComments {
		return
	}
	read := v.readRelated(g, state.Video)
	if read.finished() && v.ctx.Err() == nil {
		panel.Result = read.result
	}
}

func (v *clientVideo) readRelated(g *clientScope, video catalog.Video) *watchRead {
	read := &v.related
	if read.done == nil {
		read.done = make(chan struct{})
		go func() {
			defer close(read.done)
			result := &playerview.WatchResult{}
			videos, err := g.catalog.Related(v.ctx, video.ID)
			result.Videos = videos
			if err != nil {
				result.Error = catalog.FailureCode(err)
			}
			read.result = result
		}()
	}
	return read
}

// The UI pump owns the grace period. No timer callback or read completion
// can navigate independently of the still-mounted, still-ended visit.
func (a *clientApplication) advanceRelated(v *clientVideo, current catalog.VideoID, now time.Time) {
	if v.nextVideoAt.IsZero() {
		v.nextVideoAt = now.Add(3 * time.Second)
	}
	if !v.related.finished() || v.ctx.Err() != nil {
		return
	}
	result := v.related.result
	if result != nil && result.Error == catalog.None {
		for _, item := range result.Videos {
			if item.ID == current {
				continue
			}
			if now.Before(v.nextVideoAt) {
				return
			}
			v.session.CancelNextVideo()
			if err := v.player.Panel.Open(catalog.Entry{Kind: catalog.BVEntry, ID: string(item.ID)}); err != nil {
				a.core.navigationError = catalog.FailureCode(err)
			}
			return
		}
	}
	v.session.CancelNextVideo()
}

func (c *clientCore) currentVisit(v *clientVideo) navigationRequest {
	previous := *c.lastRequest
	s := v.session.State()
	previous.card = catalog.Summary{ID: s.Video.ID, Title: s.Video.Title, Creator: s.Video.Creator, AvatarID: s.Video.AvatarID, CoverID: s.Video.CoverID}
	if v.player.Panel != nil {
		previous.related = v.player.Panel.Position()
	}
	if s.PlaybackPart != "" {
		previous.options = app.Options{InitialPart: s.PlaybackPart, StartAt: v.session.ReplacementPosition(), Autoplay: s.DesiredPlaying}
		if s.Playback.State == playback.Ended {
			previous.options.StartAt = 0
		}
	}
	return previous
}

func (a *clientApplication) watchPanel(g *clientScope, v *clientVideo) *playerview.WatchPanel {
	if a.backend.verify != nil || v.live {
		return nil
	}
	return &playerview.WatchPanel{
		Discussion: catalog.NewDiscussion(g.scope.State().Authenticated),
		Covers:     scopeCoverView{g},
		Restore:    a.core.lastRequest.related,
		Open: func(entry catalog.Entry) error {
			if a.mounted != v || !a.shell.PlayerVisible() || !a.core.accepts(v.navigation) {
				return catalog.Canceled
			}
			previous := a.core.currentVisit(v)
			if err := a.core.OpenEntry(entry); err != nil {
				return err
			}
			a.core.lastRequest.previous = &previous
			return nil
		},
		Retry: func(comments bool) {
			if comments || a.mounted != v || !a.shell.PlayerVisible() || !a.core.accepts(v.navigation) {
				return
			}
			read := &v.related
			if read.finished() && read.result != nil && read.result.Error != catalog.None {
				*read = watchRead{}
			}
		},
	}
}
