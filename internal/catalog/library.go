package catalog

import "time"

// LibrarySection identifies a signed-in video collection.
type LibrarySection uint8

const (
	Following LibrarySection = iota + 1
	CloudHistory
	WatchLater
	Favorites
)

type LibraryRequest struct {
	Section LibrarySection
	LibraryFilter
	Page          int
	Folder        int64
	ReloadFolders bool
	Offset        string
	Max, ViewAt   int64
}

type Folder struct {
	ID              int64
	Title           string
	Intro           string
	Private, Custom bool
}

type LibraryVideo struct {
	ArchiveID int64
	PartTitle string
	WatchedAt int64
	Summary
	Part      PartID
	Position  time.Duration
	Completed bool
}

// A zero Next ends pagination. Only the account owning the page may use it.
type LibraryPage struct {
	LibraryFilter
	HistoryPaused      bool
	HistoryStatusError Code
	Videos             []LibraryVideo
	Folders            []Folder
	Folder             int64
	Next               LibraryRequest
}

// SavedItem is a snapshot of one video's membership in one collection.
// Watch later has one destination, with folder ID zero.
type SavedItem struct {
	Video        VideoID
	ArchiveID    int64
	Section      LibrarySection
	Destinations []Destination
}

type Destination struct {
	Folder
	Saved bool
}

func (item SavedItem) Destination(id int64) (Destination, bool) {
	for _, target := range item.Destinations {
		if target.ID == id {
			return target, true
		}
	}
	return Destination{}, false
}
