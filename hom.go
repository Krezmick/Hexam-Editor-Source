package main

// The game's models (.hom): the animations of somebody, with the skeleton
// they move, and the bodies that go on it. Worked out from the functions in
// Sudeki.exe that read them; every byte of the files it was tried with is
// accounted for.
//
// "HOM" and a version, the number of sections, two more words, and for each
// section its kind (8 bits) and size (24). Sections begin on 0x800 boundaries.
// The first says what is in the file: "ANM" or "SKN" and a version.
//
//	0x00 first section   0x04 motion     0x01 corners   0x20 triangles
//	0x18 texture names   0x2c where they are used        0x0c other names

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

const (
	homAnim = 0x1e4d4e41 // ANM
	homSkin = 0x104e4b53 // SKN
)

// partHash is the checksum of names inside of models.
func partHash(s string) uint32 {
	var h uint32
	for _, c := range []byte(strings.ToLower(s)) {
		h = h*33 ^ uint32(c)
	}
	return h
}

type homSec struct {
	kind uint32
	off  int
	size int
}

// homIndex reads the list of sections from the beginning of a file.
func homIndex(d []byte, total int) ([]homSec, error) {
	bad := errors.New("this is not a model of the game")
	if len(d) < 20 || string(d[:4]) != "HOM\x05" {
		return nil, bad
	}
	n := int(binary.LittleEndian.Uint32(d[4:]))
	if n < 1 || n > 500 || 16+4*n > len(d) {
		return nil, bad
	}
	var out []homSec
	at := 0x800
	for i := 0; i < n; i++ {
		w := binary.LittleEndian.Uint32(d[16+4*i:])
		s := homSec{w >> 24, at, int(w & 0xffffff)}
		if s.off+s.size > total {
			return nil, bad
		}
		out = append(out, s)
		at = (at + s.size + 0x7ff) &^ 0x7ff
	}
	return out, nil
}

// cursor reads one value after the other. It panics at the end of the data,
// which homGuard turns into an error.
type cursor struct {
	d  []byte
	at int
}

type homShort struct{}

func homGuard(err *error) {
	switch r := recover().(type) {
	case nil:
	case homShort:
		*err = errors.New("this model is damaged or of a kind that is not known")
	default:
		panic(r)
	}
}

func (c *cursor) need(n int) {
	if n < 0 || c.at < 0 || c.at+n > len(c.d) {
		panic(homShort{})
	}
}
func (c *cursor) u() uint32 {
	c.need(4)
	c.at += 4
	return binary.LittleEndian.Uint32(c.d[c.at-4:])
}
func (c *cursor) h() uint16 {
	c.need(2)
	c.at += 2
	return binary.LittleEndian.Uint16(c.d[c.at-2:])
}
func (c *cursor) f() float32 { return math.Float32frombits(c.u()) }

// n is a count that is followed by that many things of some size.
func (c *cursor) n(size int) int {
	n := int(c.u())
	c.room(n, size)
	return n
}
func (c *cursor) room(n, size int) {
	if n < 0 || n > 1<<24 {
		panic(homShort{})
	}
	c.need(n * size)
}
func (c *cursor) us(n int) []uint32 {
	c.room(n, 4)
	r := make([]uint32, n)
	for i := range r {
		r[i] = c.u()
	}
	return r
}
func (c *cursor) fs(n int) []float32 {
	c.room(n, 4)
	r := make([]float32, n)
	for i := range r {
		r[i] = c.f()
	}
	return r
}
func (c *cursor) skip(n int)   { c.need(n); c.at += n }
func (c *cursor) align(to int) { c.at = (c.at + to - 1) &^ (to - 1) } // sections begin on such a boundary

// homNames reads the texts of a section of names.
func homNames(d []byte, s homSec) []string {
	c := &cursor{d[:s.off+s.size], s.off}
	n, size := int(c.u()&0x7fffffff), int(c.u())
	off := c.us(n)
	base := c.at
	c.need(size)
	var out []string
	for _, o := range off {
		out = append(out, cText(c.d[:base+size], base+int(o)))
	}
	return out
}

