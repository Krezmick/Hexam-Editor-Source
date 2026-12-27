package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func painted(w, h int, f func(x, y int) color.NRGBA) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetNRGBA(x, y, f(x, y))
		}
	}
	return im
}

func pngBytes(im image.Image) []byte {
	var b bytes.Buffer
	png.Encode(&b, im)
	return b.Bytes()
}

func far(a, b *image.NRGBA) (worst int) {
	for i := range a.Pix {
		d := int(a.Pix[i]) - int(b.Pix[i])
		worst = max(worst, d, -d)
	}
	return
}

// A texture of 256 colours used to keep its old colours.
func TestNewColoursAndSizes(t *testing.T) {
	blue := func(x, y int) color.NRGBA { return color.NRGBA{uint8(x), 0, 255, 255} }
	for _, c := range []struct {
		f, w, h int
		menu    bool
		ww, wh  int
	}{{sqxPal, 128, 128, false, 128, 128}, {sqxPal, 256, 256, false, 256, 256}, {sqxPal, 256, 256, true, 128, 128}, {sqxBGRA, 512, 256, false, 512, 256}, {sqxDXT1, 256, 256, false, 256, 256}, {sqxDXT1, 100, 130, false, 128, 128}, {sqxDXT5, 1, 1, false, 1, 1}} {
		f := c.f
		orig := demoTexture(f, 128, 128, color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 255, 0, 255})
		n, err := replaceSqx(orig, pngBytes(painted(c.w, c.h, blue)), c.menu)
		must(t, err)
		if len(n)%bafAlign != 0 {
			t.Errorf("%+v: %d bytes", c, len(n))
		}
		x, err := openSqx(n)
		must(t, err)
		if x.W != c.ww || x.H != c.wh {
			t.Errorf("%+v: became %d by %d", c, x.W, x.H)
		}
		want := resize(painted(c.w, c.h, blue), x.W, x.H)
		limit := 12
		if x.Fmt == sqxBGRA {
			limit = 1
		}
		if d := far(x.image(0), want); d > limit {
			t.Errorf("%+v: colours are off by %d", c, d)
		}
	}
}

func TestDDS(t *testing.T) {
	for _, f := range []int{sqxPal, sqxBGRA, sqxBGRX, sqxDXT1, sqxDXT5} {
		x, err := openSqx(demoTexture(f, 64, 64, color.NRGBA{200, 90, 10, 255}, color.NRGBA{10, 60, 220, 255}))
		must(t, err)
		im, err := readPicture(x.dds())
		must(t, err)
		if far(im, x.image(0)) != 0 {
			t.Errorf("format %x is not the same after DDS", f)
		}
	}
	// DXT3 has its alpha in plain numbers.
	x := blank(sqxDXT5, 8, 8, 1)
	x.fill(painted(8, 8, func(x, y int) color.NRGBA { return color.NRGBA{255, 255, 255, 255} }))
	b := x.dds()
	copy(b[84:], "DXT3")
	for i := 128; i < len(b); i += 16 {
		copy(b[i:], []byte{0x10, 0x32, 0x54, 0x76, 0x98, 0xba, 0xdc, 0xfe})
	}
	im, err := readPicture(b)
	must(t, err)
	if im.NRGBAAt(5, 0).A != 17 || im.NRGBAAt(3, 7).A != 15*17 {
		t.Error("alpha of DXT3", im.NRGBAAt(5, 0), im.NRGBAAt(3, 7))
	}
	for i := 0; i < len(b); i += 7 { // cut short, never a crash
		readPicture(b[:i])
	}
	for i := 4; i < 128; i++ {
		c := append([]byte{}, b...)
		c[i] ^= 0xff
		readPicture(c)
	}
}

const testShader = "static const float A = 0.5; // 0 to 1, Amount\nfloat4 main(float2 uv : TEXCOORD0) : COLOR { return float4(Pixel(uv) * A, 1); }\n"

