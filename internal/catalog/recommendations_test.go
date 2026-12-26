package catalog

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

type recommendationCall struct {
	ctx      context.Context
	index    uint64
	response chan recommendationResult
}

type controlledRecommendations struct {
	calls  chan *recommendationCall
	abort  chan struct{}
	ignore bool
}

func (s *controlledRecommendations) Recommendations(ctx context.Context, index uint64) ([]Summary, error) {
	call := &recommendationCall{ctx: ctx, index: index, response: make(chan recommendationResult, 1)}
	select {
	case s.calls <- call:
	case <-s.abort:
		return nil, context.Canceled
	}
	done := ctx.Done()
	if s.ignore {
		done = nil
	}
	select {
	case result := <-call.response:
		return result.videos, result.err
	case <-done:
		return nil, ctx.Err()
	case <-s.abort:
		return nil, context.Canceled
	}
}

func recommendationHarness(t *testing.T, ignore bool) (*RecommendationFeed, *controlledRecommendations) {
	t.Helper()
	source := &controlledRecommendations{calls: make(chan *recommendationCall, 8), abort: make(chan struct{}), ignore: ignore}
	feed, err := NewRecommendationFeed(source)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		feed.Close()
		close(source.abort)
		waitRecommendationFeed(t, feed)
	})
	return feed, source
}

func waitRecommendationFeed(t *testing.T, feed *RecommendationFeed) {
	t.Helper()
	select {
	case <-feed.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("recommendation worker did not retire")
	}
}

func nextRecommendation(t *testing.T, source *controlledRecommendations, index uint64) *recommendationCall {
	t.Helper()
	select {
	case call := <-source.calls:
		if call.index != index {
			t.Fatalf("index = %d, want %d", call.index, index)
		}
		return call
	case <-time.After(5 * time.Second):
		t.Fatal("expected recommendation call")
		return nil
	}
}

func recommendationResultReady(t *testing.T, feed *RecommendationFeed) {
	t.Helper()
	select {
	case result := <-feed.results:
		feed.results <- result
	case <-time.After(5 * time.Second):
		t.Fatal("recommendation result not transferred")
	}
}

func recommendationSummary(index int) Summary {
	return Summary{ID: VideoID(fmt.Sprintf("BV%010d", index)), Title: "Synthetic video", Creator: "Synthetic creator", Duration: time.Minute}
}

func answerRecommendation(t *testing.T, feed *RecommendationFeed, call *recommendationCall, indices ...int) {
	t.Helper()
	videos := make([]Summary, 0, len(indices))
	for _, index := range indices {
		videos = append(videos, recommendationSummary(index))
	}
	call.response <- recommendationResult{videos: videos}
	recommendationResultReady(t, feed)
	feed.Tick()
}

func failRecommendation(t *testing.T, feed *RecommendationFeed, call *recommendationCall, err error) {
	t.Helper()
	call.response <- recommendationResult{err: err}
	recommendationResultReady(t, feed)
	feed.Tick()
}

func TestRecommendationAppendRetryDedupAndRefresh(t *testing.T) {
	feed, source := recommendationHarness(t, false)
	_ = feed.Start(t.Context())
	_ = feed.EnsureLoaded()
	answerRecommendation(t, feed, nextRecommendation(t, source, 1), 1, 2)
	first := feed.State()
	if feed.LoadMore(0) != Invalid || feed.LoadMore(first.LifecycleRevision) != nil || feed.LoadMore(first.LifecycleRevision) != nil {
		t.Fatal("append admission did not check the current revision or coalesce")
	}
	if s := feed.State(); !s.LoadingMore || s.Refreshing || !reflect.DeepEqual(s.Videos, first.Videos) {
		t.Fatal("append hid the committed videos", s)
	}
	failRecommendation(t, feed, nextRecommendation(t, source, 2), Network)
	failed := feed.State()
	if !failed.AppendFailed || !failed.Retryable || failed.LoadingMore || !reflect.DeepEqual(failed.Videos, first.Videos) ||
		feed.LoadMore(failed.LifecycleRevision) != Invalid || feed.Retry(failed.LifecycleRevision) != nil {
		t.Fatal("expected manual continuation retry", failed)
	}
	answerRecommendation(t, feed, nextRecommendation(t, source, 2), 2, 3)
	combined := feed.State()
	if combined.BatchRevision != first.BatchRevision || !combined.HasMore || !reflect.DeepEqual(combined.Videos, append(first.Videos, recommendationSummary(3))) {
		t.Fatal("duplicate or reordered cards", combined)
	}
	if err := feed.LoadMore(combined.LifecycleRevision); err != nil {
		t.Fatal(err)
	}
	answerRecommendation(t, feed, nextRecommendation(t, source, 3), 1, 3)
	end := feed.State()
	if end.HasMore || len(end.Videos) != 3 || feed.LoadMore(end.LifecycleRevision) != Invalid || feed.Refresh(end.LifecycleRevision) != nil {
		t.Fatal("duplicate-only page did not stop at the previous batch", end)
	}
	answerRecommendation(t, feed, nextRecommendation(t, source, 4), 4)
	if s := feed.State(); s.BatchRevision == first.BatchRevision || !s.HasMore || len(s.Videos) != 1 || s.Videos[0] != recommendationSummary(4) || feed.Metrics().Peak != 1 {
		t.Fatal("refresh did not replace the accumulated list", s)
	}
}

