package main

// Changing how the game's characters move: bones that are larger, further away
// or turned, in one animation or in all of them, at a moment or all the time,
// and whole animations from another program.
//
// The size and the place of a bone are in the animations and not in the model,
// so this is also where a skeleton gets other proportions. What hangs on a bone
// takes over its size, and the models need no change.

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

// motionLine is a line of an [animation] section.
type motionLine struct {
	key    string // as it is written
	motion string // or none, for all
	what   string // whole, from, size, move, length, turn
	bones  string
	at     float32 // the picture, or -1 for all the time
	v      [3]float32
	file   string
	clip   []byte
}

const motionHelp = "a line in an [animation] section is: whole = 0.8, size BONES = 1.2, or ANIMATION > turn BONES @ 12 = 20 0 0 (turn, move, size or length), or ANIMATION > from = motions/x.glb"

func parseMotionLine(key, op, val string) (l motionLine, err error) {
	bad := errors.New(motionHelp)
	l.at, l.key = -1, key
	rest := key
	if i := strings.LastIndex(key, ">"); i >= 0 {
		l.motion, rest = strings.TrimSpace(key[:i]), strings.TrimSpace(key[i+1:])
		if l.motion == "" {
			return l, bad
		}
	}
	if op != "=" {
		return l, bad
	}
	var many bool
	l.what, l.bones, many = strings.Cut(rest, " ")
	switch l.what {
	case "from":
		l.file = val
		if many || l.motion == "" {
			return l, bad
		}
		return l, nil
	case "whole":
		if many || l.motion != "" {
			return l, bad
		}
		l.v, err = three(val, true)
		if err == nil && (l.v[0] != l.v[1] || l.v[1] != l.v[2] || l.v[0] < .05 || l.v[0] > 20) {
			err = errors.New("the size of the whole character is one number from 0.05 to 20")
		}
		return l, err
	case "size", "length", "move", "turn":
	default:
		return l, bad
	}
	if b, at, ok := strings.Cut(l.bones, "@"); ok {
		f, e := strconv.ParseFloat(strings.TrimSpace(at), 32)
		if e != nil || !(f >= 0 && f <= maxPictures) || l.motion == "" {
			return l, errors.New("the moment behind @ is a number of pictures, 30 to a second, and needs the name of an animation in front")
		}
		l.bones, l.at = b, float32(f)
	}
	if l.bones = strings.TrimSpace(l.bones); l.bones == "" {
		return l, bad
	}
	if l.what == "turn" {
		var ok bool
		if l.v, ok = degrees(val); !ok {
			return l, errors.New("a turn needs three numbers, in degrees, such as 20 0 -5")
		}
		return l, nil
	}
	l.v, err = three(val, l.what != "move")
	return l, err
}

func degrees(v string) (out [3]float32, ok bool) {
	w := strings.Fields(strings.ReplaceAll(v, ",", " "))
	if len(w) != 3 {
		return out, false
	}
	for i := range out {
		f, err := strconv.ParseFloat(w[i], 32)
		if err != nil || !(math.Abs(f) <= 3600) {
			return out, false
		}
		out[i] = float32(f)
	}
	return out, true
}

// bones reads names and numbers of bones, such as: Left_Clavicle 12 14-20
func (s *homSet) bones(list string) (l []int, err error) {
	for _, w := range strings.Fields(strings.ReplaceAll(list, ",", " ")) {
		if n, e := jointList(w, len(s.Joints)); e == nil {
			l = append(l, n...)
			continue
		}
		at := -1
		for i, j := range s.Joints {
			if strings.EqualFold(j.Name, w) {
				if at >= 0 {
					return nil, fmt.Errorf("more than one bone is called %s, so its number has to be used", w)
				}
				at = i
			}
		}
		if at < 0 {
			return nil, fmt.Errorf("there is no bone %s; there are 0 to %d, and their names", w, len(s.Joints)-1)
		}
		l = append(l, at)
	}
	slices.Sort(l)
	if l = slices.Compact(l); len(l) == 0 {
		return nil, errors.New("the bones are missing")
	}
	return
}

