package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	playerview "my-bilibili/internal/desktop/pages/player"
)

func commentPanel(signed bool, roots ...catalog.Comment) *playerview.WatchPanel {
	d := catalog.NewDiscussion(signed)
	d.Complete(d.Pending, catalog.CommentPage{Page: 1, Sort: catalog.Hot, TotalCount: int64(len(roots)), Comments: roots}, catalog.Comment{}, catalog.None)
	return &playerview.WatchPanel{Discussion: d, ShowComments: true}
}

func TestCommentComposerRuneLimit(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		valid      bool
	}{
		{"non-BMP", strings.Repeat("😀", catalog.MaxCommentRunes), true},
		{"too many non-BMP", strings.Repeat("😀", catalog.MaxCommentRunes+1), false},
		{"too long", strings.Repeat("文", catalog.MaxCommentRunes+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newClientHarness(t, 1280, 900)
			defer h.ui.Close()
			h.view.Panel = commentPanel(true)
			h.openPlayer(h.view)
			click(t, h.harness, "写评论")
			h.ui.Type(tc.text)
			click(t, h.harness, "发送")
			d := h.view.Panel.Discussion
			if tc.valid {
				if d.Pending == nil || d.Pending.Post.Message != tc.text {
					t.Fatal("valid comment was rejected or truncated")
				}
			} else if d.Pending != nil || d.WriteError != catalog.Invalid {
				t.Fatal("overlong comment was submitted")
			}
		})
	}
}

func TestCommentReplyFailureRetainsDraftAndTarget(t *testing.T) {
	h := newClientHarness(t, 1280, 900)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.view.Panel = commentPanel(true, catalog.Comment{ID: 7, Author: "Reader", Message: "Hello"})
	h.openPlayer(h.view)
	click(t, h.harness, "回复")
	h.ui.Type("my reply")
	want := catalog.CommentPost{RootID: 7, ParentID: 7, Message: "my reply"}
	d := h.view.Panel.Discussion
	for _, code := range []catalog.Code{catalog.InvalidResponse, catalog.Network, catalog.Timeout, catalog.Restricted} {
		click(t, h.harness, "发送")
		if d.Pending == nil || d.Pending.Post != want {
			t.Fatal("reply text or identity lost", code)
		}
		finishComment(t, h, catalog.CommentPage{}, catalog.Comment{}, code)
		if d.Pending != nil || !h.ui.HasText("回复 @Reader") || access(t, h.harness, "发送").Disabled {
			t.Fatal("failed reply was retried or discarded", code)
		}
		if code == catalog.Restricted {
			if !h.ui.HasText("操作受限") || h.ui.HasText("可能已发送") {
				t.Fatal("explicit refusal described as uncertain")
			}
		} else if !h.ui.HasText("可能已发送，请先核对后再提交") || h.ui.HasText("重试") {
			t.Fatal("uncertain delivery encouraged a duplicate post", code)
		}
	}
}

func finishComment(t *testing.T, h *clientHarness, page catalog.CommentPage, posted catalog.Comment, code catalog.Code) {
	t.Helper()
	p := h.view.Panel
	req := p.Discussion.Pending
	if req == nil {
		t.Fatal("missing comment request")
	}
	p.Discussion.Complete(req, page, posted, code)
	p.CommentsUpdated(req, code)
	h.ui.Frame()
}

