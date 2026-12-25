package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// strangeApp is a demo game whose data this program does not know.
func strangeApp(t *testing.T) *App {
	a := demoApp(t)
	for _, n := range []string{solName, fontsName} {
		s, err := sumFile(a.g.file(n))
		must(t, err)
		name := knownSums[s]
		delete(knownSums, s)
		t.Cleanup(func() { knownSums[s] = name })
	}
	return a
}

// A game this program has never seen: its own data become the original.
func TestOtherEdition(t *testing.T) {
	a := strangeApp(t)
	if a.state()["edition"] != "" {
		t.Fatal(a.state()["edition"])
	}
	r := do(t, a, "baseline", req{}).(*baseReport)
	if r.State != "ok" || !r.Own || !a.g.other() || a.state()["base"] != "ok" {
		t.Fatalf("%+v", r)
	}
	must(t, a.open(a.g.Dir))
	if a.state()["base"] != "ok" || !a.g.other() {
		t.Fatal("forgotten")
	}
	// From Steam the same data can only be a changed copy.
	b := strangeApp(t)
	must(t, os.WriteFile(filepath.Join(b.g.Dir, "goggame-1.info"), []byte("{}"), 0o644))
	if r := do(t, b, "baseline", req{}).(*baseReport); r.State != "none" || b.state()["edition"] != "GOG" {
		t.Fatalf("%+v", r)
	}
	// Someone who was asked by an earlier version is not asked again.
	c := strangeApp(t)
	c.g.st.Base = Base{Stamp: c.g.stamp.String(), None: true}
	if c.g.baseState() != "" {
		t.Fatal("the old decision stays")
	}
}

func TestKnownLayout(t *testing.T) {
	mk := func(f func(i int, off uint32) uint32) *Baf {
		b := &Baf{}
		for i, l := range strings.Split(strings.TrimSpace(layoutText), "\n") {
			var o, h uint32
			fmt.Sscanf(l, "%x %x", &o, &h)
			b.Recs = append(b.Recs, bafRec{Off: f(i, o), Hash: h})
		}
		return b
	}
	if len(mk(func(i int, o uint32) uint32 { return o }).Recs) != 300 || !knownLayout(mk(func(i int, o uint32) uint32 { return o })) {
		t.Error("the known one is not recognised")
	}
	if !knownLayout(mk(func(i int, o uint32) uint32 { return o + uint32(i/20)*0x800 })) {
		t.Error("nor with files that grew")
	}
	if knownLayout(mk(func(i int, o uint32) uint32 { return uint32(300-i) * 0x9000 })) {
		t.Error("another one is taken for it")
	}
}

