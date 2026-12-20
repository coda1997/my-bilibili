package catalogview

import (
	"context"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
)

type perfSearchPage struct{ rows []catalog.Summary }

func (p perfSearchPage) Search(context.Context, string, int) (catalog.Page, error) {
	return catalog.Page{Number: 1, TotalPages: 1, TotalResults: len(p.rows), Videos: p.rows}, nil
}

func BenchmarkPerfSortedSearch(b *testing.B) {
	rows := make([]catalog.Summary, 1000)
	for i := range rows {
		row := summary(i + 1)
		row.Duration = time.Minute
		row.Views = int64(i * 263 % 997)
		rows[i] = row
	}
	browser, err := catalog.NewBrowser(perfSearchPage{rows})
	if err != nil {
		b.Fatal(err)
	}
	if err := browser.Start(b.Context()); err != nil {
		b.Fatal(err)
	}
	defer func() { browser.Close(); <-browser.Done() }()
	if err := browser.Search("视频"); err != nil {
		b.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for browser.State().Phase == catalog.SearchLoading {
		if time.Now().After(deadline) {
			b.Fatal("search did not finish")
		}
		browser.Tick()
		time.Sleep(time.Millisecond)
	}
	view, err := New(browser, func(catalog.Entry) error { return nil }, &fakeCovers{drawn: map[string]bool{}})
	if err != nil {
		b.Fatal(err)
	}
	defer view.Close()
	ui := gui.NewTester(func() { view.Render(gui.Current(), 800, 600) }, 800, 600)
	defer ui.Close()
	if err := ui.Click("播放量"); err != nil {
		b.Fatal(err)
	}
	ui.Frame()
	if got := view.rows.Peek(); len(got) != len(rows) || got[0].Views != 996 {
		b.Fatal("search did not sort the full fixture")
	}
	b.ReportAllocs()
	for b.Loop() {
		if !view.AcceptsInput() {
			b.Fatal("view unavailable")
		}
		view.Refresh()
	}
}
