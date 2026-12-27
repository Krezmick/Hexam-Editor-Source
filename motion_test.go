package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func linesOf(t *testing.T, l ...string) (out []motionLine) {
	t.Helper()
	for _, x := range l {
		k, v, _ := strings.Cut(x, " = ")
		m, err := parseMotionLine(k, "=", v)
		must(t, err)
		out = append(out, m)
	}
	return
}

// sameMotions compares what is written with what was wanted, in all animations.
func sameMotions(t *testing.T, s *homSet, lines []motionLine) *homSet {
	t.Helper()
	b, err := s.change(lines)
	must(t, err)
	x, err := parseAnim(b)
	must(t, err)
	for i, m := range s.Motions {
		p, err := s.plan(i, lines, true, true)
		must(t, err)
		if len(x.Motions[i].Events) != len(m.Events) {
			t.Fatal(m.Name, "lost what happens in it")
		}
		on := map[int]bool{}
		for _, j := range p.changed() {
			on[j] = true
		}
		n := p.pictures()
		for q := 0; q < n; q += max(1, n/9) {
			w := min(float32(q), p.len)
			for j := range s.Joints {
				a, b := p.pose(j, w), x.pose(x.Motions[i], j, w)
				if !on[j] {
					if a != b {
						t.Fatal(m.Name, s.Joints[j].Name, "was not to change", a, b)
					}
					continue
				}
				sign := float32(1)
				if a[3]*b[3]+a[4]*b[4]+a[5]*b[5]+a[6]*b[6] < 0 {
					sign = -1
				}
				for k := range a {
					v := b[k]
					if k > 2 && k < 7 {
						v *= sign
					}
					if e := math.Abs(float64(a[k] - v)); e > 1.5e-4*math.Max(1, math.Abs(float64(a[k]))) {
						t.Fatal(m.Name, s.Joints[j].Name, "is not where it should be", w, a, b)
					}
				}
			}
		}
	}
	return x
}

func realSet(t *testing.T) ([]byte, *homSet) {
	t.Helper()
	dir := os.Getenv("MODELS")
	if dir == "" {
		t.Skip("MODELS not set")
	}
	d, err := os.ReadFile(filepath.Join(dir, "buki.hom"))
	must(t, err)
	s, err := parseAnim(d)
	must(t, err)
	return d, s
}

func TestRealMotions(t *testing.T) {
	d, s := realSet(t)
	if b, err := s.change(nil); err != nil || string(b) != string(d) {
		t.Fatal("nothing to change, but something did", err)
	}
	x := sameMotions(t, s, linesOf(t, "whole = 0.7"))
	secs, _ := homIndex(x.d, len(x.d))
	was, _ := homIndex(d, len(d))
	all, _ := skinTextures(d, was)
	if now, _ := skinTextures(x.d, secs); strings.Join(all, " ") != strings.Join(now, " ") {
		t.Error("the textures are others", all, now)
	}
	c, e := &cursor{d, was[31].off}, &cursor{x.d, secs[31].off}
	for n := c.n(8); n > 0; n-- {
		c.u()
		e.u()
		_ = e
	}
	t.Log(len(d), len(x.d))
	sameMotions(t, s, linesOf(t, "whole = 1.4", "size Neck_A = 1.5", "CL004A006_Buki_Run > turn Spine_A @ 0 = 0 0 0", "CL004A006_Buki_Run > turn Spine_A @ 10 = 40 0 -20",
		"CL004A006_Buki_Run > turn Spine_A @ 20 = 0 0 0", "CL004A006_Buki_Run > move Root = 0 1 0", "number 1 > length Left_Bound_Lower_Arm 83 = 1.2"))
}

func realBody(t *testing.T) *shape {
	d, err := os.ReadFile(filepath.Join(os.Getenv("MODELS"), "BUKI_BUKIHR_ARMOUR_BASE.hom"))
	must(t, err)
	b, err := openShape(d)
	must(t, err)
	return b
}

