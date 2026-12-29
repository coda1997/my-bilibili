package catalog

import (
	"context"
	"encoding/json"
	"html"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

var _ domain.LiveSource = (*Client)(nil)

var liveAnchorTimeout = 2 * time.Second

func decodeLiveStatus(raw json.RawMessage) (domain.LiveStatus, bool) {
	v, ok := number(raw)
	if !ok || v < 0 || v > int64(domain.LiveRound) {
		return 0, false
	}
	return domain.LiveStatus(v), true
}

func firstNonEmptyText(row map[string]json.RawMessage, keys ...string) string {
	for _, key := range keys {
		if value, ok := text(row[key]); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func stripHTMLTags(raw string) string {
	var out strings.Builder
	out.Grow(len(raw))
	inTag := false
	for _, r := range raw {
		switch r {
		case '<':
			inTag = true
		case '>':
			if inTag {
				inTag = false
				out.WriteByte(' ')
			}
		default:
			if !inTag {
				out.WriteRune(r)
			}
		}
	}
	return strings.TrimSpace(html.UnescapeString(out.String()))
}

func decodeSearchLiveRoom(row map[string]json.RawMessage) (domain.LiveRoom, cardImages, bool) {
	roomID, rOK := number(row["roomid"])
	if !rOK || roomID <= 0 {
		return domain.LiveRoom{}, cardImages{}, false
	}
	title, tOK := plain(row["title"], 1, 512, false, true)
	creator, cOK := plain(row["uname"], 1, 256, false, true)
	if !tOK || !cOK {
		return domain.LiveRoom{}, cardImages{}, false
	}
	uid, _ := number(row["uid"])
	if uid < 0 {
		uid = 0
	}
	shortID, _ := number(row["short_id"])
	if shortID < 0 {
		shortID = 0
	}
	online, _ := number(row["online"])
	if online < 0 {
		online = 0
	}
	status := domain.LiveStreaming
	if raw, exists := row["live_status"]; exists {
		var ok bool
		if status, ok = decodeLiveStatus(raw); !ok {
			return domain.LiveRoom{}, cardImages{}, false
		}
	}
	area, _ := plain(row["cate_name"], 0, 128, false, false)
	cover := firstNonEmptyText(row, "user_cover", "cover")
	avatar := firstNonEmptyText(row, "uface", "face")
	room := domain.LiveRoom{
		RoomID: roomID, ShortID: shortID, CreatorID: uid,
		Status: status, Online: online,
		Title: title, Creator: creator, AreaName: area,
	}
	if !domain.ValidLiveRoom(room) {
		return domain.LiveRoom{}, cardImages{}, false
	}
	return room, cardImages{cover: cover, avatar: avatar}, true
}

func (c *Client) LiveRecommendations(parent context.Context, page int) (domain.LiveListPage, error) {
	if page < 1 {
		return domain.LiveListPage{}, domain.Invalid
	}
	if err := c.check(parent); err != nil {
		return domain.LiveListPage{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.browseJSON(ctx, transport.LiveRecommend, url.Values{"platform": {"web"}})
	if err != nil {
		return domain.LiveListPage{}, err
	}
	rooms, locations, err := decodeLiveRecommendations(body)
	if err != nil {
		return domain.LiveListPage{}, err
	}
	if err := c.check(ctx); err != nil {
		return domain.LiveListPage{}, err
	}
	for i, loc := range locations {
		rooms[i].CoverID = c.rememberCover(loc.cover)
		rooms[i].AvatarID = c.rememberAvatar(loc.avatar)
	}
	if err := c.check(ctx); err != nil {
		return domain.LiveListPage{}, err
	}
	return domain.LiveListPage{Rooms: rooms, HasMore: false, TotalPages: 1}, nil
}

func decodeLiveRecommendations(body []byte) ([]domain.LiveRoom, []cardImages, error) {
	data, ok := dataObject(body)
	if !ok {
		return nil, nil, domain.InvalidResponse
	}
	rows, ok := array(data["recommend_room_list"])
	if !ok {
		return nil, nil, domain.InvalidResponse
	}
	rooms := make([]domain.LiveRoom, 0, len(rows))
	locations := make([]cardImages, 0, len(rows))
	seen := make(map[int64]bool, len(rows))
	for _, raw := range rows {
		row, ok := object(raw)
		if !ok {
			return nil, nil, domain.InvalidResponse
		}
		if isAd, _ := boolean(row["is_ad"]); isAd {
			continue
		}
		roomID, rOK := number(row["roomid"])
		title, tOK := plain(row["title"], 1, 512, false, false)
		creator, cOK := plain(row["uname"], 1, 256, false, false)
		if !rOK || roomID <= 0 || !tOK || !cOK {
			return nil, nil, domain.InvalidResponse
		}
		if seen[roomID] {
			continue
		}
		seen[roomID] = true
		uid, _ := number(row["uid"])
		if uid < 0 {
			uid = 0
		}
		online, _ := number(row["online"])
		if online < 0 {
			online = 0
		}
		watchedText := ""
		if ws, ok := object(row["watched_show"]); ok {
			if n, nOK := number(ws["num"]); nOK && n > 0 {
				online = n
			}
			watchedText, _ = plain(ws["text_small"], 0, 64, false, false)
		}
		area, _ := plain(row["area_v2_name"], 0, 128, false, false)
		parentArea, _ := plain(row["area_v2_parent_name"], 0, 128, false, false)
		room := domain.LiveRoom{
			RoomID: roomID, CreatorID: uid, Status: domain.LiveStreaming, Online: online,
			Title: title, Creator: creator, AreaName: area, ParentAreaName: parentArea,
			WatchedText: watchedText,
		}
		if !domain.ValidLiveRoom(room) {
			return nil, nil, domain.InvalidResponse
		}
		cover := firstNonEmptyText(row, "cover", "keyframe")
		avatar, _ := text(row["face"])
		rooms = append(rooms, room)
		locations = append(locations, cardImages{cover: cover, avatar: avatar})
	}
	return rooms, locations, nil
}

func (c *Client) LiveFollowing(parent context.Context, page int) (domain.LiveListPage, error) {
	if page < 1 || page > 50 {
		return domain.LiveListPage{}, domain.Invalid
	}
	if err := c.check(parent); err != nil {
		return domain.LiveListPage{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.browseJSON(ctx, transport.LiveFollowing, url.Values{
		"page": {strconv.Itoa(page)}, "page_size": {"10"}, "ignoreRecord": {"1"}, "hit_ab": {"true"},
	})
	if err != nil {
		return domain.LiveListPage{}, err
	}
	result, locations, err := decodeLiveFollowing(body, page)
	if err != nil {
		return domain.LiveListPage{}, err
	}
	if err := c.check(ctx); err != nil {
		return domain.LiveListPage{}, err
	}
	for i, loc := range locations {
		result.Rooms[i].CoverID = c.rememberCover(loc.cover)
		result.Rooms[i].AvatarID = c.rememberAvatar(loc.avatar)
	}
	if err := c.check(ctx); err != nil {
		return domain.LiveListPage{}, err
	}
	return result, nil
}

func decodeLiveFollowing(body []byte, page int) (domain.LiveListPage, []cardImages, error) {
	data, ok := dataObject(body)
	if !ok {
		return domain.LiveListPage{}, nil, domain.InvalidResponse
	}
	totalPages, tpOK := number(data["totalPage"])
	if !tpOK || totalPages < 0 || totalPages > math.MaxInt32 {
		return domain.LiveListPage{}, nil, domain.InvalidResponse
	}
	liveCount, _ := number(data["live_count"])
	if liveCount < 0 || liveCount > math.MaxInt32 {
		liveCount = 0
	}
	rows, ok := array(data["list"])
	if !ok {
		// An empty follow list may return null list when count == 0.
		if len(data["list"]) == 0 || strings.TrimSpace(string(data["list"])) == "null" {
			return domain.LiveListPage{Rooms: []domain.LiveRoom{}, TotalPages: int(totalPages), LiveCount: int(liveCount)}, nil, nil
		}
		return domain.LiveListPage{}, nil, domain.InvalidResponse
	}
	rooms := make([]domain.LiveRoom, 0, len(rows))
	locations := make([]cardImages, 0, len(rows))
	for _, raw := range rows {
		row, ok := object(raw)
		if !ok {
			return domain.LiveListPage{}, nil, domain.InvalidResponse
		}
		status, sOK := decodeLiveStatus(row["live_status"])
		if !sOK {
			return domain.LiveListPage{}, nil, domain.InvalidResponse
		}
		// Only surface currently live followed streamers in the live-following feed.
		if status != domain.LiveStreaming {
			continue
		}
		roomID, rOK := number(row["roomid"])
		title, tOK := plain(row["title"], 1, 512, false, false)
		creator, cOK := plain(row["uname"], 1, 256, false, false)
		if !rOK || roomID <= 0 || !tOK || !cOK {
			return domain.LiveListPage{}, nil, domain.InvalidResponse
		}
		uid, _ := number(row["uid"])
		if uid < 0 {
			uid = 0
		}
		area, _ := plain(row["area_name_v2"], 0, 128, false, false)
		if area == "" {
			area, _ = plain(row["area_name"], 0, 128, false, false)
		}
		watchedText, _ := plain(row["text_small"], 0, 64, false, false)
		room := domain.LiveRoom{
			RoomID: roomID, CreatorID: uid, Status: status,
			Title: title, Creator: creator, AreaName: area, WatchedText: watchedText,
		}
		if !domain.ValidLiveRoom(room) {
			return domain.LiveListPage{}, nil, domain.InvalidResponse
		}
		cover := firstNonEmptyText(row, "room_cover", "cover_from_user", "keyframe")
		avatar, _ := text(row["face"])
		rooms = append(rooms, room)
		locations = append(locations, cardImages{cover: cover, avatar: avatar})
	}
	hasMore := page < int(totalPages) && len(rooms) > 0
	return domain.LiveListPage{Rooms: rooms, HasMore: hasMore, TotalPages: int(totalPages), LiveCount: int(liveCount)}, locations, nil
}

// LiveRoomDetail loads room metadata and anchor identity for a canonical or short room ID.
func (c *Client) LiveRoomDetail(parent context.Context, roomID string) (domain.Video, error) {
	entry, err := domain.ParseEntry("live:" + roomID)
	if err != nil || entry.Kind != domain.LiveEntry {
		return domain.Video{}, domain.Invalid
	}
	if err := c.check(parent); err != nil {
		return domain.Video{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.JSON(ctx, transport.LiveRoomInfo, url.Values{"room_id": {entry.ID}})
	if err != nil {
		return domain.Video{}, err
	}
	video, images, err := decodeLiveRoomInfo(body)
	if err != nil {
		return domain.Video{}, err
	}
	// Best-effort anchor lookup for display name and avatar; isolate its budget
	// from the room detail deadline so a slow anchor endpoint never blocks open.
	const anchorHeadroom = 250 * time.Millisecond
	budget := liveAnchorTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if spare := time.Until(deadline) - anchorHeadroom; spare < budget {
			budget = spare
		}
	}
	if budget > 0 {
		anchorCtx, cancelAnchor := context.WithTimeout(ctx, budget)
		anchorBody, aErr := c.scope.JSON(anchorCtx, transport.LiveAnchorInfo, url.Values{"roomid": {strconv.FormatInt(video.Live.RoomID, 10)}})
		cancelAnchor()
		if aErr == nil {
			if name, face, ok := decodeLiveAnchorInfo(anchorBody); ok {
				if name != "" {
					video.Creator = name
				}
				if face != "" {
					images.avatar = face
				}
			}
		}
	}
	if err := c.check(ctx); err != nil {
		return domain.Video{}, err
	}
	video.CoverID = c.rememberCover(images.cover)
	video.AvatarID = c.rememberAvatar(images.avatar)
	if err := domain.ValidateVideo(video); err != nil {
		return domain.Video{}, domain.InvalidResponse
	}
	if err := c.check(ctx); err != nil {
		return domain.Video{}, err
	}
	return video, nil
}

func decodeLiveRoomInfo(body []byte) (domain.Video, cardImages, error) {
	data, ok := dataObject(body)
	if !ok {
		return domain.Video{}, cardImages{}, domain.InvalidResponse
	}
	roomID, rOK := number(data["room_id"])
	status, sOK := decodeLiveStatus(data["live_status"])
	title, tOK := plain(data["title"], 1, 512, false, false)
	if !rOK || roomID <= 0 || !sOK || !tOK {
		return domain.Video{}, cardImages{}, domain.InvalidResponse
	}
	uid, _ := number(data["uid"])
	if uid < 0 {
		uid = 0
	}
	shortID, _ := number(data["short_id"])
	if shortID < 0 {
		shortID = 0
	}
	online, _ := number(data["online"])
	if online < 0 {
		online = 0
	}
	attention, _ := number(data["attention"])
	if attention < 0 {
		attention = 0
	}
	isPortrait, _ := boolean(data["is_portrait"])
	area, _ := plain(data["area_name"], 0, 128, false, false)
	parentArea, _ := plain(data["parent_area_name"], 0, 128, false, false)
	liveTime, _ := plain(data["live_time"], 0, 64, false, false)
	if liveTime == "0000-00-00 00:00:00" {
		liveTime = ""
	}
	desc := ""
	if rawDesc, ok := text(data["description"]); ok {
		cleaned := stripHTMLTags(rawDesc)
		if bounded, ok := boundedText(cleaned, 0, 65536, true); ok {
			desc = bounded
		}
	}
	cover := firstNonEmptyText(data, "user_cover", "keyframe")
	roomKey := strconv.FormatInt(roomID, 10)
	video := domain.Video{
		CreatorID:   uid,
		ID:          domain.VideoID("live:" + roomKey),
		Title:       title,
		Creator:     "直播间 " + roomKey,
		Description: desc,
		Parts:       []domain.Part{{ID: domain.PartID(roomKey), Title: title}},
		Live: &domain.LiveInfo{
			RoomID:         roomID,
			ShortID:        shortID,
			Status:         status,
			Online:         online,
			Attention:      attention,
			AreaName:       area,
			ParentAreaName: parentArea,
			LiveTime:       liveTime,
			IsPortrait:     isPortrait,
		},
	}
	return video, cardImages{cover: cover}, nil
}

func decodeLiveAnchorInfo(body []byte) (name, face string, ok bool) {
	data, ok := dataObject(body)
	if !ok {
		return "", "", false
	}
	info, ok := object(data["info"])
	if !ok {
		return "", "", false
	}
	name, nOK := plain(info["uname"], 1, 256, false, false)
	face, _ = text(info["face"])
	return name, face, nOK
}
