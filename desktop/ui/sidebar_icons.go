package ui

import (
	"math"

	"github.com/vivaui/viva/gfx"
)

// The workspace header and its view menu use the Web UI's own small-stroke
// geometry instead of the Lucide icons used elsewhere in the application.
var (
	sidebarSearchIcon = gfx.Icon{
		ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
		Commands: append(sidebarCircleCommands(11, 11, 6.5),
			gfx.MoveTo(16, 16), gfx.LineTo(20.5, 20.5)),
	}
	sidebarViewIcon = gfx.Icon{
		ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
		Commands: sidebarJoinCommands(
			[]gfx.PathCommand{gfx.MoveTo(4, 7), gfx.LineTo(13, 7), gfx.MoveTo(17, 7), gfx.LineTo(20, 7),
				gfx.MoveTo(4, 12), gfx.LineTo(8, 12), gfx.MoveTo(12, 12), gfx.LineTo(20, 12),
				gfx.MoveTo(4, 17), gfx.LineTo(15, 17), gfx.MoveTo(19, 17), gfx.LineTo(20, 17)},
			sidebarCircleCommands(15, 7, 2), sidebarCircleCommands(10, 12, 2), sidebarCircleCommands(17.5, 17, 2),
		),
	}
	sidebarAddFolderIcon = gfx.Icon{
		ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
		Commands: []gfx.PathCommand{
			gfx.MoveTo(4, 7), gfx.CubicTo(4, 6.4, 4.5, 6, 5, 6), gfx.LineTo(9.2, 6),
			gfx.LineTo(10.7, 7.8), gfx.LineTo(19, 7.8), gfx.CubicTo(19.6, 7.8, 20, 8.2, 20, 8.8),
			gfx.LineTo(20, 17.8), gfx.CubicTo(20, 18.4, 19.6, 18.8, 19, 18.8),
			gfx.LineTo(5, 18.8), gfx.CubicTo(4.5, 18.8, 4, 18.4, 4, 17.8), gfx.ClosePath(),
			gfx.MoveTo(12, 10.6), gfx.LineTo(12, 14.8), gfx.MoveTo(9.9, 12.7), gfx.LineTo(14.1, 12.7),
		},
	}

	sidebarMenuWorkspaceIcon = sidebarMenuIcon(
		gfx.MoveTo(2.6, 5.1), gfx.CubicTo(2.6, 4.4, 3.1, 3.9, 3.8, 3.9), gfx.LineTo(6.4, 3.9),
		gfx.LineTo(7.6, 5.3), gfx.LineTo(12.2, 5.3), gfx.CubicTo(12.9, 5.3, 13.4, 5.8, 13.4, 6.5),
		gfx.LineTo(13.4, 11.4), gfx.CubicTo(13.4, 12.1, 12.9, 12.6, 12.2, 12.6),
		gfx.LineTo(3.8, 12.6), gfx.CubicTo(3.1, 12.6, 2.6, 12.1, 2.6, 11.4), gfx.ClosePath(),
	)
	sidebarMenuTreeIcon = sidebarMenuIcon(
		gfx.MoveTo(4.6, 3.2), gfx.LineTo(4.6, 12.8),
		gfx.MoveTo(4.6, 5.4), gfx.LineTo(8, 5.4), gfx.MoveTo(4.6, 10.4), gfx.LineTo(8, 10.4),
		gfx.MoveTo(8, 4.4), gfx.LineTo(11.8, 4.4), gfx.MoveTo(8, 9.4), gfx.LineTo(11.8, 9.4),
	)
	sidebarMenuAttentionIcon = gfx.Icon{
		ViewBox: 16, Stroke: 1.3, Cap: gfx.CapRound, Join: gfx.JoinRound,
		Commands: sidebarCircleCommands(8, 8, 5.6),
	}
	// sidebarMenuAttentionDotIcon is 关注's centre dot: the Web SVG fills it
	// with currentColor, and a zero-stroke Viva icon is filled with the tint.
	sidebarMenuAttentionDotIcon = gfx.Icon{
		ViewBox:  16,
		Commands: sidebarCircleCommands(8, 8, 2.2),
	}
	sidebarMenuClockIcon = gfx.Icon{
		ViewBox: 16, Stroke: 1.3, Cap: gfx.CapRound, Join: gfx.JoinRound,
		Commands: sidebarJoinCommands(sidebarCircleCommands(8, 8, 5.6), []gfx.PathCommand{
			gfx.MoveTo(8, 4.8), gfx.LineTo(8, 8), gfx.LineTo(10.2, 9.6),
		}),
	}
	sidebarMenuSortIcon = sidebarMenuIcon(
		gfx.MoveTo(5, 3.4), gfx.LineTo(5, 12.6),
		gfx.MoveTo(2.7, 10.3), gfx.LineTo(5, 12.6), gfx.LineTo(7.3, 10.3),
		gfx.MoveTo(11, 12.6), gfx.LineTo(11, 3.4),
		gfx.MoveTo(8.7, 5.7), gfx.LineTo(11, 3.4), gfx.LineTo(13.3, 5.7),
	)
	sidebarMenuArchiveIcon = sidebarMenuIcon(
		gfx.MoveTo(3.4, 6.2), gfx.LineTo(12.6, 6.2),
		gfx.MoveTo(4.4, 6.2), gfx.LineTo(4.4, 12.6), gfx.LineTo(11.6, 12.6), gfx.LineTo(11.6, 6.2),
		gfx.MoveTo(6.2, 4), gfx.LineTo(9.8, 4), gfx.LineTo(10.9, 6.2), gfx.LineTo(5.1, 6.2), gfx.ClosePath(),
	)
	sidebarMenuRefreshIcon = gfx.Icon{
		ViewBox: 16, Stroke: 1.3, Cap: gfx.CapRound, Join: gfx.JoinRound,
		Commands: sidebarJoinCommands(sidebarArcCommands(8, 8, 4.6, 0, 310.6), []gfx.PathCommand{
			gfx.MoveTo(12.8, 2.6), gfx.LineTo(12.8, 5.2), gfx.LineTo(10.2, 5.2),
		}),
	}
)

