//! CDX desktop design tokens (dsh 0.3.0-rc.4 visual language) mapped onto Rune's `Kit`.
//!
//! Design tokens are kept for the full spec surface even while a few are not yet consumed.
#![allow(dead_code)]

//! Single source of truth (Ruling 3): no raw colour, radius, font size or shadow literals in
//! views — they read [`Tokens`] and the [`Kit`] built here.

use std::sync::OnceLock;

use rune::{Color, Curve, Easing, Shadow, Spring, TextStyle};
use rune_kit::{Kit, Motion, Palette, Radius, StateColors, Type};

/// Radius scale from the dsh spec: 4 / 8 / 12 / 16 / 20, plus panel (28) and pill (999).
pub struct Radii;
impl Radii {
    pub const XS: f32 = 4.0;
    pub const SM: f32 = 8.0;
    pub const MD: f32 = 12.0;
    pub const LG: f32 = 16.0;
    pub const XL: f32 = 20.0;
    pub const PANEL: f32 = 28.0;
    pub const PILL: f32 = 999.0;
}

/// Font sizes allowed by the spec.
pub const FONT_SIZES: [f32; 6] = [11.0, 12.0, 13.0, 14.0, 16.0, 18.0];
/// Line heights allowed by the spec.
pub const LINE_HEIGHTS: [f32; 6] = [16.0, 18.0, 20.0, 22.0, 24.0, 28.0];

/// Motion durations in seconds (100 / 200 / 300 ms) with `cubic-bezier(0.4, 0, 0.2, 1)`.
pub struct Durations;
impl Durations {
    pub const FAST: f32 = 0.1;
    pub const BASE: f32 = 0.2;
    pub const SLOW: f32 = 0.3;
}

pub fn ease_standard() -> Easing {
    Easing::cubic(0.4, 0.0, 0.2, 1.0)
}

pub fn tween(secs: f32) -> Curve {
    Curve::tween(secs, ease_standard())
}

/// dsh colour tokens for one appearance.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Tokens {
    pub dark: bool,

    pub bg_base: Color,
    pub bg_sidebar: Color,
    pub layer_1: Color,
    pub layer_2: Color,
    pub layer_3: Color,
    pub bg_module: Color,
    pub bg_popover: Color,

    pub border_1: Color,
    pub border_2: Color,
    pub border_3: Color,
    pub border_4: Color,

    pub text_1: Color,
    pub text_2: Color,
    pub text_3: Color,
    pub text_4: Color,

    pub hover: Color,
    pub active: Color,
    pub accent: Color,
    pub success: Color,
    pub warn: Color,
    pub error: Color,
    pub done: Color,
    pub idle: Color,

    pub code_bg: Color,
    pub code_banner: Color,
    pub code_inline: Color,

    pub diff_add_bg: Color,
    pub diff_add_gutter: Color,
    pub diff_add_mark: Color,
    pub diff_del_bg: Color,
    pub diff_del_gutter: Color,
    pub diff_del_mark: Color,

    pub scroll_1: Color,
    pub scroll_2: Color,
    pub selection: Color,
    pub toast_bg: Color,
    pub toast_fg: Color,
    pub mask: Color,

    pub primary_fill: Color,
    pub primary_fg: Color,
}

fn h(hex: u32) -> Color {
    Color::srgb(hex)
}

fn white(a: f32) -> Color {
    Color::WHITE.alpha(a)
}

fn black(a: f32) -> Color {
    Color::BLACK.alpha(a)
}

/// The deep and light token sets from the dsh 0.3.0-rc.4 table, built once per appearance.
pub fn tokens(dark: bool) -> &'static Tokens {
    static DARK: OnceLock<Tokens> = OnceLock::new();
    static LIGHT: OnceLock<Tokens> = OnceLock::new();
    if dark { DARK.get_or_init(|| build_tokens(true)) } else { LIGHT.get_or_init(|| build_tokens(false)) }
}

