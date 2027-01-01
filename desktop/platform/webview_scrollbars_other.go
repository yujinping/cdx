//go:build !darwin || !cgo

package platform

// TuneMarkdownWebView is a no-op on platforms without the macOS WKWebView
// scroll-indicator issue.
func TuneMarkdownWebView(string, bool) {}

func SetWindowBackground(string) {}
