package main

// The page with the models: a list, a look at each, and what can be changed.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

var (
	weaponModel = regexp.MustCompile(`(?i)^w\d{3}_`)
	itemModel   = regexp.MustCompile(`(?i)^(i\d{3}_|item_)`)
	effectModel = regexp.MustCompile(`(?i)^(alt_)?sfx`)
)

func (f *homFile) sort() string {
	switch {
	case weaponModel.MatchString(f.name):
		return "Weapons"
	case itemModel.MatchString(f.name):
		return "Items"
	case effectModel.MatchString(f.name):
		return "Effects"
	case f.joints >= 15:
		return "People and monsters"
	}
	return "Objects"
}

type modelRow struct {
	Name  string   `json:"name"`
	Title string   `json:"title"`
	Group string   `json:"group"`
	Mine  bool     `json:"mine,omitempty"`
	Mods  []string `json:"mods,omitempty"`
}

func (a *App) models() any {
	out := []modelRow{}
	others := a.others()
	for _, f := range a.animIndex().bodies {
		r := modelRow{Name: f.name, Title: f.title(), Group: f.sort(), Mods: others.mods(f.hash)}
		_, r.Mine = a.over[f.hash]
		out = append(out, r)
	}
	return obj{"models": out}
}

func (a *App) modelBytes(name string, now bool) ([]byte, uint32, error) {
	h, err := entryHash(name)
	if err != nil {
		return nil, 0, err
	}
	if b, ok := a.over[h]; ok && now {
		return b, h, nil
	}
	b, err := a.g.entry(h)
	return b, h, err
}

// skeletonOf finds the animations that move a body, which also know what its
// bones are called and how they hang together.
func (a *App) skeletonOf(h uint32, joints int) (*homFile, *homSet) {
	x := a.animIndex()
	var b *homFile
	for _, f := range x.bodies {
		if f.hash == h {
			b = f
		}
	}
	if b == nil || b.joints != joints { // it was swapped with one that has others
		return nil, nil
	}
	type pick struct {
		f *homFile
		n int
	}
	var l []pick
	for _, f := range x.sets {
		if n := f.fits(b); n > 0 {
			l = append(l, pick{f, n})
		}
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].n > l[j].n })
	for i, p := range l {
		if i > 12 {
			break
		}
		s, _, err := a.animSet(p.f.name)
		if err != nil || len(s.Joints) != joints {
			continue
		}
		if p.n >= 5 || s.sameBones(b) > .7 {
			return p.f, s
		}
	}
	return nil, nil
}

// texturesOf are the first pictures of all materials, with their full names.
func (g *Game) texturesOf(d []byte, secs []homSec, mats int) (l []string) {
	_, each := skinTextures(d, secs)
	if len(each) != mats {
		return make([]string, mats)
	}
	for _, t := range each {
		n := ""
		if len(t) > 0 && g.has(nameHash(t[0]+".sqx")) {
			n = t[0] + ".sqx"
		}
		l = append(l, n)
	}
	return
}

// trs takes a place apart into where, which way and how large.
func (a mat4) trs() (o [10]float32) {
	var size [3]float64
	for i := range size {
		size[i] = math.Sqrt(a[4*i]*a[4*i] + a[4*i+1]*a[4*i+1] + a[4*i+2]*a[4*i+2])
		o[i] = float32(a[12+i])
	}
	if a[0]*(a[5]*a[10]-a[6]*a[9])-a[1]*(a[4]*a[10]-a[6]*a[8])+a[2]*(a[4]*a[9]-a[5]*a[8]) < 0 {
		size[2] = -size[2]
	}
	m := a
	for i := range size {
		o[7+i] = float32(size[i])
		for k := 0; k < 3; k++ {
			if math.Abs(size[i]) > 1e-12 {
				m[4*i+k] /= size[i]
			}
		}
	}
	q := [4]float64{1 + m[0] - m[5] - m[10], 1 - m[0] + m[5] - m[10], 1 - m[0] - m[5] + m[10], 1 + m[0] + m[5] + m[10]}
	big := 0
	for i := range q {
		if q[i] > q[big] {
			big = i
		}
	}
	s := math.Sqrt(math.Max(q[big], 1e-12)) * 2
	xy, xz, yz, wx, wy, wz := m[1]+m[4], m[2]+m[8], m[6]+m[9], m[6]-m[9], m[8]-m[2], m[1]-m[4]
	switch big {
	case 0:
		q = [4]float64{s / 4, xy / s, xz / s, wx / s}
	case 1:
		q = [4]float64{xy / s, s / 4, yz / s, wy / s}
	case 2:
		q = [4]float64{xz / s, yz / s, s / 4, wz / s}
	default:
		q = [4]float64{wx / s, wy / s, wz / s, s / 4}
	}
	for i := range q {
		o[3+i] = float32(q[i])
	}
	return
}

type modelLine struct {
	Path  string `json:"path"`
	Value string `json:"value"`
}

