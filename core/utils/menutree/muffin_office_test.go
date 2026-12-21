package menutree

import (
	"testing"

	"github.com/1Panel-dev/1Panel/core/app/dto"
)

func TestMuffinOfficeMenu(t *testing.T) {
	m := []dto.ShowMenu{{Label: "System-Menu"}}
	AddOfficeMonitor(m)
	if len(m[0].Children) != 0 {
		t.Fatal("unexpected menu outside Muffin")
	}
	m[0].Children = []dto.ShowMenu{{Label: "MuffinCluster", IsShow: true}}
	AddOfficeMonitor(m)
	if len(m[0].Children) != 2 || !m[0].Children[1].IsShow || m[0].Children[1].Path != "/hosts/muffin-office" {
		t.Fatal("missing office menu")
	}
	m[0].Children[1].IsShow = false
	AddOfficeMonitor(m)
	if len(m[0].Children) != 2 || m[0].Children[1].IsShow {
		t.Fatal("overwrote user preference")
	}
}
