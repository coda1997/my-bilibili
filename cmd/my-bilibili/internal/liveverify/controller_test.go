package liveverify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/app"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/danmaku"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

type verifyMachine struct {
	t                                                               *testing.T
	r                                                               *Run
	v                                                               *Controller
	s                                                               Snapshot
	now                                                             time.Time
	searches, opens, parts, qualities, plays, pauses, seeks, closes int
	entry                                                           catalog.Entry
	options                                                         app.Options
	seek                                                            time.Duration
	engines                                                         []*verificationFakeEngine
	generation                                                      uint64
}

func newVerifyActionMachine(t *testing.T, fields map[string]any) *verifyMachine {
	t.Helper()
	plan, err := parseVerificationPlan(verifyTestJSON(t, fields))
	if err != nil {
		t.Fatal(err)
	}
	r := verifyTestBudget(t, verificationCounts{})
	r.plan = plan
	r.runDirectory = t.TempDir()
	return newVerifyMachine(t, r)
}

func newVerifyMachine(t *testing.T, r *Run) *verifyMachine {
	t.Helper()
	m := &verifyMachine{t: t, r: r, now: r.started.Add(time.Millisecond)}
	r.now = func() time.Time { return m.now }
	m.s = Snapshot{Account: account.State{Phase: account.SignedIn, Stored: true, Restored: true, SessionEpoch: 1}, Search: catalog.SearchState{Phase: catalog.SearchInitial}, ScopeRevision: 1, PlayerMounted: true, WindowVisible: true}
	actions := Actions{Snapshot: func() Snapshot { return m.s },
		Search: func(query string) error {
			m.searches++
			m.s.Search = catalog.SearchState{Phase: catalog.SearchReady, Query: query, Generation: 1, Page: 1, Results: []catalog.Summary{{ID: verifyTestVideo, Title: verifyTestPrivate}}}
			return nil
		},
		Open: func(entry catalog.Entry, options app.Options) error {
			m.opens++
			m.entry, m.options = entry, options
			m.s.Navigation++
			m.s.Player = app.State{DetailPhase: app.DetailReady, Video: catalog.Video{ID: catalog.VideoID(entry.ID), Title: verifyTestPrivate, Creator: "Original creator", Parts: []catalog.Part{{ID: "101", Title: "Original first", Duration: time.Minute}, {ID: "102", Title: "Original second", Duration: time.Minute}}}, SelectedPart: "101", Volume: 1, Rate: 1}
			return nil
		},
		SelectPart: func(part catalog.PartID) error { m.parts++; m.native(part, "80", 0); return nil },
		SelectQuality: func(quality app.QualityID) error {
			m.qualities++
			position := m.s.Player.Playback.Position
			m.native(m.s.Player.PlaybackPart, quality, position)
			return nil
		},
		Play: func() error { m.plays++; m.native(m.s.Player.SelectedPart, "80", 0); return nil },
		Pause: func() error {
			m.pauses++
			m.s.Player.DesiredPlaying = false
			m.s.Player.Playback.State = playback.Paused
			return nil
		},
		Seek:         func(at time.Duration) error { m.seeks++; m.seek = at; return nil },
		RequestClose: func() { m.closes++ },
	}
	v, err := NewController(r, actions)
	if err != nil {
		t.Fatal("machine controller constructor failed")
	}
	m.v = v
	return m
}
func (m *verifyMachine) native(part catalog.PartID, quality app.QualityID, position time.Duration) {
	if len(m.engines) > 0 {
		if m.engines[len(m.engines)-1].Close() != nil {
			m.t.Fatal("synthetic old engine close failed")
		}
	}
	e := &verificationFakeEngine{}
	opener := m.r.Opener(verificationOpenFunc(func(context.Context, playback.Input) (playback.Engine, error) { return e, nil }))
	if _, err := opener.Open(context.Background(), playback.Input{URL: "https://video.example.test/synthetic-only.m4s", AudioURL: "https://audio.example.test/synthetic-only.m4s"}); err != nil {
		m.t.Fatal("machine exceeded admitted native budget")
	}
	m.engines = append(m.engines, e)
	m.generation++
	m.s.Player.SelectedPart, m.s.Player.PlaybackPart = part, part
	m.s.Player.SelectedQuality, m.s.Player.PlaybackQuality = quality, quality
	m.s.Player.Qualities = []app.Quality{{ID: "80", Label: "1080P", Width: 1920, Height: 1080}, {ID: "64", Label: "720P", Width: 1280, Height: 720}}
	m.s.Player.Playback = playback.Snapshot{Generation: m.generation, State: playback.Paused, Position: position, Duration: 30666 * time.Millisecond, Rate: 1, Volume: 1}
	m.s.Player.DesiredPlaying = true
	m.s.Player.Resuming = false
	m.s.VideoTrack, m.s.AudioTrack, m.s.ExpectedAudio, m.s.PicturePresented = true, true, true, false
	m.s.Resources = mpv.Resources{Cores: 1, Renderers: 1, Workers: 1}
	m.s.Danmaku = danmaku.LoadState{}
	m.s.DanmakuWindowAccepted = false
	m.s.VisibleComments, m.s.TextLayouts = 0, 0
}
func (m *verifyMachine) tick() { m.now = m.now.Add(100 * time.Millisecond); m.v.Tick(m.now) }
func (m *verifyMachine) playing(position time.Duration) {
	m.s.Player.Playback.State = playback.Playing
	m.s.Player.Playback.Position = position
	m.s.PicturePresented = true
	m.tick()
}
func (m *verifyMachine) beginFirst() {
	m.tick()
	m.tick()
	m.tick()
	if m.v.phase != "play-initial" {
		m.t.Fatal("first launch did not reach explicit Play")
	}
}
func (m *verifyMachine) firstProof() { m.playing(time.Second); m.playing(1200 * time.Millisecond) }
func (m *verifyMachine) comments(visible int) {
	m.s.Danmaku = danmaku.LoadState{Phase: danmaku.LoadReady, Ref: catalog.PartRef{Video: m.s.Player.Video.ID, Part: m.s.Player.PlaybackPart}, Generation: m.s.Player.Playback.Generation, Revision: 1, Segment: 1, CachedSegments: 1, Entries: 1, TextBytes: 12}
	m.s.DanmakuWindowAccepted = true
	m.s.VisibleComments, m.s.TextLayouts = visible, visible
}
func (m *verifyMachine) closeActual() {
	if len(m.engines) > 0 {
		if m.engines[len(m.engines)-1].Close() != nil {
			m.t.Fatal("synthetic current engine close failed")
		}
	}
	m.s.Closing = true
	m.s.Closed = true
	m.s.PendingOwners = 0
	m.s.Account.Phase = account.Done
	m.s.Account.SessionEpoch = 0
	m.s.Search.Phase = catalog.SearchClosed
	m.s.Search.Results = nil
	m.s.Player.Playback.State = playback.Closed
	m.s.Player.DesiredPlaying, m.s.Player.Resuming = false, false
	m.s.Player.ResolvingPart = ""
	m.s.Resources = mpv.Resources{}
	m.s.VideoTrack, m.s.AudioTrack, m.s.PicturePresented = false, false, false
	m.s.WindowVisible, m.s.PlayerMounted = false, false
	m.s.Danmaku = danmaku.LoadState{Phase: danmaku.LoadClosed}
	m.s.DanmakuWindowAccepted = false
	m.s.VisibleComments, m.s.TextLayouts = 0, 0
}
func (m *verifyMachine) finish() ([]previewbundle.LiveReceipt, []byte, error) {
	report := m.v.Report(m.s)
	var output bytes.Buffer
	err := m.r.Finish(report, &output)
	rows, parseErr := previewbundle.ParseLiveReceipts(output.Bytes())
	if parseErr != nil {
		m.t.Fatal("machine emitted malformed/incomplete receipt stream")
	}
	return rows, output.Bytes(), err
}
func (m *verifyMachine) completeFirst() {
	m.beginFirst()
	m.firstProof()
	if m.v.phase == "play-part" {
		m.playing(time.Second)
		m.playing(1200 * time.Millisecond)
	}
	if m.v.phase == "play-quality" {
		m.playing(1300 * time.Millisecond)
		m.playing(1400 * time.Millisecond)
	}
	if m.v.phase != "danmaku" {
		m.t.Fatal("fixed bounded replacements did not finish")
	}
	m.comments(1)
	m.tick()
	if m.v.phase != "pause" || m.pauses != 1 {
		m.t.Fatal("danmaku acceptance did not pause for observed progress")
	}
	m.tick()
	if !m.v.stopped || !m.v.complete || m.closes != 1 {
		m.t.Fatal("confirmed pause did not request exactly one close")
	}
}
func TestVerificationSingleLaunchUsesSafeReceipts(t *testing.T) {
	f := verifyTestPaths(t)
	p := verifyTestPlan(1)
	p["query"] = verifyTestPrivate
	p["part_page"], p["quality_index"] = 2, 2
	f.writePlan(t, p)
	first := newVerifyMachine(t, f.prepare(t))
	first.completeFirst()
	if first.opens != 1 || first.searches != 1 || first.plays != 1 || first.parts != 1 || first.qualities != 1 || first.r.budget.snapshot().MediaOpens != 3 {
		t.Fatal("first launch actions or attempt bounds changed")
	}
	first.closeActual()
	rows, output, err := first.finish()
	if err != nil || rows[len(rows)-1].Result != "pass" {
		t.Fatal("first complete loop failed")
	}
	for _, e := range first.engines {
		if e.closed != 1 {
			t.Fatal("first native engines were not actually retired")
		}
	}
	if bytes.Contains(output, []byte(verifyTestPrivate)) || bytes.Contains(output, []byte(verifyTestVideo)) || bytes.Contains(output, []byte("https://")) {
		t.Fatal("public receipts leaked identity/content/location")
	}
	if files, err := os.ReadDir(first.r.runDirectory); err != nil || len(files) != 0 {
		t.Fatal("verification persisted a playback checkpoint", err)
	}
	if run, err := prepareVerification(f.planPath, f.directory, f.executable); err == nil || run != nil {
		t.Fatal("completed run reused")
	}
}

