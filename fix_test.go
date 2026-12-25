package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hexEdit shortens a text the way people do in a hex editor: the length and
// the number beside it stay, and zeros fill the gap.
func hexEdit(b []byte, old, now string) []byte {
	return bytes.Replace(b, append([]byte(old), 0), append([]byte(now), make([]byte, len(old)-len(now)+1)...), 1)
}

func TestHandMadeTextChange(t *testing.T) {
	name := func(s string) *Node {
		n := grp("Item Model", val("length", binary.LittleEndian.AppendUint32(nil, uint32(len(s)+1))), val("string", append([]byte(s), 0)))
		return n
	}
	o := buildTagged([]*Node{grp("CItemManager", name("W000_RECRUITSWORD.HOM:41"), val("Item ModelResourceHash", binary.LittleEndian.AppendUint32(nil, refHash("W000_RECRUITSWORD.HOM:41"))), vI("Price", 5))})
	d := hexEdit(o, "W000_RECRUITSWORD.HOM:41", "W049_KAZELSWORD.HOM")
	if len(o) != len(d) || bytes.Equal(o, d) {
		t.Fatal("bad test data")
	}
	m := &Mod{Files: map[string][]byte{}}
	if !diffData(m, "items.items", o, d) {
		t.Fatal("kept as a whole file")
	}
	if s := m.text(); !strings.Contains(s, "CItemManager > Item Model = W049_KAZELSWORD.HOM ") {
		t.Error(s)
	}
	// A number that belongs to neither name cannot be written as a value.
	bad := append([]byte{}, d...)
	i := bytes.Index(bad, []byte("Item ModelResourceHash\x00")) + 23
	bad[i]++
	if diffData(&Mod{Files: map[string][]byte{}}, "items.items", o, bad) {
		t.Error("a changed number was lost")
	}
}

func TestLeftOverBytes(t *testing.T) {
	a := buildTagged([]*Node{grp("G", vI("A", 1), vI("B", 2))})
	for _, x := range [][]byte{append(append([]byte{}, a...), 0, 0, 0), append(append([]byte{}, a...), make([]byte, 40)...), append(append([]byte{}, a...), 7, 7)} {
		n, err := parseTagged(x)
		must(t, err)
		if f := fieldsOf(n); len(f) != 1 || len(f[0].Kids) != 2 {
			t.Error("the values are not all there")
		}
		if !bytes.Equal(buildTagged(n), x) {
			t.Error("not rebuilt byte for byte")
		}
	}
	if _, err := parseTagged([]byte{1, 2, 3}); err == nil {
		t.Error("nonsense was accepted")
	}
}

func TestNoDuplicates(t *testing.T) {
	a := demoApp(t)
	src := []byte("[mod]\nname = Tal Merged\n[data MON_Grotesque.sol]\n" + hp + " = 7\n")
	m, err := a.importMod(src)
	must(t, err)
	n, err := a.importMod(src)
	must(t, err)
	if !n.already || n.ID != m.ID || len(a.g.mods()) != 1 {
		t.Error("the same mod was added twice")
	}
	o, err := a.importMod(bytes.Replace(src, []byte("= 7"), []byte("= 8"), 1))
	must(t, err)
	if o.already || o.Name != "Tal Merged 2" {
		t.Errorf("another mod of that name: %q", o.Name)
	}
	// Copies made by hand or by earlier versions are pointed out.
	b, _ := os.ReadFile(a.g.modPath(m.ID))
	must(t, os.WriteFile(filepath.Join(a.g.modDir(), "copy.sudekimod"), b, 0o644))
	same := 0
	for _, x := range a.g.mods() {
		if x.Same != "" {
			same++
		}
	}
	if same != 1 {
		t.Errorf("%d copies pointed out", same)
	}
}

func TestSlimPack(t *testing.T) {
	a := demoApp(t)
	h := nameHash("MON_Grotesque.sol")
	tr, err := a.g.tree(h)
	must(t, err)
	must(t, match(fieldsOf(tr), splitPath(hp))[0].f.set("=", "77"))
	p := &Mod{Name: "Whole", Files: map[string][]byte{"files/x": buildTagged(tr)}}
	p.section("file", "MON_Grotesque.sol", true).Ops = []*Op{{Path: "from", Op: "=", Val: "files/x"}}
	d, _, err := p.encode()
	must(t, err)
	m, err := a.importMod(d)
	must(t, err)
	if len(m.Files) != 0 || !strings.Contains(m.text(), hp+" = 77") {
		t.Error(m.text())
	}
}

