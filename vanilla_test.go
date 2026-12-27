package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// moddedCopy writes an archive with some files changed, as other tools do.
func moddedCopy(t *testing.T, base *Baf, to string, change map[string]map[string]string, whole map[string][]byte) {
	t.Helper()
	repl := map[uint32][]byte{}
	for n, vals := range change {
		d, err := base.Get(nameHash(n))
		must(t, err)
		tr, err := parseTagged(d)
		must(t, err)
		for p, v := range vals {
			must(t, match(fieldsOf(tr), splitPath(p))[0].f.set("=", v))
		}
		repl[nameHash(n)] = buildTagged(tr)
	}
	for n, d := range whole {
		repl[nameHash(n)] = d
	}
	f, err := os.Create(to)
	must(t, err)
	must(t, writeBaf(f, base, repl, false))
	must(t, f.Close())
}

func valueInGame(t *testing.T, a *App, file, path string) string {
	t.Helper()
	b, err := openBaf(a.g.file(solName))
	must(t, err)
	defer b.Close()
	d, err := b.Get(nameHash(file))
	must(t, err)
	tr, err := parseTagged(d)
	must(t, err)
	return match(fieldsOf(tr), splitPath(path))[0].f.Value
}

const aqua = "MON_Aquaticlaw.sol"

// The game's archive is modified from the start. With an original from
// elsewhere, mods are compared with that, as the merger tool does.
func TestModdedGame(t *testing.T) {
	a := demoApp(t)
	dir, away := a.g.Dir, t.TempDir()
	game := a.g.file(solName)
	orig, err := os.ReadFile(game)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(away, solName), orig, 0o644))
	van, err := openBaf(filepath.Join(away, solName))
	must(t, err)
	defer van.Close()
	moddedCopy(t, van, filepath.Join(away, "A.baf"), map[string]map[string]string{"MON_Grotesque.sol": {hp: "900"}}, nil)
	moddedCopy(t, van, filepath.Join(away, "B.baf"), map[string]map[string]string{"MON_Grotesque.sol": {lvl: "9"}, aqua: {hp: "77"}}, nil)
	a.g.close()
	moddedCopy(t, van, game, map[string]map[string]string{"MON_Grotesque.sol": {hp: "123"}, aqua: {lvl: "5"}}, map[string][]byte{itemsFile: []byte("broken")})
	must(t, a.open(dir))
	if s := a.state()["base"]; s != "" {
		t.Fatalf("base %q", s)
	}
	if r := do(t, a, "baseline", req{}).(*baseReport); r.State != "none" || a.state()["base"] != "none" {
		t.Fatal("a modified game counts as original")
	}
	must(t, a.open(dir))
	if a.state()["base"] != "none" {
		t.Error("checked again without need")
	}
	if _, err := a.table("items", ""); err == nil {
		t.Error("the test data are not broken")
	}
	// Refused: a modified file, unless the person is sure.
	if _, err := a.post("original", &req{Path: filepath.Join(away, "A.baf")}); err == nil || exists(a.g.vanillaPath()) {
		t.Error("a modified file was taken as the original")
	}
	r := do(t, a, "original", req{Path: away}).(*baseReport)
	if r.State != "ok" || r.Changes != 2 || len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "destroyed") {
		t.Fatalf("%+v", r)
	}
	if _, err := a.table("items", ""); err != nil {
		t.Error("the damaged file is still used: ", err)
	}
	found := a.g.mods()[0]
	if !found.Enabled || found.Changes != 2 {
		t.Errorf("%+v", found)
	}
	// The two mods of the merger tool, each compared with the original.
	for _, n := range []string{"A", "B"} {
		do(t, a, "importBaf", req{Path: filepath.Join(away, n+".baf"), Name: n})
	}
	b, err := a.g.loadMod("b")
	must(t, err)
	if x := b.text(); b.changes() != 2 || !strings.Contains(x, lvl+" = 9") || strings.Contains(x, "[data MON_Grotesque.sol]\n"+hp) {
		t.Errorf("B has more than its own changes:\n%s", x)
	}
	do(t, a, "merge", req{Order: []string{"a", "b"}, Name: "AB", On: true})
	do(t, a, "enable", req{ID: found.ID, On: false})
	do(t, a, "apply", req{})
	for _, c := range [][3]string{{"MON_Grotesque.sol", hp, "900"}, {"MON_Grotesque.sol", lvl, "9"}, {aqua, hp, "77"}} {
		if v := valueInGame(t, a, c[0], c[1]); v != c[2] {
			t.Errorf("%s %s is %s in the game, not %s", c[0], c[1], v, c[2])
		}
	}
	// What was in the game before is gone when its mod is off, and back when it is on.
	was := func() string {
		d, _ := van.Get(nameHash(aqua))
		n, _ := parseTagged(d)
		return match(fieldsOf(n), splitPath(lvl))[0].f.Value
	}()
	if v := valueInGame(t, a, aqua, lvl); v != was {
		t.Errorf("a change nobody wants stays: %s", v)
	}
	do(t, a, "enable", req{ID: found.ID, On: true})
	do(t, a, "apply", req{})
	if v := valueInGame(t, a, aqua, lvl); v != "5" {
		t.Errorf("the earlier change is lost: %s", v)
	}
	if a.state()["base"] != "ok" || a.state()["pending"] == true {
		t.Error("our own work made the original unknown", a.state()["base"], a.state()["pending"])
	}
	// Removing all mods gives the original contents.
	do(t, a, "restore", req{})
	n, err := openBaf(game)
	must(t, err)
	for _, x := range van.Recs {
		p, _ := van.Get(x.Hash)
		q, err := n.Get(x.Hash)
		if err != nil || !bytes.Equal(p, q) {
			t.Error("not original: " + a.g.nameOf(x.Hash))
		}
	}
	n.Close()
	// Steam puts the original in place. The mods stay, nothing is found twice.
	k := len(a.g.mods())
	must(t, os.WriteFile(game, orig, 0o644))
	_, err = a.g.follow()
	must(t, err)
	r = do(t, a, "baseline", req{}).(*baseReport)
	if r.State != "ok" || r.Mod != "" || len(a.g.mods()) != k || len(a.g.foreign[solName]) != 0 {
		t.Errorf("%+v", r)
	}
	// Somebody drops a modified archive into the game folder: it becomes a mod.
	raw, _ := os.ReadFile(filepath.Join(away, "B.baf"))
	must(t, a.importRemove("b"))
	must(t, os.WriteFile(game, raw, 0o644))
	_, err = a.g.follow()
	must(t, err)
	if r = do(t, a, "baseline", req{}).(*baseReport); r.Changes != 2 {
		t.Errorf("%+v", r)
	}
	must(t, a.open(dir))
	if a.state()["base"] != "ok" {
		t.Error("the kept data were not found again")
	}
}