// find looks for an animation: by its name, or as "number 12".
func (s *homSet) find(name string) (int, error) {
	if n, ok := strings.CutPrefix(strings.ToLower(name), "number "); ok {
		if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil && i >= 0 && i < len(s.Motions) {
			return i, nil
		}
	}
	at := -1
	for i, m := range s.Motions {
		if strings.EqualFold(m.Name, name) {
			if at >= 0 {
				return -1, fmt.Errorf("more than one animation is called %s, so its number has to be used, as in: number %d", name, i)
			}
			at = i
		}
	}
	if at < 0 {
		return -1, fmt.Errorf("there is no animation %s here", name)
	}
	return at, nil
}

// check tells whether a line fits these animations.
func (s *homSet) check(l motionLine) error {
	if l.motion != "" {
		i, err := s.find(l.motion)
		if err != nil {
			return err
		}
		if len(s.Motions[i].tracks) != len(s.Joints) {
			return errors.New("this animation has no motion")
		}
		if l.at > s.Motions[i].Len+1 && l.at > 60 {
			return fmt.Errorf("the animation ends at picture %.0f", s.Motions[i].Len)
		}
	}
	if l.what == "from" {
		c, err := readClip(l.clip)
		if err == nil && c.count != len(s.Joints) {
			err = fmt.Errorf("%s was made for a skeleton with %d bones and this one has %d", l.file, c.count, len(s.Joints))
		}
		return err
	}
	if l.bones != "" {
		_, err := s.bones(l.bones)
		return err
	}
	return nil
}

// moved is change, which takes a moment, with the last results kept.
func (g *Game) moved(d []byte, lines []motionLine) ([]byte, error) {
	h := sha256.New()
	h.Write(d)
	for _, l := range lines {
		fmt.Fprintf(h, "\n%q %v %x", l.key, l.v, sha256.Sum256(l.clip))
	}
	key := hex.EncodeToString(h.Sum(nil))
	for _, k := range g.motions {
		if k.key == key {
			return k.d, nil
		}
	}
	s, err := parseAnim(d)
	if err != nil {
		return nil, err
	}
	out, err := s.change(lines)
	if err != nil {
		return nil, err
	}
	if g.motions = append(g.motions, keptModel{key, out, nil}); len(g.motions) > 6 {
		g.motions = append(g.motions[:0:0], g.motions[1:]...)
	}
	return out, nil
}

// nameFor is how a line calls an animation.
func (s *homSet) nameFor(i int) string {
	n := s.Motions[i].Name
	if at, err := s.find(n); err != nil || at != i || strings.ContainsAny(n, "#=>\"") || strings.TrimSpace(n) != n || strings.HasPrefix(n, "[") {
		return fmt.Sprintf("number %d", i)
	}
	return n
}

// layer is one change to some bones, the same all the time or with keys.
type layer struct {
	what  string
	bones string
	keys  []motionLine
}

// value is what a layer says at a moment: it goes gently from key to key.
func (y *layer) value(t float32) [3]float32 {
	k := y.keys
	if t <= k[0].at || len(k) == 1 {
		return k[0].v
	}
	for i := 1; i < len(k); i++ {
		if t < k[i].at {
			u := (t - k[i-1].at) / (k[i].at - k[i-1].at)
			u = u * u * (3 - 2*u)
			var v [3]float32
			for x := range v {
				v[x] = k[i-1].v[x] + (k[i].v[x]-k[i-1].v[x])*u
			}
			return v
		}
	}
	return k[len(k)-1].v
}

// motionPlan is what happens to one animation.
type motionPlan struct {
	s      *homSet
	m      *homMotion
	len    float32
	clip   *motionClip
	layers map[int][]*layer
	whole  float32
	root   int          // carries somebody through the world
	centre int          // the hips, when the root stays where it is
	high   float32      // how high those are when somebody stands
	free   map[int]bool // what is made smaller by itself: all others hang on it
}

