package main

// Animations to and from Blender. What goes out is the model with one
// animation. What comes back is compared bone by bone with the game's own, and
// only bones that move differently are kept.

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// motionClip is an animation from another program: where bones are beside the
// ones they hang on, 30 times a second.
type motionClip struct {
	len    float32 // in pictures
	count  int     // the bones of the skeleton
	joints map[int][][10]float32
}

func (c *motionClip) pose(j int, t float32) (o [10]float32, ok bool) {
	l := c.joints[j]
	if len(l) == 0 {
		return o, false
	}
	return between(l, t), true
}

func between(l [][10]float32, t float32) (o [10]float32) {
	t = min(max(t, 0), float32(len(l)-1))
	i := min(int(t), len(l)-1)
	a, b, k := l[i], l[min(i+1, len(l)-1)], t-float32(i)
	for x := range o {
		o[x] = a[x] + (b[x]-a[x])*k
	}
	q := mixTurns([4]float32(a[3:7]), [4]float32(b[3:7]), k)
	copy(o[3:], q[:])
	return
}

// pack saves a clip as a .glb with nothing but the bones that move, each beside
// the one it hangs on, just as the game has them.
func (c *motionClip) pack() ([]byte, error) {
	var bin []byte
	views, accessors := []glbView{}, []glbAccessor{}
	put := func(v []float32, n int, kind string) int {
		at := len(views)
		views = append(views, glbView{ByteOffset: len(bin), ByteLength: 4 * len(v)})
		for _, x := range v {
			bin = binary.LittleEndian.AppendUint32(bin, math.Float32bits(x))
		}
		accessors = append(accessors, glbAccessor{BufferView: &at, ComponentType: 5126, Count: n, Type: kind})
		return at
	}
	var on []int
	for j := range c.joints {
		on = append(on, j)
	}
	sort.Ints(on)
	if len(on) == 0 {
		return nil, errors.New("nothing moves")
	}
	n := len(c.joints[on[0]])
	var clock []float32
	for i := 0; i < n; i++ {
		clock = append(clock, float32(i)/30)
	}
	times := put(clock, n, "SCALAR")
	accessors[times].Min, accessors[times].Max = clock[:1], clock[n-1:]
	var nodes, channels, samplers []obj
	var top []int
	for i, j := range on {
		nodes, top = append(nodes, obj{"name": fmt.Sprintf("b%d", j)}), append(top, i)
		for _, x := range []struct {
			path     string
			from, to int
			kind     string
		}{{"translation", 0, 3, "VEC3"}, {"rotation", 3, 7, "VEC4"}, {"scale", 7, 10, "VEC3"}} {
			var v []float32
			still := true
			for _, o := range c.joints[j] {
				v = append(v, o[x.from:x.to]...)
				for k := x.from; k < x.to; k++ {
					still = still && o[k] == c.joints[j][0][k]
				}
			}
			if still {
				nodes[i][x.path] = v[:x.to-x.from]
				continue
			}
			channels = append(channels, obj{"sampler": len(samplers), "target": obj{"node": i, "path": x.path}})
			samplers = append(samplers, obj{"input": times, "output": put(v, n, x.kind)})
		}
	}
	doc := obj{"asset": obj{"version": "2.0", "generator": "Hexam Editor"}, "scene": 0, "scenes": []obj{{"nodes": top}}, "nodes": nodes,
		"animations":  []obj{{"name": "motion", "channels": channels, "samplers": samplers, "extras": obj{"hexam": 1, "bones": c.count, "pictures": c.len}}},
		"bufferViews": views, "accessors": accessors, "buffers": []obj{{"byteLength": len(bin)}}}
	if len(channels) == 0 { // a program would complain about an empty list
		channels = append(channels, obj{"sampler": 0, "target": obj{"node": 0, "path": "translation"}})
		at := put(slicesRepeat(nodes[0]["translation"].([]float32), n), n, "VEC3")
		doc["animations"].([]obj)[0]["channels"], doc["animations"].([]obj)[0]["samplers"] = channels, []obj{{"input": times, "output": at}}
		doc["bufferViews"], doc["accessors"], doc["buffers"] = views, accessors, []obj{{"byteLength": len(bin)}}
	}
	return packGLB(doc, bin)
}