func TestRealClips(t *testing.T) {
	_, s := realSet(t)
	body := realBody(t)
	none := func(string) []byte { return nil }
	for _, i := range []int{1, 7, 13, 51, 92, 102} {
		p, err := s.plan(i, nil, true, false)
		must(t, err)
		a, err := s.animFor(p, body)
		must(t, err)
		g, err := writeGLBWith("x", body, s.Joints, nil, none, a)
		must(t, err)
		if _, _, err := s.clipFrom(i, body, g); err == nil || !strings.Contains(err.Error(), "same") {
			t.Fatal(s.Motions[i].Name, "is not the same after a round trip", err)
		}
		lines := linesOf(t, s.nameFor(i)+" > turn Spine_B 83 @ 0 = 0 0 0", s.nameFor(i)+" > turn Spine_B 83 @ 6 = 30 10 -50", s.nameFor(i)+" > move Hips = 0 0.1 0.2")
		p, err = s.plan(i, lines, true, false)
		must(t, err)
		a, err = s.animFor(p, body)
		must(t, err)
		if g, err = writeGLBWith("x", body, s.Joints, nil, none, a); err != nil {
			t.Fatal(err)
		}
		c, notes, err := s.clipFrom(i, body, g)
		if err != nil || len(notes) > 0 || len(c.joints) != 3 {
			t.Fatal(s.Motions[i].Name, err, notes, len(c.joints))
		}
		b, err := c.pack()
		must(t, err)
		from := linesOf(t, s.nameFor(i)+" > from = x")
		from[0].clip = b
		q, err := s.plan(i, from, true, true)
		must(t, err)
		for x := 0; x < p.pictures(); x += 3 {
			w := min(float32(x), p.len)
			for j := range s.Joints {
				if u, v := p.pose(j, w), q.pose(j, w); otherPose(u, v) {
					t.Fatal(s.Motions[i].Name, s.Joints[j].Name, w, u, v)
				}
			}
		}
		sameMotions(t, s, from)
	}
}

func TestMotionLines(t *testing.T) {
	good := []string{"whole = 0.7", "size 0 = 1.2", "size Arm = 1 2 1", "CL_A > turn Arm @ 12 = 10 0 -5", "number 1 > move 0-1 = 0 0 1", "CL_A > length Arm = 1.5", "CL_A > from = motions/a.glb"}
	linesOf(t, good...)
	for _, x := range []string{"whole = 0", "whole = 1 2 3", "CL > whole = 1", "from = x", "size = 2", "turn Arm = 5", "turn Arm @ 3 = 1 2 3", "CL > turn Arm @ x = 1 2 3", "CL > spin Arm = 1 2 3", "> size 0 = 1", "size 0 = -1", "CL > turn Arm = 1 2 NaN"} {
		k, v, _ := strings.Cut(x, " = ")
		if _, err := parseMotionLine(k, "=", v); err == nil {
			t.Error("accepted", x)
		}
	}
	s, err := parseAnim(demoAnim())
	must(t, err)
	x := sameMotions(t, s, linesOf(t, "whole = 0.5", "CL_Demo_Turn > turn Arm @ 0 = 0 0 0", "CL_Demo_Turn > turn Arm @ 2 = 0 90 0", "CL_Demo_Slide > size Arm = 2"))
	if e := x.Motions[0].Events; len(e) != 2 || e[1].Text != "boom" || e[1].At != 12 {
		t.Error(e)
	}
	if p := x.pose(x.Motions[0], 0, 5); p[7] != .5 {
		t.Error(p)
	}
	if p := x.pose(x.Motions[1], 1, 2); math.Abs(float64(p[4])-.5) > 1e-3 { // a quarter to the side after a quarter round
		t.Error(p)
	}
}

