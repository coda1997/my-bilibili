package history

import (
	"testing"
	"time"

	"my-bilibili/internal/catalog"
)

func TestLibraryResumeUsesLatestVisitAndKeepsItsPart(t *testing.T) {
	remote := catalog.LibraryVideo{Summary: catalog.Summary{ID: "BV1", Duration: time.Minute}, Part: "1", Position: 45 * time.Second, WatchedAt: 10}
	local := Record{Ref: catalog.PartRef{Video: "BV1", Part: "2"}, Duration: time.Minute, Position: 5 * time.Second, UpdatedAt: time.Unix(12, 0)}
	records := []Record{local}
	if target, ok := ResumeTarget(remote, records); !ok || target.Part != "2" || target.Position != 5*time.Second {
		t.Fatal("newer local visit lost to a higher position on another part")
	}
	remote.WatchedAt = 13
	if target, ok := ResumeTarget(remote, records); ok || target != remote {
		t.Fatal("newer cloud visit ignored")
	}
	records[0].Completed = true
	remote.WatchedAt = 0
	if target, ok := ResumeTarget(remote, records); !ok || target.Position != 0 || !target.Completed || target.Part != "2" {
		t.Fatal("completed local visit did not offer replay")
	}
}
