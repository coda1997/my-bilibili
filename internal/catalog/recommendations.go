package catalog

import (
	"context"
	"math"
	"sync"
	"time"
)

const recommendationTimeout = 10 * time.Second

const RecommendationLimit = 240

// RecommendationSource returns one batch. Its cursor is
// owned by RecommendationFeed and is never a presentation control identity.
type RecommendationSource interface {
	Recommendations(context.Context, uint64) ([]Summary, error)
}

type RecommendationPhase string

const (
	RecommendationInitial RecommendationPhase = "initial"
	RecommendationLoading RecommendationPhase = "loading"
	RecommendationReady   RecommendationPhase = "ready"
	RecommendationEmpty   RecommendationPhase = "empty"
	RecommendationFailed  RecommendationPhase = "failed"
	RecommendationClosed  RecommendationPhase = "closed"
)

type RecommendationState struct {
	Phase                         RecommendationPhase
	Generation, LifecycleRevision uint64
	// BatchRevision changes only on a committed initial load or refresh.
	BatchRevision                      uint64
	Videos                             []Summary
	Refreshing                         bool
	LoadingMore, HasMore, AppendFailed bool
	Error                              Code
	Retryable, Blocked                 bool
}

// RecommendationMetrics counts actual source calls, including obsolete calls
// that have not yet returned after cancellation.
type RecommendationMetrics struct {
	Calls, Active, Peak uint64
}

type recommendationMode uint8

const (
	recommendationInitial recommendationMode = iota
	recommendationRefresh
	recommendationAppend
)

type recommendationRequest struct {
	generation uint64
	index      uint64
	mode       recommendationMode
	ctx        context.Context
}

type recommendationAttempt struct {
	request  recommendationRequest
	cancel   context.CancelFunc
	previous RecommendationState
}

type recommendationResult struct {
	request recommendationRequest
	videos  []Summary
	err     error
}

// RecommendationFeed owns UI-thread state. All methods except Done and Metrics
// belong to that thread. Its worker only calls the source and transfers copies;
// an obsolete call retains ownership until Tick drains its result or Close
// retires the worker. Start alone never requests a batch.
type RecommendationFeed struct {
	source                      RecommendationSource
	state                       RecommendationState
	started, closed, onRoute    bool
	completed, outstanding      bool
	ctx                         context.Context
	cancel                      context.CancelFunc
	requests                    chan recommendationRequest
	results                     chan recommendationResult
	done                        chan struct{}
	pending                     *recommendationAttempt
	retry                       *recommendationRequest
	index, generation, revision uint64
	requestContext              func(context.Context, time.Duration) (context.Context, context.CancelFunc)
	metricsMu                   sync.Mutex
	metrics                     RecommendationMetrics
}

func NewRecommendationFeed(source RecommendationSource) (*RecommendationFeed, error) {
	if source == nil {
		return nil, Invalid
	}
	return &RecommendationFeed{
		source: source, state: RecommendationState{Phase: RecommendationInitial, Videos: []Summary{}},
		requests: make(chan recommendationRequest, 1), results: make(chan recommendationResult, 1),
		done: make(chan struct{}), requestContext: context.WithTimeout,
	}, nil
}

func (f *RecommendationFeed) Start(ctx context.Context) error {
	if f.closed {
		return Closed
	}
	if ctx == nil {
		return Invalid
	}
	if f.started {
		return f.active()
	}
	f.started = true
	f.ctx, f.cancel = context.WithCancel(ctx)
	go f.work(f.ctx, f.source)
	return nil
}

func (f *RecommendationFeed) active() error {
	if f.closed {
		return Closed
	}
	if !f.started {
		return Invalid
	}
	f.Tick()
	if f.closed {
		return Closed
	}
	return nil
}

// EnsureLoaded is called only on the current eligible recommendation route.
// Repeated calls do not reload a completed success, empty batch, or failure.
func (f *RecommendationFeed) EnsureLoaded() error {
	if err := f.active(); err != nil {
		return err
	}
	f.onRoute = true
	if f.completed || f.outstanding || f.state.Blocked {
		return nil
	}
	f.submit(1, recommendationInitial)
	return nil
}

func (f *RecommendationFeed) checkControl(lifecycleRevision uint64) error {
	if err := f.active(); err != nil {
		return err
	}
	// Only a current attempt can coalesce another click. A canceled or timed-out
	// call still owns the worker but will never complete the new control action.
	if !f.onRoute || lifecycleRevision != f.revision || f.state.Blocked || f.outstanding && f.pending == nil {
		return Invalid
	}
	return nil
}

