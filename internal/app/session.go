package app

import (
	"context"
	"errors"
	"maps"
	"time"

	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
)

// Session owns application intent on the same UI thread as its Controller.
// The source worker only produces results; Tick accepts them on this thread.
// Construction and State perform no source or playback operations.
type Session struct {
	source      Source
	controller  *playback.Controller
	options     Options
	video       catalog.Video
	detailPhase DetailPhase
	detailError catalog.Code
	ctx         context.Context
	cancel      context.CancelFunc
	started     bool
	closed      bool

	requests         chan sourceRequest
	results          chan sourceResult
	done             chan struct{}
	pending          *sourceAttempt
	sourceGeneration uint64
	requestContext   func(context.Context, time.Duration) (context.Context, context.CancelFunc)

	selected, playback  catalog.PartID
	selectionError      catalog.Code
	selectionRetry      catalog.PartID
	selectionIntent     bool
	selectionPurpose    sourcePurpose
	selectionQuality    QualityID
	selectionStartAt    time.Duration
	selectionNewWatch   bool
	playbackRetryError  catalog.Code
	selectedQuality     QualityID
	playbackQuality     QualityID
	qualities           []Quality
	selectedLine        LineID
	playbackLine        LineID
	lines               []StreamLine
	selectionLine       LineID
	reconnect           liveReconnectState
	input               playback.Input
	expiresAt           time.Time
	hasInput            bool
	refreshOnRetry      bool
	watchSequence       uint64
	seekSequence        uint64
	seekID              uint64
	seekGeneration      uint64
	seekTarget          time.Duration
	seekSubmitted       time.Time
	resume              resumeState
	intent, retryIntent bool
	initializing        bool
	settingsSent        bool
	generation          uint64
	settings            PlaybackSettings
	edits               PreferenceEdits
	completion          completion
	now                 func() time.Time
}

var _ Player = (*Session)(nil)

// New validates dependencies without invoking Source or starting a worker.
// Start supplies the lifetime context for both source work and playback.
func New(source Source, controller *playback.Controller) (*Session, error) {
	return NewWithOptions(source, controller, Options{})
}

func NewWithOptions(source Source, controller *playback.Controller, options Options) (*Session, error) {
	if source == nil || controller == nil || options.InitialPage < 0 ||
		options.InitialPart != "" && options.InitialPage != 0 || options.StartAt < 0 || options.StartAt > 7*24*time.Hour {
		return nil, playback.Invalid
	}
	settings := options.Settings
	if settings == (PlaybackSettings{}) {
		settings = DefaultPreferences().Playback
	}
	if err := settings.Validate(); err != nil {
		return nil, err
	}
	return &Session{
		source: source, controller: controller, options: options, detailPhase: DetailInitial,
		requests: make(chan sourceRequest, 1), results: make(chan sourceResult, 1), done: make(chan struct{}),
		requestContext: context.WithTimeout, now: time.Now, settings: settings,
	}, nil
}

func safeError(err error) playback.ErrorCode {
	if errors.Is(err, context.DeadlineExceeded) {
		return playback.Timeout
	}
	if errors.Is(err, context.Canceled) {
		return playback.Canceled
	}
	var code playback.ErrorCode
	if errors.As(err, &code) {
		switch code {
		case playback.Invalid, playback.Unsupported, playback.Canceled, playback.Timeout, playback.Media, playback.IsClosed:
			return code
		}
	}
	return playback.Media
}

