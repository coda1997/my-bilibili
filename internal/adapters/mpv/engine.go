package mpv

import (
	"context"
	"errors"
	"image"
	"maps"
	"math"
	"net/url"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/native"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

const width, height = 640, 360

var cores, renderers, workers atomic.Int64

// Resources counts native objects and their control and render workers.
// Queued opens own no native resources. Their lifetime is tracked by engine.done.
type Resources struct{ Cores, Renderers, Workers int64 }

func Owned() Resources { return Resources{cores.Load(), renderers.Load(), workers.Load()} }

type Opener struct {
	Library  string
	Policy   playback.InputPolicy
	Retiring *Retirements
	loader   func(string) (*nativeAPI, error)
}

func (o Opener) Open(ctx context.Context, in playback.Input) (playback.Engine, error) {
	in.Headers = maps.Clone(in.Headers)
	if ctx == nil {
		return nil, playback.Invalid
	}
	validate := in.Validate
	if o.Policy != nil {
		validate = func() error { return o.Policy.Validate(in) }
	}
	if err := validate(); err != nil {
		return nil, safePolicyError(err)
	}
	if ctx.Err() != nil {
		return nil, contextError(ctx)
	}
	in.Headers = maps.Clone(in.Headers)
	loader := o.loader
	if loader == nil {
		loader = load
	}
	e := &engine{
		commands:      make([]queuedCommand, 0, 32),
		transportWake: make(chan struct{}, 1),
		stop:          make(chan struct{}),
		done:          make(chan struct{}),
		painted:       make(chan struct{}, 1),
		s:             playback.Snapshot{State: playback.Loading, Rate: 1, Volume: 1},
	}
	if o.Retiring != nil {
		if o.Retiring.native == nil {
			o.Retiring.native = make(chan struct{}, 1)
		}
		e.native = o.Retiring.native
	}
	go e.run(ctx, in, o.Library, loader)
	return e, nil
}

type engine struct {
	mu                          sync.RWMutex
	s                           playback.Snapshot
	closed                      bool
	failure                     playback.ErrorCode
	tracks                      Tracks
	once                        sync.Once
	commands                    []queuedCommand
	transportWake               chan struct{}
	pauseRevision, pauseWitness uint64
	pauseConfirmed, wantPaused  bool
	stop                        chan struct{}
	done                        chan struct{}
	native                      chan struct{}

	// Only a successfully presented GPU frame publishes a texture to the UI.
	texture atomic.Pointer[native.Texture]
	painted chan struct{}

	// Software rendering holds framesMu while writing the non-displayed
	// buffer; Draw uses TryLock and keeps the previous bitmap if rendering waits.
	// Bitmap.Update retains its pixels, so the displayed index is never written.
	framesMu         sync.Mutex
	frames           [2]*image.RGBA
	front            int
	pending          bool
	surface          atomic.Pointer[surfaceWake]
	bitmap           *gui.Bitmap // UI thread only
	picturePresented bool        // UI thread only, after an image paints.
}

type queuedCommand struct {
	args          []string
	pauseRevision uint64
	seekID        uint64
}

func PauseSettled(plain playback.Engine) bool {
	e, ok := plain.(*engine)
	if !ok || e == nil {
		return false
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	return !e.closed && e.failure == playback.NoError && e.pauseConfirmed && e.pauseWitness == e.pauseRevision
}

func (e *engine) Snapshot() playback.Snapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.s
}

func (e *engine) Command(c playback.Command) error {
	if err := c.Validate(); err != nil {
		return err
	}
	args := []string{"set", "pause", "yes"}
	switch c.Kind {
	case playback.Play:
		args[2] = "no"
	case playback.Seek:
		args = []string{"seek", strconv.FormatFloat(c.Position.Seconds(), 'f', 9, 64), "absolute+exact"}
	case playback.Volume:
		args = []string{"set", "volume", strconv.FormatFloat(c.Value*100, 'f', -1, 64)}
	case playback.Rate:
		args = []string{"set", "speed", strconv.FormatFloat(c.Value, 'f', -1, 64)}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return playback.IsClosed
	}
	// Adjacent unsent absolute targets supersede one another. Other controls
	// are ordering barriers; already-sent commands retain their reply ownership.
	n := len(e.commands)
	command := queuedCommand{args: args}
	if c.Kind == playback.Seek {
		command.seekID = c.SeekID
	}
	if c.Kind == playback.Seek && n > 0 && e.commands[n-1].args[0] == "seek" {
		e.commands[n-1] = command
		return nil
	}
	if n == 32 {
		return playback.Media
	}
	if c.Kind == playback.Play || c.Kind == playback.Pause {
		e.pauseRevision++
		e.pauseConfirmed = false
		e.wantPaused = c.Kind == playback.Pause
		command.pauseRevision = e.pauseRevision
	}
	e.commands = append(e.commands, command)
	// Wake the existing owner for an idle queue. A wake is only a hint:
	// pending replies, recovery and the FIFO still determine what can run.
	if n == 0 && command.pauseRevision != 0 {
		select {
		case e.transportWake <- struct{}{}:
		default:
		}
	}
	return nil
}

func (e *engine) requestStop() {
	e.once.Do(func() {
		e.mu.Lock()
		e.closed = true
		e.mu.Unlock()
		close(e.stop) // Out of band: a full command queue cannot suppress shutdown.
	})
}

func (e *engine) Close() error {
	e.requestStop()
	<-e.done // Never publish disposal while native objects/workers remain owned.
	e.mu.Lock()
	e.s.State, e.s.Error = playback.Closed, playback.NoError
	e.mu.Unlock()
	// Close and Draw are UI-thread operations. Worker buffer ownership ended.
	e.surface.Store(nil)
	e.clearTexture()
	e.frames, e.bitmap = [2]*image.RGBA{}, nil
	e.picturePresented = false
	return nil
}

func (e *engine) fail(code playback.ErrorCode) {
	e.mu.Lock()
	e.failure = code
	e.mu.Unlock()
}

func (e *engine) stopping(ctx context.Context) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.closed || ctx.Err() != nil
}

