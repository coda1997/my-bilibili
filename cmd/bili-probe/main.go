package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/danmaku"
	"my-bilibili/internal/adapters/bilibili/playback"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/adapters/credentials"
	"my-bilibili/internal/app"
	domain "my-bilibili/internal/catalog"
)

const (
	probeBudget   = 30 * time.Second
	probeDeadline = 2500 * time.Millisecond
	defaultBV     = "BV1xx411c7mD"
	defaultQuery  = "猫"
)

type options struct {
	signedIn bool
	query    string
	bvid     string
	budget   time.Duration
}

type result struct {
	Route      string `json:"route"`
	Status     string `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error"`
}

type report struct {
	Results []result `json:"results"`
}

type dependencies struct {
	roundTripper http.RoundTripper
	store        account.Store
}

type readOnlyTransport struct{ next http.RoundTripper }

func (rt readOnlyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("probe only permits GET")
	}
	return rt.next.RoundTrip(req)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, dependencies{store: credentials.New()}))
}

func run(args []string, out, diagnostics io.Writer, deps dependencies) int {
	fs := flag.NewFlagSet("bili-probe", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	signedIn := fs.Bool("signed-in", false, "restore and use the existing local Keychain session (read-only)")
	jsonOutput := fs.Bool("json", false, "write a machine-readable report")
	query := fs.String("query", defaultQuery, "public search query")
	bvid := fs.String("bvid", "", "video BV/av entry for detail and playback probes")
	recordDir := fs.String("record-dir", "", "write sanitized response fixtures to an existing directory")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		fmt.Fprintln(diagnostics, "usage: bili-probe [-signed-in] [-json] [-query text] [-bvid BV...] [-record-dir dir]")
		return 2
	}
	selectedBV := *bvid
	if selectedBV != "" {
		entry, err := domain.ParseEntry(selectedBV)
		if err != nil || entry.Kind != domain.BVEntry || entry.Page != 0 {
			fmt.Fprintln(diagnostics, "invalid -bvid; expected a BV identifier")
			return 2
		}
		selectedBV = entry.ID
	}
	if *query == "" || len(*query) > 512 || strings.TrimSpace(*query) == "" {
		fmt.Fprintln(diagnostics, "invalid -query")
		return 2
	}

	var recorder *responseRecorder
	if *recordDir != "" {
		var err error
		recorder, err = newResponseRecorder(*recordDir)
		if err != nil {
			fmt.Fprintln(diagnostics, "cannot use -record-dir; expected an existing regular directory")
			return 2
		}
	}
	rt := deps.roundTripper
	if rt == nil {
		rt = transportRoundTripper()
	}
	if recorder != nil {
		recorder.next = rt
		rt = recorder
	}

	results, err := execute(context.Background(), options{
		signedIn: *signedIn,
		query:    *query,
		bvid:     selectedBV,
	}, dependencies{roundTripper: rt, store: deps.store})
	if recorder != nil && recorder.Err() != nil {
		err = recorder.Err()
	}
	if err != nil {
		fmt.Fprintln(diagnostics, "probe could not complete safely")
		return 1
	}
	if *jsonOutput {
		if json.NewEncoder(out).Encode(report{Results: results}) != nil {
			fmt.Fprintln(diagnostics, "could not write probe report")
			return 1
		}
	} else {
		writeTable(out, results)
	}
	return reportExitCode(results)
}

func reportExitCode(results []result) int {
	for _, item := range results {
		if item.Status == "fail" || item.Error == "budget-exhausted" {
			return 1
		}
	}
	return 0
}

func transportRoundTripper() http.RoundTripper {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return &http.Transport{
		Proxy: nil, DisableKeepAlives: true,
		TLSHandshakeTimeout:   probeDeadline,
		ResponseHeaderTimeout: probeDeadline,
		Protocols:             protocols,
	}
}

