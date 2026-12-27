package main

// Changing the shape of the game's models: parts made larger or moved, or a
// whole new shape from another program. What the game needs besides the shape
// (materials, skeleton, faces that move) stays as it was: every new corner
// takes that over from the old one that is closest to it.

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// corner is one corner of a body as it can be worked on.
type corner struct {
	p, n   [3]float32
	uv     [2]float32
	joint  [4]uint16
	weight [4]byte
}

// shapeRun is what is drawn with one material in one go: all its corners can
// only hang on the joints of its part.
type shapeRun struct {
	mat         int // of the whole model
	part        *shapePart
	first, size int // corners in the part
	tris        [][3]int
	run         []uint32
	index       []int // the triangles as they are in the file
}

type shapePart struct {
	corners []corner
	streams [][]byte // the corners as they are in the file, for each stream
	sizes   []int
	format  uint32
	joints  []uint32
	uses    uint32
	runs    []*shapeRun
	at      int // where its numbers are in the first section
	bound   bool
	stream  int
}

type shape struct {
	d      []byte
	secs   []homSec
	skin   int
	joints int
	rest   []float32
	mats   int
	parts  []*shapePart
}

func openShape(d []byte) (s *shape, err error) {
	defer homGuard(&err)
	secs, err := homIndex(d, len(d))
	if err != nil {
		return nil, err
	}
	s = &shape{d: d, secs: secs, skin: skinAt(d, secs)}
	if s.skin < 0 {
		return nil, errors.New("this model has only animations and no body")
	}
	h := readSkin(d, secs)
	s.joints, s.rest, s.mats = h.joints, h.rest, h.mats
	b, err := parseSkin(d)
	if err != nil {
		return nil, err
	}
	var corners, faces []*cursor
	for _, x := range homFind(secs, 1) {
		corners = append(corners, &cursor{d[:x.off+x.size], x.off})
	}
	for _, x := range homFind(secs, 0x20) {
		faces = append(faces, &cursor{d[:x.off+x.size], x.off})
	}
	fl := func(l []byte, i int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(l[4*i:])) }
	done := 0
	for _, p := range h.pieces {
		v, x := corners[p.stream], faces[p.stream]
		for _, q := range p.parts {
			z := &shapePart{format: p.formats[0][1], joints: q.joints, uses: q.uses, at: q.at, bound: p.bound, stream: p.stream}
			for i := done; i < done+q.corners; i++ {
				c := corner{p: [3]float32{fl(b.Place, 3*i), fl(b.Place, 3*i+1), fl(b.Place, 3*i+2)}, n: [3]float32{fl(b.Normal, 3*i), fl(b.Normal, 3*i+1), fl(b.Normal, 3*i+2)},
					uv: [2]float32{fl(b.Map, 2*i), fl(b.Map, 2*i+1)}}
				for k := range c.joint {
					c.joint[k], c.weight[k] = binary.LittleEndian.Uint16(b.Joint[8*i+2*k:]), b.Weight[4*i+k]
				}
				z.corners = append(z.corners, c)
			}
			done += q.corners
			for _, f := range p.formats {
				size := cornerSize(f[1])
				for n := f[0]; n > 0; n-- {
					v.room(q.corners, size)
					z.streams, z.sizes = append(z.streams, d[v.at:v.at+size*q.corners]), append(z.sizes, size)
					v.at += size * q.corners
				}
			}
			v.align(4)
			index := make([]int, q.faces)
			for i := range index {
				index[i] = int(x.h())
			}
			for _, r := range q.runs {
				mat := -1
				if int(r[4]) < len(p.mats) {
					mat = int(p.mats[r[4]])
				}
				z.runs = append(z.runs, &shapeRun{mat: mat, part: z, first: int(r[2]), size: int(r[1]), tris: trisOf(index[r[6]:r[6]+r[3]], r[0]&0x40 != 0), run: r, index: index[r[6] : r[6]+r[3]]})
			}
			s.parts = append(s.parts, z)
		}
	}
	return s, nil
}

func trisOf(l []int, list bool) (out [][3]int) {
	add := func(i, j, k int) {
		if i != j && j != k && i != k {
			out = append(out, [3]int{i, j, k})
		}
	}
	if list {
		for ; len(l) >= 3; l = l[3:] {
			add(l[0], l[1], l[2])
		}
		return
	}
	for i := 0; i+2 < len(l); i++ {
		if i&1 == 0 {
			add(l[i], l[i+1], l[i+2])
		} else {
			add(l[i+1], l[i], l[i+2])
		}
	}
	return
}

