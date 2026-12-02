package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"
	"time"

	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/playback"
)

func TestBrowseReturnUsesRenderedAnchorAndTopLevelFocus(t *testing.T) {
	window := rectangle{X: 168, Y: 98, Width: 952, Height: 662, complete: true}
	card := rectangle{X: 186, Y: 80, Width: 296, Height: 214, complete: true}
	tree := treeResult{Window: 1, Focus: "8", Nodes: []node{
		{ID: "2", Key: browseGridKey, Bounds: window},
		{ID: "3", Key: browseCardKey(1), Bounds: rectangle{X: 186, Y: -380, Width: 296, Height: 214, complete: true}},
		{ID: "8", Key: browseCardKey(7), Bounds: card},
	}}
	mark, err := renderedBrowseViewport(tree)
	if err != nil || mark.offset != -18 || mark.anchor != browseCardKey(7) || !restoredBrowse(mark, mark, browseCardKey(7)) {
		t.Fatal(mark, err)
	}
	tree.Focus = "2"
	wrongFocus, _ := renderedBrowseViewport(tree)
	if restoredBrowse(mark, wrongFocus, browseCardKey(7)) {
		t.Fatal("focused viewport accepted in place of card focus")
	}
	top := tree
	top.Focus = "8"
	top.Nodes[1].Bounds.Y = 116
	top.Nodes[2].Bounds.Y = 350
	incorrect, _ := renderedBrowseViewport(top)
	if restoredBrowse(mark, incorrect, browseCardKey(7)) {
		t.Fatal("focused card accepted with top reset")
	}
}

func browseTestPNG(t *testing.T, part int, moving bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	paint := func(r image.Rectangle, value color.RGBA) {
		draw.Draw(img, r, image.NewUniform(value), image.Point{}, draw.Src)
	}
	paint(img.Bounds(), color.RGBA{A: 255})
	if part == 1 {
		paint(image.Rect(104, 144, 214, 188), color.RGBA{R: 251, G: 114, B: 153, A: 255})
	} else {
		paint(image.Rect(586, 144, 696, 188), color.RGBA{G: 174, B: 236, A: 255})
	}
	if moving {
		paint(image.Rect(300, 240, 450, 320), color.RGBA{R: 235, A: 255})
	}
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestBrowseRequiresBothCorrectMarkerAndChangingFittedPixels(t *testing.T) {
	video := rectangle{X: 80, Y: 120, Width: 640, Height: 360, complete: true}
	content := rectangle{Width: 800, Height: 600, complete: true}
	partOne := browseTestPNG(t, 1, false)
	if _, err := browsePixels(partOne, video, content, 2); err == nil {
		t.Fatal("wrong part marker accepted")
	}
	for part := 1; part <= 2; part++ {
		still, err := browsePixels(browseTestPNG(t, part, false), video, content, part)
		if err != nil {
			t.Fatal(err)
		}
		moving, err := browsePixels(browseTestPNG(t, part, true), video, content, part)
		if err != nil {
			t.Fatal(err)
		}
		o := clientObserved{Navigation: 5, PlaybackPart: part, PlaybackQuality: 1, DesiredPlaying: true,
			VideoTrack: true, AudioTrack: true, PicturePresented: true,
			Resources: mpv.Resources{Cores: 1, Renderers: 1, Workers: 1},
			Playback:  playback.Snapshot{State: playback.Playing, Position: time.Second, Duration: 30 * time.Second, Generation: 1}}
		first := browseFrame{window: 1, media: browseIdentity(5, part, o), part: part, sample: o, picture: still}
		next := first
		next.sample.Playback.Position += time.Second
		if browseMotionConfirmed(first, next) {
			t.Fatal("frozen frame passed with correct marker and an advancing clock")
		}
		next.picture = moving
		if !browseMotionConfirmed(first, next) {
			t.Fatal("moving correct part was rejected")
		}
		next.picture.video.X++
		if browseMotionConfirmed(first, next) {
			t.Fatal("changing fitted bounds passed as motion")
		}
		next.picture = moving
		next.picture.size = moving.size.Mul(2)
		if browseMotionConfirmed(first, next) {
			t.Fatal("changing capture scale passed as motion")
		}
		next.picture = moving
		next.media = browseIdentity(6, part, o)
		if browseMotionConfirmed(first, next) {
			t.Fatal("different BV passed with matching part marker")
		}
		next.media = first.media
		next.sample.Playback.Generation++
		if browseMotionConfirmed(first, next) {
			t.Fatal("different native generation passed")
		}
	}
}

func TestBrowseContinueRejectsStaleCheckpointAndWrongPart(t *testing.T) {
	before := clientObserved{Navigation: 5, PlaybackPart: 2, PlaybackQuality: 1, DesiredPlaying: true,
		VideoTrack: true, AudioTrack: true, PicturePresented: true,
		Resources: mpv.Resources{Cores: 1, Renderers: 1, Workers: 1},
		Playback:  playback.Snapshot{State: playback.Playing, Position: 8 * time.Second, Duration: 30 * time.Second, Generation: 2}}
	resumed := before
	resumed.Navigation = 8
	resumed.Playback.Generation = 1
	resumed.Playback.Position += 200 * time.Millisecond
	if !browseResumedNearBack(before, resumed) {
		t.Fatal("same part near the Back checkpoint was rejected")
	}
	resumed.Playback.Position = 4 * time.Second
	if browseResumedNearBack(before, resumed) {
		t.Fatal("earlier temporary History position passed as the Back checkpoint")
	}
	resumed.Playback.Position = before.Playback.Position
	resumed.PlaybackPart = 1
	if browseResumedNearBack(before, resumed) {
		t.Fatal("wrong part passed with the correct position")
	}
}

func TestBrowseBackDrainRejectsRetainedEngineAndOldWorkers(t *testing.T) {
	drained := clientObserved{Navigation: 4, Authenticated: true, Playback: playback.Snapshot{State: playback.Closed}}
	if !browseDrained(drained, 4) {
		t.Fatal("clean Back rejected")
	}
	for _, invalid := range []func(*clientObserved){
		func(o *clientObserved) { o.Resources.Cores = 1 },
		func(o *clientObserved) { o.SourceActive = 1 },
		func(o *clientObserved) { o.DanmakuActiveRequests = 1 },
		func(o *clientObserved) { o.AudioTrack = true },
		func(o *clientObserved) { o.Navigation++ },
	} {
		sample := drained
		invalid(&sample)
		if browseDrained(sample, 4) {
			t.Fatal("partial or wrong-navigation drain accepted")
		}
	}
}
