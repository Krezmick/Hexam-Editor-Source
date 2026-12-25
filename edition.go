package main

// The editions of the game. Values and texts are found by their names, and
// places in the program by their code, so nothing depends on fixed positions.
// What differs is which data count as the original: Steam and GOG share one
// SOLData.baf, whose checksum is known. A disc or another language edition can
// have its own. Then the data in the game folder are the original, unless they
// look like the known ones with changes in them.

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed data/layout.txt
var layoutText string

// ruleBase goes up when the decision below changes, so it is made again.
const ruleBase = 1

func (g *Game) edition() string {
	if p, err := g.original(exeName); err == nil {
		if s, err := quickSum(p); err == nil {
			switch k := knownSums[s]; {
			case strings.Contains(k, "Steam"):
				return "Steam"
			case strings.Contains(k, "GOG"):
				return "GOG"
			}
		}
	}
	return shopOf(g.Dir)
}

func shopOf(dir string) string {
	if steamAppID(dir) != "" {
		return "Steam"
	}
	if l, _ := filepath.Glob(filepath.Join(dir, "goggame-*.info")); len(l) > 0 {
		return "GOG"
	}
	return ""
}

// other tells that the kept original is not the one of Steam and GOG.
func (g *Game) other() bool { return g.van != nil && g.st.Base.Unsure }

// knownLayout tells a changed copy of the known SOLData.baf from another
// edition by the distances between some of its files. Changing one file moves
// those behind it, but not against each other.
func knownLayout(b *Baf) bool {
	at := map[uint32]int64{}
	for _, r := range b.Recs {
		at[r.Hash] = int64(r.Off)
	}
	same, all := 0, 0
	var off, was, there, before int64
	var h uint32
	ok := false
	for _, l := range strings.Split(layoutText, "\n") {
		if n, _ := fmt.Sscanf(l, "%x %x", &off, &h); n != 2 {
			continue
		}
		had := ok
		there, ok = at[h]
		if all++; ok && had && there-before == off-was {
			same++
		}
		was, before = off, there
	}
	return all > 0 && same*4 > all
}

// ownEdition says whether the data in the game folder can count as original
// although their checksum is not known.
func (g *Game) ownEdition() bool {
	if g.edition() != "" || g.sol.Marked || g.fonts.Marked || knownLayout(g.sol) {
		return false
	}
	// Tools that damage files are known; an original can be read.
	for _, n := range []string{itemsFile, "CombatGlobals.dat"} {
		if d, err := g.sol.Get(nameHash(n)); err == nil {
			if _, err := parseTagged(d); err != nil || !looksTagged(d) {
				return false
			}
		}
	}
	return true
}

// restoreHint says how to get the original files back.
func restoreHint(dir string) string {
	switch shopOf(dir) {
	case "Steam":
		return "In Steam, use \"Verify integrity of game files\""
	case "GOG":
		return "In GOG Galaxy, use \"Verify / Repair\", or install the game again"
	}
	return "Install the game again, or copy the file from an untouched installation"
}

// ------------------------------------------- finding values by comparing

// A mod notes what every value was. In another edition a text can have
// another number, and an item another place in the list. When the original
// value at the named place is not the one that was noted, these look for the
// place where it is.

func (g *Game) placeText(orig *StringBank, o *Op) (path, note string) {
	if orig == nil {
		return o.Path, ""
	}
	it := orig.find(o.Path)
	if it != nil && (o.Was == "" || it.Text == o.Was || !g.other()) {
		return o.Path, ""
	}
	found, n := "", 0
	if len([]rune(o.Was)) >= 4 {
		for _, gr := range orig.Groups {
			for _, x := range gr.Items {
				if x.Text == o.Was {
					n++
					found = fmt.Sprintf("%d/%d", gr.ID, x.ID)
				}
			}
		}
	}
	switch {
	case n == 1:
		return found, "this edition has the text under the number " + found + ", so it is changed there"
	case it == nil:
		return "", ""
	}
	return o.Path, fmt.Sprintf("the original text is %s here, but the mod was made for %s", quoteVal(it.Text, true), quoteVal(o.Was, true))
}

type newPlace struct {
	path []string
	note string
}

func (g *Game) placeData(h uint32, ops []*Op) map[*Op]newPlace {
	if !g.other() {
		return nil
	}
	b, err := g.entry(h)
	if err != nil || !looksTagged(b) {
		return nil
	}
	tree, err := parseTagged(b)
	if err != nil {
		return nil
	}
	fs := fieldsOf(tree)
	out := map[*Op]newPlace{}
	units, order := map[string][]*Op{}, []string{}
	value := func(p []string) (string, bool) {
		if l := match(fs, p); len(l) == 1 {
			return l[0].f.Value, true
		}
		return "", false
	}
	for _, o := range ops {
		if p := splitPath(o.Path); !o.note && !strings.Contains(o.Path, "*") && len(p) > 0 {
			k := p[0]
			if len(p) > 2 {
				k = joinPath(p[:2])
			}
			if units[k] == nil {
				order = append(order, k)
			}
			units[k] = append(units[k], o)
		}
	}
	for _, k := range order {
		l, wrong, noted := units[k], 0, 0
		for _, o := range l {
			v, ok := value(splitPath(o.Path))
			if !ok || o.Was != "" && v != o.Was {
				wrong++
			}
			if o.Was != "" {
				noted++
			}
		}
		if wrong == 0 {
			continue
		}
		at := splitPath(k)
		var fit []string
		if len(at) == 2 && noted >= 3 { // fewer could agree by chance
			for _, f := range fs {
				if f.Name != at[0] {
					continue
				}
				for _, kid := range f.Kids {
					ok := kid.Kind == "group" && kid.Name != at[1]
					for i := 0; ok && i < len(l); i++ {
						v, there := value(append([]string{at[0], kid.Name}, splitPath(l[i].Path)[2:]...))
						ok = there && (l[i].Was == "" || v == l[i].Was)
					}
					if ok {
						fit = append(fit, kid.Name)
					}
				}
			}
		}
		for _, o := range l {
			p := splitPath(o.Path)
			v, there := value(p)
			switch {
			case len(fit) == 1:
				out[o] = newPlace{append([]string{at[0], fit[0]}, p[2:]...), "this edition has these values in " + fit[0] + ", so they are changed there"}
			case there && o.Was != "" && v != o.Was:
				out[o] = newPlace{p, fmt.Sprintf("the original value is %s here, but the mod was made for %s", quoteVal(v, false), quoteVal(o.Was, false))}
			}
		}
	}
	return out
}

// canWrite explains the usual reason why nothing can be changed.
func canWrite(err error) error {
	if os.IsPermission(err) {
		return fmt.Errorf("Windows protects the game folder. Start Hexam Editor as administrator (right-click it), or move the game out of Program Files (%w)", err)
	}
	return fmt.Errorf("cannot write to the game folder: %w", err)
}
