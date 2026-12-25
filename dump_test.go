package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Writes edited files for the check with the game's own reader.
func TestDumpEdited(t *testing.T) {
	out := os.Getenv("DUMP")
	if out == "" {
		t.Skip()
	}
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "x"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "1234.5"))
	must(t, a.setValue("MON_Grotesque.sol", "Group > CCharacterWeapon > Base Weapon Damage", "77"))
	must(t, a.setValue(itemsFile, "CItemManager > Item 000 > Weapon Properties > Damage Types > Firing Rate", "High"))
	must(t, a.setValue(itemsFile, "CItemManager > Item 000 > Item Common Data > Item Model", "A_MUCH_LONGER_MODEL_NAME.HOM:41"))
	must(t, a.setValue(itemsFile, "CItemManager > Item 000 > Item Common Data > Item Price", "4321"))
	for _, n := range []string{"MON_Grotesque.sol", itemsFile} {
		os.WriteFile(filepath.Join(out, n), a.over[nameHash(n)], 0o644)
	}
	do(t, a, "apply", req{})
	for _, n := range []string{"Fonts.baf", "SOLData.baf"} {
		b, _ := os.ReadFile(a.g.file(n))
		os.WriteFile(filepath.Join(out, n), b, 0o644)
	}
}
