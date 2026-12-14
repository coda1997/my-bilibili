package main

import (
	"time"

	"my-bilibili/cmd/my-bilibili/internal/liveverify"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
)

func (a *clientApplication) verificationActions() liveverify.Actions {
	// A plan spans navigation. Resolve the session on each UI action so a
	// replacement or a pending pane switch cannot target the previous video.
	withPlayer := func(action func(app.Player) error) error {
		a.suspension = nil
		g := a.core.group
		if a.core.closing || g == nil || g.video == nil || g.video.retiring {
			return catalog.Closed
		}
		return action(g.video.session)
	}
	return liveverify.Actions{
		Snapshot: a.verificationSnapshot,
		Search:   a.search,
		Open:     a.core.Open,
		SelectPart: func(id catalog.PartID) error {
			return withPlayer(func(player app.Player) error { return player.SelectPart(id) })
		},
		SelectQuality: func(id app.QualityID) error {
			return withPlayer(func(player app.Player) error { return player.SelectQuality(id) })
		},
		Play:  func() error { return withPlayer(app.Player.Play) },
		Pause: func() error { return withPlayer(app.Player.Pause) },
		Seek: func(at time.Duration) error {
			return withPlayer(func(player app.Player) error { return player.Seek(at) })
		},
		RequestClose: func() { a.requestClose(false) },
	}
}
