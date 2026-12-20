//go:build linux && !xpack && !enterprise

package cmd

import (
	"bytes"
	"errors"
	"testing"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type muffinHostFake struct {
	t       *testing.T
	offline bool
	fail    bool
	tests   int
	creates int
}

func (f *muffinHostFake) TestByInfo(r dto.HostConnTest) (bool, error) {
	f.tests++
	if r != (dto.HostConnTest{Addr: "192.0.2.1", Port: 22, User: "root", AuthMode: "passwordless"}) {
		f.t.Fatal("unexpected SSH parameters")
	}
	return !f.offline, nil
}

func (f *muffinHostFake) Create(r dto.HostOperate) (*dto.HostInfo, error) {
	f.creates++
	if f.tests == 0 || r != (dto.HostOperate{Name: "master", Addr: "192.0.2.1", Port: 22, User: "root", AuthMode: "passwordless"}) {
		f.t.Fatal("unexpected create parameters or missing connection check")
	}
	h := model.Host{Name: r.Name, Addr: r.Addr, Port: int(r.Port), User: r.User, AuthMode: r.AuthMode}
	if err := global.DB.Create(&h).Error; err != nil {
		f.t.Fatal(err)
	}
	if f.fail {
		return nil, errors.New("must not be printed")
	}
	return &dto.HostInfo{ID: h.ID}, nil
}

func TestMuffinHostRegistration(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Host{}, &model.Group{}); err != nil {
		t.Fatal(err)
	}
	svc := &muffinHostFake{t: t}
	r := dto.HostOperate{Name: "master", Addr: "192.0.2.1", Port: 22, User: "root"}
	old := global.DB
	if _, err := registerMuffinHost(db, svc, r); err == nil || svc.tests != 0 {
		t.Fatal("accepted uninitialized database")
	}
	if err := db.Create(&model.Group{Type: "host", IsDefault: true}).Error; err != nil {
		t.Fatal(err)
	}
	svc.offline = true
	if _, err := registerMuffinHost(db, svc, r); err == nil || svc.creates != 0 {
		t.Fatal("created an unverified host")
	}
	svc.offline, svc.fail = false, true
	if _, err := registerMuffinHost(db, svc, r); err != errMuffinHost || global.DB != old {
		t.Fatal("failure must roll back and redact errors")
	}
	svc.fail = false
	id, err := registerMuffinHost(db, svc, r)
	if err != nil || id == 0 || svc.creates != 2 || global.DB != old {
		t.Fatal("expected one successful insert after rollback")
	}
	if again, err := registerMuffinHost(db, svc, r); err != nil || again != id || svc.creates != 2 || svc.tests != 4 {
		t.Fatal("registration must be idempotent")
	}
	for _, alter := range []func(*dto.HostOperate){
		func(v *dto.HostOperate) { v.Name = "different" },
		func(v *dto.HostOperate) { v.Addr = "192.0.2.2" },
		func(v *dto.HostOperate) { v.User = "other" },
		func(v *dto.HostOperate) { v.Port = 2222 },
	} {
		conflict := r
		alter(&conflict)
		if _, err := registerMuffinHost(db, svc, conflict); err == nil || svc.tests != 4 {
			t.Fatal("conflicting host must be rejected before contacting SSH")
		}
	}
	if err := db.Model(&model.Host{}).Where("id = ?", id).Update("auth_mode", "key").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := registerMuffinHost(db, svc, r); err == nil || svc.creates != 2 {
		t.Fatal("must not overwrite an existing key-based connection")
	}
}

func TestMuffinHostValidation(t *testing.T) {
	r := dto.HostOperate{Name: "主控-200", Addr: "127.0.0.1", Port: 22, User: "root"}
	if !validMuffinHost(r) {
		t.Fatal("valid local entry rejected")
	}
	for _, value := range []string{"", "::1", "0.0.0.0", "255.255.255.255", "bad", "192.0.2.1:22", "192.0.2.1/24"} {
		v := r
		v.Addr = value
		if validMuffinHost(v) {
			t.Fatal("invalid IPv4 address accepted")
		}
	}
	for _, value := range []string{"", "local", "LOCAL", "a\nb", "../name", "x;y"} {
		v := r
		v.Name = value
		if validMuffinHost(v) {
			t.Fatal("invalid name accepted")
		}
	}
	t.Setenv("MUFFIN_SSH_KNOWN_HOSTS", "")
	for _, extra := range [][]string{nil, {"--password", "hidden"}, {"--key", "hidden"}, {"positional"}, {"--"}, {"--port", "bad"}} {
		c := newMuffinHostCmd()
		var buf bytes.Buffer
		c.SetOut(&buf)
		c.SetErr(&buf)
		c.SetArgs(append([]string{"--name", "master", "--address", "192.0.2.1"}, extra...))
		if err := c.Execute(); err != errMuffinHost || buf.Len() != 0 {
			t.Fatal("invalid arguments or missing strict trust setting must fail silently")
		}
	}
}