func TestRecommendationAppendCapAndCancellation(t *testing.T) {
	feed, source := recommendationHarness(t, true)
	_ = feed.Start(t.Context())
	_ = feed.EnsureLoaded()
	answerRecommendation(t, feed, nextRecommendation(t, source, 1), 1)
	_ = feed.LoadMore(feed.State().LifecycleRevision)
	held := nextRecommendation(t, source, 2)
	feed.LeaveRoute()
	_ = feed.EnsureLoaded()
	if held.ctx.Err() == nil || feed.LoadMore(feed.State().LifecycleRevision) != Invalid {
		t.Fatal("canceled append released the worker too early")
	}
	answerRecommendation(t, feed, held, 999)
	for index := uint64(2); index <= 20; index++ {
		s := feed.State()
		if !s.HasMore {
			break
		}
		if err := feed.LoadMore(s.LifecycleRevision); err != nil {
			t.Fatal(err)
		}
		batch := make([]int, 18)
		for i := range batch {
			batch[i] = len(s.Videos) + i + 1
		}
		answerRecommendation(t, feed, nextRecommendation(t, source, index), batch...)
	}
	s := feed.State()
	if len(s.Videos) != RecommendationLimit || s.HasMore || feed.LoadMore(s.LifecycleRevision) != Invalid || s.Videos[1] != recommendationSummary(2) {
		t.Fatal("canceled result leaked or accumulated limit was not enforced", len(s.Videos))
	}
}