func TestVerificationPlayRequiresPictureVisibilityExpectedAudioAndProgress(t *testing.T) {
	for _, kind := range []string{"no-picture", "not-mounted", "minimized", "missing-audio", "unexpected-audio", "no-progress", "no-core", "stale-generation"} {
		t.Run(kind, func(t *testing.T) {
			m := newVerifyActionMachine(t, verifyTestPlan(1))
			m.beginFirst()
			for i := 0; i < 3; i++ {
				m.s.Player.Playback.State = playback.Playing
				m.s.Player.Playback.Position = time.Second + time.Duration(i)*100*time.Millisecond
				m.s.PicturePresented = true
				switch kind {
				case "no-picture":
					m.s.PicturePresented = false
				case "not-mounted":
					m.s.PlayerMounted = false
				case "minimized":
					m.s.WindowVisible = false
				case "missing-audio":
					m.s.AudioTrack = false
				case "unexpected-audio":
					m.s.ExpectedAudio = false
				case "no-progress":
					m.s.Player.Playback.Position = time.Second
				case "no-core":
					m.s.Resources.Cores = 0
				case "stale-generation":
					m.s.Player.Playback.Generation = 0
				}
				m.tick()
			}
			if m.v.phase != "play-initial" || m.pauses != 0 || m.v.complete {
				t.Fatal("tracks/time or command intent replaced actual picture/progress proof")
			}
			m.now = m.r.started.Add(verificationProcessLimit)
			m.v.Tick(m.now)
			if !m.v.stopped || m.closes != 1 || m.v.failure != string(catalog.Timeout) {
				t.Fatal("missing native proof escaped bounded stop")
			}
		})
	}
}

