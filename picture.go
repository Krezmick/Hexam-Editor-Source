package main

// Pictures for textures: PNG and DDS files of any size.
//
// The game takes size and format of a texture from the texture itself, so a
// new one can be larger. Three rules hold: sides are powers of two, a picture
// for a menu keeps its size, because menus are laid out by it, and textures
// with 256 colours become full colour when the new picture has other colours.
// The game turns those into full colour anyway.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"math/bits"
	"strings"
)

func isDDS(b []byte) bool     { return bytes.HasPrefix(b, []byte("DDS ")) }
func isPicture(b []byte) bool { return bytes.HasPrefix(b, []byte("\x89PNG")) || isDDS(b) }

func isMenuPicture(name string) bool {
	l := strings.ToLower(name)
	return strings.HasPrefix(l, "sui_") || strings.HasPrefix(l, "sfe_") || strings.HasPrefix(l, "smap_") || strings.HasPrefix(l, "loading") || strings.HasPrefix(l, "startup")
}

func readPicture(b []byte) (*image.NRGBA, error) {
	if isDDS(b) {
		return readDDS(b)
	}
	return readPNG(b)
}

const (
	dxt1 = 0x31545844
	dxt3 = 0x33545844
	dxt5 = 0x35545844
)

func readDDS(b []byte) (*image.NRGBA, error) {
	if len(b) < 128 {
		return nil, errors.New("this DDS file is incomplete")
	}
	u := func(o int) int { return int(binary.LittleEndian.Uint32(b[o:])) }
	h, w, flags, cc := u(12), u(16), u(80), u(84)
	if w < 1 || h < 1 || w > 8192 || h > 8192 {
		return nil, errors.New("the picture is too large")
	}
	d := b[128:]
	short := errors.New("this DDS file is incomplete")
	if flags&4 != 0 {
		t := &Sqx{W: w, H: h, Mips: 1, offs: []int{0}, data: d}
		switch cc {
		case dxt1:
			t.Fmt = sqxDXT1
		case dxt3, dxt5:
			t.Fmt = sqxDXT5
		default:
			return nil, fmt.Errorf("this DDS file uses the format %q. Save it as DXT1, DXT3, DXT5 or 32 bits", string(b[84:88]))
		}
		if len(d) < sqxLevel(t.Fmt, w, h) {
			return nil, short
		}
		im := t.image(0)
		if cc == dxt3 { // four bits of alpha for each pixel, in place of the ramp
			for i := 0; i < w*h; i++ {
				x, y := i%w, i/w
				o := (y/4*((w+3)/4) + x/4) * 16
				k := y%4*4 + x%4
				im.Pix[4*i+3] = d[o+k/2] >> (k & 1 * 4) & 15 * 17
			}
		}
		return im, nil
	}
	n := u(88) / 8
	if flags&0x40 == 0 || n != 3 && n != 4 {
		return nil, errors.New("this DDS file has no colours that can be read. Save it as DXT1, DXT5 or 32 bits")
	}
	pitch := w * n
	if len(d) < pitch*h {
		return nil, short
	}
	var at [4]int
	for k := range at {
		m := uint32(u(92 + 4*k))
		if at[k] = bits.TrailingZeros32(m) / 8; m == 0 {
			at[k] = -1
		} else if m>>(8*at[k]) != 255 {
			return nil, errors.New("this DDS file does not have 8 bits for each colour")
		}
	}
	if flags&1 == 0 {
		at[3] = -1
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		for k, a := range at {
			if im.Pix[4*i+k] = 255; a >= 0 {
				im.Pix[4*i+k] = d[i*n+a]
			} else if k < 3 {
				im.Pix[4*i+k] = 0
			}
		}
	}
	return im, nil
}

// blank is a texture without contents, of any size.
func blank(f, w, h, mips int) *Sqx {
	t := &Sqx{Fmt: f, W: w, H: h, Mips: mips}
	o := 0
	for i := 0; i < mips; i++ {
		t.offs = append(t.offs, o)
		o += sqxLevel(f, max(1, w>>i), max(1, h>>i))
	}
	t.pal, t.data = o, make([]byte, o)
	return t
}

