# svgpng

[![CI](https://github.com/lavluda/svgpng/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/lavluda/svgpng/actions/workflows/test.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/lavluda/svgpng.svg)](https://pkg.go.dev/github.com/lavluda/svgpng)
[![Version](https://img.shields.io/github/v/tag/lavluda/svgpng?label=version&sort=semver)](https://github.com/lavluda/svgpng/tags)
[![Go version](https://img.shields.io/github/go-mod/go-version/lavluda/svgpng)](https://github.com/lavluda/svgpng/blob/main/go.mod)
[![License](https://img.shields.io/github/license/lavluda/svgpng)](https://github.com/lavluda/svgpng/blob/main/LICENSE)
[![Open issues](https://img.shields.io/github/issues/lavluda/svgpng)](https://github.com/lavluda/svgpng/issues)

**Fast SVG to PNG for Go. No cgo, no other program.**

[Install](#install) · [Quick start](#quick-start) · [Options](#options) · [Not supported](#not-supported) · [Speed](#speed) · [License](#license)

> **Use [gosvg](https://github.com/lavluda/gosvg) for new code.** It draws more, writes JPEG too, and
> draws the same picture for each number of bands. svgpng gets no new features.

The renderer is [resvg](https://github.com/linebender/resvg) 0.51, compiled to
WebAssembly with SIMD and run by [wazero](https://github.com/tetratelabs/wazero).
It draws a picture in horizontal bands, many at the same time. So a picture of
7500 x 7500 pixels uses all processors, and about 200 MB of memory with 4 workers.

## Install

```sh
go get github.com/lavluda/svgpng
```

Requires Go 1.27 or later.

## Quick start

```go
r := svgpng.New(svgpng.Options{}) // one for the program, for all goroutines
defer r.Close()

png, err := r.Render(ctx, svg, svgpng.Picture{DPI: 300, WhiteTransparent: true})
```

The size of the PNG is the size of the SVG x DPI / 96, as in Inkscape. The
background is transparent.

## Options

| Option | Meaning | Default |
| --- | --- | --- |
| `Workers` | Bands drawn at the same time, for all pictures together | `GOMAXPROCS` |
| `MemoryLimit` | Bytes that one worker can use to draw | 512 MiB |
| `Trusted` | Half the processor time, only for SVG files of your own program | off |
| `Picture.DPI` | Resolution | 96 |
| `Picture.WhiteTransparent` | Transparent pixels are white and not black | off |

The first picture starts the engine, which takes 0.2 to 0.5 seconds.

## SVG files from other people

Some small SVG files keep a renderer busy for a very long time. Do not set
`Trusted` for them, and give `Render` a context with a timeout. The engine has no
access to files or to the network.

## Not supported

- `<text>`, `<image>` and `<feImage>`: `Render` returns an error. The engine has
  no fonts and no image decoders. Convert text to paths first.
- Compressed SVG (`.svgz`), animation and scripts
- Pictures of more than 32767 pixels on one side

## Known problems

- **Do not use v0.1.0:** it does not draw horizontal and vertical lines, and it can cut or
  lose thick strokes.
- v0.1.1 draws some filters wrong on amd64. v0.1.2 corrects both.
- Where a curve crosses the edge of a band, some pixels on its edge can differ from a
  picture that is drawn in one piece.

## Speed

Three charts of 1200 x 1200 units with clip paths, dashes and blur, in a
Linux arm64 container with 4 processors. The time contains
the start.

| | 150 dpi | 300 dpi | 600 dpi | Memory at 600 dpi |
| --- | --- | --- | --- | --- |
| svgpng, `Trusted` | 0.4 s | 0.7 s | 1.7 s | 157 MB |
| svgpng | 0.5 s | 1.1 s | 3.5 s | 171 MB |
| Inkscape 1.4.2, 5 processes | 0.5 s | 0.8 s | 2.2 s | 105 MB |
| resvg 0.51 program, 4 processes | 0.1 s | 0.3 s | 1.3 s | 1546 MB |

## Development

`engine/build.sh` builds `engine.wasm` from `engine/src/lib.rs` in a container. The
same source gives the same bytes.

```sh
go test ./...
go test -run xxx -fuzz FuzzRender -fuzztime 1m
```

## Contributing

Bug reports and pull requests are welcome. For a large change, please
[open an issue](https://github.com/lavluda/svgpng/issues) first. Run `go test ./...` before you send a pull request.

## License

[MIT](https://github.com/lavluda/svgpng/blob/main/LICENSE). `engine.wasm` contains Rust crates under MIT, Apache-2.0 and BSD licences: see
`THIRD_PARTY_LICENSES`. wazero has the Apache-2.0 licence.
