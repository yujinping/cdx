// Package cdxweb embeds the browser assets served by the cdx binary.
package cdxweb

import "embed"

// Public contains index.html, app.js, style.css and the other front-end files.
//
//go:embed all:public
var Public embed.FS