// strip lays triangles in one row, each sharing two corners with the last
// where that can be, as the game has them. Its own way round is kept.
func strip(tris [][3]int) (out []uint16) {
	type edge [2]int
	by := map[edge][]int{}
	for i, t := range tris {
		for k := 0; k < 3; k++ {
			e := edge{t[k], t[(k+1)%3]}
			by[e] = append(by[e], i)
		}
	}
	used := make([]bool, len(tris))
	next := func(a, b int) (int, int) { // the triangle with the side a, b in that order, and its third corner
		for _, i := range by[edge{a, b}] {
			if !used[i] {
				t := tris[i]
				return i, t[0] + t[1] + t[2] - a - b
			}
		}
		return -1, 0
	}
	row := func(t [3]int) (l []int, in []int) {
		l = []int{t[0], t[1], t[2]}
		for {
			n := len(l)
			a, b := l[n-2], l[n-1]
			if n&1 == 1 { // an odd one is turned round when it is drawn
				a, b = b, a
			}
			i, c := next(a, b)
			if i < 0 {
				return
			}
			used[i] = true
			in = append(in, i)
			l = append(l, c)
		}
	}
	for i, t := range tris {
		if used[i] {
			continue
		}
		used[i] = true
		var best, bestIn []int
		for k := 0; k < 3; k++ {
			l, in := row([3]int{t[k], t[(k+1)%3], t[(k+2)%3]})
			for _, j := range in {
				used[j] = false
			}
			if len(l) > len(best) {
				best, bestIn = l, in
			}
		}
		for _, j := range bestIn {
			used[j] = true
		}
		if len(out) > 0 { // joined to the row before with triangles that have no size
			out = append(out, out[len(out)-1], uint16(best[0]))
			if len(out)&1 == 1 {
				out = append(out, uint16(best[0]))
			}
		}
		for _, v := range best {
			out = append(out, uint16(v))
		}
	}
	return
}

func dist2(a, b [3]float32) float32 {
	x, y, z := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return x*x + y*y + z*z
}

// bytesOf writes a corner over the bytes of the one it comes from. What is the
// same stays exactly as it was.
func (z *shapePart) bytesOf(base int, c corner) (b []byte) {
	size, f, was := z.sizes[0], z.format, z.corners[base]
	b = append(b, z.streams[0][size*base:size*(base+1)]...)
	put := func(at int, v float32) { binary.LittleEndian.PutUint32(b[at:], math.Float32bits(v)) }
	if c.p != was.p {
		for k, v := range c.p {
			put(4*k, v)
		}
	}
	at := 12
	for i := f >> 4 & 7; i > 0; i-- {
		n := 4
		switch {
		case f&0x80 != 0:
			if n = 12; c.n != was.n {
				for k, v := range c.n {
					put(at+4*k, v)
				}
			}
		case f&0x800000 != 0:
			if n = 3; c.n != was.n {
				for k, v := range c.n {
					b[at+k] = byte(math.Round(float64(min(max(v, -1), 1)+1) * 127.5))
				}
			}
		case c.n != was.n:
			q := func(v float32, by float64) uint32 { return uint32(int32(math.Round(float64(min(max(v, -1), 1)) * by))) }
			binary.LittleEndian.PutUint32(b[at:], q(c.n[0], 1023)&0x7ff|q(c.n[1], 1023)&0x7ff<<11|q(c.n[2], 511)<<22)
		}
		at += n
	}
	if f&0x80000 != 0 {
		at += 3 * int(f>>8&3)
	} else {
		at += 4 * int(f>>8&3)
	}
	for i := uint32(0); i < f>>12&7; i++ {
		short := f&0x8000 != 0
		if i == 0 && c.uv != was.uv {
			for k, v := range c.uv {
				if short {
					binary.LittleEndian.PutUint16(b[at+2*k:], uint16(int16(min(max(math.Round(float64(v)*2048), -32768), 32767))))
				} else {
					put(at+4*k, v)
				}
			}
		}
		if at += 8; short {
			at -= 4
		}
	}
	nj, nw := int(f>>20&7), int(f>>16&7)
	if z.uses>>31 != 0 || nj == 0 || nw == 0 || c.joint == was.joint && c.weight == was.weight {
		return
	}
	for k := 0; k < nj; k++ {
		b[at+k] = 0
	}
	for k := 0; k < nw; k++ {
		b[at+nj+k] = 0
	}
	for k := 0; k < min(nj, nw, 4); k++ {
		if c.weight[k] == 0 {
			continue
		}
		for i, j := range z.joints {
			if j == uint32(c.joint[k]) {
				b[at+k], b[at+nj+k] = byte(i), c.weight[k]
				break
			}
		}
	}
	return
}

