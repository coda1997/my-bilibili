package catalog

import (
	"strings"
	"testing"
)

func TestDiscussionSortRetryAndOverlap(t *testing.T) {
	d := NewDiscussion(true)
	stale := d.Pending
	d.SelectSort(Latest)
	d.SelectSort(Hot)
	d.Complete(stale, CommentPage{Comments: []Comment{{ID: 9}}}, Comment{}, None)
	if d.Pending == nil || d.Pending == stale || len(d.Roots.Comments) != 0 {
		t.Fatal("accepted stale first page")
	}
	d.Complete(d.Pending, CommentPage{Sort: Hot, Page: 1, HasMore: true, Comments: []Comment{{ID: 1}, {ID: 1}}}, Comment{}, None)
	d.More(0)
	d.Complete(d.Pending, CommentPage{}, Comment{}, Network)
	if d.Roots.Error != Network || len(d.Roots.Comments) != 1 || d.Roots.Page != 1 {
		t.Fatal("lost prior comments on failure")
	}
	d.More(0)
	if d.Pending.Page != 2 || d.Pending.Sort != Hot {
		t.Fatal(d.Pending)
	}
	d.Complete(d.Pending, CommentPage{Sort: Hot, Page: 2, Comments: []Comment{{ID: 1}, {ID: 2}}}, Comment{}, None)
	d.More(0)
	if d.Pending != nil || len(d.Roots.Comments) != 2 || d.Roots.Comments[1].ID != 2 {
		t.Fatal(d.Roots)
	}
}

func TestDiscussionWritesAndPreviewStayConsistent(t *testing.T) {
	d := NewDiscussion(true)
	child := Comment{ID: 2, RootID: 1, ParentID: 1}
	d.Complete(d.Pending, CommentPage{Sort: Hot, Page: 1, Comments: []Comment{{ID: 1, ReplyCount: 1, Replies: []Comment{child}}}}, Comment{}, None)
	d.ToggleThread(1)
	d.Complete(d.Pending, CommentPage{Page: 1, Comments: []Comment{child}}, Comment{}, None)
	d.Like(child)
	req := d.Pending
	d.SelectSort(Latest)
	d.Like(child)
	d.Send(CommentPost{Message: "double"})
	if req == nil || d.Pending != req {
		t.Fatal("replaced an in-flight write")
	}
	d.Complete(req, CommentPage{}, Comment{}, Network)
	if d.WriteError != Network || d.Roots.Comments[0].Replies[0].Liked {
		t.Fatal("failed like was committed")
	}
	d.Like(child)
	d.Complete(d.Pending, CommentPage{}, Comment{}, None)
	if !d.Roots.Comments[0].Replies[0].Liked || d.Threads[1].Comments[0].Likes != 1 {
		t.Fatal("preview and thread disagree")
	}
	d.Send(CommentPost{RootID: 1, ParentID: 2, Message: "  " + strings.Repeat("中", 1000) + "  "})
	if d.Pending == nil || d.Pending.Post.Message != strings.Repeat("中", 1000) {
		t.Fatal("invalid rune limit or trim")
	}
	d.Complete(d.Pending, CommentPage{}, Comment{ID: 3, RootID: 1, ParentID: 2}, None)
	if d.Threads[1].Comments[0].ID != 3 || d.Roots.Comments[0].ReplyCount != 2 || d.Roots.Comments[0].Replies[0].ID != 3 {
		t.Fatal("missing posted reply")
	}
}
