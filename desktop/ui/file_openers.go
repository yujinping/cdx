package ui

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

var fallbackFileOpeners = []api.OpenerInfo{
	{ID: "zed", Label: "Zed", Available: true, Kind: "general"},
	{ID: "code", Label: "VS Code", Available: true, Kind: "general"},
	{ID: "cursor", Label: "Cursor", Available: true, Kind: "general"},
	{ID: "finder", Label: "Finder", Available: true, Kind: "general"},
	{ID: "default", Label: "系统默认应用", Available: true, Kind: "general"},
}

func (m *Model) fileOpenerMenu(menu *vui.MenuItems, path string) {
	var list []api.OpenerInfo
	preferred := ""
	if m.S != nil && m.S.Boot != nil {
		list = m.S.Boot.Openers
		preferred = m.S.Boot.DefaultOpener
	}
	candidates := compatibleOpeners(list, path)
	prefs := api.OpenPreferences{}
	if m.S != nil && m.S.Boot != nil {
		prefs = m.S.Boot.OpenPreferences
	}
	current := currentFileOpener(path, list, prefs, preferred)
	currentInfo := candidates[0]
	for _, opener := range candidates {
		if opener.ID == current {
			currentInfo = opener
			break
		}
	}
	sub := menu.Sub("打开文件", func(items *vui.MenuItems) {
		for _, opener := range candidates {
			item := items.Item(openerMenuLabel(opener)).Icon(openerMenuIcon(opener)).Chosen(opener.ID == current)
			if item.Clicked() {
				m.chooseFileOpener(path, opener)
			}
		}
	})
	sub.Icon(openerMenuIcon(currentInfo))
}

func (m *Model) chooseFileOpener(path string, opener api.OpenerInfo) {
	if err := m.B.Open(m.Context(), app.OpenRequest{Path: path, App: opener.ID}); err != nil {
		m.toast("打开文件失败：" + err.Error())
		return
	}
	id := opener.ID
	if opener.DefaultBrowser {
		id = ""
	}
	prefs, err := m.B.SetOpenPreference(m.Context(), openerKind(path), id)
	if err != nil {
		m.toast("保存默认打开方式失败：" + err.Error())
		return
	}
	if m.S != nil && m.S.Boot != nil {
		m.S.Boot.OpenPreferences = prefs
	}
}

var fallbackHTMLOpeners = []api.OpenerInfo{
	{ID: "browser-default", Label: "默认浏览器", Available: true, Kind: "browser", DefaultBrowser: true},
	{ID: "default", Label: "系统默认应用", Available: true, Kind: "general"},
}

func openerKind(path string) string {
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) {
	case "html", "htm":
		return "html"
	default:
		return "files"
	}
}

func compatibleOpeners(list []api.OpenerInfo, path string) []api.OpenerInfo {
	source := make([]api.OpenerInfo, 0, len(list))
	for _, opener := range list {
		if opener.ID != "" && opener.Available {
			source = append(source, opener)
		}
	}
	if openerKind(path) != "html" {
		general := make([]api.OpenerInfo, 0, len(source))
		for _, opener := range source {
			if opener.Kind != "browser" {
				general = append(general, opener)
			}
		}
		if len(general) > 0 {
			return general
		}
		return []api.OpenerInfo{{ID: "default", Label: "系统默认应用", Available: true, Kind: "general"}}
	}

	browsers := make([]api.OpenerInfo, 0, len(source))
	general := make([]api.OpenerInfo, 0, len(source))
	for _, opener := range source {
		if opener.Kind == "browser" {
			browsers = append(browsers, opener)
		} else {
			general = append(general, opener)
		}
	}
	sort.SliceStable(browsers, func(i, j int) bool {
		return browsers[i].DefaultBrowser && !browsers[j].DefaultBrowser
	})
	out := append(browsers, general...)
	if len(out) > 0 {
		return out
	}
	return append([]api.OpenerInfo(nil), fallbackHTMLOpeners...)
}

func openerCatalog(list []api.OpenerInfo, path string) []api.OpenerInfo {
	if len(list) == 0 {
		list = fallbackFileOpeners
	}
	return compatibleOpeners(list, path)
}

func currentFileOpener(path string, list []api.OpenerInfo, prefs api.OpenPreferences, preferred string) string {
	candidates := openerCatalog(list, path)
	saved := prefs.Files
	if openerKind(path) == "html" {
		saved = prefs.HTML
	}
	if saved != "" {
		for _, opener := range candidates {
			if opener.ID == saved {
				return saved
			}
		}
	}
	if openerKind(path) == "html" {
		for _, opener := range candidates {
			if opener.Kind == "browser" && opener.DefaultBrowser {
				return opener.ID
			}
		}
		for _, opener := range candidates {
			if opener.Kind == "browser" {
				return opener.ID
			}
		}
	}
	if preferred != "" {
		for _, opener := range candidates {
			if opener.ID == preferred {
				return preferred
			}
		}
	}
	if len(candidates) > 0 {
		return candidates[0].ID
	}
	return "default"
}

func openerMenuLabel(opener api.OpenerInfo) string {
	if opener.DefaultBrowser {
		return opener.Label + " · 系统默认"
	}
	return opener.Label
}

func openerMenuIcon(opener api.OpenerInfo) gfx.Icon {
	if opener.Kind == "browser" || strings.HasPrefix(opener.ID, "browser-") {
		return ExternalLink
	}
	switch opener.ID {
	case "zed", "code", "cursor":
		return FileCode
	case "finder":
		return FolderOpen
	default:
		return File
	}
}
