package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func homFileOf(secs ...any) []byte { // kind, bytes, kind, bytes ...
	head := []byte("HOM\x05")
	head = binary.LittleEndian.AppendUint32(head, uint32(len(secs)/2))
	head = append(head, make([]byte, 8)...)
	var body []byte
	for i := 0; i < len(secs); i += 2 {
		b := secs[i+1].([]byte)
		head = binary.LittleEndian.AppendUint32(head, uint32(secs[i].(int))<<24|uint32(len(b)))
		body = append(body, b...)
		if i+2 < len(secs) {
			body = append(body, make([]byte, -len(b)&0x7ff)...)
		}
	}
	return append(append(head, make([]byte, 0x800-len(head))...), body...)
}

func words(v ...any) (b []byte) {
	for _, x := range v {
		switch x := x.(type) {
		case int:
			b = binary.LittleEndian.AppendUint32(b, uint32(x))
		case uint32:
			b = binary.LittleEndian.AppendUint32(b, x)
		case float64:
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(x)))
		case []byte:
			b = append(b, x...)
		default:
			panic(x)
		}
	}
	return
}

func nameList(l ...string) []byte {
	var off, text []byte
	for _, s := range l {
		off = words(off, len(text))
		text = append(append(text, s...), 0)
	}
	return words(len(l), len(text), off, text)
}

// Two joints. The second moves from 0 to 10 in x and is turned a quarter.
func demoAnim() []byte {
	up := func(b []byte) []byte { return append(b, make([]byte, -len(b)&15)...) }
	motion := func(name string, length float64, events int, bank int) []byte {
		return words(partHash(name), length, 0, events, 0, 0, 0, bank, make([]byte, 0x54-32))
	}
	track := func(n, fl int) []byte { return words(n | fl<<16) }
	still := words(track(1, 0x38))                                                                                              // nothing at all
	slide := words(track(2, 0x2000|1|0x10|0x20), 0.0, 0.0, 1.0, 0.0, 20.0, 10.0, 1.0, 0.0)                                      // a time with each key
	turn := words(track(3, 2|0x40|8|0x20), 0.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, math.Sqrt(.5), math.Sqrt(.5)) // a key for each picture
	bank := func(l ...[]byte) []byte {
		var off, d []byte
		for _, t := range l {
			off = words(off, len(d))
			d = append(d, t...)
		}
		return words(len(l), 0, 0, len(d), off, d)
	}
	first := words(homAnim, 0xffffffff, 2, 2, 1, 1, 0, 0, 0, 0, 2,
		partHash("Root"), 0xffff, partHash("Arm"), 0, 0, 1,
		motion("CL_Demo_Slide", 20, 1, 0), partHash("playSound"), 0, 1, 2, partHash("sound"), 3, motion("CL_Demo_Turn", 2, 0, 1),
		2, 3, bank(still, slide), 0, 1, 4.0, 1, 12.0, 0)
	first = words(up(first), nameList("boom", "step"), 0, 0)
	return homFileOf(0, first, 4, words(bank(still, turn), 0, 1), 0x0c, nameList("Root", "Arm", "CL_Demo_Slide", "CL_Demo_Turn", "playSound", "sound"))
}

func demoBody() []byte {
	mat := words(0x80000101, 1.0, 1.0, 0, 0)
	head := words(homSkin, 0, 6, 0, 1, 1, 3, 3, make([]byte, 0x50-24), 1, mat, 1, partHash("BodySG"),
		0, 1, 1, 1|6<<16, 1|1<<16, uint32(0x219091), 0, 1, 0, 0, 3, 3, 0, 0, 3, 0, 3, 0, 0, 0)
	head = words(head, 2, 0)
	head = append(head, make([]byte, -len(head)&15)...)
	one := []any{1.0, 0.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 0.0, 1.0}
	head = words(head, words(one...), words(one...), 2, 1, 0)
	corner := func(x, y float64, u int, j byte) []byte {
		return words(x, y, 0.0, 0.0, 0.0, 1.0, u, []byte{j, 0, 255})
	}
	var v []byte
	for _, c := range [][]byte{corner(0, 0, 2048, 0), corner(1, 0, 1024|1024<<16, 1), corner(0, 1, 0, 0)} {
		v = append(v, c...)
	}
	return homFileOf(0, head, 1, v, 0x20, []byte{0, 0, 1, 0, 2, 0}, 0x18, nameList("Demo_01!3"), 0x2c, words(1, 0, 0x68), 0x0c, nameList("BodySG"))
}

