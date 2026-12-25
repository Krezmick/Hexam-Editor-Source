package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The script files of the game are not part of the project:
// SUDEKI_GEX="SOLWORLDM.gex:WINSOLM.gex" go test -run Gex .
func gexFiles(t *testing.T) map[string][]byte {
	out := map[string][]byte{}
	for _, p := range strings.Split(os.Getenv("SUDEKI_GEX"), ":") {
		if b, err := os.ReadFile(p); err == nil {
			out[p] = b
		}
	}
	if len(out) == 0 {
		t.Skip("no script files")
	}
	return out
}

func TestGexRoundTrip(t *testing.T) {
	for p, b := range gexFiles(t) {
		g, err := parseGex(b)
		if err != nil {
			t.Fatal(p, err)
		}
		if !bytes.Equal(g.build(), b) {
			t.Fatal("an unchanged file comes out different")
		}
		same, shown, odd := 0, 0, map[string]int{}
		for i, f := range g.fns {
			name := g.name(f.name)
			src, err := g.source(i)
			if err != nil {
				odd["read: "+err.Error()]++
				if odd["read: "+err.Error()] < 6 {
					t.Log(name, err)
				}
				continue
			}
			shown++
			q, err := parseGel(src)
			if err == nil && q.name != name {
				t.Fatal(q.name, name)
			}
			var code []byte
			if err == nil {
				var loads bool
				code, loads, err = g.compileGel(q)
				if loads != (f.size>>31 == 1) {
					t.Error(name, "load flag")
				}
			}
			if err != nil {
				odd["compile"]++
				if odd["compile"] < 12 {
					t.Log(name, err, "\n"+src)
				}
				continue
			}
			if again, err := g.show(f, code); err != nil || again != src {
				t.Error(name, "reads differently after compiling")
			}
			if bytes.Equal(code, g.body(i)) {
				same++
			} else if odd["other"]++; odd["other"] < 6 {
				a, _ := decodeGel(code)
				b, _ := decodeGel(g.body(i))
				k := 0
				for k < len(a) && k < len(b) && a[k] == b[k] {
					k++
				}
				t.Log(name, "differs at", k, a[k:min(k+4, len(a))], b[k:min(k+4, len(b))], "\n"+src)
			}
		}
		if shown < len(g.fns)-1 || same < shown-1 || odd["compile"] > 0 {
			t.Error("not every function comes back as it was")
		}
		t.Log(p, "functions", len(g.fns), "shown", shown, "same", same, odd)
	}
}

// miniGex is a small script file with the parts of the real one.
func miniGex(t *testing.T) []byte {
	le := binary.LittleEndian
	b := []byte(gexVersion)
	put := func(v ...uint32) {
		for _, x := range v {
			b = le.AppendUint32(b, x)
		}
	}
	table := func(data []byte, count int, slots []uint32) {
		put(uint32(len(slots)), uint32(len(data)), uint32(count))
		b = append(b, data...)
		put(0x1000)
		put(slots...)
	}
	say, talk, spawn, get := gelHash("Say|PN"), gelHash("IsTalking"), gelHash("NPC__OnSpawn|P"), gelHash("GetPC|S")
	who, tal := gelHash("who"), gelHash("PC_Tal")
	var code []byte
	op := func(o byte, v ...uint32) {
		code = append(code, o)
		for _, x := range v {
			code = le.AppendUint32(code, x)
		}
	}
	op(opScope)
	op(opDec+4, who)
	op(opAssign, who)
	op(opNum, tal)
	op(opCall, get)
	op(opNum, 0x40a00000) // 5
	op(opCall, say)
	op(opPop)
	op(opCall, talk)
	op(opPop)
	op(opEndScope)
	op(opEnd)
	slots := make([]uint32, 64)
	must(t, claim(slots, spawn, 0x1000))
	put(64, 1)
	put(0x170005, spawn, 0, uint32(len(code)))
	put(0x1000)
	put(slots...)
	put(uint32(len(code)))
	b = append(b, code...)
	put(1, 0, gelHash("g_pBoss"), 1, 0) // one shared variable, a pointer
	put(0, 0)
	for _, l := range [][]string{{"PC_Tal"}, {"Say|PN", "IsTalking", "NPC__OnSpawn|P", "GetPC|S", "who", "g_pBoss"}} {
		x := &gexTexts{base: 0x1000, slots: make([]uint32, 64), text: map[uint32]string{}}
		for _, s := range l {
			_, err := x.add(s)
			must(t, err)
		}
		table(x.data, len(l), x.slots)
	}
	b = append(b, "resstrtbl\x00"...)
	put(2, 10)
	b = append(b, "\x00WALK.CAF"...)
	b = append(b, 0)
	put(0, 0, 0)
	return b
}

