package main

import (
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/danmaku"
	"my-bilibili/internal/playback"
)

func (c *clientCore) bindSegments(v *clientVideo) {
	if v == nil || v.live || v.overlay == nil {
		return
	}
	s := v.session.State()
	if s.Video.IsLive() || s.DetailPhase != app.DetailReady || s.PlaybackPart == "" || s.Playback.Generation == 0 {
		return
	}
	if s.Playback.Generation != v.presentationGeneration {
		if err := v.overlay.Reset(s.Playback.Generation); err != nil {
			v.loaderError = catalog.Unavailable
			return
		}
		v.presentationGeneration = s.Playback.Generation
		v.windowRevision = 0
		v.hasComment = false
	}
	if !v.loaderAttempted {
		v.loaderAttempted = true
		source, err := c.config.newSegments(c.group.scope, s.Video)
		if err == nil {
			v.loader, err = danmaku.NewLoader(source)
		}
		if err == nil {
			err = v.loader.Start(v.ctx)
		}
		if err != nil {
			v.loaderError = catalog.FailureCode(err)
			return
		}
	}
	if v.loader == nil {
		return
	}
	// A first history resume does not fetch segment one while its initial seek
	// is unresolved. Same-part quality replacement keeps its valid cache.
	ref := catalog.PartRef{Video: s.Video.ID, Part: s.PlaybackPart}
	old := v.loader.State()
	if s.Resuming && old.Ref != ref {
		return
	}
	for _, part := range s.Video.Parts {
		if part.ID == s.PlaybackPart {
			if err := v.loader.Bind(ref, part.Duration, s.Playback.Generation); err != nil {
				v.loaderError = catalog.FailureCode(err)
				return
			}
			break
		}
	}
	if !s.Resuming && s.ResumeError == catalog.None || s.Playback.State == playback.Loading {
		v.loaderSample = s.Playback
	}
	v.loader.Tick(v.loaderSample)
	state := v.loader.State()
	v.loaderError = state.Error
	if state.Revision == v.windowRevision {
		return
	}
	window := v.loader.Window()
	if window.Generation != s.Playback.Generation {
		return
	}
	if err := v.overlay.SetEntries(window.Generation, window.Entries); err != nil {
		v.loaderError = catalog.Unavailable
	}
	v.windowRevision = window.Revision
	v.hasComment = len(window.Entries) != 0
	if v.hasComment {
		v.firstComment = window.Entries[0].At
	}
}

func (c *clientCore) RetryDanmaku() error {
	if c.closing || c.group == nil || c.group.video == nil || c.group.video.retiring {
		return catalog.Closed
	}
	v := c.group.video
	if v.loader == nil {
		v.loaderAttempted, v.loaderError = false, catalog.None
		return nil
	}
	return v.loader.Retry()
}
