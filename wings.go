package main

// The wings of butterflies the game has itself. A swarm shader can name models
// of the game, and its insects get their wings. Such a model has two flat
// pieces, one for each wing, with a picture on them, and an animation that beats
// them and carries the whole along its way. From that follows where the body is,
// which end is the front, and which part of the picture is a wing. The layer
// gets a picture in which every wing lies the same way: from the body to the
// tip, and from the front to the back.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"math"
	"path"
	"regexp"
	"strings"
)

var wingModels = regexp.MustCompile(`(?m)^//\s*Wings of:[ \t]*(.*)$`)

const wingSize = 256

type vec3 [3]float64

func (a vec3) add(b vec3) vec3    { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec3) sub(b vec3) vec3    { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec3) mul(k float64) vec3 { return vec3{a[0] * k, a[1] * k, a[2] * k} }
func (a vec3) dot(b vec3) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec3) len() float64       { return math.Sqrt(a.dot(a)) }
func (a vec3) along() vec3        { return a.mul(1 / max(a.len(), 1e-12)) }
func (a vec3) through(m []float64) vec3 { // a row times a matrix of 4 by 4
	var r vec3
	for k := range r {
		r[k] = a[0]*m[k] + a[1]*m[4+k] + a[2]*m[8+k] + m[12+k]
	}
	return r
}

func times(a, b []float64) []float64 {
	r := make([]float64, 16)
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			for k := 0; k < 4; k++ {
				r[4*i+j] += a[4*i+k] * b[4*k+j]
			}
		}
	}
	return r
}

// world works out where all joints are in a picture of an animation.
func (s *homSet) world(m *homMotion, t float32) [][]float64 {
	w := make([][]float64, len(s.Joints))
	for i, j := range s.Joints {
		p := s.pose(m, i, t)
		x, y, z, q := float64(p[3]), float64(p[4]), float64(p[5]), float64(p[6])
		a, b, c := float64(p[7]), float64(p[8]), float64(p[9])
		l := []float64{(1 - 2*(y*y+z*z)) * a, 2 * (x*y + q*z) * a, 2 * (x*z - q*y) * a, 0, 2 * (x*y - q*z) * b, (1 - 2*(x*x+z*z)) * b, 2 * (y*z + q*x) * b, 0,
			2 * (x*z + q*y) * c, 2 * (y*z - q*x) * c, (1 - 2*(x*x+y*y)) * c, 0, float64(p[0]), float64(p[1]), float64(p[2]), 1}
		if j.Parent >= 0 {
			l = times(l, w[j.Parent])
		}
		w[i] = l
	}
	return w
}

type wing struct {
	pic         *image.NRGBA
	front, back float64 // how far it reaches before and behind the middle of the body, with the wing as the measure
}

var errWing = errors.New("this model has no wings that can be used")

