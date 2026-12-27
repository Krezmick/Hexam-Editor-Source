package main

// Turning mods into game data: every change is checked against the original
// before anything is written.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type Issue struct {
	Mod     string `json:"mod"`
	Where   string `json:"where"`
	Message string `json:"message"`
}

type Report struct {
	Errors    []Issue                   `json:"errors"`
	Warnings  []Issue                   `json:"warnings"`
	Conflicts []*Overlap                `json:"-"` // clashes
	Combined  []*Overlap                `json:"-"` // changes that build on each other
	Agreed    []*Overlap                `json:"-"` // the same value from several mods
	Shared    []Shared                  `json:"-"` // files several mods change in different places
	Files     int                       `json:"files"`
	Values    int                       `json:"values"`
	Sounds    int                       `json:"sounds"`
	sounds    map[string]map[int][]byte // bank key, number, WAV
	spots     []*Overlap                // every place that is changed
	by        map[uint32][]string       // names of the mods that change a file
	whole     map[uint32]string         // name of the mod that replaced a file
	pics      map[uint32][]byte         // pictures for textures, as the mods bring them
	effects   []Effect
	pictures  map[string][]byte // for the shaders of swarms, by name in small letters
	scripts   []Script
	note      string // something to know after installing
}

type work struct {
	tree   []*Node
	fields []*Field
	bank   *StringBank
	xml    *xmlDoc
	raw    []byte
	moves  []motionLine    // changes of animations, which come last
	by     string          // key of the mod that replaced the whole entry
	mods   map[string]bool // every mod that changed something here
	spots  map[string]*Overlap
}

func newWork() *work { return &work{mods: map[string]bool{}, spots: map[string]*Overlap{}} }

func (w *work) spot(kind, where, path string) *Overlap {
	o := w.spots[path]
	if o == nil {
		o = &Overlap{Kind: kind, Where: where, Path: path}
		w.spots[path] = o
	}
	return o
}

// compile puts the mods together in order. Where mods clash, the later one
// wins, unless a choice was made.
func compile(g *Game, mods []*Mod) (*Report, map[uint32][]byte) {
	return compileWith(g, mods, g.st.Choices)
}

