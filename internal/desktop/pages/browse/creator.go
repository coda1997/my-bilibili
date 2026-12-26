package browse

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/desktop/components/creator"
	"my-bilibili/internal/desktop/components/feedback"
	"my-bilibili/internal/desktop/components/video"
	"my-bilibili/internal/desktop/design/basic"
	"my-bilibili/internal/desktop/format"
)

type CreatorState struct {
	Profile                  catalog.CreatorProfile
	Page                     *catalog.Page
	ProfileError, VideoError catalog.Code
	Changing, Loading        bool
	SignedIn                 bool
	Covers                   video.Images
}

type Creator struct {
	grid
	state CreatorState
}

func (v *Creator) State() CreatorState { return v.state }

func (v *Creator) Update(s CreatorState) bool {
	if v.state == s {
		return false
	}
	if s.Page != nil && (v.state.Page != s.Page || v.state.Profile.AvatarID != s.Profile.AvatarID) {
		v.cards = slices.Clone(s.Page.Videos)
		for i := range v.cards {
			v.cards[i].AvatarID = s.Profile.AvatarID
		}
		v.batch++
	}
	v.state, v.covers = s, s.Covers
	return true
}

type CreatorOptions struct {
	CardOptions
	Open                          func(catalog.Entry) error
	Follow, Check, SignIn, Videos func()
}

func (v *Creator) Render(width, height float32, closing bool, opts CreatorOptions) {
	s := v.state
	const header = 118
	gui.Column().Style(style.Width(width), style.Height(height)).Children(func() {
		gui.Box().Style(style.Width(width), style.Height(header), style.Padding(8, video.Padding)).Children(func() {
			s.header(width-2*video.Padding, header-16, closing, opts)
		})
		body := max(1, height-header)
		if len(v.cards) == 0 {
			switch {
			case s.VideoError != catalog.None:
				feedback.Centered(width, body, nil, feedback.ContentMessage(s.VideoError)).Children(func() {
					feedback.Retry("creator-retry-videos", "重试加载投稿").Disabled(closing).OnClick(opts.Videos)
				})
			case s.Page == nil:
				feedback.Skeleton(width, body, false)
			default:
				feedback.Centered(width, body, basic.TVMark, "这位 UP 主还没有投稿")
			}
			return
		}
		footer := &continuation{loading: s.Loading, err: s.VideoError}
		if s.VideoError != catalog.None {
			footer.retry = opts.Videos
		} else if s.Page.Number < s.Page.TotalPages {
			footer.capped = s.Page.Number >= catalog.CreatorMaxPages
			if !footer.capped && !s.Loading {
				footer.more = opts.Videos
			}
		}
		v.open = opts.Open
		v.renderGrid("UP 主投稿列表", width, body, closing, opts.CardOptions, footer, nil)
	})
}

func (s CreatorState) header(width, height float32, closing bool, opts CreatorOptions) {
	const avatar, gap, button, padding = 64, 14, 114, 16
	gui.Row().Key("creator-profile").Role(gui.RoleGroup).Label("UP 主资料").
		Style(basic.GroupPanel, style.Width(width), style.Height(height), style.PaddingX(padding), style.Gap(gap), style.Align(style.Center)).
		Children(func() {
			p := s.Profile
			if p.MID == 0 {
				if s.ProfileError == catalog.None {
					basic.LoadingLabel("正在加载 UP 主资料…")
				} else {
					basic.Text(feedback.ContentMessage(s.ProfileError), basic.Secondary, style.MaxWidth(width-180))
					feedback.Retry("creator-retry-profile", "重试加载资料").Disabled(closing).OnClick(opts.Check)
				}
				return
			}
			creator.Avatar(s.Covers, p.AvatarID, p.Name, avatar)
			content := max(1, width-2*padding-avatar-2*gap-button)
			gui.Column().Style(style.Width(content), style.Gap(5)).Children(func() {
				line := func(text string, role style.Attr) {
					basic.Text(text, role, style.MaxWidth(content), style.SingleLine(true)).TooltipTruncated()
				}
				line(p.Name, basic.Title)
				stats := fmt.Sprintf("粉丝 %s   关注 %s", format.ShortCount(p.Followers), format.ShortCount(p.Following))
				if s.Page != nil {
					stats += "   投稿 " + format.ShortCount(int64(s.Page.TotalResults))
				}
				line(stats, basic.Emphasis)
				switch {
				case s.ProfileError != catalog.None:
					line("关注状态待核对 · "+feedback.ContentMessage(s.ProfileError), basic.Secondary)
				case p.Sign != "":
					line(p.Sign, basic.Secondary)
				default:
					line("暂无简介", basic.Secondary)
				}
			})
			if p.Self {
				basic.Text("我的空间", basic.Secondary)
				return
			}
			label, role, action := "关注", basic.Primary, opts.Follow
			switch {
			case s.Changing:
				label, role = "正在更新…", basic.SecondaryAction
			case !s.SignedIn || s.ProfileError == catalog.LoginRequired:
				label, action = "登录后关注", opts.SignIn
			case s.ProfileError != catalog.None:
				label, action = "重新核对", opts.Check
			case p.Followed:
				label, role = "已关注", basic.SecondaryAction
			}
			b := basic.Button(label, role).Key("creator-follow").Style(style.Width(button)).
				Disabled(closing || s.Changing).OnClick(action)
			if label == "已关注" {
				b.Label("已关注，点击取消关注").Tooltip("取消关注")
			}
		})
}