// plan reads the lines for one animation. own says which lines count: those
// for all, those of this animation, or both.
func (s *homSet) plan(i int, lines []motionLine, own, all bool) (*motionPlan, error) {
	m := s.Motions[i]
	if len(m.tracks) != len(s.Joints) {
		return nil, errors.New("this animation has no motion")
	}
	p := &motionPlan{s: s, m: m, len: m.Len, layers: map[int][]*layer{}, whole: 1, root: m.root, centre: -1}
	var order []*layer
	for pass := 0; pass < 2; pass++ { // first what is for all
		for _, l := range lines {
			if (l.motion == "") != (pass == 0) || pass == 0 && !all || pass == 1 && !own {
				continue
			}
			if pass == 1 {
				if n, err := s.find(l.motion); err != nil {
					return nil, err
				} else if n != i {
					continue
				}
			}
			switch l.what {
			case "whole":
				p.whole = l.v[0]
				continue
			case "from":
				c, err := readClip(l.clip)
				if err != nil {
					return nil, err
				}
				if c.count != len(s.Joints) {
					return nil, fmt.Errorf("%s was made for a skeleton with %d bones and this one has %d", l.file, c.count, len(s.Joints))
				}
				p.clip, p.len = c, c.len
				continue
			}
			var y *layer
			for _, x := range order {
				if x.what == l.what && strings.EqualFold(x.bones, l.bones) && l.at >= 0 && x.keys[0].at >= 0 && x.keys[0].motion != "" {
					y = x
				}
			}
			if y != nil {
				y.keys = append(y.keys, l)
				continue
			}
			on, err := s.bones(l.bones)
			if err != nil {
				return nil, err
			}
			y = &layer{l.what, l.bones, []motionLine{l}}
			order = append(order, y)
			for _, j := range on {
				p.layers[j] = append(p.layers[j], y)
			}
		}
	}
	for _, y := range order {
		sort.SliceStable(y.keys, func(a, b int) bool { return y.keys[a].at < y.keys[b].at })
		k := y.keys[:1]
		for _, l := range y.keys[1:] {
			if l.at == k[len(k)-1].at {
				k[len(k)-1] = l
			} else {
				k = append(k, l)
			}
		}
		y.keys = k
	}
	if p.whole != 1 {
		p.shrinkAt()
	}
	return p, nil
}

// shrinkAt finds the bones to change when somebody gets another size as a
// whole: the root itself, so that he still walks as far, and all that does not
// hang on it.
func (p *motionPlan) shrinkAt() {
	s := p.s
	usual := -1
	for _, m := range s.Motions { // some scenes name no root; there it stays at the beginning of the world
		if m.root >= 0 {
			usual = m.root
			break
		}
	}
	p.free = map[int]bool{}
	if p.root < 0 && usual >= 0 {
		kids := make([]int, len(s.Joints))
		for i := len(kids) - 1; i > 0; i-- {
			if q := s.Joints[i].Parent; q >= 0 {
				kids[q] += kids[i] + 1
			}
		}
		for i, j := range s.Joints {
			if j.Parent == usual && (p.centre < 0 || kids[i] > kids[p.centre]) {
				p.centre = i
			}
		}
		if p.centre >= 0 {
			for _, m := range s.Motions {
				if m.root == usual && len(m.tracks) > 0 {
					p.high = s.pose(m, p.centre, 0)[1]
					break
				}
			}
		}
	}
	top := p.root
	if top < 0 {
		top = usual
	}
	over := map[int]bool{} // what the root hangs on
	for j := top; j >= 0; j = s.Joints[j].Parent {
		over[j] = true
	}
	for i, j := range s.Joints {
		if (j.Parent < 0 || over[j.Parent] && j.Parent != top) && (!over[i] || i == top) {
			p.free[i] = true
		}
	}
	if top >= 0 {
		p.free[top] = true
	}
	p.root = top
}