func TestModels(t *testing.T) {
	s, err := parseAnim(demoAnim())
	if err != nil {
		t.Fatal(err)
	}
	j, _ := json.Marshal(obj{"j": s.Joints, "m": s.Motions})
	if string(j) != `{"j":[{"name":"Root","parent":-1},{"name":"Arm","parent":0}],"m":[{"name":"CL_Demo_Slide","len":20,"events":[{"at":4,"name":"playSound","text":"step"},{"at":12,"name":"playSound","text":"boom"}]},{"name":"CL_Demo_Turn","len":2}]}` {
		t.Error(string(j))
	}
	at := func(m, joint, picture int) []float32 {
		b, n, err := s.bake(m)
		if err != nil || len(b) != n*2*40 {
			t.Fatal(err, len(b), n)
		}
		r := make([]float32, 10)
		for i := range r {
			r[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[40*(2*picture+joint)+4*i:]))
		}
		return r
	}
	near := func(a []float32, b ...float32) bool {
		for i := range b {
			if math.Abs(float64(a[i]-b[i])) > 1e-4 {
				return false
			}
		}
		return true
	}
	if r := at(0, 1, 5); !near(r, 2.5, 1, 0, 0, 0, 0, 1, 1, 1, 1) {
		t.Error("between two keys", r)
	}
	if r := at(0, 0, 20); !near(r, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1) {
		t.Error("a joint that does nothing", r)
	}
	if r := at(1, 1, 2); !near(r, 0, 0, 0, 0, 0, .70711, .70711, 1, 1, 1) {
		t.Error("the last key", r)
	}
	b, err := parseSkin(demoBody())
	if err != nil {
		t.Fatal(err)
	}
	if b.Joints != 2 || b.Corners != 3 || len(b.Faces) != 12 || len(b.Groups) != 1 || b.Groups[0] != (homGroup{"Demo_01", 0, 3}) || !bytes.Equal(b.Joint[:16], []byte{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}) || b.Weight[4] != 255 || !near([]float32{math.Float32frombits(binary.LittleEndian.Uint32(b.Map[8:]))}, .5) {
		t.Errorf("%+v", b)
	}
	// damaged files must not end the program
	for _, d := range [][]byte{demoAnim(), demoBody()} {
		r := rand.New(rand.NewSource(1))
		for i := 0; i < 30000; i++ {
			c := bytes.Clone(d)
			for n := r.Intn(3); n >= 0; n-- {
				p := r.Intn(len(c) - 4)
				for c[p] == 0 && r.Intn(50) > 0 {
					p = r.Intn(len(c) - 4)
				}
				c[p] = byte(r.Intn(256))
			}
			if r.Intn(10) == 0 {
				c = c[:r.Intn(len(c))]
			}
			if s, err := parseAnim(c); err == nil {
				for m := range s.Motions {
					if s.Motions[m].Len < 100 {
						s.bake(m)
					}
				}
			}
			parseSkin(c)
		}
	}
	for _, c := range [][]string{{"CL004A005_Buki_Walk", "CL004A006_Buki_Run", "Left_Foot"}, {"Buki_V1_01", "Buki_V1_Spec01", "Niko_Hair"}} {
		if w := commonWord(c); w != "Buki" {
			t.Error(c, w)
		}
	}
}

