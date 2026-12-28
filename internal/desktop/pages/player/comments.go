package player

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/navigation"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
)

type commentComposer struct {
	revision *gui.Signal[int]
	draft    *gui.Signal[string]
	input    *gui.TextInputElement
	target   catalog.CommentPost
	author   string
}

// A draft belongs to the visit, even when the reader changes tabs or hides
// the side panel. Only automatic navigation needs to respect this guard.
func (p *WatchPanel) BlocksContinuation() bool {
	c := &p.composer
	return c.input != nil && c.input.Focused() || c.draft != nil && c.draft.Peek() != "" ||
		c.target.ParentID != 0 || p.Discussion != nil && p.Discussion.Writing()
}

func (c *commentComposer) refresh() {
	if c.revision != nil {
		c.revision.Set(c.revision.Peek() + 1)
	}
}

func (c *commentComposer) cancelReply() {
	c.target, c.author = catalog.CommentPost{}, ""
}

// Only the visit pump acknowledges submissions. A failure keeps the exact
// text and target for the user to review before explicitly trying again.
func (p *WatchPanel) CommentsUpdated(req *catalog.CommentRequest, code catalog.Code) {
	c := &p.composer
	if req.Action == catalog.SendComment && code == catalog.None {
		if c.draft != nil {
			c.draft.Set("")
		}
		c.cancelReply()
		if req.Post.RootID == 0 {
			p.commentScroll, p.commentAnchor = nil, 0
		}
	}
	c.refresh()
}

func (p *WatchPanel) discussion(width, height float32) {
	d, c := p.Discussion, &p.composer
	if c.revision == nil {
		c.revision = gui.NewSignal(0)
		c.draft = gui.NewSignal("")
	}
	busy := func() bool { c.revision.Get(); return d.Pending != nil }
	writing := func() bool { c.revision.Get(); return d.Writing() }
	var input *gui.TextInputElement
	sortButtons := make(map[catalog.CommentSort]gui.Element)
	sorter := func() {
		basic.ContentTabs("评论排序").Children(func() {
			for _, option := range []struct {
				name string
				sort catalog.CommentSort
			}{{"热门", catalog.Hot}, {"最新", catalog.Latest}} {
				selected := func() bool { c.revision.Get(); return d.Roots.Sort == option.sort }
				sortButtons[option.sort] = navigation.Tab(option.name, 54, selected).Disabled(writing).OnClick(func() {
					if selected() || writing() {
						return
					}
					d.SelectSort(option.sort)
					c.cancelReply()
					p.commentScroll, p.commentAnchor = nil, 0
					c.refresh()
				})
			}
		})
	}
	editor := func(w float32) {
		if !d.SignedIn {
			basic.Text("登录后可点赞和回复", basic.Secondary).Style(style.Width(w), style.SingleLine(true))
			return
		}
		submit := func() {
			if d.Pending != nil || strings.TrimSpace(c.draft.Peek()) == "" {
				return
			}
			post := c.target
			post.Message = c.draft.Peek()
			d.Send(post)
			c.refresh()
		}
		// MyGo counts UTF-16 units. Keep one extra rune so even an all-emoji
		// paste over the limit is rejected by Validate, not silently shortened.
		const maxUnits = 2 * (catalog.MaxCommentRunes + 1)
		input = basic.TextField(c.draft, "写评论").MaxLength(maxUnits).OnSubmit(submit)
		c.input = input
		gui.OnCleanup(func() {
			if c.input == input {
				c.input = nil
			}
		})
		input.Key("comment-draft").Style(style.Width(w - 72)).Disabled(writing)
		basic.OnFieldEscape(input, func() {
			c.cancelReply()
			c.refresh()
			sortButtons[d.Roots.Sort].Focus()
		})
		basic.Button(func() string {
			if writing() && d.Pending.Action == catalog.SendComment {
				return "发送中"
			}
			return "发送"
		}, basic.Primary).Style(style.Width(64), style.PaddingX(4)).Disabled(func() bool {
			return busy() || strings.TrimSpace(c.draft.Get()) == ""
		}).OnClick(submit)
	}
	row := func(build func()) {
		gui.Row().Style(style.Width(width), style.Height(34), style.Gap(8), style.Align(style.Center)).Children(build)
	}
	gui.Column().Style(style.Width(width), style.Height(height), style.Gap(8)).Children(func() {
		remaining := height - 42
		if width >= 480 {
			row(func() { sorter(); editor(width - 122) })
		} else {
			row(func() {
				sorter()
				basic.Spacer()
				basic.Text(func() string {
					c.revision.Get()
					if d.Roots.TotalCount <= 0 {
						return ""
					}
					return format.ShortCount(d.Roots.TotalCount) + " 条评论"
				}, basic.Secondary).Style(style.MaxWidth(width-132), style.SingleLine(true))
			})
			row(func() { editor(width) })
			remaining -= 42
		}
		gui.DynamicOn(c.revision.Get, func(int) {
			h := remaining
			if c.target.ParentID != 0 {
				row(func() {
					basic.Text("回复 @"+c.author, basic.Secondary).Style(style.Width(width-96), style.SingleLine(true)).TooltipTruncated()
					basic.Button("取消回复", basic.SecondaryAction).Style(style.Width(88)).Disabled(writing).OnClick(func() {
						c.cancelReply()
						c.refresh()
						input.Focus()
					})
				})
				h -= 42
			}
			if d.WriteError != catalog.None {
				message := commentWriteMessage(d.LastWrite, d.WriteError)
				basic.Text(message, basic.Danger).Style(style.Width(width), style.Height(20), style.SingleLine(true)).TooltipTruncated()
				h -= 28
			}
			if len(d.Roots.Comments) == 0 {
				if d.Roots.Page == 0 || d.Roots.HasMore {
					p.commentFooter(0, &d.Roots, width)
				} else {
					feedback.Inline(width, "暂无评论", nil)
				}
				return
			}
			p.comments(d.Roots.Comments, width, max(1, h), input)
		})
	})
}

