package catalog

import "time"

// LibrarySection identifies a signed-in, read-only video collection.
type LibrarySection uint8

const (
	Following LibrarySection = iota + 1
	CloudHistory
	WatchLater
	Favorites
)

type LibraryRequest struct {
	Section       LibrarySection
	Page          int
	Folder        int64
	ReloadFolders bool
	Offset        string
	Max, ViewAt   int64
}

type Folder struct {
	ID    int64
	Title string
}

type LibraryVideo struct {
	Summary
	Part      PartID
	Position  time.Duration
	Completed bool
}

// A zero Next ends pagination. Only the account owning the page may use it.
type LibraryPage struct {
	Videos  []LibraryVideo
	Folders []Folder
	Folder  int64
	Next    LibraryRequest
}