func compileWith(g *Game, mods []*Mod, choices map[string]string) (*Report, map[uint32][]byte) {
	rep := &Report{Errors: []Issue{}, Warnings: []Issue{}, Conflicts: []*Overlap{}}
	ws := map[uint32]*work{}
	fileSpots := map[uint32]*Overlap{}
	rank := map[string]int{}
	for i, m := range mods {
		rank[m.key()] = i
	}
	rep.sounds, rep.pics = map[string]map[int][]byte{}, map[uint32][]byte{}
	fxSpots := map[string]*Overlap{}
	soundSpots := map[string]*Overlap{}
	models := map[uint32][]byte{}
	sets := map[uint32]*homSet{}
	var spots []*Overlap
	names := map[string]string{}
	for _, m := range mods {
		names[m.key()] = m.Name
	}
	get := func(h uint32) *work {
		w := ws[h]
		if w == nil {
			w = newWork()
			ws[h] = w
		}
		return w
	}
	data := func(h uint32, w *work) ([]byte, error) {
		if w.raw != nil {
			return w.raw, nil
		}
		return g.entry(h)
	}
	flush := func(w *work) error { // earlier edits become the file's bytes
		if w.tree != nil {
			w.raw = buildTagged(w.tree)
		} else if w.bank != nil {
			b, err := w.bank.build()
			if err != nil {
				return err
			}
			w.raw = b
		} else if w.xml != nil {
			w.raw = w.xml.build()
		}
		return nil
	}
	for _, m := range mods {
		for _, s := range m.Sections {
			where := s.Target
			fail := func(o *Op, f string, a ...any) {
				w := where
				if o != nil && o.Path != "" && !oneFile(s.Kind) {
					w += ": " + o.Path
				}
				rep.Errors = append(rep.Errors, Issue{m.Name, w, fmt.Sprintf(f, a...)})
			}
			warn := func(o *Op, f string, a ...any) {
				rep.Warnings = append(rep.Warnings, Issue{m.Name, where + ": " + o.Path, fmt.Sprintf(f, a...)})
			}
			switch s.Kind {
			case "file":
				h, err := entryHash(s.Target)
				if err != nil {
					fail(nil, "%v", err)
					continue
				}
				if isLoose(s.Target) && !g.has(h) { // other editions have no launcher, or another one
					rep.Warnings = append(rep.Warnings, Issue{m.Name, where, "this edition of the game has no such file, so it is left out"})
					continue
				}
				for _, o := range s.Ops {
					if o.note {
						continue
					}
					d := m.Files[o.Val]
					if d == nil {
						fail(o, "the mod does not contain %s", o.Val)
						continue
					}
					if g.loose[h] != "" {
						orig, err := g.entry(h)
						if err == nil {
							err = launcherSafe(orig, d)
						}
						if err != nil {
							fail(o, "%v", err)
							continue
						}
					}
					w := get(h)
					pic := []byte(nil)
					if isPicture(d) {
						orig, err := g.entry(h)
						if err == nil {
							pic = d
							d, err = replaceSqx(orig, d, isMenuPicture(g.nameOf(h)))
						}
						if err != nil {
							fail(o, "%v", err)
							continue
						}
					}
					x := fileSpots[h]
					if x == nil {
						x = &Overlap{Kind: "file", Where: g.nameOf(h)}
						fileSpots[h] = x
						spots = append(spots, x)
					}
					for id := range w.mods { // mods that changed values in it so far
						if x.find(id) == nil {
							x.Touches = append(x.Touches, &Touch{ID: id, Mod: names[id], Op: "values", Value: "values"})
						}
					}
					sort.SliceStable(x.Touches, func(i, j int) bool { return rank[x.Touches[i].ID] < rank[x.Touches[j].ID] })
					sum := sha256.Sum256(d)
					if !x.set(m, "file", o.Val, "", hex.EncodeToString(sum[:8]), choices) {
						continue
					}
					if !g.has(h) {
						warn(o, "adds a file the original game does not have")
					}
					*w = *newWork()
					w.raw, w.by = d, m.key()
					delete(models, h)
					delete(sets, h)
					if delete(rep.pics, h); pic != nil {
						rep.pics[h] = pic
					}
					w.mods[m.key()] = true
				}
			case "model":
				h, err := entryHash(s.Target)
				if err == nil && !g.has(h) {
					err = fmt.Errorf("the game has no model named %s", s.Target)
				}
				if err != nil {
					if g.other() {
						rep.Warnings = append(rep.Warnings, Issue{m.Name, where, "this edition of the game has no such model, so it is left out"})
					} else {
						fail(nil, "%v", err)
					}
					continue
				}
				w := get(h)
				if models[h] == nil { // what the first of these sections meets
					if models[h], err = data(h, w); err != nil {
						fail(nil, "%v", err)
						continue
					}
				}
				id := "model " + g.nameOf(h)
				x := fxSpots[id]
				if x == nil {
					x = &Overlap{Kind: "model", Where: g.nameOf(h)}
					fxSpots[id] = x
					spots = append(spots, x)
				}
				d, notes, err := g.remodelled(models[h], s, m.Files)
				if err != nil {
					fail(nil, "%v", err)
					continue
				}
				if !x.set(m, "file", "", "", modelSum(s, m.Files), choices) {
					continue
				}
				for _, n := range notes {
					rep.Warnings = append(rep.Warnings, Issue{m.Name, where, n})
				}
				w.raw, w.by = d, m.key()
				w.mods[m.key()] = true
			case "animation":
				h, err := entryHash(s.Target)
				if err == nil && !g.has(h) {
					err = fmt.Errorf("the game has no animations named %s", s.Target)
				}
				w := (*work)(nil)
				if err == nil {
					if w = get(h); sets[h] == nil {
						var d []byte
						if d, err = data(h, w); err == nil {
							sets[h], err = parseAnim(d)
						}
					}
				}
				if err != nil {
					if g.other() {
						rep.Warnings = append(rep.Warnings, Issue{m.Name, where, "this edition of the game has no such animations, so they are left out"})
					} else {
						fail(nil, "%v", err)
					}
					continue
				}
				for _, o := range s.Ops {
					if o.note {
						continue
					}
					l, err := parseMotionLine(o.Path, o.Op, o.Val)
					value := o.Val
					if err == nil && l.what == "from" {
						if l.clip = m.Files[o.Val]; l.clip == nil {
							err = fmt.Errorf("the mod does not contain %s", o.Val)
						}
						sum := sha256.Sum256(l.clip)
						value = hex.EncodeToString(sum[:8])
					}
					if err == nil {
						err = sets[h].check(l)
					}
					if err != nil {
						if g.other() {
							warn(o, "%v, so it is left out", err)
						} else {
							fail(o, "%v", err)
						}
						continue
					}
					w.mods[m.key()] = true
					rep.Values++
					if !w.spot("animation", g.nameOf(h), o.Path).set(m, "=", o.Val, "", value, choices) {
						continue
					}
					w.moves = slices.DeleteFunc(w.moves, func(x motionLine) bool { return x.key == o.Path })
					w.moves = append(w.moves, l)
				}
			case "shader":
				for _, o := range s.Ops {
					if o.note {
						continue
					}
					d := m.Files[o.Val]
					if d == nil {
						fail(o, "the mod does not contain %s", o.Val)
						continue
					}
					if err := checkShader(s.Target, string(d)); err != nil {
						fail(o, "%v", err)
						continue
					}
					id := strings.ToLower(s.Target)
					x := fxSpots[id]
					if x == nil {
						x = &Overlap{Kind: "shader", Where: s.Target}
						fxSpots[id] = x
						spots = append(spots, x)
					}
					sum := sha256.Sum256(d)
					if x.set(m, "file", o.Val, "", hex.EncodeToString(sum[:8]), choices) {
						rep.putEffect(Effect{s.Target, string(d)})
					}
				}
			case "picture":
				for _, o := range s.Ops {
					if o.note {
						continue
					}
					d := m.Files[o.Val]
					if im, err := readPicture(d); err != nil || max(im.Rect.Dx(), im.Rect.Dy()) > 4096 {
						fail(o, "%s is not a PNG or DDS picture of up to 4096 pixels", o.Val)
						continue
					}
					id := "picture " + strings.ToLower(s.Target)
					x := fxSpots[id]
					if x == nil {
						x = &Overlap{Kind: "picture", Where: s.Target}
						fxSpots[id] = x
						spots = append(spots, x)
					}
					sum := sha256.Sum256(d)
					if x.set(m, "file", o.Val, "", hex.EncodeToString(sum[:8]), choices) {
						if rep.pictures == nil {
							rep.pictures = map[string][]byte{}
						}
						rep.pictures[strings.ToLower(s.Target)] = d
					}
				}
			case "script":
				for _, o := range s.Ops {
					if o.note {
						continue
					}
					d := m.Files[o.Val]
					if d == nil || len(d) > maxScript {
						fail(o, "the mod does not contain %s, or it is too long", o.Val)
						continue
					}
					id := "script " + strings.ToLower(s.Target)
					x := fxSpots[id]
					if x == nil {
						x = &Overlap{Kind: "script", Where: s.Target}
						fxSpots[id] = x
						spots = append(spots, x)
					}
					sum := sha256.Sum256(d)
					if x.set(m, "file", o.Val, "", hex.EncodeToString(sum[:8]), choices) {
						rep.putScript(Script{s.Target, string(d), m.Name})
					}
				}
			case "sound":
				b := g.soundBank(s.Target)
				if b == nil { // voices differ between languages, so this is no error
					rep.Warnings = append(rep.Warnings, Issue{m.Name, "sound " + where, "this game has no such sound file, so these sounds are left out"})
					continue
				}
				key := strings.ToLower(b.Key)
				for _, o := range s.Ops {
					if o.note {
						continue
					}
					n, err := waveNo(o.Path)
					if err == nil && (n >= len(b.Waves) || !b.Waves[n].ok()) {
						err = fmt.Errorf("%s has no sound %d that can be replaced", b.Key, n)
					}
					d := m.Files[o.Val]
					if err == nil && d == nil {
						err = fmt.Errorf("the mod does not contain %s", o.Val)
					}
					if err == nil {
						_, err = readWav(d)
					}
					if err != nil {
						fail(o, "%v", err)
						continue
					}
					id := fmt.Sprintf("%s %d", key, n)
					x := soundSpots[id]
					if x == nil {
						x = &Overlap{Kind: "sound", Where: b.Key, Path: b.label(n), key: strconv.Itoa(n)}
						soundSpots[id] = x
						spots = append(spots, x)
					}
					sum := sha256.Sum256(d)
					if !x.set(m, "=", o.Val, "", hex.EncodeToString(sum[:8]), choices) {
						continue
					}
					if rep.sounds[key] == nil {
						rep.sounds[key] = map[int][]byte{}
					}
					rep.sounds[key][n] = d
				}
			case "xml":
				hs, err := g.glob(s.Target)
				if err != nil && (g.other() || isLoose(s.Target)) {
					rep.Warnings = append(rep.Warnings, Issue{m.Name, where, "this edition of the game has no such file, so its changes are left out"})
					continue
				}
				if err != nil {
					fail(nil, "%v", err)
					continue
				}
				many := strings.ContainsAny(s.Target, "*?")
				if len(hs) == 0 {
					rep.Warnings = append(rep.Warnings, Issue{m.Name, where, "matches no file in the game"})
					continue
				}
				done := map[*Op]bool{}
				for _, h := range hs {
					w := get(h)
					if w.xml == nil {
						b, err := data(h, w)
						if err == nil {
							w.xml, err = readXML(b)
						}
						if err != nil {
							w.xml = nil
							if !many {
								fail(nil, "this file cannot be read as XML: %v", err)
							}
							for _, o := range s.Ops {
								done[o] = true
							}
							continue
						}
					}
					for _, o := range s.Ops {
						if o.note {
							continue
						}
						for _, i := range w.xml.find(o.Path) {
							done[o] = true
							old := w.xml.value(i)
							v, err := changeXML(old, o.Op, o.Val)
							if err == nil && v != old && g.loose[h] != "" && startsWord.MatchString(w.xml.spots[i].path[strings.LastIndex(w.xml.spots[i].path, ">")+1:]) {
								fail(o, "%v", errStarts)
								continue
							}
							if err != nil {
								if !strings.Contains(o.Path, "*") {
									fail(o, "%v", err)
								}
								continue
							}
							w.mods[m.key()] = true
							rep.Values++
							y := w.spot("xml", g.nameOf(h), w.xml.spots[i].path)
							if !y.set(m, o.Op, o.Val, old, v, choices) {
								v = y.back
							}
							w.xml.set[i] = v
						}
					}
				}
				for _, o := range s.Ops {
					if o.note || done[o] {
						continue
					}
					if many || strings.Contains(o.Path, "*") {
						warn(o, "matches nothing")
					} else if g.other() || isLoose(s.Target) {
						warn(o, "this edition of the game has no value with this name, so it is left out")
					} else {
						fail(o, "the file has no value with this name")
					}
				}
			case "text":
				h, err := entryHash(s.Target)
				if err != nil || !g.has(h) {
					fail(nil, "the game has no file named %s", s.Target)
					continue
				}
				w := get(h)
				if w.bank == nil {
					b, err := data(h, w)
					if err == nil {
						w.bank, err = parseStrings(b)
					}
					if err != nil {
						fail(nil, "%v", err)
						continue
					}
				}
				var first *StringBank
				if b, err := g.entry(h); err == nil {
					first, _ = parseStrings(b)
				}
				for _, o := range s.Ops {
					if o.note {
						continue
					}
					if p, note := g.placeText(first, o); note != "" {
						warn(o, "%s", note)
						if p != o.Path {
							c := *o
							c.Path = p
							o = &c
						}
					}
					it := w.bank.find(o.Path)
					if it == nil {
						if g.other() {
							warn(o, "this edition of the game has no text with this number, so it is left out")
							continue
						}
						fail(o, "there is no text with this number")
						continue
					}
					w.mods[m.key()] = true
					rep.Values++
					if !w.spot("text", g.nameOf(h), o.Path).set(m, "=", o.Val, it.Text, o.Val, choices) {
						continue
					}
					it.Text = o.Val
				}
			case "data":
				hs, err := g.glob(s.Target)
				if err != nil && g.other() {
					rep.Warnings = append(rep.Warnings, Issue{m.Name, where, "this edition of the game has no such file, so its changes are left out"})
					continue
				}
				if err != nil {
					fail(nil, "%v", err)
					continue
				}
				pattern := strings.ContainsAny(s.Target, "*?")
				if len(hs) == 0 {
					rep.Warnings = append(rep.Warnings, Issue{m.Name, where, "matches no file in the game"})
					continue
				}
				done := map[*Op]int{}
				var moved map[*Op]newPlace
				if !pattern && len(hs) == 1 {
					moved = g.placeData(hs[0], s.Ops)
				}
				for _, h := range hs {
					w := ws[h]
					if w == nil {
						w = newWork()
					}
					if w.tree == nil {
						b, err := data(h, w)
						if err == nil && looksTagged(b) {
							if w.raw != nil { // a file from a mod may need the original to be read
								o, _ := g.entry(h)
								b, _ = readable(o, b)
							}
							w.tree, err = parseTagged(b)
						}
						if err != nil || w.tree == nil {
							if !pattern {
								fail(nil, "this file does not hold editable values")
							}
							continue
						}
						w.fields = fieldsOf(w.tree)
					}
					for _, o := range s.Ops {
						if o.note {
							continue
						}
						path := splitPath(o.Path)
						if p, ok := moved[o]; ok {
							path = p.path
							warn(o, "%s", p.note)
						}
						for _, x := range match(w.fields, path) {
							old := x.f.Value
							if x.f.Locked {
								warn(o, "decides how the game reads the data around it; changing it can crash the game")
							}
							if err := x.f.set(o.Op, o.Val); err != nil {
								fail(o, "%v", err)
								continue
							}
							done[o]++
							if x.f.Value == old && o.Op != "=" {
								continue
							}
							ws[h] = w
							w.mods[m.key()] = true
							rep.Values++
							y := w.spot("data", g.nameOf(h), joinPath(x.path))
							y.f = x.f
							if !y.set(m, o.Op, o.Val, old, x.f.Value, choices) {
								if err := x.f.set("=", y.back); err != nil {
									fail(o, "%v", err)
								}
							}
						}
					}
				}
				for _, o := range s.Ops {
					if o.note || done[o] > 0 {
						continue
					}
					if pattern || strings.Contains(o.Path, "*") {
						warn(o, "matches nothing")
					} else if g.other() {
						warn(o, "this edition of the game has no value with this name, so it is left out")
					} else if !hasErr(rep, m.Name, where+": "+o.Path) {
						fail(o, "the file has no value with this name")
					}
				}
			}
		}
	}
	out := map[uint32][]byte{}
	for h, w := range ws {
		if err := flush(w); err != nil {
			rep.Errors = append(rep.Errors, Issue{"", g.nameOf(h), err.Error()})
			continue
		}
		if len(w.moves) > 0 {
			d, err := data(h, w)
			if err == nil {
				d, err = g.moved(d, w.moves)
			}
			if err != nil {
				var who []string
				for _, m := range mods {
					if w.mods[m.key()] {
						who = append(who, m.Name)
					}
				}
				rep.Errors = append(rep.Errors, Issue{strings.Join(who, ", "), g.nameOf(h), err.Error()})
				continue
			}
			w.raw = d
		}
		if w.raw == nil {
			continue
		}
		if g.has(h) {
			if o, err := g.entry(h); err == nil && bytes.Equal(o, w.raw) {
				continue
			}
		}
		if g.loose[h] != "" { // whatever way it came
			o, err := g.entry(h)
			if err == nil {
				err = launcherSafe(o, w.raw)
			}
			if err != nil {
				var who []string
				for id := range w.mods {
					who = append(who, names[id])
				}
				sort.Strings(who)
				rep.Errors = append(rep.Errors, Issue{strings.Join(who, ", "), g.nameOf(h), err.Error()})
				continue
			}
		}
		if w.tree != nil { // read the result back: values may differ, structure may not
			t, err := parseTagged(w.raw)
			if err != nil || !sameShape(t, w.tree) {
				rep.Errors = append(rep.Errors, Issue{"", g.nameOf(h), "the changed data failed its check"})
				continue
			}
		}
		out[h] = w.raw
	}
	var hs []uint32
	for h := range ws {
		hs = append(hs, h)
	}
	sort.Slice(hs, func(i, j int) bool { return g.nameOf(hs[i]) < g.nameOf(hs[j]) })
	rep.by, rep.whole = map[uint32][]string{}, map[uint32]string{}
	for _, h := range hs {
		w := ws[h]
		for _, m := range mods {
			if w.mods[m.key()] {
				rep.by[h] = append(rep.by[h], m.Name)
			}
		}
		if w.by != "" {
			rep.whole[h] = names[w.by]
		}
		both := false
		for _, o := range w.spots {
			spots = append(spots, o)
			both = both || len(o.Touches) > 1
		}
		if len(w.mods) > 1 && !both && fileSpots[h] == nil {
			x := Shared{Where: g.nameOf(h)}
			for _, m := range mods {
				if w.mods[m.key()] {
					x.Mods = append(x.Mods, m.Name)
				}
			}
			rep.Shared = append(rep.Shared, x)
		}
	}
	for _, e := range rep.effects {
		of := ""
		for _, t := range fxSpots[strings.ToLower(e.Title)].Touches {
			if !t.Lost {
				of = t.Mod
			}
		}
		for _, n := range e.pictures() {
			if rep.pictures[strings.ToLower(n)] == nil {
				rep.Warnings = append(rep.Warnings, Issue{of, e.Title, "no mod in use has the picture " + n + " that this shader wants"})
			}
		}
	}
	rep.spots = spots
	rep.sortOverlaps(spots)
	for h := range rep.pics {
		if _, ok := out[h]; !ok {
			delete(rep.pics, h)
		}
	}
	rep.Files = len(out)
	for _, m := range rep.sounds {
		rep.Sounds += len(m)
	}
	rep.Warnings = dedupe(rep.Warnings)
	rep.Errors = dedupe(rep.Errors)
	g.checkScripts(rep)
	return rep, out
}