// wingOf finds a wing in a model. get gives a picture by its name.
func wingOf(d []byte, get func(string) *image.NRGBA) (w *wing, err error) {
	defer homGuard(&err)
	set, err := parseAnim(d)
	if err != nil {
		return nil, err
	}
	body, err := parseSkin(d)
	if err != nil {
		return nil, err
	}
	if body.Joints != len(set.Joints) || len(set.Motions) == 0 || body.Corners > 4000 {
		return nil, errWing
	}
	var motion *homMotion
	for _, m := range set.Motions {
		if motion == nil || m.Len > motion.Len {
			motion = m
		}
	}
	f32 := func(b []byte, i int) float64 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:])))
	}
	// pieces that hang together, by their triangles; corners at one place count as one
	rest := make([]vec3, body.Corners)
	of := make([]int, body.Corners)
	for i := range rest {
		rest[i] = vec3{f32(body.Place, 3*i), f32(body.Place, 3*i+1), f32(body.Place, 3*i+2)}
		of[i] = i
	}
	var root func(int) int
	root = func(i int) int {
		if of[i] != i {
			of[i] = root(of[i])
		}
		return of[i]
	}
	type side struct {
		joint int
		at    vec3
	}
	joint := func(i int) int { return int(binary.LittleEndian.Uint16(body.Joint[8*i:])) }
	seen := map[side]int{}
	for i, p := range rest {
		k := side{joint(i), p}
		if o, ok := seen[k]; ok {
			of[root(i)] = root(o)
		} else {
			seen[k] = i
		}
	}
	name := map[int]string{}
	edges := map[int]map[[2]int]int{}
	for _, g := range body.Groups {
		for t := g.From; t+2 < g.From+g.Count; t += 3 {
			var c [3]int
			for k := range c {
				c[k] = int(binary.LittleEndian.Uint32(body.Faces[4*(t+k):]))
			}
			of[root(c[0])] = root(c[1])
			of[root(c[1])] = root(c[2])
			name[c[0]] = g.Texture
		}
	}
	first := func(i int) int { return seen[side{joint(i), rest[i]}] }
	for _, g := range body.Groups {
		for t := g.From; t+2 < g.From+g.Count; t += 3 {
			for k := 0; k < 3; k++ {
				a := first(int(binary.LittleEndian.Uint32(body.Faces[4*(t+k):])))
				b := first(int(binary.LittleEndian.Uint32(body.Faces[4*(t+(k+1)%3):])))
				if a > b {
					a, b = b, a
				}
				r := root(a)
				if edges[r] == nil {
					edges[r] = map[[2]int]int{}
				}
				edges[r][[2]int{a, b}]++
			}
		}
	}
	if len(edges) != 2 {
		return nil, errWing
	}
	var ids []int
	for r := range edges {
		ids = append(ids, r)
	}
	if ids[0] > ids[1] {
		ids[0], ids[1] = ids[1], ids[0]
	}
	rims := func(r int) (l [][2]int) { // those of one triangle only
		for e, n := range edges[r] {
			if n == 1 {
				l = append(l, e)
			}
		}
		return
	}
	// every corner in some pictures of the animation
	const steps = 60
	at := make([][]vec3, steps)
	for s := range at {
		wd := set.world(motion, motion.Len*float32(s)/(steps-1))
		at[s] = make([]vec3, body.Corners)
		for i := range rest {
			j := joint(i)
			b := make([]float64, 16)
			for k := range b {
				b[k] = f32(body.Rest, 16*j+k)
			}
			at[s][i] = rest[i].through(times(b, wd[j]))
		}
	}
	// the edge that stays with the other wing is where the body is
	best, hinge := math.Inf(1), [2]int{}
	size := 0.0
	for _, a := range rims(ids[0]) {
		size = max(size, at[0][a[0]].sub(at[0][a[1]]).len())
	}
	for _, a := range rims(ids[0]) {
		long := at[0][a[0]].sub(at[0][a[1]]).len()
		if long < size*0.15 {
			continue
		}
		for _, b := range rims(ids[1]) {
			sum := 0.0
			for s := range at {
				m := at[s][a[0]].add(at[s][a[1]]).mul(0.5)
				o := at[s][b[0]].add(at[s][b[1]]).mul(0.5)
				sum += m.sub(o).len()
			}
			if sum < best || sum == best && (a[0] < hinge[0] || a[0] == hinge[0] && a[1] < hinge[1]) {
				best, hinge = sum, a
			}
		}
	}
	if !(size > 0) || best/steps > size*0.6 {
		return nil, errWing
	}
	// it flies with its head in front
	ahead, way := 0.0, 0.0
	for s := 1; s < steps; s++ {
		mid := func(s int) vec3 { return at[s][hinge[0]].add(at[s][hinge[1]]).mul(0.5) }
		go_ := mid(s).sub(mid(s - 1))
		ahead += go_.dot(at[s][hinge[1]].sub(at[s][hinge[0]]).along())
		way += go_.len()
	}
	o := rest[hinge[0]].add(rest[hinge[1]]).mul(0.5)
	fore := rest[hinge[1]].sub(rest[hinge[0]]).along()
	sure := way > size && math.Abs(ahead) > way*0.3
	if sure && ahead < 0 {
		fore = fore.mul(-1)
	}
	// where the corners of the wing are: out from the body, and to the front
	var out, front []float64
	var uv [][2]float64
	far, lo, hi := 0.0, math.Inf(1), math.Inf(-1)
	tex := ""
	for i := range rest {
		if root(i) != root(ids[0]) {
			continue
		}
		if name[i] != "" {
			tex = name[i]
		}
		p := rest[i].sub(o)
		f := p.dot(fore)
		x := p.sub(fore.mul(f)).len()
		out, front, uv = append(out, x), append(front, f), append(uv, [2]float64{f32(body.Map, 2*i), f32(body.Map, 2*i+1)})
		far, lo, hi = max(far, x), min(lo, f), max(hi, f)
	}
	if !(far > 0 && hi > lo) || (hi-lo)/far > 6 || (hi-lo)/far < 0.1 {
		return nil, errWing
	}
	if secs, err := homIndex(d, len(d)); tex == "" && err == nil { // there is only one to choose from
		if all, _ := skinTextures(d, secs); len(all) > 0 {
			tex = all[0]
		}
	}
	pic := get(tex)
	if pic == nil {
		return nil, errors.New("its picture cannot be read")
	}
	var fit [2][3]float64
	for k := range fit {
		if fit[k], err = plane(out, front, uv, k); err != nil {
			return nil, err
		}
	}
	paint := func(turn bool) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, wingSize, wingSize))
		for y := 0; y < wingSize; y++ {
			for x := 0; x < wingSize; x++ {
				a, b := far*(float64(x)+0.5)/wingSize, hi-(hi-lo)*(float64(y)+0.5)/wingSize
				if turn {
					b = lo + hi - b
				}
				c := sampled(pic, fit[0][0]*a+fit[0][1]*b+fit[0][2], fit[1][0]*a+fit[1][1]*b+fit[1][2])
				copy(im.Pix[im.PixOffset(x, y):], c[:])
			}
		}
		return im
	}
	w = &wing{pic: paint(false), front: hi / far, back: lo / far}
	if !sure && reach(w.pic, wingSize/2, wingSize) > reach(w.pic, 0, wingSize/2) { // the front wings reach further out
		w.pic, w.front, w.back = paint(true), -lo/far, -hi/far
	}
	bleed(w.pic)
	return w, nil
}

