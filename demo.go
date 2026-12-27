package main

// A small made-up data set in the game's formats, to try the program and
// run its tests without the game. It contains nothing from Sudeki.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
)

func grp(name string, kids ...*Node) *Node { return &Node{Name: name, Kids: kids} }
func val(name string, b []byte) *Node      { return &Node{Name: name, Leaf: true, Val: b} }
func vF(n string, f float64) *Node {
	return val(n, binary.LittleEndian.AppendUint32(nil, math.Float32bits(float32(f))))
}
func vI(n string, i int) *Node {
	return val(n, binary.LittleEndian.AppendUint32(nil, uint32(int32(i))))
}
func vS(n string, i int) *Node {
	return val(n, binary.LittleEndian.AppendUint16(nil, uint16(int16(i))))
}
func vB(n string, b bool) *Node {
	if b {
		return val(n, []byte{1})
	}
	return val(n, []byte{0})
}
func vT(n, s string) *Node {
	t := grp(n, val("length", nil), val("string", nil))
	setText(t, s)
	return t
}
func vE(n, s string) []*Node {
	for i, e := range schema[n][0].Enum {
		if e == s {
			return []*Node{vI(n+":enum_int_value", i), vT(n, s)}
		}
	}
	panic("no enum " + n + " " + s)
}
func vR(n, ref string) []*Node {
	return []*Node{vT(n, ref), vI(n+"ResourceHash", int(int32(refHash(ref))))}
}
func st(n string, f float64) *Node { return grp(n, vF("Number Value", f)) }

func bafBytes(filler byte, files [][2]any) []byte {
	b := &Baf{Version: 4, Flag: 1, Filler: filler, byHash: map[uint32]int{}}
	repl := map[uint32][]byte{}
	for _, f := range files {
		repl[nameHash(f[0].(string))] = f[1].([]byte)
	}
	var out bytes.Buffer
	if err := writeBaf(&out, b, repl, false); err != nil {
		panic(err)
	}
	return out.Bytes()
}

func demoTexture(f, w, h int, a, b color.NRGBA) []byte {
	mips := 1
	for 1<<mips <= max(w, h) && mips < 6 {
		mips++
	}
	lg := func(n int) uint32 { return uint32(math.Log2(float64(n))) }
	n := 0
	for i := 0; i < mips; i++ {
		n += sqxLevel(f, max(1, w>>i), max(1, h>>i))
	}
	pal := n
	if f == sqxPal {
		n += 1024
	}
	n = (n + 4 + 0x7ff) &^ 0x7ff
	d := make([]byte, n)
	if f == sqxPal {
		for i := 0; i < 256; i++ {
			mix := func(x, y uint8) byte { return byte((int(x)*(255-i) + int(y)*i) / 255) }
			copy(d[pal+4*i:], []byte{mix(a.B, b.B), mix(a.G, b.G), mix(a.R, b.R), 255})
		}
	}
	binary.LittleEndian.PutUint32(d[n-4:], 0x23|uint32(f)<<8|uint32(mips)<<16|lg(w)<<20|lg(h)<<24)
	t, err := openSqx(d)
	if err != nil {
		panic(err)
	}
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-float64(w)/2, float64(y)-float64(h)/2
			k := math.Min(1, math.Hypot(dx, dy)/(float64(w)/2))
			mix := func(p, q uint8) uint8 { return uint8(float64(p)*(1-k) + float64(q)*k) }
			im.SetNRGBA(x, y, color.NRGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), 255})
		}
	}
	for i := 0; i < mips; i++ {
		if i > 0 {
			im = halve(im)
		}
		t.store(i, im)
	}
	return t.data
}

func demoItemID(i int) int { return i + i/3*7 }

func demoEntity(layout, file string, g *Node) []*Node {
	return append(append([]*Node{vT("Group Layout Name", layout)}, vR("GroupName", file+":2")...), g)
}

func demoStats(name string, nameID int, lvl, hp, sp, xp, pow, ess float64) *Node {
	return grp("CStats", st("Power", pow), st("Power Damage Multiplier", 1), st("Essence", ess), st("HitPoints", hp), st("Maximum HitPoints", hp),
		st("SkillPoints", sp), st("Maximum SkillPoints", sp), st("Level", lvl), st("ExperiencePointValue", xp),
		grp("Name", vT("String Value", name)), vI("NameStringID", nameID))
}

