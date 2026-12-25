package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

// demoSave builds a small save in the game's layout.
func demoSave() (fish, bunny []byte) {
	le := binary.LittleEndian
	b := make([]byte, saveHead+saveData)
	le.PutUint32(b, saveData)
	d := b[saveHead:]
	le.PutUint32(d, 15)
	s := &SaveGame{raw: b, d: d}
	le.PutUint32(d[saveMoney:], 1005)
	s.putBag([]bagItem{{demoItemID(6), 5, 0}, {demoItemID(0), 1, 0}, {demoItemID(1), 1, 1}, {demoItemID(2), 1, 0}})
	book := buildTagged([]*Node{grp("CMonsterCompendium", vI("Number of elements", 0))})
	le.PutUint32(d[saveBookLen:], uint32(len(book)))
	copy(d[saveBook:], book)
	o := saveBook + len(book)
	put := func(name string, c []byte) {
		d[o] = byte(len(name) + 1)
		copy(d[o+1:], name)
		o += len(name) + 2
		le.PutUint32(d[o:], uint32(len(c)))
		copy(d[o+4:], c)
		o += 4 + len(c)
	}
	i16 := func(n string, v int) *Node { return val(n, le.AppendUint16(nil, uint16(v))) }
	put("Demo_Town.purse", bytes.Repeat([]byte{0, 7}, 400))
	put("PC_TAL.SOL", buildTagged([]*Node{grp("Group",
		grp("CStats", st("Power", 30), st("Essence", 5), st("HitPoints", 680), st("Maximum HitPoints", 1100), st("SkillPoints", 20), st("Maximum SkillPoints", 40), st("Level", 5), st("ExperiencePointValue", 558), st("AdvancementPoints", 0)),
		grp("CCharacterWeapon", vI("Current Item ID", demoItemID(0))),
		grp("CCharacterExperience", grp("Current Skill Levels", i16("AbilityNone", 0), i16("AbilityBonusHPTal", 1), i16("AbilityBonusHPAlice", 0))))}))
	d[o] = 0
	le.PutUint32(d[o+1:], 1)
	bunny = make([]byte, 0x600)
	for i, c := range utf16.Encode([]rune("The Countryside\n00:52:21")) {
		le.PutUint16(bunny[saveHead+0x1b8+2*i:], c)
	}
	return b, bunny
}

func putDemoSave(t *testing.T) string {
	t.Helper()
	p := filepath.Join(savesDir(), "SAVESLOT0000", saveName)
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	f, l := demoSave()
	must(t, os.WriteFile(p, f, 0o644))
	must(t, os.WriteFile(filepath.Join(filepath.Dir(p), labelName), l, 0o644))
	return p
}

func sumOf(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	must(t, err)
	return saveSum(b)
}

func TestSaveEdit(t *testing.T) {
	a := demoApp(t)
	p := putDemoSave(t)
	orig, _ := os.ReadFile(p)
	do(t, a, "openSave", req{Path: p})
	must(t, a.writeSave(p, sumOf(t, p), &saveEdit{Money: "1005"}))
	if len(a.saveBackups(p)) != 0 || sumOf(t, p) != saveSum(orig) {
		t.Error("a save without changes was written")
	}
	pot, blade, sabre, claws := strconv.Itoa(demoItemID(6)), strconv.Itoa(demoItemID(0)), strconv.Itoa(demoItemID(1)), strconv.Itoa(demoItemID(4))
	do(t, a, "writeSave", req{Path: p, Sum: sumOf(t, p), Save: &saveEdit{Money: "99999", Bag: map[string]int{claws: 1, blade: 0},
		Heroes: map[string]map[string]string{"PC_TAL.SOL": {"HitPoints": "1500", "Maximum HitPoints": "2000", "Weapon": sabre, "AbilityBonusHPTal": "4"}}}})
	s, err := readSave(p)
	must(t, err)
	_, _, fs, err := s.hero("PC_TAL.SOL")
	must(t, err)
	get := func(path string) string { return match(fs, splitPath(path))[0].f.Value }
	if s.money() != 99999 || get("** > HitPoints > Number Value") != "1500" || get("** > Current Item ID") != sabre || get("** > AbilityBonusHPTal") != "4" {
		t.Error("the values are not in the save")
	}
	bag := s.bag()
	if len(bag) != 4 || bag[0].id != demoItemID(6) || bag[1] != (bagItem{demoItemID(1), 1, 1}) {
		t.Errorf("bag: %v", bag)
	}
	// Only the money, the bag and the hero may differ.
	hero := s.blobs[1]
	for i := range orig {
		if o := i - saveHead; orig[i] != s.raw[i] && !(o >= saveMoney && o < saveBag+4*saveBagMax || o >= hero.at && o < hero.at+hero.size) {
			t.Fatalf("byte %x changed", i)
		}
	}
	bk := a.saveBackups(p)
	if len(bk) != 1 || bk[0].Place != "The Countryside" || bk[0].Time != "00:52:21" {
		t.Fatalf("backups: %v", bk)
	}
	do(t, a, "restoreSave", req{Path: p, Sum: sumOf(t, p), ID: bk[0].ID})
	if b, _ := os.ReadFile(p); !bytes.Equal(b, orig) {
		t.Error("the backup did not bring the save back")
	}
	if len(a.saveBackups(p)) != 2 {
		t.Error("restoring must keep the save it replaces")
	}
	_ = pot
}

