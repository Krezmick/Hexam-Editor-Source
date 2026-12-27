package main

// The page with the animations: who has some, what they are called, and all
// that is needed to show them on the body they are made for.

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// homFile is what is known of a model without reading all of it.
type homFile struct {
	hash     uint32
	name     string
	motions  int
	joints   int
	body     bool
	also     *homFile // the body, when that is in the same file
	who      string   // a word that most of its names share, for files without a name
	textures []string
	bones    [][3]float32 // where the joints of a body are
}

type animIndex struct {
	sets, bodies []*homFile
	uses         map[string][]animUse // by the name of the animation, in capitals
	open         *homSet              // the one that was looked at last
	openHash     uint32
}

type animUse struct {
	File  string `json:"file"`
	State string `json:"state"`
}

// peekHom reads the beginning of a model, its first section, and its names.
func (g *Game) peekHom(b *Baf, r bafRec) (f *homFile, err error) {
	defer homGuard(&err)
	none := errors.New("not a model")
	if r.Size < 0x840 {
		return nil, none
	}
	head := make([]byte, 0x808)
	if _, err := b.f.ReadAt(head[:16], int64(r.Off)); err != nil || string(head[:4]) != "HOM\x05" {
		return nil, none
	}
	if _, err := b.f.ReadAt(head, int64(r.Off)); err != nil {
		return nil, err
	}
	kind := binary.LittleEndian.Uint32(head[0x800:])
	if kind != homAnim && kind != homSkin {
		return nil, none
	}
	secs, err := homIndex(head, int(r.Size))
	if err != nil {
		return nil, err
	}
	d := make([]byte, r.Size) // only what is needed is filled in
	for i, s := range secs {
		if i > 0 && s.kind != 0x0c && s.kind != 0x18 && s.kind != 0x2c {
			continue
		}
		if _, err := b.f.ReadAt(d[s.off:s.off+s.size], int64(r.Off)+int64(s.off)); err != nil {
			return nil, err
		}
	}
	f = &homFile{hash: r.Hash, name: g.nameOf(r.Hash)}
	if kind == homAnim {
		c := &cursor{d, 0x808}
		f.motions, f.joints = int(c.u()), int(c.u())
		var all []string
		for _, s := range homFind(secs, 0x0c) {
			all = append(all, homNames(d, s)...)
		}
		f.who = commonWord(all)
		if skinAt(d, secs) >= 0 {
			f.also = skinOf(d, secs, f)
		}
		return f, nil
	}
	f.body = true
	h := readSkin(d, secs)
	f.joints, f.bones = h.joints, h.bones()
	f.textures, _ = skinTextures(d, secs)
	f.who = commonWord(f.textures)
	return f, nil
}

// skinOf describes the body that is in one file with animations, if it can be read.
func skinOf(d []byte, secs []homSec, f *homFile) (b *homFile) {
	var err error
	defer func() {
		if err != nil {
			b = nil
		}
	}()
	defer homGuard(&err)
	h := readSkin(d, secs)
	b = &homFile{hash: f.hash, name: f.name, body: true, joints: h.joints, bones: h.bones(), who: f.who}
	b.textures, _ = skinTextures(d, secs)
	return b
}

// commonWord finds who the names are about: "CL004A005_Buki_Walk" and the
// others like it say Buki.
func commonWord(names []string) string {
	n := map[string]int{}
	best := ""
	for _, s := range names {
		seen := map[string]bool{}
		for i, w := range strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == ' ' || r == '|' }) {
			l := strings.ToLower(w)
			if len(w) < 3 || seen[l] || strings.ContainsAny(w, "0123456789") || i > 2 || dullWord[l] {
				continue
			}
			seen[l] = true
			if n[l]++; n[l] > n[strings.ToLower(best)] {
				best = w
			}
		}
	}
	if n[strings.ToLower(best)] < 2 {
		return ""
	}
	return best
}