func cText(d []byte, at int) string {
	if at < 0 || at > len(d) {
		panic(homShort{})
	}
	for e := at; e < len(d); e++ {
		if d[e] == 0 {
			return latin1(d[at:e])
		}
	}
	panic(homShort{})
}

func homFind(secs []homSec, kind uint32) []homSec {
	var r []homSec
	for _, s := range secs {
		if s.kind == kind {
			r = append(r, s)
		}
	}
	return r
}

func homPartNames(d []byte, secs []homSec) map[uint32]string {
	m := map[uint32]string{}
	for _, s := range homFind(secs, 0x0c) {
		for _, n := range homNames(d, s) {
			m[partHash(n)] = n
		}
	}
	return m
}

// ------------------------------------------------------------- animations

type homJoint struct {
	Name   string `json:"name"`
	Parent int    `json:"parent"`
}

type homEvent struct {
	At   float32 `json:"at"`
	Name string  `json:"name"`
	Text string  `json:"text,omitempty"`
}

type homMotion struct {
	Name   string     `json:"name"`
	Len    float32    `json:"len"` // in pictures, 30 to a second
	Events []homEvent `json:"events,omitempty"`

	hash         uint32
	skel, bank   int
	params, keys [][]uint32
	names        []uint32
	extra        int
	tracks       []int // where the track of each joint is
	base         int   // what their data is counted from
	at           int   // where its numbers are
	root, room   int   // the joint that carries it along, or -1, and which of the rooms around it
	slots, evAt  int   // where the numbers of its tracks and the times of its events are
	slot         []int // in which place the track of each joint is
}

// homBank is a block of tracks, with the room that somebody takes up in each
// animation, and with curves for materials, which come last.
type homBank struct {
	sec, at              int
	tracks, rooms, curve []uint32
	base, size, end      int // the data, and what comes after the motions
}

type homSet struct {
	d       []byte
	secs    []homSec
	banks   []*homBank
	Joints  []homJoint
	Motions []*homMotion
}

