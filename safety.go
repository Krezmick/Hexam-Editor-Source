package main

// What a mod may not do, and what one should know about it before it is used.
// Mods come from strangers. Most of them only set values, and those cannot do
// harm. Three things need more trust, see risks.

import (
	"embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

//go:embed *.sudekimod *.sudekipack
var shippedFS embed.FS

// identity tells mods apart by all that they do and all that they say.
func (m *Mod) identity() string {
	return strings.Join([]string{m.content(), m.Name, m.Author, m.Version, m.Description, m.Link, strings.Join(needs(m), " ")}, "\x00")
}

// shipped has the mods that come with this program, by identity and by content.
var shipped = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	es, _ := shippedFS.ReadDir(".")
	for _, e := range es {
		if b, err := shippedFS.ReadFile(e.Name()); err == nil {
			if m, err := decodeMod(b); err == nil {
				out[m.identity()], out[m.content()] = true, true
			}
		}
	}
	return out
})

// genuine tells whether a mod is one of those that come with this program. The
// name of the author says nothing, as anybody can write it.
func (m *Mod) genuine() bool { return shipped()[m.identity()] }

// posing tells whether a mod says it is by this program, and is not.
func (m *Mod) posing() bool {
	return !m.genuine() && slug(m.Author) == slug(ownAuthor)
}

// risks says what in a mod can do more than set values.
func (g *Game) risks(m *Mod) []string {
	if shipped()[m.content()] {
		return nil
	}
	scripts, whole, launcher := 0, 0, false
	for _, s := range m.Sections {
		if s.Kind != "script" && s.Kind != "file" && s.Kind != "xml" {
			continue
		}
		loose := isLoose(s.Target)
		if hs, err := g.glob(s.Target); err == nil {
			loose = loose || slices.ContainsFunc(hs, func(h uint32) bool { return g.loose[h] != "" })
		}
		launcher = launcher || loose
		for _, o := range s.Ops {
			switch {
			case o.note:
			case s.Kind == "script":
				scripts++
			case s.Kind == "file" && !loose && !isPicture(m.Files[o.Val]): // a picture is drawn anew in the format of the game
				whole++
			}
		}
	}
	var out []string
	if scripts > 0 {
		out = append(out, count(scripts, "script function")+", which can do in the game whatever the game itself can, also to your progress")
	}
	if whole > 0 {
		out = append(out, count(whole, "whole game file")+", which this program cannot look into")
	}
	if launcher {
		out = append(out, "changes to the original launcher")
	}
	return out
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// The launcher starts whatever program its settings name, so no mod may touch
// that. The files are compared as text, as the launcher may read what is no
// proper XML in another way than this program does.
var (
	errStarts  = errors.New("a mod may not change which program the launcher starts")
	startsWord = regexp.MustCompile(`(?i)gameexecutable`)
	startsWhat = regexp.MustCompile(`(?i)gameexecutable\s*=\s*("[^"]*"|'[^']*')`)
	ownWords   = regexp.MustCompile(`(?i)<!\s*(doctype|entity)`)
	xmlFirst   = regexp.MustCompile(`(?is)<\?xml.*?\?>`) // may name another alphabet
)

func launcherSafe(orig, now []byte) error {
	a, _ := decodeText(orig)
	b, _ := decodeText(now)
	x, y := startsWhat.FindAllStringSubmatch(a, -1), startsWhat.FindAllStringSubmatch(b, -1)
	same := slices.EqualFunc(x, y, func(p, q []string) bool { return p[1] == q[1] })
	if !same || len(startsWord.FindAllString(b, -1)) != len(startsWord.FindAllString(a, -1)) {
		return errStarts
	}
	if len(ownWords.FindAllString(b, -1)) > len(ownWords.FindAllString(a, -1)) || strings.Count(b, "\x00") > strings.Count(a, "\x00") || !slices.Equal(xmlFirst.FindAllString(a, -1), xmlFirst.FindAllString(b, -1)) {
		return errors.New("this is not a plain settings file of the launcher")
	}
	if _, err := xmlSpots(b); err != nil {
		if _, odd := xmlSpots(a); odd == nil {
			return err
		}
	}
	return nil
}
