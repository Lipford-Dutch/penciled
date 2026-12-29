package admin

import (
	"net/http"
	"strings"
)

// RegisteredRoutes lets the external authentication test exercise the same
// patterns registered on the real ServeMux.
func (h *Handler) RegisteredRoutes() []routeInfo {
	var routes []routeInfo
	h.registerRoutes(func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		method, path, _ := strings.Cut(pattern, " ")
		routes = append(routes, routeInfo{Method: method, Path: path})
	})
	return routes
}

type routeInfo struct {
	Method string
	Path   string
}
