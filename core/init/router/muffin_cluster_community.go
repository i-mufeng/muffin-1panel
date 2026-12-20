//go:build !xpack && !enterprise

package router

import (
	"net/http"

	"github.com/1Panel-dev/1Panel/core/app/auth"
	"github.com/1Panel-dev/1Panel/core/init/session/psession"
	"github.com/1Panel-dev/1Panel/core/internal/muffincluster"
	"github.com/1Panel-dev/1Panel/core/middleware"
	"github.com/gin-gonic/gin"
)

func registerMuffinCluster(r *gin.Engine) {
	r.GET("/api/v2/muffin-cluster/snapshot", middleware.SessionAuth(), requireMuffinAdmin, gin.WrapF(muffincluster.Snapshot))
}

// Community Edition has no granular host_monitor_view permission provider.
// Only an interactive panel administrator may read the aggregate snapshot.
func requireMuffinAdmin(c *gin.Context) {
	user, err := auth.RequireAPIKeySession(c)
	if err != nil || user.ID != psession.SuperAdminSessionUserID || user.Role != "ADMIN" {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	c.Next()
}