func eulerTurn(v [3]float32) (q [4]float64) {
	q = [4]float64{0, 0, 0, 1}
	for i, a := range v {
		x := [4]float64{3: math.Cos(float64(a) * math.Pi / 360)}
		x[i] = math.Sin(float64(a) * math.Pi / 360)
		q = turnBy(x, q)
	}
	return
}

// turnBy is first b and then a.
func turnBy(a, b [4]float64) [4]float64 {
	return [4]float64{a[3]*b[0] + a[0]*b[3] + a[1]*b[2] - a[2]*b[1], a[3]*b[1] - a[0]*b[2] + a[1]*b[3] + a[2]*b[0],
		a[3]*b[2] + a[0]*b[1] - a[1]*b[0] + a[2]*b[3], a[3]*b[3] - a[0]*b[0] - a[1]*b[1] - a[2]*b[2]}
}

// own is where a joint is with all changes but the size of the whole.
func (p *motionPlan) own(j int, t float32) [10]float32 {
	o, ok := [10]float32{}, false
	if p.clip != nil {
		o, ok = p.clip.pose(j, t)
	}
	if !ok {
		o = p.s.pose(p.m, j, t)
	}
	for _, y := range p.layers[j] {
		v := y.value(t)
		switch y.what {
		case "move":
			for k := range v {
				o[k] += v[k]
			}
		case "length":
			for k := range v {
				o[k] *= v[k]
			}
		case "size":
			for k := range v {
				o[7+k] *= v[k]
			}
		case "turn": // around its own axes
			q := turnBy([4]float64{float64(o[3]), float64(o[4]), float64(o[5]), float64(o[6])}, eulerTurn(v))
			for k := range q {
				o[3+k] = float32(q[k])
			}
		}
	}
	return o
}

// middle is the point on the ground that stays when the whole gets smaller. In
// most animations the game moves somebody by itself, and that is the beginning.
func (p *motionPlan) middle(t float32) (r [3]float32) {
	if p.centre < 0 {
		return
	}
	c := p.own(p.centre, t)
	up := c[1] - p.high // sitting down is not flying
	if up > 0 {
		up = max(0, up-.5)
	} else {
		up = min(0, up+.5)
	}
	return [3]float32{c[0], up, c[2]}
}

func (p *motionPlan) pose(j int, t float32) [10]float32 {
	o := p.own(j, t)
	if p.whole == 1 || !p.free[j] {
		return o
	}
	r := p.middle(t)
	for k := range r {
		if j != p.root || p.centre >= 0 {
			o[k] = r[k] + (o[k]-r[k])*p.whole
		}
		o[7+k] *= p.whole
	}
	return o
}

func (p *motionPlan) changed() (l []int) {
	for j := range p.s.Joints {
		if len(p.layers[j]) > 0 || p.whole != 1 && p.free[j] || p.clip != nil && p.clip.joints[j] != nil {
			l = append(l, j)
		}
	}
	return
}

func (p *motionPlan) pictures() int { return min(int(math.Ceil(float64(p.len)-1e-4))+1, maxPictures) }

// world works out where all joints are, in the space of the character.
func (s *homSet) places(pose func(j int) [10]float32) []mat4 {
	w := make([]mat4, len(s.Joints))
	for j, x := range s.Joints {
		o := pose(j)
		w[j] = matOf(o)
		if x.Parent >= 0 {
			w[j] = w[j].times(w[x.Parent])
		}
	}
	return w
}

func matOf(o [10]float32) mat4 {
	f := func(l []float32) (r []float64) {
		for _, v := range l {
			r = append(r, float64(v))
		}
		return
	}
	return fromTRS(f(o[:3]), f(o[3:7]), f(o[7:]))
}