func slicesRepeat(v []float32, n int) (l []float32) {
	for i := 0; i < n; i++ {
		l = append(l, v...)
	}
	return
}

// readClip reads what pack wrote.
func readClip(d []byte) (c *motionClip, err error) {
	defer homGuard(&err)
	g, err := openGLB(d)
	if err != nil {
		return nil, err
	}
	var x struct {
		Hexam, Bones int
		Pictures     float32
	}
	if len(g.doc.Animations) == 1 {
		json.Unmarshal(g.doc.Animations[0].Extras, &x)
	}
	if x.Hexam != 1 || x.Bones < 1 || x.Bones > 4096 || !(x.Pictures >= 0 && x.Pictures < maxPictures) {
		return nil, errors.New("this animation has to be brought in on the Animations page first, so that it fits the skeleton of the game")
	}
	c = &motionClip{x.Pictures, x.Bones, map[int][][10]float32{}}
	m := g.moves(0)
	n := int(math.Ceil(float64(x.Pictures)-1e-4)) + 1
	if len(g.doc.Nodes) > x.Bones || len(g.doc.Nodes)*n > 2_000_000 {
		return nil, errors.New("this animation is for another skeleton, or too long")
	}
	for i, node := range g.doc.Nodes {
		j := numbered(boneNo, node.Name)
		if c.joints[j] != nil || j < 0 || j >= x.Bones {
			return nil, errors.New("this animation is for another skeleton")
		}
		for p := 0; p < n; p++ {
			c.joints[j] = append(c.joints[j], m.at(i, float64(p)/30))
		}
	}
	return c, nil
}

// glbMoves is how the nodes of a file move in one animation.
type glbMoves struct {
	g          *glbFile
	node       map[int]*[3]*glbCurve
	start, end float64
}

type glbCurve struct {
	t, v []float64
	each int
	step bool
}

func (g *glbFile) moves(n int) *glbMoves {
	bad := func() { panic(homShort{}) }
	a := g.doc.Animations[n]
	m := &glbMoves{g: g, node: map[int]*[3]*glbCurve{}, start: math.Inf(1), end: math.Inf(-1)}
	seen := map[int]*glbCurve{}
	for _, c := range a.Channels {
		k, ok := map[string]int{"translation": 0, "rotation": 1, "scale": 2}[c.Target.Path]
		if !ok || c.Target.Node == nil {
			continue
		}
		if c.Sampler < 0 || c.Sampler >= len(a.Samplers) || *c.Target.Node < 0 || *c.Target.Node >= len(g.doc.Nodes) {
			bad()
		}
		u := seen[c.Sampler]
		if u == nil {
			s := a.Samplers[c.Sampler]
			u = &glbCurve{t: g.numbers(s.Input, 1), each: 3, step: s.Interpolation == "STEP"}
			if k == 1 {
				u.each = 4
			}
			u.v = g.numbers(s.Output, u.each)
			if s.Interpolation == "CUBICSPLINE" { // the values without their slopes
				var v []float64
				for i := u.each; i+u.each <= len(u.v); i += 3 * u.each {
					v = append(v, u.v[i:i+u.each]...)
				}
				u.v = v
			}
			if len(u.t) == 0 || len(u.v) != len(u.t)*u.each || !sort.Float64sAreSorted(u.t) {
				bad()
			}
			seen[c.Sampler] = u
		}
		if u.each != map[int]int{0: 3, 1: 4, 2: 3}[k] {
			bad()
		}
		if m.node[*c.Target.Node] == nil {
			m.node[*c.Target.Node] = &[3]*glbCurve{}
		}
		m.node[*c.Target.Node][k] = u
		m.start, m.end = min(m.start, u.t[0]), max(m.end, u.t[len(u.t)-1])
	}
	return m
}

func (u *glbCurve) at(t float64) []float64 {
	i := sort.SearchFloat64s(u.t, t+1e-9) - 1
	n := len(u.t)
	if i < 0 {
		return u.v[:u.each]
	}
	a := u.v[i*u.each : (i+1)*u.each]
	if i >= n-1 || u.step || u.t[i+1] <= u.t[i] {
		return a
	}
	b, k := u.v[(i+1)*u.each:], max(0, (t-u.t[i])/(u.t[i+1]-u.t[i]))
	o := make([]float64, u.each)
	sign := 1.0
	if u.each == 4 && a[0]*b[0]+a[1]*b[1]+a[2]*b[2]+a[3]*b[3] < 0 {
		sign = -1
	}
	for x := range o {
		o[x] = a[x] + (sign*b[x]-a[x])*k
	}
	return o
}