// plane finds a, b and c so that a*x + b*y + c is the value of each corner.
func plane(x, y []float64, v [][2]float64, k int) (r [3]float64, err error) {
	var m [3][4]float64
	for i := range x {
		q := [4]float64{x[i], y[i], 1, v[i][k]}
		for a := 0; a < 3; a++ {
			for b := 0; b < 4; b++ {
				m[a][b] += q[a] * q[b]
			}
		}
	}
	for c := 0; c < 3; c++ {
		p := c
		for a := c; a < 3; a++ {
			if math.Abs(m[a][c]) > math.Abs(m[p][c]) {
				p = a
			}
		}
		if m[c], m[p] = m[p], m[c]; math.Abs(m[c][c]) < 1e-12 {
			return r, errWing
		}
		for a := 0; a < 3; a++ {
			if a != c {
				f := m[a][c] / m[c][c]
				for b := c; b < 4; b++ {
					m[a][b] -= f * m[c][b]
				}
			}
		}
	}
	for c := range r {
		r[c] = m[c][3] / m[c][c]
	}
	return r, nil
}

// sampled reads a picture between its pixels; what is see-through has no colour of its own.
func sampled(im *image.NRGBA, u, v float64) (out [4]byte) {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	x, y := u*float64(w)-0.5, v*float64(h)-0.5
	x0, y0 := math.Floor(x), math.Floor(y)
	var s [4]float64
	for k := 0; k < 4; k++ {
		px, py := int(x0)+k&1, int(y0)+k>>1
		f := (1 - math.Abs(x-float64(px))) * (1 - math.Abs(y-float64(py)))
		c := im.Pix[im.PixOffset(min(max(px, 0), w-1), min(max(py, 0), h-1)):]
		a := float64(c[3]) / 255 * f
		s[0] += float64(c[0]) * a
		s[1] += float64(c[1]) * a
		s[2] += float64(c[2]) * a
		s[3] += a
	}
	if s[3] > 0 {
		for k := 0; k < 3; k++ {
			out[k] = byte(min(s[k]/s[3]+0.5, 255))
		}
	}
	out[3] = byte(min(s[3]*255+0.5, 255))
	return
}

// reach is how far out something is painted between two rows.
func reach(im *image.NRGBA, from, to int) int {
	r := 0
	for y := from; y < to; y++ {
		for x := im.Rect.Dx() - 1; x > r; x-- {
			if im.Pix[im.PixOffset(x, y)+3] > 128 {
				r = x
			}
		}
	}
	return r
}

// bleed gives the see-through parts the colour of the nearest rim, so that the
// dark outline of a wing stays dark when it is drawn small.
func bleed(im *image.NRGBA) {
	w, h := im.Rect.Dx(), im.Rect.Dy()
	done := make([]bool, w*h)
	var next []int
	for i := range done {
		if im.Pix[4*i+3] > 96 {
			done[i] = true
			next = append(next, i)
		}
	}
	for len(next) > 0 {
		var more []int
		for _, i := range next {
			for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				x, y := i%w+d[0], i/w+d[1]
				if j := y*w + x; x >= 0 && y >= 0 && x < w && y < h && !done[j] {
					done[j] = true
					copy(im.Pix[4*j:4*j+3], im.Pix[4*i:4*i+3])
					more = append(more, j)
				}
			}
		}
		next = more
	}
}

