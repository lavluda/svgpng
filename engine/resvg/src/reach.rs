// A part of svgpng, not of resvg.
// SPDX-License-Identifier: MIT

use tiny_skia::IntRect;
use usvg::filtra_types::Primitive;

/// Returns the pixels of the filter region `region` that the pixels in `needed` depend on.
pub fn part(
    region: IntRect,
    needed: IntRect,
    group: &usvg::Group,
    transform: tiny_skia::Transform,
) -> Option<IntRect> {
    let (sx, sy) = transform.get_scale();
    let (mut x, mut y, mut grid) = (0.0, 0.0, 1.0_f32);
    let mut blur = |dx: f32, dy: f32| {
        let step = grid_of(dx).max(grid_of(dy));
        grid = grid.max(step);
        (3.0 * dx + 4.0 * step, 3.0 * dy + 4.0 * step)
    };
    // Each primitive can read the result of the one before, so the distances add up.
    for node in group.filters().iter().flat_map(|f| f.nodes()) {
        let (dx, dy) = match &node.primitive {
            Primitive::GaussianBlur(b) => blur(b.std_dev_x * sx, b.std_dev_y * sy),
            Primitive::DropShadow(s) => {
                let (dx, dy) = blur(s.std_dev_x * sx, s.std_dev_y * sy);
                (dx + s.dx.abs() * sx, dy + s.dy.abs() * sy)
            }
            Primitive::Offset(o) => (o.dx.abs() * sx, o.dy.abs() * sy),
            Primitive::Morphology(m) => (m.radius_x * sx, m.radius_y * sy),
            Primitive::DisplacementMap(d) => (d.scale.abs() * sx, d.scale.abs() * sy),
            // its cells are pixels
            Primitive::ConvolveMatrix(m) => (m.order_x as f32, m.order_y as f32),
            // a tile can come from the other end of the picture
            Primitive::Tile(_) => (f32::INFINITY, f32::INFINITY),
            _ => (0.0, 0.0),
        };
        // Lighting reads the next pixel, and each step can round.
        x += dx.max(0.0) + 2.0;
        y += dy.max(0.0) + 2.0;
    }
    // A cast from f32 saturates.
    let (x, y, grid) = (x.ceil() as i32, y.ceil() as i32, grid as i32);
    let start = |from: i32, part: i32| {
        let skip = part.saturating_sub(from).max(0);
        from + skip / grid * grid
    };
    IntRect::from_ltrb(
        start(region.left(), needed.left().saturating_sub(x)),
        start(region.top(), needed.top().saturating_sub(y)),
        region.right().min(needed.right().saturating_add(x)),
        region.bottom().min(needed.bottom().saturating_add(y)),
    )
}

/// The size of the coarsest pixels of a blur. filtra halves the picture until a variance of 4 is left, so a layer must
/// start on this grid.
fn grid_of(std_dev: f32) -> f32 {
    let mut variance = std_dev * std_dev;
    let mut grid = 1.0;
    while variance > 4.0 && grid < 65536.0 {
        variance = (variance - 1.5) / 4.0;
        grid *= 2.0;
    }
    grid
}