// hang makes the joints of a corner fit what its part has room for.
func (z *shapePart) hang(c *corner, base corner) {
	room := min(int(z.format>>20&7), int(z.format>>16&7), 4)
	if z.uses>>31 != 0 || room == 0 {
		c.joint, c.weight = base.joint, base.weight
		return
	}
	type one struct {
		j uint16
		w int
	}
	var l []one
	for k, w := range c.weight {
		for _, j := range z.joints {
			if w > 0 && j == uint32(c.joint[k]) {
				l = append(l, one{c.joint[k], int(w)})
				break
			}
		}
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].w > l[j].w })
	l = l[:min(len(l), room)]
	sum := 0
	for _, x := range l {
		sum += x.w
	}
	if sum == 0 {
		c.joint, c.weight = base.joint, base.weight
		return
	}
	c.joint, c.weight = [4]uint16{}, [4]byte{}
	left := 255
	for i := len(l) - 1; i >= 0; i-- {
		w := (l[i].w*255 + sum/2) / sum
		if i == 0 {
			w = left
		}
		w = min(w, left)
		c.joint[i], c.weight[i] = l[i].j, byte(w)
		left -= w
	}
}

// shaped is a new shape for a run: its corners, each with the old one it takes
// the rest from, and its triangles.
type shaped struct {
	corners []corner
	base    []int
	tris    [][3]int
}

