//go:build darwin && cgo

package platform

/*
#cgo LDFLAGS: -framework AppKit -framework WebKit
#include "webview_scrollbars_darwin.h"
*/
import "C"

import "strconv"

func markdownWebViewClipsToBoundsForTest() bool {
	return C.cdx_markdown_webview_clips_to_bounds() != 0
}

func parseRGB(background string) C.uint {
	var rgb uint64 = 0xffffff
	if len(background) == 7 && background[0] == '#' {
		if parsed, err := strconv.ParseUint(background[1:], 16, 24); err == nil {
			rgb = parsed
		}
	}
	return C.uint(rgb)
}

// TuneMarkdownWebView removes the native scroll-indicator views that macOS
// paints over WKWebView content, while retaining wheel and trackpad scrolling.
// A transparent WebView also lets the themed host surface show before the first
// page frame, instead of WebKit's default white canvas.
func TuneMarkdownWebView(background string, loading bool) {
	var cLoading C.int
	if loading {
		cLoading = 1
	}
	C.cdx_tune_markdown_webview(parseRGB(background), cLoading)
}

// SetWindowBackground paints the native window beneath Viva's render surface.
// During a layout resize the surface can expose this area before its next
// frame, so it must carry the page background instead of AppKit's white default.
func SetWindowBackground(background string) {
	C.cdx_set_window_background(parseRGB(background))
}