func TestRecommendationFeedExplicitLifecycleAndReplacement(t *testing.T) {
	feed, source := recommendationHarness(t, false)
	if _, err := NewRecommendationFeed(nil); err != Invalid {
		t.Fatal("nil source accepted")
	}
	if feed.EnsureLoaded() != Invalid || feed.Refresh(0) != Invalid || feed.Retry(0) != Invalid || feed.Start(nil) != Invalid {
		t.Fatal("unstarted lifecycle accepted")
	}
	if err := feed.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := feed.Start(context.Background()); err != nil {
		t.Fatal("start not idempotent", err)
	}
	feed.Tick()
	if feed.State().Phase != RecommendationInitial || feed.State().Videos == nil || feed.Metrics() != (RecommendationMetrics{}) || len(source.calls) != 0 {
		t.Fatal("start admitted work")
	}
	if feed.Refresh(0) != Invalid || feed.Retry(0) != Invalid {
		t.Fatal("controls active before eligible route")
	}
	if err := feed.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	first := nextRecommendation(t, source, 1)
	for range 5 {
		_ = feed.EnsureLoaded()
	}
	if state := feed.State(); state.Phase != RecommendationLoading || state.Refreshing || state.Generation != 1 || state.LifecycleRevision != 0 {
		t.Fatal("initial loading state", state)
	}
	if feed.Refresh(feed.State().LifecycleRevision) != Invalid {
		t.Fatal("refresh accepted before any committed batch")
	}
	if feed.Metrics() != (RecommendationMetrics{Calls: 1, Active: 1, Peak: 1}) || len(source.calls) != 0 {
		t.Fatal("duplicate initial admission")
	}
	videos := []Summary{recommendationSummary(2), recommendationSummary(1)}
	first.response <- recommendationResult{videos: videos}
	recommendationResultReady(t, feed)
	videos[0].Title = "source mutation"
	if feed.State().Phase != RecommendationLoading {
		t.Fatal("worker published UI state")
	}
	feed.Tick()
	state := feed.State()
	if state.Phase != RecommendationReady || state.LifecycleRevision != 1 || state.Videos[0].ID != recommendationSummary(2).ID || state.Videos[0].Title != "Synthetic video" {
		t.Fatal("first batch not committed in source order", state)
	}
	state.Videos[0].Title = "snapshot mutation"
	if feed.State().Videos[0].Title != "Synthetic video" {
		t.Fatal("mutable state escaped")
	}
	feed.LeaveRoute()
	if feed.Refresh(state.LifecycleRevision) != Invalid || feed.Refresh(feed.State().LifecycleRevision) != Invalid {
		t.Fatal("hidden or old control admitted")
	}
	_ = feed.EnsureLoaded()
	if len(source.calls) != 0 || feed.Metrics().Calls != 1 {
		t.Fatal("return reloaded completed batch")
	}
	revision := feed.State().LifecycleRevision
	if feed.Refresh(revision-1) != Invalid || feed.Refresh(revision) != nil {
		t.Fatal("refresh revision admission")
	}
	refresh := nextRecommendation(t, source, 2)
	for range 5 {
		if feed.Refresh(revision) != nil || feed.Retry(revision) != nil {
			t.Fatal("duplicate refresh not coalesced")
		}
	}
	if state = feed.State(); !state.Refreshing || state.Phase != RecommendationReady || len(state.Videos) != 2 || state.Videos[0].ID != recommendationSummary(2).ID {
		t.Fatal("refresh erased old batch", state)
	}
	answerRecommendation(t, feed, refresh, 3)
	state = feed.State()
	if state.Phase != RecommendationReady || state.Refreshing || len(state.Videos) != 1 || state.Videos[0].ID != recommendationSummary(3).ID || state.LifecycleRevision != revision+1 {
		t.Fatal("replacement appended or failed to advance revision", state)
	}
	if feed.Refresh(revision) != Invalid || feed.Retry(revision) != Invalid {
		t.Fatal("replaced controls accepted")
	}
	_ = feed.Refresh(state.LifecycleRevision)
	answerRecommendation(t, feed, nextRecommendation(t, source, 3))
	if state = feed.State(); state.Phase != RecommendationEmpty || state.Videos == nil || len(state.Videos) != 0 || state.Error != None {
		t.Fatal("legitimate empty not distinct", state)
	}
	_ = feed.Refresh(state.LifecycleRevision)
	answerRecommendation(t, feed, nextRecommendation(t, source, 4), 4)
	if state = feed.State(); state.Phase != RecommendationReady || len(state.Videos) != 1 || feed.Metrics() != (RecommendationMetrics{Calls: 4, Peak: 1}) {
		t.Fatal("empty could not refresh", state, feed.Metrics())
	}
}

