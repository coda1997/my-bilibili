package main

import (
	"log"

	"my-bilibili/internal/app"
)

// One worker per client, not per account. The UI owns current and replaces
// queued snapshots during a drag; closing drains the final snapshot.
type clientPreferences struct {
	current app.Preferences
	edits   app.PreferenceEdits
	loaded  chan app.Preferences
	updates chan preferenceUpdate
	done    chan struct{}
}

type preferenceUpdate struct {
	settings app.Preferences
	edits    app.PreferenceEdits // Zero for a full snapshot after Load.
}

func (p *clientPreferences) start(store app.PreferenceStore) {
	if store == nil {
		return
	}
	p.loaded = make(chan app.Preferences, 1)
	p.updates = make(chan preferenceUpdate, 1)
	p.done = make(chan struct{})
	go func(loaded chan<- app.Preferences) {
		defer close(p.done)
		settings, err := store.Load()
		if err != nil || settings.Validate() != nil {
			log.Print("Could not load playback preferences; using defaults")
			settings = app.DefaultPreferences()
		}
		loaded <- settings
		for update := range p.updates {
			// Close can drain a partial update before the UI accepts Load.
			if update.edits != 0 {
				update.settings = settings.ApplyEdits(update.settings, update.edits)
			}
			if err := store.Save(update.settings); err != nil {
				log.Print("Could not save playback preferences")
			}
		}
	}(p.loaded)
}

func (p *clientPreferences) capture(v *clientVideo) {
	if v == nil || v.retiring {
		return
	}
	danmakuSettings := p.current.Danmaku
	if v.overlay != nil {
		danmakuSettings = v.overlay.Settings()
	}
	next := app.Preferences{Playback: v.session.Settings(), Danmaku: danmakuSettings}
	edits := p.edits
	if p.loaded != nil {
		edits |= v.session.SettingsEdits()
		if v.overlay != nil && next.Danmaku != p.current.Danmaku {
			edits |= app.EditedDanmaku
		}
	}
	if next == p.current && edits == p.edits {
		return
	}
	p.current, p.edits = next, edits
	if p.updates != nil {
		select {
		case <-p.updates:
		default:
		}
		p.updates <- preferenceUpdate{settings: next, edits: edits}
	}
}

func (c *clientCore) syncPreferences() {
	p := &c.preferences
	v := c.pending
	if v == nil && c.group != nil && c.group.video != nil && !c.group.video.retiring {
		v = c.group.video
	}
	p.capture(v)
	select {
	case settings := <-p.loaded:
		settings = settings.ApplyEdits(p.current, p.edits)
		p.edits = 0
		p.loaded = nil
		p.current = settings
		if v != nil {
			if err := v.session.RestoreSettings(settings.Playback); err != nil {
				log.Print("Could not apply playback preferences")
			}
			if v.overlay != nil {
				if err := v.overlay.Configure(settings.Danmaku); err != nil {
					log.Print("Could not apply danmaku preferences")
				}
			}
		}
	default:
	}
}
