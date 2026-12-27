package svgpng

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func svgOf(w, h int, body string) []byte {
	return fmt.Appendf(nil, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d">%s</svg>`, w, h, body)
}

func newRenderer(t testing.TB, o Options) *Renderer {
	r := New(o)
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	return r
}

func render(t *testing.T, r *Renderer, svg []byte, p Picture) *image.NRGBA {
	t.Helper()
	raw, err := r.Render(t.Context(), svg, p)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	out, ok := img.(*image.NRGBA)
	if !ok {
		t.Fatalf("the picture is a %T", img)
	}
	return out
}

func TestSizeAndColour(t *testing.T) {
	r := newRenderer(t, Options{})
	svg := svgOf(40, 20, `<path d="M0 0H20V20H0z" fill="#f00"/><path d="M20 0H30V20H20z" fill="#00f" opacity="0.5"/>`)
	for _, white := range []bool{false, true} {
		img := render(t, r, svg, Picture{DPI: 192, WhiteTransparent: white})
		if got := img.Bounds().Size(); got != image.Pt(80, 40) {
			t.Fatalf("size %v, want 80x40", got)
		}
		clear := color.NRGBA{}
		if white {
			clear = color.NRGBA{R: 255, G: 255, B: 255}
		}
		for x, want := range map[int]color.NRGBA{10: {R: 255, A: 255}, 50: {B: 255, A: 128}, 70: clear} {
			if got := img.NRGBAAt(x, 30); got != want {
				t.Errorf("white %v: pixel %d is %v, want %v", white, x, got, want)
			}
		}
	}
	if got := render(t, r, svg, Picture{}).Bounds().Size(); got != image.Pt(40, 20) {
		t.Errorf("size without a resolution is %v, want 40x20", got)
	}
}

// The sample has clip paths, dashes, gradients, groups and a blur that is higher than a band.
func TestBandsMakeTheSamePictureAsOnePass(t *testing.T) {
	svg, err := os.ReadFile("testdata/sample.svg")
	if err != nil {
		t.Fatal(err)
	}
	r := newRenderer(t, Options{Workers: 3})
	got := render(t, r, svg, Picture{DPI: 288})
	b := got.Bounds()
	if b.Dy() <= bandRows(b.Dx()) {
		t.Fatalf("the picture of %v has only one band", b)
	}
	e, err := r.start()
	if err != nil {
		t.Fatal(err)
	}
	defer r.active.Done()
	if err := r.acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	in, err := r.open(t.Context(), e, svg)
	if err != nil {
		t.Fatal(err)
	}
	defer r.release(t.Context(), in)
	want, err := in.render(t.Context(), &job{w: b.Dx(), h: b.Dy()}, 0, b.Dy())
	if err != nil {
		t.Fatal(err)
	}
	// The anti-aliasing takes 4 samples in a pixel. A sample exactly on an edge can change with the origin of the band,
	// and a colour can change by the rounding.
	edges := 0
	for i := 0; i < len(want); i += 4 {
		most := 0
		for c := range 4 { // compare the premultiplied colour: the colour of a nearly transparent pixel is not visible
			a, b := int(want[i+c]), int(got.Pix[i+c])
			if c < 3 {
				a, b = a*int(want[i+3])/255, b*int(got.Pix[i+3])/255
			}
			most = max(most, a-b, b-a)
		}
		if most > 70 {
			t.Fatalf("pixel %d,%d is %v, want %v", i/4%b.Dx(), i/4/b.Dx(), got.Pix[i:i+4], want[i:i+4])
		}
		if most > 2 {
			edges++
		}
	}
	t.Logf("%d of %d pixels differ", edges, len(want)/4)
	if limit := len(want) / 4 / 1000; edges > limit {
		t.Errorf("%d pixels differ, the limit is %d", edges, limit)
	}
}

func TestErrors(t *testing.T) {
	r := newRenderer(t, Options{})
	for name, c := range map[string]struct {
		svg  []byte
		p    Picture
		want string
	}{
		"empty":     {nil, Picture{}, "read svg"},
		"not xml":   {[]byte("hello"), Picture{}, "read svg"},
		"not utf-8": {[]byte("<svg>\xff</svg>"), Picture{}, "read svg"},
		"text":      {svgOf(9, 9, `<g><text x="1" y="8">a</text></g>`), Picture{}, "<text> is not supported"},
		"image":     {svgOf(9, 9, `<image href="a.png"/>`), Picture{}, "<image> is not supported"},
		"too large": {svgOf(9000, 9, ""), Picture{DPI: 600}, "more than 32767 pixels"},
		"dpi":       {svgOf(9, 9, ""), Picture{DPI: -1}, "dpi -1 is not valid"},
	} {
		if _, err := r.Render(t.Context(), c.svg, c.p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
	render(t, r, svgOf(9, 9, ""), Picture{}) // the renderer still works
}

func TestMemoryLimit(t *testing.T) {
	r := newRenderer(t, Options{Workers: 1, MemoryLimit: 16 << 20})
	blur := `<filter id="b"><feGaussianBlur stdDeviation="9"/></filter><circle cx="1500" cy="1500" r="1400" filter="url(#b)"/>`
	if _, err := r.Render(t.Context(), svgOf(3000, 3000, blur), Picture{}); err == nil {
		t.Fatal("a picture larger than the memory limit has no error")
	}
	render(t, r, svgOf(9, 9, ""), Picture{})
}

func TestCancel(t *testing.T) {
	r := newRenderer(t, Options{Workers: 1})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.Render(ctx, svgOf(5000, 5000, ""), Picture{}); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want context.Canceled", err)
	}
	r.slots <- struct{}{} // the only worker is in use
	ctx, cancel = context.WithTimeout(t.Context(), 1)
	defer cancel()
	if _, err := r.Render(ctx, svgOf(9, 9, ""), Picture{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %v, want context.DeadlineExceeded", err)
	}
	<-r.slots
}

// The engine is very slow with these dashes. The fuzz test found them.
func TestCancelStopsTheEngine(t *testing.T) {
	r := newRenderer(t, Options{Workers: 1})
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	svg := svgOf(100, 100, `<circle cy="240" r="70215" fill="none" stroke="#222" stroke-dasharray="7,5"/>`)
	if _, err := r.Render(ctx, svg, Picture{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %v, want context.DeadlineExceeded", err)
	}
	render(t, r, svgOf(9, 9, ""), Picture{})
}

// wazero watches the context in another goroutine, and can close the module just after the last call returned.
func TestCancelledWorkerIsNotUsedAgain(t *testing.T) {
	r := newRenderer(t, Options{Workers: 1})
	e, err := r.start()
	if err != nil {
		t.Fatal(err)
	}
	defer r.active.Done()
	if err := r.acquire(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	in, err := r.open(ctx, e, svgOf(9, 9, ""))
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	r.release(ctx, in)
	if len(r.idle) != 0 {
		t.Error("the next picture gets a worker that can be closed")
	}
	render(t, r, svgOf(9, 9, ""), Picture{})
}

func TestTrustedMakesTheSamePicture(t *testing.T) {
	svg, err := os.ReadFile("testdata/sample.svg")
	if err != nil {
		t.Fatal(err)
	}
	a := render(t, newRenderer(t, Options{}), svg, Picture{})
	trusted := newRenderer(t, Options{Trusted: true})
	b := render(t, trusted, svg, Picture{})
	if !trusted.trust {
		t.Error("the option is lost")
	}
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Error("the pictures are different")
	}
}

func TestManyGoroutines(t *testing.T) {
	r := newRenderer(t, Options{Workers: 2})
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			raw, err := r.Render(t.Context(), svgOf(1000, 1500, fmt.Sprintf(`<path d="M0 0H1000V1500H0z" fill="rgb(%d,0,0)"/>`, i)), Picture{})
			if err != nil {
				t.Error(err)
				return
			}
			img, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Error(err)
				return
			}
			if got, want := color.NRGBAModel.Convert(img.At(500, 1400)), (color.NRGBA{R: uint8(i), A: 255}); got != want {
				t.Errorf("picture %d has the colour %v", i, got)
			}
		})
	}
	wg.Wait()
	if n := len(r.idle); n > 2 {
		t.Errorf("%d engines for 2 workers", n)
	}
}