// Against real files, when SUDEKI_HOM names a folder with some.
func TestRealModels(t *testing.T) {
	dir := os.Getenv("SUDEKI_HOM")
	if dir == "" {
		t.Skip("SUDEKI_HOM not set")
	}
	l, _ := filepath.Glob(filepath.Join(dir, "*.[hH][oO][mM]"))
	for _, p := range l {
		d, _ := os.ReadFile(p)
		n := filepath.Base(p)
		if s, err := parseAnim(d); err == nil {
			for i := range s.Motions {
				if _, _, err := s.bake(i); err != nil {
					t.Error(n, s.Motions[i].Name, err)
				}
			}
			t.Log(n, len(s.Motions), "animations", len(s.Joints), "joints")
			if out := os.Getenv("SUDEKI_HOM_OUT"); out != "" {
				j, _ := json.Marshal(obj{"joints": s.Joints, "motions": s.Motions})
				os.WriteFile(filepath.Join(out, n+".json"), j, 0o644)
				for i := range s.Motions {
					b, _, _ := s.bake(i)
					os.WriteFile(filepath.Join(out, n+"."+s.Motions[i].Name+".bin"), b, 0o644)
				}
			}
		} else if b, err := parseSkin(d); err == nil {
			tex := []string{}
			for _, g := range b.Groups {
				tex = append(tex, g.Texture)
			}
			secs, _ := homIndex(d, len(d))
			f := &homFile{joints: b.Joints, bones: readSkin(d, secs).bones()}
			if a, err := os.ReadFile(filepath.Join(dir, "buki.hom")); err == nil {
				s, _ := parseAnim(a)
				t.Log("bones alike", s.sameBones(f))
			}
			t.Log(n, b.Corners, "corners", len(b.Faces)/12, "faces", strings.Join(tex, " "))
			if out := os.Getenv("SUDEKI_HOM_OUT"); out != "" {
				j, _ := json.Marshal(b)
				os.WriteFile(filepath.Join(out, n+".json"), j, 0o644)
			}
		} else {
			t.Error(n, err)
		}
	}
}

func TestAnimationPage(t *testing.T) {
	a := demoApp(t)
	g := a.g
	repl := map[uint32][]byte{}
	put := func(n string, b []byte) {
		h := nameHash(n)
		repl[h] = b
		if n[0] != '?' {
			g.names[h] = n
		}
	}
	table := buildTagged([]*Node{grp("AnimScript File", grp("StateDetails Element", append([]*Node{vT("Animation state", "ANIMID_SLIDE")}, vR("ArmedAnimation", "CL_DEMO_SLIDE:64")...)...))})
	put("demo.hom", demoAnim())
	put("?unnamed", demoAnim())
	put("demo_body.hom", demoBody())
	put("pc_Demo.ani", table)
	put("junk.hom", append([]byte("HOM\x05\xff\xff\xff\xff"), make([]byte, 4000)...))
	p := filepath.Join(t.TempDir(), "with.baf")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeBaf(f, g.sol, repl, false); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if g.sol, err = openBaf(p); err != nil {
		t.Fatal(err)
	}
	defer g.sol.Close()
	post := func(n string, r req) string {
		v, err := a.post(n, &r)
		if err != nil {
			t.Fatal(n, err)
		}
		j, _ := json.Marshal(v)
		return string(j)
	}
	sets := post("animSets", req{})
	if !strings.Contains(sets, `{"name":"demo.hom","title":"demo","count":2,"body":true,"mine":false}`) || strings.Count(sets, `"count"`) != 2 || !strings.Contains(sets, `"title":"Demo (#`) {
		t.Error(sets)
	}
	if l := post("animList", req{Name: "demo.hom"}); !strings.Contains(l, `"bodies":[{"name":"demo_body.hom","title":"demo_body","sure":true}]`) || !strings.Contains(l, "CL_Demo_Turn") {
		t.Error(l)
	}
	if u := post("animUses", req{Name: "demo.hom"}); u != `{"uses":{"CL_Demo_Slide":[{"file":"pc_Demo.ani","state":"SLIDE"}]}}` {
		t.Error(u)
	}
	if b := post("animBody", req{Name: "demo_body.hom"}); !strings.Contains(b, `"corners":3`) {
		t.Error(b)
	}
	if b, err := a.animBake("demo.hom", 0, nil); err != nil || len(b) != 21*2*40 {
		t.Error(len(b), err)
	}
	if _, err := a.animBake("demo.hom", 7, nil); err == nil {
		t.Error("an animation that is not there")
	}
	if _, err := a.animBody("pc_Demo.ani"); err == nil {
		t.Error("a table is no body")
	}
}
