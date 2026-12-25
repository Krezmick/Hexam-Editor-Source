package main

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const model = "CItemManager > Item 001 > Item Common Data > Item Model"

// itemsWithModels is the demo's item file with model names like the game's.
func itemsWithModels(t *testing.T, a *App) []byte {
	d, err := a.g.entry(nameHash(itemsFile))
	must(t, err)
	tr, err := parseTagged(d)
	must(t, err)
	text := func(s string) []*Node {
		return []*Node{val("length", binary.LittleEndian.AppendUint32(nil, uint32(len(s)+1))), val("string", append([]byte(s), 0))}
	}
	var walk func([]*Node, string)
	walk = func(ns []*Node, in string) {
		for _, n := range ns {
			if strings.HasPrefix(n.Name, "Item 0") {
				in = n.Name[5:]
			}
			if n.Name == "Item Common Data" {
				s := "W" + in + "_RECRUITSWORD.HOM:41"
				n.Kids = append([]*Node{{Name: "Item Model", Kids: text(s)}, val("Item ModelResourceHash", binary.LittleEndian.AppendUint32(nil, refHash(s))), vI("After", 5)}, n.Kids...)
			}
			walk(n.Kids, in)
		}
	}
	walk(tr, "")
	return buildTagged(tr)
}

// hexEdits are the ways people change a name; the game accepts all of them.
func hexEdits(o []byte) map[string][2]string {
	old := "W001_RECRUITSWORD.HOM:41"
	at := bytes.Index(o, []byte(old+"\x00"))
	put := func(d string, i int, s string) string { return d[:i] + s + d[i+len(s):] }
	u := func(n int) string { return string(binary.LittleEndian.AppendUint32(nil, uint32(n))) }
	num := func(d string, i int) int { return int(binary.LittleEndian.Uint32([]byte(d[i : i+4]))) }
	d := string(o)
	length := at - 7 - 4 - 4
	str := at - 7 - 4
	short, long, huge := "W049_KAZEL.HOM", "W012_ULTIMATE_SWORD_TAL.HOM:41", "W012_ULTIMATE_SWORD_OF_TAL_THE_GREAT_AND_MORE_THAN_THAT.HOM:41"
	k := len(old) - len(short)
	return map[string][2]string{
		"same length":              {put(d, at, "W012_ULTIMATEBLAD.HOM:41"), "W012_ULTIMATEBLAD.HOM:41"},
		"shorter":                  {put(d, at, short+"\x00"), short},
		"shorter, filled":          {put(d, at, short+strings.Repeat("\x00", k)), short},
		"shorter, length set":      {put(put(d, at, short+"\x00"), length, u(len(short)+1)), short},
		"shorter, sizes set":       {put(put(put(d, at, short+"\x00"), length, u(len(short)+1)), str, u(num(d, str)-k)), short},
		"longer":                   {put(d, at, long+"\x00"), long},
		"longer, length set":       {put(put(d, at, long+"\x00"), length, u(len(long)+1)), long},
		"longer than what follows": {put(d, at, huge+"\x00"), huge},
	}
}

func TestHexEditedNames(t *testing.T) {
	a := demoApp(t)
	o := itemsWithModels(t, a)
	for name, e := range hexEdits(o) {
		m := &Mod{Files: map[string][]byte{}}
		if !diffAny(m, itemsFile, o, []byte(e[0])) {
			t.Errorf("%s: not understood", name)
			continue
		}
		if x := m.Sections[0].Ops; len(x) != 1 || x[0].Path != model || x[0].Val != e[1] {
			t.Errorf("%s:\n%s", name, m.text())
		}
	}
}