func (e *engine) dequeue(ctx context.Context) queuedCommand {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Stop can win while the control owner drains native events.
	if e.closed || ctx.Err() != nil || len(e.commands) == 0 {
		return queuedCommand{}
	}
	command := e.commands[0]
	copy(e.commands, e.commands[1:])
	e.commands[len(e.commands)-1] = queuedCommand{}
	e.commands = e.commands[:len(e.commands)-1]
	return command
}

func (e *engine) run(ctx context.Context, in playback.Input, path string, loader func(string) (*nativeAPI, error)) {
	defer func() {
		e.mu.Lock()
		e.closed = true
		if e.failure != playback.NoError {
			e.s.State, e.s.Error = playback.Failed, e.failure
		}
		e.mu.Unlock()
		close(e.done)
	}()
	// A superseded open can leave the queue even while the previous core is
	// blocked in a native destructor. Only one owner enters the loader.
	if e.native != nil {
		select {
		case e.native <- struct{}{}:
			defer func() { <-e.native }()
		case <-e.stop:
			return
		case <-ctx.Done():
			return
		}
		if e.stopping(ctx) {
			return
		}
	}
	// Count only the admitted owner, through teardown and before the next
	// worker can acquire the native slot.
	workers.Add(1)
	defer workers.Add(-1)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if ctx.Err() != nil {
		e.fail(contextError(ctx))
		return
	}
	a, err := loader(path)
	if err != nil {
		e.fail(playback.Unsupported)
		return
	}
	defer a.unload()
	if ctx.Err() != nil {
		e.fail(contextError(ctx))
		return
	}
	core := a.create()
	if core == 0 {
		e.fail(playback.Media)
		return
	}
	cores.Add(1)
	defer func() { a.destroy(core); cores.Add(-1) }()
	// No user config, scripts, companion media discovery, player IPC or native
	// output window. Remote sessions require an explicit policy at both boundaries.
	demuxerFormat := "mov"
	accessRefs := "no"
	switch in.Format {
	case playback.FormatFLV:
		demuxerFormat = "flv"
	case playback.FormatHLS:
		demuxerFormat = "hls"
		accessRefs = "yes"
	}
	options := [][2]string{{"config", "no"}, {"load-scripts", "no"}, {"ytdl", "no"},
		{"audio-file-auto", "no"}, {"sub-auto", "no"}, {"cover-art-auto", "no"},
		{"autoload-files", "no"}, {"input-default-bindings", "no"}, {"input-vo-keyboard", "no"},
		{"load-unsafe-playlists", "no"}, {"access-references", accessRefs}, {"demuxer-lavf-format", demuxerFormat},
		{"terminal", "no"}, {"msg-level", "all=no"}, {"vo", "libmpv"}, {"hwdec", "auto"}, {"force-window", "no"},
		{"pause", "yes"}, {"idle", "yes"}, {"keep-open", "yes"}, {"network-timeout", "3"},
		{"osd-level", "0"}}
	for _, option := range options {
		result := a.option(core, option[0], option[1])
		// In the pinned minimal build scripting is compiled out, so its disabling
		// options do not exist. Only OPTION_NOT_FOUND for these two switches is
		// equivalent to disabled; every other configuration error is fatal.
		absentScript := result == -5 && (option[0] == "load-scripts" || option[0] == "ytdl")
		if result < 0 && !absentScript {
			e.fail(playback.Media)
			return
		}
	}
	if in.Format == playback.FormatHLS {
		whitelist := "http,https,tls,tcp"
		if usesHTTPS(in) {
			whitelist = "https,tls,tcp"
		}
		// Pass key/value pairs as MPV_FORMAT_NODE_MAP so commas inside
		// protocol_whitelist are not split by mpv's CLI keyvalue parser.
		if a.stringMap(core, "demuxer-lavf-o", [][2]string{{"protocol_whitelist", whitelist}}) < 0 {
			e.fail(playback.Media)
			return
		}
	}
	if ctx.Err() != nil {
		e.fail(contextError(ctx))
		return
	}
	if usesHTTPS(in) && a.option(core, "tls-verify", "yes") < 0 {
		e.fail(playback.Unsupported)
		return
	}
	if !a.transport(core, in) || a.initialize(core) < 0 {
		e.fail(playback.Media)
		return
	}
	properties := []struct {
		name string
		kind int32
	}{{"time-pos", 5}, {"duration", 5}, {"pause", 3}, {"volume", 5}, {"speed", 5}, {"eof-reached", 3}, {"track-list", 6}}
	for i, p := range properties {
		if a.observe(core, uint64(i+1), p.name, p.kind) < 0 {
			e.fail(playback.Media)
			return
		}
	}
	video := videoOutput{worker: e.startRenderer(a, core, true)}
	defer func() {
		e.mu.Lock()
		e.closed = true
		e.mu.Unlock()
		// Keep the render owner servicing frames while vid=no destroys the VO.
		// Sending quit alone does not acknowledge that native video has stopped.
		if video.worker != nil && !a.stopVideo(core, video.worker) {
			e.fail(playback.Media)
		}
		if a.send(core, 0, []string{"quit"}) < 0 {
			e.fail(playback.Media)
		}
		video.worker.close()
	}()
	if video.worker == nil {
		e.fail(playback.Media)
		return
	}
	if e.stopping(ctx) {
		if ctx.Err() != nil {
			e.fail(contextError(ctx))
		}
		return
	}
	source := in.URL
	if source == "" {
		source = in.FilePath
	}
	id := uint64(1)
	if a.send(core, id, []string{"loadfile", source, "replace"}) < 0 {
		e.fail(playback.Media)
		return
	}
	pending, loaded, paused, commanded := id, false, true, false
	var pendingPause, acknowledgedPause uint64
	var pendingSeek, acknowledgedSeek uint64
	ticker := time.NewTicker(playback.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if usesHTTPS(in) {
				e.fail(contextError(ctx))
			}
			return
		case <-e.stop:
			return
		case <-e.transportWake:
			if e.stopping(ctx) || pending != 0 || video.recovering() {
				continue
			}
		case <-ticker.C:
		}
		// No more than 256 immediate event records per poll. Process/copy each
		// numeric payload before the next wait_event invalidates native storage.
		for n := 0; ; n++ {
			p := a.wait(core, 0)
			if p == nil {
				e.fail(playback.Media)
				return
			}
			ev := *(*event)(p)
			if ev.ID == 0 {
				break
			}
			if n == 256 || ev.ID == 24 || ev.ID == 1 {
				e.fail(playback.Media)
				return
			}
			switch ev.ID {
			case 5: // command reply; dependent commands wait for their own ID.
				if ev.Reply == pending {
					if ev.Error < 0 {
						e.fail(playback.Media)
						return
					}
					if pendingPause != 0 {
						acknowledgedPause, pendingPause = pendingPause, 0
					}
					if pendingSeek != 0 {
						acknowledgedSeek, pendingSeek = pendingSeek, 0
					}
					pending = 0
				}
			case 7: // end-file: reason/error are the first two C ints.
				if ev.Data != nil && (*[2]int32)(ev.Data)[0] == 4 {
					e.fail(playback.Media)
					return
				}
			case 8:
				tracks, ok := a.tracks(core)
				// mpv can keep playing video after a failed optional audio-files
				// load. This presentation explicitly requires its external audio.
				if !ok || !tracks.Video || !tracks.validAudio(in) {
					e.fail(playback.Media)
					return
				}
				e.mu.Lock()
				e.tracks = tracks
				e.mu.Unlock()
				loaded = true
			case 17: // MPV_EVENT_VIDEO_RECONFIG, including the initial VO setup.
				if size := a.displaySize(core); size != (image.Point{}) {
					e.mu.Lock()
					e.s.DisplayWidth, e.s.DisplayHeight = size.X, size.Y
					e.mu.Unlock()
				}
			case 22:
				if ev.Data != nil {
					p := *(*property)(ev.Data)
					if p.Data != nil {
						if ev.Reply == 7 && loaded {
							if p.Format != 6 {
								e.fail(playback.Media)
								return
							}
							tracks, ok := selectedTracks((*nodeValue)(p.Data))
							if !ok || !tracks.validAudio(in) || !tracks.Video && video.track == 0 {
								e.fail(playback.Media)
								return
							}
							e.mu.Lock()
							e.tracks = tracks
							e.mu.Unlock()
						} else if ev.Reply != 6 || video.track == 0 {
							// Disabling the only video track can briefly report EOF.
							e.update(ev.Reply, p, &paused, acknowledgedSeek)
						}
					}
				}
			}
		}
		e.mu.Lock()
		if e.failure != playback.NoError {
			e.mu.Unlock()
			return
		}
		if loaded && (in.Live || e.s.Duration > 0) && e.s.State != playback.Ended {
			e.s.State = playback.Playing
			if paused {
				e.s.State = playback.Ready
				if commanded {
					e.s.State = playback.Paused
				}
			}
		}
		e.mu.Unlock()
		if loaded && pending != 1 && pendingPause == 0 {
			e.witnessPause(a, core, acknowledgedPause)
		}
		var command queuedCommand
		if video.recovering() {
			if time.Now().After(video.deadline) {
				e.fail(playback.Media)
				return
			}
			if !loaded || pending != 0 {
				continue
			}
			args, ok := video.next(ctx, e, a, core, in)
			// The old renderer can take time to release. Never re-enable a
			// video that was closed while the control thread joined it.
			if e.stopping(ctx) {
				if ctx.Err() != nil && usesHTTPS(in) {
					e.fail(contextError(ctx))
				}
				return
			}
			if !ok {
				e.fail(playback.Media)
				return
			}
			command.args = args
		} else if pending == 0 {
			command = e.dequeue(ctx)
		}
		if command.args != nil {
			if command.pauseRevision != 0 {
				commanded = true
			}
			id++
			if a.send(core, id, command.args) < 0 {
				e.fail(playback.Media)
				return
			}
			pending, pendingPause, pendingSeek = id, command.pauseRevision, command.seekID
		}
	}
}

