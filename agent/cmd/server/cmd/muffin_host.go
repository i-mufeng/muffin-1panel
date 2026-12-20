//go:build linux && !xpack && !enterprise

package cmd

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/service"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack"
	"github.com/glebarez/sqlite"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	errMuffinHost = errors.New("failed")
	muffinName    = regexp.MustCompile(`^[\pL\pN][\pL\pN._-]{0,62}$`)
	muffinUser    = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
)

func init() {
	RootCmd.AddCommand(newMuffinHostCmd())
}

func newMuffinHostCmd() *cobra.Command {
	var req dto.HostOperate
	c := &cobra.Command{
		Use:                "muffin-host --name NAME --address IPV4 [--user root] [--port 22]",
		Short:              "Register an existing passwordless SSH connection on the CE master",
		DisableFlagParsing: true,
		RunE: func(c *cobra.Command, args []string) error {
			// main prints the returned error. Never echo raw flag values or driver errors.
			c.Root().SilenceUsage, c.Root().SilenceErrors = true, true
			flags := c.Flags()
			if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
				return c.Help()
			}
			seen := make(map[string]bool)
			for _, arg := range args {
				if !strings.HasPrefix(arg, "-") {
					continue
				}
				option, _, _ := strings.Cut(arg, "=")
				switch option {
				case "--name", "--address", "--user", "--port":
					if seen[option] {
						return errMuffinHost
					}
					seen[option] = true
				default:
					return errMuffinHost
				}
			}
			if err := flags.Parse(args); err != nil || flags.NArg() != 0 || flags.ArgsLenAtDash() >= 0 {
				return errMuffinHost
			}
			id, err := runMuffinHost(req)
			if err != nil {
				return errMuffinHost
			}
			fmt.Fprintf(c.OutOrStdout(), "id=%d name=%s success\n", id, req.Name)
			return nil
		},
	}
	c.Flags().StringVar(&req.Name, "name", "", "host label")
	c.Flags().StringVar(&req.Addr, "address", "", "IPv4 address")
	c.Flags().StringVar(&req.User, "user", "root", "SSH user")
	c.Flags().UintVar(&req.Port, "port", 22, "SSH port")
	return c
}

func validMuffinHost(req dto.HostOperate) bool {
	ip, err := netip.ParseAddr(req.Addr)
	return err == nil && ip.Is4() && (ip.IsGlobalUnicast() || ip.IsLoopback()) &&
		muffinName.MatchString(req.Name) && !strings.EqualFold(req.Name, "local") &&
		muffinUser.MatchString(req.User) && req.Port > 0 && req.Port <= 65535
}

func runMuffinHost(req dto.HostOperate) (uint, error) {
	if !validMuffinHost(req) || os.Geteuid() != 0 || os.Getenv("MUFFIN_SSH_KNOWN_HOSTS") != "/root/.ssh/known_hosts" {
		return 0, errMuffinHost
	}
	// CE LoadNodeInfo uses the installed 1pctl and panics on missing settings.
	base := common.LoadParamsWithoutPanic("BASE_DIR")
	version := common.LoadParamsWithoutPanic("ORIGINAL_VERSION")
	if !filepath.IsAbs(base) || version == "" || version == `""` || xpack.MultiNodeProvider.IsXpack() {
		return 0, errMuffinHost
	}
	node, err := xpack.MultiNodeProvider.LoadNodeInfo(true)
	if err != nil || !global.IsMaster || node.Scope != "master" || node.BaseDir != base {
		return 0, errMuffinHost
	}
	dir := filepath.Join(base, "1panel", "db")
	for _, file := range []string{"core.db", "agent.db"} {
		info, err := os.Lstat(filepath.Join(dir, file))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return 0, errMuffinHost
		}
	}
	// Do not run server initialization, create a database, chmod files or migrate schemas.
	dsn := url.URL{Scheme: "file", Path: filepath.Join(dir, "agent.db"), RawQuery: "mode=rw"}
	db, err := gorm.Open(sqlite.Open(dsn.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return 0, errMuffinHost
	}
	defer common.CloseDB(db)
	return registerMuffinHost(db, service.NewIHostService(), req)
}

type muffinHostService interface {
	TestByInfo(dto.HostConnTest) (bool, error)
	Create(dto.HostOperate) (*dto.HostInfo, error)
}

func registerMuffinHost(db *gorm.DB, hosts muffinHostService, req dto.HostOperate) (uint, error) {
	var id uint
	err := db.Transaction(func(tx *gorm.DB) error {
		var groups int64
		if err := tx.Model(&model.Group{}).Where("type = ? AND is_default = ?", "host", true).Count(&groups).Error; err != nil || groups != 1 {
			return errMuffinHost
		}
		var matches []model.Host
		if err := tx.Select("id", "addr", "name", "user", "port", "auth_mode", "remember_password").
			Where("addr = ? OR name = ?", req.Addr, req.Name).Limit(2).Find(&matches).Error; err != nil || len(matches) > 1 {
			return errMuffinHost
		}
		if len(matches) == 1 {
			h := matches[0]
			if h.ID == 0 || h.Addr != req.Addr || h.Name != req.Name || h.User != req.User ||
				h.Port != int(req.Port) || h.AuthMode != "passwordless" || h.RememberPassword {
				return errMuffinHost
			}
			id = h.ID
		}
		ok, err := hosts.TestByInfo(dto.HostConnTest{Addr: req.Addr, User: req.User, Port: req.Port, AuthMode: "passwordless"})
		if err != nil || !ok {
			return errMuffinHost
		}
		if id != 0 {
			return nil
		}
		// The standalone CLI runs no server goroutines. Keep repository reads and
		// the insert on the same transaction so concurrent writers cannot race.
		old := global.DB
		global.DB = tx
		defer func() { global.DB = old }()
		h, err := hosts.Create(dto.HostOperate{
			Name: req.Name, Addr: req.Addr, User: req.User, Port: req.Port, AuthMode: "passwordless",
		})
		if err != nil || h == nil || h.ID == 0 {
			return errMuffinHost
		}
		id = h.ID
		return nil
	})
	if err != nil {
		return 0, errMuffinHost
	}
	return id, nil
}