fn build_tokens(dark: bool) -> Tokens {
    if dark {
        Tokens {
            dark,
            bg_base: h(0x151517),
            bg_sidebar: h(0x1b1b1c),
            layer_1: h(0x232324),
            layer_2: h(0x2c2c2e),
            layer_3: h(0x353638),
            bg_module: h(0x353638),
            bg_popover: h(0x303136).alpha(0.64),
            border_1: white(0.06),
            border_2: white(0.12),
            border_3: white(0.16),
            border_4: white(0.20),
            text_1: h(0xf9fafb),
            text_2: h(0xcfd3d6),
            text_3: h(0xadb2b8),
            text_4: h(0x81858c),
            hover: white(0.08),
            active: white(0.14),
            accent: h(0x7aaaff),
            success: h(0x22c55e),
            warn: h(0xf59e0b),
            error: h(0xf25a5a),
            done: h(0xa78bfa),
            idle: h(0x545557),
            code_bg: h(0x1b1b1c),
            code_banner: h(0x2c2c2e),
            code_inline: h(0x292929),
            diff_add_bg: h(0x1f3124),
            diff_add_gutter: h(0x132016),
            diff_add_mark: h(0x41c977),
            diff_del_bg: h(0x3c1f1b),
            diff_del_gutter: h(0x28130e),
            diff_del_mark: h(0xfa423e),
            scroll_1: h(0x3c3c3d),
            scroll_2: h(0x545557),
            selection: Color::srgb_u8(59, 130, 246).alpha(0.40),
            toast_bg: h(0x43454a),
            toast_fg: Color::WHITE,
            mask: black(0.50),
            primary_fill: h(0xf9fafb),
            primary_fg: h(0x151517),
        }
    } else {
        Tokens {
            dark,
            bg_base: h(0xffffff),
            bg_sidebar: h(0xf9fafb),
            layer_1: h(0xffffff),
            layer_2: h(0xffffff),
            layer_3: h(0xffffff),
            bg_module: h(0xf5f6f7),
            bg_popover: h(0xfcfdfe).alpha(0.70),
            border_1: black(0.04),
            border_2: black(0.10),
            border_3: black(0.12),
            border_4: black(0.16),
            text_1: h(0x0f1115),
            text_2: h(0x61666b),
            text_3: h(0x81858c),
            text_4: h(0xadb2b8),
            hover: Color::srgb_u8(38, 49, 72).alpha(0.06),
            active: Color::srgb_u8(38, 49, 72).alpha(0.10),
            accent: h(0x4176e6),
            success: h(0x22c55e),
            warn: h(0xf59e0b),
            error: h(0xec1313),
            done: h(0x7c3aed),
            idle: h(0xd4d4d4),
            code_bg: h(0xf9fafb),
            code_banner: h(0xf9fafb),
            code_inline: h(0xfafafa),
            diff_add_bg: h(0xe6f4e7),
            diff_add_gutter: h(0xedf7ed),
            diff_add_mark: h(0x01a241),
            diff_del_bg: h(0xfce6e2),
            diff_del_gutter: h(0xfdece9),
            diff_del_mark: h(0xba2723),
            scroll_1: h(0xe5e5e5),
            scroll_2: h(0xd4d4d4),
            selection: Color::srgb_u8(59, 130, 246).alpha(0.40),
            toast_bg: h(0x353638),
            toast_fg: Color::WHITE,
            mask: black(0.24),
            primary_fill: h(0x0f1115),
            primary_fg: h(0xffffff),
        }
    }
}

fn state(bg: Color, fg: Color, border: Color) -> StateColors {
    StateColors { bg, fg, border, icon: fg }
}

/// The Rune `Kit` used by rune-kit components, filled from [`Tokens`], built once per appearance.
pub fn kit(dark: bool) -> &'static Kit {
    static DARK: OnceLock<Kit> = OnceLock::new();
    static LIGHT: OnceLock<Kit> = OnceLock::new();
    if dark { DARK.get_or_init(|| build_kit(true)) } else { LIGHT.get_or_init(|| build_kit(false)) }
}

