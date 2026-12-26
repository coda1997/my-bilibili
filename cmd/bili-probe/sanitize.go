package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const sanitizedURL = "https://example.invalid/redacted"

// Keep only protocol field names. In particular, reply maps can be keyed by
// user content, so even a map with all its values redacted is not safe.
func contractField(key string) bool {
	switch key {
	case "code", "message", "ttl", "data", "isLogin", "mid", "uname", "face",
		"wbi_img", "img_url", "sub_url", "b_3", "b_4", "b_nut", "v_voucher",
		"page", "numPages", "numResults", "result", "item", "goto", "type",
		"bvid", "bv_id", "aid", "cid", "oid", "id", "title", "author", "owner",
		"name", "duration", "pic", "upic", "play", "video_review", "pubdate",
		"stat", "danmaku", "view", "desc", "pages", "part", "redirect_url",
		"rights", "movie", "pay", "ugc_pay", "is_stein_gate", "ugc_pay_preview",
		"arc_pay", "is_chargeable_season", "is_upower_exclusive", "is_upower_preview",
		"quality", "accept_quality", "accept_description", "accept_format",
		"support_formats", "format", "new_description", "display_desc", "superscript",
		"dash", "video", "audio", "bandwidth", "codecs", "codecid", "width", "height",
		"mimeType", "mime_type", "baseUrl", "base_url", "play_url",
		"replies", "member", "avatar", "content", "list", "items", "has_more",
		"num", "size", "acount", "rpid", "root", "parent", "ctime", "rcount",
		"action", "like", "favorite", "coin",
		"offset", "modules", "module_author", "module_dynamic", "major", "archive",
		"pub_ts", "duration_text", "cover", "history", "business", "author_name",
		"author_mid", "author_face", "view_at", "cursor", "max", "progress", "state",
		"count", "medias", "info", "media_count", "attr", "upper", "cnt_info", "fav_state":
		return true
	}
	return false
}

func sanitizeJSON(data []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode JSON")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("trailing JSON")
	}
	// Only the top-level service status is useful verbatim. Nested codes
	// (including those in arrays) may be identifiers.
	root, _ := value.(map[string]any)
	code, numeric := root["code"].(json.Number)
	shape := contractShape(value, "")
	if numeric {
		if n, err := code.Int64(); err == nil && n >= -99999 && n <= 99999 {
			root["code"] = n
		} else {
			root["code"] = -1
		}
	}
	return json.Marshal(shape)
}

// The live adapter consumes the original body. Record only a bounded sample
// of its shape, never an upstream string, flag, timestamp or identifier.
func contractShape(value any, key string) any {
	switch v := value.(type) {
	case map[string]any:
		for name, child := range v {
			if !contractField(name) {
				delete(v, name)
				continue
			}
			v[name] = contractShape(child, name)
		}
		return v
	case []any:
		v = v[:min(len(v), 3)]
		for i := range v {
			v[i] = contractShape(v[i], key)
		}
		return v
	case string:
		switch key {
		case "bvid", "bv_id":
			return "BV0000000001"
		case "aid", "cid", "oid":
			return "1"
		case "mid", "author_mid", "id", "offset":
			return "0"
		}
		if strings.Contains(v, "//") {
			return sanitizedURL
		}
		return "REDACTED"
	case json.Number:
		if strings.ContainsAny(string(v), ".eE") {
			return json.Number("0.0")
		}
		if key == "aid" || key == "cid" || key == "oid" {
			return 1
		}
		return 0
	case bool:
		return false
	default:
		return nil
	}
}

func verifySanitized(data []byte, secrets []string) error {
	for _, secret := range secrets {
		if len(secret) >= 6 && bytes.Contains(data, []byte(secret)) {
			return fmt.Errorf("sanitized data retained a sensitive value")
		}
	}
	// Check the output vocabulary independently of the projection rules.
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil || decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("invalid sanitized response")
	}
	if root, ok := value.(map[string]any); ok {
		if code, ok := root["code"].(json.Number); ok {
			if n, err := code.Int64(); err != nil || n < -99999 || n > 99999 {
				return fmt.Errorf("invalid service status")
			}
			delete(root, "code")
		}
	}
	if !safeShape(value) {
		return fmt.Errorf("unexpected data in sanitized response")
	}
	return nil
}

func safeShape(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if !contractField(key) || !safeShape(child) {
				return false
			}
		}
	case []any:
		if len(v) > 3 {
			return false
		}
		for _, child := range v {
			if !safeShape(child) {
				return false
			}
		}
	default:
		switch v {
		case nil, false, "REDACTED", sanitizedURL, "BV0000000001", "0", "1",
			json.Number("0"), json.Number("1"), json.Number("0.0"):
			return true
		}
		return false
	}
	return true
}
