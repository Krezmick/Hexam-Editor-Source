package main

// The wings of butterflies the game has itself. A swarm shader can name models
// of the game, and its insects get their wings. Such a model has two flat
// pieces for each insect, one for each wing, with a picture on them, and an animation that beats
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
	"slices"
	"strings"
)

var (
	wingModels   = regexp.MustCompile(`(?m)^//\s*Wings of:[ \t]*(.*)$`)
	insectModels = regexp.MustCompile(`(?m)^//\s*Insects of:[ \t]*(.*)$`)
)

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

// wingOf finds a wing in a model. get gives a picture by its name. With whole
// it is all of the insect, seen from above with the head up, as "Pictures:" are.
func wingOf(d []byte, get func(string) *image.NRGBA, whole bool) (w *wing, err error) {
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
	first := func(i int) int { return seen[side{joint(i), rest[i]}] }
	var faces [][3]int
	twice := map[[3]int]bool{}
	for _, g := range body.Groups {
		for t := g.From; t+2 < g.From+g.Count; t += 3 {
			var c, same [3]int
			for k := range c {
				c[k] = int(binary.LittleEndian.Uint32(body.Faces[4*(t+k):]))
				same[k] = first(c[k])
			}
			slices.Sort(same[:])
			if twice[same] || same[0] == same[1] || same[1] == same[2] { // the lower side of the same
				continue
			}
			twice[same] = true
			of[root(c[0])] = root(c[1])
			of[root(c[1])] = root(c[2])
			name[c[0]] = g.Texture
			faces = append(faces, c)
		}
	}
	area := map[int]float64{}
	for _, c := range faces {
		r := root(c[0])
		if edges[r] == nil {
			edges[r] = map[[2]int]int{}
		}
		for k := 0; k < 3; k++ {
			a, b := first(c[k]), first(c[(k+1)%3])
			edges[r][[2]int{min(a, b), max(a, b)}]++
		}
		u, v := rest[c[1]].sub(rest[c[0]]), rest[c[2]].sub(rest[c[0]])
		area[r] += math.Sqrt(max(u.dot(u)*v.dot(v)-u.dot(v)*u.dot(v), 0)) / 2
	}
	if len(edges) < 2 || len(edges) > 24 {
		return nil, errWing
	}
	var ids []int
	for r := range edges {
		ids = append(ids, r)
	}
	slices.Sort(ids)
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
	// Two wings are as large as each other, and one edge of each stays with that
	// of the other: there is the body. What else there is are bodies, which are
	// smaller, and other insects, which are elsewhere.
	best, hinge, other, size := math.Inf(1), [2]int{}, [2]int{}, 0.0
	pair := [2]int{-1, -1}
	for n, r := range ids {
		long := 0.0
		for _, a := range rims(r) {
			long = max(long, at[0][a[0]].sub(at[0][a[1]]).len())
		}
		for _, q := range ids[n+1:] {
			if big, small := max(area[r], area[q]), min(area[r], area[q]); len(ids) > 2 && small < big*0.8 {
				continue
			}
			for _, a := range rims(r) {
				if at[0][a[0]].sub(at[0][a[1]]).len() < long*0.15 {
					continue
				}
				for _, b := range rims(q) {
					sum := 0.0
					for s := range at {
						m := at[s][a[0]].add(at[s][a[1]]).mul(0.5)
						o := at[s][b[0]].add(at[s][b[1]]).mul(0.5)
						sum += m.sub(o).len()
					}
					if sum < best || sum == best && r == pair[0] && (a[0] < hinge[0] || a[0] == hinge[0] && a[1] < hinge[1]) {
						best, hinge, other, size, pair = sum, a, b, long, [2]int{r, q}
					}
				}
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
	if whole {
		return insectOf(at, faces, root, pair, hinge, other, ids, size, sure, sure && ahead < 0, func(i int) [2]float64 {
			return [2]float64{f32(body.Map, 2*i), f32(body.Map, 2*i+1)}
		}, func(c [3]int) *image.NRGBA {
			if name[c[0]] == "" {
				if secs, err := homIndex(d, len(d)); err == nil {
					if all, _ := skinTextures(d, secs); len(all) > 0 {
						return get(all[0])
					}
				}
			}
			return get(name[c[0]])
		})
	}
	// where the corners of the wing are: out from the body, and to the front
	var out, front []float64
	var uv [][2]float64
	far, lo, hi := 0.0, math.Inf(1), math.Inf(-1)
	tex := ""
	for i := range rest {
		if root(i) != pair[0] {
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
	for k := 0; k < 2; k++ { // a picture goes on beyond its edges
		sum := 0.0
		for _, v := range uv {
			sum += v[k] / float64(len(uv))
		}
		for i := range uv {
			uv[i][k] -= math.Floor(sum)
		}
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
	if covered(w.pic) > 0.97 { // a wing has an outline
		return nil, errWing
	}
	bleed(w.pic)
	return w, nil
}

// covered is how much of a picture there is something to see in.
func covered(im *image.NRGBA) float64 {
	n := 0
	for i := 3; i < len(im.Pix); i += 4 {
		if im.Pix[i] > 96 {
			n++
		}
	}
	return float64(n) / float64(len(im.Pix)/4)
}

// bodyHalf is half the width of the body in the picture of an insect, whatever
// it is in the model: so a shader knows where the wings begin.
const bodyHalf = 0.045

// insectOf paints a wing of a model on both sides, and what is between them. at
// has all corners in the pictures of the animation.
func insectOf(at [][]vec3, faces [][3]int, root func(int) int, pair, hinge, other [2]int, ids []int, size float64, sure, back bool, uv func(int) [2]float64, pic func([3]int) *image.NRGBA) (*wing, error) {
	mid := func(p []vec3, e [2]int) vec3 { return p[e[0]].add(p[e[1]]).mul(0.5) }
	of := map[int][]int{} // the corners of each piece
	for _, c := range faces {
		of[root(c[0])] = append(of[root(c[0])], c[:]...)
	}
	middle := func(p []vec3, r int) (m vec3) {
		for _, i := range of[r] {
			m = m.add(p[i])
		}
		return m.mul(1 / float64(len(of[r])))
	}
	// what stays between the wings
	between, near := -1, size
	for _, r := range ids {
		if r == pair[0] || r == pair[1] {
			continue
		}
		sum := 0.0
		for _, p := range at {
			sum += middle(p, r).sub(mid(p, hinge).add(mid(p, other)).mul(0.5)).len()
		}
		if sum /= float64(len(at)); sum < near {
			between, near = r, sum
		}
	}
	// the wings spread out
	p, wide := at[0], 0.0
	for _, q := range at {
		if l := middle(q, pair[0]).sub(middle(q, pair[1])).len(); l > wide {
			p, wide = q, l
		}
	}
	axis := mid(p, hinge).add(mid(p, other)).mul(0.5)
	fore := p[hinge[1]].sub(p[hinge[0]]).along()
	if back {
		fore = fore.mul(-1)
	}
	out := middle(p, pair[0]).sub(axis)
	out = out.sub(fore.mul(out.dot(fore))).along()
	place := func(i int) (x, f float64) {
		v := p[i].sub(axis)
		f = v.dot(fore)
		return v.sub(fore.mul(f)).len(), f
	}
	far, lo, hi, thick := 0.0, math.Inf(1), math.Inf(-1), 0.0
	for _, r := range []int{pair[0], between} {
		for _, i := range of[r] {
			x, f := place(i)
			far, lo, hi = max(far, x), min(lo, f), max(hi, f)
			if r == between {
				thick = max(thick, x)
			}
		}
	}
	half := max(far, (hi-lo)/2) * 1.02
	if !(half > 0) {
		return nil, errWing
	}
	const fine = 4 * wingSize
	im := image.NewNRGBA(image.Rect(0, 0, fine, fine))
	paint := func(r int, x func(int) float64) error {
		for _, c := range faces {
			if root(c[0]) != r {
				continue
			}
			t := pic(c)
			if t == nil {
				return errors.New("its picture cannot be read")
			}
			var px, py [3]float64
			var m [3][2]float64
			for k, i := range c {
				_, f := place(i)
				px[k], py[k], m[k] = (0.5+x(i)/half/2)*fine, (0.5-(f-(hi+lo)/2)/half/2)*fine, uv(i)
			}
			for k := 0; k < 2; k++ {
				n := math.Floor((m[0][k] + m[1][k] + m[2][k]) / 3)
				m[0][k], m[1][k], m[2][k] = m[0][k]-n, m[1][k]-n, m[2][k]-n
			}
			full := (px[1]-px[0])*(py[2]-py[0]) - (px[2]-px[0])*(py[1]-py[0])
			if math.Abs(full) < 1e-9 {
				continue
			}
			x0, x1 := max(int(min(px[0], px[1], px[2])), 0), min(int(max(px[0], px[1], px[2]))+1, fine-1)
			y0, y1 := max(int(min(py[0], py[1], py[2])), 0), min(int(max(py[0], py[1], py[2]))+1, fine-1)
			for y := y0; y <= y1; y++ {
				for x := x0; x <= x1; x++ {
					u, v := float64(x)+0.5-px[0], float64(y)+0.5-py[0]
					b := (u*(py[2]-py[0]) - (px[2]-px[0])*v) / full
					c := ((px[1]-px[0])*v - u*(py[1]-py[0])) / full
					if a := 1 - b - c; a >= -1e-9 && b >= -1e-9 && c >= -1e-9 {
						s := sampled(t, a*m[0][0]+b*m[1][0]+c*m[2][0], a*m[0][1]+b*m[1][1]+c*m[2][1])
						if o := im.PixOffset(x, y); s[3] > 96 || s[3] > im.Pix[o+3] { // what is nearly see-through hides nothing
							copy(im.Pix[o:], s[:])
						}
					}
				}
			}
		}
		return nil
	}
	for _, side := range []float64{-1, 1} {
		if err := paint(pair[0], func(i int) float64 { x, _ := place(i); return side * x }); err != nil {
			return nil, err
		}
	}
	if between >= 0 && thick > 0 {
		k := bodyHalf * 2 * half / thick
		if err := paint(between, func(i int) float64 { return p[i].sub(axis).dot(out) * k }); err != nil {
			return nil, err
		}
	}
	small := image.NewNRGBA(image.Rect(0, 0, wingSize, wingSize))
	for y := 0; y < wingSize; y++ {
		for x := 0; x < wingSize; x++ {
			var s [4]float64
			for k := 0; k < 16; k++ {
				c := im.Pix[im.PixOffset(4*x+k&3, 4*y+k>>2):]
				a := float64(c[3])
				s[0], s[1], s[2], s[3] = s[0]+float64(c[0])*a, s[1]+float64(c[1])*a, s[2]+float64(c[2])*a, s[3]+a
			}
			if s[3] > 0 {
				copy(small.Pix[small.PixOffset(x, y):], []byte{byte(s[0]/s[3] + 0.5), byte(s[1]/s[3] + 0.5), byte(s[2]/s[3] + 0.5), byte(s[3]/16 + 0.5)})
			}
		}
	}
	if !sure && reach(small, wingSize/2, wingSize) > reach(small, 0, wingSize/2) { // the front wings reach further out
		for y := 0; y < wingSize/2; y++ {
			a, b := small.Pix[small.Stride*y:small.Stride*(y+1)], small.Pix[small.Stride*(wingSize-1-y):small.Stride*(wingSize-y)]
			for i := range a {
				a[i], b[i] = b[i], a[i]
			}
		}
	}
	if c := covered(small); c < 0.03 || c > 0.75 { // an insect has an outline
		return nil, errWing
	}
	bleed(small)
	return &wing{pic: small, front: 1, back: -1}, nil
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

// wholeInsects says that a swarm uses pictures of whole insects.
func (e Effect) wholeInsects() bool {
	return e.swarm() && (len(e.pictures()) > 0 || insectModels.MatchString(e.Src))
}

// pictures are the names of those a swarm or footprints want from the mods, or none.
func (e Effect) pictures() (l []string) {
	m := wingPictures.FindStringSubmatch(e.Src)
	if m == nil || !e.swarm() && !e.steps() {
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

const soleSize = 256

// soles puts the pictures of up to three soles side by side: for boots, for
// shoes and for bare feet.
func soles(names []string, pics map[string][]byte) (*image.NRGBA, int) {
	var all []*image.NRGBA
	for _, n := range names {
		if im, err := readPicture(pics[strings.ToLower(n)]); err == nil && len(all) < 3 {
			all = append(all, resize(im, soleSize, soleSize))
		}
	}
	if len(all) != min(len(names), 3) {
		return nil, 0 // one that is missing would give somebody the wrong shoes
	}
	out := image.NewNRGBA(image.Rect(0, 0, soleSize*len(all), soleSize))
	for i, im := range all {
		for y := 0; y < soleSize; y++ {
			copy(out.Pix[out.PixOffset(i*soleSize, y):], im.Pix[im.PixOffset(0, y):im.PixOffset(0, y)+4*soleSize])
		}
	}
	for i := 3; i < len(out.Pix); i += 4 {
		out.Pix[i] = 255
	}
	return out, len(all)
}

// wings makes the picture for a swarm, all kinds side by side, and says how the
// layer is to use it. Without a usable model the shader paints by itself.
func (g *Game) wings(e Effect, pics map[string][]byte) (file string, dds []byte, kinds int, front, back float64) {
	if l := e.pictures(); len(l) > 0 {
		im, n := insects(l, pics)
		if e.steps() {
			im, n = soles(l, pics)
		}
		if n == 0 {
			return
		}
		t := blank(sqxBGRA, im.Rect.Dx(), im.Rect.Dy(), 6)
		t.fill(im)
		dds = t.dds()
		return fmt.Sprintf("wings/%08x.dds", crc32.ChecksumIEEE(dds)), dds, n, 1, -1
	}
	m, whole := insectModels.FindStringSubmatch(e.Src), true
	if m == nil {
		m, whole = wingModels.FindStringSubmatch(e.Src), false
	}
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
		}, whole)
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
