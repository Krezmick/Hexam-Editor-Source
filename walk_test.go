package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWalkPatch(t *testing.T) {
	exe := os.Getenv("SUDEKI_EXE")
	if exe == "" {
		t.Skip()
	}
	b, err := os.ReadFile(exe)
	must(t, err)
	n, err := patchExe(b, map[string]string{"walk": "on"})
	must(t, err)
	d, err := patchExe(b, map[string]string{"debris": "on"})
	must(t, err)
	all, err := patchExe(b, map[string]string{"walk": "on", "fov": "80", "eyesfov": "95", "debris": "on", "gravity": "0.5", "intro": "on", "borderless": "scale", "memory": "on", "shadows": "4"})
	must(t, err)
	if out := os.Getenv("PARTY_OUT"); out != "" {
		must(t, os.WriteFile(filepath.Join(out, "walk1.exe"), n, 0o644))
		f, err := patchExe(b, map[string]string{"fov": "80"})
		must(t, err)
		must(t, os.WriteFile(filepath.Join(out, "fov1.exe"), f, 0o644))
		f, err = patchExe(b, map[string]string{"mouse": "1", "walk": "on"})
		must(t, err)
		must(t, os.WriteFile(filepath.Join(out, "mouse1.exe"), f, 0o644))
		must(t, os.WriteFile(filepath.Join(out, "debris1.exe"), d, 0o644))
		must(t, os.WriteFile(filepath.Join(out, "walk2.exe"), all, 0o644))
	}
}

// A mod that needs a change to the game program switches it on, and only that
// one goes away with the mod.
func TestPatchWithMod(t *testing.T) {
	exe := os.Getenv("SUDEKI_EXE")
	if exe == "" {
		t.Skip()
	}
	o, err := os.ReadFile(exe)
	must(t, err)
	a := demoApp(t)
	p := filepath.Join(a.g.Dir, exeName)
	must(t, os.WriteFile(p, o, 0o755))
	do(t, a, "newMod", req{Name: "Walker"})
	a.edit.Needs = "walk"
	if m, err := parseMod(a.edit.text()); err != nil || m.Needs != "walk" {
		t.Fatal(err, a.edit.text())
	}
	is := func(what string, want map[string]string) {
		t.Helper()
		n, _ := os.ReadFile(p)
		w := o
		if len(want) > 0 {
			w, err = patchExe(o, want)
			must(t, err)
		}
		if string(n) != string(w) {
			t.Errorf("%s: %v %v", what, a.g.st.Patches, a.g.st.ByMods)
		}
	}
	must(t, a.saveEdit())
	do(t, a, "apply", req{})
	is("with the mod", map[string]string{"walk": "on"})
	do(t, a, "apply", req{})
	is("applied again", map[string]string{"walk": "on"})
	must(t, os.WriteFile(p, o, 0o755)) // the game was updated
	do(t, a, "apply", req{})
	is("after an update", map[string]string{"walk": "on"})
	a.edit.Needs = ""
	must(t, a.saveEdit())
	do(t, a, "apply", req{})
	is("without it", map[string]string{})
	do(t, a, "saveEngine", req{Values: map[string]string{"patch/walk": "on"}})
	a.edit.Needs = "walk"
	must(t, a.saveEdit())
	do(t, a, "apply", req{})
	a.edit.Needs = ""
	must(t, a.saveEdit())
	do(t, a, "apply", req{})
	is("switched on by hand it stays", map[string]string{"walk": "on"})
}

func TestGravity(t *testing.T) {
	exe := os.Getenv("SUDEKI_EXE")
	if exe == "" {
		t.Skip()
	}
	b, err := os.ReadFile(exe)
	must(t, err)
	n, err := patchExe(b, map[string]string{"gravity": "0.5"})
	must(t, err)
	var at []int
	for i := range b {
		if b[i] != n[i] && i > 0x400 { // but for the checksum
			at = append(at, i)
		}
	}
	if len(at) == 0 || at[len(at)-1]-at[0] > 3 {
		t.Errorf("changed at %x", at)
	}
}

// The Launcher page sends all it shows, also when it was opened before a mod came.
func TestPlayPageKeepsMods(t *testing.T) {
	exe := os.Getenv("SUDEKI_EXE")
	if exe == "" {
		t.Skip()
	}
	o, err := os.ReadFile(exe)
	must(t, err)
	a := demoApp(t)
	p := filepath.Join(a.g.Dir, exeName)
	must(t, os.WriteFile(p, o, 0o755))
	stale := map[string]string{"patch/party": "on", "patch/walk": "", "patch/debris": "", "patch/shadows": "2"}
	for _, n := range []string{"View toggle unlocked", "Broken things stay"} {
		b, err := os.ReadFile(n + extMod)
		must(t, err)
		_, err = a.importMod(b)
		must(t, err)
	}
	do(t, a, "apply", req{})
	want := func(what string, w map[string]string) {
		t.Helper()
		x := o
		if len(w) > 0 {
			x, err = patchExe(o, w)
			must(t, err)
		}
		if n, _ := os.ReadFile(p); string(n) != string(x) || a.state()["pending"] == true && len(w) > 1 {
			t.Error(what, a.g.st.Patches, a.g.st.ByMods, a.state()["pending"])
		}
	}
	all := map[string]string{"walk": "on", "debris": "on", "shadows": "2"}
	do(t, a, "saveEngine", req{Values: stale})
	want("after a stale page", all)
	// what 1.24 and before left behind
	broken := map[string]string{"shadows": "2"}
	must(t, a.g.setPatches(broken))
	if a.state()["pending"] != true {
		t.Error("said to be up to date")
	}
	must(t, a.open(a.g.Dir))
	want("mended at the start", all)
	must(t, a.g.setPatches(broken))
	do(t, a, "apply", req{})
	want("mended by applying", all)
	must(t, os.WriteFile(p, o, 0o755)) // Steam put its own back
	if a.state()["pending"] != true {
		t.Error("a replaced program is not noticed")
	}
	do(t, a, "apply", req{})
	want("after that", all)
	do(t, a, "restore", req{})
	if x, _ := patchExe(o, broken); true {
		if n, _ := os.ReadFile(p); string(n) != string(x) || len(a.g.st.ByMods) > 0 {
			t.Error("without mods", a.g.st.Patches)
		}
	}
}
