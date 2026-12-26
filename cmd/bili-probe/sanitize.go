package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strings"
)

var (
	ipv4Pattern        = regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`)
	ipv6Pattern        = regexp.MustCompile(`(?i)(?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}`)
	urlPattern         = regexp.MustCompile(`(?i)https?://[^\s"'<>]+`)
	protocolURLPattern = regexp.MustCompile(`(?i)//[^\s"'<>]+`)
	cookiePattern      = regexp.MustCompile(`(?i)\b(?:SESSDATA|bili_jct|buvid[0-9]*|DedeUserID|sid|csrf)\s*=\s*[^;&\s]+`)
	tokenPattern       = regexp.MustCompile(`(?i)\b(sign|auth_key|os|deadline|w_rid|token)=([^&\s"'<>]+)`)
)

const sanitizedURL = "https://example.invalid/redacted"
const urlReplacementMarker = "\x00bili-probe-url-redacted\x00"

func sanitizeJSON(data []byte) ([]byte, []string, error) {
	return sanitizeJSONForResponse(data, "", nil)
}

func sanitizeJSONForResponse(data []byte, path string, extra []string) ([]byte, []string, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, nil, fmt.Errorf("decode JSON")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, nil, fmt.Errorf("trailing JSON")
	}
	banned := unique(append(collectSensitive(value), extra...))
	clean := scrubValue(value, "", banned, personalRoute(path))
	encoded, err := json.Marshal(clean)
	if err != nil {
		return nil, nil, fmt.Errorf("encode sanitized JSON")
	}
	return encoded, banned, nil
}

func collectSensitive(value any) []string {
	var values []string
	var walk func(any, string)
	walk = func(current any, key string) {
		switch item := current.(type) {
		case map[string]any:
			for name, nested := range item {
				if sensitiveKey(name) {
					for _, raw := range scalarStrings(nested) {
						if len(raw) >= 6 && raw != "[REDACTED]" {
							values = append(values, raw)
						}
					}
				}
				walk(nested, name)
			}
		case []any:
			for _, nested := range item {
				walk(nested, key)
			}
		case string:
			if strings.Contains(item, "://") {
				values = append(values, item)
			}
			values = append(values, protocolURLPattern.FindAllString(item, -1)...)
			for _, match := range append(ipv4Pattern.FindAllString(item, -1), ipv6Pattern.FindAllString(item, -1)...) {
				if net.ParseIP(match) != nil {
					values = append(values, match)
				}
			}
		}
	}
	walk(value, "")
	return unique(values)
}

func scalarStrings(value any) []string {
	switch item := value.(type) {
	case string:
		return []string{item}
	case json.Number:
		return []string{string(item)}
	case []any:
		var values []string
		for _, nested := range item {
			values = append(values, scalarStrings(nested)...)
		}
		return values
	default:
		return nil
	}
}

func scrubValue(value any, key string, banned []string, personal bool) any {
	switch item := value.(type) {
	case map[string]any:
		clean := make(map[string]any, len(item))
		for name, nested := range item {
			switch normalized := normalizeKey(name); {
			case personal && isPersonalIdentifier(normalized):
				clean[name] = zeroLike(nested)
			case isIdentityID(normalized):
				clean[name] = zeroLike(nested)
			case normalized == "bvid":
				clean[name] = "BV0000000001"
			case normalized == "cid" || normalized == "aid" || normalized == "oid":
				clean[name] = oneLike(nested)
			case normalized == "viewat" || normalized == "max" && key == "cursor" ||
				personal && isPersonalHistoryField(normalized):
				clean[name] = zeroLike(nested)
			case isPrivateText(normalized):
				clean[name] = redactedLike(nested)
			default:
				clean[name] = scrubValue(nested, normalized, banned, personal)
			}
		}
		return clean
	case []any:
		clean := make([]any, len(item))
		for i, nested := range item {
			clean[i] = scrubValue(nested, key, banned, personal)
		}
		return clean
	case string:
		clean := scrubString(item)
		for _, secret := range banned {
			if len(secret) >= 6 {
				clean = strings.ReplaceAll(clean, secret, "[REDACTED]")
			}
		}
		return clean
	case json.Number:
		if strings.ContainsAny(string(item), ".eE") {
			return item
		}
		return item
	default:
		return value
	}
}

func scrubString(value string) string {
	if parsed, err := url.Parse(value); err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" {
		return sanitizedURL
	}
	value = urlPattern.ReplaceAllString(value, urlReplacementMarker)
	value = protocolURLPattern.ReplaceAllString(value, urlReplacementMarker)
	value = strings.ReplaceAll(value, urlReplacementMarker, sanitizedURL)
	value = cookiePattern.ReplaceAllString(value, "[REDACTED]")
	value = tokenPattern.ReplaceAllString(value, "[REDACTED]")
	value = ipv4Pattern.ReplaceAllStringFunc(value, func(candidate string) string {
		if net.ParseIP(candidate) != nil {
			return "0.0.0.0"
		}
		return candidate
	})
	value = ipv6Pattern.ReplaceAllStringFunc(value, func(candidate string) string {
		if net.ParseIP(candidate) != nil {
			return "::"
		}
		return candidate
	})
	return value
}