func (t *Sqx) fill(im *image.NRGBA) {
	for i := 0; i < t.Mips; i++ {
		if i > 0 {
			im = halve(im)
		}
		t.store(i, im)
	}
}

// file adds what follows the pixels in a texture of the game.
func (t *Sqx) file() []byte {
	b := append([]byte{}, t.data...)
	b = append(b, make([]byte, (bafAlign-(len(b)+4)%bafAlign)%bafAlign)...)
	return binary.LittleEndian.AppendUint32(b, uint32(0x23|t.Fmt<<8|t.Mips<<16|bits.Len(uint(t.W)-1)<<20|bits.Len(uint(t.H)-1)<<24))
}

// dds writes the pixels with the header other programs know.
func (t *Sqx) dds() []byte {
	b := make([]byte, 128)
	p := func(o int, v uint32) { binary.LittleEndian.PutUint32(b[o:], v) }
	copy(b, "DDS ")
	p(4, 124)
	p(8, 0x1007|0x20000)
	p(12, uint32(t.H))
	p(16, uint32(t.W))
	p(28, uint32(t.Mips))
	p(76, 32)
	p(108, 0x1000|0x400008)
	switch t.Fmt {
	case sqxDXT1, sqxDXT5:
		p(8, 0x1007|0x20000|0x80000)
		p(20, uint32(sqxLevel(t.Fmt, t.W, t.H)))
		p(80, 4)
		if p(84, dxt1); t.Fmt == sqxDXT5 {
			p(84, dxt5)
		}
		return append(b, t.data[:t.end()]...)
	}
	p(8, 0x1007|0x20000|8)
	p(20, uint32(t.W*4))
	p(80, 0x41)
	p(88, 32)
	for k, m := range []uint32{0xff0000, 0xff00, 0xff, 0xff000000} {
		p(92+4*k, m)
	}
	for i := 0; i < t.Mips; i++ {
		im := t.image(i)
		x := blank(sqxBGRA, im.Rect.Dx(), im.Rect.Dy(), 1)
		x.store(0, im)
		b = append(b, x.data...)
	}
	return b
}

func (t *Sqx) end() int {
	i := t.Mips - 1
	return t.offs[i] + sqxLevel(t.Fmt, max(1, t.W>>i), max(1, t.H>>i))
}

func power(n int) int { // the next power of two, or the one before if it is much nearer
	up := 1 << bits.Len(uint(n-1))
	if n-up/2 < (up-n)/2 {
		up /= 2
	}
	return min(max(up, 1), 4096)
}

// replaceSqx returns the texture with a new picture.
func replaceSqx(orig, pic []byte, keepSize bool) ([]byte, error) {
	t, err := openSqx(orig)
	if err != nil {
		return nil, err
	}
	im, err := readPicture(pic)
	if err != nil {
		return nil, err
	}
	w, h, mips := im.Rect.Dx(), im.Rect.Dy(), t.Mips
	if w == t.W && h == t.H && bytes.Equal(im.Pix, t.image(0).Pix) {
		return orig, nil
	}
	if keepSize {
		w, h = t.W, t.H
	}
	w, h = power(w), power(h)
	im = resize(im, w, h)
	f := t.Fmt
	if f == sqxPal && !t.inPalette(im) {
		f = sqxBGRA
	}
	if w == t.W && h == t.H && f == t.Fmt {
		t.fill(im)
		return t.data, nil
	}
	if f == sqxPal {
		f = sqxBGRA
	}
	if mips > 1 { // as small at the end as before
		mips = min(max(1, mips+bits.Len(uint(max(w, h)))-bits.Len(uint(max(t.W, t.H)))), bits.Len(uint(max(w, h))), 15)
	}
	n := blank(f, w, h, mips)
	n.fill(im)
	return n.file(), nil
}

