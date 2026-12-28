// Package account presents the native login without owning transport or storage.
package account

import (
	"errors"
	"image"
	"time"

	"github.com/egoist/mygo/style"
	gui "github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"
	domain "my-bilibili/internal/account"
	"my-bilibili/internal/desktop/design/basic"
)

// View and all bitmap work belong to the UI thread. The controller publishes
// copied state; composition owns window close and the application's quit gate.
type View struct {
	Identity        func() string
	stateGeneration uint64
	controller      domain.Controller
	requestClose    func(bool)
	dismiss         func()
	discardUnsaved  func() error
	embedded        bool
	visible         bool
	bitmap          *gui.Bitmap
	qr              domain.QR
	generation      uint64
	qrLimit         int
	qrError         domain.Code
	phase           domain.Phase
	actionError     domain.Code
	confirmLogout   bool
	restoreLogout   bool
	context         *gui.Context
	width           float32
	current         *gui.Signal[presentation]
}

type actionState struct {
	domain.State
	confirmLogout bool
}

type presentation struct {
	visible              bool
	heading, body        string
	bitmap               *gui.Bitmap
	expires              time.Time
	qrError, actionError domain.Code
	actions              actionState
}

func New(controller domain.Controller, requestClose func(bool)) *View {
	return &View{controller: controller, requestClose: requestClose, visible: true}
}
func (v *View) clearQR() { v.bitmap = nil; v.qr = domain.QR{}; v.qrLimit = 0; v.qrError = domain.None }

