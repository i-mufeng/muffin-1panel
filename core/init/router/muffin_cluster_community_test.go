//go:build !xpack && !enterprise

package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/1Panel-dev/1Panel/core/global"
	"github.com/1Panel-dev/1Panel/core/init/session/psession"
	"github.com/gin-gonic/gin"
)

func TestMuffinRoute(t *testing.T) {
	r := gin.New()
	registerMuffinCluster(r)
	routes := r.Routes()
	if len(routes) != 1 || routes[0].Method != http.MethodGet || routes[0].Path != "/api/v2/muffin-cluster/snapshot" {
		t.Fatal("expected only the snapshot GET route")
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