func commentWriteMessage(action catalog.CommentAction, code catalog.Code) string {
	switch code {
	case catalog.Network, catalog.Timeout, catalog.InvalidResponse, catalog.ServiceUnavailable, catalog.Unavailable, catalog.Canceled:
		if action == catalog.SendComment {
			return "评论可能已发送，请先核对后再提交。"
		}
	case catalog.Restricted:
		return "操作受限，请稍后重试。"
	}
	return feedback.ContentMessage(code)
}

func (p *WatchPanel) commentFooter(root int64, t *catalog.CommentThread, width float32) {
	d := p.Discussion
	label := "加载更多评论"
	if root != 0 {
		label = "加载更多回复"
	}
	if req := d.Pending; req != nil && req.Action == catalog.LoadComments && req.RootID == root {
		if root == 0 && t.Page > 0 {
			basic.LoadingLabel("正在加载更多评论…")
		} else {
			basic.LoadingLabel("正在加载…")
		}
		return
	}
	if t.Error != catalog.None {
		label = "重新加载"
		message := feedback.ContentMessage(t.Error)
		if root == 0 && t.Page > 0 && t.Error == catalog.LoginRequired {
			message = "登录后可查看更多评论。"
		}
		basic.Text(message, basic.Secondary).Style(style.Width(width), style.SingleLine(true)).TooltipTruncated()
	}
	more := func() {
		d.More(root)
		p.composer.refresh()
	}
	if root == 0 {
		gui.Row().Style(style.Width(width), style.Justify(style.Center)).Children(func() {
			basic.Button(label, basic.SecondaryAction).Disabled(d.Pending != nil).OnClick(more)
		})
		return
	}
	basic.Button(label, basic.SecondaryAction).Style(style.Width(width)).Disabled(d.Pending != nil).OnClick(more)
}