func TestVerificationOptionalIndicesAndRefusalsNeverSubstituteOrRetry(t *testing.T) {
	for _, kind := range []string{"result-index", "part-index", "quality-index", "refusal", "epoch", "navigation", "unknown-action-error"} {
		t.Run(kind, func(t *testing.T) {
			p := verifyTestPlan(1)
			if kind == "result-index" {
				p["video_id"], p["selected_result"] = "", 2
			}
			if kind == "part-index" {
				p["part_page"] = 3
			}
			if kind == "quality-index" {
				p["quality_index"] = 3
			}
			m := newVerifyActionMachine(t, p)
			if kind == "unknown-action-error" {
				m.v.actions.Search = func(string) error { return errors.New(verifyTestPrivate) }
			}
			m.tick()
			m.tick()
			if kind != "result-index" && kind != "unknown-action-error" {
				m.tick()
				switch kind {
				case "refusal":
					m.s.Player.SelectionError = catalog.Restricted
				case "epoch":
					m.s.Account.SessionEpoch++
				case "navigation":
					m.s.Navigation++
				}
				m.firstProof()
			}
			if !m.v.stopped || m.closes != 1 || m.v.failure == "" || strings.Contains(m.v.failure, verifyTestPrivate) {
				t.Fatal("unavailable selection/refusal/obsolete state did not stop safely")
			}
			before := m.r.budget.snapshot().MediaOpens
			m.tick()
			m.tick()
			if m.closes != 1 || m.r.budget.snapshot().MediaOpens != before {
				t.Fatal("stopped plan retried actions or media")
			}
		})
	}
}

