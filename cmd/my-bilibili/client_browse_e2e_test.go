//go:build e2e

package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

func TestBrowseFixtureSuspendsPlayerOnCloudHistory(t *testing.T) {
	c, backend, _ := syntheticCore(t, "browse")
	c.config.pauseSettled = func(engine playback.Engine) bool { return engine.Snapshot().State == playback.Paused }
	a := &clientApplication{core: c, backend: backend}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 800, 600)
	defer ui.Close()
	if err := c.OpenEntry(catalog.Entry{Kind: catalog.BVEntry, ID: "BV0000000001", Page: 2}); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		a.syncViews()
		ui.Frame()
		return a.mounted != nil && a.mounted.session.State().Playback.State == playback.Playing
	})
	v := a.mounted
	if err := ui.Click("历史"); err != nil {
		t.Fatal(err)
	}
	waitCore(t, c, func() bool {
		a.syncViews()
		a.advanceSuspension(time.Now())
		ui.Frame()
		_, found := ui.AccessNamed("B 站历史列表")
		return found && v.session.State().Playback.State == playback.Paused
	})
	if err := ui.Click("返回播放器"); err != nil {
		t.Fatal(err)
	}
	ui.Frame()
	if !a.shell.PlayerVisible() || a.mounted != v || v.session.State().PlaybackPart != "102" {
		t.Fatal("return lost the suspended second part")
	}
}

func TestBrowseFixtureColdCoverDemandAndAllNativeInputs(t *testing.T) {
	core, backend, opener := syntheticCore(t, "browse")
	a := &clientApplication{core: core, backend: backend}
	a.wireShell()
	a.syncViews()
	ui := gui.NewTester(a.testView, 800, 600)
	ui.Frame()
	ids := slices.Clone(core.coverDemand)
	if len(ids) == 0 || len(ids) >= browseCards || !slices.Contains(ids, "browse:1") {
		t.Fatal("cold landing did not demand a bounded viewport", ids)
	}
	waitCore(t, core, func() bool { return core.group.covers.State().Cached >= len(ids) && !core.group.covers.Busy() })
	if core.config.metrics.search.snapshot().calls != 0 || core.config.metrics.cover.snapshot().calls != 1 {
		t.Fatal("only the signed-in avatar should use the image transport on cold feed demand")
	}
	for index, card := range core.config.feed {
		number := index + 1
		if card.ID != catalog.VideoID(fmt.Sprintf("BV%010d", number)) {
			t.Fatalf("card %d has unexpected identity %+v", number, card)
		}
		entry := catalog.Entry{Kind: catalog.BVEntry, ID: string(card.ID)}
		if err := core.OpenEntry(entry); err != nil {
			t.Fatal(err)
		}
		owner := core.pending
		wantParts := 2
		if number == browseCards {
			wantParts = 1
		}
		for part := 1; part <= wantParts; part++ {
			cid := catalog.PartID(fmt.Sprint(100*number + part))
			if part > 1 {
				if err := owner.session.SelectPart(cid); err != nil {
					t.Fatal(err)
				}
			}
			waitCore(t, core, func() bool {
				state := owner.session.State()
				return state.DetailPhase == app.DetailReady && state.PlaybackPart == cid && state.DesiredPlaying && state.Playback.State == playback.Playing
			})
			state := owner.session.State()
			if state.Video.ID != card.ID || len(state.Video.Parts) != wantParts {
				t.Fatalf("wrong video or part count: %+v", state.Video)
			}
			input := opener.inputs[len(opener.inputs)-1]
			if filepath.Base(input.FilePath) != fmt.Sprintf("part-%d.mp4", part) {
				t.Fatalf("part %s did not resolve to the matching pinned asset", cid)
			}
		}
		if number == browseCards && owner.session.SelectPart("1802") == nil {
			t.Fatal("card 18 exposed a second part")
		}
	}
}
