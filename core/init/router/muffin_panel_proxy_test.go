//go:build !xpack && !enterprise

package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMuffinPanelHTTPS(t *testing.T) {
	const public = "panel.example.test"
	before := muffinPanelHost
	t.Cleanup(func() { muffinPanelHost = before })
	muffinPanelHost = public
	for _, tc := range []struct {
		name, host, peer, scheme, origin string
		mfa                              bool
		want                             int
	}{
		{"bound", public, "127.0.0.1:55211", "https", "https://" + public, true, 204},
		{"needs MFA", public, "127.0.0.1:55211", "https", "https://" + public, false, 503},
		{"no TLS terminator", public, "127.0.0.1:55211", "", "https://" + public, true, 503},
		{"other peer", public, "192.0.2.1:55211", "https", "https://" + public, true, 503},
		{"SSH", "127.0.0.1:29122", "127.0.0.1:55211", "", "http://127.0.0.1:29122", false, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.Use(requirePanelMFA(public, func() bool { return tc.mfa }))
			router.POST("/", muffinOrigin, func(c *gin.Context) { c.Status(http.StatusNoContent) })
			r := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/", nil)
			r.RemoteAddr = tc.peer
			r.Header.Set("X-Forwarded-Proto", tc.scheme)
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}
