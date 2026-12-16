package catalog

import (
	"context"
	"net/http"
	"testing"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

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
		page, err := c.Library(context.Background(), domain.LibraryRequest{Section: domain.Favorites, Folder: 2, ReloadFolders: true})
		if err != nil || page.Folder != id || len(page.Folders) != int(id) || id == 2 && page.Folders[1].Title != "新名称" {
			t.Fatal(page, err)
		}
	}
}
