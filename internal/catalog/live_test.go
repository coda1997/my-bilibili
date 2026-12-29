package catalog

import "testing"

func TestParseLiveEntries(t *testing.T) {
	for _, tc := range []struct {
		input string
		id    string
	}{
		{"live:23058", "23058"},
		{"live:003", "3"},
		{"https://live.bilibili.com/23058", "23058"},
		{"https://live.bilibili.com/3/", "3"},
		{"https://live.bilibili.com/23058?broadcast_type=0&hotRank=0", "23058"},
		{"https://LIVE.BILIBILI.COM/23058", "23058"},
	} {
		entry, err := ParseEntry(tc.input)
		if err != nil || entry.Kind != LiveEntry || entry.ID != tc.id || entry.Page != 0 {
			t.Fatalf("ParseEntry(%q) = (%+v, %v), want LiveEntry %q", tc.input, entry, err, tc.id)
		}
		gotEntry, query, err := ParseSearchInput(tc.input)
		if err != nil || query != "" || gotEntry != entry {
			t.Fatalf("ParseSearchInput(%q) = (%+v, %q, %v)", tc.input, gotEntry, query, err)
		}
	}

	for _, rejected := range []string{
		"http://live.bilibili.com/23058",
		"https://live.bilibili.com/",
		"https://live.bilibili.com/0",
		"https://live.bilibili.com/abc",
		"https://live.bilibili.com/23058/extra",
		"https://live.bilibili.com/23058#hash",
		"https://live.bilibili.com:8443/23058",
		"https://user:pass@live.bilibili.com/23058",
	} {
		if _, err := ParseEntry(rejected); err == nil {
			t.Fatalf("ParseEntry(%q) unexpectedly succeeded", rejected)
		}
		if _, query, err := ParseSearchInput(rejected); err == nil || query != "" {
			t.Fatalf("ParseSearchInput(%q) must reject invalid live URL without falling back to search, got (%q, %v)", rejected, query, err)
		}
	}

	// Plain numeric queries must remain keyword searches, not implicit room opens.
	if entry, query, err := ParseSearchInput("23058"); err != nil || entry != (Entry{}) || query != "23058" {
		t.Fatalf("ParseSearchInput(23058) = (%+v, %q, %v), want plain search", entry, query, err)
	}
}

func TestLiveSearchOptionsAndVideoValidation(t *testing.T) {
	if !(SearchOptions{Live: true}).Valid() || !(SearchOptions{Live: true, Order: ByOnline}).Valid() || !(SearchOptions{Live: true, Order: ByLiveTime}).Valid() {
		t.Fatal("valid live search options rejected")
	}
	for _, bad := range []SearchOptions{
		{Live: true, Creators: true},
		{Live: true, Duration: 1},
		{Live: true, Category: 1},
		{Live: true, Ascending: true},
		{Live: true, Order: ByViews},
	} {
		if bad.Valid() {
			t.Fatalf("invalid live search options accepted: %+v", bad)
		}
	}

	liveVideo := Video{
		ID: "live:23058", Title: "直播测试", Creator: "主播",
		Parts: []Part{{ID: "23058", Title: "直播测试", Duration: 0}},
		Live:  &LiveInfo{RoomID: 23058, ShortID: 3, Status: LiveStreaming, Online: 100},
	}
	if err := ValidateVideo(liveVideo); err != nil {
		t.Fatalf("ValidateVideo(live) failed: %v", err)
	}
	liveVideo.Parts = append(liveVideo.Parts, Part{ID: "2", Title: "extra"})
	if err := ValidateVideo(liveVideo); err != Invalid {
		t.Fatalf("ValidateVideo(live multi-part) = %v, want Invalid", err)
	}
	vodZero := Video{ID: "BV1xx411c7mD", Title: "点播", Creator: "UP", Parts: []Part{{ID: "1", Title: "P1", Duration: 0}}}
	if err := ValidateVideo(vodZero); err != Invalid {
		t.Fatalf("ValidateVideo(vod zero duration) = %v, want Invalid", err)
	}
}