// bakePlan writes out an animation with its changes, as bake does.
func (s *homSet) bakePlan(p *motionPlan) (b []byte, err error) {
	defer homGuard(&err)
	n := p.pictures()
	b = make([]byte, 0, n*len(s.Joints)*40)
	for i := 0; i < n; i++ {
		t := min(float32(i), p.len)
		for j := range s.Joints {
			for _, v := range p.pose(j, t) {
				if v != v || v > 1e6 || v < -1e6 {
					v = 0
				}
				b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
			}
		}
	}
	return b, nil
}

// ------------------------------------------------------------- writing them

// packTrack writes a joint in every picture. What does not change is there once.
func packTrack(l [][10]float32, flags uint16) (b []byte) {
	le := binary.LittleEndian
	same := func(from, to int, by float32) bool {
		for _, o := range l[1:] {
			for k := from; k < to; k++ {
				if d := o[k] - l[0][k]; d > by || d < -by {
					return false
				}
			}
		}
		return true
	}
	for i := 1; i < len(l); i++ { // turns that are the same can have other signs
		dot := float32(0)
		for k := 3; k < 7; k++ {
			dot += l[i][k] * l[i-1][k]
		}
		if dot < 0 {
			for k := 3; k < 7; k++ {
				l[i][k] = -l[i][k]
			}
		}
	}
	fl := flags & 0x1f00 // how it is turned to the viewer
	var still []byte
	f32 := func(b []byte, v ...float32) []byte {
		for _, x := range v {
			b = le.AppendUint32(b, math.Float32bits(x))
		}
		return b
	}
	part := func(from, to int, moves, none uint16, rest []float32) {
		if !same(from, to, 1e-6) {
			fl |= moves
		} else if v := l[0][from:to]; slices.Equal(v, rest) {
			fl |= none
		} else {
			still = f32(still, v...)
		}
	}
	part(0, 3, 1, 8, []float32{0, 0, 0})
	part(3, 7, 2, 0x10, []float32{0, 0, 0, 1})
	part(7, 10, 4, 0x20, []float32{1, 1, 1})
	if fl&7 == 0 {
		return append(le.AppendUint32(nil, uint32(fl|0x8000)<<16), still...)
	}
	if fl&2 != 0 { // three short numbers, or four long ones where the missing one would be rough
		fl |= 0x80
		for _, o := range l {
			if o[6] < .3 && o[6] > -.3 {
				fl = fl&^0x80 | 0x40
			}
		}
	}
	b = append(le.AppendUint32(nil, uint32(len(l))|uint32(fl)<<16), still...)
	b = f32(b, 0) // where it begins
	for _, o := range l {
		if fl&1 != 0 {
			b = f32(b, o[:3]...)
		}
		if fl&0x40 != 0 {
			b = f32(b, o[3:7]...)
		} else if fl&2 != 0 {
			n := math.Sqrt(float64(o[3]*o[3] + o[4]*o[4] + o[5]*o[5] + o[6]*o[6]))
			for k := 3; k < 6; k++ {
				v := int(math.Round(float64(o[k]) / n * 32767))
				if k == 3 { // the last bit tells whether the fourth number is below zero
					v &^= 1
					if o[6] < 0 {
						v |= 1
					}
				}
				b = le.AppendUint16(b, uint16(int16(min(max(v, -32767), 32767))))
			}
		}
		if fl&4 != 0 {
			b = f32(b, o[7:]...)
		}
	}
	return
}

// refs are the places in a track that say where its values are, if it has such.
func (s *homSet) refs(track, p, count int, fl uint16) (l []int) {
	if fl&0x4000 == 0 {
		return
	}
	step := 4
	switch {
	case fl&0x2000 != 0 && fl&0x8000 != 0:
		p += 4 + 8*(&cursor{s.d, p}).n(8)
	case fl&0x2000 != 0:
		p, step = p+4, 8
	case fl&0x8000 == 0:
		p += 4
	}
	for i := 0; i < count; i++ {
		l = append(l, p+i*step)
	}
	return
}