func TestRecommendationFeedFailureRetainsBatchAndRetryIntent(t *testing.T) {
	feed, source := recommendationHarness(t, false)
	_ = feed.Start(context.Background())
	_ = feed.EnsureLoaded()
	failRecommendation(t, feed, nextRecommendation(t, source, 1), Network)
	failed := feed.State()
	for range 4 {
		feed.Tick()
		_ = feed.EnsureLoaded()
	}
	if failed.Phase != RecommendationFailed || !failed.Retryable || failed.Blocked || failed.Error != Network || failed.LifecycleRevision != 1 || len(source.calls) != 0 || feed.Metrics().Calls != 1 {
		t.Fatal("first failure auto-reloaded or lost retry", failed)
	}
	if feed.Refresh(failed.LifecycleRevision) != Invalid || feed.Retry(0) != Invalid || feed.Retry(failed.LifecycleRevision) != nil {
		t.Fatal("failed intent admission")
	}
	if state := feed.State(); state.Phase != RecommendationLoading || state.Error != None || state.Retryable {
		t.Fatal("first retry did not return to loading", state)
	}
	answerRecommendation(t, feed, nextRecommendation(t, source, 1), 1, 2)
	committed := feed.State()
	_ = feed.Refresh(committed.LifecycleRevision)
	failRecommendation(t, feed, nextRecommendation(t, source, 2), fmt.Errorf("private transport text: %w", ServiceUnavailable))
	failed = feed.State()
	if failed.Phase != RecommendationFailed || failed.Error != ServiceUnavailable || !failed.Retryable || failed.Refreshing || !reflect.DeepEqual(failed.Videos, committed.Videos) || failed.LifecycleRevision != committed.LifecycleRevision+1 {
		t.Fatal("refresh failure destroyed committed batch", failed)
	}
	if feed.Retry(committed.LifecycleRevision) != Invalid || feed.Refresh(failed.LifecycleRevision) != Invalid {
		t.Fatal("stale failure control or refresh after failure admitted")
	}
	feed.LeaveRoute()
	_ = feed.EnsureLoaded()
	if feed.Retry(failed.LifecycleRevision) != Invalid || feed.Metrics().Calls != 3 {
		t.Fatal("route exit retained active old control or reloaded failure")
	}
	if err := feed.Retry(feed.State().LifecycleRevision); err != nil {
		t.Fatal(err)
	}
	if state := feed.State(); state.Phase != RecommendationReady || !state.Refreshing || state.Error != None || !reflect.DeepEqual(state.Videos, committed.Videos) {
		t.Fatal("replacement retry did not retain refreshing grid", state)
	}
	answerRecommendation(t, feed, nextRecommendation(t, source, 2), 3)
	if state := feed.State(); state.Error != None || state.Retryable || len(state.Videos) != 1 || state.Videos[0].ID != recommendationSummary(3).ID || feed.Retry(state.LifecycleRevision) != Invalid {
		t.Fatal("retry did not replace/clear intent", state)
	}
}

func TestRecommendationFeedRouteAndEligibilityCancelHeldWork(t *testing.T) {
	for _, invalidate := range []struct {
		name string
		do   func(*RecommendationFeed)
	}{{"route", (*RecommendationFeed).LeaveRoute}, {"eligibility", (*RecommendationFeed).InvalidateControls}, {"cancel", (*RecommendationFeed).CancelActive}} {
		t.Run(invalidate.name, func(t *testing.T) {
			feed, source := recommendationHarness(t, true)
			_ = feed.Start(context.Background())
			_ = feed.EnsureLoaded()
			held := nextRecommendation(t, source, 1)
			generation := feed.State().Generation
			invalidate.do(feed)
			if held.ctx.Err() == nil || feed.State().Phase != RecommendationInitial || feed.State().Generation <= generation || feed.State().LifecycleRevision != 1 {
				t.Fatal("revocation failed", feed.State())
			}
			for range 10 {
				_ = feed.EnsureLoaded()
			}
			if len(source.calls) != 0 || feed.Metrics() != (RecommendationMetrics{Calls: 1, Active: 1, Peak: 1}) {
				t.Fatal("obsolete call lost ownership", feed.Metrics())
			}
			held.response <- recommendationResult{videos: []Summary{recommendationSummary(9)}}
			recommendationResultReady(t, feed)
			feed.Tick()
			if feed.State().Phase != RecommendationInitial || len(feed.State().Videos) != 0 || feed.Metrics().Calls != 1 {
				t.Fatal("late success published or caused automatic re-admission", feed.State())
			}
			_ = feed.EnsureLoaded()
			answerRecommendation(t, feed, nextRecommendation(t, source, 1), 1)
			committed := feed.State()
			_ = feed.Refresh(committed.LifecycleRevision)
			held = nextRecommendation(t, source, 2)
			invalidate.do(feed)
			if state := feed.State(); state.Phase != RecommendationReady || state.Refreshing || !reflect.DeepEqual(state.Videos, committed.Videos) || state.LifecycleRevision != committed.LifecycleRevision+1 {
				t.Fatal("canceled replacement lost committed state", state)
			}
			_ = feed.EnsureLoaded()
			if err := feed.Refresh(feed.State().LifecycleRevision); err != Invalid {
				t.Fatal("refresh acknowledged while a canceled replacement still owned the worker", err)
			}
			held.response <- recommendationResult{err: RateLimited}
			recommendationResultReady(t, feed)
			feed.Tick()
			_ = feed.EnsureLoaded()
			if state := feed.State(); state.Error != None || state.Blocked || feed.Metrics().Calls != 3 {
				t.Fatal("late failure blocked scope or return reloaded", state)
			}
			if err := feed.Refresh(feed.State().LifecycleRevision); err != nil {
				t.Fatal(err)
			}
			answerRecommendation(t, feed, nextRecommendation(t, source, 3), 3)
		})
	}
}

