package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func demoApp(t *testing.T) *App {
	t.Helper()
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	if err := writeDemo(d); err != nil {
		t.Fatal(err)
	}
	a := &App{}
	if err := a.open(d); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.g.close() })
	return a
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func do(t *testing.T, a *App, name string, r req) any {
	t.Helper()
	v, err := a.post(name, &r)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

// inGame reads a value the way the game would: Fonts.baf first.
func inGame(t *testing.T, a *App, entry, path string) string {
	t.Helper()
	for _, n := range []string{"Fonts.baf", "SOLData.baf"} {
		b, err := openBaf(filepath.Join(a.g.Dir, n))
		must(t, err)
		d, err := b.Get(nameHash(entry))
		b.Close()
		if err != nil {
			continue
		}
		tr, err := parseTagged(d)
		must(t, err)
		h := match(fieldsOf(tr), splitPath(path))
		if len(h) != 1 {
			t.Fatalf("%s %s: %d matches", entry, path, len(h))
		}
		return h[0].f.Value
	}
	t.Fatal("not found")
	return ""
}

const hp = "Group > CStats > HitPoints > Number Value"

func TestRebuildIsIdentical(t *testing.T) {
	a := demoApp(t)
	for _, b := range []*Baf{a.g.sol, a.g.fonts} {
		var out bytes.Buffer
		must(t, writeBaf(&out, b, nil, false))
		orig, _ := os.ReadFile(b.Path)
		if !bytes.Equal(out.Bytes(), orig) {
			t.Errorf("%s changed when rebuilt", b.Path)
		}
		for _, r := range b.Recs {
			d, _ := b.Get(r.Hash)
			if looksTagged(d) {
				n, err := parseTagged(d)
				must(t, err)
				if !bytes.Equal(buildTagged(n), d) {
					t.Errorf("%s changed when rebuilt", a.g.nameOf(r.Hash))
				}
			}
		}
	}
}

func TestEditApplyRestore(t *testing.T) {
	a := demoApp(t)
	sol0, _ := os.ReadFile(a.g.file("SOLData.baf"))
	f0, _ := os.ReadFile(a.g.file("Fonts.baf"))
	do(t, a, "newMod", req{Name: "Tough Grotesques"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "1000"))
	must(t, a.setValue(itemsFile, "CItemManager > Item 000 > Weapon Properties > Damage Types > Firing Rate", "high"))
	must(t, a.setValue(itemsFile, "CItemManager > Item 001 > Item Common Data > Item Model", "DEMO_ITEM_00.HOM:41"))
	must(t, a.setValue("Strings.1.dat", "37/5854", "Kazel's \"Sword\"\nline two"))
	for _, bad := range [][2]string{{hp, "lots"}, {hp, "NaN"}, {"Group > CStats > Nope", "1"}} {
		if a.setValue("MON_Grotesque.sol", bad[0], bad[1]) == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	if a.setValue(itemsFile, "CItemManager > Item 000 > Item Common Data > Item Price", "-5") == nil {
		t.Error("accepted a price below the limit")
	}
	rep, err := a.g.apply()
	must(t, err)
	if len(rep.Errors)+len(rep.Conflicts) > 0 || rep.Files != 3 {
		t.Fatalf("report %+v", rep)
	}
	if v := inGame(t, a, "MON_Grotesque.sol", hp); v != "1000" {
		t.Errorf("hit points in the game: %s", v)
	}
	if v := inGame(t, a, itemsFile, "CItemManager > Item 000 > Weapon Properties > Damage Types > Firing Rate"); v != "High" {
		t.Errorf("type: %s", v)
	}
	// both halves of the pair, and the hash beside the reference
	b, _ := openBaf(a.g.file("SOLData.baf"))
	d, _ := b.Get(nameHash(itemsFile))
	b.Close()
	tr, _ := parseTagged(d)
	one := func(p string) *Field {
		h := match(fieldsOf(tr), splitPath(p))
		if len(h) != 1 {
			t.Fatalf("%s: %d matches", p, len(h))
		}
		return h[0].f
	}
	if f := one("CItemManager > Item 000 > Weapon Properties > Damage Types > Firing Rate"); f.node.Val[0] != 3 || textOf(f.aux) != "High" {
		t.Errorf("enum number and text do not agree: %v %s", f.node.Val, textOf(f.aux))
	}
	if f := one("CItemManager > Item 001 > Item Common Data > Item Model"); !bytes.Equal(f.aux.Val, vI("", int(int32(nameHash("DEMO_ITEM_00")))).Val) {
		t.Errorf("reference hash not updated: %v", f.aux.Val)
	}
	if now, _ := os.ReadFile(a.g.file("SOLData.baf")); !bytes.Equal(now[:a.g.sol.start], sol0[:a.g.sol.start]) {
		t.Error("original data was overwritten")
	}
	// apply twice, reopen, and go back
	do(t, a, "apply", req{})
	must(t, a.open(a.g.Dir))
	if a.state()["pending"] != false {
		t.Error("still pending after applying")
	}
	if v, _, _ := a.effective("MON_Grotesque.sol", hp); v.Value != "500" {
		t.Errorf("original shown as %s", v.Value)
	}
	do(t, a, "restore", req{})
	if now, _ := os.ReadFile(a.g.file("Fonts.baf")); !bytes.Equal(now, f0) {
		t.Error("restore is not byte for byte the original")
	}
	if now, _ := os.ReadFile(a.g.file("SOLData.baf")); !bytes.Equal(now, sol0) {
		t.Error("SOLData.baf is not byte for byte the original again")
	}
}

func TestLostBackupIsNotMistakenForOriginal(t *testing.T) {
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "x"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "1000"))
	do(t, a, "apply", req{})
	os.RemoveAll(a.g.forge())
	if _, err := openGame(a.g.Dir); err == nil || !strings.Contains(err.Error(), "undo file") {
		t.Errorf("a changed SOLData.baf was taken for the original: %v", err)
	}
	a = demoApp(t)
	a.g.st.Overlay = true
	do(t, a, "newMod", req{Name: "x"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "1000"))
	do(t, a, "apply", req{})
	os.RemoveAll(a.g.forge())
	if _, err := openGame(a.g.Dir); err == nil || !strings.Contains(err.Error(), "backup") {
		t.Errorf("a changed Fonts.baf was taken for the original: %v", err)
	}
}

