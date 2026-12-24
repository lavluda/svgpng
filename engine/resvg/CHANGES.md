This folder is the crate resvg 0.51.0 without its program, examples and tests. Changes for svgpng:

- `lib.rs`: `render_part` draws a part of a picture. `render_node` is gone: it cannot draw a horizontal or vertical line.
- `render.rs`: nodes outside of the part are skipped, with their stroke in mind. A filter gets as many pixels around the
  part as it reads (`reach.rs`), and not 5 times the size of the part. Its layer starts on the same grid in each part.
- `path.rs`, `filter.rs`: the limit of a filter inside a pattern or an `feImage` does not depend on the part.
- `image.rs`: a nested SVG uses the limits of the outer one. The decoders of raster images are gone.
