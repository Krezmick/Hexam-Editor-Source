package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// triangles lists all triangles by where their corners are.
func (s *shape) triangles(exact bool) (l []string) {
	for _, z := range s.parts {
		for _, r := range z.runs {
			for _, t := range r.tris {
				var a [3]string
				first := 0
				for k, v := range t {
					c := z.corners[v]
					a[k] = fmt.Sprintf("%d %.4f %.4f %.4f", r.mat, c.p[0]+0, c.p[1]+0, c.p[2]+0)
					if exact {
						a[k] += fmt.Sprint(c)
					}
					if a[k] < a[first] {
						first = k
					}
				}
				l = append(l, a[first]+"|"+a[(first+1)%3]+"|"+a[(first+2)%3])
			}
		}
	}
	sort.Strings(l)
	return
}

func sameList(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }

func checkModel(t *testing.T, name string, d []byte) *shape {
	t.Helper()
	s, err := openShape(d)
	if err != nil {
		t.Fatal(name, err)
	}
	h := s.skin + 8
	n, tris := 0, 0
	for _, z := range s.parts {
		n += len(z.corners)
		for _, r := range z.runs {
			tris += len(r.tris)
			for _, x := range r.tris {
				for _, v := range x {
					if v < r.first || v >= r.first+r.size {
						t.Fatal(name, "a triangle uses the corners of another material")
					}
				}
			}
		}
	}
	u := func(at int) int { return int(binary.LittleEndian.Uint32(d[at:])) }
	if u(h+16) != n || u(h+20) != tris {
		t.Error(name, "wrong totals", u(h+16), n, u(h+20), tris)
	}
	sum := uint32(0)
	for _, x := range s.secs {
		for _, v := range d[x.off : x.off+x.size] {
			sum += uint32(v)
		}
	}
	if sum != uint32(u(8)) {
		t.Error(name, "wrong sum")
	}
	for _, z := range s.parts {
		for _, c := range z.corners {
			for k, v := range c.p {
				lo, hi := math.Float32frombits(uint32(u(h+40+4*k))), math.Float32frombits(uint32(u(h+52+4*k)))
				if e := (hi-lo)*1e-3 + 1e-4; v < lo-e || v > hi+e {
					t.Fatal(name, "a corner is outside of the box", v, lo, hi)
				}
			}
		}
	}
	return s
}

func TestStrip(t *testing.T) {
	for n := 1; n < 60; n += 7 {
		var in [][3]int
		for i := 0; i < n; i++ { // a sheet, some loose ones, and some the other way round
			in = append(in, [3]int{i, i + 1, i + 60}, [3]int{i + 1, i + 61, i + 60})
			if i%5 == 0 {
				in = append(in, [3]int{200 + 3*i, 201 + 3*i, 202 + 3*i}, [3]int{i + 60, i + 1, 500})
			}
		}
		var l []int
		for _, v := range strip(in) {
			l = append(l, int(v))
		}
		key := func(l [][3]int) (o []string) {
			for _, x := range l {
				k := 0
				for i := range x {
					if x[i] < x[k] {
						k = i
					}
				}
				o = append(o, fmt.Sprint(x[k], x[(k+1)%3], x[(k+2)%3]))
			}
			sort.Strings(o)
			return
		}
		if !sameList(key(trisOf(l, false)), key(in)) {
			t.Fatal(n, "triangles were lost or turned round")
		}
	}
}

func TestModelShape(t *testing.T) {
	d := demoBody()
	s, err := openShape(d)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.build(nil)
	must(t, err)
	x := checkModel(t, "again", b)
	if !sameList(x.triangles(true), s.triangles(true)) {
		t.Error("it is not the same any more")
	}
	g, err := writeGLB("demo", s, []homJoint{{"Root", -1}, {"Arm", 0}}, nil, func(string) []byte { return nil })
	must(t, err)
	for _, bare := range []bool{false, true} {
		if bare {
			g, err = bareGLB(g)
			must(t, err)
		}
		in, err := readGLB(g)
		must(t, err)
		if len(in.meshes) != 1 || in.meshes[0].mat != 0 || !in.meshes[0].skinned || len(in.meshes[0].corners) != 3 {
			t.Fatalf("%+v", in.meshes[0])
		}
		change, notes, err := s.fit(in)
		if err != nil || len(notes) > 0 {
			t.Fatal(err, notes)
		}
		b, err = s.build(change)
		must(t, err)
		if x = checkModel(t, "through glb", b); !sameList(x.triangles(true), s.triangles(true)) {
			t.Error("a round trip changes it", x.triangles(true), s.triangles(true))
		}
	}
	for i := range g { // damaged ones are refused and do no harm
		if i%7 == 0 {
			c := append([]byte(nil), g...)
			c[i] ^= 0x5a
			if in, err := readGLB(c); err == nil {
				if ch, _, err := s.fit(in); err == nil {
					s.build(ch)
				}
			}
			readGLB(g[:i])
		}
	}
}

