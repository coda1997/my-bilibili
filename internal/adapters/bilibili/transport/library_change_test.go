package transport

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"my-bilibili/internal/catalog"
)

func TestLibraryManagementRefusesInvalidCommandsBeforeIO(t *testing.T) {
	c := testClient(t, func(*http.Request) (*http.Response, error) { t.Fatal("unexpected request"); return nil, nil })
	ctx := t.Context()
	clear := catalog.LibraryChange{Kind: catalog.ClearHistory}
	if err := bind(t, c).ChangeLibrary(ctx, clear, catalog.Folder{}, 0); err != catalog.LoginRequired {
		t.Fatal(err)
	}
	if err := c.Activate(1, testMaterial()); err != nil {
		t.Fatal(err)
	}
	if err := bind(t, c).ChangeLibrary(ctx, clear, catalog.Folder{}, 0); err != catalog.LoginRequired {
		t.Fatal("missing CSRF", err)
	}
	s := savingScope(t, c)
	for _, cmd := range []catalog.LibraryChange{
		{Kind: catalog.ClearHistory, Archives: []int64{5}},
		{Kind: catalog.DeleteVisit, Archives: []int64{0}},
		{Kind: catalog.DeleteFolder, Folder: 5},
		{Kind: catalog.CreateFolder, Title: " "},
		{Kind: catalog.CreateFolder, Title: strings.Repeat("界", 21)},
		{Kind: catalog.EditFolder, Folder: 5, Title: "ok", Intro: "\x00"},
		{Kind: catalog.MoveFavorites, Folder: 5, Target: 5, Archives: []int64{1}},
		{Kind: catalog.CopyFavorites, Folder: 5, Target: 6, Archives: []int64{1, 1}},
		{Kind: catalog.RemoveFavorites, Folder: 5, Archives: make([]int64, 101)},
	} {
		if err := s.ChangeLibrary(ctx, cmd, catalog.Folder{ID: cmd.Folder}, 1); err != catalog.Invalid {
			t.Fatal(cmd, err)
		}
	}
	for _, q := range []url.Values{{"order": {"random"}}, {"keyword": {"\x00"}}} {
		q.Set("media_id", "5")
		q.Set("pn", "1")
		if _, err := s.JSON(ctx, FavoriteVideos, q); err != catalog.Invalid {
			t.Fatal(err)
		}
	}
}

func TestLibraryManagementNoRetryAfterLostReceipt(t *testing.T) {
	calls := 0
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "POST" || req.URL.Path != "/x/v2/history/delete" || req.ParseForm() != nil || req.PostForm.Encode() != "csrf=SYNTHETIC_FORM&kid=archive_17" {
			t.Error("unexpected history delete form")
		}
		return response(`{"code":0,"code":0}`), nil
	})
	err := savingScope(t, c).ChangeLibrary(t.Context(), catalog.LibraryChange{Kind: catalog.DeleteVisit, Archives: []int64{17}}, catalog.Folder{}, 0)
	if calls != 1 || err != catalog.InvalidResponse {
		t.Fatal(calls, err)
	}
}
