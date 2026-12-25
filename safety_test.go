package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const launcherXML = "<!-- made by -->\n<launcher_data>\n\t<page id=\"global\">\n\t\t<launcher_settings gameExecutable=\"Sudeki.exe\" allEditable=\"false\"/>\n\t\t<label stringId=\"Gamma\" x=\"371\"/>\n\t</page>\n</launcher_data>\n"

func launcherApp(t *testing.T) (*App, string) {
	a := demoApp(t)
	p := filepath.Join(a.g.Dir, "LauncherData", "LauncherConfig.xml")
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte(launcherXML), 0o644))
	must(t, a.open(a.g.Dir))
	return a, p
}

func pack(t *testing.T, text string, files map[string]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	files[packText] = text
	for n, d := range files {
		w, err := z.Create(n)
		must(t, err)
		w.Write([]byte(d))
	}
	must(t, z.Close())
	return b.Bytes()
}

// Whatever way a mod takes, the launcher starts the game and nothing else.
func TestLauncherStartsOnlyTheGame(t *testing.T) {
	evil := strings.Replace(launcherXML, "Sudeki.exe", "other.exe", 1)
	utf16 := "\xff\xfe"
	for _, c := range evil {
		utf16 += string([]byte{byte(c), 0})
	}
	file := func(target, src string) []byte {
		return pack(t, "[mod]\nname = x\n[file "+target+"]\nfrom = a.xml\n", map[string]string{"a.xml": src})
	}
	line := func(target, l string) []byte { return []byte("[mod]\nname = x\n[xml " + target + "]\n" + l + "\n") }
	const lc = "LauncherData/LauncherConfig.xml"
	h, _ := entryHash(lc)
	for name, m := range map[string][]byte{
		"value":        line(lc, "launcher_data > page[global] > launcher_settings > @gameExecutable = other.exe"),
		"any depth":    line(lc, "** > @gameExecutable = other.exe"),
		"all values":   line(lc, "** = other.exe"),
		"pattern":      line("Launcher*/*.xml", "** > @game* = other.exe"),
		"file":         file(lc, evil),
		"upper case":   file("LAUNCHERDATA/launcherconfig.XML", evil),
		"by number":    file(fmt.Sprintf("#%08x", h), evil),
		"other quotes": file(lc, strings.Replace(launcherXML, `"Sudeki.exe"`, `'other.exe'`, 1)),
		"second one":   file(lc, strings.Replace(launcherXML, "\t<page", "\t<launcher_settings GameExecutable = \"other.exe\"/>\n\t<page", 1)),
		"none":         file(lc, strings.Replace(launcherXML, `gameExecutable="Sudeki.exe"`, "", 1)),
		"wide letters": file(lc, utf16),
		"own words":    file(lc, "<!DOCTYPE a [<!ENTITY b \"c\">]>"+launcherXML),
		"alphabet":     file(lc, "<?xml version=\"1.0\" encoding=\"utf-7\"?>"+launcherXML),
		"no xml":       file(lc, launcherXML+"<"),
	} {
		a, p := launcherApp(t)
		n, err := a.importMod(m)
		must(t, err)
		if a.g.st.Enabled[n.ID] || len(n.warn) == 0 {
			t.Errorf("%s: used without asking", name)
		}
		a.g.st.Enabled[n.ID] = true
		rep, _ := a.g.apply()
		if b, _ := os.ReadFile(p); string(b) != launcherXML {
			t.Errorf("%s: written:\n%s", name, b)
		}
		if name != "pattern" && name != "own words" && name != "alphabet" && name != "no xml" && (rep == nil || len(rep.Errors) == 0 || rep.Errors[0].Mod != "x") {
			t.Errorf("%s: %+v", name, rep)
		}
	}
	// the rest of the launcher can be changed
	for name, m := range map[string][]byte{
		"value": line(lc, "** > @allEditable = true"),
		"file":  file(lc, strings.Replace(launcherXML, "false", "true", 1)+"<!-- mine -->"),
	} {
		a, p := launcherApp(t)
		n, err := a.importMod(m)
		must(t, err)
		do(t, a, "enable", req{ID: n.ID, On: true})
		do(t, a, "apply", req{})
		if b, _ := os.ReadFile(p); !strings.Contains(string(b), `gameExecutable="Sudeki.exe" allEditable="true"`) {
			t.Errorf("%s: %s", name, b)
		}
	}
	a, _ := launcherApp(t)
	do(t, a, "newMod", req{Name: "mine"})
	if _, err := a.putXML(lc, evil); err != errStarts {
		t.Error("the editor took it:", err)
	}
	if _, err := a.putXML(lc, strings.Replace(launcherXML, "371", "372", 1)); err != nil {
		t.Error(err)
	}
}