var dullWord = map[string]bool{"left": true, "right": true, "joint": true, "skin": true, "spec": true, "metal": true, "envref": true, "shape": true, "node": true, "trail": true,
	"attack": true, "idle": true, "walk": true, "run": true, "death": true, "gethit": true, "combo": true, "face": true, "hair": true, "front": true, "back": true, "eyeref": true, "polysurface": true}

func (a *App) animIndex() *animIndex {
	g := a.g
	if g.anims != nil {
		return g.anims
	}
	x := &animIndex{}
	for _, b := range []*Baf{g.sol} {
		for _, r := range b.Recs {
			if n := strings.ToLower(g.names[r.Hash]); n != "" && filepath.Ext(n) != ".hom" {
				continue
			}
			f, err := g.peekHom(b, r)
			switch {
			case err != nil:
			case f.body:
				x.bodies = append(x.bodies, f)
			case f.motions > 0:
				x.sets = append(x.sets, f)
				if f.also != nil {
					x.bodies = append(x.bodies, f.also)
				}
			}
		}
	}
	by := func(l []*homFile) {
		sort.Slice(l, func(i, j int) bool { return strings.ToLower(l[i].title()) < strings.ToLower(l[j].title()) })
	}
	by(x.sets)
	by(x.bodies)
	g.anims = x
	return x
}

func stem(n string) string { return strings.ToLower(strings.TrimSuffix(n, filepath.Ext(n))) }

func (f *homFile) title() string {
	if strings.HasPrefix(f.name, "#") && f.who != "" {
		return f.who + " (" + f.name + ")"
	}
	return strings.TrimSuffix(f.name, filepath.Ext(f.name))
}

// fits says how well a body goes with animations. They have to have the same
// joints; the names tell the rest.
func (f *homFile) fits(b *homFile) int {
	if f.joints != b.joints {
		return 0
	}
	n := 1
	if s := stem(f.name); !strings.HasPrefix(s, "#") && (stem(b.name) == s || strings.HasPrefix(stem(b.name), s+"_")) {
		n += 8
	}
	who := strings.ToLower(f.who)
	if len(who) < 3 {
		return n
	}
	if strings.Contains(stem(b.name), who) {
		n += 4
	}
	for _, t := range b.textures {
		if strings.Contains(strings.ToLower(t), who) {
			n += 2
			break
		}
	}
	return n
}

// bones works out where the joints are from the matrices that lead to them.
func (h *skinHead) bones() [][3]float32 {
	out := make([][3]float32, h.joints)
	for i := range out {
		m := h.rest[16*i:]
		for a := range out[i] { // turned back; the size is taken out by the length of each row
			var l float32
			for b := 0; b < 3; b++ {
				out[i][a] -= m[12+b] * m[4*a+b]
				l += m[4*a+b] * m[4*a+b]
			}
			if l > 1e-9 {
				out[i][a] /= l
			}
		}
	}
	return out
}

// sameBones says how many of the joints of a body are as far from the ones
// they hang on as they are when an animation begins, from 0 to 1.
func (s *homSet) sameBones(b *homFile) (part float64) {
	defer func() {
		if recover() != nil {
			part = 0
		}
	}()
	if len(s.Motions) == 0 || len(s.Joints) != len(b.bones) {
		return 0
	}
	n, same := 0, 0
	for i, j := range s.Joints {
		if j.Parent < 0 || s.Joints[j.Parent].Parent < 0 {
			continue
		}
		p := s.pose(s.Motions[0], i, 0)
		long := func(x, y, z float32) float64 { return math.Sqrt(float64(x*x + y*y + z*z)) }
		u, v := b.bones[i], b.bones[j.Parent]
		x, y := long(p[0], p[1], p[2]), long(u[0]-v[0], u[1]-v[1], u[2]-v[2])
		if n++; math.Abs(x-y) <= .03*max(x, y)+.001 {
			same++
		}
	}
	if n < 4 {
		return 0
	}
	return float64(same) / float64(n)
}

type animSetRow struct {
	Name  string   `json:"name"`
	Title string   `json:"title"`
	Count int      `json:"count"`
	Body  bool     `json:"body"`
	Mine  bool     `json:"mine"`
	Mods  []string `json:"mods,omitempty"`
}

