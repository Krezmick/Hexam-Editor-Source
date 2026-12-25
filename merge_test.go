package main

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func modOf(t *testing.T, name, body string) *Mod {
	t.Helper()
	m, err := parseMod("[mod]\nname = " + name + "\n" + body)
	must(t, err)
	return m
}

const lvl = "Group > CStats > Level > Number Value"

func TestOverlapKinds(t *testing.T) {
	a := demoApp(t)
	one := modOf(t, "One", "[data MON_Grotesque.sol]\n"+hp+" = 900\n"+lvl+" = 7\n[text Strings.1.dat]\n37/5856 = \"A\"\n")
	two := modOf(t, "Two", "[data MON_*.sol]\n** > CStats > HitPoints > Number Value *= 2\n[data MON_Grotesque.sol]\n"+lvl+" = 7\n[text Strings.1.dat]\n37/5856 = \"B\"\n")
	three := modOf(t, "Three", "[data MON_Grotesque.sol]\n"+hp+" += 10\n[text Strings.1.dat]\n37/5856 = \"C\"\n")
	r, _ := compile(a.g, []*Mod{one, two, three})
	if len(r.Conflicts) != 1 || len(r.Combined) != 1 || len(r.Agreed) != 1 {
		t.Fatalf("%d clash, %d combined, %d agreed", len(r.Conflicts), len(r.Combined), len(r.Agreed))
	}
	c := a.spotViews(r.Combined)[0]
	if c.Title != "Grotesque" || c.What != "CStats > HitPoints" || c.Was != "500" || c.Final != "1810" || c.Touches[1].Does != "times 2" || c.Touches[1].Value != "1800" || c.Touches[2].Does != "plus 10" {
		t.Errorf("%+v", c)
	}
	x := r.Conflicts[0]
	if len(x.Touches) != 3 || !x.Touches[0].Lost || !x.Touches[1].Lost || x.Touches[2].Lost || a.spotViews(r.Conflicts)[0].Final != "C" {
		t.Errorf("%+v", a.spotViews(r.Conflicts))
	}
	// A choice for one place, and one for all.
	for _, ch := range []map[string]string{{x.Key(): "one"}, {everyClash: "one"}, {x.Key(): "one", everyClash: "two"}} {
		r, out := compileWith(a.g, []*Mod{one, two, three}, ch)
		s, err := parseStrings(out[nameHash("Strings.1.dat")])
		must(t, err)
		if v := s.find("37/5856").Text; v != "A" || !r.Conflicts[0].chosen || r.Conflicts[0].Touches[0].Lost {
			t.Errorf("%v gives %s", ch, v)
		}
	}
	// A choice for a mod that is not there changes nothing.
	r, out := compileWith(a.g, []*Mod{one, three}, map[string]string{x.Key(): "two", everyClash: "gone"})
	s, _ := parseStrings(out[nameHash("Strings.1.dat")])
	if s.find("37/5856").Text != "C" || r.Conflicts[0].chosen {
		t.Error("an old choice was used")
	}
}

func TestChoiceKeepsOtherChanges(t *testing.T) {
	a := demoApp(t)
	one := modOf(t, "One", "[data MON_Grotesque.sol]\n"+hp+" = 900\n")
	two := modOf(t, "Two", "[data MON_Grotesque.sol]\n"+hp+" *= 3\n"+hp+" = 50\n"+hp+" += 1\n")
	three := modOf(t, "Three", "[data MON_Grotesque.sol]\n"+hp+" *= 2\n")
	for id, want := range map[string]string{"": "102", "one": "1800", "two": "102"} {
		_, out := compileWith(a.g, []*Mod{one, two, three}, map[string]string{everyClash: id})
		tr, err := parseTagged(out[nameHash("MON_Grotesque.sol")])
		must(t, err)
		if v := match(fieldsOf(tr), splitPath(hp))[0].f.Value; v != want {
			t.Errorf("%q wins: %s instead of %s", id, v, want)
		}
	}
}