// From end to end: the archive of the mod, converting it, and the game's file.
func TestConvertHexEditedArchive(t *testing.T) {
	a := demoApp(t)
	dir, game := a.g.Dir, a.g.file(solName)
	o := itemsWithModels(t, a)
	h := nameHash(itemsFile)
	p := filepath.Join(t.TempDir(), "x.baf")
	f, err := os.Create(p)
	must(t, err)
	must(t, writeBaf(f, a.g.sol, map[uint32][]byte{h: o}, false))
	f.Close()
	a.g.close()
	must(t, os.Rename(p, game))
	must(t, a.open(dir))
	must(t, func() error { _, err := a.useOriginal("", true); return err }())
	raw, err := os.ReadFile(game)
	must(t, err)
	at := bytes.Index(raw, o)
	for name, e := range hexEdits(o) {
		x := append([]byte{}, raw...)
		copy(x[at:], e[0])
		p := filepath.Join(t.TempDir(), "SOLData.baf")
		must(t, os.WriteFile(p, x, 0o644))
		r, err := a.post("importBaf", &req{Path: p, Name: name})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if n, _ := r.(obj)["notes"].([]string); r.(obj)["changes"] != 1 || len(n) != 0 {
			t.Errorf("%s: %v", name, r)
		}
		for id := range a.g.st.Enabled {
			a.g.st.Enabled[id] = id == r.(obj)["id"]
		}
		do(t, a, "apply", req{})
		if v := valueInGame(t, a, itemsFile, model); v != e[1] {
			t.Errorf("%s: the game has %q", name, v)
		}
		if v := valueInGame(t, a, itemsFile, strings.Replace(model, "Item Model", "After", 1)); v != "5" {
			t.Errorf("%s: the value behind the name is %q", name, v)
		}
	}
	if _, err := a.post("importBaf", &req{Path: game, Name: "x"}); err == nil {
		t.Log("the installed file holds the last mod")
	}
	p = filepath.Join(t.TempDir(), "SOLData.baf")
	must(t, os.WriteFile(p, raw, 0o644))
	if _, err := a.post("importBaf", &req{Path: p, Name: "x"}); err == nil || !strings.Contains(err.Error(), "identical") || !strings.Contains(err.Error(), "another original") {
		t.Error(err)
	}
	// Packs from earlier versions, with the edited file as a whole.
	old := &Mod{Name: "Old pack", ID: "old-pack", Files: map[string][]byte{"files/items.items": []byte(hexEdits(o)["longer"][0])}}
	old.section("file", itemsFile, true).Ops = []*Op{{Path: "from", Op: "=", Val: "files/items.items"}}
	must(t, old.save(a.g.modDir()))
	// Before it is turned into values, it still works together with others.
	more := modOf(t, "More", "[data items.items]\n"+strings.Replace(model, "Item Model", "After", 1)+" = 9\n")
	if r, _ := compile(a.g, []*Mod{old, more}); len(r.Errors) > 0 {
		t.Errorf("%+v", r.Errors)
	}
	must(t, a.open(dir))
	m, err := a.g.loadMod("old-pack")
	must(t, err)
	if len(m.Files) != 0 || !strings.Contains(m.text(), "W012_ULTIMATE_SWORD_TAL.HOM:41") || !exists(a.g.forge("removed", "before-old-pack.sudekipack")) {
		t.Error(m.text())
	}
}

// Whatever the bytes are: either the change is understood completely, or it
// is not claimed to be.
func TestRepairNeverInvents(t *testing.T) {
	a := demoApp(t)
	o := itemsWithModels(t, a)
	rnd := rand.New(rand.NewSource(3))
	n := 0
	for i := 0; i < 3000; i++ {
		d := append([]byte{}, o...)
		for k := 0; k < 1+rnd.Intn(3); k++ {
			d[rnd.Intn(len(d))] = byte(rnd.Intn(256))
		}
		if bytes.Equal(o, d) {
			continue
		}
		m := &Mod{Files: map[string][]byte{}}
		if s := takeDiff(a.g, m, nameHash(itemsFile), o, d); len(m.Sections) == 0 && s == "" {
			t.Fatal("a change was lost without a word")
		}
		if len(m.Files) == 0 {
			n++
		}
	}
	t.Log(n, "of 3000 random changes became values")
}
