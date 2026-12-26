package app

import (
	"testing"
	"time"

	"my-bilibili/internal/playback"
)

func TestCompletionOnlyAdvancesAnUninterruptedPart(t *testing.T) {
	for _, action := range []string{"disabled", "only-related", "paused", "manual-part", "failed", "resume"} {
		t.Run(action, func(t *testing.T) {
			h := optionsHarness(t, Options{Autoplay: true})
			if action == "resume" {
				h.s.options.StartAt = 5 * time.Second
			}
			h.start(t)
			h.tick(playback.Ready)
			if action != "disabled" {
				requireError(t, h.s.SetModes(PlaybackModes{Loop: action != "only-related", NextPart: action != "only-related", NextVideo: true}), nil)
			}
			if action == "paused" {
				requireError(t, h.s.Pause(), nil)
			}
			if action == "manual-part" {
				requireError(t, h.s.SelectPart("p2"), nil)
			}
			if action == "failed" {
				h.tick(playback.Failed)
			} else {
				h.tick(playback.Ended)
			}
			requireError(t, h.s.AdvancePart(), nil)
			h.settle(t)
			if action == "manual-part" {
				if h.s.State().PlaybackPart != "p2" || len(h.opener.engines) != 2 {
					t.Fatal("automatic action overrode an explicit part change")
				}
			} else if h.s.State().AwaitingNextVideo || len(h.opener.engines) != 1 {
				t.Fatal("unexpected continuation", h.s.State())
			}
		})
	}
}

func TestLoopReusesCurrentInputUntilExpiry(t *testing.T) {
	h, source := qualityHarness(t, true)
	requireError(t, h.s.SetModes(PlaybackModes{Loop: true, NextPart: true, NextVideo: true}), nil)
	requireError(t, h.s.Play(), nil)
	h.tick(playback.Playing)
	h.s.expiresAt = h.now.Add(time.Minute)
	h.engine().snapshot.Position = 30 * time.Second
	h.tick(playback.Ended)
	requireError(t, h.s.AdvancePart(), nil)
	h.tick(playback.Ready)
	source.noCall(t)
	if state := h.s.State(); state.PlaybackPart != "p1" || state.Playback.Position != 0 || state.WatchSequence != 2 || countKind(h.engine(), playback.Play) != 1 {
		t.Fatal("loop did not start a new visit at zero", state)
	}
	h.now = h.now.Add(time.Minute)
	h.tick(playback.Ended)
	requireError(t, h.s.AdvancePart(), nil)
	call := source.next(t, "p1")
	if call.quality != "low" || len(h.opener.engines) != 2 {
		t.Fatal("expired loop reused old media or changed quality")
	}
	requireError(t, h.s.Pause(), nil)
	completeQuality(t, h, call, "low", true)
	h.tick(playback.Ready)
	if countKind(h.engine(), playback.Play) != 0 {
		t.Fatal("refresh ignored pause")
	}
}