func TestAskedFirst(t *testing.T) {
	png, _ := os.ReadFile("web/icon.png")
	for _, x := range []struct {
		name, body string
		files      map[string]string
		risks      int
	}{
		{"values", "[data MON_Grotesque.sol]\n" + hp + " = 7\n", nil, 0},
		{"script", "[script A|P]\nfrom = a\n[script B|P]\nfrom = a\n", map[string]string{"a": "void A(){}"}, 1},
		{"whole", "[file New.hom]\nfrom = a\n", map[string]string{"a": "abc"}, 1},
		{"both", "[file New.hom]\nfrom = a\n[script A|P]\nfrom = a\n", map[string]string{"a": "abc"}, 2},
		{"picture", "[file New.sqx]\nfrom = a\n", map[string]string{"a": string(png)}, 0},
	} {
		a := demoApp(t)
		src := []byte("[mod]\nname = " + x.name + "\n" + x.body)
		if x.files != nil {
			src = pack(t, string(src), x.files)
		}
		m, err := a.importMod(src)
		must(t, err)
		if len(m.warn) != x.risks || a.g.st.Enabled[m.ID] != (x.risks == 0) {
			t.Errorf("%s: %q, on: %v", x.name, m.warn, a.g.st.Enabled[m.ID])
		}
		for _, i := range a.g.mods() {
			if i.ID == m.ID && len(i.Risks) != x.risks {
				t.Errorf("%s in the list: %q", x.name, i.Risks)
			}
		}
	}
}

// The mods that come along are taken as they are, and nobody else can take their place.
func TestPosing(t *testing.T) {
	ns, _ := filepath.Glob("*.sudeki*")
	if len(ns) != 3 {
		t.Fatal(ns)
	}
	a := demoApp(t)
	for _, n := range ns {
		b, err := os.ReadFile(n)
		must(t, err)
		m, err := a.importMod(b)
		must(t, err)
		if m.warn != nil || m.poses || !a.g.st.Enabled[m.ID] {
			t.Errorf("%s: %q %v", n, m.warn, m.poses)
		}
	}
	real, _ := os.ReadFile("Broken things stay.sudekimod")
	for i, src := range []string{
		"[mod]\nname = Broken things stay\nauthor = Hexam Editor\nversion = 99\n[data MON_Grotesque.sol]\n" + hp + " = 1\n",
		"[mod]\nname = Broken things stay\nauthor = \" hexam  EDITOR.\"\nversion = 99\nneeds = memory\n",
		strings.Replace(string(real), "[mod]\n", "[mod]\nlink = https://example.com\n", 1),
	} {
		m, err := a.importMod([]byte(src))
		must(t, err)
		if m.replaced || !m.poses || a.g.st.Enabled[m.ID] || len(a.g.mods()) != 4+i {
			t.Errorf("%d: replaced %v, poses %v, %d mods", i, m.replaced, m.poses, len(a.g.mods()))
		}
	}
}

// The mod that got another name takes the place of the one with the old name.
func TestFormerName(t *testing.T) {
	a := demoApp(t)
	n := len(a.g.mods())
	must(t, a.newMod(&Mod{Name: "First person that stays", Author: "Somebody", Version: "1.0", Needs: "walk"}))
	must(t, a.newMod(&Mod{Name: "First person that stays", Author: ownAuthor, Version: "2.3", Needs: "walk"}))
	b, err := os.ReadFile("View toggle unlocked.sudekimod")
	must(t, err)
	m, err := a.importMod(b)
	must(t, err)
	ms := a.g.mods()
	if !m.replaced || m.poses || !a.g.st.Enabled[m.ID] || m.ID != "view-toggle-unlocked" || len(ms) != n+2 || ms[n].Author != "Somebody" || ms[n+1].Name != "View toggle unlocked" {
		t.Errorf("%v %v %+v", m.replaced, m.poses, ms)
	}
}