// build writes the model again. Runs that are not in the list stay the same.
func (s *shape) build(change map[*shapeRun]*shaped) ([]byte, error) {
	head := append([]byte(nil), s.d[s.secs[0].off:s.secs[0].off+s.secs[0].size]...)
	put := func(at int, v int) { binary.LittleEndian.PutUint32(head[at-s.secs[0].off:], uint32(v)) }
	points, tris := map[int][]byte{}, map[int][]byte{}
	allCorners, allTris := 0, 0
	low, high, wasLow, wasHigh := none3, none3n, none3, none3n
	grow := func(low, high *[3]float32, p [3]float32) {
		for k, v := range p {
			low[k], high[k] = min(low[k], v), max(high[k], v)
		}
	}
	for _, z := range s.parts {
		streams := make([][]byte, len(z.streams))
		var index []uint16
		corners := 0
		for ri, r := range z.runs {
			n := change[r]
			first := corners
			if n == nil {
				n = &shaped{tris: r.tris}
				for i := r.first; i < r.first+r.size && i < len(z.corners); i++ {
					n.corners, n.base = append(n.corners, z.corners[i]), append(n.base, i)
				}
				for _, t := range r.tris {
					for _, v := range t {
						if v < r.first || v >= r.first+r.size {
							return nil, errors.New("this model shares points between its materials, which is not known yet")
						}
					}
				}
				first -= r.first // the triangles count from the beginning of the part
			}
			if len(n.corners) == 0 { // the game wants something in every place: a triangle of no size
				n = &shaped{corners: []corner{z.corners[r.first]}, base: []int{r.first}}
				first = corners
			}
			if len(change) > 0 && z.bound && change[r] != nil && len(n.corners) != r.size {
				return nil, errors.New("this model keeps something more for each point, so points can be moved, but not added or taken away")
			}
			for i, c := range n.corners {
				streams[0] = append(streams[0], z.bytesOf(n.base[i], c)...)
				for k := 1; k < len(streams); k++ {
					streams[k] = append(streams[k], z.streams[k][z.sizes[k]*n.base[i]:z.sizes[k]*(n.base[i]+1)]...)
				}
				grow(&low, &high, c.p)
			}
			for i := r.first; i < r.first+r.size && i < len(z.corners); i++ {
				grow(&wasLow, &wasHigh, z.corners[i].p)
			}
			from := len(index)
			var t [][3]int
			for _, x := range n.tris {
				t = append(t, [3]int{x[0] + first, x[1] + first, x[2] + first})
			}
			if corners == r.first && len(n.corners) == r.size && slices.Equal(t, r.tris) { // only points moved
				for _, v := range r.index {
					index = append(index, uint16(v))
				}
			} else if len(t) == 0 {
				index = append(index, uint16(corners), uint16(corners), uint16(corners))
			} else if r.run[0]&0x40 != 0 {
				for _, x := range t {
					index = append(index, uint16(x[0]), uint16(x[1]), uint16(x[2]))
				}
			} else {
				index = append(index, strip(t)...)
			}
			at := z.at + 24 + 28*ri
			put(at+4, len(n.corners))
			put(at+8, corners)
			put(at+12, len(index)-from)
			put(at+24, from)
			corners += len(n.corners)
			allTris += len(t)
		}
		if corners > 65535 {
			return nil, fmt.Errorf("too many points hang on one group of bones: %d, and the game can have 65535", corners)
		}
		allCorners += corners
		put(z.at+12, corners)
		put(z.at+16, len(index))
		for _, b := range streams {
			points[z.stream] = append(points[z.stream], b...)
		}
		for len(points[z.stream])&3 != 0 {
			points[z.stream] = append(points[z.stream], 0)
		}
		for _, i := range index {
			tris[z.stream] = binary.LittleEndian.AppendUint16(tris[z.stream], i)
		}
	}
	h := s.skin + 8
	put(h+16, allCorners)
	put(h+20, allTris)
	var mid, half [3]float32
	var far float32
	for k := 0; k < 3; k++ { // as much room around it as it had before
		a, b := &cursor{s.d, h + 40 + 4*k}, &cursor{s.d, h + 52 + 4*k}
		lo, hi := min(low[k], low[k]-(wasLow[k]-a.f())), max(high[k], high[k]+(b.f()-wasHigh[k]))
		mid[k], half[k] = (lo+hi)/2, (hi-lo)/2
		far += half[k] * half[k]
		put(h+40+4*k, int(math.Float32bits(lo)))
		put(h+52+4*k, int(math.Float32bits(hi)))
		put(h+64+4*k, int(math.Float32bits(mid[k])))
	}
	put(h+76, int(math.Float32bits(float32(math.Sqrt(float64(far))))))
	// all sections again, each on its own boundary
	var out []homPart
	np, nt := 0, 0
	end := 0
	for i, x := range s.secs {
		b := s.d[x.off : x.off+x.size]
		end = x.off + x.size
		switch {
		case i == 0:
			b = head
		case x.kind == 1:
			b = points[np]
			np++
		case x.kind == 0x20:
			b = tris[nt]
			nt++
		}
		if len(b) > 0xffffff {
			return nil, errors.New("the shape is too large: a model can have 16 MB of points")
		}
		out = append(out, homPart{x.kind, b})
	}
	return writeHom(s.d, end, out), nil
}

type homPart struct {
	kind uint32
	d    []byte
}

// writeHom puts a model together: the parts it has now, and what the old one
// has behind its last part, which ended there.
func writeHom(old []byte, end int, out []homPart) []byte {
	d := append([]byte(nil), old[:0x800]...)
	sum := uint32(0)
	for i, x := range out {
		for len(d)&0x7ff != 0 {
			d = append(d, 0xff)
		}
		binary.LittleEndian.PutUint32(d[16+4*i:], x.kind<<24|uint32(len(x.d)))
		for _, v := range x.d {
			sum += uint32(v)
		}
		d = append(d, x.d...)
	}
	binary.LittleEndian.PutUint32(d[8:], sum) // the sum of all bytes
	// Behind the last section is a list of what is in the file, on a boundary of
	// its own.
	tail := old[end:]
	for len(tail) > 0 && tail[0] == 0xff {
		tail = tail[1:]
	}
	if len(tail) > 0 {
		for len(d)&0x7ff != 0 {
			d = append(d, 0xff)
		}
		d = append(d, tail...)
	}
	return d
}

var none3, none3n = [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}, [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}

// --------------------------------------------------------- larger and moved

// jointList reads "12 14-20" or "all". The first is the one to grow from.
func jointList(s string, n int) (l []int, err error) {
	if strings.TrimSpace(s) == "all" {
		for i := 0; i < n; i++ {
			l = append(l, i)
		}
		return
	}
	for _, w := range strings.Fields(strings.ReplaceAll(s, ",", " ")) {
		a, b, many := strings.Cut(w, "-")
		if !many {
			b = a
		}
		from, e1 := strconv.Atoi(a)
		to, e2 := strconv.Atoi(b)
		if e1 != nil || e2 != nil || from < 0 || to < from || to >= n {
			return nil, fmt.Errorf("%s is no bone of this model, which has 0 to %d", w, n-1)
		}
		for ; from <= to; from++ {
			l = append(l, from)
		}
	}
	if len(l) == 0 {
		return nil, errors.New("the bones are missing, such as: size 12 13-20 = 1.3")
	}
	return
}