// gap finds where new data can go: before the curves at the end, which are
// counted, and behind all that others point to.
func (s *homSet) gap(k *homBank) (at int, err error) {
	odd := errors.New("these animations are packed in a way that is not known yet, so they cannot be changed")
	at = k.size
	for _, o := range k.curve {
		p := k.base + int(o)
		c := &cursor{s.d, p}
		c.h()
		fl := c.h()
		c.skip(4)
		if (&cursor{s.d, p + 4}).u() == 0x5645434e { // it says how many numbers each value has
			c.skip(4)
		}
		begin := int(o)
		if fl&0xe000 == 0xa000 || fl&0xe000 == 0xe000 { // the lengths of its steps are in front of it
			most := -1
			for n := c.n(8); n > 0; n-- {
				w := c.h()
				c.skip(6)
				if w&0x8000 == 0 {
					most = max(most, int(w>>10&31))
				}
			}
			begin -= 4 * (most + 1)
		}
		at = min(at, begin)
	}
	if at < 0 {
		return 0, odd
	}
	below := func(l []int) bool {
		for _, p := range l {
			if int((&cursor{s.d, p}).u()) >= at {
				return false
			}
		}
		return true
	}
	for _, o := range k.curve {
		p := k.base + int(o)
		c := &cursor{s.d, p}
		n, fl := int(c.h()), c.h()
		q := p + 8
		if c.u() == 0x5645434e {
			q += 4
		}
		if fl&0xe000 == 0xc000 || fl&0xe000 == 0xe000 || fl&0xe000 == 0x6000 || fl&0xe000 == 0x4000 {
			if !below(s.refs(p, q, n, fl)) {
				return 0, odd
			}
		}
	}
	for _, o := range k.rooms {
		p := k.base + int(o)
		c := &cursor{s.d, p}
		n, fl := int(c.h()), c.h()
		if int(o) >= at || !below(s.refs(p, p+4, n, fl)) {
			return 0, odd
		}
	}
	for _, o := range k.tracks {
		p := k.base + int(o)
		c := &cursor{s.d, p}
		n, fl := int(c.h()), c.h()
		q := p + 4
		for _, x := range [3][2]int{{1 | 8, 12}, {2 | 0x10, 16}, {4 | 0x20, 12}} {
			if int(fl)&x[0] == 0 {
				q += x[1]
			}
		}
		if int(o) >= at || fl&0xc7 != 0 && !below(s.refs(p, q, n, fl)) {
			return 0, odd
		}
	}
	return at, nil
}

// roomAt reads the ball (middle and radius) and the box that somebody fits in.
func (s *homSet) roomAt(m *homMotion, t float32) (o [10]float32, ok bool) {
	k := s.banks[m.bank]
	if m.room < 0 || m.room >= len(k.rooms) {
		return
	}
	at := k.base + int(k.rooms[m.room])
	c := &cursor{s.d, at}
	count, fl := int(c.h()), c.h()
	size := 40
	if fl&0x4000 != 0 {
		size = 4
	}
	a, b, f := s.between(at, at+4, count, fl, size, t)
	if fl&0x4000 != 0 {
		a, b = k.base+int((&cursor{s.d, a}).u()), k.base+int((&cursor{s.d, b}).u())
	}
	u, v := (&cursor{s.d, a}).fs(10), (&cursor{s.d, b}).fs(10)
	for i := range o {
		o[i] = u[i] + (v[i]-u[i])*f
	}
	return o, true
}

// grown is the room somebody needs after the changes: by how far joints are
// away from where they were.
func (p *motionPlan) grown(o [10]float32, t float32, more float32) [10]float32 {
	if p.whole != 1 {
		r := p.middle(t)
		for k := range r {
			for _, i := range [3]int{0, 4, 7} {
				o[i+k] = r[k] + (o[i+k]-r[k])*p.whole
			}
		}
		o[3] *= p.whole
	}
	o[3] += more
	for k := 0; k < 3; k++ {
		o[4+k] -= more
		o[7+k] += more
	}
	return o
}

