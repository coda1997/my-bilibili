// Package gallery exercises the same components as the desktop client using
// local values and an offline image. Only the developer command imports it.
package gallery

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/desktop/design/basic"
)

func sample() *gui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, 640, 108))
	for y := 0; y < 108; y++ {
		for x := 0; x < 640; x++ {
			level := uint8(x * 230 / 640)
			img.SetRGBA(x, y, color.RGBA{level + 20, level, level + 24, 255})
		}
	}
	return gui.NewBitmap(img)
}

func Render() {
	c := gui.Current()
	basic.FollowAppearance(c, nil)
	imageSample := sample()
	checked := gui.NewSignal(true)
	liked := gui.NewSignal(false)
	enabled := gui.NewSignal(true)
	volume := gui.NewSignal(.65)
	query := gui.NewSignal("")
	field := gui.NewSignal("中文与 English")
	chosen := gui.NewSignal(0)
	quality := gui.NewSignal(0)
	message := gui.NewSignal("等待操作")
	dialog := gui.NewSignal(false)
	popup := gui.NewSignal(false)
	controls := gui.NewSignal(true)
	basic.Surface(gui.ScrollView(), basic.Content).Style(style.Size(style.Fill), style.Padding(24), style.Gap(18)).Children(func() {
		basic.Text("组件预览", basic.LargeTitle)
		basic.Column().Children(func() {
			basic.Text("文字与图像", basic.Title)
			basic.Row().Children(func() {
				basic.Avatar("示例头像", imageSample, 36)
				basic.AvatarFallback("哔哩哔哩", 36)
				basic.Column().Style(style.Width(0), style.Grow(1)).Children(func() {
					basic.Text(strings.Repeat("视频标题 Video Title · 中英文混排测试 ", 4), basic.Headline).Style(style.SingleLine(true)).TooltipTruncated()
					basic.Text("哔哩哔哩 · 12.8 万播放", basic.Caption)
				})
			})
		})
		basic.Divider()
		basic.Column().Children(func() {
			basic.Text("按钮与选择", basic.Title)
			basic.Row().Style(style.Wrap(true)).Children(func() {
				for _, item := range []struct {
					label string
					role  basic.ButtonRole
				}{{"确认", basic.Primary}, {"取消", basic.SecondaryAction}, {"删除", basic.Destructive}} {
					basic.Button(item.label, item.role).Disabled(func() bool { return !enabled.Get() }).OnClick(func() { message.Set(item.label) })
				}
				basic.Button("不可用", basic.SecondaryAction).Disabled(true)
				basic.IconButton("refresh", "刷新", basic.RefreshIcon).OnClick(func() { message.Set("已刷新") })
				like := basic.ReactionButton(basic.LikeIcon, func() string { return "1.3万" }, liked.Get)
				like.Label("点赞 · 1.3万").Tooltip(func() string {
					if liked.Get() {
						return "取消点赞"
					}
					return "点赞"
				}).OnClick(func() { liked.Set(!liked.Peek()) })
				basic.ToolbarGroup().Children(func() {
					for i, name := range []string{"网格", "列表"} {
						button := basic.Segment(func() bool { return chosen.Get() == i }).Label(name).Style(style.Width(56))
						button.Children(func() { basic.Text(name) })
						button.OnClick(func() { chosen.Set(i) })
					}
				})
			})
			basic.Row().Children(func() {
				basic.Switch(enabled, "启用操作").Style(style.Width(128))
				basic.Checkbox(checked, "自动播放")
				basic.Text(message.Get, basic.Secondary)
			})
		})
		basic.Row().Style(style.Wrap(true)).Children(func() {
			basic.TextField(field, "标题").Style(style.Width(200))
			basic.SearchField(query, basic.SearchOptions{
				Key: "gallery-search", Label: "搜索视频",
				Width:    func() float32 { return 240 },
				Disabled: func() bool { return false },
				Suggestions: func(q string) []string {
					if q == "" {
						return []string{"音乐", "旅行"}
					}
					return []string{q + " · 更多"}
				},
				Submit: func() { message.Set(query.Peek()) },
			})
		})
		gui.Box().Style(style.Width(style.Fill), style.Height(108), basic.RoundedClip).Children(func() {
			basic.Image(imageSample).Fit(gui.Cover).Style(style.Size(style.Fill))
			basic.Text("02:15", basic.Badge).Style(style.Position(style.Absolute), style.Top(8), style.Right(12))
			basic.MediaControls(controls, func(bar gui.Element) {
				bar.Style(style.Direction(style.Horizontal), style.Bottom(12), style.Left(12), style.Right(12), style.Align(style.Center), style.Padding(8, 12), style.Gap(10))
				basic.Surface(bar, basic.MediaOverlay).Children(func() {
					basic.Icon(basic.VolumeIcon, 18, basic.OnMedia)
					basic.Slider(volume, 0, 1, .05).Label("音量").Style(style.Grow(1))
					basic.Text(func() string { return fmt.Sprintf("%.0f%%", volume.Get()*100) }, basic.MediaCaption).Style(style.Width(44))
					trigger := basic.MediaButton("quality", func() string { return "画质" }).OnClick(func() { popup.Set(!popup.Peek()) })
					basic.Popover(trigger, popup, basic.PopupOptions{Media: true, Menu: true, Placement: gui.Placement{Side: gui.SideTop}}, func() {
						basic.Column().Children(func() {
							for i, name := range []string{"1080P", "720P"} {
								selected := func() bool { return quality.Get() == i }
								row := basic.MediaMenuRow(132, selected).Label(name).AccessSelected(selected)
								row.Children(func() { basic.Text(name) })
								row.OnClick(func() { quality.Set(i); popup.Set(false) })
							}
						})
					})
				})
			})
		})
		basic.Column().Children(func() {
			basic.Text("弹层与反馈", basic.Title)
			basic.Row().Style(style.Wrap(true)).Children(func() {
				basic.Switch(controls, "控制栏").Style(style.Width(108))
				basic.Menu(basic.Button("更多", basic.SecondaryAction), nil, func(m *gui.Menu) { m.Item("复制").OnClick(func() { message.Set("已选择复制") }) })
				basic.Button("对话框", basic.SecondaryAction).OnClick(func() { dialog.Set(true) })
				basic.Button("显示提示", basic.SecondaryAction).OnClick(func() {
					c.AddToast(gui.Toast{ID: "preview", Title: "加载失败", Action: "重试", OnAction: func() { message.Set("已重试") }})
				})
				basic.LoadingLabel("正在加载…")
				basic.Text("读取失败", basic.Danger)
			})
			basic.Progress(volume.Get).Label("进度").Style(style.Width(240))
		})
	})
	basic.Dialog(dialog, func(_ bool, panel gui.Element) {
		panel.Label("关闭预览对话框")
		basic.Text("关闭这个对话框？", basic.Headline)
		basic.Button("关闭", basic.SecondaryAction).AutoFocus().OnClick(func() { dialog.Set(false) })
	})
	basic.ToastViewport(func() float32 { return 16 }, nil)
}