func safeContentError(err error) catalog.Code {
	if errors.Is(err, context.DeadlineExceeded) {
		return catalog.Timeout
	}
	if errors.Is(err, context.Canceled) {
		return catalog.Canceled
	}
	var content catalog.Code
	if errors.As(err, &content) {
		switch content {
		case catalog.Invalid, catalog.Unsupported, catalog.Canceled, catalog.Timeout, catalog.Network,
			catalog.InvalidResponse, catalog.Unavailable, catalog.Restricted, catalog.LoginRequired,
			catalog.SessionExpired, catalog.VerificationRequired, catalog.RateLimited,
			catalog.ServiceUnavailable, catalog.QualityUnavailable,
			catalog.LiveOfflineCode, catalog.LiveRoundCode, catalog.Closed:
			return content
		}
	}
	var native playback.ErrorCode
	if errors.As(err, &native) {
		switch native {
		case playback.Invalid:
			return catalog.Invalid
		case playback.Unsupported:
			return catalog.Unsupported
		case playback.Canceled:
			return catalog.Canceled
		case playback.Timeout:
			return catalog.Timeout
		case playback.Media:
			return catalog.Unavailable
		case playback.IsClosed:
			return catalog.Closed
		}
	}
	return catalog.Unavailable
}

func (s *Session) State() State {
	reconnecting := s.reconnect.attempt > 0 && !s.reconnect.exhausted &&
		(!s.reconnect.nextAt.IsZero() || s.pending != nil && s.pending.request.purpose == playbackRequest)
	rate := s.settings.Rate
	if s.video.IsLive() {
		rate = 1
	}
	state := State{DetailPhase: s.detailPhase, DetailError: s.detailError, Video: cloneVideo(s.video),
		SelectedPart: s.selected, PlaybackPart: s.playback, SelectionError: s.selectionError,
		PlaybackRetryError: s.playbackRetryError, Playback: s.controller.Snapshot(),
		SelectedQuality: s.selectedQuality, PlaybackQuality: s.playbackQuality, Qualities: cloneQualities(s.qualities),
		SelectedLine: s.selectedLine, PlaybackLine: s.playbackLine, Lines: cloneLines(s.lines),
		Reconnecting: reconnecting, ReconnectAttempt: s.reconnect.attempt, ReconnectExhausted: s.reconnect.exhausted,
		Resuming: s.resume.active, ResumeError: s.resume.err, WatchSequence: s.watchSequence,
		Seeking: s.seekGeneration != 0, SeekSequence: s.seekSequence,
		Modes: s.settings.Modes, AwaitingNextVideo: s.completion == nextVideo,
		DesiredPlaying: s.intent, Volume: s.settings.level(), Rate: rate}
	if s.pending != nil && s.pending.request.purpose != detailRequest {
		state.ResolvingPart, state.DesiredPlaying = s.pending.request.part, s.pending.intent
	}
	if s.closed {
		select {
		case <-s.done:
		default:
			state.Closing = true
		}
	}
	return state
}

// Engine exposes the original engine to composition, never through Player.
func (s *Session) Engine() playback.Engine { return s.controller.Engine() }

// Done signals source-worker termination. Receiving from it is safe off the
// UI thread; it neither disposes playback nor requests window destruction.
func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) Start(ctx context.Context) error {
	if s.closed {
		return playback.IsClosed
	}
	if ctx == nil {
		return playback.Invalid
	}
	if s.started {
		return s.active()
	}
	s.started = true
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.loadDetail()
	go runSource(s.ctx, s.source, s.requests, s.results, s.done)
	return nil
}

func (s *Session) active() error {
	if s.closed {
		return playback.IsClosed
	}
	if !s.started {
		return playback.Invalid
	}
	s.Tick()
	if s.closed {
		return playback.IsClosed
	}
	return nil
}

func (s *Session) detailReady() error {
	if err := s.active(); err != nil {
		return err
	}
	if s.detailPhase != DetailReady {
		return playback.Invalid
	}
	return nil
}

func (s *Session) RetryDetail() error {
	if err := s.active(); err != nil {
		return err
	}
	if s.detailPhase != DetailFailed {
		return playback.Invalid
	}
	s.loadDetail()
	return nil
}

func (s *Session) loadDetail() {
	s.detailPhase, s.detailError = DetailLoading, catalog.None
	s.submit(detailRequest, "", false)
}

// retireRequest also removes queued work. The worker keeps ownership of an
// in-flight call until it returns, even if cancellation is not cooperative.
func (s *Session) retireRequest() {
	s.sourceGeneration++
	if s.pending != nil {
		s.pending.cancel()
		s.pending = nil
	}
	select {
	case <-s.requests:
	default:
	}
}

