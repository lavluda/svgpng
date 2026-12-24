// Copyright 2017 the Resvg Authors
// SPDX-License-Identifier: Apache-2.0 OR MIT

/*!
[resvg](https://github.com/linebender/resvg) is an SVG rendering library.
*/

#![forbid(unsafe_code)]
#![warn(missing_docs)]
#![allow(clippy::field_reassign_with_default)]
#![allow(clippy::identity_op)]
#![allow(clippy::too_many_arguments)]
#![allow(clippy::uninlined_format_args)]
#![allow(clippy::upper_case_acronyms)]
#![allow(clippy::wrong_self_convention)]

pub use tiny_skia;
pub use usvg;

mod clip;
mod filter;
mod geom;
mod image;
mod mask;
mod path;
mod reach;
mod render;

/// Renders a tree onto the pixmap.
///
/// `transform` will be used as a root transform.
/// Can be used to position SVG inside the `pixmap`.
///
/// The produced content is in the sRGB color space.
pub fn render(
    tree: &usvg::Tree,
    transform: tiny_skia::Transform,
    pixmap: &mut tiny_skia::PixmapMut,
) {
    let canvas = tiny_skia::IntRect::from_xywh(0, 0, pixmap.width(), pixmap.height()).unwrap();
    render_part(tree, transform, canvas, pixmap);
}

/// Renders the part of a picture that the pixmap covers. `canvas` is the whole picture in the pixels of the pixmap, and
/// `transform` maps the tree to them.
pub fn render_part(
    tree: &usvg::Tree,
    transform: tiny_skia::Transform,
    canvas: tiny_skia::IntRect,
    pixmap: &mut tiny_skia::PixmapMut,
) {
    let ctx = render::Context {
        max_bbox: max_filter_bbox(canvas),
        needed_bbox: tiny_skia::IntRect::from_xywh(0, 0, pixmap.width(), pixmap.height()).unwrap(),
        whole: canvas,
    };
    render::render_nodes(tree.root(), &ctx, transform, pixmap);
}

pub(crate) trait OptionLog {
    fn log_none<F: FnOnce()>(self, f: F) -> Self;
}

impl<T> OptionLog for Option<T> {
    #[inline]
    fn log_none<F: FnOnce()>(self, f: F) -> Self {
        self.or_else(|| {
            f();
            None
        })
    }
}

/// The canvas with twice its size on each side.
fn max_filter_bbox(canvas: tiny_skia::IntRect) -> tiny_skia::IntRect {
    let (w, h) = (canvas.width() as i32, canvas.height() as i32);
    tiny_skia::IntRect::from_ltrb(
        canvas.left().saturating_sub(w.saturating_mul(2)).max(i32::MIN / 2),
        canvas.top().saturating_sub(h.saturating_mul(2)).max(i32::MIN / 2),
        canvas.right().saturating_add(w.saturating_mul(2)).min(i32::MAX / 2),
        canvas.bottom().saturating_add(h.saturating_mul(2)).min(i32::MAX / 2),
    )
    .unwrap_or(canvas)
}