func parseAnim(d []byte) (set *homSet, err error) {
	defer homGuard(&err)
	secs, err := homIndex(d, len(d))
	if err != nil {
		return nil, err
	}
	c := &cursor{d, secs[0].off}
	if c.u() != homAnim {
		return nil, errors.New("this model has no animations")
	}
	c.u()
	names := homPartNames(d, secs)
	name := func(h uint32) string {
		if n, ok := names[h]; ok {
			return n
		}
		return fmt.Sprintf("#%08x", h)
	}
	nMotion, nJoint, nSkel := int(c.u()), int(c.u()), int(c.u())
	c.u()
	nKind, nPart, n6, n7, nBank := int(c.u()), int(c.u()), int(c.u()), int(c.u()), int(c.u())
	set = &homSet{d: d, secs: secs}
	var order [][]int
	for s := 0; s < nSkel; s++ {
		c.room(nJoint, 12)
		for i := 0; i < nJoint; i++ {
			h, p := c.u(), int(int16(c.h()))
			c.h() // which layer it belongs to when animations are mixed
			if p >= i || p < -1 {
				panic(homShort{})
			}
			if s == 0 {
				set.Joints = append(set.Joints, homJoint{name(h), p})
			}
		}
		o, ok := make([]int, nJoint), true
		seen := make([]bool, nJoint)
		for i, v := range c.us(nJoint) { // which joint this place is for
			if int(v) >= nJoint || seen[v] {
				ok = false
				break
			}
			seen[v], o[v] = true, i
		}
		if !ok || s == 0 {
			for i := range o {
				o[i] = i
			}
		}
		order = append(order, o)
	}
	c.room(nMotion, 0x54)
	counts := make([][]int, nMotion)
	for i := 0; i < nMotion; i++ {
		at := c.at
		w := c.us(21)
		m := &homMotion{at: at, room: int(w[4]), root: int(int32(w[5])), Name: name(w[0]), hash: w[0], Len: math.Float32frombits(w[1]), skel: int(w[2]), bank: int(w[7]), extra: int(w[6])}
		if !(m.Len >= 0 && m.Len < 1e5) {
			panic(homShort{})
		}
		for e := 0; e < int(w[3]); e++ {
			q := c.us(4)
			m.names = append(m.names, q[0], q[3])
			m.params = append(m.params, c.us(2*int(min(q[2], 1<<20))))
		}
		for k := 0; k < nKind; k++ {
			a, b := int(c.h()), int(c.h())
			counts[i] = append(counts[i], 4*a+8*b)
		}
		set.Motions = append(set.Motions, m)
	}
	c.us(nBank)
	bank := func(b int, c *cursor) {
		k := &homBank{at: c.at}
		nTrack, nCurve, nRoom, size := int(c.u()), int(c.u()), int(c.u()), int(c.u())
		tracks := c.us(nTrack)
		k.tracks, k.rooms, k.curve = tracks, c.us(nRoom), c.us(nCurve)
		base := c.at
		c.skip(size)
		k.base, k.size = base, size
		set.banks = append(set.banks, k)
		for i, m := range set.Motions {
			if m.bank != b {
				continue
			}
			m.base = base
			m.slots = c.at
			if m.skel < 0 || m.skel >= len(order) {
				panic(homShort{})
			}
			own := c.us(nJoint)
			for _, i := range order[m.skel] {
				if int(own[i]) >= nTrack {
					panic(homShort{})
				}
				m.tracks, m.slot = append(m.tracks, base+int(tracks[own[i]])), append(m.slot, i)
			}
			if m.root < -1 || m.root >= nJoint {
				m.root = -1
			}
			m.evAt = c.at
			for e := range m.params {
				m.keys = append(m.keys, c.us(int(min(m.names[2*e+1], 1<<20))*(1+len(m.params[e])/2)))
			}
			for _, n := range counts[i] {
				c.skip(n)
			}
			c.skip(8 * m.extra)
		}
		k.end = c.at
	}
	bank(0, c)
	c.align(16)
	c.skip(0x50*nPart + 8*n6 + 12*n7)
	n, size := int(c.u()&0x7fffffff), int(c.u())
	texts := c.us(n)
	at := c.at
	c.need(size)
	for i, s := range homFind(secs, 4) {
		bank(i+1, &cursor{d[:s.off+s.size], s.off})
		set.banks[i+1].sec = slices.Index(secs, s)
	}
	for _, m := range set.Motions {
		for e, k := range m.keys {
			p := m.params[e]
			for step := 1 + len(p)/2; len(k) >= step; k = k[step:] {
				ev := homEvent{At: math.Float32frombits(k[0]), Name: name(m.names[2*e])}
				if !(ev.At >= -1e5 && ev.At < 1e5) {
					ev.At = 0
				}
				for j := 0; j < len(p)/2; j++ {
					if v := k[1+j]; p[2*j+1] == 3 && int(v) < len(texts) {
						ev.Text = strings.TrimSpace(ev.Text + " " + cText(d[:at+size], at+int(texts[v])))
					}
				}
				m.Events = append(m.Events, ev)
			}
		}
	}
	return set, nil
}

func (s *homSet) turnAt(o int, flags uint16) ([4]float32, int) {
	c := &cursor{s.d, o}
	if flags&0x40 != 0 {
		return [4]float32{c.f(), c.f(), c.f(), c.f()}, 16
	}
	var x, y, z float64
	var minus bool
	n := 4
	if flags&0x80 != 0 {
		a, b, e := c.h(), c.h(), c.h()
		x, y, z, minus, n = float64(int16(a))/32767, float64(int16(b))/32767, float64(int16(e))/32767, a&1 != 0, 6
	} else {
		v := c.u()
		x, y, z, minus = float64(int32(v<<21)>>21)/1023, float64(int32(v<<11)>>22)/511, float64(int32(v<<1)>>22)/511, v>>31 != 0
	}
	w := math.Sqrt(max(0, 1-(x*x+y*y+z*z)))
	if minus {
		w = -w
	}
	return [4]float32{float32(x), float32(y), float32(z), float32(w)}, n
}