func (a *App) animSets() any {
	x := a.animIndex()
	out := []animSetRow{}
	for _, f := range x.sets {
		row := animSetRow{Name: f.name, Title: f.title(), Count: f.motions, Mods: a.others().mods(f.hash)}
		if a.edit != nil && a.edit.section("animation", f.name, false) != nil {
			row.Mine = true
		}
		for _, b := range x.bodies {
			if n := f.fits(b); n > 1 || n > 0 && f.joints >= 20 {
				row.Body = true
				break
			}
		}
		out = append(out, row)
	}
	return obj{"sets": out}
}

func (a *App) animSet(name string) (*homSet, *homFile, error) {
	h, err := entryHash(name)
	if err != nil {
		return nil, nil, err
	}
	x := a.animIndex()
	var f *homFile
	for _, s := range x.sets {
		if s.hash == h {
			f = s
		}
	}
	if f == nil {
		return nil, nil, errors.New("there are no animations of that name")
	}
	if x.open == nil || x.openHash != h {
		d, err := a.g.entry(h)
		if err != nil {
			return nil, nil, err
		}
		s, err := parseAnim(d)
		if err != nil {
			return nil, nil, err
		}
		x.open, x.openHash = s, h
	}
	return x.open, f, nil
}

func (a *App) animList(name string) (any, error) {
	s, f, err := a.animSet(name)
	if err != nil {
		return nil, err
	}
	type body struct {
		Name  string `json:"name"`
		Title string `json:"title"`
		Sure  bool   `json:"sure"`
		n     int
	}
	bodies := []body{}
	for _, b := range a.animIndex().bodies {
		n := f.fits(b)
		if n == 0 {
			continue
		}
		same := s.sameBones(b)
		if same > .7 {
			n += 6
		} else if n == 1 {
			continue // only the number of joints is the same
		}
		bodies = append(bodies, body{b.name, b.title(), n > 6, n})
	}
	sort.SliceStable(bodies, func(i, j int) bool { return bodies[i].n > bodies[j].n })
	refs := []string{}
	for i := range s.Motions {
		refs = append(refs, s.nameFor(i))
	}
	return obj{"title": f.title(), "joints": s.Joints, "motions": s.Motions, "bodies": bodies, "refs": refs, "lines": a.motionRows(s, f.name), "others": a.others().mods(f.hash)}, nil
}

// animUses says when the game plays the animations of a set, from the tables
// of all characters (.ani).
func (a *App) animUses(name string) (any, error) {
	s, _, err := a.animSet(name)
	if err != nil {
		return nil, err
	}
	x := a.animIndex()
	if x.uses == nil {
		x.uses = a.g.readUses()
	}
	out := map[string][]animUse{}
	for _, m := range s.Motions {
		if u := x.uses[strings.ToUpper(m.Name)]; u != nil {
			out[m.Name] = u
		}
	}
	return obj{"uses": out}, nil
}

func (g *Game) readUses() map[string][]animUse {
	out := map[string][]animUse{}
	for h, n := range g.names {
		if !strings.EqualFold(filepath.Ext(n), ".ani") {
			continue
		}
		b, err := g.entry(h)
		if err != nil || !looksTagged(b) {
			continue
		}
		nodes, err := parseTagged(b)
		if err != nil {
			continue
		}
		var walk func([]*Node)
		walk = func(l []*Node) {
			state := ""
			for _, k := range l {
				if k.Leaf {
					continue
				}
				if !isText(k) {
					walk(k.Kids)
					continue
				}
				switch v := textOf(k); k.Name {
				case "Animation state":
					state = strings.TrimPrefix(v, "ANIMID_")
				case "ArmedAnimation", "UnarmedAnimation":
					v, _, _ = strings.Cut(v, ":")
					v = strings.ToUpper(strings.TrimSuffix(v, filepath.Ext(v)))
					u := animUse{n, state}
					if v != "" && state != "" && (len(out[v]) == 0 || out[v][len(out[v])-1] != u) {
						out[v] = append(out[v], u)
					}
				}
			}
		}
		walk(nodes)
	}
	for _, l := range out {
		sort.Slice(l, func(i, j int) bool { return l[i].File+"\x00"+l[i].State < l[j].File+"\x00"+l[j].State })
	}
	return out
}

