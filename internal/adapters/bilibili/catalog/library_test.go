package catalog

import (
	"context"
	"net/http"
	"testing"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

func TestFollowingPublicationTime(t *testing.T) {
	for input, want := range map[string]int64{
		`1700000000`: 1700000000, `"1700000000"`: 1700000000,
		`null`: 0, `"invalid"`: 0, `"1.5"`: 0, `-1`: 0, `"1700000000000"`: 0,
	} {
		if got := followingPublished([]byte(input)); got != want {
			t.Errorf("pub_ts %s: got %d, want %d", input, got, want)
		}
	}
}

func TestRefreshLibraryFoldersAfterRenameOrRemoval(t *testing.T) {
	folders := []any{map[string]any{"id": 1, "title": "默认收藏夹"}, map[string]any{"id": 2, "title": "新名称"}}
	svc := transport.New(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/x/web-interface/nav":
			return response(envelope(map[string]any{"mid": 77, "isLogin": true})), nil
		case "/x/v3/fav/folder/created/list-all":
			return response(envelope(map[string]any{"list": folders})), nil
		case "/x/v3/fav/resource/list":
			if len(folders) == 0 {
				t.Error("tried to read a deleted folder")
			}
			if len(folders) == 1 && req.URL.Query().Get("pn") != "1" {
				t.Error("carried a deleted folder's page number to its replacement")
			}
			return response(envelope(map[string]any{"medias": []any{}, "has_more": false})), nil
		}
		return nil, domain.Invalid
	}))
	t.Cleanup(func() { svc.Close(); <-svc.Done() })
	material := account.NewMaterial([]byte(`{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"SYNTHETIC_SESSION","expires":0}]}`))
	if err := svc.Activate(5, material); err != nil {
		t.Fatal(err)
	}
	scope, err := svc.Bind()
	if err != nil {
		t.Fatal(err)
	}
	c := New(scope, nil)
	t.Cleanup(c.Close)
	for _, id := range []int64{2, 1, 0} {
		folders = folders[:id]
		page, err := c.Library(context.Background(), domain.LibraryRequest{Section: domain.Favorites, Folder: 2, Page: 3, ReloadFolders: true})
		if err != nil || page.Folder != id || len(page.Folders) != int(id) || id == 2 && page.Folders[1].Title != "新名称" {
			t.Fatal(page, err)
		}
	}
}

func TestDeleteRechecksDefaultAndUnknownFolderMetadata(t *testing.T) {
	var folder string
	svc := transport.New(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatal("attempted to delete protected folder")
		}
		if req.URL.Path == "/x/web-interface/nav" {
			return response(envelope(map[string]any{"mid": 77, "isLogin": true})), nil
		}
		return response([]byte(`{"code":0,"data":{"list":[{"id":1,"attr":0,"title":"First"},` + folder + `]}}`)), nil
	}))
	t.Cleanup(func() { svc.Close(); <-svc.Done() })
	material := account.NewMaterial([]byte(`{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"SYNTHETIC_SESSION","expires":0},{"name":"bili_jct","value":"SYNTHETIC_FORM","expires":0}]}`))
	if err := svc.Activate(1, material); err != nil {
		t.Fatal(err)
	}
	scope, err := svc.Bind()
	if err != nil {
		t.Fatal(err)
	}
	c := New(scope, nil)
	t.Cleanup(c.Close)
	for _, row := range []string{
		`{"id":2,"attr":2,"title":"Default"}`,
		`{"id":2,"attr":0,"title":"默认收藏夹"}`,
		`{"id":2,"attr":0,"is_default":true,"title":"System"}`,
		`{"id":2,"title":"Unknown"}`,
		`{"id":2,"attr":16,"title":"Reserved"}`,
	} {
		folder = row
		for _, id := range []int64{1, 2, 3} {
			if err := c.ChangeLibrary(t.Context(), domain.LibraryChange{Kind: domain.DeleteFolder, Folder: id}); err != domain.Invalid {
				t.Fatal(id, row, err)
			}
		}
	}
}