func TestClose(t *testing.T) {
	r := New(Options{})
	render(t, r, svgOf(9, 9, ""), Picture{})
	for range 2 {
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Render(t.Context(), svgOf(9, 9, ""), Picture{}); !errors.Is(err, ErrClosed) {
		t.Errorf("error %v, want ErrClosed", err)
	}
}

// Render gives a PNG or an error for each input, and the renderer works after it.
func FuzzRender(f *testing.F) {
	sample, err := os.ReadFile("testdata/sample.svg")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(sample)
	f.Add(svgOf(20, 20, `<g transform="rotate(30)" opacity="0.5"><circle cx="9" cy="9" r="8" stroke="red" stroke-dasharray="3 1"/></g>`))
	f.Add([]byte(`<!DOCTYPE svg [<!ENTITY a "&#60;g/>">]><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1">&a;</svg>`))
	r := newRenderer(f, Options{Workers: 1, MemoryLimit: 64 << 20})
	ok := svgOf(4, 4, `<path d="M0 0H4V4H0z"/>`)
	f.Fuzz(func(t *testing.T, svg []byte) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if raw, err := r.Render(ctx, svg, Picture{DPI: 24}); err == nil {
			if _, err := png.DecodeConfig(bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := r.Render(t.Context(), ok, Picture{}); err != nil {
			t.Fatal(err)
		}
	})
}

func BenchmarkRender(b *testing.B) {
	svg, err := os.ReadFile("testdata/sample.svg")
	if err != nil {
		b.Fatal(err)
	}
	r := newRenderer(b, Options{Trusted: true})
	for _, dpi := range []float64{96, 288, 576} {
		b.Run(fmt.Sprint(dpi), func(b *testing.B) {
			for b.Loop() {
				if _, err := r.Render(b.Context(), svg, Picture{DPI: dpi}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