func TestGameUpdateReplacesFile(t *testing.T) {
	a := demoApp(t)
	f0, _ := os.ReadFile(a.g.file("SOLData.baf"))
	do(t, a, "newMod", req{Name: "x"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "1000"))
	do(t, a, "apply", req{})
	must(t, os.WriteFile(a.g.file("SOLData.baf"), f0, 0o644)) // Steam "verify files"
	must(t, a.open(a.g.Dir))
	if s := a.state(); s["pending"] != true || s["replaced"] != true {
		t.Errorf("not noticed: %v %v", s["pending"], s["replaced"])
	}
	do(t, a, "apply", req{})
	if v := inGame(t, a, "MON_Grotesque.sol", hp); v != "1000" {
		t.Error(v)
	}
}

func TestConflictsAndRules(t *testing.T) {
	a := demoApp(t)
	one, err := parseMod("[mod]\nname = One\n[data MON_Grotesque.sol]\n" + hp + " = 900  # was 500\n")
	must(t, err)
	two, err := parseMod("[mod]\nname = Two\n[data MON_*.sol]\n** > CStats > HitPoints > Number Value *= 2\n[data MON_Grotesque.sol]\nGroup > CStats > Level > Number Value = 4\n")
	must(t, err)
	rep, out := compile(a.g, []*Mod{one, two})
	if len(rep.Errors)+len(rep.Conflicts) != 0 || len(out) != 5 || len(rep.Combined) != 1 || rep.Combined[0].Was != "500" {
		t.Fatalf("%+v %d", rep, len(out))
	}
	tr, _ := parseTagged(out[nameHash("MON_Grotesque.sol")])
	if v := match(fieldsOf(tr), splitPath(hp))[0].f.Value; v != "1800" {
		t.Errorf("rules do not stack: %s", v)
	}
	three, _ := parseMod("[mod]\nname = Three\n[data mon_grotesque.SOL]\n" + hp + " = 1\n")
	rep, _ = compile(a.g, []*Mod{one, three})
	if len(rep.Conflicts) != 1 || rep.Conflicts[0].Touches[1].Mod != "Three" || rep.Conflicts[0].Touches[1].Lost {
		t.Errorf("conflict missed: %+v", rep)
	}
	four, _ := parseMod("[mod]\nname = Four\n[data MON_*.sol]\n** > CStats > HitPoints > Number Value *= 2\n[data MON_Grotesque.sol]\n" + hp + " = 5\n")
	rep, _ = compile(a.g, []*Mod{one, four})
	if len(rep.Conflicts) != 1 || !rep.Conflicts[0].Touches[0].Lost || rep.Conflicts[0].Touches[0].Value != "900" {
		t.Errorf("a mod's own rule hid a conflict: %+v", rep.Conflicts)
	}
	bad, _ := parseMod("[mod]\nname = Bad\n[data MON_Grotesque.sol]\nGroup > Nope = 1\n[data nothere.sol]\na = 1\n[text Strings.1.dat]\n99/1 = \"x\"\n")
	rep, _ = compile(a.g, []*Mod{bad})
	if len(rep.Errors) != 3 {
		t.Errorf("%+v", rep.Errors)
	}
	do(t, a, "newMod", req{Name: "Order"})
	price := "CItemManager > Item 000 > Item Common Data > Item Price"
	must(t, a.setValue(itemsFile, price, "99"))
	must(t, a.setValue("MON_Grotesque.sol", hp, "777"))
	do(t, a, "rule", req{Glob: []string{itemsFile}, Path: "** > Item Price", Op: "*=", Value: "2"})
	do(t, a, "rule", req{Glob: []string{"MON_*.sol"}, Path: "** > CStats > HitPoints > Number Value", Op: "*=", Value: "2"})
	for _, c := range [][3]string{{itemsFile, price, "99"}, {itemsFile, strings.Replace(price, "000", "001", 1), "640"}, {"MON_Grotesque.sol", hp, "777"}, {"MON_Aquaticlaw.sol", hp, "2800"}} {
		if _, v, err := a.effective(c[0], c[1]); err != nil || v.Value != c[2] {
			t.Errorf("rule order: %v gives %v", c, v)
		}
	}
	// a hand-set value beats a rule, also when it is the original value
	do(t, a, "tweak", req{Tweak: tweak{Name: "T", EnemyHP: 3, EnemyDamage: 2, XP: 1.5, WeaponDamage: 1.1, Prices: 0.5, PlayerHealth: 1, Bosses: true}})
	if _, v, _ := a.effective("BOSS_Talos.sol", hp); v.Value != "78000" {
		t.Error(v.Value)
	}
	must(t, a.setValue("BOSS_Talos.sol", hp, "26000"))
	if _, v, _ := a.effective("BOSS_Talos.sol", hp); v.Value != "26000" {
		t.Error(v.Value)
	}
	if _, v, _ := a.effective("MON_Grotesque.sol", "Group > CEntityAttacks > Attacks > Element0 > Base damage"); v.Value != "200" {
		t.Error(v.Value)
	}
	do(t, a, "rule", req{Glob: []string{"MON_*.sol"}, Path: "** > Base Weapon Damage", Op: "+=", Value: "7"})
	if _, v, _ := a.effective("MON_Grotesque.sol", "Group > CCharacterWeapon > Base Weapon Damage"); v.Value != "17" {
		t.Error(v.Value)
	}
}