func (f *RecommendationFeed) Refresh(lifecycleRevision uint64) error {
	if err := f.checkControl(lifecycleRevision); err != nil {
		return err
	}
	if f.state.Phase != RecommendationReady && f.state.Phase != RecommendationEmpty {
		return Invalid
	}
	if f.outstanding {
		if f.state.LoadingMore {
			return Invalid
		}
		return nil
	}
	if f.index == math.MaxUint64 {
		return Invalid
	}
	f.submit(f.index+1, recommendationRefresh)
	return nil
}

func (f *RecommendationFeed) LoadMore(lifecycleRevision uint64) error {
	if err := f.checkControl(lifecycleRevision); err != nil {
		return err
	}
	if f.state.Phase != RecommendationReady || !f.state.HasMore || f.state.Refreshing || f.state.AppendFailed {
		return Invalid
	}
	if f.outstanding {
		return nil
	}
	if f.index == math.MaxUint64 {
		return Invalid
	}
	f.submit(f.index+1, recommendationAppend)
	return nil
}

func (f *RecommendationFeed) Retry(lifecycleRevision uint64) error {
	if err := f.checkControl(lifecycleRevision); err != nil {
		return err
	}
	if f.outstanding {
		return nil
	}
	if f.retry == nil || !f.state.Retryable {
		return Invalid
	}
	f.submit(f.retry.index, f.retry.mode)
	return nil
}

func (f *RecommendationFeed) submit(index uint64, mode recommendationMode) {
	f.generation++
	ctx, cancel := f.requestContext(f.ctx, recommendationTimeout)
	request := recommendationRequest{generation: f.generation, index: index, mode: mode, ctx: ctx}
	f.pending = &recommendationAttempt{request: request, cancel: cancel, previous: f.state}
	f.index, f.outstanding = index, true
	f.state.Generation, f.state.Error, f.state.Retryable = f.generation, None, false
	f.state.Refreshing, f.state.LoadingMore = mode == recommendationRefresh, mode == recommendationAppend
	f.state.AppendFailed = false
	if mode != recommendationInitial {
		f.state.Phase = RecommendationReady
		if len(f.state.Videos) == 0 {
			f.state.Phase = RecommendationEmpty
		}
	} else {
		f.state.Phase = RecommendationLoading
	}
	f.requests <- request
}

// LeaveRoute invalidates controls from this visit while retaining completed
// same-scope state. A canceled first load can be admitted on a later return.
func (f *RecommendationFeed) LeaveRoute() { f.InvalidateControls() }

func (f *RecommendationFeed) CancelActive() { f.InvalidateControls() }

// InvalidateControls is also used when composition revokes eligibility. Only a
// later eligible EnsureLoaded call enables controls again.
func (f *RecommendationFeed) InvalidateControls() {
	if f.closed {
		return
	}
	f.onRoute = false
	f.generation++
	f.revision++
	if f.pending != nil {
		f.pending.cancel()
		if f.pending.request.mode == recommendationAppend {
			// A canceled continuation has not consumed the next batch.
			f.index = f.pending.request.index - 1
		}
		f.state = f.pending.previous
		f.pending = nil
	}
	f.state.Generation, f.state.LifecycleRevision = f.generation, f.revision
}

func (f *RecommendationFeed) work(ctx context.Context, source RecommendationSource) {
	defer func() {
		select {
		case <-f.results:
		default:
		}
		close(f.done)
	}()
	for {
		var request recommendationRequest
		select {
		case <-ctx.Done():
			return
		case request = <-f.requests:
		}
		if contextError(ctx) != nil {
			return
		}
		var videos []Summary
		err := contextError(request.ctx)
		if err == nil {
			f.metricsMu.Lock()
			f.metrics.Calls++
			f.metrics.Active++
			f.metrics.Peak = max(f.metrics.Peak, f.metrics.Active)
			f.metricsMu.Unlock()
			videos, err = source.Recommendations(request.ctx, request.index)
			videos = copySummaries(videos)
			f.metricsMu.Lock()
			f.metrics.Active--
			f.metricsMu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case f.results <- recommendationResult{request: request, videos: videos, err: err}:
		}
	}
}

func validRecommendations(videos []Summary) bool {
	if len(videos) > 18 {
		return false
	}
	seen := make(map[VideoID]bool, len(videos))
	for _, video := range videos {
		entry, valid := videoEntry(string(video.ID))
		if !valid || entry.Kind != BVEntry || seen[video.ID] || !boundedText(video.Title, 1, 512) ||
			!boundedText(video.Creator, 1, 256) || !plainText(video.CoverID) || !plainText(video.AvatarID) || video.Duration <= 0 || video.Duration > 7*24*time.Hour {
			return false
		}
		seen[video.ID] = true
	}
	return true
}