func TestRuntimeFiles(t *testing.T) {
	a := demoApp(t)
	at := func(p ...string) string { return filepath.Join(append([]string{a.g.Dir}, p...)...) }
	do(t, a, "newMod", req{Name: "Art"})
	big := painted(1024, 1024, func(x, y int) color.NRGBA { return color.NRGBA{uint8(x), uint8(y), 80, 255} })
	must(t, a.putTexture("GROTESQUE.sqx", pngBytes(big)))
	must(t, a.putTexture("SFE_OPTION1.SQX", pngBytes(painted(200, 200, func(x, y int) color.NRGBA { return color.NRGBA{0, 0, uint8(x), 255} }))))
	do(t, a, "putShader", req{Name: "Half", Src: testShader})
	if _, err := a.post("putShader", &req{Name: "Bad", Src: "nothing"}); err == nil || a.edit.section("shader", "Bad", false) != nil {
		t.Error("took a shader without main")
	}
	if exists(at(runtimeName)) {
		t.Error("the layer came before Apply")
	}
	do(t, a, "apply", req{})
	if b, _ := os.ReadFile(at(runtimeName)); !bytes.Equal(b, runtimeDLL) {
		t.Fatal("the layer is not in the game folder")
	}
	run := func(p ...string) string { return at(append([]string{homeDir, "runtime"}, p...)...) }
	fx, _ := os.ReadFile(run("effects.txt"))
	if !strings.HasPrefix(string(fx), `shaders\00-`) || !strings.HasSuffix(string(fx), "\tHalf\n") {
		t.Errorf("effects: %q", fx)
	}
	idx, _ := os.ReadFile(run("textures.idx"))
	if n := binary.LittleEndian.Uint32(idx[4:]); n != 4 || len(idx) != 8+64 {
		t.Errorf("%d keys", n)
	}
	// The archive has the large one as well; the menu picture kept its size.
	b, err := openBaf(at(solName))
	must(t, err)
	d, _ := b.Get(nameHash("GROTESQUE.sqx"))
	x, err := openSqx(d)
	must(t, err)
	d, _ = b.Get(nameHash("SFE_OPTION1.SQX"))
	y, err := openSqx(d)
	must(t, err)
	b.Close()
	if x.W != 1024 || y.W != 128 || y.Fmt != sqxBGRA {
		t.Error(x.W, y.W, y.Fmt)
	}
	// A change of the shader reaches a running game without Apply.
	do(t, a, "putShader", req{ID: "Half", Name: "Third", Src: strings.Replace(testShader, "0.5", "0.3", 1)})
	if fx, _ = os.ReadFile(run("effects.txt")); !strings.HasSuffix(string(fx), "\tThird\n") || strings.Count(string(fx), "\n") != 1 {
		t.Errorf("effects: %q", fx)
	}
	if l, _ := filepath.Glob(run("shaders", "*")); len(l) != 1 {
		t.Error(l)
	}
	// What the game reports is shown with names.
	var seen []byte
	for _, n := range []string{"GROTESQUE.sqx", "SFE_Background_Clouds1.sqx"} {
		o, _ := a.g.entry(nameHash(n))
		s, _ := openSqx(o)
		for _, v := range []uint32{s.key().A, s.key().B, s.key().Size, 0} {
			seen = binary.LittleEndian.AppendUint32(seen, v)
		}
	}
	seen = append(append(seen, seen[:16]...), make([]byte, 16)...)
	os.WriteFile(run("seen.bin"), seen, 0o644)
	os.WriteFile(run("log.txt"), []byte("reading effects\r\neffect error in Third: (2): error X1\r\n(3): more\r\ntexture 1 replaced\r\n"), 0o644)
	v := do(t, a, "seen", req{}).(obj)
	if r := v["files"].([]seenRow); len(r) != 2 || r[0].Name != a.g.nameOf(nameHash("GROTESQUE.sqx")) || !r[0].Changed || r[1].Changed || v["unknown"] != 1 {
		t.Errorf("%+v", v)
	}
	if s := a.g.runtimeState(); s["textures"] != 1 || len(s["errors"].([]string)) != 2 {
		t.Errorf("%+v", s)
	}
	// Merging keeps the shaders.
	do(t, a, "newMod", req{Name: "More"})
	do(t, a, "putShader", req{Name: "Colours", Src: presets()[1].Src})
	m, err := a.merge([]string{"art", "more"}, nil, "Both", true)
	must(t, err)
	if m.section("shader", "Third", false) == nil || m.section("shader", "Colours", false) == nil || len(m.Files) != 4 {
		t.Error(m.text())
	}
	ms, _ := a.modsByID([]string{m.ID})
	if c, err := parseMod(ms[0].text()); err != nil || c.section("shader", "Colours", false) == nil {
		t.Error(err)
	}
	do(t, a, "apply", req{})
	if fx, _ = os.ReadFile(run("effects.txt")); strings.Count(string(fx), "\n") != 2 {
		t.Errorf("effects: %q", fx)
	}
	// Off, and everything back.
	do(t, a, "runtime", req{On: false})
	do(t, a, "apply", req{})
	if exists(at(runtimeName)) || exists(run("effects.txt")) {
		t.Error("switched off, but still there")
	}
	do(t, a, "runtime", req{On: true})
	do(t, a, "apply", req{})
	if !exists(at(runtimeName)) {
		t.Error("switched on, but not there")
	}
	do(t, a, "restore", req{})
	if exists(at(runtimeName)) {
		t.Error("still there after restoring")
	}
	// Another program's file is never touched.
	os.WriteFile(at(runtimeName), []byte("ReShade"), 0o644)
	r := do(t, a, "apply", req{}).(obj)
	if b, _ := os.ReadFile(at(runtimeName)); string(b) != "ReShade" || !strings.Contains(r["note"].(string), "left alone") {
		t.Errorf("%s %v", b, r["note"])
	}
	do(t, a, "restore", req{})
	if !exists(at(runtimeName)) {
		t.Error("removed the other program's file")
	}
}