func TestModFileRoundTrip(t *testing.T) {
	src := "# hello\n[mod]\nname = \"A # b\"\nid = a-b\n\n[data X.sol]\n# keep me\nCan Face in Y\\s = true   # was false\nA\\=B > C *= 1.5\n\n[text Strings.1.dat]\n1/2 = \"say \\\"hi\\\"\\n\\\\o/\"   # was \"x # y\"\n"
	m, err := parseMod(src)
	must(t, err)
	if m.text() != src {
		t.Errorf("got\n%s", m.text())
	}
	if m.Name != "A # b" || m.Sections[1].Ops[0].Val != "say \"hi\"\n\\o/" || m.Sections[1].Ops[0].Was != "x # y" {
		t.Errorf("%+v", m.Sections[1].Ops[0])
	}
	for _, bad := range []string{"", "hello", "[mod]\n", "[mod]\nname = x\n[data]\n", "[mod]\nname = x\n[data a]\nfoo\n", "[data a]\nb = 1\n", "[mod]\nname = x\n[text a]\n1/1 *= 2", "[mod]\nname = \"x"} {
		if _, err := parseMod(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, n := range []string{"../../evil", `C:\x`, "con", "", "ÄÖ", strings.Repeat("a", 200)} {
		if s := slug(n); slug(s) != s || strings.ContainsAny(s, `/\.:`) || s == "con" || s == "" {
			t.Errorf("slug %q -> %q", n, s)
		}
	}
}

func TestImportModifiedArchive(t *testing.T) {
	a := demoApp(t)
	// a hex-edited SOLData.baf, as shared today
	b, _ := os.ReadFile(a.g.file("SOLData.baf"))
	i := bytes.Index(b, []byte("HitPoints\x00")) + 10 + 4 + len("Number Value") + 1
	must(t, os.MkdirAll(filepath.Join(a.g.Dir, "old"), 0o755))
	mod := append([]byte{}, b...)
	copy(mod[i:], vF("", 750).Val)
	h := bytes.Index(mod, []byte("HOM\x05"))
	mod[h+50] = 9
	p := filepath.Join(a.g.Dir, "old", "SOLData.baf")
	must(t, os.WriteFile(p, mod, 0o644))
	r := do(t, a, "importBaf", req{Path: p, Name: "Old mod"}).(obj)
	m, err := a.g.loadMod(r["id"].(string))
	must(t, err)
	if m.changes() != 2 || len(m.Files) != 1 {
		t.Fatalf("%s", m.text())
	}
	_, out := compile(a.g, []*Mod{m})
	mb, _ := openBaf(p)
	defer mb.Close()
	if len(out) != 2 {
		t.Errorf("%d files", len(out))
	}
	for h, d := range out {
		if w, _ := mb.Get(h); !bytes.Equal(w, d) {
			t.Errorf("%s differs from the imported archive", a.g.nameOf(h))
		}
	}
	if _, err := a.post("importBaf", &req{Path: a.g.file("SOLData.baf")}); err == nil {
		t.Error("compared the archive with itself")
	}
}

func TestTextures(t *testing.T) {
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Art"})
	for _, n := range []string{"SFE_OPTION1.SQX", "SFE_Background_Clouds1.sqx", "GROTESQUE.sqx"} {
		d, err := a.texture(n, true, false)
		must(t, err)
		o, _ := a.g.entry(nameHash(n))
		same, err := replaceSqx(o, d, false)
		must(t, err)
		if !bytes.Equal(same, o) {
			t.Errorf("%s: the same picture changes the texture", n)
		}
		im, _ := readPNG(d)
		w := im.Bounds().Dx()
		x := image.NewNRGBA(im.Bounds())
		for i := 0; i < w*w; i++ {
			c := im.NRGBAAt(i%w, i/w)
			if n == "SFE_OPTION1.SQX" { // stays inside the palette
				c = im.NRGBAAt(i/w, i%w)
			} else {
				c.R, c.B = c.B, c.R
			}
			x.SetNRGBA(i%w, i/w, c)
		}
		var buf bytes.Buffer
		png.Encode(&buf, x)
		must(t, a.putTexture(n, buf.Bytes()))
		got, err := a.texture(n, true, false)
		must(t, err)
		g, _ := readPNG(got)
		var sum float64
		for i := range g.Pix {
			e := float64(g.Pix[i]) - float64(x.Pix[i])
			sum += e * e
		}
		if mse := sum / float64(len(g.Pix)); mse > 12 {
			t.Errorf("%s: error %.1f after storing", n, mse)
		}
	}
	small := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	png.Encode(&buf, small)
	if a.putTexture("GROTESQUE.sqx", buf.Bytes()[:40]) == nil {
		t.Error("accepted half a picture")
	}
	if a.g.modPath("art") != filepath.Join(a.g.modDir(), "art.sudekipack") {
		t.Error(a.g.modPath("art"))
	}
	// share it: export, delete, import again
	d, _ := os.ReadFile(a.g.modPath("art"))
	do(t, a, "deleteMod", req{ID: "art"})
	m, err := a.importMod(d)
	must(t, err)
	if len(m.Files) != 3 {
		t.Error(len(m.Files))
	}
}

func TestDamagedInput(t *testing.T) {
	a := demoApp(t)
	src, _ := os.ReadFile(a.g.file("SOLData.baf"))
	items, _ := a.g.entry(nameHash(itemsFile))
	str, _ := a.g.entry(nameHash("Strings.1.dat"))
	tex, _ := a.g.entry(nameHash("GROTESQUE.sqx"))
	r := rand.New(rand.NewSource(1))
	p := filepath.Join(t.TempDir(), "x.baf")
	mut := func(b []byte, from int) []byte {
		b = append([]byte{}, b...)
		for k := 0; k < 1+r.Intn(6); k++ {
			b[from+r.Intn(len(b)-from)] = byte(r.Intn(256))
		}
		if r.Intn(4) == 0 {
			b = b[:r.Intn(len(b))]
		}
		return b
	}
	for i := 0; i < 400; i++ { // must fail cleanly, never crash
		os.WriteFile(p, mut(src, len(src)-0x1400), 0o644)
		if b, err := openBaf(p); err == nil {
			for _, x := range b.Recs {
				b.Get(x.Hash)
			}
			b.Close()
		}
	}
	for i := 0; i < 20000; i++ {
		if n, err := parseTagged(mut(items, 0)); err == nil {
			fieldsOf(n)
		}
		if s, err := parseStrings(mut(str, 0)); err == nil {
			s.build()
		}
		if x, err := openSqx(mut(tex, len(tex)-8)); err == nil && x.W*x.H <= 1<<20 {
			x.image(0)
		}
	}
}

func TestServerIsPrivate(t *testing.T) {
	a := demoApp(t)
	a.token, a.host = "secret", "127.0.0.1:1"
	h := a.handler()
	try := func(method, path, host, cookie, hdr, body string) *http.Response {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = host
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "forge1", Value: cookie})
		}
		if hdr != "" {
			r.Header.Set("X-Forge", hdr)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result()
	}
	for _, c := range []struct {
		m, p, host, cookie, hdr string
		want                    int
	}{
		{"GET", "/api/state", a.host, "secret", "", 200},
		{"GET", "/api/state", a.host, "", "", 403},
		{"GET", "/api/state", "evil.example", "secret", "", 403},
		{"GET", "/?t=wrong", a.host, "", "", 403},
		{"POST", "/api/apply", a.host, "secret", "", 403},
		{"POST", "/api/check", a.host, "secret", "1", 200},
		{"GET", "/api/apply", a.host, "secret", "1", 404},
	} {
		if r := try(c.m, c.p, c.host, c.cookie, c.hdr, ""); r.StatusCode != c.want {
			t.Errorf("%+v: %d", c, r.StatusCode)
		}
	}
	r := try("GET", "/api/state", a.host, "secret", "", "")
	b, _ := io.ReadAll(r.Body)
	if !json.Valid(b) {
		t.Error(string(b))
	}
	for _, id := range []string{"../state", "..%2fstate", `..\state`} {
		if a.g.modPath(id) != "" {
			t.Error(id)
		}
	}
}

