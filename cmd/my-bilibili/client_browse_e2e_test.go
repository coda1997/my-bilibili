//go:build e2e

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/history"
	"my-bilibili/internal/playback"
)

func TestBrowseFixtureColdCoverDemandAndAllNativeInputs(t *testing.T) {
	core, backend, opener := syntheticCore(t, "browse", "")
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

func TestBrowseFixtureRejectsDiskHistoryAndOwnsMemoryStore(t *testing.T) {
	sentinelDir := t.TempDir()
	sentinel := filepath.Join(sentinelDir, "history.json")
	const contents = "synthetic history sentinel"
	if err := os.WriteFile(sentinel, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(sentinelDir, alias); err != nil {
		t.Fatal(err)
	}
	for _, directory := range []string{sentinelDir, alias} {
		t.Setenv("MY_BILIBILI_E2E_HISTORY_DIR", directory)
		if _, err := composeClient("../../internal/fixture/assets", clientOptions{scenario: "browse"}); err != catalog.Invalid {
			t.Fatal("browse accepted a disk path", err)
		}
		files, err := os.ReadDir(sentinelDir)
		data, readErr := os.ReadFile(sentinel)
		if err != nil || readErr != nil || len(files) != 1 || string(data) != contents {
			t.Fatal("rejected startup modified synthetic local history")
		}
	}
	t.Setenv("MY_BILIBILI_E2E_HISTORY_DIR", "")
	backend, err := composeClient("../../internal/fixture/assets", clientOptions{scenario: "browse"})
	if err != nil {
		t.Fatal(err)
	}
	defer backend.cleanup()
	store := backend.config.historyStore
	if _, err := store.Load(); err != history.Closed {
		t.Fatal("Load was allowed before Acquire")
	}
	if err := store.Acquire(); err != nil {
		t.Fatal(err)
	}
	if err := store.Acquire(); err != history.InUse {
		t.Fatal("memory store accepted a concurrent owner")
	}
	rows := []history.Record{{Title: contents}}
	if err := store.Save(rows); err != nil {
		t.Fatal(err)
	}
	rows[0].Title = "mutation"
	loaded, err := store.Load()
	if err != nil || len(loaded) != 1 || loaded[0].Title != contents {
		t.Fatal("memory store aliases the caller's data")
	}
	if err := store.Close(); err != nil || store.Save(nil) != history.Closed {
		t.Fatal("close did not release and gate the store")
	}
}
