package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLevelArgs(t *testing.T) {
	for _, c := range []struct {
		id, want string
		who      []string
		bad      bool
	}{
		{"", "", nil, false},
		{devRoom, "-Level testroom -DT 1 -Cluster Default_Cluster -Tal 1 -Elco 1", []string{"Elco", "Tal", "Nobody"}, false},
		{devRoom, "", nil, true},
		{"Outpost", "-Level Outpost", []string{"Tal"}, false},
		{"Outpost -DT 1", "", nil, true},
	} {
		a, err := levelArgs(c.id, c.who)
		if strings.Join(a, " ") != c.want || (err != nil) != c.bad {
			t.Errorf("%s: %v %v", c.id, a, err)
		}
	}
}

const crashSample = "time: 2026-12-23 03:40:12\r\nerror: c0000005 at Sudeki.exe+7922\r\naccess: reading 00000010\r\nrunning for: 61 seconds, 900 pictures\r\nlevel: none\r\nloading: Outpost\r\nmemory: 90 of 2047 MB of address space free\r\ncalls:\r\n  Sudeki.exe+7922\r\n  KERNEL32.DLL+1234\r\nmods:\r\n  Hard mode 1.0\r\nend\r\n"

func TestCrashReports(t *testing.T) {
	a := demoApp(t)
	g := a.g
	dll := g.file(runtimeName)
	do(t, a, "newMod", req{Name: "Hard mode"})
	if _, err := a.post("setDebug", &req{Value: "other"}); err == nil {
		t.Error("took a mode that does not exist")
	}
	do(t, a, "setDebug", req{Value: debugKeys})
	if !exists(dll) || !exists(g.forge("runtime", "debug.txt")) {
		t.Fatal("the layer is not ready")
	}
	do(t, a, "apply", req{})
	if !exists(dll) || !exists(g.forge("runtime", "debug.txt")) {
		t.Error("gone after Apply")
	}
	if b, _ := os.ReadFile(g.forge("runtime", "about.txt")); !strings.Contains(string(b), "Hard mode") {
		t.Errorf("%q", b)
	}
	do(t, a, "setDebug", req{Value: debugLog})
	if !exists(dll) || exists(g.forge("runtime", "debug.txt")) {
		t.Error("the keys stayed")
	}
	os.WriteFile(g.forge("runtime", "log.txt"), []byte("debug: testroom at 1.00 2.00 3.00\r\ndebug: paused\r\n"), 0o644)
	os.WriteFile(g.forge("runtime", "crash.txt"), []byte(crashSample), 0o644)
	start := time.Now().Add(-time.Minute)
	v := do(t, a, "debug", req{}).(obj)
	cs := v["crashes"].([]Crash)
	if len(cs) != 1 || cs[0].What != "The game used memory that is not there" || len(v["places"].([]string)) != 1 || exists(g.forge("runtime", "crash.txt")) {
		t.Fatalf("%+v", v)
	}
	text := do(t, a, "crash", req{ID: cs[0].ID}).(obj)["text"].(string)
	for _, w := range []string{"loading the level Outpost", "Hardly any memory", "KERNEL32.DLL+1234"} {
		if !strings.Contains(text, w) {
			t.Errorf("%q is not in %s", w, text)
		}
	}
	// The end of the same game brings no second report, a normal end none, and
	// a crash that only its code shows does.
	g.ended(start, 0xc0000005, nil)
	g.ended(time.Now().Add(time.Second), 0, nil)
	g.ended(time.Now().Add(time.Second), 0xffffffff, nil)
	if n := len(g.crashes()); n != 1 {
		t.Errorf("%d reports", n)
	}
	time.Sleep(1100 * time.Millisecond)
	g.ended(time.Now(), 0xc0000409, []string{"-Level", "Outpost"})
	if cs = g.crashes(); len(cs) != 2 || !strings.Contains(cs[0].What, "damaged") {
		t.Errorf("%+v", cs)
	}
	for _, id := range []string{"../state.json", "crash 2026-12-23 03-40-12.txt/../../state.json", ""} {
		if _, err := a.post("crash", &req{ID: id}); err == nil {
			t.Error("read", id)
		}
	}
	do(t, a, "dropCrashes", req{})
	do(t, a, "setDebug", req{Value: ""})
	if len(g.crashes()) != 0 || exists(dll) {
		t.Error("not cleaned up")
	}
	// A layer that mods need stays when the log is switched off.
	do(t, a, "putShader", req{Name: "Half", Src: testShader})
	do(t, a, "setDebug", req{Value: debugLog})
	do(t, a, "apply", req{})
	do(t, a, "setDebug", req{Value: ""})
	if !exists(dll) {
		t.Error("the shaders lost their layer")
	}
	do(t, a, "setDebug", req{Value: debugKeys})
	do(t, a, "restore", req{})
	if exists(dll) || exists(g.forge("runtime", "debug.txt")) || g.st.Debug != "" {
		t.Error("still there after restoring")
	}
	os.WriteFile(dll, []byte("ReShade"), 0o644)
	if _, err := a.post("setDebug", &req{Value: debugLog}); err == nil {
		t.Error("did not see the other program's file")
	}
}

func TestNamesOfTheProgram(t *testing.T) {
	exe := os.Getenv("SUDEKI_EXE")
	if exe == "" {
		t.Skip()
	}
	x, err := readExports(filepath.Clean(exe))
	must(t, err)
	for a, want := range map[uint32]string{0x505400 - 0x400000: "DoOneLevelTest", 0x4062d0 - 0x400000: "CWorld::SwitchMainZone", 0x406a30 - 0x400000: "", 0x4a29d0 - 0x400000: ""} {
		if n := x.of(a); n != want {
			t.Errorf("%x: %q", a, n)
		}
	}
	out := nameCalls("calls:\n  Sudeki.exe+105400\n  KERNEL32.DLL+5\n", exe)
	if !strings.Contains(out, "+105400  in DoOneLevelTest\n") {
		t.Error(out)
	}
}
