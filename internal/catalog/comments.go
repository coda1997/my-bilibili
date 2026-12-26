package catalog

import (
	"strings"
	"unicode/utf8"
)

type CommentSort int

const (
	Latest CommentSort = 0
	Hot    CommentSort = 2

	CommentPageSize = 20
	ReplyPageSize   = 10
	MaxCommentRunes = 1000
)

type Comment struct {
	ID, ParentID, RootID      int64
	AuthorID, Published       int64
	Author, Message, AvatarID string
	Likes, ReplyCount         int64
	Liked                     bool
	Replies                   []Comment
}

type CommentPage struct {
	Comments   []Comment
	Sort       CommentSort
	Page       int
	TotalCount int64
	HasMore    bool
}

type CommentPost struct {
	RootID, ParentID int64
	Message          string
}

func (p CommentPost) Validate() (CommentPost, error) {
	p.Message = strings.TrimSpace(p.Message)
	if p.RootID < 0 || p.ParentID < 0 || (p.RootID == 0) != (p.ParentID == 0) ||
		!nonemptyIdentity(p.Message) || utf8.RuneCountInString(p.Message) > MaxCommentRunes {
		return CommentPost{}, Invalid
	}
	return p, nil
}