// between finds the two keys around a moment, and how far it is from the first
// to the second. The keys of a track begin at p.
func (s *homSet) between(track, p, count int, fl uint16, size int, t float32) (a, b int, k float32) {
	at := func(o int) float32 { return (&cursor{s.d, o}).f() }
	switch {
	case fl&0x2000 != 0 && fl&0x8000 == 0: // each key with its time
		if count < 1 {
			panic(homShort{})
		}
		step := size + 4
		j := 0
		for j < count-1 && t > at(p+j*step) {
			j++
		}
		i := max(0, j-1)
		a, b = p+i*step+4, p+j*step+4
		if ta, tb := at(a-4), at(b-4); ta < t {
			if k = 1; t < tb {
				k = (t - ta) / (tb - ta)
			}
		}
	case fl&0x2000 != 0: // stretches with keys at even distances
		n := (&cursor{s.d, p}).n(8)
		if n < 1 {
			panic(homShort{})
		}
		stretch := func(i int) (o, count int, step, from float32) {
			c := &cursor{s.d, p + 4 + 8*i}
			w, off := c.h(), int(c.h())
			step, from = 1, c.f()
			if w&0x8000 == 0 {
				step = at(track - 4 - 4*int(w>>10&31))
			}
			return p + 4 + 8*i + off, int(w & 0x1ff), step, from
		}
		i := 0
		for i < n-1 {
			if _, _, _, from := stretch(i + 1); from > t {
				break
			}
			i++
		}
		o, cnt, step, from := stretch(i)
		if t <= from || !(step > 0) {
			a, b = o, o
			break
		}
		x := (t - from) / step
		if q := int(x); q < cnt-1 {
			a, k = o+q*size, x-float32(q)
			b = a + size
		} else {
			a = o + (cnt-1)*size
			b, k = a, 1
			if i < n-1 {
				o2, _, _, next := stretch(i + 1)
				end := float32(cnt-1)*step + from
				b = o2
				if next > end {
					k = (t - end) / (next - end)
				}
			}
		}
	case fl&0x8000 != 0: // always the same
		a, b = p, p
	default: // a key for each picture
		if count < 1 {
			panic(homShort{})
		}
		x := t - at(p)
		if q := int(x); x <= 0 {
			a, b = p+4, p+4
		} else if q >= count-1 {
			a = p + 4 + (count-1)*size
			b = a
		} else {
			a, k = p+4+q*size, x-float32(q)
			b = a + size
		}
	}
	return
}

// pose works out one joint at a time, in pictures from the beginning, the way
// the game does.
func (s *homSet) pose(m *homMotion, joint int, t float32) (out [10]float32) {
	track := m.tracks[joint]
	c := &cursor{s.d, track}
	count, fl := int(c.h()), c.h()
	out = [10]float32{0, 0, 0, 0, 0, 0, 1, 1, 1, 1}
	if fl&1 == 0 && fl&8 == 0 {
		copy(out[0:], c.fs(3))
	}
	if fl&2 == 0 && fl&0x10 == 0 {
		copy(out[3:], c.fs(4))
	}
	if fl&4 == 0 && fl&0x20 == 0 {
		copy(out[7:], c.fs(3))
	}
	if fl&0xc7 == 0 {
		return
	}
	size := 0
	if fl&1 != 0 {
		size += 12
	}
	if fl&2 != 0 {
		size += map[uint16]int{0: 4, 0x80: 6, 0x40: 16, 0xc0: 16}[fl&0xc0]
	}
	if fl&4 != 0 {
		size += 12
	}
	if fl&0x4000 != 0 { // the keys say where the values are, so that some can be used twice
		size = 4
	}
	a, b, k := s.between(track, c.at, count, fl, size, t)
	if fl&0x4000 != 0 {
		a, b = m.base+int((&cursor{s.d, a}).u()), m.base+int((&cursor{s.d, b}).u())
	}
	three := func(to int) {
		u, v := (&cursor{s.d, a}).fs(3), (&cursor{s.d, b}).fs(3)
		for i := range u {
			out[to+i] = u[i] + (v[i]-u[i])*k
		}
		a, b = a+12, b+12
	}
	if fl&1 != 0 {
		three(0)
	}
	if fl&2 != 0 {
		u, n := s.turnAt(a, fl)
		v, _ := s.turnAt(b, fl)
		q := mixTurns(u, v, k)
		copy(out[3:], q[:])
		a, b = a+n, b+n
	}
	if fl&4 != 0 {
		three(7)
	}
	return
}

