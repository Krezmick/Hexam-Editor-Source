package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const voidMap = "SMAP_Void.xml"

func xmlNow(t *testing.T, a *App, name string) string {
	t.Helper()
	b, err := openBaf(filepath.Join(a.g.Dir, "SOLData.baf"))
	must(t, err)
	defer b.Close()
	d, err := b.Get(nameHash(name))
	must(t, err)
	return string(d)
}

func TestXMLValues(t *testing.T) {
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Maps"})
	v := do(t, a, "xml", req{Name: "smap_void.xml"}).(obj)
	src := v["src"].(string)
	if strings.ContainsAny(src, "\r\x00") || v["name"] != voidMap || v["mine"] != false {
		t.Fatalf("%q", v)
	}
	src = strings.Replace(src, "scale='1.500000'", "scale='3'", 1)
	src = strings.Replace(src, "Fish &amp; chips", "Bread &amp; butter", 1)
	if r := do(t, a, "putXml", req{Name: voidMap, Src: src}).(obj); r["same"] != false {
		t.Fatal(r)
	}
	text := a.edit.text()
	for _, l := range []string{"[xml SMAP_Void.xml]", "UI_MAP[SMAP_Void] > SECTOR_MAP[SMAP_Void_0002.tga] > @scale = 3   # was 1.500000", `UI_MAP[SMAP_Void] > NOTE > text() = "Bread & butter"   # was "Fish & chips"`} {
		if !strings.Contains(text, l) {
			t.Errorf("%s is missing in\n%s", l, text)
		}
	}
	if len(a.edit.Files) != 0 {
		t.Error("a file was packed")
	}
	if m, err := parseMod(text); err != nil || m.text() != text {
		t.Error("the mod does not read back", err)
	}
	do(t, a, "apply", req{})
	want := strings.Replace(strings.Replace(demoMap, "scale='1.500000'", "scale='3'", 1), "Fish &amp; chips", "Bread &amp; butter", 1) + "\x00\x00\x00\x00"
	if got := xmlNow(t, a, voidMap); got != want {
		t.Fatalf("%q", got)
	}
	if v := do(t, a, "xml", req{Name: voidMap}).(obj); v["src"] != src || v["mine"] != true || v["values"] != 2 {
		t.Fatal(v)
	}
	if r := do(t, a, "putXml", req{Name: voidMap, Src: v["original"].(string)}).(obj); r["same"] != true || a.edit.changes() != 0 {
		t.Fatal("not back to the original", a.edit.text())
	}
	do(t, a, "apply", req{})
	if got := xmlNow(t, a, voidMap); got != demoMap+"\x00\x00\x00\x00" {
		t.Fatalf("%q", got)
	}
}

func TestXMLWhole(t *testing.T) {
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Maps"})
	src := do(t, a, "xml", req{Name: voidMap}).(obj)["src"].(string)
	more := strings.Replace(src, "</UI_MAP>", "\t<NOTE>Third</NOTE>\n</UI_MAP>", 1)
	do(t, a, "putXml", req{Name: voidMap, Src: more})
	if !strings.Contains(a.edit.text(), "[file SMAP_Void.xml]\nfrom = xml/SMAP_Void.xml") || len(a.edit.Files) != 1 {
		t.Fatal(a.edit.text())
	}
	do(t, a, "apply", req{})
	if got := xmlNow(t, a, voidMap); got != strings.ReplaceAll(more, "\n", "\r\n")+"\x00\x00\x00\x00" {
		t.Fatalf("%q", got)
	}
	do(t, a, "putXml", req{Name: voidMap, Src: strings.Replace(src, "sector='1'", "sector='9'", 1)}) // values again
	if len(a.edit.Files) != 0 || strings.Contains(a.edit.text(), "[file") {
		t.Fatal(a.edit.text())
	}
	do(t, a, "dropXml", req{Name: voidMap})
	if a.edit.changes() != 0 {
		t.Fatal(a.edit.text())
	}
	for bad, want := range map[string]string{
		"<a>\n<b>\n</a>": "line 3: </a> is here, but <b> of line 2 is still open", "<a>\n<b x=1/></a>": "line 2: the value of x must be in quotes",
		"<a>\n\n& </a>": "line 3: write & as &amp;", "<a x='1' x='2'/>": "line 1: <a> has x twice", "<a>": "line 1: <a> is never closed",
		"<a>\n<b x='1/>\n</a>": "line 2: the value of x has no closing quote", "": "there are no tags in it", "<a/>\nx": "line 2: text outside of all tags", "<!-- x": "line 1: this remark has no end, --> is missing",
	} {
		if r := do(t, a, "checkXml", req{Name: voidMap, Src: bad}).(obj); r["error"] != want {
			t.Errorf("%q: %v", bad, r["error"])
		}
		if _, err := a.post("putXml", &req{Name: voidMap, Src: bad}); err == nil {
			t.Errorf("%q was saved", bad)
		}
	}
}