func TestTablesAndSettings(t *testing.T) {
	a := demoApp(t)
	for c, n := range map[string]int{"items": 8, "items|Rune slots": 6, "items|Cures": 8, "enemies": 6, "enemies|Behaviour": 6, "enemies|Immune to": 6,
		"attacks": 12, "loot": 12, "levels": 10, "characters": 4, "abilities": 3} {
		cat, set, _ := strings.Cut(c, "|")
		x := do(t, a, "table", req{Cat: cat, Set: set}).(*Table)
		if len(x.Rows) != n || x.Rows[0].Name == "" {
			t.Errorf("%s: %d rows", c, len(x.Rows))
		}
		for _, r := range x.Rows { // every cell must be editable by its path
			for k, cell := range r.Cells {
				e := r.Entry
				if cell.Entry != "" {
					e = cell.Entry
				}
				if _, _, err := a.effective(e, cell.Path); err != nil {
					t.Errorf("%s %s: %v", c, k, err)
				}
			}
		}
	}
	do(t, a, "newMod", req{Name: "cols"})
	for c := range tableDefs { // every whole-column rule must find something
		x := do(t, a, "table", req{Cat: c}).(*Table)
		for _, k := range x.Columns {
			if len(x.Globs) == 0 || x.Rows[0].Cells[k.Key] == nil || x.Rows[0].Cells[k.Key].Kind == "enum" || x.Rows[0].Cells[k.Key].Kind == "bool" {
				continue
			}
			do(t, a, "rule", req{Glob: x.Globs[:1], Path: x.Prefix + k.Path, Op: "*=", Value: "1.5"})
			rep, _ := compile(a.g, []*Mod{a.edit})
			for _, w := range rep.Warnings {
				if strings.Contains(w.Message, "matches nothing") {
					t.Errorf("%s: %+v", c, w)
				}
			}
		}
	}
	if x, _ := a.table("enemies", ""); x.Rows[0].Name != "Demo foe" {
		t.Error("name from the data not used: " + x.Rows[0].Name)
	}
	if x, _ := a.table("characters", ""); x.Rows[0].Name != "Vigour" {
		t.Error("name from the text file not used: " + x.Rows[0].Name)
	}
	x, _ := a.table("loot", "")
	if v := x.Rows[0].Cells["item"].Value; v != "20" || a.itemNames()[20] != "Healing Draught" {
		t.Errorf("drop %s, item 20 is %q", v, a.itemNames()[20])
	}
	x, _ = a.table("items", "")
	if !x.Rows[0].Cells["type"].Locked {
		t.Error("an item's type must not be freely editable")
	}
	if x.Rows[0].Name != "Training Blade" {
		t.Error(x.Rows[0].Name)
	}
	must(t, a.g.putSettings(map[string]string{"Resolution/Width": "2560", "Resolution/Height": "1440", "FullScreen/Value": "false", "AntiAliasing/Value": "8", "Gamma/Value": "1.2"}))
	s, err := a.g.getSettings()
	must(t, err)
	got := map[string]string{}
	for _, v := range s {
		got[v.ID] = v.Value
	}
	if got["Resolution/Width"] != "2560" || got["FullScreen/Value"] != "false" || got["AntiAliasing/Value"] != "8" || got["Gamma/Value"] != "1.200000" {
		t.Error(got)
	}
	if a.g.putSettings(map[string]string{"AntiAliasing/Value": "8' /><x"}) == nil {
		t.Error("accepted a broken value")
	}
}

