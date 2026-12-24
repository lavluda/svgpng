package svgpng

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"hash/adler32"
	"hash/crc32"
)

// band is a part of the zlib stream of the picture: compressed rows that need no data of another band.
type band struct {
	deflate []byte
	adler   uint32
	size    int // bytes before the compression
}

type encoder struct {
	flate *flate.Writer
	rows  []byte
}

// PNG row filters.
const (
	filterSub = 1
	filterUp  = 2
)

func (e *encoder) band(pixels []byte, w int, last bool) (band, error) {
	e.rows = filterRows(e.rows[:0], pixels, w*4)
	var out bytes.Buffer
	if e.flate == nil {
		var err error
		if e.flate, err = flate.NewWriter(&out, flate.BestSpeed); err != nil {
			return band{}, fmt.Errorf("svgpng: write png: %w", err)
		}
	} else {
		e.flate.Reset(&out)
	}
	_, err := e.flate.Write(e.rows)
	if err == nil && last {
		err = e.flate.Close()
	} else if err == nil {
		err = e.flate.Flush() // ends on a byte, so the next band can follow
	}
	if err != nil {
		return band{}, fmt.Errorf("svgpng: write png: %w", err)
	}
	return band{deflate: out.Bytes(), adler: adler32.Checksum(e.rows), size: len(e.rows)}, nil
}

// filterRows appends the rows with their PNG filter. The first row uses the filter Sub, because the row above it is in
// another band. The others use Up, which makes flat areas and vertical lines zero.
func filterRows(dst, pixels []byte, stride int) []byte {
	for y := 0; y < len(pixels); y += stride {
		row := pixels[y : y+stride]
		if y == 0 {
			dst = append(dst, filterSub)
			dst = append(dst, row[:4]...)
			for i := 4; i < stride; i++ {
				dst = append(dst, row[i]-row[i-4])
			}
			continue
		}
		dst = append(dst, filterUp)
		n := len(dst)
		dst = append(dst, row...)
		out, up := dst[n:n+stride], pixels[y-stride:y]
		for i := range out {
			out[i] -= up[i]
		}
	}
	return dst
}

func writePNG(w, h int, bands []band) []byte {
	b := new(bytes.Buffer)
	size, sum := 0, uint32(1)
	for _, p := range bands {
		size += len(p.deflate)
		sum = adlerCombine(sum, p.adler, p.size)
	}
	b.Grow(size + 12*len(bands) + 128)
	b.WriteString("\x89PNG\r\n\x1a\n")
	head := binary.BigEndian.AppendUint32(nil, uint32(w))
	head = binary.BigEndian.AppendUint32(head, uint32(h))
	chunk(b, "IHDR", append(head, 8, 6, 0, 0, 0)) // 8 bits, RGBA
	chunk(b, "IDAT", []byte{0x78, 0x01})          // the zlib header
	for _, p := range bands {
		chunk(b, "IDAT", p.deflate)
	}
	chunk(b, "IDAT", binary.BigEndian.AppendUint32(nil, sum))
	chunk(b, "IEND", nil)
	return b.Bytes()
}

func chunk(b *bytes.Buffer, name string, data []byte) {
	b.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data))))
	b.WriteString(name)
	b.Write(data)
	sum := crc32.Update(crc32.ChecksumIEEE([]byte(name)), crc32.IEEETable, data)
	b.Write(binary.BigEndian.AppendUint32(nil, sum))
}

// adlerCombine is the Adler-32 sum of two joined parts, from the sum of each part and the length of the second.
func adlerCombine(a, b uint32, lenB int) uint32 {
	const mod = 65521
	n := uint32(lenB % mod)
	a1, a2, b1, b2 := a&0xffff, a>>16, b&0xffff, b>>16
	s1 := (a1 + b1 + mod - 1) % mod
	s2 := (a2 + b2 + n*((a1+mod-1)%mod)%mod) % mod
	return s2<<16 | s1
}
