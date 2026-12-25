package main

import (
	"os"
	"testing"
)

func TestTextPagesAndTheme(t *testing.T) {
	defer func(n int) { textsPerPage = n }(textsPerPage)
	textsPerPage = 4
	a := demoApp(t)
	b, err := a.g.entry(nameHash("Strings.1.dat"))
	must(t, err)
	s, _ := parseStrings(b)
	n := 0
	for _, g := range s.Groups {
		n += len(g.Items)
	}
	seen := map[string]bool{}
	pages := 0
	for p := 1; ; p++ {
		v := do(t, a, "texts", req{N: p}).(obj)
		if v["total"] != n {
			t.Fatal(v["total"], n)
		}
		if v["page"] != p { // past the end: the last page again
			break
		}
		pages++
		for _, k := range textKeys(v) {
			if seen[k] {
				t.Error("twice: " + k)
			}
			seen[k] = true
		}
	}
	if len(seen) != n || pages != (n+3)/4 {
		t.Errorf("%d of %d texts on %d pages", len(seen), n, pages)
	}
	do(t, a, "theme", req{On: true})
	if c := readConfig(); !c.Dark || c.Dir != a.g.Dir {
		t.Errorf("%+v", c)
	}
	must(t, a.open(a.g.Dir))
	if !readConfig().Dark {
		t.Error("opening the game folder forgot the dark mode")
	}
}

// A program patched by an earlier version is patched again.
func TestRenewPatches(t *testing.T) {
	p := os.Getenv("SUDEKI_EXE")
	if p == "" {
		t.Skip("SUDEKI_EXE not set")
	}
	o, err := os.ReadFile(p)
	must(t, err)
	a := demoApp(t)
	exe := a.g.Dir + "/Sudeki.exe"
	must(t, os.WriteFile(exe, o, 0o755))
	must(t, a.g.setPatches(map[string]string{"memory": "on"}))
	a.g.st.Patches, a.g.st.PatchVersion = map[string]string{"borderless": "on", "memory": "on"}, 0
	must(t, a.g.save())
	must(t, a.open(a.g.Dir))
	want, err := patchExe(o, map[string]string{"borderless": "on", "memory": "on"})
	must(t, err)
	if b, _ := os.ReadFile(exe); string(b) != string(want) || a.g.st.PatchVersion != patchVersion {
		t.Error("the old patch is still there")
	}
	if f := os.Getenv("PATCHED_OUT"); f != "" { // for the test in the emulator
		all, err := patchExe(o, map[string]string{"intro": "on", "borderless": os.Getenv("PATCHED_AS"), "shadows": "4", "memory": "on"})
		must(t, err)
		must(t, os.WriteFile(f, all, 0o644))
	}
}

func textKeys(v obj) (out []string) {
	for _, l := range v["lines"].([]textLine) {
		out = append(out, l.Key)
	}
	return
}