func TestRecommendationFeedTimeoutRetainsActualOwnershipAndExplicitRetry(t *testing.T) {
	feed, source := recommendationHarness(t, true)
	feed.requestContext = func(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
		if timeout != 10*time.Second {
			t.Fatal("admission timeout changed", timeout)
		}
		return context.WithTimeout(parent, 10*time.Millisecond)
	}
	_ = feed.Start(context.Background())
	_ = feed.EnsureLoaded()
	held := nextRecommendation(t, source, 1)
	select {
	case <-held.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("attempt did not expire")
	}
	feed.Tick()
	failed := feed.State()
	if failed.Phase != RecommendationFailed || failed.Error != Timeout || !failed.Retryable || failed.LifecycleRevision != 1 || feed.Metrics().Active != 1 {
		t.Fatal("timeout failed to publish failure while retaining worker", failed)
	}
	for range 5 {
		if err := feed.Retry(failed.LifecycleRevision); err != Invalid {
			t.Fatal("retry acknowledged while the timed-out call still owned the worker", err)
		}
		_ = feed.EnsureLoaded()
	}
	if feed.Metrics().Calls != 1 || len(source.calls) != 0 {
		t.Fatal("retry overlapped held timed-out call")
	}
	held.response <- recommendationResult{videos: []Summary{recommendationSummary(1)}}
	recommendationResultReady(t, feed)
	feed.Tick()
	if !reflect.DeepEqual(failed, feed.State()) || feed.Metrics().Active != 0 {
		t.Fatal("late timeout success replaced failure")
	}
	feed.requestContext = context.WithTimeout
	if err := feed.Retry(failed.LifecycleRevision); err != nil {
		t.Fatal(err)
	}
	answerRecommendation(t, feed, nextRecommendation(t, source, 1), 2)
	if feed.Metrics() != (RecommendationMetrics{Calls: 2, Peak: 1}) {
		t.Fatal("retry metrics", feed.Metrics())
	}
}

func TestRecommendationFeedCanceledRetryPreservesFailureAndIntent(t *testing.T) {
	feed, source := recommendationHarness(t, true)
	_ = feed.Start(context.Background())
	_ = feed.EnsureLoaded()
	failRecommendation(t, feed, nextRecommendation(t, source, 1), Network)
	_ = feed.Retry(feed.State().LifecycleRevision)
	held := nextRecommendation(t, source, 1)
	feed.LeaveRoute()
	if state := feed.State(); state.Phase != RecommendationFailed || state.Error != Network || !state.Retryable {
		t.Fatal("canceled retry erased completed failure", state)
	}
	failRecommendation(t, feed, held, RateLimited)
	_ = feed.EnsureLoaded()
	if feed.State().Blocked || feed.State().Error != Network || feed.Metrics().Calls != 2 {
		t.Fatal("obsolete retry changed failure or auto-reloaded")
	}
	_ = feed.Retry(feed.State().LifecycleRevision)
	answerRecommendation(t, feed, nextRecommendation(t, source, 1), 1)
}

func TestRecommendationFeedBufferedSuccessExpiresBeforePublication(t *testing.T) {
	feed, source := recommendationHarness(t, false)
	feed.requestContext = func(parent context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		return context.WithTimeout(parent, 20*time.Millisecond)
	}
	_ = feed.Start(context.Background())
	_ = feed.EnsureLoaded()
	call := nextRecommendation(t, source, 1)
	call.response <- recommendationResult{videos: []Summary{recommendationSummary(1)}}
	recommendationResultReady(t, feed)
	select {
	case <-call.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("attempt did not expire")
	}
	feed.Tick()
	if state := feed.State(); state.Phase != RecommendationFailed || state.Error != Timeout || len(state.Videos) != 0 || state.LifecycleRevision != 1 {
		t.Fatal("expired buffered success published", state)
	}
}

func TestRecommendationFeedExpiryClearsCommittedBatch(t *testing.T) {
	feed, source := recommendationHarness(t, false)
	if err := feed.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := feed.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	answerRecommendation(t, feed, nextRecommendation(t, source, 1), 1, 2)
	if err := feed.Refresh(feed.State().LifecycleRevision); err != nil {
		t.Fatal(err)
	}
	failRecommendation(t, feed, nextRecommendation(t, source, 2), SessionExpired)
	if state := feed.State(); state.Error != SessionExpired || !state.Blocked || len(state.Videos) != 0 {
		t.Fatal("expired account retained a usable batch", state)
	}
}

