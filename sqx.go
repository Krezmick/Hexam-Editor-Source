package main

// .SQX textures: pixels of all mip levels, a 256-colour BGRA palette for
// format 0x0b, padding to 0x800, and a last u32 describing the picture: bits
// 0-7 0x23, 8-15 format, 16-19 mip levels, 20-23 and 24-27 log2 of the size.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
)

const (
	sqxBGRA = 0x06
	sqxBGRX = 0x07
	sqxPal  = 0x0B
	sqxDXT1 = 0x0C
	sqxDXT5 = 0x0F
)

type Sqx struct {
	Fmt, W, H, Mips int
	data            []byte
	offs            []int
	pal             int
}

func sqxLevel(f, w, h int) int {
	switch f {
	case sqxDXT1:
		return (w + 3) / 4 * ((h + 3) / 4) * 8
	case sqxDXT5:
		return (w + 3) / 4 * ((h + 3) / 4) * 16
	case sqxPal:
		return w * h
	}
	return w * h * 4
}

func openSqx(b []byte) (*Sqx, error) {
	if len(b) < 0x800 || len(b)%0x800 != 0 {
		return nil, errors.New("not a texture")
	}
	w := binary.LittleEndian.Uint32(b[len(b)-4:])
	t := &Sqx{Fmt: int(w >> 8 & 255), Mips: int(w >> 16 & 15), W: 1 << (w >> 20 & 15), H: 1 << (w >> 24 & 15)}
	if w&255 != 0x23 || w>>28 != 0 || t.Mips == 0 {
		return nil, errors.New("not a texture")
	}
	switch t.Fmt {
	case sqxBGRA, sqxBGRX, sqxPal, sqxDXT1, sqxDXT5:
	default:
		return nil, fmt.Errorf("texture format %#x is not supported", t.Fmt)
	}
	o := 0
	for i := 0; i < t.Mips; i++ {
		t.offs = append(t.offs, o)
		o += sqxLevel(t.Fmt, max(1, t.W>>i), max(1, t.H>>i))
	}
	if t.Fmt == sqxPal { // the game looks for the palette on the next 32 bytes
		o = 0
		for i, n := 0, t.W*t.H; i < t.Mips; i, n = i+1, n/4 {
			o += n
		}
		o = (o + 31) &^ 31
		t.pal = o
		o += 1024
	}
	if o+4 > len(b) {
		return nil, errors.New("texture data is too short")
	}
	t.data = append([]byte{}, b...)
	return t, nil
}

func (t *Sqx) FormatName() string {
	return map[int]string{sqxBGRA: "BGRA", sqxBGRX: "BGRX", sqxPal: "256 colours", sqxDXT1: "DXT1", sqxDXT5: "DXT5"}[t.Fmt]
}

func un565(c uint16) [3]int {
	r, g, b := int(c>>11), int(c>>5&63), int(c&31)
	return [3]int{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2}
}

func dxtColours(c0, c1 uint16, four bool) (p [4][4]int) {
	a, b := un565(c0), un565(c1)
	for k := 0; k < 3; k++ {
		p[0][k], p[1][k] = a[k], b[k]
		if four {
			p[2][k], p[3][k] = (2*a[k]+b[k])/3, (a[k]+2*b[k])/3
		} else {
			p[2][k] = (a[k] + b[k]) / 2
		}
	}
	p[0][3], p[1][3], p[2][3] = 255, 255, 255
	if four {
		p[3][3] = 255
	}
	return
}

func dxtAlphas(a0, a1 int) (p [8]int) {
	p[0], p[1] = a0, a1
	if a0 > a1 {
		for k := 1; k < 7; k++ {
			p[k+1] = ((7-k)*a0 + k*a1) / 7
		}
	} else {
		for k := 1; k < 5; k++ {
			p[k+1] = ((5-k)*a0 + k*a1) / 5
		}
		p[7] = 255
	}
	return
}

