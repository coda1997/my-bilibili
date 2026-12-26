package main

import (
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	playerview "my-bilibili/internal/desktop/pages/player"
	"my-bilibili/internal/playback"
)

func TestAutoNextPartCompletesHistoryAndStartsNextPart(t *testing.T) {
	h := newCoreHarness(t, false)
	startCore(t, h)
	if err := h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: "BV0000000001"}); err != nil {
		t.Fatal(err)
	}
	v := h.core.pending
	waitCore(t, h.core, func() bool { return v.session.State().Playback.State == playback.Playing })
	if err := v.session.SetModes(app.PlaybackModes{NextPart: true, NextVideo: true}); err != nil {
		t.Fatal(err)
	}
	h.opener.engines[0].state.State = playback.Ended
	waitCore(t, h.core, func() bool {
		s := v.session.State()
		return s.PlaybackPart == "102" && s.Playback.State == playback.Playing
	})
	if !h.opener.engines[0].closed || len(h.opener.engines) != 2 || v.session.State().WatchSequence != 2 {
		t.Fatal("incorrect part or engine lifetime")
	}
	for _, record := range h.core.history.State().Records {
		if record.Ref.Part == "101" && record.Completed {
			return
		}
	}
	t.Fatal("advance dropped the previous part's completion")
}

func TestRelatedContinuationIsBoundToVisibleEndedVisit(t *testing.T) {
	for _, action := range []string{"advance", "pause", "space", "popup-space", "popup-before-end", "seek", "disable", "back", "replace", "empty", "failed"} {
		t.Run(action, func(t *testing.T) {
			h := newCoreHarness(t, false)
			startCore(t, h)
			a := shellForCore(h)
			ui := gui.NewTester(a.testView, 800, 600)
			t.Cleanup(ui.Close)
			const first, next, other = "BV0000000001", "BV0000000002", "BV0000000003"
			if err := h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: first, Page: 2}); err != nil {
				t.Fatal(err)
			}
			v := h.core.pending
			done := make(chan struct{})
			v.related.done = done
			t.Cleanup(func() {
				if !channelDone(done) {
					close(done)
				}
			})
			waitCore(t, h.core, func() bool {
				a.syncViews()
				ui.Frame()
				return a.shell.PlayerVisible() && v.session.State().Playback.State == playback.Playing
			})
			if err := v.session.SetModes(app.PlaybackModes{NextPart: true, NextVideo: true}); err != nil {
				t.Fatal(err)
			}
			if action == "popup-before-end" {
				if err := ui.Click("弹幕设置"); err != nil {
					t.Fatal(err)
				}
			}
			h.opener.engines[0].state.State = playback.Ended
			waitCore(t, h.core, func() bool {
				a.syncViews()
				return v.session.State().Playback.State == playback.Ended
			})
			a.refresh()
			ui.Frame()
			if action == "popup-before-end" {
				if !v.nextVideoAt.IsZero() || ui.HasText("即将播放推荐视频 · 按空格取消") || v.session.State().AwaitingNextVideo {
					t.Fatal("countdown started while a popup owned Space")
				}
			} else if !ui.HasText("即将播放推荐视频 · 按空格取消") || !v.session.State().AwaitingNextVideo || v.nextVideoAt.IsZero() {
				t.Fatal("no cancellation prompt")
			}
			result := &playerview.WatchResult{Videos: []catalog.Summary{{ID: first}, {ID: next}}}
			var err error
			switch action {
			case "pause":
				err = v.session.Pause()
			case "space":
				ui.Key(0, gui.KeySpace)
			case "popup-space", "popup-before-end":
				if action == "popup-space" {
					if err := ui.Click("弹幕设置"); err != nil {
						t.Fatal(err)
					}
				}
				if err := ui.Focus("显示弹幕"); err != nil {
					t.Fatal(err)
				}
				visible := v.overlay.Settings().Visible
				ui.Key(0, gui.KeySpace)
				if visible == v.overlay.Settings().Visible || v.session.State().AwaitingNextVideo {
					t.Fatal("popup Space should toggle danmaku with autoplay canceled")
				}
				ui.Key(0, gui.KeyEscape)
			case "seek":
				err = v.session.Seek(4 * time.Second)
			case "disable":
				err = v.session.SetModes(app.PlaybackModes{})
			case "back":
				a.leave(v.navigation)
			case "replace":
				err = h.core.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: other})
			case "empty":
				result.Videos = nil
			case "failed":
				result.Error = catalog.Network
			}
			if err != nil {
				t.Fatal(err)
			}
			v.related.result = result
			close(done)
			a.syncViews()
			if action == "advance" && v.retiring {
				t.Fatal("skipped the grace period")
			}
			v.nextVideoAt = time.Now().Add(-time.Second)
			a.syncViews()
			h.core.Tick()
			a.syncViews()
			switch action {
			case "advance":
				request := h.core.lastRequest
				if !v.retiring || request.entry.ID != next || request.previous == nil || request.previous.entry.ID != first {
					t.Fatal("did not follow first different recommendation with Back history")
				}
				waitCore(t, h.core, func() bool {
					active := h.core.group.video
					return active != nil && active.session.State().Video.ID == next && active.session.State().Playback.State == playback.Playing
				})
			case "back":
				if h.core.lastRequest != nil {
					t.Fatal("late related result reopened a closed visit")
				}
			case "replace":
				if h.core.lastRequest.entry.ID != other {
					t.Fatal("late related result replaced explicit navigation")
				}
			default:
				if !h.core.accepts(v.navigation) || v.session.State().AwaitingNextVideo {
					t.Fatal("canceled continuation survived", v.session.State())
				}
				if action == "seek" {
					waitCore(t, h.core, func() bool {
						s := v.session.State()
						return s.Playback.State == playback.Playing && s.Playback.Position == 4*time.Second
					})
				}
			}
		})
	}
}