func TestRecommendationFeedScopeBlocksAndSafeErrors(t *testing.T) {
	for _, test := range []struct {
		err              error
		code             Code
		retryable, block bool
	}{
		{Restricted, Restricted, false, true},
		{VerificationRequired, VerificationRequired, false, true},
		{LoginRequired, LoginRequired, false, true},
		{SessionExpired, SessionExpired, false, true},
		{RateLimited, RateLimited, false, true},
		{Unsupported, Unsupported, false, true},
		{fmt.Errorf("private: %w", Network), Network, true, false},
		{context.DeadlineExceeded, Timeout, true, false},
		{ServiceUnavailable, ServiceUnavailable, true, false},
		{InvalidResponse, InvalidResponse, true, false},
		{context.Canceled, Canceled, false, false},
		{errors.New("private text"), Unavailable, false, false},
		{Code("private-code"), Unavailable, false, false},
	} {
		t.Run(string(test.code), func(t *testing.T) {
			feed, source := recommendationHarness(t, false)
			_ = feed.Start(context.Background())
			_ = feed.EnsureLoaded()
			failRecommendation(t, feed, nextRecommendation(t, source, 1), test.err)
			state := feed.State()
			if state.Phase != RecommendationFailed || state.Error != test.code || state.Retryable != test.retryable || state.Blocked != test.block || len(state.Videos) != 0 {
				t.Fatal("incorrect safe error policy", state)
			}
			feed.LeaveRoute()
			for range 5 {
				_ = feed.EnsureLoaded()
				feed.Tick()
			}
			if test.block && (feed.Refresh(feed.State().LifecycleRevision) != Invalid || feed.Retry(feed.State().LifecycleRevision) != Invalid || !feed.State().Blocked) {
				t.Fatal("blocked scope became usable")
			}
			if feed.Metrics().Calls != 1 || len(source.calls) != 0 {
				t.Fatal("failure automatically reloaded")
			}
		})
	}
}

func TestRecommendationFeedValidatesSourceBatches(t *testing.T) {
	for _, mutate := range []func([]Summary) []Summary{
		func(v []Summary) []Summary { v[0].ID = "av1"; return v },
		func(v []Summary) []Summary { v[0].ID = "BV123"; return v },
		func(v []Summary) []Summary { v[0].Title = ""; return v },
		func(v []Summary) []Summary { v[0].Creator = "\n"; return v },
		func(v []Summary) []Summary { v[0].Duration = 0; return v },
		func(v []Summary) []Summary { v[0].Duration = 8 * 24 * time.Hour; return v },
		func(v []Summary) []Summary { v[0].CoverID = "bad\n"; return v },
		func(v []Summary) []Summary { return append(v, v[0]) },
		func(v []Summary) []Summary {
			for i := 1; i < 19; i++ {
				v = append(v, recommendationSummary(i))
			}
			return v
		},
	} {
		feed, source := recommendationHarness(t, false)
		_ = feed.Start(context.Background())
		_ = feed.EnsureLoaded()
		call := nextRecommendation(t, source, 1)
		call.response <- recommendationResult{videos: mutate([]Summary{recommendationSummary(0)})}
		recommendationResultReady(t, feed)
		feed.Tick()
		if state := feed.State(); state.Phase != RecommendationFailed || state.Error != InvalidResponse || !state.Retryable || len(state.Videos) != 0 {
			t.Fatal("invalid source batch accepted", state)
		}
	}
}