func (t *Sqx) image(level int) *image.NRGBA {
	w, h := max(1, t.W>>level), max(1, t.H>>level)
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	d := t.data[t.offs[level]:]
	switch t.Fmt {
	case sqxPal, sqxBGRA, sqxBGRX:
		for i := 0; i < w*h; i++ {
			s := d[min(i*4, len(d)):]
			if t.Fmt == sqxPal {
				s = t.data[t.pal+4*int(d[i]):]
			}
			im.Pix[4*i], im.Pix[4*i+1], im.Pix[4*i+2], im.Pix[4*i+3] = s[2], s[1], s[0], s[3]
			if t.Fmt == sqxBGRX {
				im.Pix[4*i+3] = 255
			}
		}
	default:
		le := binary.LittleEndian
		o := 0
		for by := 0; by < h; by += 4 {
			for bx := 0; bx < w; bx += 4 {
				var al [8]int
				var ab uint64
				if t.Fmt == sqxDXT5 {
					al = dxtAlphas(int(d[o]), int(d[o+1]))
					for k := 0; k < 6; k++ {
						ab |= uint64(d[o+2+k]) << (8 * k)
					}
					o += 8
				}
				c0, c1, bits := le.Uint16(d[o:]), le.Uint16(d[o+2:]), le.Uint32(d[o+4:])
				o += 8
				p := dxtColours(c0, c1, t.Fmt == sqxDXT5 || c0 > c1)
				for i := 0; i < 16; i++ {
					x, y := bx+i%4, by+i/4
					if x >= w || y >= h {
						continue
					}
					c := p[bits>>(2*i)&3]
					if t.Fmt == sqxDXT5 {
						c[3] = al[ab>>(3*i)&7]
					}
					q := im.PixOffset(x, y)
					for k := 0; k < 4; k++ {
						im.Pix[q+k] = byte(c[k])
					}
				}
			}
		}
	}
	return im
}

func (t *Sqx) store(level int, im *image.NRGBA) {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	d := t.data[t.offs[level]:]
	switch t.Fmt {
	case sqxBGRA, sqxBGRX:
		for i := 0; i < w*h; i++ {
			d[4*i], d[4*i+1], d[4*i+2], d[4*i+3] = im.Pix[4*i+2], im.Pix[4*i+1], im.Pix[4*i], im.Pix[4*i+3]
		}
	case sqxPal: // keep the palette and match colours to it
		pal := t.data[t.pal : t.pal+1024]
		cache := map[[4]byte]byte{}
		for i := 0; i < w*h; i++ {
			c := [4]byte(im.Pix[4*i : 4*i+4])
			v, ok := cache[c]
			if !ok {
				best := math.MaxInt
				for k := 0; k < 256; k++ {
					q := pal[4*k:]
					a, b := int(c[3]), int(q[3])
					e := 3 * (a - b) * (a - b) * 255
					for j, ch := range [3]byte{q[2], q[1], q[0]} {
						x := (int(c[j])*a - int(ch)*b) / 16
						e += x * x
					}
					if e < best {
						best, v = e, byte(k)
					}
				}
				cache[c] = v
			}
			d[i] = v
		}
	default:
		o := 0
		for by := 0; by < h; by += 4 {
			for bx := 0; bx < w; bx += 4 {
				var px [16][4]int
				for i := range px {
					q := im.PixOffset(min(bx+i%4, w-1), min(by+i/4, h-1))
					for k := 0; k < 4; k++ {
						px[i][k] = int(im.Pix[q+k])
					}
				}
				if t.Fmt == sqxDXT5 {
					encAlpha(d[o:], &px)
					o += 8
				}
				encColour(d[o:], &px, t.Fmt == sqxDXT1)
				o += 8
			}
		}
	}
}

func encAlpha(d []byte, px *[16][4]int) {
	a0, a1 := 0, 255
	for _, p := range px {
		a0, a1 = max(a0, p[3]), min(a1, p[3])
	}
	d[0], d[1] = byte(a0), byte(a1)
	var bits uint64
	if a0 != a1 {
		pal := dxtAlphas(a0, a1)
		for i, p := range px {
			best, at := 1<<30, 0
			for k, v := range pal {
				if e := (v - p[3]) * (v - p[3]); e < best {
					best, at = e, k
				}
			}
			bits |= uint64(at) << (3 * i)
		}
	}
	for k := 0; k < 6; k++ {
		d[2+k] = byte(bits >> (8 * k))
	}
}