func TestPresets(t *testing.T) {
	for _, e := range presets() {
		if err := checkShader(e.Title, e.Src); err != nil {
			t.Error(e.Title, err)
		}
		if n := strings.Count(e.Src, "static const float"); len(knobs(e.Src)) != n {
			t.Errorf("%s: %d of %d values have a slider", e.Title, len(knobs(e.Src)), n)
		}
	}
}

func TestShaderNeeds(t *testing.T) {
	want := map[string]string{"Ambient occlusion": "df", "God rays": "dlf", "God rays from bright places": "f", "Water": "dlwo", "Realistic water": "dlw", "Bloom": "dfb5", "Surface detail": "d", "Contact shadows": "dlf", "Floor reflections": "df", "Depth of field": "df", "Armour and weapon reflections": "dlmf", "HDR look": "df", "Wind in the leaves": "v"}
	for _, e := range presets() {
		if e.needs() != want[e.Title] {
			t.Errorf("%s: %q", e.Title, e.needs())
		}
	}
	if u := (Effect{Src: "// Distance(uv), first(\nfloat4 main(" /* only spoken about */}).needs(); u != "" {
		t.Error(u)
	}
	if u := (Effect{Src: "float4 water() : COLOR { return Colour; }"}).needs(); u != "dw" {
		t.Error(u)
	}
	if w := (Effect{Src: "// float4 water()\nfloat4 main(float2 uv"}); w.water() || strings.Contains(w.whole(), "EyeAt") {
		t.Error("an ordinary shader is taken for water")
	}
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Light"})
	for _, e := range presets() {
		if e.Title == "God rays" || e.Title == "Smooth edges" {
			do(t, a, "putShader", req{Name: e.Title, Src: e.Src})
		}
	}
	do(t, a, "apply", req{})
	fx := a.g.forge("runtime", "effects.txt")
	b, _ := os.ReadFile(fx)
	if !strings.Contains(string(b), "\tGod rays\tdlf\n") || !strings.HasSuffix(string(b), "\tSmooth edges\n") {
		t.Errorf("%q", b)
	}
	// An older layer would not understand these, so it is not given them.
	os.WriteFile(a.g.file(runtimeName), append(append([]byte{}, runtimeMark...), " 1"...), 0o644)
	do(t, a, "putShader", req{ID: "God rays", Name: "Beams", Src: testShader})
	if n, _ := os.ReadFile(fx); string(n) != string(b) || a.g.runtimeState()["old"] != true {
		t.Error("written for an older layer")
	}
	do(t, a, "apply", req{})
	if n, _ := os.ReadFile(fx); string(n) == string(b) || a.g.runtimeState()["old"] != false {
		t.Error("the layer was not renewed")
	}
}

