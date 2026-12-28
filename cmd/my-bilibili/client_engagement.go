package main

import (
	"fmt"
	"slices"

	"my-bilibili/internal/catalog"
	playerview "my-bilibili/internal/desktop/pages/player"
)

// One slot per account serializes changes that can touch the same relation.
// The visit cancels the request; the scope joins it even after Back.
type engagementOperation struct {
	visit               *clientVideo
	video               catalog.VideoID
	change              catalog.EngagementChange
	done                chan struct{}
	result              playerview.EngagementState
	minCoins            int
	keepFavorite        bool // UI thread: a newer folder result wins over this read.
	favoriteInvalidated bool
}

func (a *clientApplication) syncEngagement(g *clientScope, v *clientVideo, video catalog.Video) {
	if v.player.Engage != nil || g.engaging != nil || v.retiring || video.ArchiveID <= 0 {
		return
	}
	v.player.Engage = func(change catalog.EngagementChange) error {
		return a.startEngagement(g, v, video, change)
	}
	if !a.libraryEligible(g) {
		v.player.Engagement = playerview.EngagementState{Guest: true}
		return
	}
	if err := v.player.Engage(catalog.EngagementChange{}); err != nil {
		v.player.Engagement.Error = catalog.FailureCode(err)
	}
}

func (a *clientApplication) startEngagement(g *clientScope, v *clientVideo, video catalog.Video, change catalog.EngagementChange) error {
	if a.mounted != v || g.video != v || v.retiring || !a.shell.PlayerVisible() || !a.core.accepts(v.navigation) {
		return catalog.Canceled
	}
	if !a.libraryEligible(g) || g.scope.ExpireIfNeeded() {
		return catalog.LoginRequired
	}
	if g.engaging != nil || change.Action == catalog.Triple && (g.saving != nil || g.library.writing()) {
		return catalog.Unavailable
	}
	state := &v.player.Engagement
	before := state.Relation
	if change != (catalog.EngagementChange{}) {
		if !state.Verified || change.Validate() != nil || change.Action == catalog.Like && before.Liked || change.Action == catalog.Unlike && !before.Liked {
			return catalog.Invalid
		}
		if change.Action == catalog.Coin && before.Coins+change.Coins > 2 {
			return catalog.CoinLimit
		}
		if change.Action == catalog.Triple && before.Tripled() {
			return catalog.AlreadyTripled
		}
	}
	op := &engagementOperation{visit: v, video: video.ID, change: change, done: make(chan struct{})}
	g.engaging = op
	state.Busy, state.Message, state.Error = true, "", catalog.None
	if change.Action == catalog.Triple {
		a.shell.SetSaveBusy(true)
		g.savedTarget, g.saved = nil, nil
	}
	a.wake()
	go func() {
		defer close(op.done)
		var receipt catalog.TripleReceipt
		var writeErr error
		if change.Action != 0 {
			receipt, writeErr = g.catalog.Engage(v.ctx, video.ArchiveID, change)
		}
		code := catalog.None
		if writeErr != nil {
			code = catalog.FailureCode(writeErr)
		}
		op.minCoins = expectedCoins(change, before, receipt, code)
		// Even a failed POST can have reached the server. Only repeat the read.
		actual, err := g.catalog.Relation(v.ctx, video.ArchiveID)
		if err != nil {
			op.result.Error = catalog.FailureCode(err)
			if change.Action != 0 {
				op.result.Message = "更改未确认，请先核对。"
			}
			return
		}
		op.result = playerview.EngagementState{Verified: true, Relation: actual}
		op.result.Message = engagementFeedback(change, before, actual, receipt)
		if code == catalog.Network || code == catalog.Timeout || code == catalog.InvalidResponse || code == catalog.ServiceUnavailable {
			op.result.Message = "未收到有效回执，已核对当前状态。"
		} else if code != catalog.None {
			op.result.Error, op.result.Message = code, ""
		} else if change.Action == catalog.Like && !actual.Liked || change.Action == catalog.Unlike && actual.Liked {
			op.result.Verified = false
		}
	}()
	return nil
}

