package main

import (
	"os"
	"testing"
)

// Runs against the real program when SUDEKI_EXE points to it.
func TestPatches(t *testing.T) {
	p := os.Getenv("SUDEKI_EXE")
	if p == "" {
		t.Skip("SUDEKI_EXE not set")
	}
	o, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	b := append([]byte{}, o...)
	peChecksum(b)
	if string(b) != string(o) {
		t.Error("the checksum routine does not reproduce the original header")
	}
	for _, pt := range patches {
		for _, op := range pt.Options[1:] {
			r, err := patchExe(o, map[string]string{pt.ID: op[0]})
			if err != nil {
				t.Errorf("%s: %v", pt.ID, err)
				continue
			}
			n := 0
			for i := range r {
				if i >= len(o) || r[i] != o[i] {
					n++
				}
			}
			t.Logf("%s=%s changes %d bytes", pt.ID, op[0], n)
		}
	}
	all := map[string]string{"intro": "on", "borderless": "on", "shadows": "4", "memory": "on", "walk": "on"}
	r, err := patchExe(o, all)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := patchExe(r, all); err == nil {
		t.Error("patching a patched file must fail")
	}
	if out := os.Getenv("PATCHED_OUT"); out != "" {
		os.WriteFile(out, r, 0o644)
	}
}

func TestPatchInstallAndUndo(t *testing.T) {
	p := os.Getenv("SUDEKI_EXE")
	if p == "" {
		t.Skip("SUDEKI_EXE not set")
	}
	o, err := os.ReadFile(p)
	must(t, err)
	a := demoApp(t)
	must(t, os.WriteFile(a.g.Dir+"/Sudeki.exe", o, 0o755))
	now := func() string { b, _ := os.ReadFile(a.g.Dir + "/Sudeki.exe"); return string(b) }
	must(t, a.g.setPatches(map[string]string{"borderless": "on"}))
	one, _ := patchExe(o, map[string]string{"borderless": "on"})
	if now() != string(one) {
		t.Error("not patched")
	}
	must(t, a.g.setPatches(map[string]string{"shadows": "2"})) // starts from the original again
	two, _ := patchExe(o, map[string]string{"shadows": "2"})
	if now() != string(two) {
		t.Error("choices pile up")
	}
	if v := do(t, a, "engine", req{}).(obj); v["problem"] != "" {
		t.Error(v["problem"])
	}
	must(t, a.g.setPatches(map[string]string{}))
	if now() != string(o) {
		t.Error("undo is not byte for byte the original")
	}
}

func TestIntroChoice(t *testing.T) {
	p := os.Getenv("SUDEKI_EXE")
	opt := os.Getenv("SUDEKI_OPTIONS")
	if p == "" || opt == "" {
		t.Skip("SUDEKI_EXE or SUDEKI_OPTIONS not set")
	}
	o, err := os.ReadFile(p)
	must(t, err)
	a := demoApp(t)
	exe := a.g.Dir + "/Sudeki.exe"
	must(t, os.WriteFile(exe, o, 0o755))
	x, err := os.ReadFile(opt)
	must(t, err)
	must(t, os.MkdirAll(a.g.Dir+"/LauncherData", 0o755))
	must(t, os.WriteFile(a.g.Dir+"/LauncherData/DefaultOptions.xml", x, 0o644))
	state := func() (logos, half, original bool) {
		e := do(t, a, "engine", req{}).(obj)
		b, _ := os.ReadFile(exe)
		return e["logos"].(bool), e["half"].(bool), string(b) == string(o)
	}
	save := func(v string) { do(t, a, "saveEngine", req{Values: map[string]string{"logos": v}}) }
	must(t, a.g.skipLogos(true)) // as version 1.2 left it
	if l, h, orig := state(); l || !h || !orig {
		t.Error("an update from 1.2 must show that the movie is still there")
	}
	save("keep")
	if l, h, orig := state(); l || !h || !orig {
		t.Error("another choice changed the logos")
	}
	save("true")
	if l, h, orig := state(); !l || h || orig {
		t.Error("not switched on")
	}
	save("false")
	if l, h, orig := state(); l || h || !orig || a.g.logosSkipped() {
		t.Error("not undone")
	}
}
