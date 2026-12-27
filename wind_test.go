package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWind(t *testing.T) {
	dir := os.Getenv("SUDEKI_SOUND")
	if dir == "" {
		t.Skip()
	}
	o, err := os.ReadFile(filepath.Join(dir, "Envir_KMO.XSB"))
	must(t, err)
	a := demoApp(t)
	must(t, os.MkdirAll(filepath.Join(a.g.Dir, "sound"), 0o755))
	p := filepath.Join(a.g.Dir, "sound", "Envir_KMO.XSB")
	must(t, os.WriteFile(p, o, 0o644))
	last := 0
	for _, v := range []string{"low", "lower", "off"} {
		do(t, a, "setWind", req{Value: v})
		n, _ := os.ReadFile(p)
		c := 0
		for i := range n {
			if n[i] != o[i] {
				c++
			}
		}
		_, found, _ := calmWind(o, -2800)
		if len(n) != len(o) || c == 0 || c > 4*found || a.g.wind() != v {
			t.Fatal(v, c, found, a.g.wind())
		}
		if v == "off" && c < last {
			t.Fatal("less is changed for silence")
		}
		last = c
		t.Log(v, c, "bytes,", found, "sounds")
	}
	do(t, a, "apply", req{}) // sounds of mods do not touch it
	if n, _ := os.ReadFile(p); bytes.Equal(n, o) {
		t.Fatal("gone after applying")
	}
	do(t, a, "setWind", req{})
	if n, _ := os.ReadFile(p); !bytes.Equal(n, o) || a.g.wind() != "" {
		t.Fatal("not as before")
	}
	do(t, a, "setWind", req{Value: "low"})
	do(t, a, "restore", req{})
	if n, _ := os.ReadFile(p); !bytes.Equal(n, o) {
		t.Fatal("restoring leaves it")
	}
	if a.g.setWind("loud") == nil {
		t.Fatal("nonsense was taken")
	}
}

func TestNewerWater(t *testing.T) {
	var now Effect
	for _, p := range presets() {
		if p.Title == "Water" {
			now = p
		}
	}
	if now.newer().Src != now.Src {
		t.Fatal("the present one was changed")
	}
	if old := os.Getenv("OLD_WATER"); old != "" {
		b, err := os.ReadFile(old)
		must(t, err)
		src := strings.Replace(string(b), "Foam = 0.4;", "Foam = 0.9;", 1)
		if n := (Effect{Src: strings.ReplaceAll(src, "\n", "\r\n")}).newer(); n.Src != strings.Replace(now.Src, "Foam = 0.4;", "Foam = 0.9;", 1) {
			t.Fatal("not brought up to date")
		}
		src = strings.Replace(src, "0.16 /", "0.2 /", 1)
		if n := (Effect{Src: src}).newer(); n.Src != src {
			t.Fatal("a changed shader was replaced")
		}
	}
}

func TestNewerShadows(t *testing.T) {
	old := os.Getenv("OLD_CONTACT")
	if old == "" {
		t.Skip()
	}
	b, err := os.ReadFile(old)
	must(t, err)
	n := Effect{"My shadows", strings.Replace(string(b), "Softness = 0.5;", "Softness = 1.2;", 1)}.newer()
	for _, p := range presets() {
		if p.newer().Src != p.Src {
			t.Errorf("%s: the present one was changed", p.Title)
		}
		if p.Title == "Contact shadows" && (n.Src != strings.Replace(p.Src, "Softness = 0.5;", "Softness = 1.2;", 1) || n.Title != "My shadows") {
			t.Error("not brought up to date")
		}
	}
}

// TestNewerRays: earlier God rays and water in a mod become the present ones,
// with their own numbers.
func TestNewerRays(t *testing.T) {
	dir := os.Getenv("OLD_SHADERS")
	if dir == "" {
		t.Skip()
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.hlsl"))
	if len(files) != 11 {
		t.Fatal(files)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		must(t, err)
		number, title := "Warmth = 0.4;", "God rays"
		if strings.Contains(f, "glow") {
			number, title = "Amount = 0.35;", "Bloom"
		} else if strings.Contains(f, "real142") || strings.Contains(f, "real143") {
			number, title = "Foam = 0.4;", "Realistic water"
		} else if strings.Contains(f, "real") {
			number, title = "Foam = 0.5;", "Realistic water"
		} else if strings.Contains(f, "water") {
			number, title = "Foam = 0.4;", "Water"
		}
		other := number[:len(number)-3] + ".9;"
		if title != "God rays" {
			other = number[:strings.Index(number, "=")] + "= 0.9;"
		}
		n := Effect{"Mine", strings.Replace(string(b), number, other, 1)}.newer()
		if title == "Realistic water" && !strings.Contains(f, "142") && !strings.Contains(f, "143") {
			other = "Foam = 0.4;" // it is another shader now, with numbers of its own
		}
		for _, p := range presets() {
			if p.Title == title && (plainShader(n.Src) != plainShader(p.Src) || !strings.Contains(n.Src, other) || n.Title != "Mine") {
				t.Errorf("%s: not brought up to date", f)
			}
		}
	}
}
