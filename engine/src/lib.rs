//! The WebAssembly side of svgpng: one parsed SVG per instance, drawn in horizontal bands.

use resvg::tiny_skia::{PixmapMut, Transform};
use resvg::usvg::{Group, Node, Options, Resolvers, Tree, roxmltree};
use std::cell::RefCell;

#[derive(Default)]
struct State {
    input: Vec<u8>,
    message: String,
    tree: Option<Tree>,
    band: Vec<u8>,
}

thread_local!(static STATE: RefCell<State> = RefCell::default());

fn with<T>(f: impl FnOnce(&mut State) -> T) -> T {
    STATE.with_borrow_mut(f)
}

/// Returns the address of an input buffer of `len` bytes. The caller writes the SVG there and calls `parse`.
#[unsafe(no_mangle)]
pub extern "C" fn input(len: usize) -> *mut u8 {
    with(|s| {
        s.tree = None;
        s.input = vec![0; len];
        s.input.as_mut_ptr()
    })
}

/// Parses the input buffer. Returns 1, or 0 when `message` holds the error.
#[unsafe(no_mangle)]
pub extern "C" fn parse() -> u32 {
    with(|s| {
        let input = std::mem::take(&mut s.input);
        match load(&input) {
            Ok(tree) => {
                s.tree = Some(tree);
                1
            }
            Err(message) => {
                s.message = message;
                0
            }
        }
    })
}

fn load(input: &[u8]) -> Result<Tree, String> {
    let text = std::str::from_utf8(input).map_err(|e| e.to_string())?;
    let options = roxmltree::ParsingOptions { allow_dtd: true, ..Default::default() };
    let doc = roxmltree::Document::parse_with_options(text, options).map_err(|e| e.to_string())?;
    // This build has no fonts and no image decoders, and usvg would leave these elements out without an error.
    if let Some(node) = doc.descendants().find(|n| matches!(n.tag_name().name(), "text" | "image" | "feImage")) {
        return Err(format!("element <{}> is not supported", node.tag_name().name()));
    }
    Tree::from_xmltree(&doc, &Options::default(), &Resolvers::default()).map_err(|e| e.to_string())
}

#[unsafe(no_mangle)]
pub extern "C" fn message_ptr() -> *const u8 {
    with(|s| s.message.as_ptr())
}

#[unsafe(no_mangle)]
pub extern "C" fn message_len() -> usize {
    with(|s| s.message.len())
}

#[unsafe(no_mangle)]
pub extern "C" fn width() -> f32 {
    with(|s| s.tree.as_ref().map_or(0.0, |t| t.size().width()))
}

#[unsafe(no_mangle)]
pub extern "C" fn height() -> f32 {
    with(|s| s.tree.as_ref().map_or(0.0, |t| t.size().height()))
}

/// Draws the rows `y..y+rows` of the picture of `w` x `h` pixels. Returns the address of `w * rows` RGBA pixels with
/// straight alpha. The colour of a transparent pixel is `clear` in each channel.
#[unsafe(no_mangle)]
pub extern "C" fn render(w: u32, h: u32, y: u32, rows: u32, clear: u32) -> *const u8 {
    with(|s| {
        let Some(tree) = &s.tree else { return std::ptr::null() };
        s.band.clear();
        s.band.resize(w as usize * rows as usize * 4, 0);
        let Some(mut pixmap) = PixmapMut::from_bytes(&mut s.band, w, rows) else { return std::ptr::null() };
        let (sx, sy) = (w as f32 / tree.size().width(), h as f32 / tree.size().height());
        let root = Transform::from_row(sx, 0.0, 0.0, sy, 0.0, -(y as f32));
        draw(tree.root(), root, root, &mut pixmap);
        straight(&mut s.band, clear as u8);
        s.band.as_ptr()
    })
}

/// Draws the children of a group that touch the band. resvg draws a filter group in full, also when no pixel of it is
/// in the band. `page` maps the coordinates of the document to the band, `ts` those of the group.
fn draw(group: &Group, page: Transform, ts: Transform, pixmap: &mut PixmapMut) {
    for node in group.children() {
        if let Node::Group(g) = node
            && !g.should_isolate()
        {
            draw(g, page, ts.pre_concat(g.transform()), pixmap);
            continue;
        }
        let Some(bbox) = node.abs_layer_bounding_box() else { continue };
        let Some(on_page) = bbox.transform(page) else { continue };
        // 2 px more on each side for the pixels of the anti-aliasing
        if on_page.bottom() < -2.0 || on_page.top() > pixmap.height() as f32 + 2.0 {
            continue;
        }
        // render_node moves the node to the origin
        resvg::render_node(node, ts.pre_translate(bbox.x(), bbox.y()), pixmap);
    }
}

fn straight(pixels: &mut [u8], clear: u8) {
    for p in pixels.as_chunks_mut::<4>().0 {
        match p[3] {
            255 => {}
            0 => *p = [clear, clear, clear, 0],
            a => {
                let a = u32::from(a);
                for c in &mut p[..3] {
                    *c = ((u32::from(*c) * 255 + a / 2) / a).min(255) as u8;
                }
            }
        }
    }
}
