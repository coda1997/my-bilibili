package catalog

import (
	"context"
	"math"
	"slices"
	"time"
)

const searchTimeout = 10 * time.Second

type searchRequest struct {
	generation uint64
	query      string
	options    SearchOptions
	page       int
	ctx        context.Context
}
type searchAttempt struct {
	request searchRequest
	cancel  context.CancelFunc
}
type searchResult struct {
	request  searchRequest
	page     Page
	err      error
	consumed chan struct{}
}

// Browser owns UI state. Its single worker transfers immutable responses and
// waits for acknowledgment; it never publishes results or starts native work.
type Browser struct {
	source          SearchSource
	state           SearchState
	started, closed bool
	ctx             context.Context
	cancel          context.CancelFunc
	requests        chan searchRequest
	results         chan searchResult
	done            chan struct{}
	pending         *searchAttempt
	retry           *searchRequest
	generation      uint64
	requestContext  func(context.Context, time.Duration) (context.Context, context.CancelFunc)
}

func NewBrowser(source SearchSource) (*Browser, error) {
	if source == nil {
		return nil, Invalid
	}
	return &Browser{source: source, state: SearchState{Phase: SearchInitial, Results: []Summary{}},
		requests: make(chan searchRequest, 1), results: make(chan searchResult, 1), done: make(chan struct{}), requestContext: context.WithTimeout}, nil
}

func (b *Browser) Start(ctx context.Context) error {
	if b.closed {
		return Closed
	}
	if ctx == nil {
		return Invalid
	}
	if b.started {
		return b.active()
	}
	b.started = true
	b.ctx, b.cancel = context.WithCancel(ctx)
	go b.work()
	return nil
}

func (b *Browser) active() error {
	if b.closed {
		return Closed
	}
	if !b.started {
		return Invalid
	}
	b.Tick()
	if b.closed {
		return Closed
	}
	return nil
}

func (b *Browser) Search(query string) error {
	return b.SearchWithOptions(query, SearchOptions{})
}

func (b *Browser) SearchWithOptions(query string, options SearchOptions) error {
	if !options.Valid() {
		return Invalid
	}
	query, err := ValidateQuery(query)
	if err != nil {
		return err
	}
	if err := b.active(); err != nil {
		return err
	}
	b.state = SearchState{Phase: SearchLoading, Query: query, Options: options, Results: []Summary{}}
	b.submit(query, 1)
	return nil
}

func (b *Browser) NextPage() error {
	if err := b.active(); err != nil {
		return err
	}
	if b.pending != nil {
		return nil
	}
	if b.state.Phase != SearchReady {
		return Invalid
	}
	if b.state.AtLimit || b.state.Page >= b.state.TotalPages {
		return nil
	}
	b.submit(b.state.Query, b.state.Page+1)
	return nil
}

func (b *Browser) Retry() error {
	if err := b.active(); err != nil {
		return err
	}
	if b.pending != nil {
		return nil
	}
	if b.retry == nil {
		return Invalid
	}
	b.submit(b.retry.query, b.retry.page)
	return nil
}

func (b *Browser) retire() {
	b.generation++
	if b.pending != nil {
		b.pending.cancel()
		b.pending = nil
	}
	select {
	case <-b.requests:
	default:
	}
}

func (b *Browser) submit(query string, page int) {
	b.retire()
	ctx, cancel := b.requestContext(b.ctx, searchTimeout)
	request := searchRequest{generation: b.generation, query: query, options: b.state.Options, page: page, ctx: ctx}
	b.pending, b.retry = &searchAttempt{request: request, cancel: cancel}, nil
	b.state.Generation, b.state.Error = request.generation, None
	if page == 1 {
		b.state.Phase = SearchLoading
	} else {
		b.state.Phase, b.state.LoadingMore = SearchReady, true
	}
	b.requests <- request
}

func contextError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return nil
}

func copySummaries(values []Summary) []Summary {
	result := make([]Summary, len(values))
	copy(result, values)
	return result
}

func (b *Browser) work() {
	defer func() {
		// Close owns the drain once Tick stops accepting. A racing canceled send
		// must not leave query/result data buffered after Done.
		select {
		case <-b.results:
		default:
		}
		close(b.done)
	}()
	for {
		var request searchRequest
		select {
		case <-b.ctx.Done():
			return
		case request = <-b.requests:
		}
		if contextError(b.ctx) != nil {
			return
		}
		if contextError(request.ctx) != nil {
			continue
		}
		page, err := b.source.SearchWithOptions(request.ctx, request.query, request.page, request.options)
		page.Videos = copySummaries(page.Videos)
		page.Creators = slices.Clone(page.Creators)
		page.LiveRooms = slices.Clone(page.LiveRooms)
		result := searchResult{request: request, page: page, err: err, consumed: make(chan struct{})}
		select {
		case <-b.ctx.Done():
			return
		case b.results <- result:
		}
		select {
		case <-b.ctx.Done():
			return
		case <-result.consumed:
		}
	}
}

