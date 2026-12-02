package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"
)

type browseFrame struct {
	window  int
	media   string
	part    int
	sample  clientObserved
	picture browsePicture
}

type browsePicture struct {
	video, content rectangle
	size           image.Point
	pixels         [sha256.Size]byte
}

func browseMotionConfirmed(first, next browseFrame) bool {
	prior, current := first.picture, next.picture
	return first.window > 0 && first.window == next.window && first.media != "" && first.media == next.media &&
		first.part == next.part && first.part == first.sample.PlaybackPart && next.part == next.sample.PlaybackPart &&
		prior.video == current.video && prior.content == current.content && prior.size == current.size &&
		clientProgressed(first.sample, next.sample) && prior.pixels != current.pixels
}

func browsePixels(data []byte, video, content rectangle, part int) (browsePicture, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || len(data) > 4<<20 || cfg.Width < 320 || cfg.Height < 180 || cfg.Width > 8192 || cfg.Height > 8192 ||
		!video.complete || !content.complete || video.Width < 160 || video.Height < 90 || content.Width < 1 || content.Height < 1 ||
		math.Abs(video.Width/video.Height-16.0/9) > .02 || part < 1 || part > 2 {
		return browsePicture{}, errors.New("invalid fitted-video capture geometry")
	}
	sx, sy := float64(cfg.Width)/content.Width, float64(cfg.Height)/content.Height
	bounds := image.Rect(int(video.X*sx), int(video.Y*sy), int((video.X+video.Width)*sx), int((video.Y+video.Height)*sy))
	if math.Abs(sx-sy) > .05 || !bounds.In(image.Rect(0, 0, cfg.Width, cfg.Height)) || bounds.Empty() {
		return browsePicture{}, errors.New("fitted video is outside the native capture")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return browsePicture{}, errors.New("invalid native video pixels")
	}
	rgb := func(nx, ny int) [3]byte {
		red, green, blue, _ := img.At(bounds.Min.X+nx*bounds.Dx()/640, bounds.Min.Y+ny*bounds.Dy()/360).RGBA()
		return [3]byte{byte(red >> 8), byte(green >> 8), byte(blue >> 8)}
	}
	left, want := 42, [3]byte{251, 114, 153}
	if part == 2 {
		left, want = 524, [3]byte{0, 174, 236}
	}
	matches, samples := 0, 0
	for y := 32; y < 59; y += 3 {
		for x := left; x < left+74; x += 4 {
			got := rgb(x, y)
			if math.Abs(float64(got[0])-float64(want[0])) <= 32 && math.Abs(float64(got[1])-float64(want[1])) <= 32 &&
				math.Abs(float64(got[2])-float64(want[2])) <= 32 {
				matches++
			}
			samples++
		}
	}
	if matches*10 < samples*9 {
		return browsePicture{}, errors.New("expected part marker absent from the fitted video")
	}
	pixels := make([]byte, 0, 3*80*60)
	for y := 80; y < 282; y += 4 {
		for x := 40; x < 600; x += 6 {
			sample := rgb(x, y)
			pixels = append(pixels, sample[:]...)
		}
	}
	return browsePicture{video: video, content: content, size: image.Pt(cfg.Width, cfg.Height), pixels: sha256.Sum256(pixels)}, nil
}

func (c *client) browseCapture(ctx context.Context, dir, name string, w window, card, part int) (browseFrame, error) {
	const fitted = "target-video"
	tree, err := c.browseTreeUntil(ctx, func(tree treeResult) bool {
		o, readErr := clientObservation(tree.Nodes)
		_, targetErr := uniqueNode(tree.Nodes, fitted)
		_, controlsErr := uniqueNode(tree.Nodes, "play-toggle")
		return readErr == nil && targetErr == nil && controlsErr != nil && o.VisibleComments == 0 &&
			clientPlaying(o) && matchesBrowseMedia(tree, card, part, o)
	})
	if err != nil {
		return browseFrame{}, err
	}
	o, err := clientObservation(tree.Nodes)
	if err != nil {
		return browseFrame{}, err
	}
	target, err := uniqueNode(tree.Nodes, fitted)
	if err != nil {
		return browseFrame{}, err
	}
	owner, err := c.identify(ctx)
	if err != nil || owner.ID != w.ID || !sameRectangle(owner.ContentBounds, w.ContentBounds) {
		return browseFrame{}, errors.New("video capture changed window identity or size")
	}
	var capture struct{ PNG []byte }
	if err = c.call(ctx, "capture", map[string]any{"window": c.window}, &capture); err != nil {
		return browseFrame{}, err
	}
	picture, err := browsePixels(capture.PNG, target.Bounds, owner.ContentBounds, part)
	if err != nil {
		return browseFrame{}, err
	}
	after, err := c.renderedTree(ctx)
	if err != nil {
		return browseFrame{}, err
	}
	fresh, err := clientObservation(after.Nodes)
	_, controlsErr := uniqueNode(after.Nodes, "play-toggle")
	freshTarget, targetErr := uniqueNode(after.Nodes, fitted)
	if err != nil || targetErr != nil || after.Window != tree.Window || controlsErr == nil || !sameRectangle(freshTarget.Bounds, target.Bounds) ||
		!clientPlaying(fresh) || fresh.VisibleComments != 0 || !matchesBrowseMedia(after, card, part, o) || fresh.Playback.Generation != o.Playback.Generation {
		return browseFrame{}, errors.New("capture straddled a different player or visible overlay")
	}
	if err = os.WriteFile(filepath.Join(dir, name), capture.PNG, 0600); err != nil {
		return browseFrame{}, errors.New("native browse capture could not be saved")
	}
	return browseFrame{window: owner.ID, media: browseIdentity(card, part, o), part: part, sample: o, picture: picture}, nil
}

func (c *client) browseMotion(ctx context.Context, dir, name string, w window, card, part int) (clientObserved, error) {
	if err := c.input(ctx, map[string]any{"type": "pointerMove", "x": 12, "y": 2}); err != nil {
		return clientObserved{}, err
	}
	first, err := c.browseCapture(ctx, dir, name+"-a.png", w, card, part)
	if err != nil {
		return first.sample, fmt.Errorf("first fitted capture: %w", err)
	}
	if _, err = c.clientProgress(ctx, first.sample); err != nil {
		return first.sample, err
	}
	if err = wait(ctx, 50*time.Millisecond); err != nil {
		return first.sample, err
	}
	next, err := c.browseCapture(ctx, dir, name+"-b.png", w, card, part)
	if err != nil {
		return next.sample, fmt.Errorf("second fitted capture: %w", err)
	}
	if !browseMotionConfirmed(first, next) {
		return next.sample, errors.New("fitted pixels did not change with advancing time at stable geometry in the same part and engine")
	}
	return next.sample, nil
}
