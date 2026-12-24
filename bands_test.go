package svgpng

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Shapes that are larger than their outline: each one lost pixels in v0.1.0, or could lose them.
var bandShapes = map[string]string{
	"horizontal":  `<path d="M20 100H180" stroke="red" stroke-width="3"/>`,
	"vertical":    `<line x1="64" x2="64" y1="10" y2="190" stroke="red" stroke-width="3"/>`,
	"thick":       `<path d="M20 100H180M100 95L180 96" fill="none" stroke="red" stroke-width="90"/>`,
	"miter":       `<path d="M90 190L100 90L110 190" fill="none" stroke="red" stroke-width="8" stroke-miterlimit="40"/>`,
	"square cap":  `<path d="M100 90V100" stroke="red" stroke-width="80" stroke-linecap="square"/>`,
	"round point": `<path d="M100 100H100" stroke="red" stroke-width="80" stroke-linecap="round"/>`,
	"hairline":    `<path d="M10 64H190M10 128.5H190" stroke="red" stroke-width="0.1"/>`,
	"scaled":      `<g transform="scale(1 9) skewX(20)"><path d="M10 12H150" stroke="red" stroke-width="9"/></g>`,
	"marker":      `<marker id="a" markerWidth="30" markerHeight="30" refX="15" refY="15" overflow="visible"><circle cx="15" cy="15" r="20" fill="blue"/></marker><path d="M40 100H160" stroke="red" marker-start="url(#a)" marker-end="url(#a)"/>`,
	"shadow":      `<filter id="a" x="-2" y="-9" width="5" height="19"><feDropShadow dx="5" dy="60" stdDeviation="9"/></filter><rect x="50" y="40" width="90" height="12" fill="red" filter="url(#a)"/>`,
	"wide blur":   `<filter id="a" x="-3" y="-3" width="7" height="7"><feGaussianBlur stdDeviation="30"/></filter><rect x="80" y="80" width="40" height="40" fill="red" filter="url(#a)"/>`,
	"rotated":     `<filter id="a" x="-1" y="-1" width="3" height="3"><feGaussianBlur stdDeviation="6"/></filter><g transform="rotate(35 100 100)"><rect x="60" y="80" width="80" height="40" fill="red" filter="url(#a)"/></g>`,
	"clip":        `<clipPath id="a"><circle cx="100" cy="100" r="70"/></clipPath><path d="M10 100H190" stroke="red" stroke-width="120" clip-path="url(#a)"/>`,
	"mask":        `<mask id="a" maskUnits="userSpaceOnUse" x="0" y="0" width="200" height="200"><path d="M100 10V190" stroke="#fff" stroke-width="70"/></mask><path d="M10 100H190" stroke="red" stroke-width="120" mask="url(#a)"/>`,
	"opacity":     `<g opacity="0.5"><path d="M10 100H190" stroke="red" stroke-width="50"/><path d="M100 10V190" stroke="blue" stroke-width="50"/></g>`,
}

// randomShapes is an SVG body with strokes, filters, clip paths and groups of random shape.
func randomShapes(r *rand.Rand) string {
	var b strings.Builder
	n := func(limit int) int { return r.IntN(limit) }
	pick := func(s ...string) string { return s[n(len(s))] }
	fmt.Fprintf(&b, `<filter id="f" x="-2" y="-2" width="5" height="5"><feGaussianBlur stdDeviation="%d"/></filter>`, 1+n(25))
	fmt.Fprintf(&b, `<filter id="s" x="-2" y="-2" width="5" height="5"><feDropShadow dx="%d" dy="%d" stdDeviation="%d"/></filter>`, n(40)-20, n(80)-40, n(8))
	fmt.Fprintf(&b, `<clipPath id="c"><circle cx="%d" cy="%d" r="%d"/></clipPath>`, n(200), n(200), 20+n(90))
	fmt.Fprintf(&b, `<marker id="m" orient="auto" overflow="visible" markerWidth="4" markerHeight="4"><path d="M0 -%d L%d 0L0 3z" fill="green"/></marker>`, 1+n(6), 1+n(9))
	open := 0
	for range 2 + n(7) {
		if n(3) == 0 {
			fmt.Fprintf(&b, `<g transform="%s" opacity="%s" %s>`, pick("rotate(30 99 99)", "scale(1 2)", "skewX(15)", "translate(3.3 -7.7)"), pick("1", "1", "0.6"), pick("", "", `clip-path="url(#c)"`, `filter="url(#s)"`))
			open++
		}
		x, y := n(200), n(200)
		d := fmt.Sprintf(pick("M%d %dH%d", "M%[1]d %[2]dV%[3]d", "M%d %dL%d %d", "M%d %dL%d %dL%[1]d %[4]d", "M%d %dC%d %d 10 190 190 10", "M%[1]d %[2]dH%[1]d"), x, y, n(200), n(200))
		if i := strings.Index(d, "%!"); i >= 0 {
			d = d[:i]
		}
		fmt.Fprintf(&b, `<path d="%s" fill="%s" stroke="%s" stroke-width="%.1f" stroke-linecap="%s" stroke-linejoin="%s" stroke-miterlimit="%d" stroke-dasharray="%s" %s/>`,
			d, pick("none", "none", "#cc08"), pick("red", "blue", "#1234"), r.Float64()*r.Float64()*60, pick("butt", "round", "square"), pick("miter", "round", "bevel"), 1+n(30),
			pick("none", "none", "9 5"), pick("", "", `marker-end="url(#m)"`, `filter="url(#f)"`, `filter="url(#s)"`, `clip-path="url(#c)"`))
	}
	return b.String() + strings.Repeat("</g>", open)
}