func recommendationRetryable(code Code) bool {
	return code == Network || code == Timeout || code == ServiceUnavailable || code == InvalidResponse
}

func recommendationBlocked(code Code) bool {
	return code == Restricted || code == VerificationRequired || code == LoginRequired || code == SessionExpired || code == RateLimited || code == Unsupported
}

func (f *RecommendationFeed) failed(request recommendationRequest, err error) {
	f.pending.cancel()
	f.pending = nil
	f.completed = true
	f.revision++
	f.state.Phase, f.state.Refreshing, f.state.Error = RecommendationFailed, false, FailureCode(err)
	f.state.LoadingMore = false
	if f.state.Error == SessionExpired {
		f.state.Videos = nil
		f.state.HasMore = false
	} else if request.mode == recommendationAppend {
		f.state.Phase, f.state.AppendFailed = RecommendationReady, true
	}
	f.state.LifecycleRevision = f.revision
	f.state.Retryable, f.state.Blocked = recommendationRetryable(f.state.Error), recommendationBlocked(f.state.Error)
	f.retry = nil
	if f.state.Retryable {
		f.retry = &request
	}
}

func (f *RecommendationFeed) accept(result recommendationResult) {
	f.outstanding = false
	if !f.onRoute || f.pending == nil || f.pending.request.generation != result.request.generation {
		return
	}
	err := result.err
	if failure := contextError(result.request.ctx); failure != nil {
		err = failure
	}
	if err == nil && !validRecommendations(result.videos) {
		err = InvalidResponse
	}
	if failure := contextError(result.request.ctx); failure != nil {
		err = failure
	}
	if err != nil {
		f.failed(result.request, err)
		return
	}
	f.pending.cancel()
	f.pending, f.retry, f.completed = nil, nil, true
	f.revision++
	state := RecommendationState{Phase: RecommendationReady, Generation: f.generation,
		LifecycleRevision: f.revision, BatchRevision: f.revision, Videos: result.videos, HasMore: len(result.videos) != 0}
	if result.request.mode == recommendationAppend {
		state.BatchRevision = f.state.BatchRevision
		state.Videos = f.state.Videos
		seen := make(map[VideoID]bool, len(state.Videos))
		for _, card := range state.Videos {
			seen[card.ID] = true
		}
		// Each source batch is already unique. Keep the first copy across batches.
		for _, card := range result.videos {
			if len(state.Videos) == RecommendationLimit {
				break
			}
			if !seen[card.ID] {
				state.Videos = append(state.Videos, card)
			}
		}
		state.HasMore = len(state.Videos) > len(f.state.Videos) && len(state.Videos) < RecommendationLimit
	}
	f.state = state
	if len(f.state.Videos) == 0 {
		f.state.Phase = RecommendationEmpty
	}
}

func (f *RecommendationFeed) Tick() {
	if !f.started || f.closed {
		return
	}
	if contextError(f.ctx) != nil {
		f.Close()
		return
	}
	if f.pending != nil {
		if err := contextError(f.pending.request.ctx); err != nil {
			f.failed(f.pending.request, err)
		}
	}
	select {
	case result := <-f.results:
		f.accept(result)
	default:
	}
}

func (f *RecommendationFeed) Busy() bool { return f.outstanding }

func (f *RecommendationFeed) State() RecommendationState {
	state := f.state
	state.Videos = copySummaries(state.Videos)
	return state
}

func (f *RecommendationFeed) Metrics() RecommendationMetrics {
	f.metricsMu.Lock()
	defer f.metricsMu.Unlock()
	return f.metrics
}

func (f *RecommendationFeed) Done() <-chan struct{} { return f.done }

// Close never waits for a source that ignores cancellation. Done closes only
// after that call returns, even if the UI no longer ticks.
func (f *RecommendationFeed) Close() {
	if f.closed {
		return
	}
	f.InvalidateControls()
	f.closed = true
	f.source, f.retry = nil, nil
	f.index, f.completed = 0, false
	f.state = RecommendationState{Phase: RecommendationClosed, Generation: f.generation,
		LifecycleRevision: f.revision, Videos: []Summary{}}
	if f.cancel != nil {
		f.cancel()
	}
	// Drop queued work so a closed feed retains no attempt context. A worker
	// already executing still owns its local request until it returns.
	select {
	case <-f.requests:
	default:
	}
	if !f.started {
		close(f.done)
	}
}