func TestMerge(t *testing.T) {
	a := demoApp(t)
	putDemoSounds(t, a.g.Dir)
	a.g.banks = nil
	d := func(m *Mod) *Mod {
		b, _, err := m.encode()
		must(t, err)
		n, err := a.importMod(b)
		must(t, err)
		return n
	}
	one := modOf(t, "One", "author = Ann\n[data MON_Grotesque.sol]\n"+hp+" = 900  # was 500\n[sound kazel.xwb]\n1 = a.wav\n2 = a.wav\n")
	one.Files["a.wav"] = tone(1, 22050, 3000, 200).wav()
	two := modOf(t, "Two", "author = Bob\n[data MON_*.sol]\n** > CStats > HitPoints > Number Value *= 2\n[sound kazel.xwb]\n1 = a.wav\n")
	two.Files["a.wav"] = tone(1, 22050, 3000, 400).wav()
	d(one)
	d(two)
	d(modOf(t, "Later", "[data MON_Grotesque.sol]\n"+lvl+" = 3\n"))
	before, want := compile(a.g, []*Mod{one, two})
	v := do(t, a, "mergeCheck", req{Order: []string{"two", "one"}}).(obj)
	if c := v["counts"].(obj); c["conflicts"] != 1 || c["combined"] != 1 {
		t.Errorf("%v", c)
	}
	do(t, a, "merge", req{Order: []string{"one", "two"}, Name: "Both", On: true})
	m, err := a.g.loadMod("both")
	must(t, err)
	r, got := compile(a.g, []*Mod{m})
	if len(got) != len(want) || !sameSounds(r.sounds, before.sounds) {
		t.Error("the merged mod does something else")
	}
	for h := range want {
		if !bytes.Equal(got[h], want[h]) {
			t.Error("different: " + a.g.nameOf(h))
		}
	}
	if m.Author != "Ann, Bob" || len(m.Files) != 2 || !strings.Contains(m.text(), hp+" = 1800") || !strings.Contains(m.text(), "[data MON_*.sol]\n# From Two") {
		t.Error(m.text(), len(m.Files))
	}
	if o := strings.Join(a.g.st.Order, " "); o != "one two both later" || a.g.st.Enabled["one"] || a.g.st.Enabled["two"] || !a.g.st.Enabled["both"] {
		t.Error(o, a.g.st.Enabled)
	}
	for _, r := range []req{{Order: []string{"one"}, Name: "x"}, {Order: []string{"one", "two"}}, {Order: []string{"one", "nope"}, Name: "x"}} {
		if _, err := a.post("merge", &r); err == nil {
			t.Errorf("accepted %+v", r)
		}
	}
}

func TestWholeFileClash(t *testing.T) {
	a := demoApp(t)
	h := nameHash("MON_Grotesque.sol")
	tr, err := a.g.tree(h)
	must(t, err)
	must(t, match(fieldsOf(tr), splitPath(lvl))[0].f.set("=", "44"))
	vals := modOf(t, "Values", "[data MON_Grotesque.sol]\n"+hp+" = 900\n")
	file := modOf(t, "File", "[file MON_Grotesque.sol]\nfrom = x\n")
	file.Files["x"] = buildTagged(tr)
	top := modOf(t, "Top", "[data MON_Grotesque.sol]\n"+hp+" += 1\n")
	for id, want := range map[string][2]string{"": {"501", "44"}, "file": {"501", "44"}, "values": {"901", "1"}} {
		ch := map[string]string{everyClash: id}
		mods := []*Mod{vals, file, top}
		r, out := compileWith(a.g, mods, ch)
		if len(r.Conflicts) != 1 {
			t.Fatalf("%d clashes", len(r.Conflicts))
		}
		look := func(b []byte) [2]string {
			n, err := parseTagged(b)
			must(t, err)
			f := fieldsOf(n)
			return [2]string{match(f, splitPath(hp))[0].f.Value, match(f, splitPath(lvl))[0].f.Value}
		}
		got := look(out[h])
		if id == "values" {
			want[1] = got[1] // whatever the original level is
			if got[1] == "44" {
				t.Error("the file that lost was used")
			}
		}
		if got != want {
			t.Errorf("%q: %v instead of %v", id, got, want)
		}
		m, _, err := mergeMods(a.g, mods, ch, "M")
		must(t, err)
		if _, o := compileWith(a.g, []*Mod{m}, nil); !bytes.Equal(o[h], out[h]) {
			t.Errorf("%q: merging changed the result", id)
		}
	}
}

// Random mods: the merged mod must always do exactly what its parts do.
func TestMergeRandom(t *testing.T) {
	a := demoApp(t)
	rnd := rand.New(rand.NewSource(7))
	paths := []string{hp, lvl, "** > HitPoints > Number Value", "** > Number Value", "Group > CStats > * > Number Value", "** > Base Weapon Damage"}
	files := []string{"MON_Grotesque.sol", "MON_*.sol", "mon_grotesque.SOL", "MON_Aquaticlaw.sol", "*.sol"}
	ops := []string{"=", "=", "*=", "+=", "-="}
	fixed, clashes := 0, 0
	for n := 0; n < 150; n++ {
		var mods []*Mod
		for k := 0; k < 2+rnd.Intn(3); k++ {
			b := ""
			for s := 0; s < 1+rnd.Intn(3); s++ {
				if rnd.Intn(5) == 0 {
					b += fmt.Sprintf("[text Strings.1.dat]\n37/5856 = \"t%d\"\n", rnd.Intn(3))
					continue
				}
				b += "[data " + files[rnd.Intn(len(files))] + "]\n"
				for l := 0; l < 1+rnd.Intn(3); l++ {
					b += fmt.Sprintf("%s %s %d\n", paths[rnd.Intn(len(paths))], ops[rnd.Intn(len(ops))], 1+rnd.Intn(4))
				}
			}
			mods = append(mods, modOf(t, fmt.Sprintf("m%d", k), b))
		}
		ch := map[string]string{}
		if rnd.Intn(2) == 0 {
			ch[everyClash] = fmt.Sprintf("m%d", rnd.Intn(4))
		}
		r, want := compileWith(a.g, mods, ch)
		clashes += len(r.Conflicts)
		if len(r.Errors) > 0 {
			continue // a pattern-free path that this file does not have
		}
		m, _, err := mergeMods(a.g, mods, ch, "M")
		if err != nil {
			t.Fatalf("%v\n%s", err, mods[0].text())
		}
		again, err := parseMod(m.text())
		must(t, err)
		again.Files = m.Files
		_, got := compileWith(a.g, []*Mod{again}, nil)
		if len(got) != len(want) {
			t.Fatalf("%d files instead of %d", len(got), len(want))
		}
		for h := range want {
			if !bytes.Equal(got[h], want[h]) {
				t.Fatalf("different: %s\n%s", a.g.nameOf(h), m.text())
			}
		}
		for _, s := range m.Sections {
			if s.Kind == "file" {
				fixed++
			}
		}
		// Later edits sort the sections; that must not change anything.
		again.sortSections()
		if _, o := compileWith(a.g, []*Mod{again}, nil); len(o) != len(want) {
			t.Fatal("sorting changed the result")
		}
	}
	t.Log(clashes, "clashes in all,", fixed, "whole files needed")
}

