package main

import (
	"log"

	"my-bilibili/internal/app"
)

// One worker per client, not per account. The UI owns current and replaces
// queued snapshots during a drag; closing drains the final snapshot.
type clientPreferences struct {
	current app.Preferences
	loaded  chan app.Preferences
	updates chan app.Preferences
	done    chan struct{}
}

func (p *clientPreferences) start(store app.PreferenceStore) {
	if store == nil {
		return
	}
	p.loaded = make(chan app.Preferences, 1)
	p.updates = make(chan app.Preferences, 1)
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
			if err := store.Save(update); err != nil {
				log.Print("Could not save playback preferences")
			}
		}
	}(p.loaded)
}

func (p *clientPreferences) capture(v *clientVideo) {
	if v == nil || v.retiring {
		return
	}
	next := app.Preferences{Playback: v.session.Settings(), Danmaku: v.overlay.Settings()}
	if next == p.current {
		return
	}
	p.current = next
	// A later device read must not overwrite an explicit user change.
	p.loaded = nil
	if p.updates != nil {
		select {
		case <-p.updates:
		default:
		}
		p.updates <- next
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
		p.loaded = nil
		p.current = settings
		if v != nil {
			if err := v.session.RestoreSettings(settings.Playback); err != nil {
				log.Print("Could not apply playback preferences")
			}
			if err := v.overlay.Configure(settings.Danmaku); err != nil {
				log.Print("Could not apply danmaku preferences")
			}
		}
	default:
	}
}
