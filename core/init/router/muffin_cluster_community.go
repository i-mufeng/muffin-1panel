//go:build !xpack && !enterprise

package router

import (
	"net/http"
	"strings"

	"github.com/1Panel-dev/1Panel/core/app/api/v2/helper"
	"github.com/1Panel-dev/1Panel/core/app/auth"
	"github.com/1Panel-dev/1Panel/core/app/dto"
	"github.com/1Panel-dev/1Panel/core/global"
	"github.com/1Panel-dev/1Panel/core/init/session/psession"
	"github.com/1Panel-dev/1Panel/core/internal/muffincluster"
	"github.com/1Panel-dev/1Panel/core/middleware"
	"github.com/gin-gonic/gin"
)

func registerMuffinCluster(r *gin.Engine) {
	group := r.Group("/api/v2/muffin-cluster", middleware.SessionAuth(), requireMuffinAdmin)
	group.GET("/snapshot", gin.WrapF(muffincluster.Snapshot))
	group.GET("/office", muffinOrigin, gin.WrapF(muffincluster.Office))
	group.GET("/capabilities", muffinOrigin, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if c.Request.URL.RawQuery != "" || c.Request.URL.ForceQuery {
			respondMuffinError(c, http.StatusBadRequest)
			return
		}
		helper.SuccessWithData(c, muffincluster.Available(c.Request.Context()))
	})
	// Router already applies the panel's CSRFTokenGuard before this group.
	group.POST("/action", muffinOrigin, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		result, code := muffincluster.Submit(c.Request, muffinAudit)
		if code != http.StatusOK {
			respondMuffinError(c, code)
			return
		}
		helper.SuccessWithData(c, result)
	})
}

// Community Edition has no granular host_monitor_view permission provider.
// Only an interactive panel administrator may read the aggregate snapshot.
func requireMuffinAdmin(c *gin.Context) {
	user, err := auth.RequireAPIKeySession(c)
	if err != nil || user.ID != psession.SuperAdminSessionUserID || user.Role != "ADMIN" {
		c.AbortWithStatusJSON(http.StatusForbidden, dto.Response{Code: http.StatusForbidden, Message: "Interactive panel administrator required"})
		return
	}
	c.Next()
}

func muffinOrigin(c *gin.Context) {
	r := c.Request
	origins := r.Header.Values("Origin")
	sites := r.Header.Values("Sec-Fetch-Site")
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	// Only the explicitly configured local TLS terminator can assert HTTPS.
	if muffinHTTPSProxy(r, muffinPanelHost) {
		scheme = "https://"
	}
	sameOrigin := len(origins) == 1 && strings.EqualFold(origins[0], scheme+r.Host)
	if r.Method == http.MethodGet && len(origins) == 0 {
		sameOrigin = true
	}
	if r.Host == "" || !sameOrigin || len(sites) > 1 || (len(sites) == 1 && sites[0] != "same-origin") {
		if r.Method == http.MethodPost {
			muffinAudit("invalid", "-", http.StatusForbidden)
		}
		c.AbortWithStatusJSON(http.StatusForbidden, dto.Response{Code: http.StatusForbidden, Message: "Same-origin request required"})
		return
	}
	c.Next()
}

func muffinAudit(kind, tag string, code int) {
	global.LOG.Infof("muffin_cluster actor=panel-admin action=%s target_hash=%s code=%d", kind, tag, code)
}

func respondMuffinError(c *gin.Context, code int) {
	text := map[int]string{
		http.StatusBadRequest:         "Invalid action or confirmation",
		http.StatusForbidden:          "Action disabled or target outside policy",
		http.StatusConflict:           "Target changed. Refresh and confirm again",
		http.StatusServiceUnavailable: "Unable to verify the change. Refresh the target before retrying",
	}
	c.AbortWithStatusJSON(code, dto.Response{Code: code, Message: text[code]})
}