func sidebarMenuIcon(commands ...gfx.PathCommand) gfx.Icon {
	return gfx.Icon{ViewBox: 16, Stroke: 1.3, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: commands}
}

func sidebarJoinCommands(parts ...[]gfx.PathCommand) []gfx.PathCommand {
	var out []gfx.PathCommand
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func sidebarCircleCommands(cx, cy, radius float32) []gfx.PathCommand {
	return sidebarArcCommands(cx, cy, radius, 0, 360)
}

func sidebarArcCommands(cx, cy, radius, startDegrees, endDegrees float32) []gfx.PathCommand {
	start := startDegrees * math.Pi / 180
	point := func(angle float32) (float32, float32) {
		return cx + radius*float32(math.Cos(float64(angle))), cy + radius*float32(math.Sin(float64(angle)))
	}
	x, y := point(start)
	out := []gfx.PathCommand{gfx.MoveTo(x, y)}
	steps := int(math.Ceil(math.Abs(float64(endDegrees-startDegrees)) / 90))
	if steps < 1 {
		steps = 1
	}
	step := (endDegrees - startDegrees) / float32(steps)
	for index := 0; index < steps; index++ {
		from := start + step*float32(index)
		to := from + step
		handle := 4.0 / 3.0 * float32(math.Tan(float64(step)/4))
		x0, y0 := point(from)
		x1, y1 := point(to)
		c1x := x0 - radius*handle*float32(math.Sin(float64(from)))
		c1y := y0 + radius*handle*float32(math.Cos(float64(from)))
		c2x := x1 + radius*handle*float32(math.Sin(float64(to)))
		c2y := y1 - radius*handle*float32(math.Cos(float64(to)))
		out = append(out, gfx.CubicTo(c1x, c1y, c2x, c2y, x1, y1))
	}
	return out
}
