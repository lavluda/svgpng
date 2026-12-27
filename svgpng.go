// Package svgpng turns an SVG into a PNG, without cgo and without another program.
//
// The renderer is resvg, compiled to WebAssembly. It draws a picture in horizontal bands, many at the same time, so a
// large picture needs little memory and uses all processors.
package svgpng

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/tetratelabs/wazero"
)

//go:embed engine.wasm
var engineWASM []byte

// DefaultMemoryLimit is the memory limit of one worker when Options.MemoryLimit is 0.
const DefaultMemoryLimit = 512 << 20

// bandPixels is the size of a band.
const bandPixels = 1 << 19

// maxSide is the largest width and height of a picture in pixels.
const maxSide = 32767

// ErrClosed is the error of a Renderer that is used after Close.
var ErrClosed = errors.New("svgpng: renderer is closed")

// Options are the limits of a Renderer. The zero value is ready for use.
type Options struct {
	// Workers is how many bands are drawn at the same time, for all pictures together. 0 is GOMAXPROCS.
	Workers int
	// MemoryLimit is the number of bytes that one worker can use to draw. 0 is DefaultMemoryLimit, the maximum is 4 GiB.
	// A picture that needs more fails with an error.
	MemoryLimit int64
	// Trusted is for SVG files of your own program only. It halves the processor time, because the engine does not look
	// for the end of the context while it draws a band. A few SVG files keep the engine busy for a very long time, for example
	// a very large circle with short dashes. With Trusted, such a file can block the whole program: the garbage collector
	// of Go waits for the engine.
	Trusted bool
}

// Picture is the size and the look of a PNG.
type Picture struct {
	// DPI is the resolution, for an SVG with 96 user units in an inch. 0 is 96: one pixel for each unit.
	DPI float64
	// WhiteTransparent gives the fully transparent pixels the colour white. The default is black. A program that ignores
	// the alpha channel, or scales colour and alpha separately, shows this colour.
	WhiteTransparent bool
}

// Renderer draws SVG files. It is safe for use by many goroutines.
type Renderer struct {
	slots chan struct{}
	pages uint32
	trust bool
	rows  int // the height of a band in a test

	mu     sync.Mutex
	engine *engine
	idle   []*instance
	closed bool
	active sync.WaitGroup
}

type engine struct {
	runtime wazero.Runtime
	module  wazero.CompiledModule
}

// New returns a Renderer. The engine starts with the first picture, because the start takes a part of a second.
func New(o Options) *Renderer {
	if o.Workers <= 0 {
		o.Workers = runtime.GOMAXPROCS(0)
	}
	if o.MemoryLimit <= 0 {
		o.MemoryLimit = DefaultMemoryLimit
	}
	return &Renderer{
		trust: o.Trusted,
		slots: make(chan struct{}, o.Workers),
		pages: uint32(min(max(o.MemoryLimit, 16<<20), 4<<30) >> 16),
	}
}

// Close waits for the pictures in work and frees the engine.
func (r *Renderer) Close() error {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	r.active.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.engine == nil {
		return nil
	}
	e := r.engine
	r.engine, r.idle = nil, nil
	return e.runtime.Close(context.Background())
}

// start returns the engine and counts one picture in work.
func (r *Renderer) start() (*engine, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, ErrClosed
	}
	if r.engine == nil {
		// The engine lives longer than the picture that starts it, so it does not use the context of the caller.
		ctx := context.Background()
		rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
			WithMemoryLimitPages(r.pages).WithCloseOnContextDone(!r.trust))
		module, err := rt.CompileModule(ctx, engineWASM)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("svgpng: start engine: %w", err), rt.Close(ctx))
		}
		r.engine = &engine{runtime: rt, module: module}
	}
	r.active.Add(1)
	return r.engine, nil
}

// Render draws svg and returns the PNG file. When ctx ends, Render stops and returns the cause. With
// Options.Trusted, it first completes the bands in work.
//
// An SVG with a text or image element is an error, because the engine has no fonts and no image decoders.
func (r *Renderer) Render(ctx context.Context, svg []byte, p Picture) ([]byte, error) {
	if p.DPI == 0 {
		p.DPI = 96
	}
	if !(p.DPI > 0) || math.IsInf(p.DPI, 1) {
		return nil, fmt.Errorf("svgpng: dpi %v is not valid", p.DPI)
	}
	e, err := r.start()
	if err != nil {
		return nil, err
	}
	defer r.active.Done()

	if err := r.acquire(ctx); err != nil {
		return nil, err
	}
	first, err := r.open(ctx, e, svg)
	if err != nil {
		return nil, err
	}
	w, h, err := first.size(ctx, p.DPI)
	if err != nil {
		r.release(ctx, first)
		return nil, err
	}
	j := &job{picture: p, w: w, h: h, rows: cmp.Or(r.rows, bandRows(w))}
	j.bands = make([]band, (h+j.rows-1)/j.rows)

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	waiting, stopWaiting := context.WithCancel(ctx)
	defer stopWaiting()
	var helpers sync.WaitGroup
	for range min(cap(r.slots), len(j.bands)) - 1 {
		helpers.Go(func() {
			if r.acquire(waiting) != nil {
				return
			}
			in, err := r.open(ctx, e, svg)
			if err == nil {
				err = j.work(ctx, in)
				r.release(ctx, in)
			}
			if err != nil {
				cancel(err)
			}
		})
	}
	if err := j.work(ctx, first); err != nil {
		cancel(err)
	}
	r.release(ctx, first)
	stopWaiting() // no band is left, so a helper without a worker is not needed
	helpers.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	return writePNG(j.w, j.h, j.bands), nil
}

// job is one picture in work. Each worker takes the next band until none is left.
type job struct {
	picture    Picture
	w, h, rows int
	next       atomic.Int64
	bands      []band
}

// bandRows is the height of a band of about half a million pixels. A higher band needs more memory, and the garbage collector
// of Go cannot stop the program while the engine draws one. A filter that touches two bands is drawn twice.
func bandRows(w int) int { return max(64, bandPixels/w) }

func (j *job) work(ctx context.Context, in *instance) error {
	for {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		i := int(j.next.Add(1)) - 1
		if i >= len(j.bands) {
			return nil
		}
		y := i * j.rows
		rows := min(j.rows, j.h-y)
		pixels, err := in.render(ctx, j, y, rows)
		if err != nil {
			return err
		}
		if j.bands[i], err = in.enc.band(pixels, j.w, i == len(j.bands)-1); err != nil {
			return err
		}
	}
}