func sensitiveKey(key string) bool {
	normalized := normalizeKey(key)
	return isIdentityID(normalized) || isPrivateText(normalized) ||
		strings.Contains(normalized, "cookie") || strings.Contains(normalized, "token") ||
		strings.Contains(normalized, "csrf") || strings.Contains(normalized, "buvid") ||
		strings.Contains(normalized, "authkey") || strings.Contains(normalized, "sessdata")
}

func personalRoute(path string) bool {
	switch path {
	case "/x/polymer/web-dynamic/v1/feed/all", "/x/web-interface/history/cursor",
		"/x/v2/history/toview", "/x/v3/fav/folder/created/list-all", "/x/v3/fav/resource/list":
		return true
	default:
		return false
	}
}

func isPersonalIdentifier(key string) bool {
	switch key {
	case "id", "idstr", "mediaid", "folderid", "rpid", "historyid", "offset":
		return true
	default:
		return false
	}
}

func isPersonalHistoryField(key string) bool {
	switch key {
	case "progress", "watchedat", "mtime", "ctime", "lastplaytime":
		return true
	default:
		return false
	}
}

func isIdentityID(key string) bool {
	return key == "mid" || key == "uid" || key == "upid" || key == "userid" ||
		key == "creatorid" || key == "accountid" || key == "dedeuserid" ||
		strings.HasSuffix(key, "mid") || strings.HasSuffix(key, "uid")
}

func isPrivateText(key string) bool {
	switch key {
	case "name", "uname", "username", "nickname", "nick", "face", "avatar", "avatarurl",
		"cookie", "authorization", "token", "csrf", "bilijct", "sessdata", "buvid", "buvid3",
		"sign", "authkey", "ip", "clientip", "remoteip", "message", "author", "authorname",
		"creator", "creatorname", "title", "description", "desc", "part", "b3", "b4", "bnut", "vvoucher":
		return true
	}
	return strings.Contains(key, "avatar") || strings.Contains(key, "face")
}

func normalizeKey(key string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(key) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func zeroLike(value any) any {
	switch value.(type) {
	case string:
		return "0"
	case json.Number:
		return json.Number("0")
	default:
		return nil
	}
}

func oneLike(value any) any {
	switch value.(type) {
	case string:
		return "1"
	case json.Number:
		return json.Number("1")
	default:
		return nil
	}
}

func redactedLike(value any) any {
	switch value.(type) {
	case string:
		return "REDACTED"
	case json.Number:
		return json.Number("0")
	case []any:
		return []any{}
	default:
		return nil
	}
}

func unique(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func verifySanitized(data []byte, banned []string) error {
	return verifySanitizedForResponse(data, banned, "")
}

func verifySanitizedForResponse(data []byte, banned []string, path string) error {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("sanitized data is not JSON")
	}
	text := string(data)
	for _, secret := range banned {
		if len(secret) >= 6 && strings.Contains(text, secret) {
			return fmt.Errorf("sanitized data retained a sensitive value")
		}
	}
	if cookiePattern.Match(data) || tokenPattern.Match(data) {
		return fmt.Errorf("sanitized data retained a credential token")
	}
	for _, match := range urlPattern.FindAllString(text, -1) {
		parsed, err := url.Parse(match)
		if err != nil || parsed.Host != "example.invalid" {
			return fmt.Errorf("sanitized data retained an absolute URL")
		}
	}
	for _, match := range protocolURLPattern.FindAllString(text, -1) {
		parsed, err := url.Parse("https:" + match)
		if err != nil || parsed.Host != "example.invalid" {
			return fmt.Errorf("sanitized data retained a protocol-relative URL")
		}
	}
	for _, match := range ipv4Pattern.FindAll(data, -1) {
		if net.ParseIP(string(match)) != nil && string(match) != "0.0.0.0" {
			return fmt.Errorf("sanitized data retained an IP address")
		}
	}
	for _, match := range ipv6Pattern.FindAll(data, -1) {
		if net.ParseIP(string(match)) != nil && string(match) != "::" {
			return fmt.Errorf("sanitized data retained an IP address")
		}
	}
	return verifyKeys(value, personalRoute(path))
}

func verifyKeys(value any, personal bool) error {
	switch item := value.(type) {
	case map[string]any:
		for key, nested := range item {
			if isIdentityID(normalizeKey(key)) || isPrivateText(normalizeKey(key)) ||
				strings.Contains(normalizeKey(key), "cookie") || strings.Contains(normalizeKey(key), "token") ||
				personal && (isPersonalIdentifier(normalizeKey(key)) || isPersonalHistoryField(normalizeKey(key))) {
				switch nested.(type) {
				case string, float64:
					if text, ok := nested.(string); ok && text != "" && text != "0" && text != "REDACTED" {
						return fmt.Errorf("sensitive field was not replaced")
					}
					if number, ok := nested.(float64); ok && number != 0 {
						return fmt.Errorf("sensitive field was not replaced")
					}
				}
			}
			if err := verifyKeys(nested, personal); err != nil {
				return err
			}
		}
	case []any:
		for _, nested := range item {
			if err := verifyKeys(nested, personal); err != nil {
				return err
			}
		}
	}
	return nil
}
