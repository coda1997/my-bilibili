package catalog_test

import (
	"context"
	"os"
	"testing"

	"my-bilibili/internal/account"
	accountapi "my-bilibili/internal/adapters/bilibili/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/fakebili"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
)

func TestLiveRecommendationsFollowingSearchAndDetailWithFakeBili(t *testing.T) {
	server := fakebili.New(os.DirFS("../../../fixture/assets"))
	defer server.Close()
	service := transport.New(server)
	defer func() { service.Close(); <-service.Done() }()

	// Guest scope: recommendations, search, room detail, and live covers work; following requires login.
	guestScope, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	guestClient := catalogapi.New(guestScope, server)
	defer guestClient.Close()

	ctx := context.Background()
	recs, err := guestClient.LiveRecommendations(ctx, 1)
	if err != nil || len(recs.Rooms) < 5 {
		t.Fatalf("LiveRecommendations guest = (%d rooms, %v)", len(recs.Rooms), err)
	}
	if recs.Rooms[0].CoverID == "" || recs.Rooms[0].AvatarID == "" {
		t.Fatalf("expected live cover and avatar IDs, got %+v", recs.Rooms[0])
	}
	cover, err := guestClient.Cover(ctx, recs.Rooms[0].CoverID)
	if err != nil || cover.Width == 0 || cover.Height == 0 {
		t.Fatalf("live cover fetch failed: (%+v, %v)", cover, err)
	}
	if _, err := guestClient.LiveFollowing(ctx, 1); err != catalog.LoginRequired {
		t.Fatalf("guest LiveFollowing = %v, want LoginRequired", err)
	}

	// Short room ID 3 resolves to canonical 23058 with anchor name & avatar.
	detail, err := guestClient.LiveRoomDetail(ctx, "3")
	if err != nil || !detail.IsLive() || detail.Live.RoomID != 23058 || detail.Live.ShortID != 3 || detail.Creator != "3号直播间" {
		t.Fatalf("LiveRoomDetail(3) = (%+v, %v)", detail, err)
	}
	offline, err := guestClient.LiveRoomDetail(ctx, "10090")
	if err != nil || !offline.IsLive() || offline.Live.Status != catalog.LiveOffline {
		t.Fatalf("LiveRoomDetail(10090) = (%+v, %v)", offline, err)
	}
	if _, err := guestClient.LiveRoomDetail(ctx, "99999999"); err != catalog.Unavailable {
		t.Fatalf("LiveRoomDetail(missing) = %v, want Unavailable", err)
	}

	// Live search via search_type=live_room.
	searchPage, err := guestClient.SearchWithOptions(ctx, "离线", 1, catalog.SearchOptions{Live: true, Order: catalog.ByOnline})
	if err != nil || len(searchPage.LiveRooms) < 3 {
		t.Fatalf("live SearchWithOptions = (%d rooms, %v)", len(searchPage.LiveRooms), err)
	}
	if searchPage.LiveRooms[0].Online < searchPage.LiveRooms[1].Online {
		t.Fatalf("expected online descending sort, got %d < %d", searchPage.LiveRooms[0].Online, searchPage.LiveRooms[1].Online)
	}

	// Sign in and verify followed live rooms work over api.live.bilibili.com with cookies.
	gateway := accountapi.New(server)
	defer gateway.Close()
	attempt, err := gateway.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer attempt.Close()
	poll, err := attempt.Poll(ctx)
	if err != nil || poll.Status != account.PollComplete {
		t.Fatalf("Poll = (%+v, %v)", poll, err)
	}
	if err := service.Activate(1, poll.Material); err != nil {
		t.Fatal(err)
	}
	signedScope, err := service.Bind()
	if err != nil {
		t.Fatal(err)
	}
	signedClient := catalogapi.New(signedScope, server)
	defer signedClient.Close()

	following, err := signedClient.LiveFollowing(ctx, 1)
	if err != nil || len(following.Rooms) == 0 || following.LiveCount == 0 {
		t.Fatalf("signed LiveFollowing = (%+v, %v)", following, err)
	}
	for _, room := range following.Rooms {
		if room.Status != catalog.LiveStreaming {
			t.Fatalf("expected only streaming rooms in following list, got %+v", room)
		}
	}
}