func TestCommentComposerFocusAndWrites(t *testing.T) {
	h := newClientHarness(t, 1280, 900)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	h.view.Panel = commentPanel(true, catalog.Comment{ID: 1, Author: "Reader", Message: "Hello", Likes: 7})
	h.openPlayer(h.view)
	d := h.view.Panel.Discussion
	click(t, h.harness, "赞 7")
	if d.Pending == nil || d.Pending.Action != catalog.LikeComment || !d.Pending.Like {
		t.Fatal("like", d.Pending)
	}
	if !access(t, h.harness, "处理中…").Disabled || !access(t, h.harness, "回复").Disabled {
		t.Fatal("comment actions enabled during like")
	}
	finishComment(t, h, catalog.CommentPage{}, catalog.Comment{}, catalog.Network)
	if access(t, h.harness, "赞 7").Selected || !h.ui.HasText("网络暂时不可用") {
		t.Fatal(h.ui.Texts())
	}
	click(t, h.harness, "赞 7")
	finishComment(t, h, catalog.CommentPage{}, catalog.Comment{}, catalog.None)
	if !access(t, h.harness, "已赞 8").Selected {
		t.Fatal("like not active")
	}
	if err := h.ui.Hover("已赞 8"); err != nil {
		t.Fatal(err)
	}
	h.ui.Advance(time.Second)
	if !h.ui.HasExactText("取消点赞") {
		t.Fatal("missing comment unlike tooltip")
	}
	click(t, h.harness, "回复")
	if !h.ui.Focused("写评论") || !h.ui.HasText("回复 @Reader") {
		t.Fatal("missing focused reply target", h.ui.Texts())
	}
	h.ui.Type("Hello")
	h.ui.Key(0, gui.KeySpace)
	h.ui.Type(" world")
	for _, key := range []gui.Key{gui.KeyLeft, gui.KeyRight, gui.KeyUp, gui.KeyDown, gui.KeyF, gui.KeyM} {
		h.ui.Key(0, key)
	}
	if h.full || h.client.CommandState(PlayPause).Enabled || !h.ui.Focused("写评论") {
		t.Fatal("typing triggered player shortcuts")
	}
	wantCalls(t, h.harness)
	click(t, h.harness, "取消回复")
	if h.ui.HasText("回复 @Reader") {
		t.Fatal("reply target retained")
	}
	click(t, h.harness, "发送")
	if d.Pending == nil || d.Pending.Post != (catalog.CommentPost{Message: "Hello world"}) {
		t.Fatal("post", d.Pending)
	}
	finishComment(t, h, catalog.CommentPage{}, catalog.Comment{}, catalog.Network)
	click(t, h.harness, "发送")
	if d.Pending == nil || d.Pending.Post.Message != "Hello world" {
		t.Fatal("failed post lost its draft")
	}
	finishComment(t, h, catalog.CommentPage{}, catalog.Comment{ID: 2, Author: "Me", Message: "Hello world"}, catalog.None)
	if !h.ui.HasText("Hello world") || !access(t, h.harness, "发送").Disabled {
		t.Fatal("post not shown or draft not cleared")
	}
}

func TestCommentPaginationAndThread(t *testing.T) {
	h := newClientHarness(t, 1440, 1000)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	child := catalog.Comment{ID: 2, RootID: 1, ParentID: 1, Author: "Second", Message: "Child"}
	root := catalog.Comment{ID: 1, Author: "Reader", Message: "Root", ReplyCount: 2, Replies: []catalog.Comment{child}}
	h.view.Panel = commentPanel(true, root)
	d := h.view.Panel.Discussion
	d.Roots.HasMore = true
	h.openPlayer(h.view)
	if !h.ui.HasText("Child") || d.Pending != nil || !h.ui.HasText("加载更多评论") {
		t.Fatal("short list did not retain preview and manual continuation")
	}
	click(t, h.harness, "展开 2 条回复")
	if d.Pending == nil || d.Pending.RootID != 1 || !h.ui.HasText("正在加载") {
		t.Fatal("missing thread read")
	}
	finishComment(t, h, catalog.CommentPage{Page: 1, HasMore: true, Comments: []catalog.Comment{child}}, catalog.Comment{}, catalog.None)
	click(t, h.harness, "加载更多回复")
	finishComment(t, h, catalog.CommentPage{}, catalog.Comment{}, catalog.Network)
	click(t, h.harness, "重新加载")
	if d.Pending.Page != 2 || d.Pending.RootID != 1 {
		t.Fatal("retry changed target")
	}
	last := catalog.Comment{ID: 3, RootID: 1, ParentID: 2, Author: "Third", Message: "Reply"}
	finishComment(t, h, catalog.CommentPage{Page: 2, Comments: []catalog.Comment{child, last}}, catalog.Comment{}, catalog.None)
	if len(d.Threads[1].Comments) != 2 || !h.ui.HasText("Third") {
		t.Fatal("thread did not append")
	}
	click(t, h.harness, "收起")
	if h.ui.HasText("Third") || !h.ui.HasText("Child") {
		t.Fatal("collapse lost preview")
	}
	click(t, h.harness, "加载更多评论")
	finishComment(t, h, catalog.CommentPage{}, catalog.Comment{}, catalog.Network)
	if !h.ui.HasText("Root") {
		t.Fatal("lost page on failure")
	}
	click(t, h.harness, "重新加载")
	finishComment(t, h, catalog.CommentPage{Page: 2, Sort: catalog.Hot, Comments: []catalog.Comment{root, {ID: 5, Author: "Another", Message: "More"}}}, catalog.Comment{}, catalog.None)
	if len(d.Roots.Comments) != 2 || !h.ui.HasText("More") {
		t.Fatal("root pagination failed")
	}
	click(t, h.harness, "最新")
	if d.Pending == nil || d.Pending.Sort != catalog.Latest || d.Pending.Page != 1 || h.ui.HasText("Root") {
		t.Fatal("sort did not reset")
	}
	click(t, h.harness, "热门")
	if d.Pending.Sort != catalog.Hot || len(d.Threads) != 0 {
		t.Fatal("sort kept old threads")
	}
}

