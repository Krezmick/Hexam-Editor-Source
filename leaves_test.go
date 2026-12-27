package main

import (
	"encoding/binary"
	"image"
	"os"
	"strings"
	"testing"
)

func TestLeafRules(t *testing.T) {
	rules := leafRules(nil)
	leaf := func(n string) bool { k, _ := rules(n); return k != 0 }
	for _, n := range strings.Fields("nbw_leafy1.sqx Dark_leafNEW.sqx IC_bigbush005.sqx shad_ivy.sqx foliage_v1_col.sqx l_treetop.sqx T_A_birchd.sqx T_L_Purple2_andi.sqx Fur_Leaf_andi.sqx T_L_Green3_andi.sqx fur_leaf_snow.sqx NBW_leaf4.sqx leaf02.sqx") {
		if !leaf(n) {
			t.Error(n)
		}
	}
	for _, n := range strings.Fields("Falling_Leaves.sqx SUI_I204_LEAFOINTMENT.SQX nbw_singletreebillboard.sqx ic_treebark1e.sqx grass1.sqx rythicusleaf.sqx T_B_Pine6.sqx T_B_GoldBroun.sqx dcr_t_b_pine6.sqx nbw_tree_birch_base.sqx T_P_andi001.sqx") {
		if leaf(n) {
			t.Error(n)
		}
	}
	for n, w := range map[string]uint32{"t_a_birchd.sqx": leafPart, "shad_ivy.sqx": lowPart, "cc_long_grass.sqx": lowPart, "palm2.sqx": leafPart} {
		if k, own := rules(n); k != w || own {
			t.Error(n, k, own)
		}
	}
	others := leafRules([]Effect{{"Wind", "wind;\n// Also: grass*.sqx, SUI_X.sqx\n// Not: nbw_leafy1.sqx\n"}})
	mine := func(n string) bool { k, _ := others(n); return k != 0 }
	if _, own := others("sui_x.sqx"); !own {
		t.Error("a name in the shader counts without a look at the picture")
	}
	if !mine("grass1.sqx") || !mine("sui_x.sqx") || mine("nbw_leafy1.sqx") || !mine("shad_ivy.sqx") {
		t.Error("the names in the shader")
	}
	if f := os.Getenv("LEAF_NAMES"); f != "" {
		b, _ := os.ReadFile(f)
		var l []string
		for _, n := range strings.Fields(strings.ToLower(string(b))) {
			if strings.HasSuffix(n, ".sqx") && leaf(n) {
				l = append(l, n)
			}
		}
		t.Log(len(l), l)
	}
}

func TestWindAndSwarm(t *testing.T) {
	w := Effect{"Wind", "static const float Strength = 1.5; // 0 to 3\nstatic const float Direction = 400;\nwind;\n"}
	if w.needs() != "v" || w.numbers(0, 0) != "1500 1000 1000 700 360000" || checkShader("Wind", w.Src) != nil {
		t.Error(w.needs(), w.numbers(0, 0))
	}
	s := Effect{"Flies", "static const float Count = 20; // 1 to 64\nstatic const float Low = -0.5;\nstatic const float World = 2;\nfloat4 swarm() { return 1; }"}
	if s.needs() != "s" || s.numbers(0.5, -0.7) != "20000 9000 1000 3000 -500 2000 2000 0 8000 500 -700 1050 350 1000" || checkShader("Flies", s.Src) != nil || !strings.HasPrefix(s.whole(), swarmHead) {
		t.Error(s.needs(), s.numbers(0.5, -0.7))
	}
	if (Effect{Src: "// wind;\nfloat4 main("}).wind() {
		t.Error("only spoken about")
	}
}