fn build_kit(dark: bool) -> Kit {
    let t = tokens(dark);
    let base = Kit::neutral(dark);
    let c = Palette {
        page: t.bg_base,
        bg_base: t.bg_base,
        bg_deep: t.bg_sidebar,
        layer_01: t.layer_1,
        layer_02: t.layer_2,
        layer_03: t.layer_3,
        layer_04: t.layer_3,
        bg_inverse: t.text_1,
        bg_contrast: t.primary_fill,
        bg_button_neutral: t.layer_1,
        bg_icon_button_contrast: t.primary_fill,
        bg_accent: t.accent,
        submit_highlight: white(0.2),
        submit_hover: white(0.12),
        submit_fg: t.primary_fg,
        submit_icon: t.primary_fg,
        text_base: t.text_1,
        text_muted: t.text_2,
        text_faint: t.text_3,
        text_inverse: t.bg_base,
        text_contrast: t.primary_fg,
        text_accent: t.accent,
        icon_base: t.text_1,
        icon_muted: t.text_2,
        icon_faint: t.text_3,
        icon_inverse: t.bg_base,
        icon_contrast: t.primary_fg,
        icon_accent: t.accent,
        border_muted: t.border_1,
        border_base: t.border_2,
        border_strong: t.border_4,
        border_focus: t.accent,
        hover: t.hover,
        pressed: t.active,
        contrast_hover: white(0.10),
        contrast_pressed: white(0.20),
        scrim: t.mask,
        depth_top: Color::WHITE,
        depth_bottom: Color::WHITE.alpha(0.0),
        white: Color::WHITE,
        black: Color::BLACK,
        knob: t.bg_base,
        knob_on: t.bg_base,
        success: state(t.success.alpha(0.14), t.success, t.success.alpha(0.35)),
        warning: state(t.warn.alpha(0.14), t.warn, t.warn.alpha(0.35)),
        danger: state(t.error.alpha(0.14), t.error, t.error.alpha(0.35)),
        info: state(t.accent.alpha(0.14), t.accent, t.accent.alpha(0.35)),
        surface_base: t.layer_1,
        surface_weak: t.layer_1,
        surface_hover: t.hover,
        surface_raised: t.layer_2,
        surface_raised_base: t.layer_2,
        surface_raised_hover: t.hover,
        surface_float: t.layer_3,
        surface_disabled: t.layer_1,
        border_weak: t.border_1,
        border_hover: t.border_2,
        border_active: t.accent,
        border_disabled: t.border_1,
        text_strong: t.text_1,
        text_weak: t.text_2,
        text_invert_strong: t.bg_base,
        icon_weaker: t.text_3,
        std_border: t.border_2,
        std_icon: t.text_2,
        std_icon_invert: t.bg_base,
        std_icon_strong: t.text_1,
        std_text: t.text_1,
        ..base.c
    };
    let ty = Type {
        ui: TextStyle::new(13.0, 400.0).lh(20.0),
        ui_medium: TextStyle::new(13.0, 500.0).lh(20.0),
        ui_compact: TextStyle::new(13.0, 400.0).lh(18.0),
        small: TextStyle::new(11.0, 400.0).lh(16.0),
        small_medium: TextStyle::new(11.0, 500.0).lh(16.0),
        body: TextStyle::new(14.0, 400.0).lh(22.0),
        body_medium: TextStyle::new(14.0, 500.0).lh(22.0),
        text_small: TextStyle::new(12.0, 400.0).lh(18.0),
        text_small_medium: TextStyle::new(12.0, 500.0).lh(18.0),
        text_xsmall: TextStyle::new(12.0, 400.0).lh(18.0),
        text_xsmall_medium: TextStyle::new(12.0, 500.0).lh(18.0),
        mono: TextStyle::new(12.0, 400.0).mono().lh(18.0),
    };
    let control = Spring::new(Durations::BASE, 0.0);
    let mut elevation = base.elevation.clone();
    elevation.raised = vec![drop_shadow(0.0, 16.0, black(0.02)), drop_shadow(3.0, 8.0, black(0.03)), ring(t.border_2)];
    elevation.floating = vec![drop_shadow(0.0, 20.0, black(0.05)), drop_shadow(3.0, 8.0, black(0.04)), ring(t.border_2)];
    elevation.overlay = vec![drop_shadow(12.0, 32.0, black(0.08)), drop_shadow(0.0, 4.0, black(0.02)), ring(black(0.2))];
    Kit {
        dark,
        c,
        ty,
        radius: Radius { xs: Radii::XS, sm: Radii::SM, md: Radii::MD, lg: Radii::LG, xl: Radii::XL },
        motion: Motion { control, overlay: control, disclosure: control, hover: None, press: None },
        elevation,
        ..base
    }
}

