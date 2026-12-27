package main

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"os"
	"strings"
	"testing"
)

// A butterfly as the game has them: animations and body in one file, a flat
// piece for each wing. It flies along its z axis, or stands still.
func demoButterfly(way float64, turned bool) []byte {
	up := func(b []byte) []byte { return append(b, make([]byte, -len(b)&15)...) }
	const pics = 25
	track := func(n, fl int) []byte { return words(n | fl<<16) }
	still := words(track(1, 0x38))
	move := words(track(pics, 1|0x10|0x20), 0.0)
	for i := 0; i < pics; i++ {
		move = words(move, math.Sin(float64(i)/7)*0.2, 1.0, float64(i)*way)
	}
	beat := func(side float64) []byte {
		b := words(track(pics, 2|0x40|8|0x20), 0.0)
		for i := 0; i < pics; i++ {
			a := side * 0.5 * (0.3 + math.Sin(float64(i)))
			b = words(b, 0.0, 0.0, math.Sin(a), math.Cos(a))
		}
		return b
	}
	var off, d []byte
	for _, t := range [][]byte{still, move, beat(1), beat(-1)} {
		off, d = words(off, len(d)), append(d, t...)
	}
	main := words(homAnim, 0xffffffff, 1, 4, 1, 1, 0, 0, 0, 0, 1,
		partHash("Root"), 0xffff, partHash("Body"), 0, partHash("pPlane11"), 1, partHash("pPlane12"), 1, 0, 1, 2, 3,
		partHash("Moving"), float64(pics-1), 0, 0, 0, 0, 0, 0, make([]byte, 0x54-32), 0,
		4, 0, 0, len(d), off, d, 0, 1, 2, 3)
	main = up(words(up(main), nameList(), 0, 0))
	skin := len(main)
	mat := words(0x80000101, 1.0, 1.0, 0, 0)
	head := words(homSkin, 0, 6, 0, 1, 1, 3, 3, make([]byte, 0x50-24), 1, mat, 1, partHash("WingSG"),
		0, 1, 1, 1|6<<16, 1|1<<16, uint32(0x219091), 0, 1, 0, 0, 8, 12, 0, 0x40, 8, 0, 12, 0, 0, 0)
	head = up(words(head, 4, 0))
	for i := 0; i < 4; i++ {
		head = words(head, 1.0, 0.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 0.0, 1.0)
	}
	head = words(head, 2, 2, 3)
	var v []byte
	for side := 0; side < 2; side++ {
		x := 0.4 * float64(1-2*side)
		for _, c := range [][4]float64{{0, 0.2, 0.75, 0}, {x, 0.2, 0.75, 1}, {0, -0.3, 0.25, 0}, {x, -0.3, 0.25, 1}} { // in the picture the wing lies on its side
			z := c[1]
			if turned {
				z = -z
			}
			v = append(v, words(c[0], 0.0, z, 0.0, 1.0, 0.0, int(uint32(c[2]*2048)|uint32(c[3]*2048)<<16), []byte{byte(side), 0, 255})...)
		}
	}
	idx := []byte{0, 0, 1, 0, 2, 0, 2, 0, 1, 0, 3, 0, 4, 0, 5, 0, 6, 0, 6, 0, 5, 0, 7, 0}
	return homFileOf(0, append(main, head...), 1, v, 0x20, idx, 0x18, nameList("butterfly"), 0x2c, words(1, 0, skin+0x68), 0x0c, nameList("Root", "Body", "pPlane11", "pPlane12", "Moving", "WingSG"))
}

// Orange at the front and blue at the back, the front wing longer, on white that cannot be seen.
func demoWing() *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			c := [4]byte{255, 255, 255, 0}
			if front := x >= 32 && x < 48; front && y < 60 {
				c = [4]byte{255, 120, 0, 255}
				if y > 54 {
					c = [4]byte{10, 5, 5, 255} // the outline
				}
			} else if x >= 16 && x < 32 && y < 40 {
				c = [4]byte{0, 0, 255, 255}
			}
			copy(im.Pix[im.PixOffset(x, y):], c[:])
		}
	}
	return im
}

