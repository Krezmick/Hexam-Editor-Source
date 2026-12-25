package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// What the window wrote goes away when the program closes, and nothing else.
func TestDropWindow(t *testing.T) {
	top := t.TempDir()
	dir := filepath.Join(top, "HexamEditor")
	in := filepath.Join(dir, "window", "Default")
	must(t, os.MkdirAll(in, 0o755))
	must(t, os.WriteFile(filepath.Join(in, "Cookies"), nil, 0o644))
	lock := filepath.Join(dir, "window", "lockfile")
	must(t, os.MkdirAll(filepath.Join(lock, "x"), 0o755)) // cannot be removed, as with an open window
	dropWindow(dir, 0, nil)
	if !exists(filepath.Join(in, "Cookies")) {
		t.Error("removed under an open window")
	}
	go func() { time.Sleep(300 * time.Millisecond); os.RemoveAll(lock) }()
	dropWindow(dir, 5*time.Second, nil)
	if exists(dir) || !exists(top) {
		t.Error("not removed")
	}
	must(t, os.MkdirAll(filepath.Join(dir, "window"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "mine.txt"), nil, 0o644))
	dropWindow(dir, 0, nil)
	if !exists(filepath.Join(dir, "mine.txt")) || exists(filepath.Join(dir, "window")) {
		t.Error("the file of somebody else")
	}
	dropWindow(top, 0, nil)
	if !exists(top) {
		t.Error("another folder")
	}
}

func TestRemovedAndReplaced(t *testing.T) {
	a := demoApp(t)
	real, err := os.ReadFile("Broken things stay.sudekimod")
	must(t, err)
	names := func() (s string) {
		for _, m := range a.g.mods() {
			s += m.Name + " " + m.Version + ";"
		}
		return
	}
	now, _ := parseMod(string(real))
	was := names()
	must(t, a.newMod(&Mod{Name: now.Name, Author: "Somebody", Version: "0.2", Needs: "memory"}))
	must(t, a.newMod(&Mod{Name: now.Name, Author: ownAuthor, Version: "0.1", Needs: "debris"})) // from an earlier package
	m, err := a.importMod(real)
	must(t, err)
	if !m.replaced {
		t.Error("not replaced")
	}
	if got := names(); got != was+now.Name+" 0.2;"+now.Name+" 2 "+now.Version+";" && got != was+now.Name+" 0.2;"+now.Name+" "+now.Version+";" {
		t.Error(got)
	}
	if !exists(a.g.forge("removed")) {
		t.Error("nothing kept while the program runs")
	}
	must(t, a.open(a.g.Dir))
	if exists(a.g.forge("removed")) {
		t.Error("still there")
	}
	do(t, a, "newMod", req{Name: "Next", Author: "Me"})
	if a.state()["author"] != "Me" {
		t.Error("author forgotten")
	}
}

// A second start shows the window of the first again, also while that is closing.
func TestStay(t *testing.T) {
	top := t.TempDir()
	t.Setenv("LOCALAPPDATA", top)
	lock := filepath.Join(windowDir(), "lockfile")
	must(t, os.MkdirAll(filepath.Join(lock, "x"), 0o755)) // as if the browser had not let go yet
	a := demoApp(t)
	asked, shown, done := make(chan struct{}, 1), make(chan bool, 9), make(chan bool)
	go func() {
		a.stay(50*time.Millisecond, 5*time.Millisecond, asked, func() { shown <- true })
		close(done)
	}()
	wait := func(what string, c chan bool) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatal(what)
		}
	}
	asked <- struct{}{} // two clicks: the window is still coming up
	time.Sleep(100 * time.Millisecond)
	if len(shown) > 0 {
		t.Error("two windows")
	}
	a.lastSeen.Store(time.Now().UnixNano())
	a.windows.Store(1)
	asked <- struct{}{} // there is one, but it could not be brought to the front
	wait("not shown", shown)
	a.lastSeen.Store(time.Now().UnixNano())
	a.windows.Store(0)
	time.Sleep(300 * time.Millisecond) // closing by now
	asked <- struct{}{}
	wait("not shown while closing", shown)
	a.mu.Lock() // it works again
	a.mu.Unlock()
	must(t, os.RemoveAll(lock))
	a.lastSeen.Store(time.Now().UnixNano())
	wait("does not end", done)
	if exists(filepath.Dir(windowDir())) {
		t.Error("the folder of the window stays")
	}
}

// Two editors in one browser do not take each other's cookie.
func TestCookies(t *testing.T) {
	a, b := &App{host: "127.0.0.1:5000"}, &App{host: "127.0.0.1:5001"}
	if a.cookieName() == b.cookieName() {
		t.Error(a.cookieName())
	}
}