func three(v string, same bool) (out [3]float32, err error) {
	w := strings.Fields(strings.ReplaceAll(v, ",", " "))
	if same && len(w) == 1 {
		w = []string{w[0], w[0], w[0]}
	}
	if len(w) != 3 {
		return out, errors.New("this needs three numbers, for the width, height and depth")
	}
	for i := range out {
		f, err := strconv.ParseFloat(w[i], 32)
		if err != nil || math.IsNaN(f) || math.Abs(f) > 100 || same && f < .01 {
			return out, fmt.Errorf("%s is no usable number here", w[i])
		}
		out[i] = float32(f)
	}
	return
}

// bend changes the size or the place of what hangs on some joints.
func (s *shape) bend(what, list, val string) error {
	l, err := jointList(list, s.joints)
	if err != nil {
		return err
	}
	v, err := three(val, what == "size")
	if err != nil {
		return err
	}
	on := make([]bool, s.joints)
	for _, j := range l {
		on[j] = true
	}
	var mid [3]float32
	if strings.TrimSpace(list) != "all" {
		mid = (&skinHead{joints: s.joints, rest: s.rest}).bones()[l[0]]
	}
	for _, z := range s.parts {
		for i := range z.corners {
			c := &z.corners[i]
			var w float32
			for k, x := range c.weight {
				if x > 0 && on[c.joint[k]] {
					w += float32(x) / 255
				}
			}
			if w == 0 {
				continue
			}
			w = min(w, 1)
			if what == "move" {
				for k := range c.p {
					c.p[k] += w * v[k]
				}
				continue
			}
			for k := range c.p {
				c.p[k] += w * (v[k] - 1) * (c.p[k] - mid[k])
			}
			if v[0] != v[1] || v[1] != v[2] {
				for k := range c.n {
					c.n[k] *= 1 - w + w/v[k]
				}
				c.n = unit(c.n)
			}
		}
	}
	return nil
}

func unit(v [3]float32) [3]float32 {
	l := math.Sqrt(float64(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]))
	if !(l > 1e-9) {
		return [3]float32{0, 1, 0}
	}
	return [3]float32{float32(float64(v[0]) / l), float32(float64(v[1]) / l), float32(float64(v[2]) / l)}
}

// moved is the change that build needs after bend.
func (s *shape) moved(was *shape) map[*shapeRun]*shaped {
	out := map[*shapeRun]*shaped{}
	for pi, z := range s.parts {
		old := was.parts[pi]
		for ri, r := range z.runs {
			n := &shaped{}
			same := true
			for i := r.first; i < r.first+r.size && i < len(z.corners); i++ {
				n.corners, n.base = append(n.corners, z.corners[i]), append(n.base, i)
				same = same && z.corners[i] == old.corners[i]
			}
			for _, t := range r.tris {
				n.tris = append(n.tris, [3]int{t[0] - r.first, t[1] - r.first, t[2] - r.first})
			}
			if !same {
				out[old.runs[ri]] = n
			}
		}
	}
	return out
}

// ------------------------------------------------------------- a new shape