func pagedCommentPanel(signed bool) *playerview.WatchPanel {
	var roots []catalog.Comment
	for i := range 20 {
		roots = append(roots, catalog.Comment{ID: int64(i + 1), Author: fmt.Sprintf("Reader %02d", i), Message: "Body"})
	}
	p := commentPanel(signed, roots...)
	p.Discussion.Roots.HasMore = true
	return p
}

func TestCommentScrollIgnoresRetiredList(t *testing.T) {
	for _, retire := range []string{"unmount", "replace discussion"} {
		t.Run(retire, func(t *testing.T) {
			h := newClientHarness(t, 1280, 900)
			defer h.ui.Close()
			p := pagedCommentPanel(false)
			h.view.Panel = p
			old := p.Discussion
			h.openPlayer(h.view)
			scroll := func(dy float32) { h.ui.Scroll(rect(t, h.harness, "视频评论").Center(), 0, dy) }

			// Scroll queues EndReached during layout; the next frame delivers it.
			scroll(5000)
			if old.Pending != nil || !h.ui.HasText("Reader 19") {
				t.Fatal("expected the last row before continuation")
			}
			if retire == "unmount" {
				h.full = true
				h.view.Refresh()
				gui.Flush()
			} else {
				p.Discussion = pagedCommentPanel(false).Discussion
			}
			h.ui.Frame()
			if old.Pending != nil || p.Discussion.Pending != nil {
				t.Fatal("retired callback requested a page")
			}

			if retire == "unmount" {
				h.full = false
				h.ui.Frame()
			} else {
				click(t, h.harness, "相关推荐")
				click(t, h.harness, "评论")
			}
			scroll(-5000)
			if p.Discussion.Pending != nil {
				t.Fatal("remount requested a page before scrolling back to the end")
			}
			scroll(5000)
			h.ui.Frame()
			if req := p.Discussion.Pending; req == nil || req.RootID != 0 || req.Page != 2 {
				t.Fatal("remounted list did not load the next root page", req)
			}
		})
	}
}

