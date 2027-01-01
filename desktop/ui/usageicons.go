package ui

import (
	"math"

	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/desktop/app"
)

// usageChoiceIcon is the 14px glyph the Web UI shows for a usage choice
// (public/stats.js usageIcon): a database cylinder for 累计 tok, a chip for
// 缓存命中 and a progress ring for 上下文占比.
func usageChoiceIcon(choice app.UsageChoice, ink gfx.Color) gfx.Icon {
	switch choice.Value {
	case "tokens":
		return Tokens
	case "cache":
		return Cache
	case "ctx":
		return contextRingIcon(choice.Pct, ink)
	}
	return gfx.Icon{}
}

// contextRingIcon is the Web UI's context progress ring: a 28%-opacity track
// and an arc that starts at twelve o'clock and sweeps clockwise for pct
// percent.
func contextRingIcon(pct float64, ink gfx.Color) gfx.Icon {
	p := math.Max(0, math.Min(100, pct))
	icon := gfx.Icon{
		ViewBox: 16,
		Stroke:  1.4,
		Cap:     gfx.CapRound,
		Layers: []gfx.IconLayer{{
			Fill:     tint(ink, 0.28),
			FillRule: gfx.PathFillEvenOdd,
			Commands: append(circleCommands(8, 8, 6.3), circleCommands(8, 8, 4.9)...),
		}},
	}
	if p > 0 {
		icon.Commands = ringArcCommands(8, 8, 5.6, -90, -90+360*float32(p/100))
	}
	return icon
}

// circleCommands is a full circle in view-box coordinates: four cubic
// Béziers with the standard 0.5523 handle length.
func circleCommands(cx, cy, r float32) []gfx.PathCommand {
	k := r * 0.5523
	return []gfx.PathCommand{
		gfx.MoveTo(cx+r, cy),
		gfx.CubicTo(cx+r, cy+k, cx+k, cy+r, cx, cy+r),
		gfx.CubicTo(cx-k, cy+r, cx-r, cy+k, cx-r, cy),
		gfx.CubicTo(cx-r, cy-k, cx-k, cy-r, cx, cy-r),
		gfx.CubicTo(cx+k, cy-r, cx+r, cy-k, cx+r, cy),
		gfx.ClosePath(),
	}
}

// ringArcCommands approximates the ring arc with straight segments about 5°
// apart, which at 14px is indistinguishable from the Web SVG stroke.
func ringArcCommands(cx, cy, r, fromDeg, toDeg float32) []gfx.PathCommand {
	span := toDeg - fromDeg
	steps := int(math.Ceil(math.Abs(float64(span)) / 5))
	if steps < 1 {
		steps = 1
	}
	at := func(deg float32) (float32, float32) {
		rad := float64(deg) * math.Pi / 180
		return cx + r*float32(math.Cos(rad)), cy + r*float32(math.Sin(rad))
	}
	x, y := at(fromDeg)
	cmds := []gfx.PathCommand{gfx.MoveTo(x, y)}
	for i := 1; i <= steps; i++ {
		x, y = at(fromDeg + span*float32(i)/float32(steps))
		cmds = append(cmds, gfx.LineTo(x, y))
	}
	return cmds
}