// One click decides what is open, by the rules in quickfix.go, and can be undone.
func TestQuickFix(t *testing.T) {
	a := demoApp(t)
	add := func(name, body string) {
		_, err := a.importMod([]byte("[mod]\nname = " + name + "\n[data MON_Grotesque.sol]\n" + body))
		must(t, err)
	}
	const other = "Group > CCombat > Treasure > Treasure > Treasure Items > Element0 > Item ID"
	was, _, err := a.effective("MON_Grotesque.sol", hp)
	must(t, err)
	add("small", hp+" = 5\n")
	add("big", hp+" = 6\n"+other+" = 1\n")
	r := do(t, a, "check", req{}).(obj)
	if r["counts"].(obj)["open"] != 1 || r["mods"].([]modView)[0].Open != 1 || r["mods"].([]modView)[0].With[0] != "big" {
		t.Fatalf("%+v", r["mods"])
	}
	f := do(t, a, "quickFix", req{}).(obj)
	if c := f["conflicts"].([]spotView)[0]; c.Final != "5" || !c.Settled || f["counts"].(obj)["open"] != 0 || f["fixed"].([]fixed)[0] != (fixed{"small", "it is the smaller mod", 1}) {
		t.Fatalf("%+v", f)
	}
	if n := len(do(t, a, "quickFix", req{}).(obj)["fixed"].([]fixed)); n != 0 {
		t.Error("fixed twice")
	}
	r = do(t, a, "choices", req{Values: f["before"].(map[string]string)}).(obj)
	if r["conflicts"].([]spotView)[0].Final != "6" || r["counts"].(obj)["open"] != 1 {
		t.Error("not undone")
	}
	do(t, a, "deleteMod", req{ID: "small"})
	add("plain", hp+" = "+was.Value+"\n") // small, but it only repeats the original
	f = do(t, a, "quickFix", req{}).(obj)
	if c := f["conflicts"].([]spotView)[0]; c.Final != "6" {
		t.Errorf("%+v %+v", c, f["fixed"])
	}
	// for a merge nothing is saved
	n := len(a.g.st.Choices)
	x := do(t, a, "quickFix", req{Order: []string{"big", "plain"}, Values: map[string]string{}}).(obj)
	if len(x["choices"].(map[string]string)) != 1 || len(a.g.st.Choices) != n {
		t.Error("merge", x["choices"])
	}
}

func TestChoicesAreKept(t *testing.T) {
	a := demoApp(t)
	for _, v := range []string{"5", "6"} {
		_, err := a.importMod([]byte("[mod]\nname = v" + v + "\n[data MON_Grotesque.sol]\n" + hp + " = " + v + "\n"))
		must(t, err)
	}
	c := do(t, a, "check", req{}).(obj)["conflicts"].([]spotView)
	if len(c) != 1 || c[0].Final != "6" {
		t.Fatalf("%+v", c)
	}
	do(t, a, "apply", req{})
	c = do(t, a, "choose", req{Path: c[0].Key, ID: "v5"}).(obj)["conflicts"].([]spotView)
	if c[0].Final != "5" || !c[0].Chosen || a.state()["pending"] != true {
		t.Errorf("%+v", c)
	}
	do(t, a, "apply", req{})
	b, err := openBaf(a.g.file(solName))
	must(t, err)
	d, _ := b.Get(nameHash("MON_Grotesque.sol"))
	b.Close()
	n, _ := parseTagged(d)
	if v := match(fieldsOf(n), splitPath(hp))[0].f.Value; v != "5" {
		t.Errorf("the game has %s", v)
	}
	must(t, a.open(a.g.Dir))
	if len(a.g.st.Choices) != 1 {
		t.Error("the choice was not saved")
	}
	do(t, a, "deleteMod", req{ID: "v5"})
	if len(a.g.st.Choices) != 0 {
		t.Error("a choice for a removed mod stays")
	}
}