func dedupe(in []Issue) []Issue {
	seen := map[Issue]bool{}
	out := []Issue{}
	for _, i := range in {
		if !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	return out
}

func hasErr(r *Report, mod, where string) bool {
	for _, e := range r.Errors {
		if e.Mod == mod && e.Where == where {
			return true
		}
	}
	return false
}

// importBaf compares a modified archive with the original and writes down
// the differences as a mod.
func importBaf(g *Game, path, name string) (*Mod, []string, error) {
	mb, err := openBaf(strings.Trim(strings.TrimSpace(path), `"`))
	if err != nil {
		return nil, nil, err
	}
	defer mb.Close()
	base, arch := g.sol, solName
	if n := func(b *Baf) (c int) {
		for _, r := range mb.Recs {
			if b.Has(r.Hash) {
				c++
			}
		}
		return
	}; n(g.fonts)*len(g.sol.Recs) > n(g.sol)*len(g.fonts.Recs) {
		base, arch = g.fonts, fontsName
	}
	var sums map[uint32]shortSum // of the kept originals
	if g.baseState() == "ok" {
		sums = g.van.sums[arch]
	}
	if a, err := os.Stat(mb.Path); err == nil && sums == nil {
		if b, err := os.Stat(base.Path); err == nil && os.SameFile(a, b) {
			return nil, nil, fmt.Errorf("this is the archive the game is using, so there is nothing to compare it with")
		}
	}
	m := &Mod{Name: name, Files: map[string][]byte{}, Description: "Imported from a modified " + arch}
	var notes []string
	for _, r := range mb.Recs {
		d, err := mb.Get(r.Hash)
		if err != nil {
			return nil, nil, err
		}
		if s, ok := sums[r.Hash]; ok && s == sum16(d) {
			continue
		}
		var o []byte
		if g.foreign[arch][r.Hash] { // the game's own copy is not original
			o, _ = g.van.get(arch, r.Hash)
		} else if base.Has(r.Hash) {
			if o, err = base.Get(r.Hash); err != nil {
				return nil, nil, err
			}
			if bytes.Equal(o, d) {
				continue
			}
		}
		if n := takeDiff(g, m, r.Hash, o, mb.whole(r, d)); n != "" {
			notes = append(notes, n)
		}
	}
	if len(m.Sections) == 0 {
		if len(notes) > 0 {
			return nil, nil, fmt.Errorf("nothing could be converted: %s", strings.Join(notes[:min(len(notes), 5)], "; "))
		}
		if sums == nil {
			return nil, nil, fmt.Errorf("this archive has no differences from the one in the game")
		}
		why := "If it should be modified, check that you chose the right file"
		if g.st.Base.Unsure {
			why = "If it should be modified, the kept original probably comes from a modified file. Under Game folder, choose another original"
		}
		return nil, nil, fmt.Errorf("all %d files in this archive are identical to the kept original. %s", len(mb.Recs), why)
	}
	return m, notes, nil
}

func baseName(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	return p[strings.LastIndexByte(p, '/')+1:]
}

func safeName(n string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			return '_'
		}
		return r
	}, n)
}