// Uses the launcher's real file when SUDEKI_OPTIONS points to it.
func TestRealOptions(t *testing.T) {
	p := os.Getenv("SUDEKI_OPTIONS")
	if p == "" {
		t.Skip()
	}
	b, err := os.ReadFile(p)
	must(t, err)
	a := demoApp(t)
	must(t, os.WriteFile(filepath.Join(a.g.Dir, "LauncherData", "DefaultOptions.xml"), b, 0o644))
	s, err := a.g.getSettings()
	must(t, err)
	v := map[string]string{}
	for _, x := range s {
		t.Logf("%s = %s", x.ID, x.Value)
		if x.Value == "" {
			t.Errorf("%s is missing", x.ID)
		}
		v[x.ID] = x.Value
	}
	must(t, a.g.putSettings(v))
	n, _ := os.ReadFile(optionsPath())
	if string(n) != string(b) {
		t.Error("saving unchanged settings changes the file")
	}
	v["Resolution/Width"], v["InvertY/Value"] = "3440", "true"
	must(t, a.g.putSettings(v))
	n, _ = os.ReadFile(optionsPath())
	if d := len(strings.Split(string(n), "\n")) - len(strings.Split(string(b), "\n")); d != 0 {
		t.Errorf("%d extra lines", d)
	}
	if x, _ := getOpt(string(n), "Resolution/Width"); x != "3440" {
		t.Error(x)
	}
}

