//go:build darwin && cgo

package systemmenutest

/*
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>

char *cdxTestLocalizedSystemMenuSnapshot(void);
*/
import "C"

import "unsafe"

func LocalizedSnapshot() (string, bool) {
	raw := C.cdxTestLocalizedSystemMenuSnapshot()
	if raw == nil {
		return "", false
	}
	defer C.free(unsafe.Pointer(raw))
	return C.GoString(raw), true
}
