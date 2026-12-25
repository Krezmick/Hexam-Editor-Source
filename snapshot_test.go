package main

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Records real answers of the program, to look at the interface offline.
func TestSnapshot(t *testing.T) {
	out := os.Getenv("SNAPSHOT")
	if out == "" {
		t.Skip()
	}
	a := demoApp(t)
	a.token, a.host = "s", "127.0.0.1:1"
	h := a.handler()
	rec := map[string]json.RawMessage{}
	ask := func(method, name, body string) {
		r := httptest.NewRequest(method, "/api/"+name, strings.NewReader(body))
		r.Host = a.host
		r.AddCookie(&http.Cookie{Name: "forge1", Value: "s"})
		r.Header.Set("X-Forge", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Errorf("%s %s: %s", name, body, w.Body)
		}
		rec[name+"|"+body] = json.RawMessage(w.Body.Bytes())
	}
	do(t, a, "newMod", req{Name: "Tougher Grotesques", Author: "Krezmick"})
	must(t, a.setValue("MON_Grotesque.sol", hp, "1200"))
	do(t, a, "tweak", req{Tweak: tweak{Name: "Hard mode", EnemyHP: 1.5, EnemyDamage: 1.25, XP: 1, WeaponDamage: 1, Prices: 1.5, PlayerHealth: 1, Bosses: true}})
	must(t, a.setValue(itemsFile, "CItemManager > Item 001 > Weapon Properties > Damage Types > Base Damage", "44"))
	must(t, a.setValue(itemsFile, "CItemManager > Item 001 > Weapon Properties > Damage Types > Firing Rate", "High"))
	must(t, a.setValue("Strings.1.dat", "37/5856", "Kazel's Sabre"))
	must(t, a.setValue("MON_Grotesque.sol", hp, "900"))
	must(t, a.setValue("MON_Grotesque.sol", "Group > CCombat > Treasure > Treasure > Treasure Items > Element0 > Item ID", "1"))
	_, err := a.importMod([]byte("[mod]\nname = Tal Ultimate Weap replaced\n[data items.items]\nCItemManager > Item 000 > Weapon Properties > Damage Types > Base Damage = 90\nCItemManager > Item 001 > Weapon Properties > Damage Types > Base Damage = 75\n[text Strings.1.dat]\n37/5857 = \"Another name\"\n"))
	must(t, err)
	d, _ := a.texture("GROTESQUE.sqx", true, false)
	os.WriteFile(filepath.Join(out, "tex.png"), d, 0o644)
	do(t, a, "putShader", req{Name: "Colours", Src: presets()[1].Src})
	do(t, a, "putShader", req{Name: "Bloom", Src: presets()[3].Src})
	do(t, a, "apply", req{})
	os.WriteFile(filepath.Join(a.g.Dir, homeDir, "runtime", "log.txt"), []byte("reading effects\neffect ready: Colours\neffect error in Bloom: (7): error X3004: undeclared identifier 'Radus'\n"), 0o644)
	o, _ := a.g.entry(nameHash("SFE_OPTION1.SQX"))
	sq, _ := openSqx(o)
	var sb []byte
	for _, v := range []uint32{sq.key().A, sq.key().B, sq.key().Size, 0} {
		sb = binary.LittleEndian.AppendUint32(sb, v)
	}
	os.WriteFile(filepath.Join(a.g.Dir, homeDir, "runtime", "seen.bin"), sb, 0o644)
	ask("POST", "shaders", `{}`)
	ask("POST", "seen", `{}`)
	ask("GET", "state", "")
	for _, c := range []string{"items|", "items|Rune slots", "enemies|", "enemies|Behaviour", "enemies|Immune to", "attacks|", "loot|", "characters|", "levels|", "abilities|"} {
		k, v, _ := strings.Cut(c, "|")
		ask("POST", "table", `{"Cat":"`+k+`","Set":"`+v+`"}`)
	}
	ask("POST", "check", `{}`)
	ask("POST", "quickFix", `{}`)
	do(t, a, "choices", req{})
	ask("POST", "view", `{"Entry":"items.items","Under":"CItemManager > Item 001"}`)
	ask("POST", "view", `{"Entry":"CombatGlobals.dat","Under":""}`)
	ask("POST", "view", `{"Entry":"MON_Grotesque.sol","Under":""}`)
	textsPerPage = 4
	ask("POST", "texts", `{"Entry":"Strings.1.dat","Q":"","On":false,"Mine":false,"N":1}`)
	ask("POST", "texts", `{"Entry":"Strings.1.dat","Q":"","On":false,"Mine":false,"N":2}`)
	textsPerPage = 100
	if top := os.Getenv("SUDEKI_LAUNCHER"); top != "" {
		b, _ := os.ReadFile(filepath.Join(top, "LauncherConfig.xml"))
		os.WriteFile(filepath.Join(a.g.Dir, "LauncherData", "LauncherConfig.xml"), b, 0o644)
		a.g.nameEntries()
		a.g.trees = nil
		src := do(t, a, "xml", req{Name: "LauncherData/LauncherConfig.xml"}).(obj)["src"].(string)
		do(t, a, "putXml", req{Name: "LauncherData/LauncherConfig.xml", Src: strings.Replace(src, `y="10"`, `y="24"`, 1)})
	}
	ask("POST", "files", `{"Q":"","Cat":"xml","Path":""}`)
	ask("POST", "files", `{"Q":"","Cat":"files","Path":"xml"}`)
	ask("POST", "xml", `{"Name":"LauncherData/LauncherConfig.xml"}`)
	ask("POST", "xml", `{"Name":"SMAP_Void.xml"}`)
	ask("POST", "theme", `{"On":true}`)
	if p, _, _ := strings.Cut(os.Getenv("SUDEKI_GEX"), ":"); p != "" {
		b, err := os.ReadFile(p)
		must(t, err)
		os.MkdirAll(filepath.Join(a.g.Dir, "data"), 0o755)
		must(t, os.WriteFile(filepath.Join(a.g.Dir, "data", scriptName), b, 0o644))
		ask("POST", "scripts", `{"Q":"kilk","Cat":"","On":false}`)
		ask("POST", "script", `{"Name":"NPC_Kilk_TalkingT2b|PP"}`)
		v, err := a.scriptView("NPC_Kilk_TalkingT2b|PP")
		must(t, err)
		src := strings.Replace(v.(obj)["original"].(string), "Chat == 1", "Chat != 2", 1)
		do(t, a, "putScript", req{Name: "NPC_Kilk_TalkingT2b|PP", Src: src})
		ask("POST", "scripts", `{"Q":"","Cat":"","On":false}`)
		ask("POST", "scripts", `{"Q":"IsCameraPlaying","Cat":"","On":true}`)
		ask("POST", "scripts", `{"Q":"say","Cat":"program","On":false}`)
		ask("POST", "script", `{"Name":"NPC_Kilk_TalkingT2b|PP"} `)
		ask("POST", "script", `{"Name":"Say|PPNB"}`)
		ask("POST", "checkScript", `{"Name":"NPC_Kilk_TalkingT2b|PP","Src":"void A()\n{\n  Shout();\n}"}`)
	}
	ask("POST", "files", `{"Q":"","Cat":"texture","Path":""}`)
	ask("POST", "diagnose", `{}`)
	ask("POST", "engine", `{}`)
	do(t, a, "setDebug", req{Value: debugKeys})
	os.WriteFile(a.g.forge("runtime", "crash.txt"), []byte(crashSample), 0o644)
	ask("POST", "debug", `{}`)
	ask("POST", "crash", `{"ID":"`+a.g.crashes()[0].ID+`"}`)
	ask("POST", "source", `{"ID":"hard-mode"}`)
	sp := putDemoSave(t)
	must(t, a.writeSave(sp, sumOf(t, sp), &saveEdit{Money: "1006"}))
	ask("POST", "saves", `{}`)
	jp, _ := json.Marshal(sp)
	ask("POST", "openSave", `{"Path":`+string(jp)+`}`)
	if real := os.Getenv("SUDEKI_SOUND"); real != "" {
		must(t, os.CopyFS(filepath.Join(a.g.Dir, "sound"), os.DirFS(real)))
	} else {
		putDemoSounds(t, a.g.Dir)
	}
	a.g.banks = nil
	must(t, a.putSound("kazel.xwb", 5, tone(1, 44100, 60000, 300).wav()))
	ask("POST", "sounds", `{"Q":"","Path":""}`)
	ask("POST", "sounds", `{"Q":"","Path":"+speech"}`)
	ask("POST", "soundList", `{"Entry":"Speech/speech_kazel.xwb"}`)
	// All the names of the real game, with made-up contents.
	many := map[uint32][]byte{}
	for h := range knownNames {
		if !a.g.has(h) {
			many[h] = []byte("x")
		}
	}
	p := filepath.Join(t.TempDir(), "many.baf")
	f, _ := os.Create(p)
	must(t, writeBaf(f, a.g.sol, many, false))
	f.Close()
	b, _ := os.ReadFile(p)
	must(t, os.WriteFile(a.g.file(solName), b, 0o644))
	for _, x := range []string{"", "sqx", "sqx/sui", "sqx/sui/monster", "sol"} {
		ask("POST", "files", `{"Q":"","Cat":"files","Path":"`+x+`"}`)
	}
	ask("POST", "files", `{"Q":"","Cat":"level","Path":""}`)
	ask("POST", "importMod", "[mod]\nname = Tal Merged\n[data MON_Grotesque.sol]\n"+hp+" = 7\n")
	c, _ := os.ReadFile(a.g.modPath("tal-merged"))
	os.WriteFile(filepath.Join(a.g.modDir(), "tal-merged-2.sudekimod"), c, 0o644)
	_, err = a.importMod([]byte("[mod]\nname = Glass cannon\nauthor = Mira\n[data MON_Grotesque.sol]\n" + hp + " = 250\n[data items.items]\nCItemManager > Item 001 > Weapon Properties > Damage Types > Base Damage = 90\n[text Strings.1.dat]\n37/5856 = \"Glass Sabre\"\n[data MON_*.sol]\n** > Base Weapon Damage *= 2\n"))
	must(t, err)
	a.g.follow()
	a.g.st.Base = Base{Stamp: a.g.stamp.String(), None: true}
	ask("GET", "state", "")
	ask("POST", "check", `{}`)
	var ids []string
	for _, m := range a.g.mods() {
		if m.Enabled {
			ids = append(ids, m.ID)
		}
	}
	l, _ := json.Marshal(ids)
	ask("POST", "mergeCheck", `{"Order":`+string(l)+`,"Values":{}}`)
	b, _ = json.Marshal(rec)
	os.WriteFile(filepath.Join(out, "rec.json"), b, 0o644)
}