// Coins cannot be withdrawn. A lost receipt (including a gateway failure)
// isn't evidence that no coins were spent. A business refusal is different.
func expectedCoins(change catalog.EngagementChange, before catalog.Relation, receipt catalog.TripleReceipt, code catalog.Code) int {
	switch code {
	case catalog.None, catalog.Network, catalog.Timeout, catalog.Canceled, catalog.InvalidResponse, catalog.ServiceUnavailable:
	default:
		return 0
	}
	switch change.Action {
	case catalog.Coin:
		return before.Coins + change.Coins
	case catalog.Triple:
		if code != catalog.None {
			return min(2, before.Coins+1)
		}
		if receipt.Coined {
			return min(2, before.Coins+max(1, receipt.Coins))
		}
	}
	return 0
}

func engagementFeedback(change catalog.EngagementChange, before, actual catalog.Relation, receipt catalog.TripleReceipt) string {
	switch change.Action {
	case 0:
		return ""
	case catalog.Like:
		if actual.Liked {
			return "已点赞"
		}
	case catalog.Unlike:
		if !actual.Liked {
			return "已取消点赞"
		}
	case catalog.Coin:
		if actual.Coins == before.Coins+change.Coins {
			return fmt.Sprintf("已投 %d 枚硬币", change.Coins)
		}
	case catalog.Triple:
		if actual.Tripled() && (before.Coins > 0 || receipt.Coined && receipt.Coins > 0) &&
			actual.Coins >= before.Coins+receipt.Coins {
			return "已三连"
		}
		return "三连未全部完成，请核对当前状态。"
	}
	return "暂未确认更改，请稍后核对。"
}

func (a *clientApplication) finishEngagement(g *clientScope) {
	op := g.engaging
	if op == nil || !channelDone(op.done) {
		return
	}
	g.engaging = nil
	// Keep the floor through repeated stale reads and Back/reopen, but only
	// within this account. A recheck must never repeat an irreversible POST.
	if op.minCoins > g.coinFloor[op.video] {
		if g.coinFloor == nil {
			g.coinFloor = make(map[catalog.VideoID]int)
		}
		g.coinFloor[op.video] = op.minCoins
	}
	if op.result.Verified && op.result.Relation.Coins < g.coinFloor[op.video] {
		op.result.Verified, op.result.Error = false, catalog.None
		op.result.Message = "投币结果待确认，请稍后重新核对。"
	}
	if op.change.Action == catalog.Triple {
		a.shell.SetSaveBusy(false)
		g.library.invalidateSaved(catalog.Favorites, 0)
	}
	v := op.visit
	if v.retiring || g.video != v || a.mounted != v || !a.core.accepts(v.navigation) || !a.libraryEligible(g) {
		return
	}
	// A relation read overlapping a folder edit cannot confirm that edit.
	// Only a new read started after the failed edit can restore verification.
	if op.favoriteInvalidated {
		v.player.Engagement.Busy = false
		return
	}
	save := g.saving
	if op.keepFavorite || save != nil && save.result.Changing && save.target.Section == catalog.Favorites && save.target.Video == op.video {
		op.result.Relation.Favorite = v.player.Engagement.Relation.Favorite
	} else if op.result.Verified {
		a.shell.MarkSaved(v.navigation.ScopeRevision, catalog.Favorites, op.video, op.result.Relation.Favorite)
	}
	v.player.Engagement = op.result
}

func (g *clientScope) syncFavorite(op *saveOperation) {
	v := g.video
	if v == nil || v.retiring || v.player.Engage == nil || v.session.State().Video.ID != op.target.Video {
		return
	}
	state := &v.player.Engagement
	if op.result.Error != catalog.None {
		if op.result.Changing {
			if pending := g.engaging; pending != nil && pending.visit == v {
				pending.favoriteInvalidated = true
			}
			state.Verified, state.Error, state.Message = false, catalog.None, "收藏更改待确认，请重新核对。"
		}
		return
	}
	if pending := g.engaging; pending != nil && pending.visit == v {
		pending.keepFavorite = true
	}
	saved := slices.ContainsFunc(op.result.Item.Destinations, func(d catalog.Destination) bool { return d.Saved })
	if state.Relation.Favorite != saved && state.Verified {
		state.Message = ""
	}
	state.Relation.Favorite = saved
}