func diffData(m *Mod, name string, o, d []byte) bool {
	if o == nil || !looksTagged(o) || !looksTagged(d) {
		return false
	}
	a, err1 := parseTagged(o)
	b, err2 := parseTagged(d)
	if err1 != nil || err2 != nil || !sameShape(a, b) {
		return false
	}
	var ops []*Op
	fa, fb := fieldsOf(a), fieldsOf(b)
	var walk func(x, y []*Field, at []string) bool
	walk = func(x, y []*Field, at []string) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			p, q := x[i], y[i]
			if p.Name != q.Name {
				return false
			}
			path := append(at[:len(at):len(at)], p.Name)
			if p.Kind == "group" {
				if q.Kind != "group" || !walk(p.Kids, q.Kids, path) {
					return false
				}
				continue
			}
			was, v := p.Value, showLike(p, q)
			if p.Kind == "ref" && p.aux != nil && q.Kind == "ref" && q.aux != nil {
				// The number beside a name follows the name. Hand-made mods
				// often leave the old one, which the game does not mind.
				same := bytes.Equal(p.aux.Val, q.aux.Val)
				if was == v && !same || was != v && !same && binary.LittleEndian.Uint32(q.aux.Val) != refHash(v) {
					return false
				}
				if was != v {
					q.aux.Val = binary.LittleEndian.AppendUint32(nil, refHash(v))
				}
			}
			if was != v {
				ops = append(ops, &Op{Path: joinPath(path), Op: "=", Val: v, Was: was})
			}
		}
		return true
	}
	if !walk(fa, fb, nil) {
		return false
	}
	for _, o := range ops { // replay on the original: must give the same bytes
		for _, x := range match(fa, splitPath(o.Path)) {
			if x.f.set("=", o.Val) != nil {
				return false
			}
		}
	}
	trimTexts(a)
	trimTexts(b)
	if len(ops) == 0 || !bytes.Equal(buildTagged(a), buildTagged(b)) {
		return false
	}
	m.section("data", name, true).Ops = ops
	return true
}