// animBake is an animation as it is with the mod that is being edited, and with
// some lines that are only tried.
func (a *App) animBake(name string, n int, try map[string]string) ([]byte, error) {
	s, f, err := a.animSet(name)
	if err != nil {
		return nil, err
	}
	lines, err := a.motionLines(f.name, try)
	if err != nil {
		return nil, err
	}
	if n < 0 || n >= len(s.Motions) || len(lines) == 0 {
		b, _, err := s.bake(n)
		return b, err
	}
	p, err := s.plan(n, lines, true, true)
	if err != nil {
		return nil, err
	}
	return s.bakePlan(p)
}

// motionLines are the lines of the mod that is being edited for one file.
func (a *App) motionLines(name string, try map[string]string) (l []motionLine, err error) {
	sec := &Section{Kind: "animation", Target: name}
	if a.edit != nil {
		if s := a.edit.section("animation", name, false); s != nil {
			sec.Ops = append(sec.Ops, s.Ops...)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(try)) {
		sec.setLine(k, try[k])
	}
	for _, o := range sec.Ops {
		if o.note {
			continue
		}
		x, err := parseMotionLine(o.Path, o.Op, o.Val)
		if err != nil {
			return nil, err
		}
		if x.what == "from" {
			x.clip = a.edit.Files[o.Val]
		}
		l = append(l, x)
	}
	return
}

type motionRow struct {
	Path   string  `json:"path"`
	Value  string  `json:"value"`
	Motion int     `json:"motion"` // or -1, for all
	What   string  `json:"what"`
	Bones  []int   `json:"bones,omitempty"`
	At     float32 `json:"at"`
}

func (a *App) motionRows(s *homSet, name string) []motionRow {
	out := []motionRow{}
	l, _ := a.motionLines(name, nil)
	for _, x := range l {
		r := motionRow{Path: x.key, Motion: -1, What: x.what, At: x.at, Value: strings.Trim(fmt.Sprint(x.v), "[]")}
		if x.what == "from" {
			r.Value = x.file
		}
		if x.motion != "" {
			if r.Motion, _ = s.find(x.motion); r.Motion < 0 {
				continue
			}
		}
		if x.bones != "" {
			r.Bones, _ = s.bones(x.bones)
		}
		out = append(out, r)
	}
	return out
}

// changeMotions tries a change of the lines before it is kept.
func (a *App) changeMotions(name string, do func(s *homSet, sec *Section) error) (any, error) {
	if a.edit == nil {
		return nil, errors.New("choose or create a mod to edit first")
	}
	s, f, err := a.animSet(name)
	if err != nil {
		return nil, err
	}
	sec := a.edit.section("animation", f.name, true)
	was := append([]*Op(nil), sec.Ops...)
	back := func(err error) (any, error) {
		sec.Ops = was
		a.edit.tidy()
		return nil, err
	}
	if err := do(s, sec); err != nil {
		return back(err)
	}
	l, err := a.motionLines(f.name, nil)
	if err != nil {
		return back(err)
	}
	for _, x := range l {
		if err := s.check(x); err != nil {
			return back(err)
		}
	}
	if len(l) > 0 { // what cannot be written is not kept
		if _, err := a.g.moved(s.d, l); err != nil {
			return back(err)
		}
	}
	a.edit.tidy()
	if err := a.saveEdit(); err != nil {
		return nil, err
	}
	return obj{"lines": a.motionRows(s, f.name)}, nil
}

// animLines sets lines, or takes those away that have no value.
func (a *App) animLines(name string, set map[string]string) (any, error) {
	return a.changeMotions(name, func(s *homSet, sec *Section) error {
		for _, k := range slices.Sorted(maps.Keys(set)) {
			l, err := parseMotionLine(k, "=", cmp.Or(set[k], "1 1 1"))
			if err != nil || l.what == "from" && set[k] != "" {
				return cmp.Or(err, errors.New("this change is not known"))
			}
			sec.setLine(k, set[k])
		}
		return nil
	})
}

// dropMotion takes back the changes of one animation, of all together, or both.
func (a *App) dropMotion(name string, n int, all bool) (any, error) {
	return a.changeMotions(name, func(s *homSet, sec *Section) error {
		sec.Ops = slices.DeleteFunc(sec.Ops, func(o *Op) bool {
			if o.note || all {
				return true
			}
			l, err := parseMotionLine(o.Path, o.Op, o.Val)
			if err != nil {
				return true
			}
			if l.motion == "" {
				return n < 0
			}
			i, _ := s.find(l.motion)
			return i == n
		})
		return nil
	})
}

// motionGLB is a model with an animation, as it is now but without what is
// changed in all of them, which is added again when the game gets it.
func (a *App) motionGLB(name string, n int, body string) ([]byte, string, error) {
	s, f, err := a.animSet(name)
	if err != nil {
		return nil, "", err
	}
	if n < 0 || n >= len(s.Motions) {
		return nil, "", errors.New("there is no such animation")
	}
	x, d, h, err := a.shapeOf(body)
	if err != nil {
		return nil, "", err
	}
	l, err := a.motionLines(f.name, nil)
	if err != nil {
		return nil, "", err
	}
	p, err := s.plan(n, l, true, false)
	if err != nil {
		return nil, "", err
	}
	m, err := s.animFor(p, x)
	if err != nil {
		return nil, "", err
	}
	b, err := writeGLBWith(stem(a.g.nameOf(h)), x, s.Joints, a.g.texturesOf(d, x.secs, x.mats), a.pictureOf, m)
	return b, s.Motions[n].Name, err
}

func (a *App) shapeOf(body string) (*shape, []byte, uint32, error) {
	if body == "" {
		return nil, nil, 0, errors.New("choose a model on the right first. The animation goes to Blender on it")
	}
	d, h, err := a.modelBytes(body, true)
	if err != nil {
		return nil, nil, 0, err
	}
	x, err := openShape(d)
	return x, d, h, err
}

// putMotion brings in an animation from another program.
func (a *App) putMotion(name string, n int, body string, d []byte) (any, error) {
	if len(d) > 128<<20 {
		return nil, errors.New("this file is larger than 128 MB")
	}
	x, _, _, err := a.shapeOf(body)
	if err != nil {
		return nil, err
	}
	var notes []string
	out, err := a.changeMotions(name, func(s *homSet, sec *Section) error {
		if n < 0 || n >= len(s.Motions) {
			return errors.New("there is no such animation")
		}
		c, more, err := s.clipFrom(n, x, d)
		if err != nil {
			return err
		}
		b, err := c.pack()
		if err != nil {
			return err
		}
		notes = append(more, fmt.Sprintf("%d of %d bones move in another way now", len(c.joints), len(s.Joints)))
		sec.Ops = slices.DeleteFunc(sec.Ops, func(o *Op) bool { // what went out had these in it
			l, err := parseMotionLine(o.Path, o.Op, o.Val)
			if err != nil || l.motion == "" {
				return false
			}
			i, _ := s.find(l.motion)
			return i == n
		})
		sec.setLine(s.nameFor(n)+" > from", a.edit.takeFile("motions/"+cmp.Or(slug(s.Motions[n].Name), "motion")+".glb", b))
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.(obj)["notes"] = notes
	return out, nil
}

func (a *App) animBody(name string) (any, error) {
	b, _, err := a.modelBytes(name, true) // with the changes of the mod being edited
	if err != nil {
		return nil, err
	}
	body, err := parseSkin(b)
	if err != nil {
		return nil, err
	}
	for i, g := range body.Groups {
		if n := g.Texture + ".sqx"; g.Texture != "" && a.g.has(nameHash(n)) {
			body.Groups[i].Texture = n
		} else {
			body.Groups[i].Texture = ""
		}
	}
	return body, nil
}
