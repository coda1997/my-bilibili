package catalog

import (
	"context"
	"strconv"
)

type LiveStatus uint8

const (
	LiveOffline   LiveStatus = 0
	LiveStreaming LiveStatus = 1
	LiveRound     LiveStatus = 2
)

// LiveInfo holds live room metadata attached to a live playback Video.
type LiveInfo struct {
	RoomID         int64
	ShortID        int64
	Status         LiveStatus
	Online         int64
	Attention      int64
	AreaName       string
	ParentAreaName string
	LiveTime       string
	IsPortrait     bool
}

// LiveRoom summarizes one live room card for recommendations, following or search.
type LiveRoom struct {
	RoomID         int64
	ShortID        int64
	CreatorID      int64
	Status         LiveStatus
	Online         int64
	Title          string
	Creator        string
	CoverID        string
	AvatarID       string
	AreaName       string
	ParentAreaName string
	WatchedText    string
}

// LiveListPage is one page of live rooms returned by LiveSource.
type LiveListPage struct {
	Rooms      []LiveRoom
	HasMore    bool
	TotalPages int
	LiveCount  int
}

// LiveSource supplies live recommendations and signed-in followed live rooms.
type LiveSource interface {
	LiveRecommendations(ctx context.Context, page int) (LiveListPage, error)
	LiveFollowing(ctx context.Context, page int) (LiveListPage, error)
}

// LiveURL formats a canonical live room URL for a positive room ID.
func LiveURL(roomID int64) (string, error) {
	if roomID <= 0 {
		return "", Invalid
	}
	return "https://live.bilibili.com/" + strconv.FormatInt(roomID, 10), nil
}

// ValidLiveRoom validates plain display invariants for a live room card.
func ValidLiveRoom(room LiveRoom) bool {
	return room.RoomID > 0 && room.ShortID >= 0 && room.CreatorID >= 0 && room.Online >= 0 &&
		room.Status <= LiveRound &&
		boundedText(room.Title, 1, 512) &&
		boundedText(room.Creator, 1, 256) &&
		plainText(room.CoverID) && plainText(room.AvatarID) &&
		boundedText(room.AreaName, 0, 128) && boundedText(room.ParentAreaName, 0, 128) &&
		boundedText(room.WatchedText, 0, 64)
}

func validLiveInfo(info *LiveInfo) bool {
	if info == nil {
		return true
	}
	return info.RoomID > 0 && info.ShortID >= 0 && info.Online >= 0 && info.Attention >= 0 &&
		info.Status <= LiveRound &&
		boundedText(info.AreaName, 0, 128) && boundedText(info.ParentAreaName, 0, 128) &&
		boundedText(info.LiveTime, 0, 64)
}