// Leaves a game folder for the test of the layer itself, see runtime/test.py.
func TestExportRuntime(t *testing.T) {
	out := os.Getenv("RUNTIME_OUT")
	if out == "" {
		t.Skip()
	}
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Art"})
	fx := []string{"GROTESQUE.sqx", "SFE_OPTION1.SQX", "SFE_Background_Clouds1.sqx"}
	for i, n := range fx {
		o, _ := a.g.entry(nameHash(n))
		os.WriteFile(filepath.Join(out, n+".old"), o, 0o644)
		must(t, a.putTexture(n, pngBytes(painted(256<<i, 256, func(x, y int) color.NRGBA { return color.NRGBA{uint8(x), uint8(y), uint8(40 * i), 255} }))))
	}
	for _, e := range append(presets()[1:3], presets()[5]) {
		do(t, a, "putShader", req{Name: e.Title, Src: e.Src})
	}
	do(t, a, "apply", req{})
	b, _ := openBaf(filepath.Join(a.g.Dir, solName))
	defer b.Close()
	for _, n := range fx {
		d, _ := b.Get(nameHash(n))
		os.WriteFile(filepath.Join(out, n+".new"), d, 0o644)
	}
	must(t, os.CopyFS(filepath.Join(out, "runtime"), os.DirFS(filepath.Join(a.g.Dir, homeDir, "runtime"))))
}

// The compiler that comes with the game knows no way out of a function from
// within an if, or before its end. It cannot be run here, so this looks for them.
func TestShaderReturns(t *testing.T) {
	early := regexp.MustCompile(`\b(if|else|for|while)\b[^;{}]*\breturn\b`)
	check := func(name, src string) {
		src = regexp.MustCompile(`//[^\n]*|/\*[\s\S]*?\*/`).ReplaceAllString(src, "")
		if early.MatchString(src) {
			t.Errorf("%s: %q", name, early.FindString(src))
		}
		depth := 0
		for i := range src {
			switch {
			case src[i] == '{':
				depth++
			case src[i] == '}':
				depth--
			case strings.HasPrefix(src[i:], "return ") && depth > 1:
				t.Errorf("%s: return within a block", name)
			case strings.HasPrefix(src[i:], "return ") && depth == 1:
				if rest := src[i:]; strings.TrimSpace(rest[strings.Index(rest, ";")+1:])[0] != '}' {
					t.Errorf("%s: something comes after a return", name)
				}
			}
		}
	}
	for _, p := range presets() {
		check(p.Title, p.whole())
	}
	b, err := os.ReadFile("runtime/d3d9.c")
	must(t, err)
	text := regexp.MustCompile(`"\s*\n\s*"`).ReplaceAllString(string(b), "")
	n := 0
	for _, s := range regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"`).FindAllString(text, -1) {
		if strings.Contains(s, "return") && strings.Contains(s, "{") {
			check(s[:min(len(s), 60)], s[1:len(s)-1])
			n++
		}
	}
	if n < 6 {
		t.Error("only", n, "shaders of the layer were found")
	}
}

func TestOneWater(t *testing.T) {
	w := func(s string) Effect { return Effect{s, "float4 water() : COLOR { return Colour; }"} }
	fx := oneWater([]Effect{w("a"), {"b", testShader}, w("c"), {"d", testShader}})
	if len(fx) != 3 || fx[0].Title != "b" || fx[1].Title != "c" || fx[2].Title != "d" {
		t.Error(fx)
	}
}

// The Glow of an earlier version becomes Bloom, on the page and in the game.
func TestGlowBecomesBloom(t *testing.T) {
	dir := os.Getenv("OLD_SHADERS")
	if dir == "" {
		t.Skip()
	}
	b, err := os.ReadFile(filepath.Join(dir, "glow139.hlsl"))
	must(t, err)
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Light"})
	do(t, a, "putShader", req{Name: "Colours", Src: testShader})
	do(t, a, "putShader", req{Name: "Glow", Src: strings.Replace(string(b), "Amount = 0.35;", "Amount = 0.7;", 1)})
	do(t, a, "apply", req{})
	if l, _ := os.ReadFile(a.g.forge("runtime", "effects.txt")); !strings.Contains(string(l), "\tBloom\tdfb5\n") {
		t.Errorf("%q", l)
	}
	for range 2 {
		v := do(t, a, "shaders", req{}).(obj)["mine"].([]shaderView)
		if len(v) != 2 || v[1].Title != "Bloom" || !strings.Contains(v[1].Src, "WideBlur") || !strings.Contains(v[1].Src, "Amount = 0.7;") {
			t.Fatal(v)
		}
	}
	if len(a.edit.Files) != 2 {
		t.Error(len(a.edit.Files), "files")
	}
}