// further is how far joints get away from where they were, with what hangs on
// them.
func (p *motionPlan) further() float32 {
	if len(p.layers) == 0 && p.clip == nil {
		return 0
	}
	far := 0.0
	n := p.pictures()
	for i := 0; i < n; i += max(1, n/12) {
		t := min(float32(i), p.len)
		was := p.s.places(func(j int) [10]float32 { return p.s.pose(p.m, j, min(t, p.m.Len)) })
		now := p.s.places(func(j int) [10]float32 { return p.own(j, t) })
		if p.root >= 0 { // the game takes the root's own way out
			for _, w := range [][]mat4{was, now} {
				r := w[p.root]
				for j := range w {
					for k := 12; k < 15; k++ {
						w[j][k] -= r[k]
					}
				}
			}
		}
		for j := range now {
			d, size := 0.0, 0.0
			for k := 12; k < 15; k++ {
				d += (now[j][k] - was[j][k]) * (now[j][k] - was[j][k])
			}
			long := func(m mat4) float64 { return math.Sqrt(m[0]*m[0] + m[1]*m[1] + m[2]*m[2]) }
			if a := long(was[j]); a > 1e-6 {
				size = max(0, long(now[j])/a-1)
			}
			far = max(far, math.Sqrt(d)+.4*size)
		}
	}
	return float32(min(far, 1000)) * p.whole
}