func TestMotionMods(t *testing.T) {
	a := demoApp(t)
	repl := map[uint32][]byte{}
	for n, d := range map[string][]byte{"demo.hom": demoAnim(), "demo_body.hom": demoBody()} {
		repl[nameHash(n)] = d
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
	do(t, a, "newMod", req{Name: "Moves"})
	o := do(t, a, "animLines", req{Name: "demo.hom", Values: map[string]string{"whole": "0.5", "CL_Demo_Turn > turn Arm @ 0": "0 0 0", "CL_Demo_Turn > turn Arm @ 2": "0 90 0"}}).(obj)
	if l := o["lines"].([]motionRow); len(l) != 3 || l[0].Motion != 1 || l[0].Bones[0] != 1 || l[2].Value != "0.5 0.5 0.5" {
		t.Fatalf("%+v", l)
	}
	for _, bad := range []map[string]string{{"CL_None > turn Arm": "1 0 0"}, {"CL_Demo_Turn > turn Leg": "1 0 0"}, {"whole": "x"}, {"CL_Demo_Turn > from": "x"}} {
		if _, err := a.post("animLines", &req{Name: "demo.hom", Values: bad}); err == nil {
			t.Error("accepted", bad)
		}
	}
	if a.edit.changes() != 3 {
		t.Error(a.edit.text())
	}
	b, err := a.animBake("demo.hom", 1, map[string]string{"whole": "", "size Root": "3"})
	must(t, err)
	if len(b) != 3*2*40 || math.Float32frombits(uint32(b[28])|uint32(b[29])<<8|uint32(b[30])<<16|uint32(b[31])<<24) != 3 {
		t.Error("trying does not work", len(b))
	}
	g, _, err := a.motionGLB("demo.hom", 0, "demo_body.hom")
	must(t, err)
	if _, err := a.putMotion("demo.hom", 0, "demo_body.hom", g); err == nil {
		t.Error("the same animation was taken")
	}
	s, _, err := a.animSet("demo.hom")
	must(t, err)
	body, err := openShape(demoBody())
	must(t, err)
	q, err := s.plan(0, linesOf(t, "CL_Demo_Slide > move Arm = 0 2 0"), true, true)
	must(t, err)
	m, err := s.animFor(q, body)
	must(t, err)
	for i := range m.times { // and twice as long
		m.times[i] *= 2
	}
	g, err = writeGLBWith("x", body, s.Joints, nil, func(string) []byte { return nil }, m)
	must(t, err)
	r, err := a.putMotion("demo.hom", 0, "demo_body.hom", g)
	must(t, err)
	if len(r.(obj)["notes"].([]string)) != 2 || len(a.edit.Files) != 1 {
		t.Error(r.(obj)["notes"], len(a.edit.Files))
	}
	pack, _, err := a.edit.encode()
	must(t, err)
	mod, err := decodeMod(pack)
	must(t, err)
	other, err := parseMod("[mod]\nname = Other\n[animation demo.hom]\nwhole = 0.8\nsize Arm = 2\n")
	must(t, err)
	rep, out := compile(a.g, []*Mod{mod, other})
	if len(rep.Errors) != 0 || len(rep.Conflicts) != 1 || rep.Conflicts[0].Path != "whole" {
		t.Fatal(rep.Errors, len(rep.Conflicts))
	}
	x, err := parseAnim(out[nameHash("demo.hom")])
	must(t, err)
	if e := x.Motions[0]; e.Len != 40 || e.Events[1].At != 24 {
		t.Error(e.Len, e.Events)
	}
	if v := x.pose(x.Motions[0], 1, 40); v[0] != 10 || v[1] != 3 || v[7] != 2 {
		t.Error(v)
	}
	if v := x.pose(x.Motions[0], 0, 0); v[7] != .8 {
		t.Error(v)
	}
	both, _, err := mergeMods(a.g, []*Mod{mod, other}, nil, "Both")
	must(t, err)
	if _, z := compile(a.g, []*Mod{both}); string(z[nameHash("demo.hom")]) != string(out[nameHash("demo.hom")]) || len(both.Files) != 1 || strings.Contains(both.text(), "[file") {
		t.Error("the merged mod does something else", both.text())
	}
	do(t, a, "dropMotion", req{Name: "demo.hom", N: 0})
	if len(a.edit.Files) != 0 || a.edit.changes() != 3 {
		t.Error(a.edit.text())
	}
	do(t, a, "dropMotion", req{Name: "demo.hom", On: true})
	if a.edit.changes() != 0 {
		t.Error(a.edit.text())
	}
	for i := range g { // damaged ones are refused and do no harm
		if i%5 == 0 {
			c := append([]byte(nil), g...)
			c[i] ^= 0x5a
			s.clipFrom(0, body, c)
			readClip(c)
		}
	}
}