func (a *App) model(name string) (any, error) {
	d, h, err := a.modelBytes(name, true)
	if err != nil {
		return nil, err
	}
	s, err := openShape(d)
	if err != nil {
		return nil, err
	}
	body, err := parseSkin(d)
	if err != nil {
		return nil, err
	}
	pics := map[string]string{}
	for _, t := range a.g.texturesOf(d, s.secs, s.mats) {
		pics[strings.TrimSuffix(t, ".sqx")] = t
	}
	for i := range body.Groups {
		body.Groups[i].Texture = pics[body.Groups[i].Texture]
	}
	set, bones := a.skeletonOf(h, s.joints)
	joints := make([]homJoint, s.joints)
	for i := range joints {
		joints[i] = homJoint{fmt.Sprintf("Bone %d", i), -1}
	}
	out := obj{"name": a.g.nameOf(h), "body": body, "bones": s.joints, "materials": s.mats, "others": a.others().mods(h)}
	if set != nil {
		joints = bones.Joints
		out["set"], out["motions"] = set.name, bones.Motions
	}
	world := s.places()
	var rest []byte
	for i, m := range world {
		if p := joints[i].Parent; p >= 0 {
			if back, ok := world[p].back(); ok {
				m = m.times(back)
			}
		}
		for _, v := range m.trs() {
			rest = binary.LittleEndian.AppendUint32(rest, math.Float32bits(v))
		}
	}
	out["joints"], out["stand"] = joints, rest
	lines := []modelLine{}
	if a.edit != nil {
		if s := a.edit.section("model", a.g.nameOf(h), false); s != nil {
			for _, o := range s.Ops {
				if !o.note {
					lines = append(lines, modelLine{o.Path, o.Val})
				}
			}
		}
	}
	out["lines"] = lines
	return out, nil
}

// changeModel tries a change before it is kept.
func (a *App) changeModel(name string, do func(s *Section)) error {
	if a.edit == nil {
		return errors.New("choose or create a mod to edit first")
	}
	d, h, err := a.modelBytes(name, false)
	if err != nil {
		return err
	}
	name = a.g.nameOf(h)
	s := a.edit.section("model", name, true)
	was := append([]*Op(nil), s.Ops...)
	do(s)
	if len(s.Ops) > 0 {
		if _, _, err = a.g.remodelled(d, s, a.edit.Files); err != nil {
			s.Ops = was
			a.edit.tidy()
			return err
		}
	}
	a.edit.tidy()
	return a.saveEdit()
}

func (s *Section) setLine(p, v string) {
	var keep []*Op
	done := false
	for _, o := range s.Ops {
		if o.note || o.Path != p {
			keep = append(keep, o)
		} else if v != "" && !done {
			keep = append(keep, &Op{Path: p, Op: "=", Val: v})
			done = true
		}
	}
	if v != "" && !done {
		keep = append(keep, &Op{Path: p, Op: "=", Val: v})
	}
	s.Ops = keep
}

// modelLine sets one line, such as "size 12 13-20", or takes it away.
func (a *App) modelLine(name, p, v string) error {
	if err := modelOp(p, "="); err != nil || p == "from" && v != "" {
		return errors.New("this change is not known")
	}
	return a.changeModel(name, func(s *Section) {
		if s.setLine(p, v); p == "like" && v != "" {
			for _, o := range append([]*Op(nil), s.Ops...) { // the rest was made for the other shape
				if !o.note && o.Path != "like" {
					s.setLine(o.Path, "")
				}
			}
		}
	})
}

func (a *App) putModel(name string, d []byte) (any, error) {
	if len(d) > 64<<20 {
		return nil, errors.New("this file is larger than 64 MB")
	}
	d, err := bareGLB(d)
	if err != nil {
		return nil, err
	}
	err = a.changeModel(name, func(s *Section) {
		s.setLine("from", a.edit.takeFile("models/"+slug(strings.TrimSuffix(strings.ToLower(name), ".hom"))+".glb", d))
	})
	if err != nil {
		return nil, err
	}
	b, _, err := a.modelBytes(name, false)
	if err != nil {
		return nil, err
	}
	_, notes, err := a.g.remodelled(b, a.edit.section("model", name, true), a.edit.Files)
	return obj{"notes": notes}, err
}

func (a *App) dropModel(name string) error {
	return a.changeModel(name, func(s *Section) { s.Ops = nil })
}

// modelGLB is a model as it is now, to work on in another program.
func (a *App) modelGLB(name string, now bool) ([]byte, error) {
	d, h, err := a.modelBytes(name, now)
	if err != nil {
		return nil, err
	}
	s, err := openShape(d)
	if err != nil {
		return nil, err
	}
	var joints []homJoint
	if _, b := a.skeletonOf(h, s.joints); b != nil {
		joints = b.Joints
	}
	return writeGLB(strings.TrimSuffix(strings.TrimSuffix(a.g.nameOf(h), ".hom"), ".HOM"), s, joints, a.g.texturesOf(d, s.secs, s.mats), a.pictureOf)
}

func (a *App) pictureOf(t string) []byte {
	b, err := a.texture(t, true, false)
	if err != nil {
		return nil
	}
	return b
}