// change writes the animations again with what the lines say.
func (s *homSet) change(lines []motionLine) (out []byte, err error) {
	defer homGuard(&err)
	for _, l := range lines { // each has to mean something
		if l.motion != "" {
			if _, err := s.find(l.motion); err != nil {
				return nil, err
			}
		}
	}
	le := binary.LittleEndian
	d := append([]byte(nil), s.d...)
	put := func(at int, v uint32) { le.PutUint32(d[at:], v) }
	f := func(at int, v float32) { put(at, math.Float32bits(v)) }
	get := func(at int) float32 { return math.Float32frombits(le.Uint32(d[at:])) }
	type more struct {
		data          []byte
		tracks, rooms []uint32
		seen          map[string]uint32
		gap           int
	}
	adds := map[int]*more{}
	for i, m := range s.Motions {
		if len(m.tracks) != len(s.Joints) {
			continue
		}
		p, err := s.plan(i, lines, true, true)
		if err != nil {
			return nil, err
		}
		on := p.changed()
		if len(on) == 0 {
			continue
		}
		k := s.banks[m.bank]
		a := adds[m.bank]
		if a == nil {
			a = &more{seen: map[string]uint32{}}
			if a.gap, err = s.gap(k); err != nil {
				return nil, err
			}
			adds[m.bank] = a
		}
		n := p.pictures()
		times := make([]float32, n)
		for x := range times {
			times[x] = min(float32(x), p.len)
		}
		for _, j := range on {
			l := make([][10]float32, n)
			for x, t := range times {
				l[x] = p.pose(j, t)
				for _, v := range l[x] {
					if v != v || v > 1e5 || v < -1e5 {
						return nil, fmt.Errorf("%s: %s would be too far away", m.Name, s.Joints[j].Name)
					}
				}
			}
			b := packTrack(l, (&cursor{s.d, m.tracks[j] + 2}).h())
			at, in := a.seen[string(b)]
			if !in {
				at = uint32(len(k.tracks) + len(a.tracks))
				a.seen[string(b)] = at
				a.tracks = append(a.tracks, uint32(a.gap+len(a.data)))
				a.data = append(a.data, b...)
				for len(a.data)&3 != 0 {
					a.data = append(a.data, 0)
				}
			}
			put(m.slots+4*m.slot[j], at)
		}
		// what the game knows about the animation as a whole
		if far := p.further(); far > .02 || p.whole != 1 {
			var room [10]float32
			for x := range room {
				room[x] = get(m.at + 44 + 4*x)
			}
			for x, v := range p.grown(room, 0, far) {
				f(m.at+44+4*x, v)
			}
			if _, ok := s.roomAt(m, 0); ok {
				put(m.at+16, uint32(len(k.rooms)+len(a.rooms)))
				a.rooms = append(a.rooms, uint32(a.gap+len(a.data)))
				a.data = le.AppendUint32(a.data, uint32(n))
				a.data = le.AppendUint32(a.data, 0)
				for _, t := range times {
					o, _ := s.roomAt(m, min(t, m.Len))
					for _, v := range p.grown(o, t, far) {
						a.data = le.AppendUint32(a.data, math.Float32bits(v))
					}
				}
			}
		}
		if m.root >= 0 && (p.clip != nil && p.clip.joints[m.root] != nil || len(p.layers[m.root]) > 0) { // how far it carries somebody
			a, b := p.own(m.root, 0), p.own(m.root, p.len)
			for x := 0; x < 3; x++ {
				f(m.at+32+4*x, b[x]-a[x])
			}
		}
		if p.len != m.Len {
			f(m.at+4, p.len)
			at := m.evAt
			for e, w := range m.keys { // what happens in it keeps its place
				step := 1 + len(m.params[e])/2
				for x := 0; x+step <= len(w); x += step {
					if m.Len > 0 {
						f(at+4*x, get(at+4*x)*p.len/m.Len)
					}
				}
				at += 4 * len(w)
			}
		}
	}
	if len(adds) == 0 {
		return append([]byte(nil), s.d...), nil
	}
	var parts []homPart
	end, from, by := 0, 0, 0
	for i, x := range s.secs {
		b := d[x.off : x.off+x.size]
		end = x.off + x.size
		for n, k := range s.banks {
			a := adds[n]
			if k.sec != i || a == nil {
				continue
			}
			u := func(b []byte, l ...uint32) []byte {
				for _, v := range l {
					b = le.AppendUint32(b, v)
				}
				return b
			}
			o := append([]byte(nil), d[x.off:k.at]...)
			o = u(o, uint32(len(k.tracks)+len(a.tracks)), uint32(len(k.curve)), uint32(len(k.rooms)+len(a.rooms)), uint32(k.size+len(a.data)))
			o = u(u(u(u(o, k.tracks...), a.tracks...), k.rooms...), a.rooms...)
			for _, v := range k.curve {
				o = u(o, v+uint32(len(a.data)))
			}
			o = append(append(append(o, d[k.base:k.base+a.gap]...), a.data...), d[k.base+a.gap:k.end]...)
			rest := k.end
			if i == 0 { // what follows begins on a boundary
				rest = (rest + 15) &^ 15
				for len(o)&15 != 0 {
					o = append(o, 0)
				}
			}
			if rest = min(rest, end); i == 0 {
				from, by = rest-x.off, len(o)-(rest-x.off)
			}
			b = append(o, d[rest:end]...)
			if len(b) > 0xffffff {
				return nil, errors.New("the animations would become too large: 16 MB is the most for those that are loaded together")
			}
		}
		if x.kind == 0x2c && by != 0 { // these say where the first part names textures
			b = append([]byte(nil), b...)
			for n := (&cursor{b, 0}).n(8); n > 0; n-- {
				at := 8 * n
				if v := le.Uint32(b[at:]); int(v) >= from {
					le.PutUint32(b[at:], v+uint32(by))
				} else if int(v) >= s.banks[0].at-s.secs[0].off {
					return nil, errors.New("the textures of these animations are packed in a way that is not known yet")
				}
			}
		}
		parts = append(parts, homPart{x.kind, b})
	}
	out = writeHom(s.d, end, parts)
	if t, err := parseAnim(out); err != nil || len(t.Motions) != len(s.Motions) { // what the game gets is read once more
		return nil, errors.New("the finished animations cannot be read")
	}
	return out, nil
}