func TestArchiveReplacedWhileOpen(t *testing.T) {
	a := demoApp(t)
	// Another tool writes an archive in which the files lie elsewhere.
	big := nameHash("MON_Grotesque.sol")
	d, err := a.g.entry(big)
	must(t, err)
	tr, _ := parseTagged(d)
	tr[0].Kids = append([]*Node{val("Filler", make([]byte, 9000))}, tr[0].Kids...)
	p := filepath.Join(t.TempDir(), "new.baf")
	f, err := os.Create(p)
	must(t, err)
	must(t, writeBaf(f, a.g.sol, map[uint32][]byte{big: buildTagged(tr)}, false))
	must(t, f.Close())
	b, _ := os.ReadFile(p)
	a.g.sol.Close()
	must(t, os.WriteFile(a.g.file(solName), b, 0o644))
	changed, err := a.g.follow()
	must(t, err)
	if !changed {
		t.Fatal("not noticed")
	}
	_, err = a.table("items", "")
	must(t, err)
	if d, _ := a.g.entry(big); !bytes.Contains(d, []byte("Filler")) {
		t.Error("the old index is still in use")
	}
	if again, _ := a.g.follow(); again {
		t.Error("opened again without need")
	}
}

func TestOldFolderIsRenamed(t *testing.T) {
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Mine"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "7"))
	must(t, a.setValue("Strings.1.dat", "37/5856", "x"))
	do(t, a, "apply", req{})
	dir := a.g.Dir
	now, old := filepath.Join(dir, homeDir), filepath.Join(dir, oldHomeDir)
	for _, prepare := range []func(){func() {}, func() {
		must(t, os.MkdirAll(now, 0o755))
		must(t, os.WriteFile(filepath.Join(now, "HexamEditor.exe"), nil, 0o644))
	}} {
		a.g.close()
		must(t, os.Rename(now, old))
		prepare()
		must(t, a.open(dir))
		if exists(old) || !exists(a.g.modPath("mine")) || a.state()["pending"] == true {
			t.Fatal("the mods or their state were lost")
		}
		if d, err := a.g.entry(nameHash("MON_Grotesque.sol")); err != nil || !looksTagged(d) {
			t.Error("the originals cannot be read")
		}
		os.Remove(filepath.Join(now, "HexamEditor.exe"))
	}
	do(t, a, "restore", req{})
	if a.g.solChanged() {
		t.Error("undoing does not work after the move")
	}
}

func TestTree(t *testing.T) {
	types := map[string][]string{}
	for _, l := range knownNames {
		types[strings.ToLower(filepath.Ext(l))] = append(types[strings.ToLower(filepath.Ext(l))], l)
	}
	for ext, names := range types {
		in := make([]int, len(names))
		for i := range in {
			in[i] = i
		}
		d := groupNames(names, in, nameLabels)
		seen := map[int]bool{}
		for _, i := range d.all() {
			if seen[i] {
				t.Fatal("a file is in two folders")
			}
			seen[i] = true
		}
		if len(seen) != len(names) || d.Count != len(names) {
			t.Errorf("%s: %d of %d files are in the folders", ext, len(seen), len(names))
		}
		most, wide, deep := 0, 0, 0
		var walk func(*dir, string, int)
		walk = func(x *dir, at string, depth int) {
			most, wide, deep = max(most, len(x.Items)), max(wide, len(x.Dirs)), max(deep, depth)
			used := map[string]bool{}
			n := len(x.Items)
			for _, s := range x.Dirs {
				if used[s.Name] || s.Name == "" || strings.Contains(s.Name, "/") {
					t.Errorf("folder name %q in %q", s.Name, at)
				}
				used[s.Name] = true
				n += s.Count
				if o, _ := d.open(strings.TrimPrefix(at+"/"+s.Name, "/")); o != s {
					t.Errorf("%s/%s does not open", at, s.Name)
				}
				walk(s, at+"/"+s.Name, depth+1)
			}
			if n != x.Count {
				t.Errorf("%s: count %d, found %d", at, x.Count, n)
			}
		}
		walk(d, "", 0)
		if most > 300 || wide > 80 {
			t.Errorf("%s is crowded: %d files or %d folders side by side", ext, most, wide)
		}
		if len(names) > 300 {
			var top []string
			for _, s := range d.Dirs {
				top = append(top, s.Label)
			}
			t.Logf("%s: %d files, most %d files and %d folders side by side, %d deep: %s", ext, len(names), most, wide, deep, strings.Join(top, ", "))
		}
	}
}
