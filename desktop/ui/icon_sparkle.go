package ui

import "github.com/vivaui/viva/gfx"

// Sparkle is the Web UI's four-point star mark: the empty-conversation glyph
// (public/app.js EMPTY_HTML). It is filled, with no stroke, like the SVG it
// mirrors.
var Sparkle = gfx.Icon{
	ViewBox: 24.0,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(12.0, 2.0),
		gfx.QuadTo(13.0, 11.0, 22.0, 12.0),
		gfx.QuadTo(13.0, 13.0, 12.0, 22.0),
		gfx.QuadTo(11.0, 13.0, 2.0, 12.0),
		gfx.QuadTo(11.0, 11.0, 12.0, 2.0),
		gfx.ClosePath(),
	},
}
