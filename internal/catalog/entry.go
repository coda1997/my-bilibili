package catalog

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func videoEntry(text string) (Entry, bool) {
	if len(text) == 12 && strings.HasPrefix(text, "BV") {
		for _, c := range []byte(text[2:]) {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				return Entry{}, false
			}
		}
		return Entry{Kind: BVEntry, ID: text}, true
	}
	if strings.HasPrefix(text, "av") {
		value := text[2:]
		if len(value) == 0 || len(value) > 19 {
			return Entry{}, false
		}
		for _, c := range []byte(value) {
			if c < '0' || c > '9' {
				return Entry{}, false
			}
		}
		aid, err := strconv.ParseInt(value, 10, 64)
		if err != nil || aid <= 0 {
			return Entry{}, false
		}
		return Entry{Kind: AVEntry, ID: strconv.FormatInt(aid, 10)}, true
	}
	return Entry{}, false
}

// VideoURL identifies a BV video, omitting the page for the default first part.
func VideoURL(id VideoID, page int) (string, error) {
	entry, ok := videoEntry(string(id))
	if !ok || entry.Kind != BVEntry || page < 1 || page > 1000 {
		return "", Invalid
	}
	link := "https://www.bilibili.com/video/" + entry.ID
	if page > 1 {
		link += "?p=" + strconv.Itoa(page)
	}
	return link, nil
}

func positiveDecimalID(value string) (string, bool) {
	if len(value) == 0 || len(value) > 19 {
		return "", false
	}
	for _, c := range []byte(value) {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return "", false
	}
	return strconv.FormatInt(id, 10), true
}

func liveEntry(text string) (Entry, bool) {
	if strings.HasPrefix(text, "live:") {
		if id, ok := positiveDecimalID(strings.TrimPrefix(text, "live:")); ok {
			return Entry{Kind: LiveEntry, ID: id}, true
		}
	}
	return Entry{}, false
}

// ParseEntry accepts one identity or a canonical video or live room URL.
// Tracking parameters are discarded here and never become API query values or implicit searches.
func ParseEntry(text string) (Entry, error) {
	if len(text) > 2048 || !utf8.ValidString(text) {
		return Entry{}, Invalid
	}
	text = strings.TrimSpace(text)
	if text == "" || strings.ContainsFunc(text, unicode.IsControl) {
		return Entry{}, Invalid
	}
	if entry, ok := videoEntry(text); ok {
		return entry, nil
	}
	if entry, ok := liveEntry(text); ok {
		return entry, nil
	}
	u, err := url.Parse(text)
	if err != nil {
		return Entry{}, Invalid
	}
	if u.Scheme == "" && u.Host == "" {
		return Entry{}, Invalid
	}
	if u.Scheme != "https" {
		return Entry{}, Unsupported
	}
	host := strings.ToLower(u.Hostname())
	if host != "www.bilibili.com" && host != "live.bilibili.com" {
		return Entry{}, Unsupported
	}
	if u.User != nil || u.Opaque != "" || strings.Contains(text, "#") || u.RawPath != "" ||
		strings.HasSuffix(u.Host, ":") || u.Port() != "" && u.Port() != "443" {
		return Entry{}, Invalid
	}
	path := strings.TrimSuffix(u.Path, "/")
	if host == "live.bilibili.com" {
		rawID, ok := strings.CutPrefix(path, "/")
		if !ok || strings.Contains(rawID, "/") {
			return Entry{}, Unsupported
		}
		id, ok := positiveDecimalID(rawID)
		if !ok {
			return Entry{}, Invalid
		}
		if _, err := url.ParseQuery(u.RawQuery); err != nil {
			return Entry{}, Invalid
		}
		return Entry{Kind: LiveEntry, ID: id}, nil
	}
	if !strings.HasPrefix(path, "/video/") {
		return Entry{}, Unsupported
	}
	entry, ok := videoEntry(strings.TrimPrefix(path, "/video/"))
	if !ok {
		return Entry{}, Invalid
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Entry{}, Invalid
	}
	if pages, exists := query["p"]; exists {
		if len(pages) != 1 || pages[0] == "" {
			return Entry{}, Invalid
		}
		for _, c := range []byte(pages[0]) {
			if c < '0' || c > '9' {
				return Entry{}, Invalid
			}
		}
		page, err := strconv.ParseUint(pages[0], 10, 16)
		if err != nil || page == 0 || page > 1000 {
			return Entry{}, Invalid
		}
		entry.Page = int(page)
	}
	return entry, nil
}

// ParseSearchInput returns either a direct video entry or a search keyword.
// Never send a rejected video link or its tracking parameters to search.
func ParseSearchInput(text string) (Entry, string, error) {
	entry, err := ParseEntry(text)
	if err == nil {
		return entry, "", nil
	}
	lower := strings.ToLower(strings.TrimSpace(text))
	if strings.Contains(lower, "://") || strings.HasPrefix(lower, "//") ||
		strings.HasPrefix(lower, "https:") || strings.HasPrefix(lower, "http:") ||
		strings.Contains(lower, "bilibili.com/") || strings.Contains(lower, "b23.tv/") {
		return Entry{}, "", err
	}
	query, err := ValidateQuery(text)
	return Entry{}, query, err
}

func ValidateQuery(text string) (string, error) {
	if !utf8.ValidString(text) {
		return "", Invalid
	}
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 512 || utf8.RuneCountInString(text) > 128 || strings.ContainsFunc(text, unicode.IsControl) {
		return "", Invalid
	}
	return text, nil
}