const fragileWorld = `# Everyone hits harder. A small example to read and change.
[mod]
name = Fragile world
author = Somebody
version = 1.0
description = Enemies and weapons deal 50% more damage, enemies give 25% more experience.

[data MON_*.sol]
** > Base Weapon Damage *= 1.5
** > Random Weapon Damage *= 1.5
** > Attacks > * > Base damage *= 1.5
** > CStats > ExperiencePointValue > Number Value *= 1.25

[data items.items]
** > Weapon Properties > ** > Base Damage *= 1.5
`

func TestExampleMod(t *testing.T) {
	a := demoApp(t)
	_, err := a.importMod([]byte(fragileWorld))
	must(t, err)
	ms, _ := a.g.enabledMods()
	rep, _ := compile(a.g, ms)
	if len(rep.Errors)+len(rep.Warnings)+len(rep.Conflicts) > 0 || rep.Files != 6 {
		t.Errorf("%+v", rep)
	}
}

func TestInterruptedInstallAndMethods(t *testing.T) {
	a := demoApp(t)
	sol0, _ := os.ReadFile(a.g.file("SOLData.baf"))
	f0, _ := os.ReadFile(a.g.file("Fonts.baf"))
	same := func(what string) {
		t.Helper()
		s, _ := os.ReadFile(a.g.file("SOLData.baf"))
		f, _ := os.ReadFile(a.g.file("Fonts.baf"))
		if !bytes.Equal(s, sol0) || !bytes.Equal(f, f0) {
			t.Error(what + ": not the original")
		}
	}
	do(t, a, "newMod", req{Name: "x"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "1000"))
	do(t, a, "apply", req{})
	full, _ := os.ReadFile(a.g.file("SOLData.baf"))
	// power loss while writing: cut or garbled anywhere after the original data
	for _, n := range []int64{0, 100, 3000, int64(len(full)) - a.g.sol.start - 5} {
		must(t, os.WriteFile(a.g.file("SOLData.baf"), full[:a.g.sol.start+n], 0o644))
		must(t, a.open(a.g.Dir))
		if v, _, err := a.effective("MON_Grotesque.sol", hp); err != nil || v.Value != "500" {
			t.Fatalf("cut at %d: %v", n, err)
		}
		do(t, a, "apply", req{})
		if now, _ := os.ReadFile(a.g.file("SOLData.baf")); !bytes.Equal(now, full) {
			t.Errorf("cut at %d: not repaired", n)
		}
	}
	// the tool's own checksum of the original, while changed
	h, _ := a.g.solSum()
	do(t, a, "restore", req{})
	same("restore")
	if w, _ := sumFile(a.g.file("SOLData.baf")); w != h {
		t.Error("checksum of the original is wrong while changes are installed")
	}
	// switch method back and forth
	for _, on := range []bool{true, false, true} {
		do(t, a, "method", req{On: on})
		if a.state()["pending"] != true {
			t.Error("a new method must need applying")
		}
		do(t, a, "apply", req{})
		if a.g.solChanged() == on || inGame(t, a, "MON_Grotesque.sol", hp) != "1000" {
			t.Error("method ", on)
		}
	}
	// stars, and no stars
	do(t, a, "method", req{On: false})
	do(t, a, "test", req{On: true})
	b, _ := openBaf(a.g.file("Fonts.baf"))
	d, _ := b.Get(nameHash("Strings.1.dat"))
	b.Close()
	s, err := parseStrings(d)
	must(t, err)
	if s.find("37/5854").Text != "*Training Blade" {
		t.Error(s.find("37/5854").Text)
	}
	do(t, a, "baseline", req{})
	for _, f := range a.g.diagnose() {
		if f.Level == "bad" && !strings.Contains(f.Text, "Sudeki.exe") {
			t.Error(f.Text)
		}
	}
	do(t, a, "test", req{On: false})
	do(t, a, "enable", req{ID: "x", On: false})
	do(t, a, "apply", req{})
	same("nothing switched on")
}

func TestSkipLogos(t *testing.T) {
	a := demoApp(t)
	p := filepath.Join(a.g.Dir, "movies", "ClimaxLogo.bik")
	big, _ := os.ReadFile(p)
	for i := 0; i < 2; i++ { // twice in a row must be harmless
		must(t, a.g.skipLogos(true))
	}
	if !a.g.logosSkipped() || !isStub(p) || !exists(p) {
		t.Error("not skipped, or the file the game looks for is gone")
	}
	must(t, os.WriteFile(p, big, 0o644)) // Steam put it back
	if a.g.logosSkipped() {
		t.Error("a restored movie was not noticed")
	}
	must(t, a.g.skipLogos(true))
	must(t, a.g.skipLogos(false))
	if b, _ := os.ReadFile(p); !bytes.Equal(b, big) || a.g.logosSkipped() {
		t.Error("the movie is not back")
	}
	must(t, a.g.skipLogos(false))
}