func mixTurns(u, v [4]float32, k float32) (q [4]float32) {
	dot := u[0]*v[0] + u[1]*v[1] + u[2]*v[2] + u[3]*v[3]
	if dot < 0 {
		for i := range v {
			v[i] = -v[i]
		}
	}
	var l float64
	for i := range q {
		q[i] = u[i] + (v[i]-u[i])*k
		l += float64(q[i]) * float64(q[i])
	}
	if l = math.Sqrt(l); l > 1e-6 {
		for i := range q {
			q[i] /= float32(l)
		}
	} else {
		q = [4]float32{0, 0, 0, 1}
	}
	return
}

const maxPictures = 6000

// bake writes out where every joint is in each picture of an animation: ten
// numbers for each, place, turn and size.
func (s *homSet) bake(i int) (b []byte, pictures int, err error) {
	defer homGuard(&err)
	if i < 0 || i >= len(s.Motions) {
		return nil, 0, errors.New("there is no such animation")
	}
	m := s.Motions[i]
	if len(m.tracks) != len(s.Joints) {
		return nil, 0, errors.New("this animation has no motion")
	}
	pictures = min(int(math.Ceil(float64(m.Len)))+1, maxPictures)
	b = make([]byte, 0, pictures*len(s.Joints)*40)
	for p := 0; p < pictures; p++ {
		t := min(float32(p), m.Len)
		for j := range s.Joints {
			for _, v := range s.pose(m, j, t) {
				if v != v || v > 1e6 || v < -1e6 {
					v = 0
				}
				b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
			}
		}
	}
	return b, pictures, nil
}

// ----------------------------------------------------------------- bodies

type homGroup struct {
	Texture string `json:"texture"`
	From    int    `json:"from"`
	Count   int    `json:"count"`
}

// homBody is a body made ready to be drawn. The lists are little endian.
type homBody struct {
	Joints  int        `json:"joints"`
	Corners int        `json:"corners"`
	Place   []byte     `json:"place"`  // 3 float32
	Normal  []byte     `json:"normal"` // 3 float32
	Map     []byte     `json:"map"`    // 2 float32, on the texture
	Joint   []byte     `json:"joint"`  // 4 uint16
	Weight  []byte     `json:"weight"` // 4 uint8
	Faces   []byte     `json:"faces"`  // uint32
	Groups  []homGroup `json:"groups"`
	Rest    []byte     `json:"rest"` // 16 float32 for each joint: from the body to the joint
}