func TestSavedMembershipRequiresUnambiguousResults(t *testing.T) {
	var payload string
	svc := transport.New(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatal("checking membership submitted a change")
		}
		if req.URL.Path == "/x/web-interface/nav" {
			return response(envelope(map[string]any{"isLogin": true, "mid": 42})), nil
		}
		return response([]byte(payload)), nil
	}))
	t.Cleanup(func() { svc.Close(); <-svc.Done() })
	material := account.NewMaterial([]byte(`{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"SYNTHETIC_SESSION","expires":0}]}`))
	if err := svc.Activate(1, material); err != nil {
		t.Fatal(err)
	}
	scope, err := svc.Bind()
	if err != nil {
		t.Fatal(err)
	}
	c := New(scope, nil)
	t.Cleanup(c.Close)
	for _, tc := range []struct {
		section domain.LibrarySection
		data    string
	}{
		{domain.WatchLater, `{"list":[],"count":3}`},
		{domain.WatchLater, `{"list":[],"has_more":true}`},
		{domain.WatchLater, `{"list":[],"has_more":1}`},
		{domain.WatchLater, `{"list":[],"count":"0"}`},
		{domain.WatchLater, `{"list":[],"count":-1}`},
		{domain.WatchLater, `{"list":[{"aid":2,"bvid":"BV0000000001"}]}`},
		{domain.Favorites, `{"list":[{"id":1,"title":"默认收藏夹"}]}`},
		{domain.Favorites, `{"list":[{"id":1,"title":"默认收藏夹","fav_state":2}]}`},
	} {
		payload = `{"code":0,"data":` + tc.data + `}`
		item := domain.SavedItem{Video: "BV0000000001", ArchiveID: 1, Section: tc.section}
		if _, err := c.readMembership(context.Background(), item); err != domain.InvalidResponse {
			t.Fatalf("ambiguous membership %s: %v", tc.data, err)
		}
	}
}

func TestWatchLaterWaitsForMembershipWithoutRepeatingWrite(t *testing.T) {
	var posts, reads int
	var previouslySaved bool
	var staleReads int
	svc := transport.New(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost {
			posts++
			return response([]byte(`{"code":0,"data":null}`)), nil
		}
		if req.URL.Path != "/x/v2/history/toview" {
			t.Fatal("unexpected read")
		}
		reads++
		rows := []any{}
		saved := previouslySaved
		if reads > staleReads {
			saved = !previouslySaved
		}
		if saved {
			rows = append(rows, map[string]any{"aid": 1, "bvid": "BV0000000001"})
		}
		return response(envelope(map[string]any{"list": rows})), nil
	}))
	t.Cleanup(func() { svc.Close(); <-svc.Done() })
	material := account.NewMaterial([]byte(`{"version":1,"scope":"bilibili.com/","cookies":[{"name":"SESSDATA","value":"SYNTHETIC_SESSION","expires":0},{"name":"bili_jct","value":"SYNTHETIC_FORM","expires":0}]}`))
	if err := svc.Activate(1, material); err != nil {
		t.Fatal(err)
	}
	scope, err := svc.Bind()
	if err != nil {
		t.Fatal(err)
	}
	c := New(scope, nil)
	t.Cleanup(c.Close)
	t.Run("cleanup", func(t *testing.T) {
		staleReads, previouslySaved = 1, true
		if err := c.ChangeLibrary(t.Context(), domain.LibraryChange{Kind: domain.ClearWatchLater}); err != nil || posts != 1 || reads != 2 {
			t.Fatalf("clear: %v, %d writes, %d reads", err, posts, reads)
		}
		if index, _ := c.watchSnapshot(); index != nil {
			t.Fatal("cleanup cached a stale response")
		}
	})
	for _, tc := range []struct {
		add              bool
		stale, wantReads int
		timeout          time.Duration
		wantErr          error
	}{
		{true, 1, 2, 5 * time.Second, nil},
		{false, 1, 2, 5 * time.Second, nil},
		{true, 3, 3, 5 * time.Second, domain.Unavailable},
		{false, 3, 1, 100 * time.Millisecond, domain.Timeout},
	} {
		posts, reads, staleReads = 0, 0, tc.stale
		previouslySaved = !tc.add
		item := domain.SavedItem{Video: "BV0000000001", ArchiveID: 1, Section: domain.WatchLater, Destinations: []domain.Destination{{Saved: previouslySaved}}}
		ctx, cancel := context.WithTimeout(context.Background(), tc.timeout)
		result, err := c.ChangeSaved(ctx, item, 0, tc.add)
		cancel()
		if err != tc.wantErr || posts != 1 || reads != tc.wantReads {
			t.Fatalf("save=%v: %v, %d writes, %d reads", tc.add, err, posts, reads)
		}
		if err == nil && result.Destinations[0].Saved != tc.add {
			t.Fatal("reported success before the change was visible")
		}
	}
}
