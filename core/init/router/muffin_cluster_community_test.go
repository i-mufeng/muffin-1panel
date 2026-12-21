//go:build !xpack && !enterprise

package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/1Panel-dev/1Panel/core/constant"
	"github.com/1Panel-dev/1Panel/core/global"
	"github.com/1Panel-dev/1Panel/core/i18n"
	"github.com/1Panel-dev/1Panel/core/init/session/psession"
	"github.com/1Panel-dev/1Panel/core/middleware"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

func TestMuffinOriginAndCSRF(t *testing.T) {
	oldSession, oldLogger, oldLocale := global.SESSION, global.LOG, global.I18n
	t.Cleanup(func() { global.SESSION, global.LOG, global.I18n = oldSession, oldLogger, oldLocale })
	global.SESSION = psession.NewPSession("")
	global.LOG = logrus.New()
	global.LOG.SetOutput(io.Discard)
	i18n.Init()
	const path = "/api/v2/muffin-cluster/action"
	for _, tc := range []struct {
		name, origin, site string
		csrf               bool
		want               int
	}{
		{"same origin", "https://example.test", "same-origin", true, 204},
		{"missing csrf", "https://example.test", "same-origin", false, 403},
		{"missing origin", "", "same-origin", true, 403},
		{"wrong scheme", "http://example.test", "same-origin", true, 403},
		{"wrong host", "https://other.test", "same-origin", true, 403},
		{"cross site", "https://example.test", "cross-site", true, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "https://example.test"+path, nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			req.Header.Set("Sec-Fetch-Site", tc.site)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = req
			user := psession.SessionUser{ID: psession.SuperAdminSessionUserID, Role: "ADMIN", Name: t.Name()}
			if err := global.SESSION.Set(c, user, true, 60); err != nil {
				t.Fatal(err)
			}
			for _, cookie := range w.Result().Cookies() {
				req.AddCookie(cookie)
				if tc.csrf && cookie.Name == constant.CSRFTokenName {
					req.Header.Set(constant.CSRFHeaderName, cookie.Value)
				}
			}
			r := gin.New()
			r.Use(middleware.CSRFTokenGuard())
			r.POST(path, requireMuffinAdmin, muffinOrigin, func(c *gin.Context) { c.Status(http.StatusNoContent) })
			w = httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestMuffinRoute(t *testing.T) {
	r := gin.New()
	registerMuffinCluster(r)
	routes := r.Routes()
	want := map[string]bool{
		"GET /api/v2/muffin-cluster/snapshot":     true,
		"GET /api/v2/muffin-cluster/office":       true,
		"GET /api/v2/muffin-cluster/capabilities": true,
		"POST /api/v2/muffin-cluster/action":      true,
	}
	for _, route := range routes {
		key := route.Method + " " + route.Path
		if !want[key] {
			t.Fatalf("unexpected route %s", key)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatal("missing cluster route")
	}
}

func TestMuffinAdmin(t *testing.T) {
	previous := global.SESSION
	global.SESSION = psession.NewPSession("")
	t.Cleanup(func() { global.SESSION = previous })
	admin := psession.SessionUser{ID: psession.SuperAdminSessionUserID, Role: "ADMIN", Name: t.Name()}
	other := admin
	other.ID = "other"
	for _, tc := range []struct {
		name string
		user psession.SessionUser
		flag string
		want int
	}{
		{"interactive", admin, "", http.StatusNoContent},
		{"anonymous", psession.SessionUser{}, "", http.StatusForbidden},
		{"other", other, "", http.StatusForbidden},
		{"api", admin, "API_AUTH", http.StatusForbidden},
		{"local", admin, "LOCAL_REQUEST", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.user.ID != "" {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = req
				if err := global.SESSION.Set(c, tc.user, false, 60); err != nil {
					t.Fatal(err)
				}
				for _, cookie := range w.Result().Cookies() {
					req.AddCookie(cookie)
				}
			}
			r := gin.New()
			r.GET("/", func(c *gin.Context) {
				if tc.flag != "" {
					c.Set(tc.flag, true)
				}
			}, requireMuffinAdmin, func(c *gin.Context) { c.Status(http.StatusNoContent) })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}