func cornerSize(f uint32) int {
	c := 4
	if f&0x800000 != 0 {
		c = 3
	}
	normal, tangent, place := c, 3*c, 12
	if f&0x80 != 0 {
		normal = 12
	}
	if f>>31 != 0 {
		tangent = 36
	}
	if f&0x800 != 0 {
		if place = 6; f&4 != 0 {
			place = 4
		}
	}
	shape, colour, mapped := 12, 4, 8
	if f&8 != 0 {
		shape = 4
	}
	if f&0x80000 != 0 {
		colour = 3
	}
	if f&0x8000 != 0 {
		mapped = 4
	}
	joints, weights := int(f>>20&7), int(f>>16&7)
	n := int(f&3)*place + int(f>>4&7)*normal + joints + shape*int(f>>24&15) + int(f>>8&3)*colour + int(f>>12&7)*mapped + int(f>>28&7)*tangent + weights
	if f&0x400 != 0 {
		up := func(x int) int { return (4 - x&3) & 3 }
		if joints+weights < 5 {
			n += up(joints + weights)
		} else {
			n += up(joints) + up(weights)
		}
	}
	return n
}

// skinTextures reads which textures a body names, and those of each material.
func skinTextures(d []byte, secs []homSec) (all []string, each [][]string) {
	names, uses := homFind(secs, 0x18), homFind(secs, 0x2c)
	if len(names) == 0 || len(uses) == 0 {
		return nil, nil
	}
	for _, n := range homNames(d, names[0]) {
		n, _, _ = strings.Cut(n, "!") // a number for how it is laid on
		all = append(all, n)
	}
	c := &cursor{d[:uses[0].off+uses[0].size], uses[0].off}
	last := -8
	for n := c.n(8); n > 0; n-- {
		c.u()
		at := int(c.u())
		if at != last+8 {
			each = append(each, nil)
		}
		last = at
		if i := (&cursor{d[:secs[0].off+secs[0].size], secs[0].off + at}).u(); int(i) < len(all) {
			each[len(each)-1] = append(each[len(each)-1], all[i])
		}
	}
	return all, each
}

type skinPart struct {
	corners, faces int
	runs           [][]uint32
	uses           uint32
	joints         []uint32
	at             int // where its numbers begin
}

type skinPiece struct {
	stream  int
	formats [][2]uint32 // how many streams of a kind, and what a corner has in it
	mats    []uint32
	parts   []*skinPart
	bound   bool // has more for each corner, in the first section
}

type skinHead struct {
	joints int
	pieces []*skinPiece
	rest   []float32
	mats   int
}

// skinAt is where the body begins in the first section. Small things, such as
// effects, have their animations and their body in one file, one after the other.
func skinAt(d []byte, secs []homSec) int {
	for o := secs[0].off; o+4 <= secs[0].off+secs[0].size && o+4 <= len(d); o += 4 {
		if binary.LittleEndian.Uint32(d[o:]) == homSkin {
			return o
		}
		if o == secs[0].off && binary.LittleEndian.Uint32(d[o:]) != homAnim {
			break
		}
	}
	return -1
}

