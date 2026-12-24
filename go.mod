module github.com/lavluda/svgpng

go 1.27

require github.com/tetratelabs/wazero v1.12.0

require golang.org/x/sys v0.44.0 // indirect

// Does not draw horizontal and vertical lines, and can cut or lose thick strokes.
retract v0.1.0
