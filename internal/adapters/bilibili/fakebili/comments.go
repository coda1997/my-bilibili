package fakebili

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

type comment struct {
	id, oid, mid, root, parent, likes int
	message                           string
	liked                             map[int]bool
	replies                           []*comment
}

func (s *Server) addComment(oid, mid, root, parent int, message string) *comment {
	s.nextComment++
	c := &comment{id: s.nextComment, oid: oid, mid: mid, root: root, parent: parent, message: message, liked: make(map[int]bool)}
	s.comments[oid] = append(s.comments[oid], c)
	return c
}

func (c *comment) row(mid int) object {
	action := 0
	if c.liked[mid] {
		action = 1
	}
	var preview []object
	for _, child := range c.replies[:min(2, len(c.replies))] {
		preview = append(preview, child.row(mid))
	}
	return object{"oid": c.oid, "rpid": c.id, "mid": c.mid, "root": c.root, "parent": c.parent,
		"ctime": 1700000000 + c.id, "like": c.likes + len(c.liked), "action": action, "rcount": len(c.replies), "replies": preview,
		"member": object{"uname": fmt.Sprintf("Viewer %d", c.mid)}, "content": object{"message": c.message}}
}

func (s *Server) serveComments(w http.ResponseWriter, path string, q, form url.Values, u *user) {
	mid := 0
	if u != nil {
		mid = u.mid
	}
	if path == CommentLike || path == CommentAdd {
		if u == nil || form.Get("csrf") != u.csrf {
			reply(w, -101, nil)
			return
		}
		q = form
	}
	oid := number(q.Get("oid"))
	if oid == 0 || oid > archives || q.Get("type") != "1" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	code, data := s.commentResponse(path, oid, mid, q)
	s.mu.Unlock()
	reply(w, code, data)
}

func (s *Server) commentResponse(path string, oid, mid int, q url.Values) (int, object) {
	if s.comments[oid] == nil {
		// Archive one keeps the single-row browse contract.
		first := s.addComment(oid, 1, 0, 0, "Blue signal")
		first.likes = 25
		if oid != 1 {
			for i := 2; i <= 23; i++ {
				s.addComment(oid, i, 0, 0, fmt.Sprintf("Comment %d", i))
			}
			for i := 1; i <= 12; i++ {
				first.replies = append(first.replies, s.addComment(oid, i, first.id, first.id, fmt.Sprintf("Reply %d", i)))
			}
		}
	}
	byID := make(map[int]*comment)
	var roots []*comment
	for _, c := range s.comments[oid] {
		byID[c.id] = c
		if c.root == 0 {
			roots = append(roots, c)
		}
	}
	root := byID[number(q.Get("root"))]
	switch path {
	case CommentLike:
		c := byID[number(q.Get("rpid"))]
		if len(q) != 5 || c == nil || q.Get("action") != "1" && q.Get("action") != "0" {
			return -400, nil
		}
		if q.Get("action") == "1" {
			c.liked[mid] = true
		} else {
			delete(c.liked, mid)
		}
		return 0, nil
	case CommentAdd:
		message := strings.TrimSpace(q.Get("message"))
		if message == "" || utf8.RuneCountInString(message) > 1000 {
			return -400, nil
		}
		var c *comment
		if len(q) == 4 {
			c = s.addComment(oid, mid, 0, 0, message)
		} else {
			parent := byID[number(q.Get("parent"))]
			if len(q) != 6 || root == nil || root.root != 0 || parent == nil || parent != root && parent.root != root.id {
				return -400, nil
			}
			c = s.addComment(oid, mid, root.id, parent.id, message)
			root.replies = append(root.replies, c)
		}
		return 0, object{"rpid": c.id, "reply": c.row(mid)}
	}
	page, size := number(q.Get("pn")), number(q.Get("ps"))
	if len(q) != 5 || page < 1 {
		return -400, nil
	}
	items := roots
	if path == CommentReplies {
		if root == nil || root.root != 0 || size != 10 {
			return -400, nil
		}
		items = root.replies
	} else {
		if size != 20 || q.Get("sort") != "0" && q.Get("sort") != "2" {
			return -400, nil
		}
		if q.Get("sort") == "0" {
			slices.Reverse(items)
		} else {
			slices.SortStableFunc(items, func(a, b *comment) int {
				return cmp.Compare(b.likes+len(b.liked), a.likes+len(a.liked))
			})
		}
	}
	start := min(len(items), (page-1)*size)
	var rows []object
	for _, c := range items[start:min(len(items), start+size)] {
		rows = append(rows, c.row(mid))
	}
	return 0, object{"page": object{"num": page, "count": len(items), "size": size}, "replies": rows}
}
