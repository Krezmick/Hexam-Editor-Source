package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The mods that come with the program are whole.
func TestShippedMods(t *testing.T) {
	for name, n := range map[string]int{"View toggle unlocked": 0, "Broken things stay": 0, "Animations on a key": 7} {
		a, _ := scriptApp(t)
		b, err := os.ReadFile(name + extPack)
		if n == 0 {
			b, err = os.ReadFile(name + extMod)
		}
		must(t, err)
		m, err := a.importMod(b)
		must(t, err)
		if len(m.Sections) != n || len(m.Files) != n || (n == 0) != (m.Needs == map[string]string{"View toggle unlocked": "walk", "Broken things stay": "debris"}[name] && m.Needs != "") {
			t.Fatal(m.text())
		}
		for n, f := range m.Files {
			if _, err := parseGel(string(f)); err != nil {
				t.Error(n, err)
			}
		}
		p := strings.Split(os.Getenv("SUDEKI_GEX"), ":")[0]
		if p == "" {
			continue
		}
		b, err = os.ReadFile(p)
		must(t, err)
		must(t, os.WriteFile(filepath.Join(a.g.Dir, "data", scriptName), b, 0o644))
		if rep, _ := compile(a.g, []*Mod{m}); len(rep.Errors) > 0 || len(rep.scripts) != n {
			t.Fatal(rep.Errors)
		}
	}
}

// Makes the example mods, with the real script file at hand.
func TestMakeMods(t *testing.T) {
	from, p := os.Getenv("EMOTE"), strings.Split(os.Getenv("SUDEKI_GEX"), ":")[0]
	if from == "" || p == "" {
		t.Skip()
	}
	a, _ := scriptApp(t)
	b, err := os.ReadFile(p)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(a.g.Dir, "data", scriptName), b, 0o644))
	out := func(file, ext string) {
		d, e, err := a.edit.encode()
		must(t, err)
		if e != ext {
			t.Fatal(e)
		}
		must(t, os.WriteFile(file+ext, d, 0o644))
		t.Log(a.edit.text())
	}
	do(t, a, "newMod", req{Name: "View toggle unlocked", Author: "Hexam Editor"})
	a.edit.Version, a.edit.Needs = "2.3", "walk"
	a.edit.Description = "The first person key (F, or a click of the right stick) shows the world through the hero's eyes until you press it again, with free look and all controls, also in houses, in the next area and in fights. Ailish and Elco fight in first person by themselves; for them the key switches to a view from behind. Scenes look as always."
	out("View toggle unlocked", extMod)
	do(t, a, "newMod", req{Name: "Broken things stay", Author: "Hexam Editor"})
	a.edit.Version, a.edit.Needs = "1.1", "debris"
	a.edit.Description = "The pieces of broken barrels, crates and pots stay on the ground until you leave the area. Loot works as always."
	out("Broken things stay", extMod)
	do(t, a, "newMod", req{Name: "Animations on a key", Author: "Hexam Editor"})
	a.edit.Version = "1.0"
	a.edit.Description = "Outside of fights the key of the sweep attack (R) plays an animation of the hero you control: a nod, a wave, a cheer and others, a different one each time. Pressing it again ends it."
	for _, n := range []string{"free", "load", "name", "watch"} {
		s, err := os.ReadFile(filepath.Join(from, n+".gel"))
		must(t, err)
		do(t, a, "putScript", req{Src: string(s)})
	}
	x, err := a.g.scripts()
	must(t, err)
	for _, n := range []string{"OnZoneLoad|S", "PostGameStart", "OnLoadGame"} {
		src, err := x.source(x.byName[gelHash(n)])
		must(t, err)
		i := strings.LastIndex(src, "}")
		do(t, a, "putScript", req{Name: n, Src: src[:i] + "    start Emote_Watch();\n}\n"})
	}
	do(t, a, "apply", req{})
	out("Animations on a key", extPack)
	g, _ := os.ReadFile(filepath.Join(a.g.Dir, "data", scriptName))
	must(t, os.WriteFile(filepath.Join(from, "emote.gex"), g, 0o644))
}