func (m *glbMoves) at(n int, t float64) (o [10]float32) {
	o = m.g.doc.Nodes[n].place().trs()
	if x := &m.g.doc.Nodes[n]; len(x.Matrix) != 16 { // as it is written, without the way through a matrix
		for i, v := range x.Translation {
			o[min(i, 2)] = float32(v)
		}
		for i, v := range x.Rotation {
			o[3+min(i, 3)] = float32(v)
		}
		for i, v := range x.Scale {
			o[7+min(i, 2)] = float32(v)
		}
	}
	if c := m.node[n]; c != nil {
		for k, u := range c {
			if u != nil {
				for i, v := range u.at(t) {
					o[[3]int{0, 3, 7}[k]+i] = float32(v)
				}
			}
		}
	}
	return
}

// stretches are the sizes that bones have in the game while the body stands.
// Other programs do not keep them, so they are taken out on the way there.
func (s *shape) stretches() (l []mat4) {
	for _, m := range s.places() {
		b, ok := m.plain().back()
		if !ok {
			b = identity
		}
		l = append(l, m.times(b))
	}
	return
}

// clipFrom finds the bones that move in another way in a file from another
// program than in the game.
func (s *homSet) clipFrom(i int, body *shape, d []byte) (c *motionClip, notes []string, err error) {
	defer homGuard(&err)
	m := s.Motions[i]
	if len(m.tracks) != len(s.Joints) {
		return nil, nil, errors.New("this animation has no motion")
	}
	if body.joints != len(s.Joints) {
		return nil, nil, errors.New("this model has another skeleton")
	}
	g, err := openGLB(d)
	if err != nil {
		return nil, nil, err
	}
	doc := &g.doc
	pick := -1
	var names []string
	for k, a := range doc.Animations {
		names = append(names, a.Name)
		if pick < 0 && strings.EqualFold(a.Name, m.Name) {
			pick = k
		}
	}
	if len(names) == 0 {
		return nil, nil, errors.New("there is no animation in this file. When you export it, leave Animation ticked")
	}
	if pick < 0 {
		for k, a := range doc.Animations { // Blender adds to a name that it has already
			if pick < 0 && strings.HasPrefix(strings.ToLower(a.Name), strings.ToLower(m.Name)) {
				pick = k
			}
		}
	}
	if pick < 0 {
		if len(names) > 1 {
			return nil, nil, fmt.Errorf("there are several animations in this file (%s) and none is called %s", strings.Join(names[:min(len(names), 6)], ", "), m.Name)
		}
		pick = 0
	}
	node := map[int]int{} // by bone
	over := map[int]int{}
	for n, x := range doc.Nodes {
		if j := numbered(boneNo, x.Name); j >= 0 && j < len(s.Joints) {
			if _, twice := node[j]; !twice {
				node[j] = n
			}
		}
		for _, k := range x.Children {
			if k < 0 || k >= len(doc.Nodes) || k == n {
				panic(homShort{})
			}
			if _, twice := over[k]; twice {
				panic(homShort{})
			}
			over[k] = n
		}
	}
	if len(node)*2 < len(s.Joints) {
		return nil, nil, errors.New("the bones of the game are not in this file. Their names begin with b and a number, and have to stay")
	}
	if len(node) < len(s.Joints) {
		notes = append(notes, fmt.Sprintf("%d bones are missing in this file, and move as they did", len(s.Joints)-len(node)))
	}
	mv := g.moves(pick)
	if len(mv.node) == 0 || mv.end < mv.start {
		return nil, nil, errors.New("nothing moves in this animation")
	}
	long := (mv.end - mv.start) * 30
	if math.Abs(long-float64(m.Len)) < 1.3 { // other programs count whole pictures of their own
		long = float64(m.Len)
	}
	if long > maxPictures-2 {
		return nil, nil, errors.New("this animation is longer than three minutes")
	}
	c = &motionClip{float32(long), len(s.Joints), map[int][][10]float32{}}
	if c.len != m.Len {
		notes = append(notes, fmt.Sprintf("it takes %.1f seconds now, and took %.1f", long/30, m.Len/30))
	}
	stretch := body.stretches()
	n := int(math.Ceil(long-1e-4)) + 1
	all := make([][][10]float32, len(s.Joints))
	diff := make([]bool, len(s.Joints))
	for p := 0; p < n; p++ {
		t := mv.start + min(float64(p), long)/30
		world := map[int]mat4{}
		var place func(k, deep int) mat4
		place = func(k, deep int) mat4 {
			if w, ok := world[k]; ok {
				return w
			}
			if deep > 1000 {
				panic(homShort{})
			}
			w := matOf(mv.at(k, t))
			if q, ok := over[k]; ok {
				w = w.times(place(q, deep+1))
			}
			world[k] = w
			return w
		}
		now := make([]mat4, len(s.Joints))
		for j, x := range s.Joints {
			was := s.pose(m, j, min(float32(p), m.Len))
			up := identity
			if x.Parent >= 0 {
				up = now[x.Parent]
			}
			o := was
			if k, ok := node[j]; ok {
				now[j] = stretch[j].times(place(k, 0).mirrored())
				if back, ok := up.back(); ok {
					o = now[j].times(back).trs()
				}
			} else {
				now[j] = matOf(was).times(up)
			}
			for _, v := range o {
				if v != v || v > 1e5 || v < -1e5 {
					return nil, nil, fmt.Errorf("%s is too far away in this file", x.Name)
				}
			}
			all[j] = append(all[j], o)
			diff[j] = diff[j] || c.len != m.Len || otherPose(o, was)
		}
	}
	for j, d := range diff {
		if d {
			c.joints[j] = all[j]
		}
	}
	if len(c.joints) == 0 {
		return nil, nil, errors.New("this animation is the same as in the game, so there is nothing to bring in")
	}
	return c, notes, nil
}