func (s *Session) submit(purpose sourcePurpose, part catalog.PartID, intent bool) {
	s.submitTarget(purpose, ResolveRequest{Part: part}, intent, 0, false)
}

func (s *Session) submitTarget(purpose sourcePurpose, target ResolveRequest, intent bool, startAt time.Duration, newWatch bool) {
	s.completion = stop
	s.retireRequest()
	if purpose == selectionRequest && !s.video.IsLive() {
		target.Quality = s.settings.Quality
	}
	ctx, cancel := s.requestContext(s.ctx, sourceTimeout)
	request := sourceRequest{generation: s.sourceGeneration, purpose: purpose, part: target.Part, quality: target.Quality, line: target.Line, ctx: ctx}
	s.pending = &sourceAttempt{request: request, cancel: cancel, intent: intent, startAt: startAt, newWatch: newWatch}
	// There is one UI-thread producer. retireRequest emptied this capacity-one
	// mailbox, and the worker can only remove from it. Submission cannot wait.
	s.requests <- request
}

func (s *Session) partIndex(id catalog.PartID) int {
	for i, part := range s.video.Parts {
		if part.ID == id {
			return i
		}
	}
	return -1
}

func (s *Session) SelectPart(id catalog.PartID) error {
	if err := s.detailReady(); err != nil {
		return err
	}
	if s.partIndex(id) < 0 {
		return playback.Invalid
	}
	s.options.InitialPart, s.options.InitialPage, s.options.StartAt = "", 0, 0
	wasResuming := s.resume.active || s.resume.err != catalog.None
	s.resume = resumeState{}
	s.selected = id
	s.selectionError, s.selectionRetry = catalog.None, ""
	if s.pending != nil && s.pending.request.part == id && s.pending.request.purpose == selectionRequest {
		s.pending.intent = true
		s.pending.startAt, s.pending.newWatch = 0, true
		return nil
	}
	// Invalidate B before any accepted-A fast path, including a no-op/resume
	// which does not advance the native playback generation.
	s.retireRequest()
	if id == s.playback && s.hasInput {
		s.selectedQuality = s.playbackQuality
		if wasResuming {
			return s.reopen(true, true, true)
		}
		switch s.controller.Snapshot().State {
		case playback.Loading, playback.Playing, playback.Ready, playback.Paused:
			err := s.playAccepted(true)
			if err == nil {
				s.startWatch()
			}
			return err
		case playback.Ended, playback.Failed:
			return s.reopen(true, true, true)
		}
	}
	s.selectPart(id, true)
	return nil
}

func (s *Session) selectPart(id catalog.PartID, intent bool) {
	s.selected = id
	s.selectedQuality = ""
	s.selectionError, s.selectionRetry = catalog.None, ""
	s.submitTarget(selectionRequest, ResolveRequest{Part: id}, intent, 0, true)
}

// usable reports whether an input with this expiry may still be opened.
func (s *Session) usable(expiresAt time.Time) bool {
	return expiresAt.IsZero() || s.now().Before(expiresAt.Add(-ResolutionMargin))
}

// reopen targets accepted playback. A different selected part's failure and
// retry intent remain intact, including while an expired input is refreshed.
func (s *Session) reopen(intent, newWatch, fromZero bool) error {
	s.playbackRetryError = catalog.None
	if s.playback == s.selected {
		s.selectionError, s.selectionRetry = catalog.None, ""
	}
	startAt := s.ReplacementPosition()
	if fromZero || s.video.IsLive() {
		startAt = 0
	}
	if s.usable(s.expiresAt) && !s.refreshOnRetry {
		err := s.open(s.playback, s.input, s.expiresAt, intent, startAt, newWatch)
		if err != nil && !s.closed && s.playback != s.selected {
			s.playbackRetryError = safeContentError(err)
		}
		return err
	}
	s.submitTarget(playbackRequest, ResolveRequest{Part: s.playback, Quality: s.playbackQuality, Line: s.playbackLine}, intent, startAt, newWatch)
	return nil
}

