package main

// Follows a change from the mod to the running game and reports where the
// chain breaks.

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Finding struct {
	Level string `json:"level"` // ok, note, bad
	Text  string `json:"text"`
}

// asGame reads a file the way the game does: Fonts.baf, then SOLData.baf.
func (g *Game) asGame() (get func(h uint32) ([]byte, string), done func(), err error) {
	var bs []*Baf
	done = func() {
		for _, b := range bs {
			b.Close()
		}
	}
	for _, n := range []string{"Fonts.baf", solName} {
		b, e := openBaf(g.file(n))
		if e != nil {
			done()
			return nil, nil, e
		}
		bs = append(bs, b)
	}
	return func(h uint32) ([]byte, string) {
		for _, b := range bs {
			if b.Has(h) {
				d, _ := b.Get(h)
				return d, baseName(b.Path)
			}
		}
		return nil, ""
	}, done, nil
}

func (g *Game) diagnose() []Finding {
	var out []Finding
	say := func(l, f string, a ...any) { out = append(out, Finding{l, fmt.Sprintf(f, a...)}) }
	say("note", "Hexam Editor %s, %s", version+edition, time.Now().Format("2006-01-02 15:04"))
	say("note", "Game folder: %s", g.Dir)

	on := 0
	for _, m := range g.mods() {
		switch {
		case m.Error != "":
			say("bad", "The mod %s cannot be read: %s", m.ID, m.Error)
		case m.Enabled:
			on++
			say("note", "Mod in use: %s, %d changes", m.Name, m.Changes)
		default:
			say("note", "Mod switched off: %s", m.Name)
		}
	}
	if on == 0 && !g.st.Testing {
		say("bad", "No mod is switched on, so there is nothing to put into the game. Tick one on the Mods page.")
	}

	rep, want, err := g.wanted()
	var changed map[uint32][]byte
	if err != nil {
		say("bad", "%v", err)
		if rep != nil {
			for i, e := range rep.Errors {
				if i < 10 {
					say("bad", "%s: %s: %s", e.Mod, e.Where, e.Message)
				}
			}
		}
	} else {
		changed = want
		switch {
		case g.st.Applied == "unfinished":
			say("bad", "The last time changes were applied, it did not finish. Apply again.")
		case g.replaced():
			say("bad", "The game's files were replaced after the last time changes were applied, for example by Steam. Apply again.")
		case g.fingerprint() != g.st.Applied:
			say("bad", "There are changes that are not in the game yet. Press Apply to game.")
		}
		if n := len(rep.sounds); n > 0 {
			ok := 0
			for k := range rep.sounds {
				if b := g.soundBank(k); b != nil && g.st.Written[b.Rel] != "" {
					if s, err := quickSum(g.file(b.Rel)); err == nil && s == g.st.Written[b.Rel] {
						ok++
					}
				}
			}
			if ok == n {
				say("ok", "%d changed sounds are in place, in %d sound files", rep.Sounds, n)
			} else {
				say("bad", "%d of %d changed sound files are not in the game's sound folder", n-ok, n)
			}
		}
		get, done, err := g.asGame()
		if err != nil {
			say("bad", "The game's archives cannot be read: %v", err)
		} else {
			good, bad := map[string]int{}, 0
			for h, w := range want {
				if d, from := get(h); bytes.Equal(d, w) {
					good[from]++
				} else {
					bad++
				}
			}
			done()
			for f, n := range good {
				say("ok", "%d changed files are in place in %s, read back in the game's own order", n, f)
			}
			if bad > 0 {
				say("bad", "%d changed files are not in the game's archives", bad)
			}
		}
	}

	for _, n := range []string{solName, "Fonts.baf", "controller.baf", exeName} {
		if st, err := os.Stat(g.file(n)); err == nil {
			say("note", "%s: %d bytes, changed on disk %s", n, st.Size(), st.ModTime().Format("2006-01-02 15:04"))
		} else if n != "controller.baf" {
			say("bad", "%s is missing from the game folder", n)
		}
	}
	switch n := len(g.foreign[solName]) + len(g.foreign[fontsName]); {
	case g.baseState() != "ok":
		say("bad", "There is no original to compare mods with, because SOLData.baf is already modified. Choose an original at the top of the window. %s.", restoreHint(g.Dir))
	case n > 0:
		say("note", "%d files in the game's archives were changed by others. Mods are compared with the kept original instead.", n)
	case g.other():
		say("note", "This is not the data of the Steam and GOG versions. The data of your own edition are kept as the original.")
	default:
		say("ok", "The game's archives are original, apart from your mods")
	}
	if s, err := quickSum(g.file(exeName)); err == nil {
		if k, ok := knownSums[s]; ok {
			say("note", "Game program: original, %s", k)
		} else if s == g.st.Written[exeName] {
			say("ok", "Game program: changed as chosen on the Launcher page")
		} else {
			say("note", "Game program: not a version this tool knows")
		}
	}

	if len(g.st.Patches) > 0 {
		var on []string
		for _, p := range patches {
			if v := g.st.Patches[p.ID]; v != "" {
				on = append(on, p.Name)
			}
		}
		say("note", "Chosen for the game program: %s", strings.Join(on, ", "))
		if s, err := quickSum(g.file(exeName)); err == nil && s != g.st.Written[exeName] {
			say("bad", "Sudeki.exe is not the version this tool made, so those choices have no effect. Change any setting on the Launcher page to install it again.")
		}
	}
	if g.logosSkipped() {
		if g.st.Patches["intro"] != "" {
			say("ok", "The intro videos are skipped")
		} else {
			say("bad", "The logo movies are skipped, but the opening movie and the one of a new game are not. On the Launcher page, tick Skip intro videos, if this version of the game program allows it.")
		}
	}

	if l := g.scriptsWritten(); len(l) > 0 {
		if s, err := quickSum(g.file(l[0])); err != nil || s != g.st.Written[l[0]] {
			say("bad", "%s was replaced after it was applied, so changed script functions have no effect. Press Apply to game again.", scriptName)
		} else {
			say("ok", "Changed script functions are in %s", scriptName)
		}
	}
	switch r := g.runtimeState(); {
	case r["foreign"] == true:
		say("note", "Another program's d3d9.dll is in the game folder, so the runtime layer is not used and shaders do not run. Textures are replaced in the archives only.")
	case r["installed"] == true && r["ran"] == nil:
		say("note", "The runtime layer for textures and shaders is in place. The game has not run with it yet.")
	case r["installed"] == true:
		say("ok", "The runtime layer ran at %s: %d textures replaced, shaders in use: %s", r["ran"], r["textures"], strings.Join(r["ready"].([]string), ", "))
		for _, e := range r["errors"].([]string) {
			say("bad", "Shader error: %s", e)
		}
	}

	// Any other archive could hold its own copy of a changed file.
	known := map[string]bool{"soldata.baf": true, "fonts.baf": true, "controller.baf": true}
	filepath.WalkDir(g.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.EqualFold(d.Name(), homeDir) || strings.EqualFold(d.Name(), oldHomeDir) || strings.Count(strings.TrimPrefix(p, g.Dir), string(filepath.Separator)) > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(p), ".baf") && !(filepath.Dir(p) == g.Dir && known[strings.ToLower(d.Name())]) {
			n := 0
			if b, err := openBaf(p); err == nil {
				for h := range changed {
					if b.Has(h) {
						n++
					}
				}
				b.Close()
			}
			say("note", "Another archive: %s, holds %d of the changed files", strings.TrimPrefix(p, g.Dir), n)
		}
		return nil
	})
	if exists(findFold(g.Dir, "SudekiFix")) {
		say("note", "SudekiFix is installed. It can make the game read its own copy of the archives.")
	}
	for _, p := range shadowCopies(g.Dir) {
		say("bad", "Windows keeps a private copy that an old program may read instead: %s", p)
	}
	for _, d := range findGames() {
		if a, e1 := os.Stat(d); e1 == nil {
			if b, e2 := os.Stat(g.Dir); e2 == nil && !os.SameFile(a, b) {
				say("bad", "Sudeki is also installed in %s. If you start that one, it does not have these changes.", d)
			}
		}
	}
	run := runningGames()
	for _, r := range run {
		a, e1 := os.Stat(filepath.Dir(r.path))
		b, e2 := os.Stat(g.Dir)
		if e1 == nil && e2 == nil && os.SameFile(a, b) {
			say("ok", "The running game is the one in this folder")
			if t, err := time.ParseInLocation("2006-01-02 15:04", g.st.AppliedAt, time.Local); err == nil && !r.start.IsZero() && r.start.Before(t) {
				say("bad", "The game was started before the changes were applied. Restart it.")
			}
		} else {
			say("bad", "The running game is a different copy: %s", r.path)
		}
	}
	if len(run) == 0 {
		say("note", "The game is not running. Start it the way you usually do and check again to see which copy runs.")
	}
	if st, err := os.Stat(optionsPath()); err == nil {
		say("note", "Game settings: %s, changed %s", optionsPath(), st.ModTime().Format("2006-01-02 15:04"))
	} else {
		say("note", "Game settings have not been saved yet: %s", optionsPath())
	}
	saves, _ := os.ReadDir(filepath.Join(filepath.Dir(optionsPath()), "Save"))
	if len(saves) > 0 {
		say("note", "There are saved games. They bring their own stored copy of characters, such as health and level, so test those with a new game.")
	}
	return out
}

type running struct {
	path  string
	start time.Time
}
