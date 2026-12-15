package mpv

import (
	"context"
	"strconv"
	"time"
	"unsafe"

	"my-bilibili/internal/playback"
)

// Owned by the control thread. A failed GL renderer continues draining frames
// until vid=no has torn down the video output. The core, audio and command
// queue live through the switch to software.
type videoOutput struct {
	worker   *renderWorker
	deadline time.Time
	track    int64
}

func (v *videoOutput) recovering() bool {
	if v.deadline.IsZero() && v.worker.fallback.Load() {
		v.deadline = time.Now().Add(3 * time.Second)
	}
	return !v.deadline.IsZero()
}

// next runs only after the previous asynchronous command has succeeded. Let
// the normal event pump deliver replies so cancel and Close still take priority.
func (v *videoOutput) next(ctx context.Context, e *engine, a *nativeAPI, core uintptr, in playback.Input) ([]string, bool) {
	if v.track == 0 {
		if a.getProperty(core, "vid", 4, unsafe.Pointer(&v.track)) < 0 || v.track <= 0 {
			return nil, false
		}
		return []string{"set", "vid", "no"}, true
	}
	if v.worker.fallback.Load() {
		tracks, ok := a.tracks(core)
		if !ok || tracks.Video || !tracks.validAudio(in) {
			return nil, false
		}
		v.worker.close()
		v.worker = nil
		if e.stopping(ctx) {
			return nil, true
		}
		v.worker = e.startRenderer(a, core, false)
		if v.worker == nil {
			return nil, false
		}
		return []string{"set", "vid", strconv.FormatInt(v.track, 10)}, true
	}
	if !v.worker.hasFrame.Load() {
		return nil, true
	}
	tracks, ok := a.tracks(core)
	var id int64
	if !ok || !tracks.Video || !tracks.validAudio(in) || a.getProperty(core, "vid", 4, unsafe.Pointer(&id)) < 0 || id != v.track {
		return nil, false
	}
	var eof int32
	if a.getProperty(core, "eof-reached", 3, unsafe.Pointer(&eof)) < 0 {
		return nil, false
	}
	e.mu.Lock()
	e.tracks = tracks
	if eof != 0 {
		e.s.State = playback.Ended
	}
	e.mu.Unlock()
	v.track, v.deadline = 0, time.Time{}
	return nil, true
}