func (s *Session) startWatch() {
	s.watchSequence++
	s.seekSequence, s.seekGeneration = 0, 0
}

func (s *Session) open(id catalog.PartID, in playback.Input, expiresAt time.Time, intent bool, startAt time.Duration, newWatch bool) error {
	s.completion = stop
	if s.closed {
		return playback.IsClosed
	}
	if err := sourceContextError(s.ctx); err != nil {
		s.cancelSession(safeError(err))
		return safeError(err)
	}
	if !s.usable(expiresAt) {
		return playback.Media
	}
	in.Headers = maps.Clone(in.Headers)
	before := s.controller.Snapshot().Generation
	// The completed request's context is canceled by result consumption. The
	// native engine must instead inherit the whole session lifetime.
	err := s.controller.Open(s.ctx, in)
	after := s.controller.Snapshot()
	if after.Generation != before {
		s.playback, s.input, s.expiresAt, s.hasInput = id, in, expiresAt, true
		s.intent, s.retryIntent = intent, intent
		s.generation, s.initializing = after.Generation, true
		s.settingsSent = false
		s.resume = resumeState{generation: after.Generation, target: startAt, active: startAt > 0, readyDeadline: s.now().Add(10 * time.Second)}
		if newWatch || s.watchSequence == 0 {
			s.startWatch()
		}
		s.playbackRetryError = catalog.None
		s.observeTerminal(after)
	}
	if err != nil {
		return safeError(err)
	}
	return nil
}

func (s *Session) NextPart() error {
	if err := s.detailReady(); err != nil {
		return err
	}
	if s.video.IsLive() {
		return nil
	}
	i := s.partIndex(s.selected)
	if i == len(s.video.Parts)-1 {
		return nil
	}
	return s.SelectPart(s.video.Parts[i+1].ID)
}

func (s *Session) RetrySelection() error {
	if err := s.detailReady(); err != nil {
		return err
	}
	if s.pending != nil {
		if s.pending.request.part == s.selected && s.selectionRetry == "" {
			return nil
		}
		return playback.Invalid
	}
	if s.selectionRetry == "" {
		return playback.Invalid
	}
	if s.selectionPurpose == qualityRequest && !s.video.IsLive() && s.controller.Snapshot().State == playback.Ended {
		return playback.Invalid
	}
	s.selectionError = catalog.None
	s.submitTarget(s.selectionPurpose, ResolveRequest{Part: s.selectionRetry, Quality: s.selectionQuality, Line: s.selectionLine}, s.selectionIntent, s.selectionStartAt, s.selectionNewWatch)
	s.selectionRetry = ""
	return nil
}

func (s *Session) RetryPlayback() error {
	if err := s.detailReady(); err != nil {
		return err
	}
	if !s.hasInput {
		return playback.Invalid
	}
	if s.pending != nil {
		if s.pending.request.part == s.playback {
			return nil
		}
		return playback.Invalid
	}
	s.playbackRetryError = catalog.None
	if s.controller.Snapshot().State == playback.Loading {
		return nil
	}
	if s.video.IsLive() {
		s.clearReconnect()
		return s.reopen(true, false, true)
	}
	return s.reopen(s.retryIntent, false, false)
}

func (s *Session) Play() error  { return s.play(true) }
func (s *Session) Pause() error { return s.play(false) }

func (s *Session) play(intent bool) error {
	if err := s.detailReady(); err != nil {
		return err
	}
	return s.setPlaying(intent)
}

func (s *Session) setPlaying(intent bool) error {
	state := s.controller.Snapshot().State
	if !intent && s.completion != stop {
		s.completion = stop
		return nil
	}
	if s.pending != nil {
		s.pending.intent = intent
		// Do not replay an old ended/failed engine over a pending target, or
		// issue commands before the first native engine has been opened.
		if state != playback.Loading && state != playback.Ready && state != playback.Paused && state != playback.Playing {
			return nil
		}
	} else if state == playback.Ended && intent {
		return s.reopen(true, true, true)
	}
	return s.playAccepted(intent)
}

