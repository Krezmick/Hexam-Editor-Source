package main

// Skipping the logo movies without changing the program. The game reads the
// first 44 bytes of a movie before it plays it, and moves on when there are
// fewer. The files must still exist: the game looks for ClimaxLogo.bik to
// find its data. So the movies are moved to the backup folder and tiny files
// take their place.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var logoMovies = []string{"Publisher.bik", "ClimaxLogo.bik", "TWIMTBP.bik"}

var movieName = regexp.MustCompile(`\x00([A-Za-z0-9_ -]{2,40}\.[Bb][Ii][Kk])\x00`)

// logos are the movies the program itself names. Every publisher put its own
// in front of the game.
func (g *Game) logos() []string {
	out := append([]string{}, logoMovies...)
	b, err := os.ReadFile(g.file(exeName))
	if err != nil {
		return out
	}
	for at := 0; ; {
		m := movieName.FindSubmatchIndex(b[at:])
		if m == nil {
			return out
		}
		n := string(b[at+m[2] : at+m[3]])
		at += m[3]
		have := false
		for _, o := range out {
			have = have || strings.EqualFold(o, n)
		}
		if !have {
			out = append(out, n)
		}
	}
}

const movieHeader = 44

func (g *Game) movie(n string) string { return findFold(findFold(g.Dir, "movies"), n) }

func isStub(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Size() < movieHeader
}

func (g *Game) logosSkipped() bool {
	n := 0
	for _, m := range g.logos() {
		p := g.movie(m)
		if isStub(p) {
			n++
		} else if exists(p) {
			return false
		}
	}
	return n > 0
}

func (g *Game) skipLogos(on bool) error {
	found := false
	for _, m := range g.logos() {
		p, b := g.movie(m), g.backup(m)
		switch {
		case on && exists(p) && !isStub(p):
			found = true
			if err := os.Rename(p, b); err != nil {
				return fmt.Errorf("could not move %s. Close the game and try again (%v)", m, err)
			}
			if err := os.WriteFile(p, []byte("skipped by Hexam Editor"), 0o644); err != nil {
				os.Rename(b, p)
				return err
			}
		case on && isStub(p):
			found = true
		case !on && isStub(p):
			if !exists(b) {
				return fmt.Errorf("the original %s is missing from SudekiMods/backup. %s", m, restoreHint(g.Dir))
			}
			if err := os.Rename(b, p); err != nil {
				return fmt.Errorf("could not put back %s: %v", m, err)
			}
		}
	}
	if on && !found {
		return errors.New("the logo movies are not in " + filepath.Join(g.Dir, "movies"))
	}
	return nil
}