// A mod made for one edition finds its values in another.
func TestFindByComparing(t *testing.T) {
	a := strangeApp(t)
	do(t, a, "baseline", req{})
	bank, err := parseStrings(func() []byte { d, _ := a.g.entry(nameHash("Strings.1.dat")); return d }())
	must(t, err)
	var id, text string
	seen := map[string]int{}
	for _, g := range bank.Groups {
		for _, x := range g.Items {
			seen[x.Text]++
		}
	}
	for _, g := range bank.Groups {
		for _, x := range g.Items {
			if len(x.Text) > 6 && seen[x.Text] == 1 {
				id, text = fmt.Sprintf("%d/%d", g.ID, x.ID), x.Text
			}
		}
	}
	d, err := a.g.entry(nameHash(itemsFile))
	must(t, err)
	tr, _ := parseTagged(d)
	fs := fieldsOf(tr)
	val := func(p string) string { return match(fs, splitPath(p))[0].f.Value }
	const in = "CItemManager > Item 001 > Weapon Properties > Damage Types > "
	names := []string{"Base Damage", "Firing Rate"}
	src := "[mod]\nname = From elsewhere\n[text Strings.1.dat]\n9/9 = \"New\" # was " + quoteVal(text, true) + "\n9/8 = \"Gone\" # was \"Nowhere to be found\"\n[data items.items]\n"
	for _, n := range names {
		if len(match(fs, splitPath(in+n))) != 1 {
			t.Fatal(n)
		}
	}
	src += strings.Replace(in, "001", "777", 1) + "Base Damage = 91 # was " + quoteVal(val(in+"Base Damage"), false) + "\n"
	src += strings.Replace(in, "001", "777", 1) + "Firing Rate = High # was " + quoteVal(val(in+"Firing Rate"), false) + "\n"
	// one more value of the same item, so that it is no coincidence
	extra := ""
	var walk func(f []*Field, at []string)
	walk = func(f []*Field, at []string) {
		for _, x := range f {
			if x.Kind == "group" {
				walk(x.Kids, append(at[:len(at):len(at)], x.Name))
			} else if extra == "" && x.Kind != "text" && x.Name != "Base Damage" && x.Name != "Firing Rate" && !x.Locked {
				extra = joinPath(append(at[:len(at):len(at)], x.Name))
			}
		}
	}
	for _, x := range fs[0].Kids {
		if x.Name == "Item 001" {
			walk(x.Kids, nil)
		}
	}
	v := val("CItemManager > Item 001 > " + extra)
	src += "CItemManager > Item 777 > " + extra + " = " + quoteVal(v, false) + " # was " + quoteVal(v, false) + "\n[data NOT_HERE.sol]\nA > B = 1\n"
	m, err := parseMod(src)
	must(t, err)
	rep, out := compile(a.g, []*Mod{m})
	if len(rep.Errors) > 0 {
		t.Fatal(rep.Errors)
	}
	nb, err := parseStrings(out[nameHash("Strings.1.dat")])
	must(t, err)
	if nb.find(id).Text != "New" {
		t.Error("the text was not found")
	}
	nt, err := parseTagged(out[nameHash(itemsFile)])
	must(t, err)
	if got := match(fieldsOf(nt), splitPath(in+"Base Damage"))[0].f.Value; got != "91" {
		t.Error("the item was not found:", got, rep.Warnings)
	}
	all := fmt.Sprint(rep.Warnings)
	for _, w := range []string{"changed there", "Item 001", "no text with this number", "no such file"} {
		if !strings.Contains(all, w) {
			t.Error("nothing is said about", w, all)
		}
	}
	// With the known data nothing is guessed.
	a.g.st.Base.Unsure = false
	if rep, _ := compile(a.g, []*Mod{m}); len(rep.Errors) == 0 {
		t.Error("a wrong name went through")
	}
}

// A program without the known code, such as a protected one from a disc.
func TestOtherProgram(t *testing.T) {
	p := os.Getenv("SUDEKI_EXE")
	if p == "" {
		t.Skip("SUDEKI_EXE not set")
	}
	o, err := os.ReadFile(p)
	must(t, err)
	if c := cannot(o); len(c) != 0 {
		t.Fatal(c)
	}
	secs, _ := peSections(o)
	x := append([]byte{}, o...)
	for i := secs[".text"].raw; i < secs[".text"].raw+secs[".text"].rsize; i++ {
		x[i] ^= 0x5a
	}
	if c := cannot(x); len(c) != len(patches) {
		t.Fatal(c)
	}
	a := demoApp(t)
	must(t, os.WriteFile(filepath.Join(a.g.Dir, exeName), x, 0o755))
	must(t, os.MkdirAll(filepath.Join(a.g.Dir, "movies"), 0o755))
	for _, n := range logoMovies {
		must(t, os.WriteFile(filepath.Join(a.g.Dir, "movies", n), make([]byte, 100), 0o644))
	}
	e := do(t, a, "engine", req{}).(obj)
	if e["problem"] != "" || len(e["cannot"].(map[string]string)) != len(patches) {
		t.Fatal(e["problem"], e["cannot"])
	}
	do(t, a, "saveEngine", req{Values: map[string]string{"logos": "true"}})
	if e = do(t, a, "engine", req{}).(obj); e["logos"] != true || e["half"] != false {
		t.Fatal("the logos are not skipped", e["logos"], e["half"])
	}
	if b, _ := os.ReadFile(filepath.Join(a.g.Dir, exeName)); string(b) != string(x) {
		t.Fatal("the program was changed")
	}
	// No launcher settings: nothing is written, and the page still opens.
	os.RemoveAll(filepath.Join(a.g.Dir, "LauncherData"))
	os.Remove(optionsPath())
	if e = do(t, a, "engine", req{}).(obj); e["ownOptions"] != true {
		t.Fatal("ownOptions")
	}
	do(t, a, "saveEngine", req{Values: map[string]string{"Resolution/Width": "800", "logos": "false"}})
	if exists(optionsPath()) {
		t.Fatal("settings were invented")
	}
}