func TestModelMods(t *testing.T) {
	a := demoApp(t)
	repl := map[uint32][]byte{}
	for _, n := range []string{"demo_body.hom", "w001_other.hom"} {
		repl[nameHash(n)] = demoBody()
		a.g.names[nameHash(n)] = n
	}
	p := filepath.Join(t.TempDir(), "with.baf")
	f, err := os.Create(p)
	must(t, err)
	must(t, writeBaf(f, a.g.sol, repl, false))
	f.Close()
	a.g.sol, err = openBaf(p)
	must(t, err)
	defer a.g.sol.Close()
	a.g.anims = nil
	do(t, a, "newMod", req{Name: "Shapes"})
	l := do(t, a, "models", req{}).(obj)["models"].([]modelRow)
	if len(l) != 2 || l[1].Group != "Weapons" && l[0].Group != "Weapons" {
		t.Fatalf("%+v", l)
	}
	do(t, a, "modelLine", req{Name: "demo_body.hom", Path: "size all", Value: "2"})
	do(t, a, "modelLine", req{Name: "demo_body.hom", Path: "move 1", Value: "0 0.5 0"})
	d, _, err := a.modelBytes("demo_body.hom", true)
	must(t, err)
	s := checkModel(t, "larger", d)
	if c := s.parts[0].corners; c[1].p != [3]float32{2, 0, 0} || c[2].p != [3]float32{0, 2.5, 0} {
		t.Errorf("%+v", c)
	}
	v := do(t, a, "model", req{Name: "demo_body.hom"}).(obj)
	if len(v["lines"].([]modelLine)) != 2 || len(v["stand"].([]byte)) != 80 {
		t.Error(v["lines"], len(v["stand"].([]byte)))
	}
	for _, bad := range [][2]string{{"size 7", "2"}, {"size", "2"}, {"size 0", "x"}, {"size 0", "0"}, {"from", "x"}, {"like", "no.hom"}, {"turn 0", "1"}} {
		if _, err := a.post("modelLine", &req{Name: "demo_body.hom", Path: bad[0], Value: bad[1]}); err == nil {
			t.Error("accepted", bad)
		}
	}
	if n := a.edit.changes(); n != 2 {
		t.Error("something was left behind:", a.edit.text())
	}
	g, err := a.modelGLB("demo_body.hom", true)
	must(t, err)
	do(t, a, "dropModel", req{Name: "demo_body.hom"})
	if a.edit.changes() != 0 {
		t.Error(a.edit.text())
	}
	_, err = a.putModel("demo_body.hom", g)
	must(t, err)
	if _, err := a.putModel("demo_body.hom", []byte("no model")); err == nil || a.edit.changes() != 1 {
		t.Error("a wrong file was taken", err)
	}
	// the pack brings the shape along, and conflicts are seen
	pack, ext, err := a.edit.encode()
	must(t, err)
	m, err := decodeMod(pack)
	if err != nil || ext != extPack || len(m.Files) != 1 || m.content() != a.edit.content() {
		t.Fatal(err, ext, len(m.Files))
	}
	other, err := parseMod("[mod]\nname = Small\n[model demo_body.hom]\nsize 0 1 = 0.5\n[model w001_other.hom]\nlike = demo_body.hom\nmove all = 1 0 0\n")
	must(t, err)
	rep, out := compile(a.g, []*Mod{m, other})
	if len(rep.Errors) != 0 || len(rep.Conflicts) != 1 || rep.Conflicts[0].Kind != "model" {
		t.Error(rep.Errors, len(rep.Conflicts))
	}
	if c := checkModel(t, "small", out[nameHash("demo_body.hom")]).parts[0].corners; c[1].p[0] != .5 {
		t.Error(c)
	}
	both, _, err := mergeMods(a.g, []*Mod{m, other}, nil, "Both")
	must(t, err)
	if _, o := compile(a.g, []*Mod{both}); len(o) != 2 || string(o[nameHash("demo_body.hom")]) != string(out[nameHash("demo_body.hom")]) || len(both.Files) != 0 {
		t.Error("the merged mod does something else", both.text())
	}
}

// Real models, when MODELS names a folder with some.
func TestRealShapes(t *testing.T) {
	dir := os.Getenv("MODELS")
	if dir == "" {
		t.Skip("MODELS not set")
	}
	l, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range l {
		if !strings.EqualFold(filepath.Ext(f), ".hom") {
			continue
		}
		d, err := os.ReadFile(f)
		must(t, err)
		s, err := openShape(d)
		if err != nil {
			t.Log(filepath.Base(f), err)
			continue
		}
		n := filepath.Base(f)
		b, err := s.build(nil)
		must(t, err)
		if x := checkModel(t, n, b); !sameList(x.triangles(true), s.triangles(true)) {
			t.Error(n, "changed by writing it")
		}
		if len(b) != len(d) {
			t.Error(n, "has another length")
		}
		for i := range b { // the sum and the box around it, which are worked out again
			if b[i] != d[i] && (i < 8 || i >= 12) && (i < s.skin+48 || i >= s.skin+88) {
				t.Fatalf("%s is not the same file at %x", n, i)
			}
		}
		if b, _, err = (&Game{}).remodel(d, []*Op{{Path: "size 0", Op: "=", Val: "1.4"}}, nil); err != nil {
			t.Fatal(n, err)
		}
		if x, err := homIndex(b, len(b)); err != nil || !slices.Equal(x, s.secs) {
			t.Error(n, "has other sizes, although only points moved")
		}
		b, err = s.build(nil)
		must(t, err)
		g, err := writeGLB(n, s, nil, nil, func(string) []byte { return nil })
		must(t, err)
		if g, err = bareGLB(g); err != nil {
			t.Fatal(err)
		}
		in, err := readGLB(g)
		must(t, err)
		change, notes, err := s.fit(in)
		if err != nil || len(notes) > 0 {
			t.Fatal(n, err, notes)
		}
		b, err = s.build(change)
		must(t, err)
		if x := checkModel(t, n, b); !sameList(x.triangles(false), s.triangles(false)) {
			t.Error(n, "changed by a round trip")
		}
	}
}