func TestWings(t *testing.T) {
	get := func(n string) *image.NRGBA {
		if n != "butterfly" {
			t.Error("asked for", n)
		}
		return demoWing()
	}
	for _, c := range []struct {
		way    float64
		turned bool
	}{{0.2, false}, {-0.2, true}, {0, false}, {0, true}} {
		w, err := wingOf(demoButterfly(c.way, c.turned), get)
		if err != nil {
			t.Fatal(c, err)
		}
		if math.Abs(w.front-0.625) > 0.01 || math.Abs(w.back+0.625) > 0.01 {
			t.Error(c, "from", w.front, "to", w.back)
		}
		at := func(x, y int) [4]byte { return [4]byte(w.pic.Pix[w.pic.PixOffset(x, y):][:4]) }
		if a := at(60, 60); a[0] < 240 || a[2] > 10 || a[3] != 255 {
			t.Error(c, "the front wing is", a)
		}
		if a := at(60, 200); a[2] < 240 || a[0] > 10 || a[3] != 255 {
			t.Error(c, "the back wing is", a)
		}
		if a := at(250, 60); a[3] != 0 || a[0] > 40 || a[1] > 40 {
			t.Error(c, "beside the dark outline is", a)
		}
	}
	if _, err := wingOf(demoAnim(), get); err == nil {
		t.Error("something else has wings")
	}
	if n := os.Getenv("WING_OUT"); n != "" {
		w, _ := wingOf(demoButterfly(0.2, false), get)
		b := pngBytes(w.pic)
		os.WriteFile(n, b, 0o644)
	}
}

