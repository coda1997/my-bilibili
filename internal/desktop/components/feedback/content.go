package feedback

import (
	"errors"

	"my-bilibili/internal/catalog"
)

func ContentCode(err error) catalog.Code {
	if err == nil {
		return catalog.None
	}
	var code catalog.Code
	if errors.As(err, &code) && code != catalog.None {
		return code
	}
	return catalog.Unavailable
}

func ContentMessage(code catalog.Code) string {
	switch code {
	case catalog.None:
		return ""
	case catalog.Invalid:
		return "输入内容不符合要求，请检查后重试。"
	case catalog.Unsupported:
		return "暂不支持此类内容或链接。"
	case catalog.Canceled:
		return "请求已取消。"
	case catalog.Timeout:
		return "请求超时，请重试。"
	case catalog.Network:
		return "网络暂时不可用，请重试。"
	case catalog.Restricted:
		return "当前内容受限，暂时无法播放。"
	case catalog.LoginRequired:
		return "需要登录后才能查看此内容。"
	case catalog.SessionExpired:
		return "登录已失效，请重新登录。"
	case catalog.VerificationRequired:
		return "服务需要进一步验证。"
	case catalog.RateLimited:
		return "请求过于频繁，请稍后重试。"
	case catalog.ServiceUnavailable:
		return "服务暂时不可用，请稍后重试。"
	case catalog.Closed:
		return "当前内容会话已关闭。"
	case catalog.QualityUnavailable:
		return "所选画质暂不可用。"
	case catalog.LiveOfflineCode:
		return "主播暂未开播。"
	case catalog.LiveRoundCode:
		return "当前为轮播状态，暂不支持轮播流。"
	default:
		return "当前内容暂不可用，请重试。"
	}
}