func TestXMLRulesAndClashes(t *testing.T) {
	a := demoApp(t)
	mod := func(name, body string) *Mod {
		m, err := parseMod("[mod]\nname = " + name + "\n\n" + body)
		must(t, err)
		m.ID = name
		return m
	}
	one := mod("one", "[xml SMAP_*.xml]\n** > @scale *= 2\nUI_MAP[SMAP_Void] > SECTOR_MAP[SMAP_Void_0001.tga] > @sector += 4\n")
	two := mod("two", "[xml SMAP_Void.xml]\nUI_MAP[SMAP_Void] > SECTOR_MAP[SMAP_Void_0001.tga] > @scale = 7.5\nUI_MAP[SMAP_Void] > NOTE#2 > text() = Last\n")
	three := mod("three", "[xml SMAP_Void.xml]\nUI_MAP[SMAP_Void] > SECTOR_MAP[SMAP_Void_0001.tga] > @scale = 9\n")
	rep, out := compile(a.g, []*Mod{one, two, three})
	d := string(out[nameHash(voidMap)])
	if len(rep.Errors) > 0 || !strings.Contains(d, "scale='9'") || !strings.Contains(d, "scale='3.000000'") || !strings.Contains(d, "sector='5'") || !strings.Contains(d, "<NOTE>Last</NOTE>") || !strings.Contains(d, "sector='2'") {
		t.Fatal(rep.Errors, d)
	}
	if len(rep.Conflicts) != 1 || rep.Conflicts[0].Kind != "xml" {
		t.Fatal(rep.Conflicts)
	}
	rep, out = compileWith(a.g, []*Mod{two, three}, map[string]string{rep.Conflicts[0].Key(): "two"})
	if d := string(out[nameHash(voidMap)]); !strings.Contains(d, "scale='7.5'") || !rep.Conflicts[0].chosen {
		t.Fatal(d)
	}
	for _, mods := range [][]*Mod{{one, two, three}, {three, one}, {two, three, one}} {
		_, want := compile(a.g, mods)
		m, _, err := mergeMods(a.g, mods, nil, "all")
		must(t, err)
		if _, got := compile(a.g, []*Mod{m}); !bytes.Equal(got[nameHash(voidMap)], want[nameHash(voidMap)]) {
			t.Fatal(m.text())
		}
	}
	if rep, _ := compile(a.g, []*Mod{mod("bad", "[xml SMAP_Void.xml]\nUI_MAP > @nothing = 1\n")}); len(rep.Errors) != 1 {
		t.Fatal("a wrong path went through")
	}
	if rep, _ := compile(a.g, []*Mod{mod("bad", "[xml LauncherData/Nothing.xml]\nUI_MAP > @nothing = 1\n")}); len(rep.Errors) != 0 || len(rep.Warnings) != 1 {
		t.Fatal(rep)
	}
	// an archive somebody else made
	m := &Mod{Files: map[string][]byte{}}
	if s := takeDiff(a.g, m, nameHash(voidMap), []byte(demoMap), []byte(strings.Replace(demoMap, "'64'", "'128'", 1))); s != "" || m.changes() != 1 || len(m.Files) != 0 {
		t.Fatal(s, m.text())
	}
}

func TestXMLOfLauncher(t *testing.T) {
	a := demoApp(t)
	const n = "LauncherData/DefaultOptions.xml"
	p := filepath.Join(a.g.Dir, "LauncherData", "DefaultOptions.xml")
	was, err := os.ReadFile(p)
	must(t, err)
	do(t, a, "newMod", req{Name: "Window"})
	src := do(t, a, "xml", req{Name: n}).(obj)["src"].(string)
	do(t, a, "putXml", req{Name: n, Src: strings.Replace(src, "'640'", "'1920'", 1)})
	if !strings.Contains(a.edit.text(), "[xml LauncherData/DefaultOptions.xml]\nlauncher_options > setting[Resolution] > Variant[Width] > @value = 1920   # was 640") {
		t.Fatal(a.edit.text())
	}
	do(t, a, "apply", req{})
	if b, _ := os.ReadFile(p); string(b) != strings.Replace(string(was), "'640'", "'1920'", 1) {
		t.Fatalf("%s", b)
	}
	if v := do(t, a, "xml", req{Name: n}).(obj); !strings.Contains(v["original"].(string), "'640'") || v["launcher"] != true {
		t.Fatal(v)
	}
	if a.g.replaced() {
		t.Fatal("our own file counts as replaced")
	}
	must(t, a.open(a.g.Dir)) // another start
	do(t, a, "enable", req{ID: a.edit.ID, On: false})
	do(t, a, "apply", req{})
	if b, _ := os.ReadFile(p); !bytes.Equal(b, was) {
		t.Fatalf("%s", b)
	}
	r := a.files("xml", "", "").(obj)
	if r["below"] != 2 {
		t.Fatal(r)
	}
}

// The real files of the launcher must come back to the byte, also in UTF-16.
func TestXMLRealFiles(t *testing.T) {
	top := os.Getenv("SUDEKI_LAUNCHER")
	if top == "" {
		t.Skip()
	}
	n := 0
	filepath.Walk(top, func(p string, e os.FileInfo, _ error) error {
		if !isXML(p) {
			return nil
		}
		n++
		b, err := os.ReadFile(p)
		must(t, err)
		d, err := readXML(b)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			return nil
		}
		if !bytes.Equal(d.build(), b) {
			t.Errorf("%s is not the same", p)
		}
		if len(d.by) != len(d.spots) {
			t.Errorf("%s: %d values, %d names", p, len(d.spots), len(d.by))
		}
		k := len(d.spots) / 2
		d.set[k] = "Größe <5 & \"6\" 'x'"
		c, err := readXML(d.build())
		must(t, err)
		if c.value(k) != d.set[k] {
			t.Errorf("%s: %q", p, c.value(k))
		}
		m := &Mod{Files: map[string][]byte{}}
		if !diffXML(m, "x.xml", b, d.build()) || m.changes() != 1 {
			t.Errorf("%s: %s", p, m.text())
		}
		t.Log(filepath.Base(p), len(d.spots), d.spots[k].path)
		return nil
	})
	if n < 8 {
		t.Error("only", n)
	}
}