func (e *engine) witnessPause(a *nativeAPI, core uintptr, acknowledged uint64) {
	e.mu.RLock()
	check := !e.closed && e.pauseRevision == acknowledged && !e.pauseConfirmed && (acknowledged == 0 || e.wantPaused)
	e.mu.RUnlock()
	if !check {
		return
	}
	if paused := a.paused(core); paused {
		e.mu.Lock()
		if !e.closed && e.pauseRevision == acknowledged {
			e.pauseConfirmed, e.pauseWitness = true, acknowledged
		}
		e.mu.Unlock()
	}
}

func (e *engine) update(id uint64, p property, paused *bool, acknowledgedSeek uint64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if id == 3 && p.Format == 3 {
		*paused = *(*int32)(p.Data) != 0
		if !*paused {
			e.pauseConfirmed = false
		}
	} else if id == 6 && p.Format == 3 && *(*int32)(p.Data) != 0 {
		e.s.State = playback.Ended
	} else if p.Format == 5 {
		value := *(*float64)(p.Data)
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return
		}
		switch id {
		case 1, 2:
			if value > float64(math.MaxInt64)/float64(time.Second) {
				return
			}
			if id == 1 {
				e.s.Position = time.Duration(value * float64(time.Second))
				e.s.SeekID = acknowledgedSeek
			} else {
				e.s.Duration = time.Duration(value * float64(time.Second))
			}
		case 4:
			e.s.Volume = value / 100
		case 5:
			e.s.Rate = value
		}
	}
}

// Match the policy parser's case-insensitive scheme handling. Parsing here is
// only for classification; both private locator strings remain byte-for-byte intact.
func usesHTTPS(in playback.Input) bool {
	for _, raw := range []string{in.URL, in.AudioURL} {
		if u, err := url.Parse(raw); err == nil && u.Scheme == "https" {
			return true
		}
	}
	return false
}

func safePolicyError(err error) playback.ErrorCode {
	var code playback.ErrorCode
	if errors.As(err, &code) {
		switch code {
		case playback.Invalid, playback.Unsupported, playback.Canceled, playback.Timeout, playback.Media, playback.IsClosed:
			return code
		}
	}
	return playback.Invalid
}
func contextError(ctx context.Context) playback.ErrorCode {
	if ctx.Err() == context.DeadlineExceeded {
		return playback.Timeout
	}
	return playback.Canceled
}

// DrawTarget shares the existing buffer/lifetime protocol but labels the actual
// target correctly. It is UI-thread-only and never records a frame.
func DrawTarget(c *gui.Context, plain playback.Engine) {
	DrawTargetSized(c, plain, width, height)
}