func execute(parent context.Context, o options, deps dependencies) ([]result, error) {
	service := transport.New(readOnlyTransport{deps.roundTripper})
	defer func() {
		service.Close()
		<-service.Done()
	}()
	scope, err := service.Bind()
	if err != nil {
		return nil, err
	}
	var sessionErr error
	var material account.Material
	if o.signedIn {
		if deps.store == nil {
			sessionErr = account.Missing
		} else {
			loaded, loadErr := deps.store.Load()
			if loadErr != nil {
				sessionErr = loadErr
			} else {
				material = loaded
			}
		}
	}
	budget := o.budget
	if budget <= 0 {
		budget = probeBudget
	}
	ctx, cancel := context.WithTimeout(parent, budget)
	defer cancel()
	if o.signedIn && sessionErr == nil {
		if activateErr := service.Activate(1, material); activateErr != nil {
			sessionErr = activateErr
		} else {
			scope, err = service.Bind()
			if err != nil {
				return nil, err
			}
		}
	}
	signedActive := scope.State().Authenticated
	catalogClient := catalog.New(scope, nil)
	defer catalogClient.Close()

	results := make([]result, 0, 18)
	timed := func(name string, limit time.Duration, fn func(context.Context) error) {
		if ctx.Err() != nil {
			results = append(results, result{Route: name, Status: "skipped", Error: "budget-exhausted"})
			return
		}
		started := time.Now()
		routeCtx, stop := context.WithTimeout(ctx, limit)
		err := fn(routeCtx)
		stop()
		item := result{Route: name, Status: "pass", DurationMS: time.Since(started).Milliseconds(), Error: "none"}
		if err != nil {
			item.Status, item.Error = "fail", classify(err)
			if !signedActive && name == "CommentPage" && err == domain.LoginRequired {
				item.Status = "skipped"
			}
		}
		results = append(results, item)
	}
	add := func(name string, fn func(context.Context) error) {
		timed(name, probeDeadline, fn)
	}
	skip := func(name, reason string) {
		results = append(results, result{Route: name, Status: "skipped", Error: reason})
	}

	add("Nav", func(ctx context.Context) error {
		_, err := scope.JSON(ctx, transport.Nav, nil)
		return err
	})
	chosenBV := defaultBV
	add("Recommendations", func(ctx context.Context) error {
		items, err := catalogClient.Recommendations(ctx, 1)
		if err == nil && len(items) > 0 {
			chosenBV = string(items[0].ID)
		}
		return err
	})
	add("Search", func(ctx context.Context) error {
		page, err := catalogClient.Search(ctx, o.query, 1)
		if err == nil && len(page.Videos) > 0 {
			chosenBV = string(page.Videos[0].ID)
		}
		return err
	})

	if o.bvid != "" {
		chosenBV = o.bvid
	}
	entry, _ := domain.ParseEntry(chosenBV)
	var video domain.Video
	detailOK := false
	add("Detail", func(ctx context.Context) error {
		var err error
		video, err = catalogClient.Detail(ctx, entry)
		detailOK = err == nil
		return err
	})

	if detailOK {
		source, sourceErr := playback.NewSource(scope, catalogClient, entry)
		if sourceErr != nil {
			add("PlayURL", func(context.Context) error { return sourceErr })
		} else {
			add("PlayURL", func(ctx context.Context) error {
				if _, err := source.Detail(ctx); err != nil {
					return err
				}
				_, err := source.Resolve(ctx, app.ResolveRequest{Part: video.Parts[0].ID})
				return err
			})
		}
	} else {
		skip("PlayURL", "detail-unavailable")
	}

	var danmakuSource *danmaku.Source
	if detailOK {
		danmakuSource, err = danmaku.New(scope, video)
	}
	if !detailOK || err != nil {
		skip("DanmakuView", "detail-unavailable")
		skip("DanmakuSegment", "detail-unavailable")
	} else {
		if !signedActive {
			skip("DanmakuView", "login-required")
		} else {
			add("DanmakuView", func(ctx context.Context) error {
				_, err := danmakuSource.Metadata(ctx, domain.PartRef{Video: video.ID, Part: video.Parts[0].ID})
				return err
			})
		}
		add("DanmakuSegment", func(ctx context.Context) error {
			_, err := danmakuSource.Segment(ctx, domain.PartRef{Video: video.ID, Part: video.Parts[0].ID}, 1)
			return err
		})
	}

	if detailOK {
		add("Related", func(ctx context.Context) error {
			_, err := catalogClient.Related(ctx, video.ID)
			return err
		})
		add("Comments", func(ctx context.Context) error {
			_, err := catalogClient.Comments(ctx, video.ArchiveID)
			return err
		})
		var root, replyCount int64
		pagesOK := false
		timed("CommentPage", 4*probeDeadline, func(ctx context.Context) error {
			var limited error
			for _, sort := range []domain.CommentSort{domain.Hot, domain.Latest} {
				err := probePages(ctx, func(ctx context.Context, page int) (domain.CommentPage, error) {
					return catalogClient.CommentPage(ctx, video.ArchiveID, page, sort)
				}, func(c domain.Comment) {
					if c.ReplyCount > replyCount {
						root, replyCount = c.ID, c.ReplyCount
					}
				})
				if !signedActive && err == domain.LoginRequired {
					limited = err
					continue
				}
				if err != nil {
					return err
				}
			}
			pagesOK = limited == nil
			return limited
		})
		switch {
		case root != 0:
			timed("CommentReplies", 2*probeDeadline, func(ctx context.Context) error {
				return probePages(ctx, func(ctx context.Context, page int) (domain.CommentPage, error) {
					return catalogClient.CommentReplies(ctx, video.ArchiveID, root, page)
				}, nil)
			})
		case !pagesOK:
			skip("CommentReplies", "comment-page-unavailable")
		default:
			skip("CommentReplies", "no-replies-in-sampled-pages")
		}
	} else {
		skip("Related", "detail-unavailable")
		skip("Comments", "detail-unavailable")
		skip("CommentPage", "detail-unavailable")
		skip("CommentReplies", "detail-unavailable")
	}

	signedRoutes := []string{"Relation", "LibraryAccount", "Following", "CloudHistory", "WatchLater", "FavoriteFolders", "FavoriteVideos"}
	if !o.signedIn {
		for _, route := range signedRoutes {
			skip(route, "signed-in-not-requested")
		}
		return results, nil
	}
	if !signedActive {
		for _, route := range signedRoutes {
			results = append(results, result{Route: route, Status: "fail", Error: classify(sessionErr)})
		}
		return results, nil
	}
	if detailOK {
		add("Relation", func(ctx context.Context) error {
			_, err := catalogClient.Relation(ctx, video.ArchiveID)
			return err
		})
	} else {
		skip("Relation", "detail-unavailable")
	}
	add("LibraryAccount", func(ctx context.Context) error {
		_, err := scope.JSON(ctx, transport.LibraryAccount, nil)
		return err
	})
	add("Following", func(ctx context.Context) error {
		_, err := catalogClient.Library(ctx, domain.LibraryRequest{Section: domain.Following})
		return err
	})
	add("CloudHistory", func(ctx context.Context) error {
		_, err := catalogClient.Library(ctx, domain.LibraryRequest{Section: domain.CloudHistory})
		return err
	})
	add("WatchLater", func(ctx context.Context) error {
		_, err := catalogClient.Library(ctx, domain.LibraryRequest{Section: domain.WatchLater})
		return err
	})
	var folders []domain.Folder
	foldersReady := false
	add("FavoriteFolders", func(ctx context.Context) error {
		var err error
		folders, err = catalogClient.FavoriteFolders(ctx)
		foldersReady = err == nil
		return err
	})
	if !foldersReady {
		skip("FavoriteVideos", "favorite-folders-unavailable")
	} else if len(folders) == 0 {
		skip("FavoriteVideos", "no-favorite-folder")
	} else {
		add("FavoriteVideos", func(ctx context.Context) error {
			_, err := catalogClient.Library(ctx, domain.LibraryRequest{Section: domain.Favorites, Folder: folders[0].ID, Page: 1})
			return err
		})
	}
	return results, nil
}

