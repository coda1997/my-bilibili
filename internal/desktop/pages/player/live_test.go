package player

import (
	"testing"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/internal/playertest"
	"my-bilibili/internal/playback"
)

func newLiveHarness(t *testing.T, status catalog.LiveStatus) *harness {
	t.Helper()
	h := newRealHarness(t)
	h.view.Danmaku = nil
	h.view.Panel = &WatchPanel{ShowComments: false}
	h.view.Engage = func(catalog.EngagementChange) error { return nil }
	s := &h.player.Current
	s.Video = catalog.Video{
		ID:          "live:23058",
		Title:       "峡谷上分冲刺",
		Creator:     "测试主播",
		CreatorID:   777,
		Description: "每晚八点准时开播",
		Parts:       []catalog.Part{{ID: "23058", Title: "峡谷上分冲刺"}},
		Live: &catalog.LiveInfo{
			RoomID:         23058,
			ShortID:        3,
			Status:         status,
			Online:         24500,
			Attention:      128000,
			AreaName:       "英雄联盟",
			ParentAreaName: "游戏",
		},
	}
	s.SelectedPart = "23058"
	if status == catalog.LiveStreaming {
		s.PlaybackPart = "23058"
		s.Playback.State = playback.Playing
		s.Playback.Duration = 0
		s.Playback.Generation = 2
		s.DesiredPlaying = true
		s.Qualities = []app.Quality{
			{ID: "10000", Label: "原画"},
			{ID: "400", Label: "蓝光"},
		}
		s.SelectedQuality = "10000"
		s.PlaybackQuality = "10000"
		s.Lines = []app.StreamLine{
			{ID: "hls-1", Label: "HLS 线路 1"},
			{ID: "hls-2", Label: "HLS 线路 2"},
			{ID: "flv-1", Label: "FLV 线路 1"},
		}
		s.SelectedLine = "hls-1"
		s.PlaybackLine = "hls-1"
	} else {
		s.PlaybackPart = ""
		s.Playback.State = playback.Idle
		s.Playback.Duration = 0
		s.Playback.Generation = 0
		s.DesiredPlaying = false
		s.Qualities = nil
		s.Lines = nil
	}
	h.player.Calls = nil
	h.refresh()
	return h
}

func TestLivePlayerControlsAndMetadataIsolateVOD(t *testing.T) {
	h := newLiveHarness(t, catalog.LiveStreaming)

	// VOD-only controls and rail must be absent in live mode.
	for _, forbidden := range []string{"播放进度", "播放速度", "切换弹幕", "相关推荐", "评论", "视频详情"} {
		if _, exists := h.ui.Find(forbidden); exists || h.ui.HasText(forbidden) {
			t.Fatalf("live player unexpectedly rendered VOD element %q", forbidden)
		}
	}

	// Live metadata, announcement, status caption, and refresh control must appear.
	for _, want := range []string{"峡谷上分冲刺", "直播间公告", "每晚八点准时开播", "直播中 · 2.5万 人气"} {
		if !h.ui.HasText(want) {
			t.Fatalf("live player missing expected text %q", want)
		}
	}
	if !h.ui.HasText("直播中 · 游戏 · 英雄联盟 · 房间 23058（短号 3） · 2.5万 人气 · 12.8万 关注") {
		t.Fatal("live room metadata did not render expected room/area/short-id details")
	}

	// Switching line dispatches exact LineID.
	click(t, h, "线路")
	click(t, h, "HLS 线路 2")
	wantCalls(t, h, playertest.Call{Name: "line", Line: "hls-2"})
	h.player.Calls = nil

	// Refresh live button dispatches RefreshLive.
	click(t, h, "刷新直播")
	wantCalls(t, h, playertest.Call{Name: "refresh-live"})
	h.player.Calls = nil

	// Left/Right arrow keys must never issue Seek on a live stream.
	h.ui.Key(0, gui.KeyRight)
	h.ui.Key(0, gui.KeyLeft)
	if len(h.player.Calls) != 0 {
		t.Fatalf("arrow keys unexpectedly issued calls on live stream: %+v", h.player.Calls)
	}
}

func TestLivePlayerOfflineRoundAndReconnectStates(t *testing.T) {
	t.Run("offline", func(t *testing.T) {
		h := newLiveHarness(t, catalog.LiveOffline)
		if !h.ui.HasText("主播暂未开播") {
			t.Fatal("missing offline banner")
		}
		click(t, h, "刷新状态")
		wantCalls(t, h, playertest.Call{Name: "refresh-live"})
	})

	t.Run("round", func(t *testing.T) {
		h := newLiveHarness(t, catalog.LiveRound)
		if !h.ui.HasText("当前为轮播状态，暂不支持轮播流") {
			t.Fatal("missing round banner")
		}
		click(t, h, "刷新状态")
		wantCalls(t, h, playertest.Call{Name: "refresh-live"})
	})

	t.Run("reconnecting and exhausted", func(t *testing.T) {
		h := newLiveHarness(t, catalog.LiveStreaming)
		h.player.Current.Reconnecting = true
		h.player.Current.ReconnectAttempt = 2
		h.player.Current.Playback.State = playback.Failed
		h.refresh()
		if !h.ui.HasText("直播连接断开，正在重连（第 2/3 次）…") {
			t.Fatal("missing reconnecting indicator")
		}
		if _, exists := h.ui.Find("重新连接"); exists {
			t.Fatal("manual reconnect button should not show while auto-reconnecting")
		}

		h.player.Current.Reconnecting = false
		h.player.Current.ReconnectExhausted = true
		h.refresh()
		if !h.ui.HasText("直播流连接已断开（已自动重连 3 次）。") {
			t.Fatal("missing reconnect exhausted message")
		}
		click(t, h, "重新连接")
		wantCalls(t, h, playertest.Call{Name: "retry-playback"})
		h.player.Calls = nil
		click(t, h, "刷新直播间")
		wantCalls(t, h, playertest.Call{Name: "refresh-live"})
	})
}

func TestLivePictureInPictureHidesSeekAndDanmaku(t *testing.T) {
	h := newLiveHarness(t, catalog.LiveStreaming)
	floating := h.view.FloatingView(func() {}, func() {})
	ui := gui.NewTester(func() { floating.RenderFloating() }, 416, 234)
	defer ui.Close()
	floating.mount.hovered = true
	floating.Refresh()
	ui.Frame()
	if _, exists := ui.Find("播放进度"); exists {
		t.Fatal("live PiP should not render seek slider")
	}
	if _, exists := ui.Find("切换弹幕"); exists {
		t.Fatal("live PiP should not render danmaku toggle")
	}
	if !ui.HasText("直播") {
		t.Fatal("live PiP should indicate live playback")
	}
}