// fit lays the triangles of a new shape onto the runs of the model: those of
// the same material, where the joints are that they hang on.
func (s *shape) fit(in *glbShape) (map[*shapeRun]*shaped, []string, error) {
	var notes []string
	byMat := map[int][]*shapeRun{}
	var all []*shapeRun
	for _, z := range s.parts {
		for _, r := range z.runs {
			byMat[r.mat] = append(byMat[r.mat], r)
			all = append(all, r)
		}
	}
	largest := all[0]
	for _, r := range all {
		if len(r.tris) > len(largest.tris) {
			largest = r
		}
	}
	size := float32(0)
	for _, z := range s.parts {
		for _, c := range z.corners {
			size = max(size, dist2(c.p, [3]float32{}))
		}
	}
	size = float32(math.Sqrt(float64(size)))
	type grid map[[3]int32][]int
	cell := max(size/2000, 1e-6)
	at := func(p [3]float32) (k [3]int32) {
		for i, v := range p {
			k[i] = int32(math.Floor(float64(v / cell)))
		}
		return
	}
	grids := map[*shapeRun]grid{}
	for _, r := range all {
		g := grid{}
		for i := r.first; i < r.first+r.size && i < len(r.part.corners); i++ {
			k := at(r.part.corners[i].p)
			g[k] = append(g[k], i)
		}
		grids[r] = g
	}
	// near finds the old corner that a new one is, or comes closest to. One that
	// was moved is known by its place on the texture.
	near := func(r *shapeRun, c corner) (int, float32) {
		best, d := -1, float32(math.MaxFloat32)
		rate := func(i int) {
			o := r.part.corners[i]
			u, v := o.uv[0]-c.uv[0], o.uv[1]-c.uv[1]
			n := dist2(o.n, c.n)
			if x := dist2(o.p, c.p) + (u*u+v*v)*size*size*.01 + n*size*size*1e-6; x < d {
				best, d = i, x
			}
		}
		k := at(c.p)
		for x := int32(-1); x < 2; x++ {
			for y := int32(-1); y < 2; y++ {
				for z := int32(-1); z < 2; z++ {
					for _, i := range grids[r][[3]int32{k[0] + x, k[1] + y, k[2] + z}] {
						rate(i)
					}
				}
			}
		}
		if best < 0 || d > cell*cell {
			for i := r.first; i < r.first+r.size && i < len(r.part.corners); i++ {
				rate(i)
			}
		}
		return best, d
	}
	out := map[*shapeRun]*shaped{}
	for _, r := range all {
		out[r] = &shaped{}
	}
	index := map[*shapeRun]map[corner]int{}
	lost := map[string]bool{}
	loose := 0
	for _, m := range in.meshes {
		can := byMat[m.mat]
		if len(can) == 0 {
			lost[m.name] = true
			can = []*shapeRun{largest}
		}
		var hangs [][4]uint16 // to ask each question once
		_ = hangs
		for t := 0; t+2 < len(m.index); t += 3 {
			var c [3]corner
			for k := range c {
				c[k] = m.corners[m.index[t+k]]
			}
			if c[0].p == c[1].p || c[1].p == c[2].p || c[0].p == c[2].p {
				continue
			}
			r := can[0]
			if len(can) > 1 {
				bad := float32(math.MaxFloat32)
				for _, x := range can {
					miss := 0
					if m.skinned {
						for _, v := range c {
							for k, w := range v.weight {
								if w > 0 && !x.part.has(v.joint[k]) {
									miss += int(w)
								}
							}
						}
					}
					_, far := near(x, c[0])
					if v := float32(miss)*size + far; v < bad {
						r, bad = x, v
					}
				}
			}
			var tri [3]int
			n := out[r]
			if index[r] == nil {
				index[r] = map[corner]int{}
			}
			for k, v := range c {
				b, _ := near(r, v)
				old := r.part.corners[b]
				if !m.skinned {
					v.joint, v.weight = old.joint, old.weight
				} else {
					was := v.weight
					r.part.hang(&v, old)
					if v.weight == old.weight && v.joint == old.joint && was != v.weight {
						loose++
					}
				}
				if sameCorner(v, old, size) {
					v = old
				}
				i, in := index[r][v]
				if !in {
					i = len(n.corners)
					n.corners, n.base = append(n.corners, v), append(n.base, b)
					index[r][v] = i
				}
				tri[k] = i
			}
			if tri[0] != tri[1] && tri[1] != tri[2] && tri[0] != tri[2] {
				n.tris = append(n.tris, tri)
			}
		}
	}
	for n := range lost {
		notes = append(notes, fmt.Sprintf("the material %q is not one of this model, so its part gets the material of the largest part", n))
	}
	sort.Strings(notes)
	count := 0
	for _, r := range all {
		count += len(out[r].tris)
	}
	if count == 0 {
		return nil, nil, errors.New("there are no triangles in this file")
	}
	return out, notes, nil
}

func (z *shapePart) has(j uint16) bool {
	for _, x := range z.joints {
		if x == uint32(j) {
			return true
		}
	}
	return false
}