func (s *Session) playAccepted(intent bool) error {
	state := s.controller.Snapshot().State
	if state != playback.Loading && state != playback.Ready && state != playback.Paused && state != playback.Playing {
		return playback.Invalid
	}
	if s.resume.err != catalog.None {
		return playback.Invalid
	}
	alreadyRequested := s.intent == intent
	s.intent, s.retryIntent = intent, intent
	// Native snapshots can lag commands. Suppression follows accepted intent,
	// never the separate intent of the part which is still resolving.
	if state == playback.Loading || s.resume.active || alreadyRequested {
		return nil
	}
	kind := playback.Pause
	if intent {
		kind = playback.Play
	}
	return s.command(playback.Command{Kind: kind})
}

func (s *Session) Toggle() error {
	if err := s.detailReady(); err != nil {
		return err
	}
	if s.completion != stop {
		s.completion = stop
		return nil
	}
	if s.pending != nil {
		return s.setPlaying(!s.pending.intent)
	}
	if s.controller.Snapshot().State == playback.Ended {
		return s.reopen(true, true, true)
	}
	return s.setPlaying(!s.intent)
}

func (s *Session) Seek(position time.Duration) error {
	if err := s.detailReady(); err != nil {
		return err
	}
	if s.video.IsLive() {
		return playback.Unsupported
	}
	state := s.controller.Snapshot()
	if s.completion == nextVideo && position >= 0 && state.Duration > 0 {
		s.submitTarget(playbackRequest, ResolveRequest{Part: s.playback, Quality: s.playbackQuality}, true, position, true)
		return nil
	}
	if s.resume.active || s.resume.err != catalog.None || position < 0 || state.Duration <= 0 || (state.State != playback.Ready && state.State != playback.Paused && state.State != playback.Playing) {
		return playback.Invalid
	}
	s.seekID++
	if err := s.command(playback.Command{Kind: playback.Seek, Position: position, SeekID: s.seekID}); err != nil {
		return err
	}
	s.seekGeneration, s.seekTarget, s.seekSubmitted = state.Generation, min(position, state.Duration), s.now()
	return nil
}

func (s *Session) observeSeek(state playback.Snapshot) {
	if s.seekGeneration == 0 {
		return
	}
	elapsed := s.now().Sub(s.seekSubmitted)
	if state.Generation != s.seekGeneration || elapsed >= 5*time.Second ||
		state.State == playback.Failed || state.State == playback.Ended || state.State == playback.Closed {
		s.seekGeneration = 0
		return
	}
	// A nearby position can belong to a superseded or still queued seek.
	delta := state.Position - s.seekTarget
	if state.SeekID == s.seekID && delta >= -250*time.Millisecond && delta <= 250*time.Millisecond {
		s.seekGeneration = 0
		s.seekSequence++
	}
}

func (s *Session) SetVolume(volume float64) error {
	return s.setting(playback.Command{Kind: playback.Volume, Value: volume})
}

func (s *Session) SetRate(rate float64) error {
	if s.video.IsLive() {
		return playback.Unsupported
	}
	return s.setting(playback.Command{Kind: playback.Rate, Value: rate})
}

func (s *Session) setting(cmd playback.Command) error {
	if err := s.active(); err != nil {
		return err
	}
	if err := cmd.Validate(); err != nil {
		return err
	}
	if cmd.Kind == playback.Volume {
		s.edits |= EditedAudio
		s.settings.Muted = cmd.Value == 0
		if cmd.Value > 0 {
			s.settings.Volume = cmd.Value
		}
	} else {
		s.edits |= EditedRate
		s.settings.Rate = cmd.Value
	}
	if !s.controller.CanConfigure() {
		return nil
	}
	return s.command(cmd)
}

func (s *Session) ToggleMute() error {
	volume := 0.0
	if s.settings.Muted {
		volume = s.settings.Volume
	}
	return s.SetVolume(volume)
}

func (s *Session) command(cmd playback.Command) error {
	if err := s.controller.Command(cmd); err != nil {
		s.intent, s.initializing = false, false
		s.observeTerminal(s.controller.Snapshot())
		return safeError(err)
	}
	return nil
}

