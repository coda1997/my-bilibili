package catalog

import (
	"testing"

	domain "my-bilibili/internal/catalog"
)

func TestDetailOptionalCounts(t *testing.T) {
	data := detailData()
	data["stat"] = map[string]any{"like": 0, "coin": -1, "favorite": 42}
	video, _, err := decodeDetail(envelope(data), domain.Entry{Kind: domain.AVEntry, ID: "1"})
	if err != nil || video.Stats != (domain.EngagementStats{
		Likes: domain.Count{Known: true}, Favorites: domain.Count{Value: 42, Known: true},
	}) {
		t.Fatal(video.Stats, err)
	}
}

func TestEngagementResponseShapes(t *testing.T) {
	for _, data := range []string{`{}`, `{"like":null,"coin":0,"favorite":false}`, `{"like":true,"coin":3,"favorite":true}`, `{"like":false,"coin":-1,"favorite":true}`} {
		if _, err := decodeRelation([]byte(`{"data":` + data + `}`)); err != domain.InvalidResponse {
			t.Fatal(data, err)
		}
	}
	partial, err := decodeTriple([]byte(`{"data":{"like":true,"coin":false,"fav":true,"multiply":0}}`))
	if err != nil || partial != (domain.TripleReceipt{Liked: true, Favorited: true}) {
		t.Fatal(partial, err)
	}
	for _, data := range []string{`{}`, `{"like":true,"coin":true,"fav":true}`, `{"like":true,"coin":true,"fav":true,"multiply":3}`} {
		if _, err := decodeTriple([]byte(`{"data":` + data + `}`)); err != domain.InvalidResponse {
			t.Fatal(data, err)
		}
	}
}
