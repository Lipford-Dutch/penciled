package admin

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// maxSearch caps a search, in characters.
const maxSearch = 200

// searchQuery is the ?q= search on the appointments list and its export,
// trimmed and cut to maxSearch characters.
func searchQuery(r *http.Request) string {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > maxSearch {
		q = string([]rune(q)[:maxSearch])
	}
	return q
}