func (s *Session) observeTerminal(state playback.Snapshot) {
	if state.State != playback.Ended {
		s.completion = stop
	}
	switch state.State {
	case playback.Failed:
		if s.resume.active {
			s.resume.active, s.resume.err = false, safeContentError(state.Error)
		}
		s.intent, s.initializing = false, false
		if s.video.IsLive() {
			s.scheduleLiveReconnect(state.Generation)
		}
	case playback.Ended:
		if s.video.IsLive() {
			s.resume = resumeState{}
			s.intent, s.retryIntent, s.initializing = false, false, false
			s.scheduleLiveReconnect(state.Generation)
			return
		}
		if s.intent {
			s.completion = s.onEnd()
		}
		if s.pending != nil && s.pending.request.purpose == qualityRequest {
			s.retireRequest()
			s.selectedQuality = s.playbackQuality
			s.selectionError, s.selectionRetry = catalog.None, ""
		}
		s.resume = resumeState{}
		s.intent, s.retryIntent, s.initializing = false, false, false
	case playback.Closed:
		s.stopSource()
		if s.controller.Engine() != nil {
			_ = s.controller.Close()
		}
	}
}

// failAttempt attributes failure to the requested target, not the old native
// engine. A playback refresh must not erase a different selection's failure.
func (s *Session) failAttempt(attempt *sourceAttempt, code catalog.Code) {
	switch attempt.request.purpose {
	case detailRequest:
		s.detailPhase, s.detailError = DetailFailed, code
	case playbackRequest:
		if attempt.request.part != s.selected {
			s.playbackRetryError = code
			return
		}
		fallthrough
	case selectionRequest, qualityRequest:
		s.selectionError = code
		s.selectionRetry, s.selectionIntent = attempt.request.part, attempt.intent
		s.selectionPurpose, s.selectionQuality, s.selectionLine = attempt.request.purpose, attempt.request.quality, attempt.request.line
		s.selectionStartAt, s.selectionNewWatch = attempt.startAt, attempt.newWatch
	}
}

func (s *Session) matches(request sourceRequest) bool {
	return !s.closed && sourceContextError(s.ctx) == nil && s.pending != nil &&
		s.pending.request.generation == request.generation &&
		s.pending.request.purpose == request.purpose && s.pending.request.part == request.part &&
		s.pending.request.quality == request.quality && s.pending.request.line == request.line
}

func (s *Session) accept(result sourceResult) {
	defer close(result.consumed)
	if !s.matches(result.request) {
		return
	}
	attempt := s.pending
	err := result.err
	if requestErr := sourceContextError(attempt.request.ctx); requestErr != nil {
		err = requestErr
	}
	if err == nil {
		if result.request.purpose == detailRequest {
			err = catalog.ValidateVideo(result.video)
		} else {
			in := result.resolution.Input
			in.Headers = maps.Clone(in.Headers)
			err = in.Validate()
			if s.options.InputPolicy != nil {
				err = s.options.InputPolicy.Validate(in)
			}
			if err == nil {
				err = validateQualities(result.resolution)
			}
			if err == nil {
				err = validateLines(result.resolution)
			}
			if err == nil && result.request.purpose != selectionRequest && result.request.quality != "" && result.resolution.Quality.ID != result.request.quality {
				err = catalog.QualityUnavailable
			}
			if err == nil && !s.usable(result.resolution.ExpiresAt) {
				err = playback.Media
			}
		}
	}
	if !s.matches(result.request) {
		return
	}
	if requestErr := sourceContextError(attempt.request.ctx); requestErr != nil {
		err = requestErr
	}
	if err != nil {
		code := safeContentError(err)
		s.retireRequest()
		if result.request.purpose != detailRequest && s.handleLiveStatusError(code) {
			return
		}
		s.failAttempt(attempt, code)
		if s.video.IsLive() && result.request.purpose == playbackRequest && s.reconnect.attempt > 0 {
			s.scheduleLiveReconnect(0)
		}
		return
	}
	s.retireRequest()
	if result.request.purpose == detailRequest {
		s.video = cloneVideo(result.video)
		s.detailPhase, s.detailError = DetailReady, catalog.None
		s.initialSelection()
		return
	}
	if result.request.purpose == qualityRequest {
		if s.video.IsLive() {
			attempt.startAt = 0
		} else {
			attempt.startAt = s.ReplacementPosition()
		}
	}
	before := s.controller.Snapshot().Generation
	err = s.open(result.request.part, result.resolution.Input, result.resolution.ExpiresAt, attempt.intent, attempt.startAt, attempt.newWatch)
	if s.controller.Snapshot().Generation != before {
		s.playbackQuality = result.resolution.Quality.ID
		s.playbackLine = result.resolution.Line.ID
		if result.request.purpose == qualityRequest && err == nil && !s.video.IsLive() {
			s.settings.Quality = s.playbackQuality
			s.edits |= EditedQuality
		}
		s.qualities = cloneQualities(result.resolution.Qualities)
		s.lines = cloneLines(result.resolution.Lines)
		s.refreshOnRetry = result.resolution.RefreshOnRetry
		if s.selected == s.playback {
			s.selectedQuality = s.playbackQuality
			s.selectedLine = s.playbackLine
		}
	}
	if err != nil && !s.closed && (result.request.purpose == playbackRequest || s.controller.Snapshot().Generation == before) {
		s.failAttempt(attempt, safeContentError(err))
	}
}