func encColour(d []byte, px *[16][4]int, dxt1 bool) {
	lo, hi := [3]int{255, 255, 255}, [3]int{}
	clear, any := false, false
	for _, p := range px {
		if dxt1 && p[3] < 128 {
			clear = true
			continue
		}
		any = true
		for k := 0; k < 3; k++ {
			lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
		}
	}
	if !any {
		lo = [3]int{}
	}
	// Pick the diagonal of the colour box that follows the pixels.
	var cov [3]int
	for _, p := range px {
		if dxt1 && p[3] < 128 {
			continue
		}
		g := 2*p[1] - lo[1] - hi[1]
		for k := 0; k < 3; k++ {
			cov[k] += g * (2*p[k] - lo[k] - hi[k])
		}
	}
	for k := range lo {
		in := (hi[k] - lo[k]) / 16
		lo[k] += in
		hi[k] -= in
	}
	for _, k := range [2]int{0, 2} {
		if cov[k] < 0 {
			lo[k], hi[k] = hi[k], lo[k]
		}
	}
	to := func(c [3]int) uint16 { return uint16(c[0]>>3<<11 | c[1]>>2<<5 | c[2]>>3) }
	c0, c1 := to(hi), to(lo)
	if clear == (c0 > c1) { // four colours need c0 > c1, transparency c0 <= c1
		c0, c1 = c1, c0
	}
	pal := dxtColours(c0, c1, !dxt1 || c0 > c1)
	n := 4
	if dxt1 && c0 <= c1 {
		n = 3
	}
	var bits uint32
	for i, p := range px {
		at := 0
		if dxt1 && p[3] < 128 {
			at = 3
		} else {
			best := 1 << 30
			for k := 0; k < n; k++ {
				e := 0
				for j := 0; j < 3; j++ {
					e += (pal[k][j] - p[j]) * (pal[k][j] - p[j])
				}
				if e < best {
					best, at = e, k
				}
			}
		}
		bits |= uint32(at) << (2 * i)
	}
	binary.LittleEndian.PutUint16(d, c0)
	binary.LittleEndian.PutUint16(d[2:], c1)
	binary.LittleEndian.PutUint32(d[4:], bits)
}

func halve(a *image.NRGBA) *image.NRGBA {
	w, h := a.Rect.Dx(), a.Rect.Dy()
	b := image.NewNRGBA(image.Rect(0, 0, max(1, w/2), max(1, h/2)))
	for y := 0; y < b.Rect.Dy(); y++ {
		for x := 0; x < b.Rect.Dx(); x++ {
			var s [4]int
			for i := 0; i < 4; i++ {
				q := a.PixOffset(min(2*x+i%2, w-1), min(2*y+i/2, h-1))
				al := int(a.Pix[q+3])
				for k := 0; k < 3; k++ {
					s[k] += int(a.Pix[q+k]) * al
				}
				s[3] += al
			}
			q := b.PixOffset(x, y)
			if s[3] > 0 {
				for k := 0; k < 3; k++ {
					b.Pix[q+k] = byte((s[k] + s[3]/2) / s[3])
				}
			}
			b.Pix[q+3] = byte((s[3] + 2) / 4)
		}
	}
	return b
}

func readPNG(b []byte) (*image.NRGBA, error) {
	c, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("this is not a PNG picture")
	}
	if c.Width > 8192 || c.Height > 8192 {
		return nil, errors.New("the picture is too large")
	}
	src, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) && n.Stride == 4*n.Rect.Dx() {
		return n, nil
	}
	r := src.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		for x := 0; x < r.Dx(); x++ {
			out.Set(x, y, src.At(r.Min.X+x, r.Min.Y+y))
		}
	}
	return out, nil
}

func pngOf(t *Sqx) ([]byte, error) {
	var b bytes.Buffer
	err := png.Encode(&b, t.image(0))
	return b.Bytes(), err
}