func scriptApp(t *testing.T) (*App, []byte) {
	a := demoApp(t)
	b := miniGex(t)
	must(t, os.MkdirAll(filepath.Join(a.g.Dir, "data"), 0o755))
	must(t, os.WriteFile(filepath.Join(a.g.Dir, "data", scriptName), b, 0o644))
	return a, b
}

const spawnName = "NPC__OnSpawn|P"

func TestScriptMod(t *testing.T) {
	a, orig := scriptApp(t)
	f := filepath.Join(a.g.Dir, "data", scriptName)
	x, err := a.g.scripts()
	must(t, err)
	src, err := x.source(0)
	must(t, err)
	if src != "void NPC__OnSpawn(pointer who)\n{\n    Say(GetPC(\"PC_Tal\"), 5);\n    IsTalking();\n}\n" {
		t.Fatal(src)
	}
	do(t, a, "newMod", req{Name: "Talk"})
	do(t, a, "putScript", req{Src: "number Lines(pointer who, bool loud)\n{\n    if (loud && who != g_pBoss) { return -2.5; }\n    return 7;\n}"})
	do(t, a, "putScript", req{Name: spawnName, Src: `void NPC__OnSpawn(pointer who)
{
    // both new: a text and a function
    pointer friend = GetPC("PC_Nobody");
    if (valid(friend)) {
        Say(friend, Lines(who, true));
        wait until (!IsTalking());
    } else {
        start NPC__OnSpawn(who);
        sleep(0.5);
    }
}`})
	do(t, a, "apply", req{})
	b, _ := os.ReadFile(f)
	g, err := parseGex(b)
	must(t, err)
	if len(g.fns) != 2 || g.lookup(gelHash("Lines|PB")) != 1 || g.texts[0].find(gelHash("PC_Nobody")) != "PC_Nobody" || g.texts[1].find(gelHash("friend")) != "friend" {
		t.Fatal("something is missing in the new file")
	}
	if s, err := g.source(0); err != nil || !strings.Contains(s, "wait until (!IsTalking());") || !strings.Contains(s, "start NPC__OnSpawn(who);") {
		t.Fatal(s, err)
	}
	if s, err := g.source(1); err != nil || !strings.Contains(s, "return -2.5;") {
		t.Fatal(s, err)
	}
	if a.g.replaced() {
		t.Fatal("our own file counts as foreign")
	}
	// The mod as a file, and back.
	m, err := a.g.loadMod(a.edit.ID)
	must(t, err)
	if d, ext, err := m.encode(); err != nil || ext != extPack || !bytes.Contains([]byte(m.text()), []byte("[script NPC__OnSpawn|P]\nfrom = scripts/npc-onspawn-p.gel")) {
		t.Fatal(m.text(), len(d), ext, err)
	}
	// A second mod with the same function is a clash; the later one counts.
	do(t, a, "newMod", req{Name: "Quiet"})
	do(t, a, "putScript", req{Name: spawnName, Src: "void NPC__OnSpawn(pointer who) { }"})
	rep, err := a.g.apply()
	must(t, err)
	if len(rep.Conflicts) != 1 || rep.Conflicts[0].Kind != "script" {
		t.Fatal(rep.Conflicts)
	}
	b, _ = os.ReadFile(f)
	g, _ = parseGex(b)
	if s, _ := g.source(0); strings.Contains(s, "Say") || len(g.fns) != 2 {
		t.Fatal(s)
	}
	both, err := a.merge([]string{"talk", "quiet"}, nil, "Both", false)
	must(t, err)
	if n := len(both.Files); n != 2 {
		t.Fatal("files in the merged mod:", n, both.text())
	}
	a.g.st.Enabled = map[string]bool{}
	_, err = a.g.apply()
	must(t, err)
	if b, _ := os.ReadFile(f); !bytes.Equal(b, orig) {
		t.Fatal("the original did not come back")
	}
	if exists(a.g.backup("data/" + scriptName)) {
		t.Fatal("the backup is still there")
	}
}

func TestScriptBackToOriginal(t *testing.T) {
	a, orig := scriptApp(t)
	do(t, a, "newMod", req{Name: "Talk"})
	x, _ := a.g.scripts()
	src, _ := x.source(0)
	do(t, a, "putScript", req{Name: spawnName, Src: "void NPC__OnSpawn(pointer who) { sleep(1); }"})
	do(t, a, "apply", req{})
	do(t, a, "putScript", req{Name: spawnName, Src: src})
	if len(a.edit.Files) != 0 || len(a.myScripts()) != 0 {
		t.Fatal("the original is no change")
	}
	do(t, a, "putScript", req{Name: spawnName, Src: "void NPC__OnSpawn(pointer who) { sleep(2); }"})
	do(t, a, "restore", req{})
	if b, _ := os.ReadFile(filepath.Join(a.g.Dir, "data", scriptName)); !bytes.Equal(b, orig) {
		t.Fatal("the original did not come back")
	}
}

