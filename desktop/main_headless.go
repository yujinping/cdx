//go:build vivahead

package main

// Importing the headless line protocol lets E2E builds drive the real app:
//   go build -tags vivahead -o cdx-desktop-headless . && printf 'tree\nquit\n' | VIVA_HEADLESS=1 ./cdx-desktop-headless
import _ "github.com/vivaui/viva/headless/auto"
