package catalog

import (
	"context"
	"math"
	"net/url"
	"strconv"

	"my-bilibili/internal/adapters/bilibili/transport"
	domain "my-bilibili/internal/catalog"
)

func (c *Client) Creator(parent context.Context, mid int64) (domain.CreatorProfile, error) {
	if mid <= 0 {
		return domain.CreatorProfile{}, domain.Invalid
	}
	if err := c.check(parent); err != nil {
		return domain.CreatorProfile{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	params := url.Values{"mid": {strconv.FormatInt(mid, 10)}}
	info, err := c.scope.JSON(ctx, transport.CreatorInfo, params)
	if err != nil {
		return domain.CreatorProfile{}, err
	}
	stats, err := c.scope.JSON(ctx, transport.CreatorStats, params)
	if err != nil {
		return domain.CreatorProfile{}, err
	}
	var viewer int64
	if c.scope.State().Authenticated {
		viewer, err = c.accountMID(ctx)
		if err != nil {
			return domain.CreatorProfile{}, err
		}
	}
	profile, face, err := decodeCreator(info, stats, mid, viewer != 0 && mid != viewer)
	if err != nil {
		return domain.CreatorProfile{}, err
	}
	profile.Self = mid == viewer
	profile.AvatarID = c.rememberAvatar(face)
	return profile, c.check(ctx)
}

func decodeCreator(info, stats []byte, mid int64, needRelation bool) (domain.CreatorProfile, string, error) {
	data, ok := dataObject(info)
	counts, countsOK := dataObject(stats)
	id, _ := number(data["mid"])
	statsID, _ := number(counts["mid"])
	name, nameOK := plain(data["name"], 1, 256, false, false)
	sign, signOK := plain(data["sign"], 0, 4096, true, false)
	face, _ := text(data["face"])
	followed, known := boolean(data["is_followed"])
	fans, fansOK := number(counts["follower"])
	following, followingOK := number(counts["following"])
	if !ok || !countsOK || id != mid || statsID != mid || !nameOK || !signOK || needRelation && !known ||
		!fansOK || fans < 0 || !followingOK || following < 0 {
		return domain.CreatorProfile{}, "", domain.InvalidResponse
	}
	return domain.CreatorProfile{MID: mid, Name: name, Sign: sign, Followers: fans, Following: following, Followed: needRelation && followed}, face, nil
}

func (c *Client) CreatorVideos(parent context.Context, mid int64, page int) (domain.Page, error) {
	if mid <= 0 || page < 1 || page > domain.CreatorMaxPages {
		return domain.Page{}, domain.Invalid
	}
	if err := c.check(parent); err != nil {
		return domain.Page{}, err
	}
	ctx, finish := c.operation(parent)
	defer finish()
	body, err := c.scope.JSON(ctx, transport.CreatorVideos, url.Values{
		"mid": {strconv.FormatInt(mid, 10)}, "pn": {strconv.Itoa(page)},
	})
	if err != nil {
		return domain.Page{}, err
	}
	result, locations, err := decodeCreatorVideos(body, mid, page)
	if err != nil {
		return domain.Page{}, err
	}
	for i, location := range locations {
		result.Videos[i].CoverID = c.rememberCover(location)
	}
	return result, c.check(ctx)
}

func decodeCreatorVideos(body []byte, mid int64, expected int) (domain.Page, []string, error) {
	data, _ := dataObject(body)
	page, _ := object(data["page"])
	list, _ := object(data["list"])
	pn, _ := number(page["pn"])
	ps, _ := number(page["ps"])
	count, countOK := number(page["count"])
	rows, ok := array(list["vlist"])
	if !ok || pn != int64(expected) || ps != domain.CreatorPageSize || !countOK || count < 0 || count > math.MaxInt32 ||
		len(rows) > domain.CreatorPageSize || len(rows) == 0 && (pn-1)*ps < count {
		return domain.Page{}, nil, domain.InvalidResponse
	}
	result := domain.Page{Number: expected, TotalPages: int((count + ps - 1) / ps), TotalResults: int(count)}
	var covers []string
	for _, raw := range rows {
		row, _ := object(raw)
		owner, _ := number(row["mid"])
		id, _ := text(row["bvid"])
		title, titleOK := plain(row["title"], 1, 512, false, false)
		name, nameOK := plain(row["author"], 1, 256, false, false)
		length, durationOK := durationText(row["length"])
		if owner != mid || !validBV(id) || !titleOK || !nameOK || !durationOK {
			return domain.Page{}, nil, domain.InvalidResponse
		}
		item := domain.Summary{ID: domain.VideoID(id), CreatorID: mid, Creator: name, Title: title, Duration: length}
		item.Views, _ = number(row["play"])
		item.Danmaku, _ = number(row["video_review"])
		item.Published, _ = number(row["created"])
		pic, _ := text(row["pic"])
		covers = append(covers, pic)
		result.Videos = append(result.Videos, item)
	}
	return result, covers, nil
}
