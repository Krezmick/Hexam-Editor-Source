package main

import (
	"os"
	"strings"
	"testing"
)

func TestHud(t *testing.T) {
	a, _ := scriptApp(t)
	at, file := a.g.file(runtimeName), a.g.forge("runtime", "hud.txt")
	do(t, a, "setHud", req{Hud: Hud{Size: 100}})
	if exists(at) || exists(file) {
		t.Fatal("the original needs nothing")
	}
	do(t, a, "setHud", req{Hud: Hud{Size: 80, Key: 0x2d}})
	if b, _ := os.ReadFile(file); !strings.HasPrefix(string(b), "80\r\n45\r\n0\r\n") || !exists(at) {
		t.Fatalf("%q", b)
	}
	do(t, a, "apply", req{}) // no mod needs the layer
	do(t, a, "setDebug", req{Value: debugLog})
	do(t, a, "setDebug", req{Value: ""})
	if !exists(at) || !exists(file) {
		t.Fatal("gone after something else")
	}
	do(t, a, "runtime", req{On: false})
	do(t, a, "apply", req{})
	if exists(at) || exists(file) {
		t.Fatal("still there though the layer is off")
	}
	do(t, a, "runtime", req{On: true})
	do(t, a, "apply", req{})
	if !exists(at) || !exists(file) {
		t.Fatal("not back")
	}
	do(t, a, "setHud", req{Hud: Hud{}})
	if exists(at) || exists(file) {
		t.Fatal("not removed")
	}
	do(t, a, "setHud", req{Hud: Hud{Key: 0x48}})
	do(t, a, "restore", req{})
	if exists(at) || exists(file) || a.g.st.Hud.on() {
		t.Fatal("restoring leaves it")
	}
	os.WriteFile(at, []byte("ReShade"), 0o644)
	if err := a.g.setHud(Hud{Size: 80}); err == nil || a.g.st.Hud.on() {
		t.Fatal("another program's file")
	}
	if a.g.setHud(Hud{Size: 7}) == nil || a.g.setHud(Hud{Key: 1}) == nil {
		t.Fatal("nonsense was taken")
	}
}