var wingPictures = regexp.MustCompile(`(?m)^//\s*Pictures:[ \t]*(.*)$`)

// pictures are the names of those a swarm wants from the mods, or none.
func (e Effect) pictures() (l []string) {
	m := wingPictures.FindStringSubmatch(e.Src)
	if m == nil || !e.swarm() {
		return
	}
	for _, n := range strings.Split(m[1], ",") {
		if n = strings.Join(strings.Fields(n), " "); n != "" {
			l = append(l, n)
		}
	}
	return
}

// insects puts whole insects side by side: seen from above, the head up, the
// body in the middle. A narrow rim stays empty, so that nothing is cut off hard.
func insects(names []string, pics map[string][]byte) (*image.NRGBA, int) {
	const rim = 2
	var all []*image.NRGBA
	for _, n := range names {
		if im, err := readPicture(pics[strings.ToLower(n)]); err == nil && len(all) < 8 {
			bleed(im)
			all = append(all, im)
		}
	}
	if len(all) == 0 {
		return nil, 0
	}
	out := image.NewNRGBA(image.Rect(0, 0, wingSize*len(all), wingSize))
	for i, im := range all {
		w, h := float64(im.Rect.Dx()), float64(im.Rect.Dy())
		for y := 0; y < wingSize; y++ {
			for x := 0; x < wingSize; x++ {
				// the longer side fills the square
				u := ((float64(x)+0.5-rim)/(wingSize-2*rim)-0.5)*max(w, h)/w + 0.5
				v := ((float64(y)+0.5-rim)/(wingSize-2*rim)-0.5)*max(w, h)/h + 0.5
				c := sampled(im, u, v)
				if u < 0 || v < 0 || u > 1 || v > 1 {
					c[3] = 0
				}
				copy(out.Pix[out.PixOffset(i*wingSize+x, y):], c[:])
			}
		}
	}
	bleed(out)
	return out, len(all)
}

// wings makes the picture for a swarm, all kinds side by side, and says how the
// layer is to use it. Without a usable model the shader paints by itself.
func (g *Game) wings(e Effect, pics map[string][]byte) (file string, dds []byte, kinds int, front, back float64) {
	if l := e.pictures(); len(l) > 0 {
		im, n := insects(l, pics)
		if n == 0 {
			return
		}
		t := blank(sqxBGRA, im.Rect.Dx(), im.Rect.Dy(), 6)
		t.fill(im)
		dds = t.dds()
		return fmt.Sprintf("wings/%08x.dds", crc32.ChecksumIEEE(dds)), dds, n, 1, -1
	}
	m := wingModels.FindStringSubmatch(e.Src)
	if m == nil || !e.swarm() {
		return
	}
	var all []*wing
	for _, n := range strings.FieldsFunc(m[1], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\r' }) {
		if path.Ext(n) == "" {
			n += ".hom"
		}
		d, err := g.entry(nameHash(n))
		if err != nil || len(all) == 8 {
			continue
		}
		w, err := wingOf(d, func(t string) *image.NRGBA {
			if b, err := g.entry(nameHash(t + ".sqx")); err == nil {
				if x, err := openSqx(b); err == nil {
					return x.image(0)
				}
			}
			return nil
		})
		if err == nil {
			all = append(all, w)
		}
	}
	if len(all) == 0 {
		return
	}
	im := image.NewNRGBA(image.Rect(0, 0, wingSize*len(all), wingSize))
	for i, w := range all {
		for y := 0; y < wingSize; y++ {
			copy(im.Pix[im.PixOffset(i*wingSize, y):], w.pic.Pix[w.pic.PixOffset(0, y):w.pic.PixOffset(0, y)+4*wingSize])
		}
		front += w.front / float64(len(all))
		back += w.back / float64(len(all))
	}
	t := blank(sqxBGRA, wingSize*len(all), wingSize, 5)
	t.fill(im)
	dds = t.dds()
	return fmt.Sprintf("wings/%08x.dds", crc32.ChecksumIEEE(dds)), dds, len(all), front, back
}
