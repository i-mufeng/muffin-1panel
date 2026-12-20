package router

import (
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/1Panel-dev/1Panel/core/app/repo"
	"github.com/1Panel-dev/1Panel/core/constant"
	"github.com/gin-gonic/gin"
)

// The public edge must replace Host and X-Forwarded-Proto. Local SSH
// forwarding uses 127.0.0.1 as Host and remains available for recovery.
var muffinPanelHost = os.Getenv("MUFFIN_PANEL_HTTPS_HOST")

func muffinHTTPSProxy(r *http.Request, host string) bool {
	if host == "" || !strings.EqualFold(r.Host, host) {
		return false
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	proto := r.Header.Values("X-Forwarded-Proto")
	return err == nil && peer == "127.0.0.1" && len(proto) == 1 && proto[0] == "https"
}

func requirePanelMFA(host string, enabled func() bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if strings.EqualFold(c.Request.Host, host) {
			if !muffinHTTPSProxy(c.Request, host) || !enabled() {
				c.Header("Cache-Control", "no-store")
				c.AbortWithStatus(http.StatusServiceUnavailable)
				return
			}
		}
		c.Next()
	}
}

func panelMFAEnabled() bool {
	setting, err := repo.NewISettingRepo().Get(repo.WithByKey("MFAStatus"))
	return err == nil && setting.Value == constant.StatusEnable
}
