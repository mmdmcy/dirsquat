//! Stable colors from file extensions.

use egui::Color32;

/// Hash an extension into a pleasant, distinct color.
pub fn color_for_extension(ext: &str) -> Color32 {
    if ext.is_empty() {
        return Color32::from_rgb(120, 140, 160); // directories / no ext
    }
    let mut h: u32 = 2166136261;
    for b in ext.bytes() {
        h ^= u32::from(b);
        h = h.wrapping_mul(16777619);
    }
    let hue = (h % 360) as f32;
    let sat = 0.55 + (((h >> 9) % 30) as f32) / 100.0;
    let light = 0.42 + (((h >> 17) % 20) as f32) / 100.0;
    hsl_to_color32(hue, sat, light)
}

fn hsl_to_color32(h: f32, s: f32, l: f32) -> Color32 {
    let c = (1.0 - (2.0 * l - 1.0).abs()) * s;
    let x = c * (1.0 - ((h / 60.0) % 2.0 - 1.0).abs());
    let m = l - c / 2.0;
    let (r, g, b) = match h as u32 {
        0..=59 => (c, x, 0.0),
        60..=119 => (x, c, 0.0),
        120..=179 => (0.0, c, x),
        180..=239 => (0.0, x, c),
        240..=299 => (x, 0.0, c),
        _ => (c, 0.0, x),
    };
    Color32::from_rgb(
        ((r + m) * 255.0) as u8,
        ((g + m) * 255.0) as u8,
        ((b + m) * 255.0) as u8,
    )
}

/// Slightly darker border shade.
pub fn darken(c: Color32, factor: f32) -> Color32 {
    Color32::from_rgb(
        (c.r() as f32 * factor) as u8,
        (c.g() as f32 * factor) as u8,
        (c.b() as f32 * factor) as u8,
    )
}
