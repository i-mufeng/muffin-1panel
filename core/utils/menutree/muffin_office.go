package menutree

import "github.com/1Panel-dev/1Panel/core/app/dto"

// AddOfficeMonitor extends the response for existing Muffin installations.
// Never rewrite the saved menu or override a user's visibility preferences.
func AddOfficeMonitor(menus []dto.ShowMenu) {
	var parent *dto.ShowMenu
	var visible bool
	for i := range menus {
		for _, item := range menus[i].Children {
			if item.Label == "MuffinOffice" || item.ID == "7902" || item.Path == "/hosts/muffin-office" {
				return
			}
			if menus[i].Label == "System-Menu" && item.Label == "MuffinCluster" {
				parent = &menus[i]
				visible = item.IsShow
			}
		}
	}
	if parent != nil {
		parent.Children = append(parent.Children, dto.ShowMenu{ID: "7902", Label: "MuffinOffice", Title: "menu.muffinOffice", Path: "/hosts/muffin-office", IsShow: visible, Sort: 75})
	}
}