// skinHead reads the first section of a body. d only has to hold that one and
// the names.
func readSkin(d []byte, secs []homSec) *skinHead {
	c := &cursor{d[:secs[0].off+secs[0].size], skinAt(d, secs)}
	if c.at < 0 || c.u() != homSkin {
		panic(homShort{})
	}
	c.u()
	h := c.us(20)
	names := homPartNames(d, secs)
	// The materials differ in size with their kind. Their names come after
	// them, so those are looked for.
	r := &skinHead{mats: int(c.u())}
	if r.mats < 1 || r.mats > 1000 {
		panic(homShort{})
	}
	for ; ; c.at += 4 {
		c.need(4 + 4*r.mats)
		if binary.LittleEndian.Uint32(c.d[c.at:]) != uint32(r.mats) {
			continue
		}
		ok := true
		for i := 1; i <= r.mats && ok; i++ {
			_, ok = names[binary.LittleEndian.Uint32(c.d[c.at+4*i:])]
		}
		if ok {
			break
		}
	}
	c.skip(4 + 4*r.mats)
	for i := 0; i < int(h[2]); i++ {
		w := c.us(4)
		p := &skinPiece{stream: int(w[0])}
		for n := w[3] & 0xffff; n > 0; n-- {
			q := c.us(2)
			p.formats = append(p.formats, [2]uint32{q[0] & 0xffff, q[1]})
		}
		p.mats = c.us(int(min(w[1], 1<<20)))
		c.room(int(min(w[2], 1<<24)), 24)
		for n := w[2]; n > 0; n-- {
			at := c.at
			q := c.us(6)
			part := &skinPart{corners: int(q[3]), faces: int(q[4]), at: at}
			c.room(int(min(q[0], 1<<24)), 28)
			for ; q[0] > 0; q[0]-- {
				part.runs = append(part.runs, c.us(7))
			}
			p.parts = append(p.parts, part)
		}
		if p.bound = w[3]>>16&0x80 != 0; p.bound {
			c.skip(12 * int(min(c.u(), 1<<24)))
			for _, q := range p.parts {
				c.skip(4 + 4*q.corners)
			}
		}
		r.pieces = append(r.pieces, p)
	}
	c.us(int(h[6]))
	if h[8] != 0 {
		c.us(2 * int(min(h[8], 1<<20)))
		c.us(4 * int(min(h[9], 1<<20)))
		c.us(int(h[3]))
	}
	if h[7] != 0 {
		c.us(int(h[7]))
		c.align(16)
		c.us(16 * int(min(h[7], 1<<20)))
	}
	if h[0]&0x20 != 0 {
		c.us(2 * int(min(h[3], 1<<20)))
	}
	r.joints = int(c.u())
	sets := int(c.u())
	c.align(16)
	c.room(r.joints, 64)
	r.rest = c.fs(16 * r.joints)
	for ; sets > 0; sets-- {
		q := c.us(4)
		c.us(int(q[1]))
	}
	for _, p := range r.pieces {
		for _, q := range p.parts {
			q.uses = c.u()
			n := int(q.uses & 0xffff)
			if q.uses>>31 != 0 {
				n = 1
			}
			q.joints = c.us(n)
		}
	}
	return r
}

func parseSkin(d []byte) (b *homBody, err error) {
	defer homGuard(&err)
	secs, err := homIndex(d, len(d))
	if err != nil {
		return nil, err
	}
	if skinAt(d, secs) < 0 {
		return nil, errors.New("this model is not a body")
	}
	h := readSkin(d, secs)
	_, textures := skinTextures(d, secs)
	if len(textures) != h.mats {
		textures = nil
	}
	b = &homBody{Joints: h.joints}
	put := func(to *[]byte, v ...float32) {
		for _, f := range v {
			*to = binary.LittleEndian.AppendUint32(*to, math.Float32bits(f))
		}
	}
	put(&b.Rest, h.rest...)
	var corners, faces []*cursor
	for _, s := range homFind(secs, 1) {
		corners = append(corners, &cursor{d[:s.off+s.size], s.off})
	}
	for _, s := range homFind(secs, 0x20) {
		faces = append(faces, &cursor{d[:s.off+s.size], s.off})
	}
	for _, p := range h.pieces {
		if p.stream >= len(corners) || p.stream >= len(faces) || len(p.formats) == 0 {
			panic(homShort{})
		}
		v, x := corners[p.stream], faces[p.stream]
		for _, q := range p.parts {
			first := b.Corners
			x.need(2 * q.faces)
			index := make([]int, q.faces)
			for i := range index {
				index[i] = int(x.h())
			}
			for k, f := range p.formats {
				size := cornerSize(f[1])
				for n := f[0]; n > 0; n-- {
					if k > 0 || n < f[0] { // shapes of the face
						v.skip(size * q.corners)
						continue
					}
					v.room(q.corners, size)
					for i := 0; i < q.corners; i++ {
						b.corner(&cursor{v.d[:v.at+size], v.at}, f[1], q, h.joints)
						v.at += size
					}
				}
			}
			v.align(4)
			for _, r := range q.runs { // flags, corners, first of them, faces, material, -, first face
				from, n, mat := int(r[6]), int(r[3]), int(r[4])
				if from+n > len(index) || from < 0 || n < 0 {
					panic(homShort{})
				}
				g := homGroup{From: len(b.Faces) / 4}
				if mat < len(p.mats) && int(p.mats[mat]) < len(textures) && len(textures[p.mats[mat]]) > 0 {
					g.Texture = textures[p.mats[mat]][0]
				}
				tri := func(i, j, k int) {
					if i == j || j == k || i == k {
						return
					}
					for _, w := range [3]int{i, j, k} {
						if w >= q.corners {
							panic(homShort{})
						}
						b.Faces = binary.LittleEndian.AppendUint32(b.Faces, uint32(first+w))
					}
				}
				l := index[from : from+n]
				if r[0]&0x40 != 0 {
					for ; len(l) >= 3; l = l[3:] {
						tri(l[0], l[1], l[2])
					}
				} else {
					for i := 0; i+2 < len(l); i++ {
						if i&1 == 0 {
							tri(l[i], l[i+1], l[i+2])
						} else {
							tri(l[i+1], l[i], l[i+2])
						}
					}
				}
				if g.Count = len(b.Faces)/4 - g.From; g.Count > 0 {
					b.Groups = append(b.Groups, g)
				}
			}
		}
	}
	return b, nil
}