// From the names in a shader to what the layer reads.
func TestWingsForSwarm(t *testing.T) {
	a := demoApp(t)
	put := func(n string, b []byte) {
		must(t, os.WriteFile(a.g.file(n), b, 0o644))
		h := nameHash(n)
		a.g.loose[h], a.g.names[h] = n, n
	}
	put("FlyA.hom", demoButterfly(0.2, false))
	x := blank(sqxBGRA, 64, 64, 1)
	x.fill(demoWing())
	put("butterfly.sqx", x.file())
	src := "// Wings of: FlyA.hom, FlyA, Gone.hom\nstatic const float World = 1;\nfloat4 swarm() { return Wing(At); }"
	do(t, a, "newMod", req{Name: "Flies"})
	do(t, a, "putShader", req{Name: "Flies", Src: src})
	do(t, a, "apply", req{})
	b, _ := os.ReadFile(a.g.forge("runtime", "effects.txt"))
	f := strings.Split(strings.TrimSpace(string(b)), "\t")
	if len(f) != 6 || f[2] != "s" || !strings.HasSuffix(f[3], " 8000 625 -625 1050 350 1000") || f[5] != "2" {
		t.Fatalf("%q", f)
	}
	d, err := os.ReadFile(a.g.forge("runtime", strings.ReplaceAll(f[4], `\`, "/")))
	if err != nil || len(d) < 2*256*256*4 {
		t.Error(len(d), err)
	}
	do(t, a, "dropShader", req{Name: "Flies"})
	do(t, a, "apply", req{})
	if exists(a.g.forge("runtime", "wings")) {
		t.Error("the wings are still there")
	}
	// also on the page with the animations: both in one file
	s, err := parseSkin(demoButterfly(0.2, false))
	if err != nil || s.Corners != 8 || s.Joints != 4 {
		t.Error(err)
	}
}

// A swarm with pictures of the mod: they come along in the pack, are found by
// their names, and are laid side by side for the layer.
func TestCritters(t *testing.T) {
	a := demoApp(t)
	im := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+3] = byte(i/4%40*6), 255 // the right side is redder
	}
	var p bytes.Buffer
	must(t, png.Encode(&p, im))
	m := &Mod{ID: "bugs", Name: "Bugs", Files: map[string][]byte{"shaders/b.hlsl": []byte("// Pictures: Red bug, red  BUG , Gone\nstatic const float Swing = 0.4;\nfloat4 swarm() { return Insect(Place()); }"), "pictures/r.png": p.Bytes()}}
	m.section("shader", "Bugs", true).Ops = []*Op{{Path: "from", Op: "=", Val: "shaders/b.hlsl"}}
	m.section("picture", "Red bug", true).Ops = []*Op{{Path: "from", Op: "=", Val: "pictures/r.png"}}
	d, ext, err := m.encode()
	must(t, err)
	n, err := decodeMod(d)
	if err != nil || ext != extPack || len(n.Files) != 2 || n.text() != m.text() || n.content() != m.content() {
		t.Fatal(err, ext, len(n.Files))
	}
	x, err := a.importMod(d)
	must(t, err)
	do(t, a, "enable", req{ID: x.ID, On: true})
	ms, err := a.g.enabledMods()
	must(t, err)
	rep, _ := compile(a.g, ms)
	if len(rep.Errors) != 0 || len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0].Message, "Gone") || rep.Warnings[0].Mod != "Bugs" {
		t.Error(rep.Errors, rep.Warnings)
	}
	do(t, a, "apply", req{})
	b, _ := os.ReadFile(a.g.forge("runtime", "effects.txt"))
	f := strings.Split(strings.TrimSpace(string(b)), "\t")
	if len(f) != 6 || !strings.HasSuffix(f[3], " 1000 -1000 400 350 1000") || f[5] != "2w" {
		t.Fatalf("%q", f)
	}
	s, err := os.ReadFile(a.g.forge("runtime", strings.ReplaceAll(f[4], `\`, "/")))
	must(t, err)
	o, err := readDDS(s)
	must(t, err)
	if o.Rect.Dx() != 512 || o.NRGBAAt(0, 128).A != 0 || o.NRGBAAt(255, 128).A != 0 || o.NRGBAAt(8, 128).A != 255 || o.NRGBAAt(248, 128).R < 200 || o.NRGBAAt(264, 128).R > 40 {
		t.Error("the sheet is wrong", o.Rect, o.NRGBAAt(248, 128), o.NRGBAAt(264, 128))
	}
	// merged with another mod nothing is lost; a second picture of that name is a conflict
	other, err := parseMod("[mod]\nname = Other\n[shader Plain]\nfrom = p.hlsl\n[picture red BUG]\nfrom = q.png\n")
	must(t, err)
	im.Pix[0] = 9
	p.Reset()
	must(t, png.Encode(&p, im))
	other.Files["p.hlsl"], other.Files["q.png"] = []byte("float4 main(float2 uv : TEXCOORD0) : COLOR { return 1; }"), p.Bytes()
	both, r, err := mergeMods(a.g, []*Mod{n, other}, nil, "Both")
	if err != nil || len(r.Conflicts) != 1 || r.Conflicts[0].Kind != "picture" || len(both.Files) != 3 || both.section("picture", "Red bug", false) == nil {
		t.Error(err, len(r.Conflicts), len(both.Files))
	}
	n.Files["pictures/r.png"] = []byte("no picture")
	if rep, _ := compile(a.g, []*Mod{n}); len(rep.Errors) != 1 {
		t.Error("a broken picture passes")
	}
}

// The pack itself, when CRITTER_PACK names it.
func TestCritterPack(t *testing.T) {
	f := os.Getenv("CRITTER_PACK")
	if f == "" {
		t.Skip("CRITTER_PACK not set")
	}
	d, err := os.ReadFile(f)
	must(t, err)
	a := demoApp(t)
	m, err := a.importMod(d)
	if err != nil || len(m.warn) != 0 {
		t.Fatal(err, m.warn)
	}
	do(t, a, "enable", req{ID: m.ID, On: true})
	ms, _ := a.g.enabledMods()
	rep, _ := compile(a.g, ms)
	if len(rep.Errors)+len(rep.Warnings) != 0 || len(rep.pictures) != 6 {
		t.Error(rep.Errors, rep.Warnings)
	}
	for _, e := range rep.effects {
		if n := strings.Count(e.Src, "static const float"); len(knobs(e.Src)) != n {
			t.Error(e.Title, "not every number has a slider", len(knobs(e.Src)), n)
		}
	}
	do(t, a, "apply", req{})
	if o := os.Getenv("CRITTER_OUT"); o != "" {
		must(t, os.CopyFS(o, os.DirFS(a.g.forge("runtime"))))
	}
	b, _ := os.ReadFile(a.g.forge("runtime", "effects.txt"))
	t.Logf("\n%s", b)
}
