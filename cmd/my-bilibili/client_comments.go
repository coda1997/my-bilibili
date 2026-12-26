package main

import (
	"context"

	"my-bilibili/internal/catalog"
)

// The visit owns one operation at a time. Keep even a superseded read until
// it exits, so the existing visit retirement barrier joins every worker.
type commentWork struct {
	done   chan struct{}
	cancel context.CancelFunc
	req    *catalog.CommentRequest
	page   catalog.CommentPage
	posted catalog.Comment
	code   catalog.Code
}

func (w *commentWork) finished() bool { return w.done == nil || channelDone(w.done) }

func (v *clientVideo) syncComments(g *clientScope, aid int64, allowRead bool) {
	p := v.player.Panel
	d := p.Discussion
	if d == nil || v.retiring || v.ctx.Err() != nil || g.scope.State().Closed {
		return
	}
	w := &v.comments
	if w.req != nil {
		if w.req != d.Pending {
			w.cancel()
		}
		if !w.finished() {
			return
		}
		if w.req == d.Pending {
			d.Complete(w.req, w.page, w.posted, w.code)
			p.CommentsUpdated(w.req, w.code)
		}
		*w = commentWork{}
	}
	req := d.Pending
	if req == nil || !allowRead && req.Action == catalog.LoadComments {
		return
	}
	ctx, cancel := context.WithCancel(v.ctx)
	w.req, w.cancel, w.done = req, cancel, make(chan struct{})
	go func() {
		defer close(w.done)
		defer cancel()
		var err error
		switch req.Action {
		case catalog.LoadComments:
			if req.RootID == 0 {
				w.page, err = g.catalog.CommentPage(ctx, aid, req.Page, req.Sort)
			} else {
				w.page, err = g.catalog.CommentReplies(ctx, aid, req.RootID, req.Page)
			}
		case catalog.LikeComment:
			err = g.catalog.SetCommentLike(ctx, aid, req.ID, req.Like)
		case catalog.SendComment:
			w.posted, err = g.catalog.PostComment(ctx, aid, req.Post)
		}
		if err != nil {
			w.code = catalog.FailureCode(err)
		}
	}()
}
