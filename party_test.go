package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The setting of 1.16 to 1.34 goes away, and what it did to the program with it.
func TestPartySettingGone(t *testing.T) {
	exe := os.Getenv("SUDEKI_EXE")
	if exe == "" {
		t.Skip()
	}
	o, err := os.ReadFile(exe)
	must(t, err)
	for _, was := range []map[string]string{{"party": "on"}, {"party": "on", "memory": "on"}} {
		a := demoApp(t)
		p := filepath.Join(a.g.Dir, exeName)
		must(t, os.WriteFile(p, o, 0o755))
		must(t, a.g.setPatches(map[string]string{"shadows": "4"})) // some other program than the original
		a.g.st.Patches, a.g.st.PatchVersion = was, 17
		must(t, a.g.save())
		must(t, a.open(a.g.Dir))
		want := o
		if was["memory"] != "" {
			want, err = patchExe(o, map[string]string{"memory": "on"})
			must(t, err)
		}
		if b, _ := os.ReadFile(p); !bytes.Equal(b, want) || a.g.st.Patches["party"] != "" {
			t.Error("still there", was, a.g.st.Patches)
		}
	}
}

func TestFullAndDamagedSaves(t *testing.T) {
	a := demoApp(t)
	p := putDemoSave(t)
	orig, _ := os.ReadFile(p)
	put := func(f func(d []byte)) {
		b := append([]byte{}, orig...)
		f(b[saveHead:])
		must(t, os.WriteFile(p, b, 0o644))
	}
	put(func(d []byte) {
		d[saveParty] = 5
		for i, n := range []string{"PC_TAL", "PC_AILISH", "PC_BUKI", "PC_ELCO"} {
			copy(d[4+100*i+32:], n)
		}
	})
	v := do(t, a, "openSave", req{Path: p}).(obj)
	if v["partyCount"] != 5 || strings.Join(v["party"].([]string), " ") != "PC_TAL PC_AILISH PC_BUKI PC_ELCO" {
		t.Errorf("%v %v", v["partyCount"], v["party"])
	}
	before, _ := os.ReadFile(p)
	v = do(t, a, "writeSave", req{Path: p, Sum: sumOf(t, p), Save: &saveEdit{Repair: true}}).(obj)
	after, _ := os.ReadFile(p)
	diff := 0
	for i := range before {
		if before[i] != after[i] {
			diff++
		}
	}
	if v["partyCount"] != 4 || diff != 1 || len(v["backups"].([]saveBackup)) != 1 {
		t.Errorf("%v, %d bytes, %v", v["partyCount"], diff, v["backups"])
	}
	// A hero that cannot be read does not hide the rest, and stays as it is.
	s, err := parseSave(append([]byte{}, orig...))
	must(t, err)
	put(func(d []byte) { d[s.blobs[1].at] = 1; d[s.blobs[1].at+3] = 0 })
	v = do(t, a, "openSave", req{Path: p}).(obj)
	if h := v["heroes"].([]*SaveHero); len(h) != 1 || h[0].Error == "" {
		t.Errorf("%+v", h)
	}
	do(t, a, "writeSave", req{Path: p, Sum: sumOf(t, p), Save: &saveEdit{Money: "7"}})
	// A list that breaks off still shows what is before it.
	put(func(d []byte) { d[s.blobs[1].at-6-len(s.blobs[1].name)] = 200 })
	v = do(t, a, "openSave", req{Path: p}).(obj)
	if !strings.Contains(v["hurt"].(string), "after Demo_Town.purse") || v["money"] != "1005" {
		t.Errorf("%v %v", v["hurt"], v["money"])
	}
}
