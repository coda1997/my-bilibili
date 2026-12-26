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
		if c.group.cloud != nil {
			c.group.cloud.finishVisit()
		}
		c.visit++
		v.artwork = c.group.catalog.ArtworkKey(s.Video.CoverID)
		c.watchedNavigation, c.watchedSequence = v.navigation.Sequence, s.WatchSequence
	}
	// A late load must use the same device vs. cloud ordering as initial
	// selection. Only protect device progress if it would have won there.
	if v.lateHistory {
		if !c.history.Loaded() {
			return
		}
		previous, local := c.history.ResumeTarget(catalog.LibraryVideo{
			Summary:   catalog.Summary{ID: s.Video.ID},
			WatchedAt: v.cloudWatchedAt,
		})
		if local && s.WatchSequence == 1 && (previous.Part != s.PlaybackPart || previous.Completed || s.Playback.Position < previous.Position) {
			return
		}
		v.lateHistory = false
	}
	for _, part := range s.Video.Parts {
		if part.ID != s.PlaybackPart {
			continue
		}
		c.observeCloudHistory(s, part.Duration)
		if c.history.Status().Phase != history.Ready {
			return
		}
		record := history.Record{
			Ref:       catalog.PartRef{Video: s.Video.ID, Part: part.ID},
			Title:     s.Video.Title,
			PartTitle: part.Title,
			Creator:   s.Video.Creator,
			Artwork:   v.artwork,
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