func TestCommentScrollKeepsComposerAndStopsOnGuestLimit(t *testing.T) {
	for _, signed := range []bool{true, false} {
		t.Run(fmt.Sprintf("signed=%t", signed), func(t *testing.T) {
			h := newClientHarness(t, 1280, 900)
			defer h.ui.Close()
			defer checkLayoutBindings(t, h.ui)
			h.view.Panel = pagedCommentPanel(signed)
			d := h.view.Panel.Discussion
			roots := d.Roots.Comments
			h.openPlayer(h.view)
			if signed {
				click(t, h.harness, "写评论")
				h.ui.Type("草")
				h.ui.Compose("gao", 3)
			}
			scroll := func(delta float32) {
				h.ui.Scroll(rect(t, h.harness, "视频评论").Center(), 0, delta)
				h.ui.Frame()
			}
			scroll(5000)
			req := d.Pending
			if req == nil || req.RootID != 0 || req.Page != 2 || req.Sort != catalog.Hot || !h.ui.HasText("正在加载更多评论") {
				t.Fatal("scroll did not start a root read", req, h.ui.Texts())
			}
			scroll(-5000)
			scroll(5000)
			if d.Pending != req {
				t.Fatal("scroll superseded the pending read")
			}
			if !signed {
				finishComment(t, h, catalog.CommentPage{}, catalog.Comment{}, catalog.LoginRequired)
				scroll(-5000)
				scroll(5000)
				if d.Pending != nil || !h.ui.HasText("登录后可查看更多评论") || !h.ui.HasText("Reader 19") {
					t.Fatal("guest error retried or dropped the preview", h.ui.Texts())
				}
				click(t, h.harness, "重新加载")
				if d.Pending == nil || *d.Pending != *req {
					t.Fatal("manual retry did not resume the failed read")
				}
				return
			}
			finishComment(t, h, catalog.CommentPage{Page: 2, Sort: catalog.Hot, Comments: []catalog.Comment{roots[19], {ID: 21, Author: "New", Message: "Added"}}}, catalog.Comment{}, catalog.None)
			if len(d.Roots.Comments) != 21 || !h.ui.Focused("写评论") || !h.ui.HasText("Reader 19") {
				t.Fatal("append lost focus, reading position or deduplication")
			}
			h.ui.Key(0, gui.KeyEnter)
			if d.Pending != nil {
				t.Fatal("append interrupted IME composition")
			}
			h.ui.Type("稿")
			h.ui.Key(0, gui.KeyEnter)
			if d.Pending == nil || d.Pending.Post.Message != "草稿" {
				t.Fatal("lost draft after append", d.Pending)
			}
		})
	}
}

func TestCommentScrollLeavesReplyPaginationManual(t *testing.T) {
	h := newClientHarness(t, 1280, 900)
	defer h.ui.Close()
	h.view.Panel = commentPanel(true, catalog.Comment{ID: 1, Author: "Reader", Message: "Root", ReplyCount: 12})
	h.openPlayer(h.view)
	click(t, h.harness, "展开 12 条回复")
	page := catalog.CommentPage{Page: 1, HasMore: true}
	for i := range 10 {
		page.Comments = append(page.Comments, catalog.Comment{ID: int64(i + 2), RootID: 1, Author: "Reply", Message: "Body"})
	}
	finishComment(t, h, page, catalog.Comment{}, catalog.None)
	h.ui.Scroll(rect(t, h.harness, "视频评论").Center(), 0, 5000)
	h.ui.Frame()
	d := h.view.Panel.Discussion
	if d.Pending != nil {
		t.Fatal("scroll loaded replies")
	}
	click(t, h.harness, "加载更多回复")
	if d.Pending == nil || d.Pending.RootID != 1 || d.Pending.Page != 2 {
		t.Fatal("wrong thread continuation", d.Pending)
	}
}

func TestCommentGuestAndInlineScroll(t *testing.T) {
	h := newClientHarness(t, 800, 600)
	defer h.ui.Close()
	defer checkLayoutBindings(t, h.ui)
	var roots []catalog.Comment
	for i := range 20 {
		roots = append(roots, catalog.Comment{ID: int64(i + 1), Author: fmt.Sprintf("Reader %02d", i), Message: "Body"})
	}
	h.view.Panel = commentPanel(false, roots...)
	h.openPlayer(h.view)
	h.ui.Scroll(rect(t, h.harness, "测试视频").Center(), 0, 480)
	h.ui.Frame()
	if !h.ui.HasText("登录后可点赞和回复") || !access(t, h.harness, "赞 0").Disabled || !access(t, h.harness, "回复").Disabled {
		t.Fatal("guest writes enabled")
	}
	h.ui.Scroll(rect(t, h.harness, "视频评论").Center(), 0, 338)
	h.ui.Frame()
	h.ui.Scroll(rect(t, h.harness, "评论").Center(), 0, -24)
	h.ui.Frame()
	tab, row := rect(t, h.harness, "评论"), rect(t, h.harness, "Reader 03")
	for range 2 {
		click(t, h.harness, "相关推荐")
		click(t, h.harness, "评论")
		if rect(t, h.harness, "评论") != tab || rect(t, h.harness, "Reader 03") != row || h.view.Panel.Discussion.Pending != nil {
			t.Fatal("reading position or page lost")
		}
	}
}
