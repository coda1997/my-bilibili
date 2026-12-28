package catalog

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type FavoriteOrder uint8

const (
	RecentlySaved FavoriteOrder = iota
	MostPlayed
	NewlyPublished
)

type LibraryFilter struct {
	Keyword string
	Order   FavoriteOrder
}

func (f LibraryFilter) Valid(section LibrarySection) bool {
	if f.Order > NewlyPublished || f.Order != RecentlySaved && section != Favorites {
		return false
	}
	if f.Keyword == "" {
		return true
	}
	q, err := ValidateQuery(f.Keyword)
	return (section == Favorites || section == CloudHistory) && err == nil && q == f.Keyword
}

type LibraryOperation uint8

const (
	DeleteVisit LibraryOperation = iota + 1
	ClearHistory
	PauseHistory
	ResumeHistory
	CreateFolder
	EditFolder
	DeleteFolder
	RemoveFavorites
	MoveFavorites
	CopyFavorites
	CleanFavorites
	ClearWatchLater
	RemoveWatched
)

type LibraryChange struct {
	Kind           LibraryOperation
	Folder, Target int64
	Archives       []int64
	Title, Intro   string
	Private        bool
}

const (
	FolderTitleLimit   = 20
	FolderIntroLimit   = 200
	FavoriteBatchLimit = 100
)

func (c LibraryChange) Section() LibrarySection {
	switch c.Kind {
	case DeleteVisit, ClearHistory, PauseHistory, ResumeHistory:
		return CloudHistory
	case CreateFolder, EditFolder, DeleteFolder, RemoveFavorites, MoveFavorites, CopyFavorites, CleanFavorites:
		return Favorites
	case ClearWatchLater, RemoveWatched:
		return WatchLater
	}
	return 0
}

func (c LibraryChange) Valid() bool {
	if c.Section() == 0 || c.Folder < 0 || (c.Folder != 0) != (c.Section() == Favorites && c.Kind != CreateFolder) {
		return false
	}
	transfer := c.Kind == MoveFavorites || c.Kind == CopyFavorites
	if c.Target < 0 || (c.Target != 0) != transfer || transfer && c.Target == c.Folder {
		return false
	}
	if c.Kind == CreateFolder || c.Kind == EditFolder {
		valid := func(s string, limit int) bool {
			return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && !strings.ContainsFunc(s, unicode.IsControl)
		}
		if c.Title == "" || strings.TrimSpace(c.Title) != c.Title || !valid(c.Title, FolderTitleLimit) || !valid(c.Intro, FolderIntroLimit) {
			return false
		}
	} else if c.Title != "" || c.Intro != "" || c.Private {
		return false
	}
	if transfer || c.Kind == RemoveFavorites {
		if len(c.Archives) == 0 || len(c.Archives) > FavoriteBatchLimit {
			return false
		}
	} else if c.Kind == DeleteVisit {
		return len(c.Archives) == 1 && c.Archives[0] > 0
	} else {
		return len(c.Archives) == 0
	}
	for i, id := range c.Archives {
		if id <= 0 || slices.Contains(c.Archives[:i], id) {
			return false
		}
	}
	return true
}

func (p LibraryPage) SelectedFolder() Folder {
	for _, f := range p.Folders {
		if f.ID == p.Folder {
			return f
		}
	}
	return Folder{}
}

// Allows binds a command to the displayed snapshot, not just the account.
func (p *LibraryPage) Allows(c LibraryChange) bool {
	if p == nil || !c.Valid() || c.Folder != 0 && c.Folder != p.Folder {
		return false
	}
	switch c.Kind {
	case EditFolder, DeleteFolder:
		return p.SelectedFolder().Custom
	case PauseHistory, ResumeHistory:
		return p.HistoryStatusError == None && p.HistoryPaused == (c.Kind == ResumeHistory)
	}
	if c.Target != 0 && !slices.ContainsFunc(p.Folders, func(f Folder) bool { return f.ID == c.Target }) {
		return false
	}
	for _, id := range c.Archives {
		if !slices.ContainsFunc(p.Videos, func(v LibraryVideo) bool { return v.ArchiveID == id }) {
			return false
		}
	}
	return true
}
