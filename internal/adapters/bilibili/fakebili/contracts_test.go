package fakebili_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	accountapi "my-bilibili/internal/adapters/bilibili/account"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	mediaapi "my-bilibili/internal/adapters/bilibili/playback"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
)

// Let fakebili enforce request shape, session isolation and signing. Only
// substitute the successful response body, never bootstrap or binary replies.
func contractTransport(t *testing.T) http.RoundTripper {
	t.Helper()
	files := map[string]string{
		fakebili.Nav: "nav", fakebili.Recommendations: "recommendations",
		fakebili.Search: "search", fakebili.Detail: "detail", fakebili.PlayURL: "play_url",
		fakebili.Related: "related", fakebili.Comments: "comments", fakebili.Following: "following",
		fakebili.CommentReplies: "comment_replies", fakebili.Relation: "relation",
		fakebili.CloudHistory: "cloud_history", fakebili.WatchLater: "watch_later",
		fakebili.FavoriteFolders: "favorite_folders", fakebili.FavoriteVideos: "favorite_videos",
	}
	const dir = "testdata/contracts"
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(files) {
		t.Fatalf("contract inventory: %d files, %v", len(entries), err)
	}
	bodies := make(map[string][]byte)
	for path, name := range files {
		body, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		bodies[path] = body
	}
	s := server(t)
	return rewrite(func(req *http.Request) (*http.Response, error) {
		resp, err := s.RoundTrip(req)
		body, replay := bodies[req.URL.Path]
		if err != nil || !replay {
			return resp, err
		}
		var envelope struct{ Code *int }
		err = json.NewDecoder(resp.Body).Decode(&envelope)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || err != nil || envelope.Code == nil || *envelope.Code != 0 {
			return nil, errors.New("fakebili rejected contract request")
		}
		resp.Body = io.NopCloser(bytes.NewReader(body))
		resp.ContentLength = int64(len(body))
		resp.Header.Del("Content-Length")
		return resp, nil
	})
}

func TestRecordedContracts(t *testing.T) {
	ctx := t.Context()
	rt := contractTransport(t)
	scope, api, material := bindSession(t, rt, true)
	gateway := accountapi.New(rt)
	defer gateway.Close()
	profile, err := gateway.VerifyProfile(ctx, material)
	if err != nil || profile.Name != "REDACTED" || profile.MID != 9000000000000100 {
		t.Fatalf("nav: %v", err)
	}
	const id = "BV0000000001"
	items, err := api.Recommendations(ctx, 1)
	if err != nil || len(items) != 1 || items[0].ID != id {
		t.Fatalf("recommendations: %d items, %v", len(items), err)
	}
	search, err := api.Search(ctx, "offline", 1)
	if err != nil || len(search.Videos) != 1 || search.Videos[0].Duration != time.Minute {
		t.Fatalf("search: %d items, %v", len(search.Videos), err)
	}
	source, err := mediaapi.NewSource(scope, api, catalog.Entry{Kind: catalog.BVEntry, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	video, err := source.Detail(ctx)
	if err != nil || len(video.Parts) != 1 || video.Parts[0].ID != "101" {
		t.Fatalf("detail: %d parts, %v", len(video.Parts), err)
	}
	if video.Stats.Likes.Value != 7 || video.Stats.Coins.Value != 2 || video.Stats.Favorites.Value != 1 {
		t.Error("detail engagement counts missing")
	}
	relation, err := api.Relation(ctx, video.ArchiveID)
	if err != nil || relation != (catalog.Relation{Liked: true, Coins: 2}) {
		t.Fatalf("archive relation: %v", err)
	}
	resolved, err := source.Resolve(ctx, app.ResolveRequest{Part: video.Parts[0].ID})
	if err != nil || resolved.Input.URL != "https://example.invalid/video" || resolved.Input.AudioURL != "https://example.invalid/audio" {
		t.Fatalf("DASH streams: %v", err)
	}
	related, err := api.Related(ctx, video.ID)
	if err != nil || len(related) != 1 || related[0].ID != "BV0000000002" {
		t.Fatalf("related: %d items, %v", len(related), err)
	}
	comments, err := api.Comments(ctx, video.ArchiveID)
	if err != nil || len(comments) != 1 || comments[0].Message != "REDACTED" || comments[0].ID != 0 {
		t.Fatalf("comments: %d items, %v", len(comments), err)
	}
	for _, sort := range []catalog.CommentSort{catalog.Hot, catalog.Latest} {
		page, err := api.CommentPage(ctx, video.ArchiveID, 1, sort)
		if err != nil || page.Page != 1 || page.Sort != sort || page.TotalCount != 1 || page.HasMore || len(page.Comments) != 1 {
			t.Fatalf("comment page (sort %d): %v", sort, err)
		}
		root := page.Comments[0]
		if root.ID != 1 || root.AuthorID != 1 || root.Published != 1700000000 || root.Likes != 7 || !root.Liked ||
			root.ReplyCount != 1 || len(root.Replies) != 1 || root.Replies[0].ID != 2 {
			t.Fatal("comment metadata or inline preview missing")
		}
	}
	thread, err := api.CommentReplies(ctx, video.ArchiveID, 1, 1)
	if err != nil || thread.Page != 1 || thread.TotalCount != 1 || thread.HasMore || len(thread.Comments) != 1 {
		t.Fatalf("comment replies: %v", err)
	}
	if child := thread.Comments[0]; child.ID != 2 || child.RootID != 1 || child.ParentID != 1 || child.Liked || child.Message != "REDACTED" {
		t.Fatal("reply identity or content missing")
	}
	for _, section := range []catalog.LibrarySection{catalog.Following, catalog.CloudHistory, catalog.WatchLater, catalog.Favorites} {
		page, err := api.Library(ctx, catalog.LibraryRequest{Section: section})
		if err != nil || len(page.Videos) != 1 || page.Videos[0].ID != id {
			t.Fatalf("library %v: %d items, %v", section, len(page.Videos), err)
		}
		switch section {
		case catalog.Following:
			if page.Next.Offset != "202" || page.Videos[0].Published != 1700000000 {
				t.Error("following cursor or quoted publication timestamp missing")
			}
		case catalog.CloudHistory:
			if page.Videos[0].Position != 11*time.Second || page.Next.ViewAt != fakebili.CloudViewedAt {
				t.Error("history progress or cursor missing")
			}
		case catalog.Favorites:
			if len(page.Folders) != 1 || page.Folder != 10001 {
				t.Error("favorite folder selection missing")
			}
		}
	}
}
