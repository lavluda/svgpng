// Deprecated: use github.com/lavluda/gosvg, which draws more and has no visible edges between bands.
module github.com/lavluda/svgpng

go 1.27

// v1.12.0 compiles a choice between two floats wrong on amd64 (wazero#2534).
require github.com/tetratelabs/wazero v1.12.1-0.20261207235831-403749ff39e0

require golang.org/x/sys v0.44.0 // indirect

// Does not draw horizontal and vertical lines, and can cut or lose thick strokes.
retract v0.1.0