func qrImage(q domain.QR, limit int) (image.Image, error) {
	code, err := qrcode.New(q.Text(), qrcode.Medium)
	if err != nil {
		return nil, domain.Invalid
	}
	modules := len(code.Bitmap()) // includes the required quiet zone; border stays on.
	scale := limit / modules
	if scale < 1 {
		return nil, domain.Invalid
	}
	return code.Image(-scale), nil
}
func (v *View) syncQR(s domain.State, now time.Time, limit int) bool {
	expired := !s.ExpiresAt.IsZero() && !now.Before(s.ExpiresAt)
	visible := (s.Phase == domain.Waiting || s.Phase == domain.Scanned) && !s.QR.Empty() && !expired
	if !visible {
		v.clearQR()
		return expired && (s.Phase == domain.Waiting || s.Phase == domain.Scanned)
	}
	if v.qr == s.QR && v.generation == s.Generation && v.qrLimit == limit {
		return false
	}
	v.bitmap = nil
	v.qr = s.QR
	v.generation = s.Generation
	v.qrLimit = limit
	v.qrError = domain.None
	img, err := qrImage(s.QR, limit)
	if err != nil {
		v.qrError = domain.Invalid
		return false
	}
	v.bitmap = gui.NewBitmap(img).Pixelated()
	return false
}
func (v *View) action(fn func() error) {
	v.actionError = actionCode(fn())
}
func actionCode(err error) domain.Code {
	if err == nil {
		return domain.None
	}
	var code domain.Code
	if errors.As(err, &code) {
		switch code {
		case domain.Invalid, domain.Network, domain.ServiceRejected, domain.ExpiredSession, domain.Storage, domain.Missing, domain.Busy, domain.Canceled, domain.Timeout, domain.Closed:
			return code
		}
	}
	return domain.Invalid
}
func status(s domain.State) (string, string) {
	switch s.Phase {
	case domain.Initial, domain.Restoring:
		return "正在恢复登录", "正在检查这台 Mac 钥匙串中的登录。"
	case domain.SignedOut:
		return "登录哔哩哔哩", "使用哔哩哔哩手机客户端扫码，并在手机上确认。"
	case domain.Generating:
		return "正在生成二维码", "正在连接登录服务，请稍候。"
	case domain.Waiting:
		return "等待扫码", "打开哔哩哔哩手机客户端，扫描下方二维码。"
	case domain.Scanned:
		return "已扫描，请在手机确认", "请在手机上确认这次登录。"
	case domain.Saving:
		return "正在保存登录", "登录已确认，正在保存到钥匙串。如有系统提示，请完成确认。"
	case domain.SaveFailed:
		return "登录保存未确认", "手机已确认登录，但暂时无法确认钥匙串保存结果。可重试保存，无需再次扫码；放弃会丢弃当前尝试，已写入钥匙串的数据会保留。"
	case domain.Verifying:
		return "正在检查登录", "正在确认已保存的登录是否可用。"
	case domain.VerifyFailed:
		return "暂时无法确认登录", "登录仍保存在钥匙串中，可以重新检查，不需要立即重新扫码。"
	case domain.SignedIn:
		if s.Restored {
			return "已恢复登录", "已从这台 Mac 的钥匙串恢复登录。关闭窗口会保留登录。"
		}
		return "登录已保存", "登录已保存到这台 Mac 的钥匙串。关闭窗口会保留登录，供后续使用。"
	case domain.Expired:
		return "登录已失效", "可以重新扫码登录。已有保存数据不会被自动删除。"
	case domain.Failed:
		if s.Error == domain.Storage {
			return "暂时无法恢复登录", "请检查系统钥匙串提示，然后重试恢复。"
		}
		return "暂时无法开始登录", "请检查网络后重试生成二维码。"
	case domain.Canceling:
		return "正在取消登录", "正在结束本次请求，请稍候。"
	case domain.SigningOut:
		return "正在退出登录", "正在移除这台 Mac 钥匙串中的登录，请稍候。"
	case domain.DeleteFailed:
		return "退出登录未完成", "登录可能仍保存在钥匙串中。可以重试退出，或确认保留登录并关闭。"
	case domain.Closing:
		return "正在关闭窗口", "正在等待当前操作完成。已保存的登录会保留。"
	case domain.Done:
		return "窗口即将关闭", "已保存的登录会保留。"
	default:
		return "登录状态暂不可用", "请关闭窗口后重试。"
	}
}
func safeError(code domain.Code) string {
	switch code {
	case domain.None:
		return ""
	case domain.Storage:
		return "钥匙串操作未完成，请检查系统提示后重试。"
	case domain.Network:
		return "网络暂时不可用，请稍后重试。"
	case domain.Timeout:
		return "请求超时，请重试。"
	case domain.ServiceRejected:
		return "服务暂时无法完成请求，请稍后重试。"
	case domain.ExpiredSession:
		return "登录已失效，请重新扫码。"
	case domain.Missing:
		return "尚未保存登录。"
	case domain.Busy:
		return "当前操作尚未完成，请稍候。"
	case domain.Canceled:
		return "操作已取消。"
	case domain.Closed:
		return "窗口已关闭。"
	default:
		return "操作未完成，请重试。"
	}
}
func (v *View) snapshot() presentation {
	if !v.visible {
		return presentation{}
	}
	s := v.controller.Snapshot()
	if v.phase != s.Phase || v.stateGeneration != s.Generation {
		v.confirmLogout = false
		v.restoreLogout = false
		v.actionError = domain.None
		v.phase = s.Phase
		v.stateGeneration = s.Generation
	}
	expired := v.syncQR(s, v.context.Now(), int(min(float32(320), v.width)))
	s.QR = domain.QR{}
	var expires time.Time
	if !expired && (s.Phase == domain.Waiting || s.Phase == domain.Scanned) {
		expires = s.ExpiresAt
	}
	s.ExpiresAt = time.Time{}
	heading, body := status(s)
	if v.embedded {
		switch s.Phase {
		case domain.SignedIn:
			body = "登录已保存在这台 Mac 的钥匙串中。"
		case domain.DeleteFailed:
			body = "登录可能仍保存在钥匙串中。可以重试退出，也可以稍后处理。"
		}
	}
	if expired {
		heading = "二维码已过期"
		body = "请取消本次登录，再重新生成二维码。"
	}
	if s.CloseRequested && s.Busy {
		body += " 操作结束后会关闭窗口。"
	}
	return presentation{
		visible: true, heading: heading, body: body, bitmap: v.bitmap, expires: expires,
		qrError: v.qrError, actionError: v.actionError, actions: actionState{State: s, confirmLogout: v.confirmLogout},
	}
}