func TestVerificationDanmakuSeekRequiresObservedPositionPictureAndNewProgress(t *testing.T) {
	m := newVerifyActionMachine(t, verifyTestPlan(1))
	m.beginFirst()
	m.firstProof()
	m.comments(0)
	m.s.HasFirstComment = true
	m.s.FirstComment = 5 * time.Second
	m.tick()
	if m.seeks != 1 || m.seek != 5*time.Second || m.v.phase != "danmaku" {
		t.Fatal("fixed first-comment seek was not bounded and explicit")
	}
	m.s.VisibleComments = 1
	m.s.TextLayouts = 1
	m.s.Player.Playback.Position += 100 * time.Millisecond
	m.tick()
	m.s.Player.Playback.Position += 100 * time.Millisecond
	m.tick()
	if m.pauses != 0 {
		t.Fatal("requested seek target accepted before native position")
	}
	m.s.Player.Playback.Position = 5 * time.Second
	m.s.PicturePresented = false
	m.tick()
	m.s.Player.Playback.Position += 100 * time.Millisecond
	m.tick()
	if m.pauses != 0 {
		t.Fatal("seek advanced without current painted picture")
	}
	m.s.PicturePresented = true
	m.tick()
	m.s.Player.Playback.Position += 100 * time.Millisecond
	m.tick()
	if m.seeks != 1 || m.pauses != 1 || !m.v.danmakuLoaded {
		t.Fatal("confirmed seek/paint/progression did not accept actual visible comments")
	}
	for _, kind := range []string{"bad-time", "unconfirmed", "old-window"} {
		m := newVerifyActionMachine(t, verifyTestPlan(1))
		m.beginFirst()
		m.firstProof()
		m.comments(0)
		m.s.HasFirstComment = true
		m.s.FirstComment = 5 * time.Second
		if kind == "bad-time" {
			m.s.FirstComment = m.s.Player.Playback.Duration
		}
		if kind == "old-window" {
			m.s.Danmaku.Generation++
		}
		m.tick()
		if kind == "unconfirmed" {
			m.now = m.now.Add(5 * time.Second)
			m.v.Tick(m.now)
		}
		if kind == "old-window" {
			if m.seeks != 0 || m.v.danmakuLoaded {
				t.Fatal("old window supplied a live seek or proof")
			}
		} else if !m.v.stopped || m.pauses != 0 {
			t.Fatal("invalid/unconfirmed seek became successful comment proof")
		}
	}
}

type verificationFailWriter struct{}

func (verificationFailWriter) Write([]byte) (int, error) { return 0, errors.New(verifyTestPrivate) }

func TestVerificationFinalizationPreservesCleanupAndReceiptFailures(t *testing.T) {
	for _, kind := range []string{"pending-owner", "native-resource", "old-picture", "old-window", "deadline", "writer"} {
		t.Run(kind, func(t *testing.T) {
			r, _ := verifyTestRun(t)
			m := newVerifyMachine(t, r)
			m.completeFirst()
			m.closeActual()
			switch kind {
			case "pending-owner":
				m.s.PendingOwners = 1
			case "native-resource":
				m.s.Resources.Workers = 1
			case "old-picture":
				m.s.PicturePresented = true
			case "old-window":
				m.s.DanmakuWindowAccepted = true
			case "deadline":
				m.now = r.started.Add(verificationProcessLimit)
			}
			report := m.v.Report(m.s)
			var output bytes.Buffer
			var writer io.Writer = &output
			if kind == "writer" {
				writer = verificationFailWriter{}
			}
			if err := r.Finish(report, writer); err == nil {
				t.Fatal("cleanup/receipt uncertainty became successful verification")
			} else {
				verifyTestSafe(t, err)
			}
			if kind != "writer" {
				rows, err := previewbundle.ParseLiveReceipts(output.Bytes())
				if err != nil || rows[len(rows)-1].Result != "fail" {
					t.Fatal("final failure was not retained in strict closed receipt")
				}
			}
			if r.Finish(report, &bytes.Buffer{}) != catalog.Closed {
				t.Fatal("finalization retried an owned completion")
			}
		})
	}
}

func TestVerificationPrivateSnapshotsAndErrorsCannotBecomeDiagnostics(t *testing.T) {
	m := newVerifyActionMachine(t, verifyTestPlan(1))
	r := m.r
	m.s.Search.Query = verifyTestPrivate
	m.s.Player.Video.Title = verifyTestPrivate
	for _, value := range []any{m.s, m.v, Report{failure: verifyTestPrivate}, r} {
		if strings.Contains(fmt.Sprintf("%#v", value), verifyTestPrivate) || strings.Contains(fmt.Sprintf("%+v", value), verifyTestVideo) {
			t.Fatal("private controller state formatted")
		}
		data, err := json.Marshal(value)
		if err != nil || string(data) != "null" {
			t.Fatal("private controller state serialized")
		}
	}
	if verificationError(errors.New(verifyTestPrivate)) != string(catalog.Unavailable) || verificationError(catalog.Code(verifyTestPrivate)) != string(catalog.Unavailable) {
		t.Fatal("unknown error escaped fixed receipt boundary")
	}
	if _, err := os.Stat(filepath.Join(r.runDirectory, "continuation.json")); !os.IsNotExist(err) {
		t.Fatal("unstarted controller created continuation")
	}
}
