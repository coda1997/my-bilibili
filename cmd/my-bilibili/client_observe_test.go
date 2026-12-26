package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

func TestVerificationWaitsForBoundAccountScope(t *testing.T) {
	h := newCoreHarness(t, true)
	startCore(t, h)
	a := shellForCore(h)
	if a.verificationSnapshot().ScopeRevision == 0 {
		t.Fatal("restored account did not expose its bound scope")
	}
	h.core.retireScope()
	if a.verificationSnapshot().ScopeRevision != 0 {
		t.Fatal("verification would start a search on a retiring scope")
	}
}

func TestClientVerificationActionsUseTheCurrentVideo(t *testing.T) {
	h := newCoreHarness(t, false)
	startCore(t, h)
	client := shellForCore(h)
	actions := client.verificationActions()
	if err := actions.Play(); err != catalog.Closed {
		t.Fatal("Play without a video", err)
	}
	openCore(t, h, "BV0000000001")
	client.syncViews()
	video := h.core.group.video
	h.core.config.pauseSettled = func(playback.Engine) bool { return false }
	client.suspend(video.navigation, desktop.HistoryPane, time.Now())
	if client.suspension == nil {
		t.Fatal("expected an outstanding pause request")
	}
	if err := actions.Play(); err != nil || client.suspension != nil || !video.session.State().DesiredPlaying {
		t.Fatal("Play did not replace the pending pause", err)
	}
	if err := actions.Seek(3 * time.Second); err != nil || h.opener.engines[0].state.Position != 3*time.Second {
		t.Fatal("seek missed the active video", err)
	}
	if err := actions.Pause(); err != nil || video.session.State().DesiredPlaying {
		t.Fatal("Pause did not reach the active video", err)
	}
	client.leave(video.navigation)
	if err := actions.SelectPart("102"); err != catalog.Closed {
		t.Fatal("retiring video accepted part selection", err)
	}
	openCore(t, h, "BV0000000002")
	if err := actions.SelectQuality("32"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool { return actions.Snapshot().Player.PlaybackQuality == "32" })
	if err := actions.SelectPart("102"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, h.core, func() bool { return actions.Snapshot().Player.PlaybackPart == "102" })
	h.core.RequestClose()
	if err := actions.Pause(); err != catalog.Closed {
		t.Fatal("closing client accepted a playback command", err)
	}
}

func TestClientObservationHasOnlySafeValuesAndActualClosedOwnership(t *testing.T) {
	h := newCoreHarness(t, true)
	a := &clientApplication{core: h.core}
	startCore(t, h)
	openCore(t, h, "PRIVATE_ORIGINAL_TITLE")
	data, err := json.Marshal(a.clientObservation())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "PRIVATE_ORIGINAL_TITLE") || strings.Contains(string(data), "SYNTHETIC_CLIENT_ONLY") {
		t.Fatal("private product value in observation")
	}
	o, err := previewbundle.ParseClientObservation(data)
	if err != nil || o.SourceCalls < 2 || o.PlaybackPart != 1 || o.PicturePresented || o.PendingOwners != 0 {
		t.Fatal("active observation invalid or fake engine claimed picture", err)
	}
	h.core.RequestClose()
	if a.clientObservation().Closed {
		t.Fatal("close request became completed window")
	}
	waitCore(t, h.core, func() bool { return h.core.closed })
	a.closed = true
	data, err = json.Marshal(a.clientObservation())
	if err != nil {
		t.Fatal(err)
	}
	o, err = previewbundle.ParseClientObservation(data)
	if err != nil || !o.Closed || o.PendingOwners != 0 || o.Playback.State != playback.Closed {
		t.Fatal("completed ownership not represented truthfully", err)
	}
}

func TestClientCloseWithoutVideoStillHasTerminalObservation(t *testing.T) {
	h := newCoreHarness(t, true)
	a := &clientApplication{core: h.core}
	startCore(t, h)
	h.core.RequestClose()
	waitCore(t, h.core, func() bool { return h.core.closed })
	a.closed = true
	data, _ := json.Marshal(a.clientObservation())
	if _, err := previewbundle.ParseClientObservation(data); err != nil {
		t.Fatal(err)
	}
}