// trimTexts removes what follows the end of each text.
func trimTexts(ns []*Node) {
	for _, n := range ns {
		if isText(n) {
			setText(n, textOf(n))
		} else {
			trimTexts(n.Kids)
		}
	}
}

// slim turns whole files in a mod into the values they change.
func (g *Game) slim(m *Mod) {
	done := &Mod{}
	for _, s := range m.Sections {
		if s.Kind == "file" && len(s.Ops) == 1 && !s.Ops[0].note {
			h, err := entryHash(s.Target)
			d := m.Files[s.Ops[0].Val]
			if err == nil && d != nil && g.has(h) {
				if o, err := g.entry(h); err == nil && diffAny(done, s.Target, o, d) {
					m.drop("file", s.Target, "")
				}
			}
		}
	}
	m.Sections = append(m.Sections, done.Sections...)
}

// showLike shows q's value with p's type, so a guess that differs between
// the two files does not matter.
func showLike(p, q *Field) string {
	if p.Kind != q.Kind && p.node.Leaf && q.node.Leaf && p.Kind != "enum" {
		return showValue(p.Kind, q.node.Val)
	}
	return q.Value
}

func diffText(m *Mod, name string, o, d []byte) bool {
	if o == nil || !isStringsFile(name) {
		return false
	}
	a, err1 := parseStrings(o)
	b, err2 := parseStrings(d)
	if err1 != nil || err2 != nil || len(a.Groups) != len(b.Groups) {
		return false
	}
	var ops []*Op
	for i := range a.Groups {
		x, y := &a.Groups[i], &b.Groups[i]
		if x.ID != y.ID || len(x.Items) != len(y.Items) {
			return false
		}
		for j := range x.Items {
			if x.Items[j].ID != y.Items[j].ID {
				return false
			}
			if x.Items[j].Text != y.Items[j].Text {
				ops = append(ops, &Op{Path: fmt.Sprintf("%d/%d", x.ID, x.Items[j].ID), Op: "=", Val: y.Items[j].Text, Was: x.Items[j].Text})
			}
		}
	}
	for _, o := range ops {
		if it := a.find(o.Path); it != nil {
			it.Text = o.Val
		}
	}
	if r, err := a.build(); err != nil || !bytes.Equal(r, d) || len(ops) == 0 {
		return false
	}
	m.section("text", name, true).Ops = ops
	return true
}
