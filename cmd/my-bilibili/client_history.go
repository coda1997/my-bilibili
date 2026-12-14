package main

import (
	"time"

	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/history"
)

func (c *clientCore) Continue(record history.Record) error {
	if record.Completed {
		return catalog.Invalid
	}
	return c.openRecord(record.Ref, record.Position)
}

func (c *clientCore) Replay(record history.Record) error {
	return c.openRecord(record.Ref, 0)
}

func (c *clientCore) openRecord(ref catalog.PartRef, startAt time.Duration) error {
	if ref.Video == "" || ref.Part == "" {
		return catalog.Invalid
	}
	entry := catalog.Entry{Kind: catalog.BVEntry, ID: string(ref.Video)}
	return c.Open(entry, app.Options{InitialPart: ref.Part, StartAt: startAt, Autoplay: true})
}

func (c *clientCore) observeHistory(v *clientVideo) {
	if v == nil || v.retiring {
		return
	}
	s := v.session.State()
	if s.WatchSequence == 0 || s.Resuming || s.ResumeError != catalog.None || s.PlaybackPart == "" {
		return
	}
	if c.watchedNavigation != v.navigation.Sequence || c.watchedSequence != s.WatchSequence {
		c.visit++
		c.watchedNavigation, c.watchedSequence = v.navigation.Sequence, s.WatchSequence
	}
	if c.history.State().Phase != history.Ready {
		return
	}
	for _, part := range s.Video.Parts {
		if part.ID != s.PlaybackPart {
			continue
		}
		record := history.Record{
			Ref:       catalog.PartRef{Video: s.Video.ID, Part: part.ID},
			Title:     s.Video.Title,
			PartTitle: part.Title,
			Position:  s.Playback.Position,
			Duration:  s.Playback.Duration,
		}
		err := c.history.Observe(history.Sample{Visit: c.visit, Playback: s.Playback.State, Record: record})
		if err != nil && c.closeError == nil {
			c.closeError = err
		}
		return
	}
}