// corner adds one corner. Places can be packed, with numbers that are kept
// elsewhere; no body does that.
func (b *homBody) corner(c *cursor, f uint32, q *skinPart, joints int) {
	if f&3 != 1 || f&0x800 != 0 {
		panic(homShort{})
	}
	put := func(to *[]byte, v float32) { *to = binary.LittleEndian.AppendUint32(*to, math.Float32bits(v)) }
	for i := 0; i < 3; i++ {
		put(&b.Place, c.f())
	}
	n := [3]float32{0, 1, 0}
	for i := f >> 4 & 7; i > 0; i-- {
		switch {
		case f&0x80 != 0:
			n = [3]float32{c.f(), c.f(), c.f()}
		case f&0x800000 != 0:
			c.need(3)
			for k := range n {
				n[k] = float32(c.d[c.at+k])/127.5 - 1
			}
			c.at += 3
		default:
			v := c.u()
			n = [3]float32{float32(int32(v<<21)>>21) / 1023, float32(int32(v<<10)>>21) / 1023, float32(int32(v)>>22) / 511}
		}
	}
	for _, v := range n {
		put(&b.Normal, v)
	}
	if f&0x80000 != 0 {
		c.skip(3 * int(f>>8&3))
	} else {
		c.skip(4 * int(f>>8&3))
	}
	var uv [2]float32
	for i := uint32(0); i < f>>12&7; i++ {
		var u [2]float32
		if f&0x8000 != 0 {
			u = [2]float32{float32(int16(c.h())) / 2048, float32(int16(c.h())) / 2048}
		} else {
			u = [2]float32{c.f(), c.f()}
		}
		if i == 0 {
			uv = u
		}
	}
	put(&b.Map, uv[0])
	put(&b.Map, uv[1])
	nj, nw := int(f>>20&7), int(f>>16&7)
	c.need(nj + nw)
	var joint [4]uint16
	var weight [4]byte
	if q.uses>>31 != 0 || nj == 0 || nw == 0 {
		joint[0], weight[0] = uint16(q.joints[0]), 255
	} else {
		for i := 0; i < min(nj, nw, 4); i++ {
			if weight[i] = c.d[c.at+nj+i]; weight[i] == 0 {
				continue
			}
			k := int(c.d[c.at+i])
			if k >= len(q.joints) {
				panic(homShort{})
			}
			joint[i] = uint16(q.joints[k])
		}
	}
	for i := range joint {
		if int(joint[i]) >= joints {
			panic(homShort{})
		}
		b.Joint = binary.LittleEndian.AppendUint16(b.Joint, joint[i])
	}
	b.Weight = append(b.Weight, weight[:]...)
	b.Corners++
}
