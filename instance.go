package svgpng

import (
	"context"
	"fmt"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// maxIdleMemory is the size of the largest instance that stays for the next picture. The memory of an instance never
// shrinks.
const maxIdleMemory = 64 << 20

// instance is one WebAssembly memory with one parsed SVG.
type instance struct {
	mod    api.Module
	enc    encoder
	broken bool // a call failed, so the state of the memory is not known
}

// acquire waits for a free worker. open or release frees it.
func (r *Renderer) acquire(ctx context.Context) error {
	select {
	case r.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// open parses svg on the acquired worker. The caller calls release, but not after an error.
func (r *Renderer) open(ctx context.Context, e *engine, svg []byte) (*instance, error) {
	in, err := r.instance(e)
	if err != nil {
		<-r.slots
		return nil, err
	}
	if err := in.parse(ctx, svg); err != nil {
		r.release(ctx, in)
		return nil, err
	}
	return in, nil
}

func (r *Renderer) instance(e *engine) (*instance, error) {
	r.mu.Lock()
	if n := len(r.idle); n > 0 {
		in := r.idle[n-1]
		r.idle = r.idle[:n-1]
		r.mu.Unlock()
		return in, nil
	}
	r.mu.Unlock()
	mod, err := e.runtime.InstantiateModule(context.Background(), e.module, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, fmt.Errorf("svgpng: start worker: %w", err)
	}
	return &instance{mod: mod}, nil
}

// release frees the worker. ctx is the context of the last calls.
func (r *Renderer) release(ctx context.Context, in *instance) {
	// wazero can close the module a moment after a call returned, but only when ctx has ended.
	if in.broken || ctx.Err() != nil || in.mod.Memory().Size() > maxIdleMemory {
		_ = in.mod.Close(context.Background()) // the module has no files or imports, so nothing can fail here
	} else {
		r.mu.Lock()
		r.idle = append(r.idle, in)
		r.mu.Unlock()
	}
	<-r.slots
}

func (in *instance) call(ctx context.Context, name string, args ...uint64) (uint64, error) {
	out, err := in.mod.ExportedFunction(name).Call(ctx, args...)
	if err != nil {
		in.broken = true
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		return 0, fmt.Errorf("svgpng: %s: %w", name, err)
	}
	return out[0], nil
}

func (in *instance) parse(ctx context.Context, svg []byte) error {
	ptr, err := in.call(ctx, "input", uint64(len(svg)))
	if err != nil {
		return err
	}
	if !in.mod.Memory().Write(uint32(ptr), svg) {
		return fmt.Errorf("svgpng: svg does not fit in the memory of the engine")
	}
	ok, err := in.call(ctx, "parse")
	if err != nil || ok == 1 {
		return err
	}
	ptr, err = in.call(ctx, "message_ptr")
	if err != nil {
		return err
	}
	n, err := in.call(ctx, "message_len")
	if err != nil {
		return err
	}
	msg, _ := in.mod.Memory().Read(uint32(ptr), uint32(n))
	return fmt.Errorf("svgpng: read svg: %s", msg)
}

// size is the size of the picture in pixels.
func (in *instance) size(ctx context.Context, dpi float64) (w, h int, err error) {
	var side [2]int
	for i, name := range []string{"width", "height"} {
		v, err := in.call(ctx, name)
		if err != nil {
			return 0, 0, err
		}
		px := float64(api.DecodeF32(v))*dpi/96 + 0.5
		if !(px < maxSide+1) {
			return 0, 0, fmt.Errorf("svgpng: the %s of the picture is more than %d pixels", name, maxSide)
		}
		side[i] = max(1, int(px))
	}
	return side[0], side[1], nil
}

// render returns the RGBA pixels of a band. They are a part of the memory of the engine, valid until the next call.
func (in *instance) render(ctx context.Context, j *job, y, rows int) ([]byte, error) {
	clear := uint64(0)
	if j.picture.WhiteTransparent {
		clear = 255
	}
	ptr, err := in.call(ctx, "render", uint64(j.w), uint64(j.h), uint64(y), uint64(rows), clear)
	if err != nil {
		return nil, err
	}
	pixels, ok := in.mod.Memory().Read(uint32(ptr), uint32(j.w*rows*4))
	if ptr == 0 || !ok {
		return nil, fmt.Errorf("svgpng: render: the engine returned no pixels")
	}
	return pixels, nil
}