// The pack with the butterflies, when SWARM_PACK names it.
func TestSwarmPack(t *testing.T) {
	f := os.Getenv("SWARM_PACK")
	if f == "" {
		t.Skip("SWARM_PACK not set")
	}
	d, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	a := demoApp(t)
	m, err := a.importMod(d)
	if err != nil || len(m.warn) != 0 {
		t.Fatal(err, m.warn)
	}
	do(t, a, "enable", req{ID: m.ID, On: true})
	do(t, a, "newMod", req{Name: "Wind"})
	for _, e := range presets() {
		if e.wind() {
			do(t, a, "putShader", req{Name: e.Title, Src: e.Src})
		}
	}
	r := do(t, a, "apply", req{})
	b, _ := os.ReadFile(a.g.forge("runtime", "effects.txt"))
	t.Logf("%v\n%s", r, b)
	if s := string(b); !strings.Contains(s, "Butterflies\ts\t3000 11000 1100 3500 500 2400 1000 0 7000 620 -620 1050 350 1000") || !strings.Contains(s, "Moths\ts\t3000 10000 900 2600 700 2300 2000 0 11000 620 -620 1050 350 1000") || !strings.Contains(s, "Wind in the leaves\tv\t1000 1000 1000 700 40000") {
		t.Error("the numbers do not arrive")
	}
	for _, e := range []string{"butterflies", "moths"} {
		x, _ := os.ReadFile("/home/claude/swarm/shaders/" + e + ".hlsl")
		if n := strings.Count(string(x), "static const float"); n > 0 && len(knobs(string(x))) != n {
			t.Error(e, "not every number has a slider")
		}
	}
}

// The layer is told which pictures are leaves, and which skies belong to which world.
func TestLeavesAndSkies(t *testing.T) {
	a := demoApp(t)
	pic := func(n string, holes bool, shade byte) texKey {
		im := image.NewNRGBA(image.Rect(0, 0, 32, 32))
		for i := 0; i < len(im.Pix); i += 4 {
			im.Pix[i], im.Pix[i+1], im.Pix[i+3] = shade, byte(i/64), 255
			if holes && i/4%32 < 16 {
				im.Pix[i+3] = 0
			}
		}
		x := blank(sqxBGRA, 32, 32, 1)
		x.fill(im)
		must(t, os.WriteFile(a.g.file(n), x.file(), 0o644))
		h := nameHash(n)
		a.g.loose[h], a.g.names[h] = n, n
		return x.key()
	}
	leaf, bark, day, night := pic("NBW_leafy1.sqx", true, 1), pic("plant01.sqx", false, 2), pic("cas_skydome.sqx", false, 3), pic("shadow_skydome3.sqx", false, 4)
	fx := []Effect{{"W", "wind;"}, {"S", "float4 swarm() { return 1; }"}}
	for _, on := range []bool{true, false} {
		if !on {
			fx = nil
		}
		must(t, a.g.writeSky(nil, false, fx))
		b, _ := os.ReadFile(a.g.forge("runtime", "sky.idx"))
		l, _ := os.ReadFile(a.g.forge("runtime", "leaves.txt"))
		if s := string(l); on != (strings.Contains(s, "nbw_leafy1.sqx\t32 x 32\tmoves\r\n") && strings.Contains(s, "plant01.sqx\t32 x 32\tstays still")) {
			t.Error(on, s)
		}
		got := map[uint32]uint32{}
		for i := 8; i+16 <= len(b); i += 16 {
			got[binary.LittleEndian.Uint32(b[i:])] = binary.LittleEndian.Uint32(b[i+12:])
		}
		want := map[uint32]uint32{leaf.A: 7, day.A: 0x200, night.A: 0x101}
		if !on {
			want = map[uint32]uint32{night.A: 1}
		}
		for _, k := range []texKey{leaf, bark, day, night} {
			if got[k.A] != want[k.A] {
				t.Errorf("%v: %#x, not %#x", on, got[k.A], want[k.A])
			}
		}
	}
}

// A lower quality of the textures leaves out the largest sizes.
func TestKeysOfAllSizes(t *testing.T) {
	x := blank(sqxDXT5, 128, 64, 8)
	im := image.NewNRGBA(image.Rect(0, 0, 128, 64))
	for i := range im.Pix {
		im.Pix[i] = byte(i * 7 / 5)
	}
	x.fill(im)
	k := x.keys()
	if len(k) != 3 || k[0] != x.key() || k[1].Size != 64|32<<16 || k[2].Size != 32|16<<16 || k[0].A == k[1].A {
		t.Error(k)
	}
}
