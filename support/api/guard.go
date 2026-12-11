package api

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/services"
)

const csp = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

type Headers struct{}

func (Headers) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	h := res.Header
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	// NOTE: assets in public/ carry their install time as Last-Modified, so without this the
	// WebView may keep old JS after `make install` and pair it with the new page.
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-cache")
	}
	return res
}

// NOTE: deskd listens on localhost, so any website open in the browser can try to call it.
// The Host check blocks DNS-rebinding, and Origin/Sec-Fetch-Site blocks cross-site POSTs.
type HostGuard struct{ Port int }

func (g HostGuard) Handle(r *web.Request, next web.Next) *web.Response {
	host := strings.ToLower(r.Host)
	if host != fmt.Sprintf("127.0.0.1:%d", g.Port) && host != fmt.Sprintf("localhost:%d", g.Port) {
		return web.Text("invalid host\n").WithStatus(http.StatusForbidden)
	}
	return next(r)
}

type Guard struct{ Port int }

func (g Guard) Handle(r *web.Request, next web.Next) *web.Response {
	var res *web.Response
	switch {
	case !validToken(r.Header.Get("X-Desk-Token"), services.From(r).Token):
		res = JSON(map[string]string{"error": "unauthorized"}, http.StatusUnauthorized)
	case r.Method != http.MethodGet && !sameOrigin(r, g.Port):
		res = JSON(map[string]string{"error": "cross-origin request rejected"}, http.StatusForbidden)
	default:
		res = next(r)
	}
	res.Header.Set("Cache-Control", "no-store")
	return res
}

func validToken(got, want string) bool {
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func sameOrigin(r *web.Request, port int) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	return origin == fmt.Sprintf("http://127.0.0.1:%d", port) || origin == fmt.Sprintf("http://localhost:%d", port)
}