func validPage(page Page, request searchRequest) bool {
	if page.Number != request.page || page.TotalPages < 0 || page.TotalPages > math.MaxInt32 || page.TotalResults < 0 || page.TotalResults > math.MaxInt32 {
		return false
	}
	if request.options.Creators {
		if len(page.Videos) != 0 || len(page.LiveRooms) != 0 {
			return false
		}
	} else if request.options.Live {
		if len(page.Videos) != 0 || len(page.Creators) != 0 {
			return false
		}
	} else if len(page.Creators) != 0 || len(page.LiveRooms) != 0 {
		return false
	}
	for _, creator := range page.Creators {
		if creator.ID <= 0 || creator.Fans < 0 || creator.Videos < 0 || !boundedText(creator.Name, 1, 256) ||
			!boundedText(creator.Bio, 0, 4096) || !boundedText(creator.Certification, 0, 512) || !plainText(creator.AvatarID) {
			return false
		}
	}
	for _, room := range page.LiveRooms {
		if !ValidLiveRoom(room) {
			return false
		}
	}
	for _, video := range page.Videos {
		if !nonemptyIdentity(string(video.ID)) || !boundedText(video.Title, 1, 512) || !boundedText(video.Creator, 1, 256) ||
			!plainText(video.CoverID) || !plainText(video.AvatarID) || video.Duration <= 0 || video.Duration > 7*24*time.Hour {
			return false
		}
	}
	return true
}

func (b *Browser) failed(request searchRequest, err error) {
	b.state.Phase, b.state.LoadingMore, b.state.Error = SearchFailed, false, FailureCode(err)
	b.retry = &request
	b.retire()
}

func (b *Browser) accept(result searchResult) {
	defer close(result.consumed)
	if b.pending == nil || b.pending.request.generation != result.request.generation {
		return
	}
	err := result.err
	if failure := contextError(result.request.ctx); failure != nil {
		err = failure
	}
	if err == nil && !validPage(result.page, result.request) {
		err = InvalidResponse
	}
	if failure := contextError(result.request.ctx); failure != nil {
		err = failure
	}
	if err != nil {
		b.failed(result.request, err)
		return
	}
	b.state.Results = appendSearchRows(b.state.Results, result.page.Videos, func(v Summary) VideoID { return v.ID })
	b.state.Creators = appendSearchRows(b.state.Creators, result.page.Creators, func(c Creator) int64 { return c.ID })
	b.state.LiveRooms = appendSearchRows(b.state.LiveRooms, result.page.LiveRooms, func(r LiveRoom) int64 { return r.RoomID })
	b.state.Page, b.state.TotalPages, b.state.TotalResults = result.page.Number, result.page.TotalPages, result.page.TotalResults
	b.state.Phase, b.state.LoadingMore, b.state.Error = SearchReady, false, None
	b.state.AtLimit = b.state.Page >= 50 || len(b.state.Results)+len(b.state.Creators)+len(b.state.LiveRooms) >= 1000
	b.retire()
}

func appendSearchRows[T any, K comparable](rows, page []T, key func(T) K) []T {
	seen := make(map[K]bool, len(rows))
	for _, row := range rows {
		seen[key(row)] = true
	}
	for _, row := range page {
		if len(rows) >= 1000 {
			break
		}
		if id := key(row); !seen[id] {
			rows = append(rows, row)
			seen[id] = true
		}
	}
	return rows
}

func (b *Browser) Tick() {
	if !b.started || b.closed {
		return
	}
	if contextError(b.ctx) != nil {
		b.Close()
		return
	}
	if b.pending != nil {
		if err := contextError(b.pending.request.ctx); err != nil {
			b.failed(b.pending.request, err)
		}
	}
	select {
	case result := <-b.results:
		b.accept(result)
	default:
	}
}

// SearchRevision advances both when a request starts and when it settles.
func (b *Browser) SearchRevision() (uint64, SearchPhase) {
	return b.generation, b.state.Phase
}

func (b *Browser) Busy() bool { return b.pending != nil }

func (b *Browser) State() SearchState {
	state := b.state
	state.Results = copySummaries(state.Results)
	state.Creators = slices.Clone(state.Creators)
	state.LiveRooms = slices.Clone(state.LiveRooms)
	return state
}
func (b *Browser) Done() <-chan struct{} { return b.done }
func (b *Browser) Close() {
	if b.closed {
		return
	}
	b.closed = true
	b.retire()
	b.retry = nil
	b.state = SearchState{Phase: SearchClosed, Generation: b.generation, Results: []Summary{}}
	if b.cancel != nil {
		b.cancel()
	}
	if !b.started {
		close(b.done)
	}
}