fn drop_shadow(y: f32, blur: f32, color: Color) -> Shadow {
    Shadow { y, blur, color, ..Shadow::default() }
}

fn ring(color: Color) -> Shadow {
    Shadow { spread: 0.5, color, ..Shadow::default() }
}

/// Dialog title: 16 / 24.
pub fn title_style() -> TextStyle {
    TextStyle::new(16.0, 500.0).lh(24.0)
}

/// Brand wordmark: 18 / 24.
pub fn brand_style() -> TextStyle {
    TextStyle::new(18.0, 500.0).lh(24.0)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tokens_and_kit_are_cached() {
        for dark in [true, false] {
            assert!(std::ptr::eq(tokens(dark), tokens(dark)), "tokens({dark}) is cached");
            assert!(std::ptr::eq(kit(dark), kit(dark)), "kit({dark}) is cached");
        }
    }

    #[test]
    fn dark_and_light_tokens_match_the_dsh_table() {
        let d = tokens(true);
        assert_eq!(d.bg_base, Color::srgb(0x151517));
        assert_eq!(d.bg_sidebar, Color::srgb(0x1b1b1c));
        assert_eq!(d.text_1, Color::srgb(0xf9fafb));
        assert_eq!(d.accent, Color::srgb(0x7aaaff));
        assert_eq!(d.error, Color::srgb(0xf25a5a));

        let l = tokens(false);
        assert_eq!(l.bg_base, Color::srgb(0xffffff));
        assert_eq!(l.bg_sidebar, Color::srgb(0xf9fafb));
        assert_eq!(l.text_1, Color::srgb(0x0f1115));
        assert_eq!(l.accent, Color::srgb(0x4176e6));
        assert_eq!(l.error, Color::srgb(0xec1313));
    }

    #[test]
    fn kit_carries_the_same_colours() {
        for dark in [true, false] {
            let t = tokens(dark);
            let k = kit(dark);
            assert_eq!(k.c.bg_base, t.bg_base);
            assert_eq!(k.c.text_base, t.text_1);
            assert_eq!(k.c.border_focus, t.accent);
            assert_eq!(k.c.hover, t.hover);
            assert_eq!(k.c.pressed, t.active);
        }
    }

    #[test]
    fn radius_and_type_scales_follow_the_spec() {
        let k = kit(true);
        assert_eq!((k.radius.xs, k.radius.sm, k.radius.md, k.radius.lg, k.radius.xl), (4.0, 8.0, 12.0, 16.0, 20.0));
        assert_eq!(Radii::PANEL, 28.0);
        assert_eq!(Radii::PILL, 999.0);
        for style in [k.ty.ui, k.ty.ui_medium, k.ty.small, k.ty.body, k.ty.text_small, k.ty.mono, title_style(), brand_style()] {
            assert!(FONT_SIZES.contains(&style.size), "font size {} not in scale", style.size);
            assert!(LINE_HEIGHTS.contains(&style.line_height), "line height {} not in scale", style.line_height);
            assert!(style.weight == 400.0 || style.weight == 500.0, "weight {} not in scale", style.weight);
        }
    }

    #[test]
    fn motion_is_css_standard_curve() {
        let e = ease_standard();
        // cubic-bezier(0.4, 0, 0.2, 1): starts slow, passes 0.5 around x≈0.4, ends at 1.
        assert!(e.eval(0.0).abs() < 1e-3);
        assert!((e.eval(1.0) - 1.0).abs() < 1e-3);
        assert!(e.eval(0.5) > 0.5, "ease is front-loaded: {}", e.eval(0.5));
    }
}
