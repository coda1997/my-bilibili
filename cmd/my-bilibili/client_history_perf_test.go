package main

import (
	"fmt"
	"testing"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/history"
)

// Reading the window status should cost the same with a full history as with
// an empty one. Use the production manager to include accidental row copies.
func BenchmarkPerfHistoryStatus(b *testing.B) {
	store := &coreHistoryStore{}
	for i := range 500 {
		id := catalog.VideoID(fmt.Sprintf("BV%010d", i+1))
		store.records = append(store.records, history.Record{
			Ref: catalog.PartRef{Video: id, Part: "101"}, Title: "测试视频", PartTitle: "第一部分",
			Position: 19 * time.Second, Duration: 30 * time.Second, UpdatedAt: time.Unix(int64(i), 0),
		})
	}
	manager, err := history.New(store)
	if err != nil {
		b.Fatal(err)
	}
	if err := manager.Start(); err != nil {
		b.Fatal(err)
	}
	wait := func(phase history.Phase) {
		deadline := time.Now().Add(3 * time.Second)
		for manager.State().Phase != phase {
			if time.Now().After(deadline) {
				b.Fatalf("history did not reach %s", phase)
			}
			manager.Tick()
			time.Sleep(time.Millisecond)
		}
	}
	b.Cleanup(func() { manager.RequestClose(false); wait(history.Done) })
	wait(history.Ready)
	if len(manager.State().Records) != 500 {
		b.Fatal("incomplete history")
	}
	a := clientApplication{core: &clientCore{account: account.New(&coreGateway{}, &coreAccountStore{}), history: manager}}
	b.ReportAllocs()
	for b.Loop() {
		if a.status().HistoryPhase != history.Ready {
			b.Fatal("history unavailable")
		}
	}
}
