package catalog

import "slices"

type CommentAction uint8

const (
	LoadComments CommentAction = iota
	LikeComment
	SendComment
)

// CommentRequest is immutable once queued. Its identity distinguishes even
// successive requests for the same page after switching sort twice.
type CommentRequest struct {
	Action CommentAction
	Sort   CommentSort
	Page   int
	RootID int64
	ID     int64
	Like   bool
	Post   CommentPost
}

type CommentThread struct {
	CommentPage
	Expanded bool
	Error    Code
}

// Discussion belongs to a single video visit and is only mutated on the UI
// thread. Reads may be superseded; writes must finish before another action.
type Discussion struct {
	SignedIn   bool
	Roots      CommentThread
	Threads    map[int64]*CommentThread
	Pending    *CommentRequest
	LastWrite  CommentAction
	WriteError Code
}

func NewDiscussion(signedIn bool) *Discussion {
	d := &Discussion{SignedIn: signedIn}
	d.SelectSort(Hot)
	return d
}

func (d *Discussion) Writing() bool {
	return d.Pending != nil && d.Pending.Action != LoadComments
}

func (d *Discussion) SelectSort(sort CommentSort) {
	if sort != Hot && sort != Latest || d.Threads != nil && d.Roots.Sort == sort || d.Writing() {
		return
	}
	d.Roots = CommentThread{CommentPage: CommentPage{Sort: sort}}
	d.Threads = make(map[int64]*CommentThread)
	d.Pending = nil
	d.More(0)
}

func (d *Discussion) thread(root int64) *CommentThread {
	if root == 0 {
		return &d.Roots
	}
	return d.Threads[root]
}

func (d *Discussion) More(root int64) {
	t := d.thread(root)
	if d.Pending != nil || t == nil || t.Page != 0 && !t.HasMore {
		return
	}
	t.Error = None
	d.Pending = &CommentRequest{Action: LoadComments, RootID: root, Page: t.Page + 1, Sort: d.Roots.Sort}
}

func (d *Discussion) ToggleThread(root int64) {
	t := d.Threads[root]
	if t == nil {
		if d.Pending != nil || root <= 0 {
			return
		}
		t = &CommentThread{}
		d.Threads[root] = t
	}
	t.Expanded = !t.Expanded
	if t.Expanded && t.Page == 0 {
		d.More(root)
	}
}

func (d *Discussion) Like(c Comment) {
	if d.Pending != nil || !d.SignedIn || c.ID <= 0 {
		return
	}
	d.LastWrite, d.WriteError = LikeComment, None
	d.Pending = &CommentRequest{Action: LikeComment, ID: c.ID, RootID: c.RootID, Like: !c.Liked}
}

func (d *Discussion) Send(post CommentPost) {
	if d.Pending != nil || !d.SignedIn {
		return
	}
	d.LastWrite, d.WriteError = SendComment, None
	valid, err := post.Validate()
	if err != nil {
		d.WriteError = FailureCode(err)
		return
	}
	d.Pending = &CommentRequest{Action: SendComment, Post: valid}
}

func (d *Discussion) Complete(req *CommentRequest, page CommentPage, posted Comment, code Code) {
	if req == nil || d.Pending != req {
		return
	}
	d.Pending = nil
	if req.Action == LoadComments {
		t := d.thread(req.RootID)
		t.Error = code
		if code == None {
			page.Comments = appendUnique(t.Comments, page.Comments)
			t.CommentPage = page
		}
		return
	}
	d.WriteError = code
	if code != None {
		return
	}
	if req.Action == LikeComment {
		if req.RootID == 0 {
			updateLike(d.Roots.Comments, req)
		} else {
			for _, root := range d.Roots.Comments {
				if root.ID == req.RootID {
					updateLike(root.Replies, req)
				}
			}
			if t := d.Threads[req.RootID]; t != nil {
				updateLike(t.Comments, req)
			}
		}
		return
	}
	if posted.RootID == 0 {
		d.Roots.Comments = slices.Insert(d.Roots.Comments, 0, posted)
		d.Roots.TotalCount++
		return
	}
	for i := range d.Roots.Comments {
		root := &d.Roots.Comments[i]
		if root.ID == posted.RootID {
			root.ReplyCount++
			root.Replies = slices.Insert(root.Replies, 0, posted)
			root.Replies = root.Replies[:min(3, len(root.Replies))]
			if t := d.Threads[root.ID]; t != nil {
				t.Comments = slices.Insert(t.Comments, 0, posted)
				t.TotalCount++
			}
			break
		}
	}
}

func updateLike(items []Comment, req *CommentRequest) {
	for i := range items {
		c := &items[i]
		if c.ID == req.ID && c.Liked != req.Like {
			c.Liked = req.Like
			if c.Liked {
				c.Likes++
			} else {
				c.Likes = max(0, c.Likes-1)
			}
		}
	}
}

func appendUnique(items, more []Comment) []Comment {
	seen := make(map[int64]bool, len(items)+len(more))
	for _, c := range items {
		seen[c.ID] = true
	}
	for _, c := range more {
		if !seen[c.ID] {
			items = append(items, c)
			seen[c.ID] = true
		}
	}
	return items
}