// sameCorner says whether a corner only went through another program.
func sameCorner(a, b corner, size float32) bool {
	if dist2(a.p, b.p) > size*size*1e-10 || dist2(a.n, b.n) > 4e-4 {
		return false
	}
	for k := range a.uv {
		if v := a.uv[k] - b.uv[k]; v > 3e-4 || v < -3e-4 {
			return false
		}
	}
	sum := map[uint16]int{}
	for k := range a.weight {
		if a.weight[k] > 0 {
			sum[a.joint[k]] += int(a.weight[k])
		}
		if b.weight[k] > 0 {
			sum[b.joint[k]] -= int(b.weight[k])
		}
	}
	for _, v := range sum {
		if v > 3 || v < -3 {
			return false
		}
	}
	return true
}

// ------------------------------------------------------------ in the mods

// modelOp says whether a line of a [model] section can be used.
func modelOp(key, op string) error {
	what, list, _ := strings.Cut(key, " ")
	switch {
	case op != "=":
	case (key == "from" || key == "like"), (what == "size" || what == "move") && strings.TrimSpace(list) != "":
		return nil
	}
	return errors.New("a line in a [model] section is: like = OTHER.hom, from = models/x.glb, size BONES = 1.3, or move BONES = 0 0.1 0")
}

// remodel does what a [model] section says to a model.
func (g *Game) remodel(d []byte, ops []*Op, files map[string][]byte) (out []byte, notes []string, err error) {
	for _, want := range []string{"like", "from", ""} { // in this order, wherever they are
		var s, was *shape
		for _, o := range ops {
			what, list, _ := strings.Cut(o.Path, " ")
			if o.note || want != "" && o.Path != want || want == "" && (o.Path == "like" || o.Path == "from") {
				continue
			}
			switch what {
			case "like":
				h, err := entryHash(o.Val)
				if err != nil {
					return nil, nil, err
				}
				b, err := g.entry(h)
				if err != nil {
					return nil, nil, fmt.Errorf("the game has no model %s", o.Val)
				}
				x, err := openShape(b)
				if err != nil {
					return nil, nil, fmt.Errorf("%s: %w", o.Val, err)
				}
				if y, err := openShape(d); err == nil && x.joints != y.joints {
					notes = append(notes, fmt.Sprintf("%s has %d bones and this model %d, so it may not move as it should", o.Val, x.joints, y.joints))
				}
				d = b
			case "from":
				b := files[o.Val]
				if b == nil {
					return nil, nil, fmt.Errorf("the mod does not contain %s", o.Val)
				}
				in, err := readGLB(b)
				if err != nil {
					return nil, nil, err
				}
				x, err := openShape(d)
				if err != nil {
					return nil, nil, err
				}
				change, more, err := x.fit(in)
				if err != nil {
					return nil, nil, err
				}
				if d, err = x.build(change); err != nil {
					return nil, nil, err
				}
				notes = append(notes, more...)
			default:
				if s == nil {
					if s, err = openShape(d); err != nil {
						return nil, nil, err
					}
					if was, err = openShape(d); err != nil {
						return nil, nil, err
					}
				}
				if err := s.bend(what, list, o.Val); err != nil {
					return nil, nil, err
				}
			}
		}
		if s != nil {
			if d, err = was.build(s.moved(was)); err != nil {
				return nil, nil, err
			}
		}
	}
	if _, err := openShape(d); err != nil { // what the game gets is read once more
		return nil, nil, fmt.Errorf("the finished model cannot be read: %w", err)
	}
	return d, notes, nil
}

// modelSum tells two ways to change a model apart.
func modelSum(s *Section, files map[string][]byte) string {
	h := sha256.New()
	for _, o := range s.Ops {
		if !o.note {
			fmt.Fprintf(h, "%q=%q %x\n", o.Path, o.Val, sha256.Sum256(files[o.Val]))
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// remodelled is remodel, which takes a moment, with the last results kept.
func (g *Game) remodelled(d []byte, s *Section, files map[string][]byte) ([]byte, []string, error) {
	was := sha256.Sum256(d)
	key := hex.EncodeToString(was[:8]) + modelSum(s, files)
	for _, k := range g.models {
		if k.key == key {
			return k.d, k.notes, nil
		}
	}
	out, notes, err := g.remodel(d, s.Ops, files)
	if err != nil {
		return nil, nil, err
	}
	if len(g.models) > 30 {
		g.models = append(g.models[:0:0], g.models[10:]...)
	}
	g.models = append(g.models, keptModel{key, out, notes})
	return out, notes, nil
}

type keptModel struct {
	key   string
	d     []byte
	notes []string
}