func demoData() (sol, fonts []byte) {
	type it struct {
		name, typ       string
		price, dmg, rnd int
		crit            float64
	}
	items := []it{{"Training Blade", "WeaponTal", 40, 15, 5, 0}, {"River Sabre", "WeaponTal", 320, 38, 9, 2.5}, {"Oak Staff", "WeaponAlice", 55, 9, 4, 0},
		{"Storm Rod", "WeaponAlice", 610, 31, 12, 5}, {"Bramble Claws", "WeaponBuki", 280, 24, 14, 7.5}, {"Pocket Cannon", "WeaponElco", 450, 42, 20, 1},
		{"Healing Draught", "Stat", 25, -1, 0, 0}, {"Old Map", "Plain", 0, -1, 0, 0}}
	bank := &StringBank{Version: 3, Groups: []strGroup{{ID: 1, Items: []strItem{{1, "Press the attack button to strike."}, {2, "Camp"}}}, {ID: 37}}}
	index := grp("ItemIndexArray", vI("Number of elements", len(items)))
	mgr := grp("CItemManager", vI("Number of Items", len(items)))
	for i, x := range items {
		bank.Groups[1].Items = append(bank.Groups[1].Items, strItem{uint16(5854 + 2*i), x.name}, strItem{uint16(5855 + 2*i), "A demo item called " + x.name + "."})
		id := demoItemID(i)
		index.Kids = append(index.Kids, grp(fmt.Sprintf("Element%d", i), vS("ItemIndexArray", id)))
		common := grp("Item Common Data")
		common.Kids = append(common.Kids, vE("Item Type", x.typ)...)
		common.Kids = append(common.Kids, vI("Inventory Capacity", 9), vB("Can be removed", true), vI("Item Price", x.price), vS("Item Name", 5854+2*i), vS("Item Desc.", 5855+2*i))
		common.Kids = append(common.Kids, vR("Item Model", fmt.Sprintf("DEMO_ITEM_%02d.HOM:41", i))...)
		cure := grp("Cure Status Effects")
		cure.Kids = append(cure.Kids, vE("Characters Affected", "User")...)
		cure.Kids = append(cure.Kids, vB("Cures poison", x.typ == "Stat"), vB("Cures slow", false), vF("Immunity Duration", 0))
		n := grp(fmt.Sprintf("Item %03d", id), append(vE("Item type", x.typ), common, cure)...)
		if x.dmg >= 0 {
			w := grp("Weapon Properties", vF("Critical Bonus", x.crit), vF("Fake Multiplier", 1), vB("Camera Shake On Fire", false))
			w.Kids = append(w.Kids, grp("Damage Types", append([]*Node{vI("Base Damage", x.dmg), vI("Random Damage", x.rnd)}, vE("Firing Rate", "Medium")...)...))
			runes := grp("Runes", vI("Number of elements", 2))
			for s := 0; s < 2; s++ {
				runes.Kids = append(runes.Kids, grp(fmt.Sprintf("Element%d", s), append(vE("Slot Size", "Small"), vI("Rune ID", -1), vB("Permanent", false))...))
			}
			w.Kids = append(w.Kids, runes)
			n.Kids = append(n.Kids, w)
		}
		mgr.Kids = append(mgr.Kids, n)
	}
	mgr.Kids = append(mgr.Kids[:1:1], append([]*Node{index}, mgr.Kids[1:]...)...)
	files := [][2]any{{itemsFile, buildTagged([]*Node{mgr})}}
	for _, m := range []struct {
		f                string
		lvl, hp, xp, pow float64
		wd, wr, atk      int
	}{{"MON_Grotesque.sol", 1, 500, 15, 0, 5, 5, 100}, {"MON_Grotesque_Trooper.sol", 3, 820, 32, 2, 8, 5, 120}, {"MON_Aquaticlaw.sol", 6, 1400, 70, 4, 14, 8, 160},
		{"MON_Archanite_Blue.sol", 11, 2600, 140, 8, 22, 10, 210}, {"MON_Archanite_Gold.sol", 17, 4800, 310, 12, 36, 14, 340}, {"BOSS_Talos.sol", 20, 26000, 2500, 20, 60, 25, 700}} {
		attacks := grp("Attacks", vI("Number of elements", 2))
		for i, n := range []string{"SWIPE1", "DOUBLESMASH"} {
			k := grp(fmt.Sprintf("Element%d", i), vT("Attack Name", n), vI("Base damage", m.atk*(i+1)), vI("Random damage", 10))
			k.Kids = append(k.Kids, vE("Attack Type ", "Melee")...)
			k.Kids = append(k.Kids, vE("Buildup Speed", "Medium")...)
			k.Kids = append(k.Kids, vE("Recovery Speed", "Medium")...)
			k.Kids = append(k.Kids, vF("Chance of causing critical hit", 5), vF("Critical hit damage multiplier", 2), vB("Uses Weapon Data", false))
			attacks.Kids = append(attacks.Kids, k)
		}
		loot := grp("Treasure Items", vI("Number of elements", 2))
		for i := 0; i < 2; i++ {
			loot.Kids = append(loot.Kids, grp(fmt.Sprintf("Element%d", i), vI("Item ID", demoItemID(6+i)), vI("Chance of being picked", 30-10*i), vI("Min Story Block", 0), vI("Max Story Block", 99)))
		}
		files = append(files, [2]any{m.f, buildTagged(demoEntity("Monster", m.f, grp("Group", demoStats("Demo foe", 0, m.lvl, m.hp, 0, m.xp, m.pow, 0),
			demoMind(m.lvl > 15),
			grp("CStatusEffectManager", grp("Status Effect Immunities", vB("poison", false), vB("slow", false), vB("freeze", m.lvl > 15))),
			grp("CCombat", grp("Treasure", grp("Treasure", loot))),
			grp("CCharacterWeapon", vI("Base Weapon Damage", m.wd), vI("Random Weapon Damage", m.wr)),
			grp("CEntityAttacks", attacks))))})
	}
	for _, p := range []struct {
		f      string
		hp, sp float64
	}{{"PC_TAL.sol", 1200, 100}, {"PC_AILISH.sol", 800, 180}, {"pc_Buki.sol", 1000, 120}, {"PC_ELCO.sol", 900, 150}} {
		xp := grp("Experience Table")
		for i := 0; i < 10; i++ {
			xp.Kids = append(xp.Kids, vF(fmt.Sprintf("XP[%d]", i), float64(100*i*i)), vF(fmt.Sprintf("AAP[%d]", i), 1))
		}
		files = append(files, [2]any{p.f, buildTagged(demoEntity("Tal", p.f, grp("Group", demoStats("none", 6100, 1, p.hp, p.sp, 0, 1, 1), grp("CCharacterExperience", xp))))})
	}
	ab := grp("Abilities")
	for i, n := range []string{"AbilityBonusHPTal", "AbilityBonusSPAilish", "AbilityBonusPowerBuki"} {
		bank.Groups[1].Items = append(bank.Groups[1].Items, strItem{uint16(6100 + i), []string{"Vigour", "Focus", "Strength"}[i]})
		ab.Kids = append(ab.Kids, grp(n, vS("Name", 6100+i), vI("Level Requirement", 1+3*i), vI("Base Cost", 1+i), vI("Max advances", 5), vI("Modifier 1", 500>>i)))
	}
	files = append(files, [2]any{"character.abilities", buildTagged([]*Node{ab})},
		[2]any{"CombatGlobals.dat", buildTagged([]*Node{vF("Skill targetting duration", 8), vF("SSP Monster Killed XP Percentage", 10), vF("Skill turn rate", 180)})},
		[2]any{"temple_of_mo.spawns", buildTagged([]*Node{grp("Zone spawns", vI("Solo spawn points", 1), grp("SoloSpawn", append(vR("Spawn file", "MON_GROTESQUE.SOL:25"), vF("Position X", 12.5), vF("Position Y", 0), vF("Position Z", -40.25))...))})},
		[2]any{"SFE_OPTION1.SQX", demoTexture(sqxPal, 128, 128, color.NRGBA{255, 214, 120, 255}, color.NRGBA{40, 30, 90, 255})},
		[2]any{"SFE_Background_Clouds1.sqx", demoTexture(sqxBGRA, 64, 64, color.NRGBA{230, 245, 250, 255}, color.NRGBA{30, 110, 140, 255})},
		[2]any{"GROTESQUE.sqx", demoTexture(sqxDXT1, 256, 256, color.NRGBA{170, 60, 60, 255}, color.NRGBA{30, 20, 30, 255})},
		[2]any{"SMAP_Void.xml", []byte(demoMap + "\x00\x00\x00\x00")},
		[2]any{"GROTESQUE.HOM", append([]byte("HOM\x05"), make([]byte, 300)...)})
	oldBank, _ := (&StringBank{Version: 3, Groups: []strGroup{{ID: 1, Items: []strItem{{1, "outdated copy"}}}}}).build()
	files = append(files, [2]any{"Strings.1.dat", oldBank}) // Fonts.baf holds the one in use
	nb, _ := bank.build()
	return bafBytes(0x69, files), bafBytes(0x69, [][2]any{{"Strings.1.dat", nb}, {"Credits.Lst", []byte("demo credits")}})
}

