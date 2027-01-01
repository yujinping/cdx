package ui

import (
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
)

// permissionMenuCheck is Viva's own menu check glyph, kept locally so the
// permission menu changes only the marker colour and not its shape or offset.
var permissionMenuCheck = gfx.Icon{
	ViewBox: 24,
	Stroke:  2,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(20, 6.5), gfx.LineTo(9, 17.5), gfx.LineTo(4, 12.5),
	},
}

// permissionMenuSurface keeps Viva's menu behavior while replacing only its
// row painting. The full-access row remains destructive for its label and
// icon, but its current marker must use the ordinary menu foreground instead
// of inheriting the destructive colour that Viva paints into the check.
func permissionMenuSurface(menu *vui.MenuItems) {
	menu.Unpainted().
		DrawPanel(paintPermissionMenuPanel).
		DrawItem(paintPermissionMenuItem)
}

func paintPermissionMenuPanel(canvas *gfx.Canvas, bounds gfx.Rect, theme gfx.Theme) {
	look := components.PopupRecipe(theme)
	if look.Shadow != gfx.ShadowNone {
		canvas.Elevate(bounds, look.Radius, look.Shadow)
	}
	canvas.RoundedBorder(bounds, look.Radius, 1, look.Border, look.Fill)
}

func paintPermissionMenuItem(parts vui.MenuItemParts) {
	canvas, theme, bounds := parts.Canvas, parts.Theme, parts.Rect
	if parts.Separator || parts.GroupLabel {
		return
	}

	if parts.Active {
		fill := theme.Accent
		if parts.Destructive {
			fill = theme.Danger
			fill.Alpha = 0.10
		}
		canvas.Rounded(bounds, theme.Metrics.RadiusItem(), fill)
	}

	titleHeight := theme.Metrics.FontSizeM + 7
	detailHeight := theme.Metrics.FontSizeS + 7
	labelY, labelHeight := bounds.Y, bounds.Height
	descriptionY, descriptionHeight := bounds.Y+bounds.Height, float32(0)
	if parts.Description != "" {
		const descriptionGap = float32(2)
		contentHeight := titleHeight + descriptionGap + detailHeight
		padding := max((bounds.Height-contentHeight)/2, 0)
		labelY, labelHeight = bounds.Y+padding, titleHeight
		descriptionY = labelY + titleHeight + descriptionGap
		descriptionHeight = min(detailHeight, max(bounds.Height-(descriptionY-bounds.Y), 0))
	}

	const (
		iconSize     = float32(16)
		iconGap      = float32(8)
		rowPadX      = float32(8)
		checkReserve = float32(32)
	)
	foreground := parts.Foreground
	preset := permissionPresetValue(parts.Label)
	icon := permissionPresetIcon(preset)
	presetColor := permissionPresetColor(theme, preset)
	iconY := labelY + (labelHeight-iconSize)/2
	canvas.DrawIcon(icon, gfx.Rect{X: bounds.X + rowPadX, Y: iconY, Width: iconSize, Height: iconSize}, presetColor)

	right := checkReserve
	labelX := bounds.X + rowPadX + iconSize + iconGap
	labelWidth := max(0, bounds.Width-(rowPadX+iconSize+iconGap)-right)
	// 标题与图标同色：三档靠绿/暗黄/红区分。
	canvas.Label(parts.Label, gfx.Rect{X: labelX, Y: labelY, Width: labelWidth, Height: labelHeight}, gfx.TextStyle{
		Size: theme.Metrics.FontSizeM, Weight: gfx.WeightRegular, Color: presetColor,
	})

	if parts.Checked {
		checkColor := theme.PopoverForeground
		checkX := bounds.X + bounds.Width - rowPadX - iconSize
		canvas.DrawIcon(permissionMenuCheck, gfx.Rect{X: checkX, Y: iconY, Width: iconSize, Height: iconSize}, checkColor)
	}

	if parts.Description != "" {
		descriptionColor := theme.MutedForeground
		if parts.Active {
			descriptionColor = foreground
		}
		canvas.LabelEllipsis(parts.Description, gfx.Rect{
			X: labelX, Y: descriptionY, Width: labelWidth, Height: descriptionHeight,
		}, gfx.TextStyle{
			Size: theme.Metrics.FontSizeS, Weight: gfx.WeightRegular, Color: descriptionColor,
		})
	}
}

func permissionPresetValue(label string) string {
	for i := range app.PermissionPresets {
		preset := app.PermissionPresets[i]
		if preset.Label == label {
			return preset.Value
		}
	}
	return ""
}

// fullAccessConfirmRecipe paints the confirmation's main button as a filled
// danger surface: the very red the 不限 preset uses (theme.Danger) with the
// on-danger ink. Primary's hover / pressed / disabled dimming is kept and only
// the hue swaps, so the warning colour carries from the picker into the dialog.
func fullAccessConfirmRecipe(theme gfx.Theme, _ vui.ButtonVariant, state gfx.State) vui.ButtonLook {
	look := components.ButtonRecipe(theme, vui.ButtonPrimary, state)
	look.Background = theme.Danger.WithAlpha(look.Background.Alpha)
	look.Foreground = theme.DangerForeground
	return look
}