// Follow at most one continuation per sort or thread. The display decoder
// tolerates missing metadata, but a nonempty live sample must exercise it.
func probePages(ctx context.Context, read func(context.Context, int) (domain.CommentPage, error), visit func(domain.Comment)) error {
	for n := 1; n <= 2; n++ {
		pageCtx, cancel := context.WithTimeout(ctx, probeDeadline)
		page, err := read(pageCtx, n)
		cancel()
		if err != nil {
			return err
		}
		for _, c := range page.Comments {
			if page.TotalCount == 0 || c.AuthorID == 0 || c.Published == 0 {
				return domain.InvalidResponse
			}
			if visit != nil {
				visit(c)
			}
		}
		if !page.HasMore {
			break
		}
	}
	return nil
}

func classify(err error) string {
	if err == nil {
		return "none"
	}
	if domainFailure := domain.FailureCode(err); domainFailure != domain.Unavailable {
		return string(domainFailure)
	}
	var accountCode account.Code
	if errors.As(err, &accountCode) {
		switch accountCode {
		case account.Missing:
			return "session-missing"
		case account.ExpiredSession:
			return "session-expired"
		case account.Storage:
			return "session-storage"
		case account.Timeout:
			return "timeout"
		case account.Network:
			return "network"
		case account.Invalid:
			return "invalid-session"
		}
	}
	return "unavailable"
}

func writeTable(out io.Writer, results []result) {
	fmt.Fprintln(out, "ROUTE                 STATUS   MS     ERROR")
	for _, item := range results {
		fmt.Fprintf(out, "%-21s %-8s %-6s %s\n", item.Route, item.Status, strconv.FormatInt(item.DurationMS, 10), item.Error)
	}
}
