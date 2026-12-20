package history

import "my-bilibili/internal/catalog"

// ResumeTarget overlays the most recent device visit on a copy of a library
// item. Cloud history has a watch timestamp. Watch later has no such clock.
func ResumeTarget(item catalog.LibraryVideo, records []Record) (catalog.LibraryVideo, bool) {
	for _, record := range records {
		if record.Ref.Video != item.ID {
			continue
		}
		if item.WatchedAt > 0 && item.WatchedAt > record.UpdatedAt.Unix() {
			break
		}
		item.Part, item.PartTitle = record.Ref.Part, record.PartTitle
		item.Duration, item.Position = record.Duration, record.Position
		item.Completed = record.Completed
		if record.Completed {
			item.Position = 0
		}
		return item, true
	}
	return item, false
}

func (m *Manager) ResumeTarget(item catalog.LibraryVideo) (catalog.LibraryVideo, bool) {
	return ResumeTarget(item, m.state.Records)
}