func TestSaveRefusals(t *testing.T) {
	a := demoApp(t)
	p := putDemoSave(t)
	was := sumOf(t, p)
	tal := func(k, v string) *saveEdit {
		return &saveEdit{Heroes: map[string]map[string]string{"PC_TAL.SOL": {k: v}}}
	}
	id := func(i int) string { return strconv.Itoa(demoItemID(i)) }
	for name, e := range map[string]*saveEdit{
		"too much money": {Money: "100000"}, "money text": {Money: "lots"}, "negative count": {Bag: map[string]int{id(6): -1}}, "huge count": {Bag: map[string]int{id(6): 5000}},
		"unknown item": {Bag: map[string]int{"997": 1}}, "weapon in use": {Bag: map[string]int{id(0): 0}}, "weapon not carried": tal("Weapon", id(4)),
		"weapon of another hero": tal("Weapon", id(2)), "health over the most": tal("HitPoints", "5000"), "level": tal("Level", "400"), "text": tal("Power", "x"), "fraction": tal("Power", "1.5"),
		"NaN": tal("Power", "NaN"), "other hero's skill": tal("AbilityBonusHPAlice", "1"), "skill too high": tal("AbilityBonusHPTal", "9"), "no such value": tal("Nope", "1"),
		"no such hero": {Heroes: map[string]map[string]string{"PC_ELCO.SOL": {"Power": "1"}}},
	} {
		if err := a.writeSave(p, was, e); err == nil {
			t.Errorf("%s was accepted", name)
		} else if sumOf(t, p) != was {
			t.Fatalf("%s was refused but the file changed", name)
		}
	}
	if err := a.writeSave(p, "old", &saveEdit{Money: "1"}); err == nil {
		t.Error("a save the game has written meanwhile was overwritten")
	}
	if _, err := a.post("openSave", &req{Path: filepath.Join(a.g.Dir, "Sudeki.exe")}); err == nil {
		t.Error("only saves may be opened")
	}
	for _, i := range []string{"../../x", "", "20200101-000000"} {
		if a.restoreSave(p, was, i) == nil {
			t.Errorf("backup %q was accepted", i)
		}
	}
}

func TestSavePlaces(t *testing.T) {
	info := map[int]itemInfo{}
	for i := 0; i < 20; i++ {
		info[i] = itemInfo{"Sword " + strconv.Itoa(i), "WeaponTal", 4, 1}
	}
	info[50] = itemInfo{"Potion", "Stat", 2, 10}
	b, err := changeBag([]bagItem{{0, 1, 0}, {1, 1, 2}}, map[int]int{2: 1, 50: 10, 3: 1}, info)
	must(t, err)
	if b[0] != (bagItem{50, 10, 0}) || b[2] != (bagItem{2, 1, 1}) || b[4] != (bagItem{3, 1, 3}) && b[3] != (bagItem{1, 1, 2}) {
		t.Error(b)
	}
	all := map[int]int{}
	for i := 0; i < 13; i++ {
		all[i] = 1
	}
	if _, err := changeBag(nil, all, info); err == nil {
		t.Error("the thirteenth sword would be written outside the game's list")
	}
}