func TestScriptErrors(t *testing.T) {
	a, _ := scriptApp(t)
	do(t, a, "newMod", req{Name: "Talk"})
	for src, want := range map[string]string{
		"":                                     "line 1: a function starts",
		"void F()\n{\n  Say(1);\n}":            `line 3: Say takes 2: \(pointer, number\), not 1`,
		"void F()\n{\n  Shout();\n}":           `line 3: there is no function Shout`,
		"void F(pointer p)\n{\n  Say(p, 1)\n}": `line 3: ; is missing`,
		"void F(pointer p)\n{\n  Say(p, \"x\");\n}":    `line 3: argument 2 of Say must be a number, not a string`,
		"void F()\n{\n  x = 1;\n}":                     `line 3: there is no variable x`,
		"void F()\n{\n  if (1) { }\n}":                 `line 3: a condition needs`,
		"void F()\n{\n  while (true) {\n":              `line 3: the block that opens here`,
		"void F()\n{\n  number if = 1;\n}":             `line 3: "if" is a word`,
		"void F()\n{\n  break;\n}":                     `line 3: break only works`,
		"void F()\n{\n  string s = \"Ж\";\n}":          `line 3: the game has no letter`,
		"void F()\n{\n  string s = \"abc;\n}":          `line 3: this text has no closing`,
		"void F()\n{\n  start IsTalking();\n}":         `line 3: IsTalking is part of the program`,
		"void IsTalking()\n{\n}":                       `line 1: IsTalking is part of the program`,
		"number NPC__OnSpawn(pointer p) { return 1; }": `line 1: NPC__OnSpawn.P must stay a void`,
		"void F() { }\nvoid G() { }":                   `line 2: only one function`,
		"void F() { return 1; }":                       `line 1: a void function returns nothing`,
		"void F() { /* }":                              `line 1: this comment`,
	} {
		_, err := a.checkScript("", src)
		if err == nil || !regexp.MustCompile("^"+want).MatchString(err.Error()) {
			t.Errorf("%q\n got  %v\n want %s", src, err, want)
		}
	}
	// Whatever is typed, there is an answer and no crash.
	good := "number F(pointer who, number n)\n{\n    if (n > 1 && !IsTalking()) { Say(who, -n * (2 + 3)); } else if (valid(who)) { sleep(.5); }\n    while (true) { wait; break; }\n    resource r = <WALK.CAF>; string s = \"a\\\"b\";\n    return n - 1;\n}"
	if _, err := a.checkScript("", good); err != nil {
		t.Fatal(err)
	}
	for i := range good {
		a.checkScript("", good[:i])
		a.checkScript("", good[:i]+good[i+1:])
		a.checkScript("", good[:i]+"(<.\"|:-"+good[i:])
	}
	if g, err := parseGex(miniGex(t)[:300]); err == nil || g != nil {
		t.Error("half a file was read")
	}
	b := miniGex(t)
	for i := range b { // damaged files must not crash it either
		c := append([]byte{}, b...)
		c[i] ^= 0xff
		if g, err := parseGex(c); err == nil {
			g.source(0)
		}
	}
}

// Changes and new functions in the real files.
func TestGexRealChange(t *testing.T) {
	for p, b := range gexFiles(t) {
		if len(b) < 1<<20 {
			continue
		}
		base, err := parseGex(b)
		must(t, err)
		var list []Script
		for i, f := range base.fns {
			if i%25 == 0 {
				src, err := base.source(i)
				must(t, err)
				at := strings.Index(src, "{\n") + 2
				src = src[:at] + "    sleep(0.25);\n    string forgeText = \"Hexam " + base.name(f.name) + "\";\n    Forge_New(\"x\", 1);\n" + src[at:]
				if strings.HasPrefix(src, "void") || true {
					list = append(list, Script{Name: base.name(f.name), Src: src})
				}
			}
		}
		list = append(list, Script{Name: "Forge_New|SN", Src: "void Forge_New(string s, number n)\n{\n    while (n < 5) { n = n + 1; wait; }\n    if (s == \"x\") { StartFrontEndMenu(); }\n}"})
		x, bad := buildScripts(base, list)
		if len(bad) > 0 {
			t.Fatal(bad)
		}
		out := x.build()
		must(t, checkGex(base, x, out, list))
		if !bytes.Equal(base.build(), b) {
			t.Fatal("the original in memory was changed")
		}
		g, err := parseGex(out)
		must(t, err)
		for i := range g.fns {
			if _, err := g.source(i); err != nil && base.name(base.fns[i].name) != "TetsuTSA" {
				t.Fatal(g.name(g.fns[i].name), err)
			}
		}
		t.Log(p, len(list), "changed,", len(out)-len(b), "bytes more")
	}
}