func (v *View) Refresh() {
	if v.current != nil {
		v.current.Set(v.snapshot())
	}
}

func (v *View) Render() {
	ctx := gui.Current()
	gui.DynamicOn(func() float32 { return ctx.Size().Get().Width }, func(width float32) { v.RenderSized(ctx, width) })
}

func (v *View) RenderSized(c *gui.Context, width float32) {
	content := max(float32(1), width-48)
	width = min(480, content)
	v.context, v.width = c, width
	current := gui.NewSignal(v.snapshot())
	v.current = current
	gui.OnCleanup(func() {
		if v.current == current {
			v.current, v.context = nil, nil
			v.clearQR()
		}
	})
	gui.Watch(func() time.Time { return current.Get().expires }, func(expires, _ time.Time) {
		if !expires.IsZero() {
			gui.OnCleanup(c.After(expires.Sub(c.Now()), v.Refresh))
		}
	})
	gui.Show(func() bool { return current.Get().visible }, func() {
		scroll := gui.NewScrollState()
		page := gui.ScrollView().Key("login-scroll").TrackScroll(scroll)
		basic.ScrollEdge(page, scroll)
		page.Style(style.Size(style.Fill), style.Padding(24), style.Gap(16), style.Align(style.Center), basic.CenterText, basic.ContentBackground).Children(func() {
			signedIn := func() bool { return current.Get().actions.Phase == domain.SignedIn }
			gui.Column().Style(style.Width(width), style.Gap(8), style.Align(style.Center)).Children(func() {
				gui.Show(func() bool { return current.Get().actions.Phase == domain.SignedOut }, func() {
					basic.Icon(basic.TVMark, 48, basic.BrandInk)
				})
				basic.Text(func() string {
					if signedIn() && v.Identity != nil {
						if name := v.Identity(); name != "" {
							return name
						}
					}
					return "My Bilibili"
				}).Style(style.MaxWidth(width), style.SingleLine(true), basic.LargeTitle).TooltipTruncated()
				basic.Text(func() string { return current.Get().heading }).Key("login-status").Style(style.MaxWidth(width), basic.Title)
				basic.Text(func() string { return current.Get().body }).Key("login-explanation").Style(style.MaxWidth(width), basic.Secondary)
				gui.Show(func() bool { return signedIn() && !current.Get().actions.confirmLogout }, func() {
					basic.Button("完成", basic.Primary).Key("close-login").Style(style.Height(36), style.MinWidth(180)).OnClick(v.closePane)
				})
			})
			gui.DynamicOn(func() *gui.Bitmap { return current.Get().bitmap }, func(bitmap *gui.Bitmap) {
				if bitmap == nil {
					return
				}
				size, _ := bitmap.Size()
				gui.Row().Style(style.Width(width), style.Justify(style.Center)).Children(func() {
					gui.Box().Key("login-qr").Style(style.Size(float32(size)), basic.CodeBackground).Role(gui.RoleImage).Label("扫码登录二维码").Children(func() {
						basic.Image(bitmap).Style(style.Size(float32(size)))
					})
				})
			})
			errorStyle := style.Of(style.Width(width), basic.Danger)
			gui.Show(func() bool { return current.Get().qrError != domain.None }, func() {
				basic.Text("二维码暂时无法显示，请取消后重试。").Key("login-qr-error").Style(errorStyle)
			})
			gui.Show(func() bool { return current.Get().actions.Error != domain.None }, func() {
				basic.Text(func() string { return safeError(current.Get().actions.Error) }).Key("login-error").Style(errorStyle)
			})
			gui.Show(func() bool { return current.Get().actionError != domain.None }, func() {
				basic.Text(func() string { return safeError(current.Get().actionError) }).Key("login-action-error").Style(errorStyle)
			})
			gui.Column().Key("login-actions").Style(style.Width(width), style.Gap(10), style.Align(style.Center)).Children(func() {
				gui.DynamicOn(func() actionState { return current.Get().actions }, func(state actionState) { v.actions(state, width) })
			})
			gui.Show(func() bool { return !signedIn() }, func() {
				basic.Text("登录仅保存在这台 Mac 的钥匙串中。会话失效时需要重新登录。").Style(style.Width(content), basic.Secondary)
			})
		})
	})
}