const demoMap = "<!-- the map of the Void -->\r\n<UI_MAP\r\n\tname='SMAP_Void'>\r\n" +
	"\t<SECTOR_MAP\r\n\t\tfilename='SMAP_Void_0001.tga'\r\n\t\tsector='1'\r\n\t\tx='-54.000000'\r\n\t\ty='-18.000000'\r\n\t\tscale='2.000000'\r\n\t\ttextureWidth='32' />\r\n" +
	"\t<SECTOR_MAP\r\n\t\tfilename='SMAP_Void_0002.tga'\r\n\t\tsector='2'\r\n\t\tx='10.000000'\r\n\t\ty='6.500000'\r\n\t\tscale='1.500000'\r\n\t\ttextureWidth='64' />\r\n" +
	"\t<NOTE>Fish &amp; chips</NOTE>\r\n\t<NOTE>Second</NOTE>\r\n</UI_MAP>\r\n"

func writeDemo(dir string) error {
	if isGameDir(dir) {
		return nil
	}
	for _, s := range []string{"LauncherData", "movies"} {
		if err := os.MkdirAll(filepath.Join(dir, s), 0o755); err != nil {
			return err
		}
	}
	sol, fonts := demoData()
	knownSums[fmt.Sprintf("%x", sha256.Sum256(sol))] = solName // the demo is its own original
	knownSums[fmt.Sprintf("%x", sha256.Sum256(fonts))] = fontsName
	opts := "<launcher_options>\n\t<setting id='Resolution'>\n\t\t<Variant id='Width' type='Integer' value='640' />\n\t\t<Variant id='Height' type='Integer' value='480' />\n\t</setting>\n</launcher_options>\n"
	for n, d := range map[string][]byte{"SOLData.baf": sol, "Fonts.baf": fonts, "LauncherData/DefaultOptions.xml": []byte(opts),
		"movies/Publisher.bik": make([]byte, 900), "movies/ClimaxLogo.bik": make([]byte, 900), "movies/TWIMTBP.bik": make([]byte, 900)} {
		if err := os.WriteFile(filepath.Join(dir, n), d, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// demoMind is a list of behaviours like those the monsters of the game have.
func demoMind(tough bool) *Node {
	g := grp("CAiUnit", vF("Threat", 0.5), grp("AI Attack Style", vF("Range", 6), vF("Counter chance", 0.2), vF("Repost chance", 0.1)))
	g.Kids = append(g.Kids, vE("AI state machine type", map[bool]string{true: "Weighted Max", false: "Weighted Random"}[tough])...)
	n := 0
	add := func(kind string, weight, timeout, cooldown float64, more ...*Node) {
		s := grp(fmt.Sprintf("[%d]", n))
		s.Kids = append(s.Kids, vE("State Name", kind)...)
		s.Kids = append(s.Kids, vT("Name", kind), vF("Weight", weight), vF("Fallthrough chance", 0), vF("Timeout", timeout), vF("Cooldown", cooldown))
		s.Kids = append(s.Kids, more...)
		g.Kids = append(g.Kids, s)
		n++
	}
	limit := 2
	if tough {
		limit = -1
	}
	add("IdleWait", 1, 0, 0, append(vE("Target mode", "Highest Threat"), vF("Attack range", 25), vI("Max attackers on target", limit), vI("Max ranged attackers on target", 1), vB("Ignore lead PC?", false))...)
	add("AwareCloseIn", 1.5, 3, 0, append([]*Node{vF("Offset", 2.5)}, vE("Evict mode", "Weakest")...)...)
	add("AwareWatchCombat", 1, 3, 2)
	add("CombatMeleeAttack", 1.2, 0, 1, vI("Attack combo", 0), vF("Min offset", 0), vF("Max offset", 2.5), vB("Fix facing", true))
	add("CombatMeleeAttack", 0.7, 0, 2, vI("Attack combo", 2), vF("Min offset", 0), vF("Max offset", 2.5), vB("Fix facing", true))
	add("CombatOnGuard", 0.5, 1, 0, vF("Guard offset", 2.6))
	add("CombatBackOff", 0.4, 1, 4, vF("Min offset", 2), vF("Max offset", 5))
	return g
}
