package fakebili_test

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"testing"

	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
)

func TestManageCloudHistory(t *testing.T) {
	s := server(t)
	_, api := bind(t, s, true)
	_, other := bind(t, s, true)
	ctx := t.Context()
	read := func(q string) catalog.LibraryPage {
		t.Helper()
		p, err := api.Library(ctx, catalog.LibraryRequest{Section: catalog.CloudHistory, LibraryFilter: catalog.LibraryFilter{Keyword: q}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	page := read("offline")
	last, err := api.Library(ctx, page.Next)
	if err != nil || len(last.Videos) != 2 || last.Videos[1].ArchiveID != 22 {
		t.Fatal(last, err)
	}
	if err := api.ChangeLibrary(ctx, catalog.LibraryChange{Kind: catalog.DeleteVisit, Archives: []int64{22}}); err != nil || len(read("Offline 22").Videos) != 0 {
		t.Fatal("delete", err)
	}
	for _, kind := range []catalog.LibraryOperation{catalog.ClearHistory, catalog.PauseHistory, catalog.ResumeHistory} {
		if err := api.ChangeLibrary(ctx, catalog.LibraryChange{Kind: kind}); err != nil {
			t.Fatal(kind, err)
		}
		if kind == catalog.ClearHistory {
			continue
		}
		paused, err := api.HistoryPaused(ctx)
		if err != nil || paused != (kind == catalog.PauseHistory) {
			t.Fatal(paused, err)
		}
		if err := api.ReportHistory(ctx, 1, 101, 9); err != nil {
			t.Fatal(err)
		}
		if got := read(""); (len(got.Videos) == 0) != paused || len(got.Videos) > 1 {
			t.Fatal(got)
		}
		if value, err := other.HistoryPaused(ctx); err != nil || value {
			t.Fatal("other account paused", err)
		}
	}
	if p, err := other.Library(ctx, catalog.LibraryRequest{Section: catalog.CloudHistory}); err != nil || len(p.Videos) != 20 {
		t.Fatal("leaked deletion", err)
	}
}

func TestManageFavoriteFolders(t *testing.T) {
	s := server(t)
	scope, api := bind(t, s, true)
	_, other := bind(t, s, true)
	ctx := t.Context()
	change := func(c catalog.LibraryChange) {
		t.Helper()
		if err := api.ChangeLibrary(ctx, c); err != nil {
			t.Fatal(c, err)
		}
	}
	read := func(id int64, q string, order catalog.FavoriteOrder) catalog.LibraryPage {
		t.Helper()
		p, err := api.Library(ctx, catalog.LibraryRequest{Section: catalog.Favorites, Folder: id, ReloadFolders: true, LibraryFilter: catalog.LibraryFilter{Keyword: q, Order: order}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	change(catalog.LibraryChange{Kind: catalog.CreateFolder, Title: "中文 + &", Intro: "仅自己可见", Private: true})
	p := read(0, "", 0)
	src, dst := p.Folder, p.Folders[1].ID
	if p.SelectedFolder().Custom || !p.Folders[1].Private || !p.Folders[1].Custom || p.Folders[1].Intro != "仅自己可见" {
		t.Fatal(p.Folders)
	}
	if err := api.ChangeLibrary(ctx, catalog.LibraryChange{Kind: catalog.DeleteFolder, Folder: src}); err != catalog.Invalid {
		t.Fatal("default delete", err)
	}
	if err := other.ChangeLibrary(ctx, catalog.LibraryChange{Kind: catalog.DeleteFolder, Folder: dst}); err != catalog.Invalid {
		t.Fatal("cross-account delete", err)
	}
	change(catalog.LibraryChange{Kind: catalog.EditFolder, Folder: dst, Title: "周末 &#10;"})
	if f := read(dst, "", 0).SelectedFolder(); f.Title != "周末 &#10;" || f.Intro != "" || f.Private {
		t.Fatal(f)
	}
	if v := read(src, "Offline 2", catalog.NewlyPublished).Videos; len(v) != 4 || v[0].ArchiveID != 22 {
		t.Fatal(v)
	}
	v := read(src, "offline", catalog.MostPlayed)
	if !slices.IsSortedFunc(v.Videos, func(a, b catalog.LibraryVideo) int { return int(b.Views - a.Views) }) || v.Next.Order != catalog.MostPlayed || v.Next.Keyword != "offline" {
		t.Fatal(v.Next)
	}
	change(catalog.LibraryChange{Kind: catalog.CopyFavorites, Folder: src, Target: dst, Archives: []int64{2}})
	if len(read(src, "Offline 2", 0).Videos) != 4 || len(read(dst, "", 0).Videos) != 1 {
		t.Fatal("copy changed source or lost target")
	}
	change(catalog.LibraryChange{Kind: catalog.MoveFavorites, Folder: src, Target: dst, Archives: []int64{3, 4}})
	if len(read(src, "Offline 3", 0).Videos) != 0 || len(read(dst, "", 0).Videos) != 3 {
		t.Fatal("move")
	}
	change(catalog.LibraryChange{Kind: catalog.RemoveFavorites, Folder: dst, Archives: []int64{2, 3}})
	if got := read(dst, "", 0).Videos; len(got) != 1 || got[0].ArchiveID != 4 {
		t.Fatal(got)
	}
	count := func() int {
		t.Helper()
		b, err := scope.JSON(ctx, transport.FavoriteVideos, url.Values{"media_id": {strconv.FormatInt(src, 10)}, "pn": {"1"}})
		var result struct {
			Data struct {
				Info struct {
					Count int `json:"media_count"`
				}
			}
		}
		if err != nil || json.Unmarshal(b, &result) != nil {
			t.Fatal(err)
		}
		return result.Data.Info.Count
	}
	before := count()
	change(catalog.LibraryChange{Kind: catalog.CleanFavorites, Folder: src})
	if count() != before-1 || len(read(src, "", 0).Videos) != 19 {
		t.Fatal("invalid-only cleanup")
	}
	change(catalog.LibraryChange{Kind: catalog.DeleteFolder, Folder: dst})
	if got := read(dst, "", 0); got.Folder != src || len(got.Folders) != 1 {
		t.Fatal(got.Folders)
	}
}

func TestWatchLaterCleanupAndExpiry(t *testing.T) {
	s := server(t)
	scope, api := bind(t, s, true)
	ctx := t.Context()
	for _, id := range []int64{1, 2} {
		if err := scope.SetSaved(ctx, catalog.WatchLater, id, 0, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := api.ReportHistory(ctx, 1, 101, 60); err != nil {
		t.Fatal(err)
	}
	req := catalog.LibraryRequest{Section: catalog.WatchLater}
	if p, err := api.Library(ctx, req); err != nil || len(p.Videos) != 2 {
		t.Fatal(p, err)
	}
	if err := api.ChangeLibrary(ctx, catalog.LibraryChange{Kind: catalog.RemoveWatched}); err != nil {
		t.Fatal(err)
	}
	if item, err := api.Saved(ctx, "BV0000000001", catalog.WatchLater); err != nil || item.Destinations[0].Saved {
		t.Fatal("stale index", err)
	}
	if p, err := api.Library(ctx, req); err != nil || len(p.Videos) != 1 || p.Videos[0].ID != "BV0000000002" {
		t.Fatal(p, err)
	}
	clear := catalog.LibraryChange{Kind: catalog.ClearWatchLater}
	if err := api.ChangeLibrary(ctx, clear); err != nil {
		t.Fatal(err)
	}
	if p, err := api.Library(ctx, req); err != nil || len(p.Videos) != 0 {
		t.Fatal(p, err)
	}
	s.SetFault(fakebili.WatchClear, fakebili.Fault{Code: -101})
	if err := api.ChangeLibrary(ctx, clear); err != catalog.SessionExpired || !scope.State().Closed {
		t.Fatal(err)
	}
}