// Keep the virtual list independent of the editor so a page completion
// cannot dispose the focused input or its composition.
func (p *WatchPanel) comments(comments []catalog.Comment, width, height float32, input *gui.TextInputElement) {
	reflow := p.commentScroll != nil && p.commentWide != p.trailing
	if p.commentScroll == nil || reflow {
		p.commentScroll = gui.NewScrollState()
	}
	p.commentWide = p.trailing
	n := len(comments)
	if p.Discussion != nil && p.Discussion.Roots.HasMore {
		n++
	}
	rows := make([]gui.Element, n)
	indices := make([]int, n)
	for i := range indices {
		indices[i] = i
	}
	list := gui.List(indices, func(i int) int { return i }, func(i int, row gui.ListRow) {
		rows[i] = row.Element()
		gui.Column().Style(style.Width(width), style.Gap(7), style.PaddingBottom(14)).Children(func() {
			if i == len(comments) {
				p.commentFooter(0, &p.Discussion.Roots, width)
				return
			}
			root := comments[i]
			p.commentRow(root, width, input)
			if p.Discussion != nil && root.ReplyCount > 0 {
				p.commentReplies(root, width, input)
			}
			basic.Divider()
		})
	})
	list.Label("视频评论").Style(style.Width(width), style.Height(height)).TabStop(false)
	if d := p.Discussion; d != nil {
		// EndReached is deferred; a tab change or reflow can retire this list first.
		mounted := true
		gui.OnCleanup(func() { mounted = false })
		list.NearEnd(3).EndReached(func(int) {
			if !mounted || !p.ShowComments || p.Discussion != d || !d.Roots.HasMore || d.Pending != nil || d.Roots.Error != catalog.None {
				return
			}
			d.More(0)
			p.composer.refresh()
		})
	}
	if reflow && p.commentAnchor > 0 {
		list.ScrollTo(min(p.commentAnchor, len(comments)-1), style.Start)
	}
	list.TrackScroll(p.commentScroll)
	basic.ScrollEdge(list.Element, p.commentScroll)
	gui.Watch(p.commentScroll.Y, func(_, _ float32) {
		first, last := list.Visible()
		if first >= last {
			return
		}
		p.commentAnchor = first
		if first+1 < last && rows[first].Shown().H < 25 {
			p.commentAnchor++
		}
	})
}

func (p *WatchPanel) commentRow(reply catalog.Comment, width float32, input *gui.TextInputElement) {
	gui.Row().Style(style.Width(width), style.Gap(8), style.Align(style.Center)).Children(func() {
		creator.Avatar(p.Covers, reply.AvatarID, reply.Author, 25)
		date, exact := format.PublicationDate(reply.Published, time.Now())
		w := width - 34
		if date != "" {
			w -= 122
		}
		basic.Text(reply.Author).Style(basic.Secondary, style.MaxWidth(w), style.SingleLine(true)).TooltipTruncated()
		if date != "" {
			basic.Text(date, basic.Caption).Style(style.MaxWidth(114), style.SingleLine(true)).Tooltip(exact)
		}
	})
	basic.Text(reply.Message).Style(style.Width(width), basic.Paragraph).Selectable()
	d := p.Discussion
	if d == nil {
		return
	}
	gui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		count := format.ShortCount(reply.Likes)
		label, tip := "赞 "+count, "点赞"
		if reply.Liked {
			label, tip = "已赞 "+count, "取消点赞"
		}
		if d.Pending != nil && d.Pending.Action == catalog.LikeComment && d.Pending.ID == reply.ID {
			label, tip, count = "处理中…", "处理中…", "…"
		}
		disabled := !d.SignedIn || d.Pending != nil
		like := basic.ReactionButton(basic.LikeIcon, func() string { return count }, func() bool { return reply.Liked })
		like.Label(label).Tooltip(tip).Disabled(disabled).OnClick(func() {
			d.Like(reply)
			p.composer.refresh()
		})
		basic.ReactionButton(basic.ReplyIcon, nil, nil).Label("回复").Tooltip("回复").Disabled(disabled).OnClick(func() {
			root := reply.RootID
			if root == 0 {
				root = reply.ID
			}
			p.composer.target = catalog.CommentPost{RootID: root, ParentID: reply.ID}
			p.composer.author = reply.Author
			p.composer.refresh()
			input.Focus()
		})
	})
}

func (p *WatchPanel) commentReplies(root catalog.Comment, width float32, input *gui.TextInputElement) {
	d := p.Discussion
	t := d.Threads[root.ID]
	expanded := t != nil && t.Expanded
	label := fmt.Sprintf("展开 %d 条回复", root.ReplyCount)
	replies := root.Replies
	if expanded {
		label = "收起"
		if t.Page != 0 {
			replies = t.Comments
		}
	}
	gui.Column().Style(style.Width(width), style.PaddingLeft(24), style.Gap(7)).Children(func() {
		basic.Button(label, basic.SecondaryAction).Disabled(d.Pending != nil && !expanded).OnClick(func() {
			d.ToggleThread(root.ID)
			p.composer.refresh()
		})
		for _, reply := range replies {
			p.commentRow(reply, width-24, input)
		}
		if expanded && (t.Page == 0 || t.HasMore) {
			p.commentFooter(root.ID, t, width-24)
		}
	})
}
