//go:build e2e

package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/history"
)

const browseCards = 18

func browseFeed() []catalog.Summary {
	cards := make([]catalog.Summary, 0, browseCards)
	for number := 1; number <= browseCards; number++ {
		cards = append(cards, catalog.Summary{ID: catalog.VideoID(syntheticBV(number)), Title: fmt.Sprintf("原创测试视频 %02d", number),
			Creator: "测试 UP 主", CoverID: "browse:" + strconv.Itoa(number), Duration: 30 * time.Second})
	}
	return cards
}

func syntheticPart(cid string, limit int) (catalog.PartID, bool) {
	value, err := strconv.Atoi(cid)
	if err != nil || strconv.Itoa(value) != cid {
		return "", false
	}
	number, part := value/100, value%100
	if number < 1 || number > limit || part != 1 && (part != 2 || number == browseCards) {
		return "", false
	}
	return catalog.PartID("part-" + strconv.Itoa(part)), true
}

type browseCoverSource struct {
	scope *transport.Scope
	next  catalog.CoverSource
}

func (s browseCoverSource) Cover(ctx context.Context, id string) (catalog.Cover, error) {
	if ctx.Err() != nil || s.scope.Context().Err() != nil {
		return catalog.Cover{}, catalog.Canceled
	}
	text, matched := strings.CutPrefix(id, "browse:")
	if !matched {
		return s.next.Cover(ctx, id)
	}
	index, err := strconv.Atoi(text)
	if err != nil || index < 1 || index > browseCards || strconv.Itoa(index) != text {
		return catalog.Cover{}, catalog.Invalid
	}
	const width, height = 160, 90
	pixels := make([]byte, width*height*4)
	for offset := 0; offset < len(pixels); offset += 4 {
		column, row := offset/4%width, offset/4/width
		pixels[offset] = uint8(35 + (index*24+column/2)%180)
		pixels[offset+1] = uint8(35 + (index*16+row)%180)
		pixels[offset+2] = uint8(35 + (index*32+(column+row)/2)%180)
		pixels[offset+3] = 255
	}
	return catalog.Cover{Width: width, Height: height, RGBA: pixels}, nil
}

type browseHistory struct {
	active  bool
	records []history.Record
}

func (s *browseHistory) Acquire() error {
	if s.active {
		return history.InUse
	}
	s.active = true
	return nil
}

func (s *browseHistory) Load() ([]history.Record, error) {
	if !s.active {
		return nil, history.Closed
	}
	return slices.Clone(s.records), nil
}

func (s *browseHistory) Save(records []history.Record) error {
	if !s.active {
		return history.Closed
	}
	s.records = slices.Clone(records)
	return nil
}

func (s *browseHistory) Close() error {
	s.active = false
	return nil
}