func (t *Sqx) inPalette(im *image.NRGBA) bool {
	have := map[[4]byte]bool{}
	for k := 0; k < 256; k++ {
		q := t.data[t.pal+4*k:]
		have[[4]byte{q[2], q[1], q[0], q[3]}] = true
	}
	for i := 0; i < len(im.Pix); i += 4 {
		if !have[[4]byte(im.Pix[i:i+4])] {
			return false
		}
	}
	return true
}

// resize averages when it makes a picture smaller and blends when larger.
func resize(a *image.NRGBA, w, h int) *image.NRGBA {
	if a.Rect.Dx() == w && a.Rect.Dy() == h {
		return a
	}
	type part struct {
		at int
		by float32
	}
	weights := func(from, to int) [][]part {
		out := make([][]part, to)
		s := float64(from) / float64(to)
		for i := range out {
			mid, r := (float64(i)+.5)*s, max(s, 1)
			sum := float32(0)
			for k := int(mid - r); k <= int(mid+r); k++ {
				d := 1 - max(mid-float64(k)-.5, float64(k)+.5-mid)/r
				if d <= 0 {
					continue
				}
				out[i] = append(out[i], part{min(max(k, 0), from-1), float32(d)})
				sum += float32(d)
			}
			for k := range out[i] {
				out[i][k].by /= sum
			}
		}
		return out
	}
	aw, ah := a.Rect.Dx(), a.Rect.Dy()
	xs, ys := weights(aw, w), weights(ah, h)
	mid := make([]float32, w*ah*4) // colours times alpha
	for y := 0; y < ah; y++ {
		for x, ps := range xs {
			o := (y*w + x) * 4
			for _, p := range ps {
				q := a.Pix[a.PixOffset(p.at, y):]
				al := float32(q[3]) * p.by
				mid[o] += float32(q[0]) * al
				mid[o+1] += float32(q[1]) * al
				mid[o+2] += float32(q[2]) * al
				mid[o+3] += al
			}
		}
	}
	b := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y, ps := range ys {
		for x := 0; x < w; x++ {
			var c [4]float32
			for _, p := range ps {
				q := mid[(p.at*w+x)*4:]
				for k := range c {
					c[k] += q[k] * p.by
				}
			}
			o := b.PixOffset(x, y)
			if c[3] > 0 {
				for k := 0; k < 3; k++ {
					b.Pix[o+k] = byte(min(c[k]/c[3]+.5, 255))
				}
			}
			b.Pix[o+3] = byte(min(c[3]+.5, 255))
		}
	}
	return b
}

// texKey stands for the pixels of a texture as the game gives them to
// Direct3D. runtime/d3d9.c makes the same sum.
type texKey struct{ A, B, Size uint32 }

func (t *Sqx) key() texKey { return t.keyAt(0) }

// keys are those with fewer pixels too: the game leaves out the largest ones
// when its textures are set to a lower quality.
func (t *Sqx) keys() []texKey {
	l := []texKey{t.key()}
	for i := 1; i < min(t.Mips, 4) && max(t.W, t.H)>>i >= 32; i++ {
		l = append(l, t.keyAt(i))
	}
	return l
}

func (t *Sqx) keyAt(level int) texKey {
	w, h := max(1, t.W>>level), max(1, t.H>>level)
	d := t.data[t.offs[level]:][:sqxLevel(t.Fmt, w, h)]
	or := uint32(0)
	switch t.Fmt {
	case sqxPal: // reaches Direct3D in full colour
		p := make([]byte, 0, 4*len(d))
		for _, c := range d {
			p = append(p, t.data[t.pal+4*int(c):t.pal+4*int(c)+4]...)
		}
		d, or = p, 0xff000000
	case sqxBGRA, sqxBGRX:
		or = 0xff000000
	}
	a, b := uint32(2166136261), uint32(0)
	for i := 0; i+4 <= len(d); i += 4 {
		v := binary.LittleEndian.Uint32(d[i:]) | or
		a = (a ^ v) * 16777619
		b = (b + v) * 2654435761
		b ^= b >> 15
	}
	return texKey{a, b, uint32(w | h<<16)}
}