func (s *Session) Tick() {
	if s.closed || !s.started {
		return
	}
	s.controller.Tick()
	if err := sourceContextError(s.ctx); err != nil {
		s.cancelSession(safeError(err))
		return
	}
	s.observeTerminal(s.controller.Snapshot())
	if s.closed {
		return
	}
	// Logical timeout is observable even while a source ignores cancellation.
	// Its worker remains owned and prevents another concurrent source call.
	if s.pending != nil {
		if err := sourceContextError(s.pending.request.ctx); err != nil {
			attempt := s.pending
			s.retireRequest()
			s.failAttempt(attempt, safeContentError(err))
			if s.video.IsLive() && attempt.request.purpose == playbackRequest && s.reconnect.attempt > 0 {
				s.scheduleLiveReconnect(0)
			}
		}
	}
	select {
	case result := <-s.results:
		s.accept(result)
	default:
	}
	s.tickLiveReconnect()
	s.advanceReady(s.controller.Snapshot())
	s.observeSeek(s.controller.Snapshot())
}

func (s *Session) stopSource() {
	if s.closed {
		return
	}
	s.closed = true
	s.completion = stop
	s.clearReconnect()
	s.intent, s.retryIntent, s.initializing = false, false, false
	s.resume = resumeState{}
	s.selectionRetry = ""
	s.retireRequest()
	if s.cancel != nil {
		s.cancel()
	}
	if !s.started {
		close(s.done)
	}
}

func (s *Session) cancelSession(code playback.ErrorCode) {
	if s.pending != nil {
		s.failAttempt(s.pending, safeContentError(code))
	}
	s.stopSource()
	// Also observe a deadline whose timer had not fired at the earlier Tick.
	// stopSource has now canceled the native engine's session context.
	s.controller.Tick()
	// Preserve its Closed/Canceled observation rather than replacing it with
	// Closed/NoError. No-engine cancellation still closes without an attempt.
	if s.controller.Snapshot().State != playback.Closed || s.controller.Engine() != nil {
		_ = s.controller.Close()
	}
}

func (s *Session) Close() error {
	if s.closed {
		return nil
	}
	// Observe native cancellation without accepting a source result just as
	// the user closes. Source completion is joined separately through Done.
	s.controller.Tick()
	if s.started {
		if err := sourceContextError(s.ctx); err != nil {
			s.cancelSession(safeError(err))
			return nil
		}
	}
	s.stopSource()
	if s.controller.Snapshot().State == playback.Closed && s.controller.Engine() == nil {
		return nil
	}
	return s.controller.Close()
}
