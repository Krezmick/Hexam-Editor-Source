package main

import (
	"reflect"
	"testing"
)

func TestOtherModsAreMarked(t *testing.T) {
	a := demoApp(t)
	const dmg = "CItemManager > Item 001 > Weapon Properties > Damage Types > Base Damage"
	const rate = "CItemManager > Item 001 > Weapon Properties > Damage Types > Firing Rate"
	do(t, a, "newMod", req{Name: "First"})
	must(t, a.setValue(itemsFile, dmg, "44"))
	must(t, a.setValue("Strings.1.dat", "37/5856", "Sabre"))
	first := a.g.st.Editing
	do(t, a, "newMod", req{Name: "Second"})
	must(t, a.setValue(itemsFile, dmg, "60"))
	must(t, a.setValue(itemsFile, rate, "High"))
	do(t, a, "newMod", req{Name: "Mine"})
	must(t, a.setValue(itemsFile, rate, "Low"))

	row := func(name string) Row {
		x, err := a.table("items", "")
		must(t, err)
		for _, r := range x.Rows {
			if r.Sub == name {
				return r
			}
		}
		t.Fatal("no row " + name)
		return Row{}
	}
	r := row("Item 001")
	if m := r.Cells["dmg"].Mark; m == nil || m.Value != "60" || !reflect.DeepEqual(m.Mods, []string{"Second"}) {
		t.Fatalf("damage: %+v", m)
	}
	if r.Mine != 1 || r.Others != 2 || !reflect.DeepEqual(r.Mods, []string{"Second"}) {
		t.Fatalf("row: %+v", r)
	}
	if x := row("Item 000"); x.Mine != 0 || x.Others != 0 || x.Mods != nil {
		t.Fatalf("unchanged row: %+v", x)
	}
	if m := a.otherValues(nameHash("Strings.1.dat"))["37/5856"]; m == nil || m.Value != "Sabre" || m.Mods[0] != "First" {
		t.Fatalf("text: %+v", m)
	}
	v, err := a.view(itemsFile, "CItemManager > Item 001 > Weapon Properties > Damage Types")
	must(t, err)
	n := 0
	for _, x := range v {
		if x.Mark != nil {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("%d marks in the details", n)
	}
	// Switching the mod off shows what the other one does.
	a.g.st.Enabled["second"] = false
	if m := row("Item 001").Cells["dmg"].Mark; m == nil || m.Value != "44" || m.Mods[0] != "First" {
		t.Fatalf("after switching off: %+v", m)
	}
	// The mod being edited is never one of the others.
	must(t, a.startEdit(first))
	if m := row("Item 001").Cells["dmg"].Mark; m != nil {
		t.Fatalf("own change marked: %+v", m)
	}
	// A mod that replaces the whole file is marked value by value.
	_, out := compile(a.g, []*Mod{a.edit})
	whole := &Mod{Name: "Whole", Files: map[string][]byte{"files/items.items": out[nameHash(itemsFile)]}}
	whole.section("file", itemsFile, true).Ops = []*Op{{Path: "from", Op: "=", Val: "files/items.items"}}
	must(t, a.newMod(whole))
	a.g.st.Enabled["mine"] = false
	do(t, a, "newMod", req{Name: "Empty"})
	a.g.st.Enabled[first] = false
	r = row("Item 001")
	if m := r.Cells["dmg"].Mark; m == nil || m.Value != "44" || m.Mods[0] != "Whole" || r.Others != 1 {
		t.Fatalf("whole file: %+v %+v", m, r)
	}
}