// compare counts the pixels that differ by more than 2 in a premultiplied channel, and returns the largest difference.
func compare(got, want *image.NRGBA) (pixels, most int) {
	for i := 0; i < len(got.Pix); i += 4 {
		d := 0
		for c := range 4 {
			a, b := int(got.Pix[i+c]), int(want.Pix[i+c])
			if c < 3 {
				a, b = a*int(got.Pix[i+3])/255, b*int(want.Pix[i+3])/255
			}
			d = max(d, a-b, b-a)
		}
		if d > 2 {
			pixels++
		}
		most = max(most, d)
	}
	return pixels, most
}

// checkBands draws a picture in one piece and in bands. The renderer cuts a curve at the edge of a band, and an edge exactly on
// a row of samples can fall on either side of it, so the anti-aliasing of a few pixels changes. A lost shape changes whole pixels.
func checkBands(t *testing.T, one, bands *Renderer, name, body string) {
	t.Helper()
	svg := svgOf(200, 200, body)
	want := render(t, one, svg, Picture{DPI: 192})
	for _, rows := range []int{16, 37, 64, 201} {
		bands.rows = rows
		got := render(t, bands, svg, Picture{DPI: 192})
		if n, most := compare(got, want); most > 160 || n > 1600 {
			t.Errorf("%s: with bands of %d rows, %d pixels differ, at most by %d\n%s", name, rows, n, most, svg)
		}
	}
	// The original program is the judge of one piece: go test -run Bands, with RESVG set to resvg 0.51.0. Most files are equal.
	// A filter layer is smaller here than in resvg, and a curve that is cut at its edge can change a few samples.
	if program := os.Getenv("RESVG"); program != "" {
		file := filepath.Join(t.TempDir(), "a.svg")
		if err := os.WriteFile(file, svg, 0o600); err != nil {
			t.Fatal(err)
		}
		raw, err := exec.Command(program, "--zoom", "2", file, "-c").Output()
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if n, most := compare(want, img.(*image.NRGBA)); n > 300 || most > 64 {
			t.Errorf("%s: %d pixels differ from resvg, at most by %d\n%s", name, n, most, svg)
		}
	}
}

func bandRenderers(t testing.TB) (one, bands *Renderer) {
	one, bands = newRenderer(t, Options{}), newRenderer(t, Options{})
	one.rows = maxSide
	return one, bands
}

func TestBandsLoseNoShape(t *testing.T) {
	one, bands := bandRenderers(t)
	for name, body := range bandShapes {
		checkBands(t, one, bands, name, body)
	}
}

func TestBandsLoseNoRandomShape(t *testing.T) {
	one, bands := bandRenderers(t)
	for seed := range uint64(150) {
		checkBands(t, one, bands, fmt.Sprint("seed ", seed), randomShapes(rand.New(rand.NewPCG(seed, 1))))
	}
}

func FuzzBands(f *testing.F) {
	one, bands := bandRenderers(f)
	f.Add(uint64(1))
	f.Fuzz(func(t *testing.T, seed uint64) {
		checkBands(t, one, bands, fmt.Sprint("seed ", seed), randomShapes(rand.New(rand.NewPCG(seed, 2))))
	})
}
