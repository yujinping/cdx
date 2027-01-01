//go:build darwin && cgo

package platform

import "testing"

func TestMarkdownWebViewClipsItsResizeOverflow(t *testing.T) {
	if !markdownWebViewClipsToBoundsForTest() {
		t.Fatal("WKWebView must clip its layer to its bounds so a right-panel resize cannot expose overflow")
	}
}