func FuzzSave(f *testing.F) {
	b, _ := demoSave()
	f.Add([]byte{1, 2, 3}, uint32(saveBookLen))
	f.Add(b[saveHead+saveBook:saveHead+saveBook+2000], uint32(saveBook))
	f.Fuzz(func(t *testing.T, d []byte, at uint32) {
		c := append([]byte{}, b...)
		copy(c[saveHead+int(at%saveData):], d)
		if s, err := parseSave(c); err == nil {
			for _, x := range s.blobs {
				s.hero(x.name)
			}
			s.bag()
		}
	})
}

// Runs against a real save when SUDEKI_SAVE points to it.
func TestRealSave(t *testing.T) {
	p := os.Getenv("SUDEKI_SAVE")
	if p == "" {
		t.Skip("SUDEKI_SAVE not set")
	}
	b, err := os.ReadFile(p)
	must(t, err)
	s, err := parseSave(append([]byte{}, b...))
	must(t, err)
	a := demoApp(t)
	t.Log("money", s.money(), "bag", s.bag())
	for _, x := range s.blobs {
		if !strings.HasSuffix(strings.ToUpper(x.name), ".SOL") {
			t.Log(x.name, x.size)
			continue
		}
		_, tree, fs, err := s.hero(x.name)
		must(t, err)
		if !bytes.Equal(buildTagged(tree), s.d[x.at:x.at+x.size]) {
			t.Error("not rebuilt byte for byte: " + x.name)
		}
		h := a.heroView(x.name, fs, s.bag(), nil)
		if len(h.Stats) != 9 || len(h.Gear) != 2 || len(h.Skills) != 10 {
			t.Errorf("%s: %d stats, %d gear, %d skills", x.name, len(h.Stats), len(h.Gear), len(h.Skills))
		}
		for _, v := range append(append(h.Stats, h.Gear...), h.Skills...) {
			t.Log(h.Name, v.Name, v.Value)
		}
	}
	old := s.bag()
	s.putBag(old)
	if !bytes.Equal(s.raw, b) {
		t.Error("putting the same bag back changes the save")
	}
	must(t, a.editSave(s, &saveEdit{Money: "4242", Heroes: map[string]map[string]string{"PC_TAL.SOL": {"Power": "31", "HitPoints": "1100"}}}))
	n := 0
	for i := range b {
		if b[i] != s.raw[i] {
			n++
		}
	}
	t.Log("bytes changed", n)
}

// Writes an edited copy of a real save, for the check with the game's own code.
func TestDumpSave(t *testing.T) {
	src, types, out := os.Getenv("SUDEKI_SAVE"), os.Getenv("ITEM_TYPES"), os.Getenv("DUMP")
	if src == "" || types == "" || out == "" {
		t.Skip()
	}
	b, err := os.ReadFile(types)
	must(t, err)
	names := map[string]string{}
	must(t, json.Unmarshal(b, &names))
	info := map[int]itemInfo{}
	for k, v := range names {
		n, _ := strconv.Atoi(k)
		i := itemInfo{name: k, typ: v, limit: 99}
		for x, e := range schema["Item Type"][0].Enum {
			if e == v {
				i.kind = x
			}
		}
		info[n] = i
	}
	raw, err := os.ReadFile(src)
	must(t, err)
	s, err := parseSave(raw)
	must(t, err)
	want := map[int]int{205: 0, 204: 99}
	for n, i := range info {
		if slotsOf(i.kind) > 1 && n != 205 {
			want[n] = 3
		}
	}
	bag, err := changeBag(s.bag(), want, info)
	must(t, err)
	s.putBag(bag)
	t.Log(len(bag), "items")
	must(t, os.WriteFile(filepath.Join(out, "edited.fish"), s.raw, 0o644))
}
