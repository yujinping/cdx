//go:build darwin && cgo

package platform

/*
#cgo LDFLAGS: -framework AppKit
#include "system_menu_darwin.h"
*/
import "C"

func init() {
	localizeInstalledSystemMenus = localizeAppKitSystemMenu
}

func localizeAppKitSystemMenu() {
	C.cdx_localize_current_system_menu()
}