func (a *App) importRemove(id string) error { _, err := a.post("deleteMod", &req{ID: id}); return err }

func TestOriginalGameIsKeptByItself(t *testing.T) {
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Mine"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "7"))
	must(t, a.setValue("Strings.1.dat", "37/5856", "x"))
	do(t, a, "apply", req{}) // also when our changes are in the game already
	r := do(t, a, "baseline", req{}).(*baseReport)
	if r.State != "ok" || r.Mod != "" || a.state()["pending"] == true {
		t.Errorf("%+v", r)
	}
	for arch, b := range map[string]*Baf{solName: a.g.sol, fontsName: a.g.fonts} {
		for _, x := range b.Recs {
			d, _ := b.Get(x.Hash)
			if a.g.van.sums[arch][x.Hash] != sum16(d) {
				t.Error("wrong checksum: " + a.g.nameOf(x.Hash))
			}
			if o, ok := a.g.van.get(arch, x.Hash); ok && !bytes.Equal(o, d) || !ok && looksTagged(d) {
				t.Error("wrong contents: " + a.g.nameOf(x.Hash))
			}
		}
	}
	// A damaged copy is made again.
	a.g.close()
	must(t, os.WriteFile(a.g.vanillaPath(), []byte("no"), 0o644))
	must(t, a.open(a.g.Dir))
	if a.state()["base"] != "" {
		t.Error("damaged data are in use")
	}
	if r := do(t, a, "baseline", req{}).(*baseReport); r.State != "ok" {
		t.Error("not made again")
	}
}