func (v *View) closePane() {
	if !v.visible {
		return
	}
	if v.embedded {
		_ = v.Hide() // The safe cancellation result remains in actionError.
		if v.dismiss != nil {
			v.dismiss()
		}
		return
	}
	v.clearQR()
	v.requestClose(false)
}

func (v *View) button(key, label string, disabled bool, fn func()) gui.Element {
	return v.actionButton(key, label, basic.SecondaryAction, disabled, fn)
}

func (v *View) actionButton(key, label string, role basic.ButtonRole, disabled bool, fn func()) gui.Element {
	return basic.Button(label, role).Key(key).Style(style.Height(36), style.MinWidth(180)).Disabled(disabled).OnClick(func() {
		if v.visible {
			fn()
			v.Refresh()
		}
	})
}
func (v *View) actions(s actionState, width float32) {
	act := func(key, label string, fn func() error) { v.button(key, label, s.Busy, func() { v.action(fn) }) }
	if s.Phase == domain.SignedIn && s.Stored {
		basic.Divider()
	}
	if s.confirmLogout {
		basic.Text("退出会移除已保存的登录，下次需要重新扫码。是否继续？").Style(style.Width(width), basic.Body)
		v.button("cancel-logout", "取消退出", false, func() { v.confirmLogout, v.restoreLogout = false, true }).AutoFocus()
		v.button("confirm-logout", "确认退出登录", s.Busy, func() { v.confirmLogout = false; v.action(v.controller.Logout) }).Style(basic.Danger)
		return
	}
	switch s.Phase {
	case domain.SignedOut:
		v.actionButton("begin-login", "开始扫码登录", basic.Primary, s.Busy, func() { v.action(v.controller.Begin) })
	case domain.Expired:
		act("begin-login", "重新扫码登录", v.controller.Begin)
	case domain.Failed:
		if s.Error == domain.Storage {
			act("retry-restore", "重试恢复", v.controller.Restore)
		} else if !s.Stored && !s.Unsaved {
			act("begin-login", "重新生成二维码", v.controller.Begin)
		}
	case domain.Generating, domain.Waiting, domain.Scanned:
		v.button("cancel-login", "取消本次登录", false, func() { v.clearQR(); v.action(v.controller.Cancel) })
	case domain.Verifying:
		if !s.Unsaved {
			v.button("cancel-verify", "取消检查", false, func() { v.action(v.controller.Cancel) })
		}
	case domain.SaveFailed:
		act("retry-save", "重试保存", v.controller.RetrySave)
		if !v.embedded {
			v.button("discard-close", "放弃并关闭", s.Busy, func() { v.clearQR(); v.requestClose(true) })
			return
		}
		v.button("discard-attempt", "放弃本次登录", s.Busy || !s.Unsaved, func() { v.clearQR(); v.action(v.discardUnsaved) })
	case domain.VerifyFailed:
		act("retry-verify", "重新检查登录", v.controller.RetryVerify)
	case domain.DeleteFailed:
		act("retry-logout", "重试退出", v.controller.Logout)
		if !v.embedded {
			v.button("retained-close", "保留登录并关闭", s.Busy, func() { v.clearQR(); v.requestClose(true) })
			return
		}
	}
	if s.Stored && !s.Busy && (s.Phase == domain.SignedIn || s.Phase == domain.VerifyFailed || s.Phase == domain.Expired) {
		logout := v.button("logout", "退出登录…", false, func() { v.confirmLogout = true }).Style(basic.Danger)
		if v.restoreLogout {
			v.restoreLogout = false
			logout.AutoFocus()
		}
	}
	if s.Phase != domain.Done && s.Phase != domain.SignedIn {
		label := "关闭窗口"
		if v.embedded {
			label = "关闭面板"
		}
		v.button("close-login", label, false, v.closePane)
	}
}