func TestRecommendationFeedDeadlineAndExpiredAdmission(t *testing.T) {
	feed, source := recommendationHarness(t, false)
	parent, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_ = feed.Start(parent)
	before := time.Now()
	_ = feed.EnsureLoaded()
	call := nextRecommendation(t, source, 1)
	deadline, ok := call.ctx.Deadline()
	if !ok || deadline.Before(before.Add(10*time.Second)) || deadline.After(time.Now().Add(10*time.Second)) {
		t.Fatal("deadline not measured from admission", deadline)
	}
	answerRecommendation(t, feed, call, 1)
	early, earlySource := recommendationHarness(t, false)
	earlier, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	_ = early.Start(earlier)
	_ = early.EnsureLoaded()
	earlyCall := nextRecommendation(t, earlySource, 1)
	got, _ := earlyCall.ctx.Deadline()
	want, _ := earlier.Deadline()
	if !got.Equal(want) {
		t.Fatal("attempt extended parent deadline")
	}
	answerRecommendation(t, early, earlyCall)
	expired, expiredSource := recommendationHarness(t, false)
	expired.requestContext = func(parent context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
		return context.WithDeadline(parent, time.Now().Add(-time.Second))
	}
	_ = expired.Start(context.Background())
	_ = expired.EnsureLoaded()
	recommendationResultReady(t, expired)
	expired.Tick()
	if expired.State().Error != Timeout || expired.Metrics().Calls != 0 || len(expiredSource.calls) != 0 {
		t.Fatal("expired admitted work reached source", expired.State())
	}
	feed.index = ^uint64(0)
	if feed.Refresh(feed.State().LifecycleRevision) != Invalid || len(source.calls) != 0 {
		t.Fatal("cursor overflow dispatched an invalid cursor")
	}
}

func TestRecommendationFeedParentCancellationClosesOnTick(t *testing.T) {
	feed, source := recommendationHarness(t, true)
	parent, cancel := context.WithCancel(context.Background())
	_ = feed.Start(parent)
	_ = feed.EnsureLoaded()
	held := nextRecommendation(t, source, 1)
	cancel()
	feed.Tick()
	if feed.State().Phase != RecommendationClosed || feed.EnsureLoaded() != Closed || held.ctx.Err() == nil {
		t.Fatal("parent cancellation left feed open")
	}
	select {
	case <-feed.Done():
		t.Fatal("parent cancellation detached source")
	default:
	}
	held.response <- recommendationResult{err: Network}
	waitRecommendationFeed(t, feed)
}

func TestRecommendationFeedCloseDrainsWithoutTickAndKeepsMetrics(t *testing.T) {
	feed, source := recommendationHarness(t, true)
	_ = feed.Start(context.Background())
	_ = feed.EnsureLoaded()
	call := nextRecommendation(t, source, 1)
	feed.Close()
	feed.Close()
	if call.ctx.Err() == nil || feed.State().Phase != RecommendationClosed || feed.State().Videos == nil || len(feed.State().Videos) != 0 || feed.source != nil || feed.retry != nil || feed.pending != nil {
		t.Fatal("close retained private state", feed.State())
	}
	if feed.Start(context.Background()) != Closed || feed.EnsureLoaded() != Closed || feed.Refresh(0) != Closed || feed.Retry(0) != Closed {
		t.Fatal("closed feed accepted work")
	}
	select {
	case <-feed.Done():
		t.Fatal("Done closed before held source returned")
	default:
	}
	if feed.Metrics() != (RecommendationMetrics{Calls: 1, Active: 1, Peak: 1}) {
		t.Fatal("close hid executing source call")
	}
	metricsDone := make(chan struct{})
	go func() {
		defer close(metricsDone)
		for {
			_ = feed.Metrics()
			select {
			case <-feed.Done():
				return
			default:
			}
		}
	}()
	call.response <- recommendationResult{videos: []Summary{recommendationSummary(9)}}
	waitRecommendationFeed(t, feed)
	<-metricsDone
	if feed.Metrics() != (RecommendationMetrics{Calls: 1, Peak: 1}) || len(feed.results) != 0 || len(feed.requests) != 0 || feed.State().Phase != RecommendationClosed {
		t.Fatal("closed worker retained result or metrics", feed.Metrics())
	}
	unstarted, _ := recommendationHarness(t, false)
	unstarted.Close()
	waitRecommendationFeed(t, unstarted)
	if unstarted.State().Phase != RecommendationClosed {
		t.Fatal("unstarted close failed")
	}
	buffered, bufferedSource := recommendationHarness(t, false)
	_ = buffered.Start(context.Background())
	_ = buffered.EnsureLoaded()
	nextRecommendation(t, bufferedSource, 1).response <- recommendationResult{videos: []Summary{recommendationSummary(1)}}
	recommendationResultReady(t, buffered)
	buffered.Close()
	waitRecommendationFeed(t, buffered)
	if len(buffered.results) != 0 {
		t.Fatal("buffered result survived Close/Done")
	}
}