// otherPose tells whether a bone was really moved, and not only rounded.
func otherPose(a, b [10]float32) bool {
	dot := float64(a[3]*b[3] + a[4]*b[4] + a[5]*b[5] + a[6]*b[6])
	la, lb := float64(a[3]*a[3]+a[4]*a[4]+a[5]*a[5]+a[6]*a[6]), float64(b[3]*b[3]+b[4]*b[4]+b[5]*b[5]+b[6]*b[6])
	if dot*dot < la*lb*(1-4e-6) { // a quarter of a degree
		return true
	}
	for k := 0; k < 3; k++ {
		if d := a[k] - b[k]; d > 1e-3 || d < -1e-3 {
			return true
		}
		if d := a[7+k] - b[7+k]; d > .003*max(1, b[7+k]) || d < -.003*max(1, b[7+k]) {
			return true
		}
	}
	return false
}

// animFor is a model with one animation, to work on in another program.
func (s *homSet) animFor(p *motionPlan, body *shape) (a *glbAnim, err error) {
	defer homGuard(&err)
	if body.joints != len(s.Joints) {
		return nil, errors.New("this model has another skeleton")
	}
	a = &glbAnim{name: p.m.Name, poses: make([][][10]float32, len(s.Joints))}
	var back []mat4
	for _, m := range body.stretches() {
		b, ok := m.back()
		if !ok {
			b = identity
		}
		back = append(back, b)
	}
	for i, n := 0, p.pictures(); i < n; i++ {
		t := min(float32(i), p.len)
		a.times = append(a.times, t/30)
		w := s.places(func(j int) [10]float32 { return p.own(j, t) })
		for j := range w {
			w[j] = back[j].times(w[j])
		}
		for j, x := range s.Joints {
			l := w[j]
			if x.Parent >= 0 {
				if b, ok := w[x.Parent].back(); ok {
					l = l.times(b)
				}
			}
			o := l.mirrored().trs()
			if i > 0 {
				q := a.poses[j][i-1]
				if o[3]*q[3]+o[4]*q[4]+o[5]*q[5]+o[6]*q[6] < 0 {
					for k := 3; k < 7; k++ {
						o[k] = -o[k]
					}
				}
			}
			a.poses[j] = append(a.poses[j], o)
		}
	}
	return a, nil
}
