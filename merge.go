package main

// Merging several mods into one. The lines of the mods are put together, and
// then the result is compared with what the mods give one after another. It
// must be the same, byte for byte, or there is no merged mod.

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"path"
	"strings"
)

func mergeMods(g *Game, mods []*Mod, choices map[string]string, name string) (*Mod, *Report, error) {
	if len(mods) < 2 {
		return nil, nil, errors.New("choose at least two mods to merge")
	}
	rep, want := compileWith(g, mods, choices)
	if len(rep.Errors) > 0 {
		return nil, rep, fmt.Errorf("%s: %s: %s", rep.Errors[0].Mod, rep.Errors[0].Where, rep.Errors[0].Message)
	}
	lost := map[string]bool{}
	for _, o := range rep.Conflicts {
		for _, t := range o.Touches {
			if t.Lost {
				lost[t.ID+"|"+o.Key()] = true
			}
		}
	}
	out := &Mod{Name: name, Version: "1.0", Files: map[string][]byte{}}
	var names, authors []string
	for _, m := range mods {
		names = append(names, m.Name)
		if m.Author != "" && !contains(authors, m.Author) {
			authors = append(authors, m.Author)
		}
		for _, s := range m.Sections {
			from := "# From " + strings.Join(strings.Fields(m.Name), " ")
			target := s.Target
			if s.Kind != "sound" && s.Kind != "shader" && s.Kind != "script" && s.Kind != "picture" && !strings.ContainsAny(target, "*?") {
				h, err := entryHash(target)
				if err != nil {
					return nil, rep, err
				}
				target = g.nameOf(h)
			} else if b := g.soundBank(target); s.Kind == "sound" && b != nil {
				target = b.Key
			}
			add := func(o *Op) {
				t := out.section(s.Kind, target, true)
				last := ""
				for _, x := range t.Ops {
					if x.note && strings.HasPrefix(x.Note, "# From ") {
						last = x.Note
					}
				}
				if last != from && !oneFile(s.Kind) {
					t.Ops = append(t.Ops, &Op{Note: from, note: true})
				}
				c := *o
				t.Ops = append(t.Ops, &c)
			}
			begun := false
			for _, o := range s.Ops {
				if o.note {
					continue
				}
				o := *o
				p := &Overlap{Kind: s.Kind, Where: target, Path: o.Path}
				switch s.Kind {
				case "sound", "file", "shader", "picture", "script":
					if p.Path = ""; s.Kind == "sound" {
						n, err := waveNo(o.Path)
						if err != nil {
							return nil, rep, err
						}
						p.Path = fmt.Sprint(n)
					}
					if lost[m.key()+"|"+p.Key()] {
						continue
					}
					if s.Kind == "file" { // it replaces all that came before
						out.dropSection("data", target)
						out.dropSection("text", target)
						out.dropSection("xml", target)
						out.dropSection("model", target)
						out.dropSection("animation", target)
					}
					out.drop(s.Kind, target, o.Path)
					o.Val = out.takeFile(o.Val, m.Files[o.Val])
				case "animation":
					if lost[m.key()+"|"+p.Key()] {
						continue
					}
					out.drop(s.Kind, target, o.Path)
					if s.brings(&o) {
						o.Val = out.takeFile(o.Val, m.Files[o.Val])
					}
				case "model": // all of it belongs together
					if p.Path = ""; lost[m.key()+"|"+p.Key()] {
						continue
					}
					if !begun {
						begun = true
						out.dropSection("model", target)
					}
					if s.brings(&o) {
						o.Val = out.takeFile(o.Val, m.Files[o.Val])
					}
				default:
					if !strings.Contains(o.Path, "*") || strings.Contains(o.Path, `\*`) {
						if s.Kind == "data" {
							p.Path = joinPath(splitPath(o.Path))
						}
						if lost[m.key()+"|"+p.Key()] {
							continue
						}
						if o.Op == "=" && !strings.ContainsAny(target, "*?") {
							out.dropAll(s.Kind, target, o.Path)
						}
					}
				}
				add(&o)
			}
		}
	}
	out.sortSections()
	out.tidy()
	// Rules of one mod can meet values of another in a different order now.
	// Those values are written down as they must be.
	for round := 0; round < 3; round++ {
		r, got := compileWith(g, []*Mod{out}, nil)
		if len(r.Errors) > 0 {
			return nil, rep, fmt.Errorf("the merged mod does not work: %s: %s", r.Errors[0].Where, r.Errors[0].Message)
		}
		same := sameSounds(rep.sounds, r.sounds) && fmt.Sprint(rep.effects) == fmt.Sprint(r.effects) && maps.EqualFunc(rep.pictures, r.pictures, bytes.Equal) && sameScripts(rep.scripts, r.scripts)
		all := map[uint32]bool{}
		for h := range want {
			all[h] = true
		}
		for h := range got {
			all[h] = true
		}
		for h := range all {
			w, x := want[h], got[h]
			if bytes.Equal(w, x) && (w == nil) == (x == nil) {
				continue
			}
			orig, _ := g.entry(h)
			if w == nil {
				w = orig
			}
			if x == nil {
				x = orig
			}
			if bytes.Equal(w, x) {
				continue
			}
			same = false
			if round == 2 {
				break
			}
			fix := &Mod{Files: map[string][]byte{}}
			n := g.nameOf(h)
			if round == 0 && (diffData(fix, n, x, w) || diffText(fix, n, x, w) || diffXML(fix, n, x, w)) {
				kind := fix.Sections[0].Kind
				for _, o := range fix.Sections[0].Ops {
					out.dropAll(kind, n, o.Path)
					out.add(kind, n, o.Path, o.Val, g.originalValue(kind, n, o.Path))
				}
				continue
			}
			for _, k := range []string{"data", "text", "xml", "file", "model", "animation"} {
				out.dropSection(k, n)
			}
			fn := out.takeFile("files/"+safeName(n), w)
			out.section("file", n, true).Ops = []*Op{{Path: "from", Op: "=", Val: fn}}
		}
		if same {
			out.tidy()
			out.Author = strings.Join(authors, ", ")
			out.Description = "Merged from " + strings.Join(names, ", ")
			return out, rep, nil
		}
	}
	return nil, rep, errors.New("these mods cannot be merged into one without changing what they do. Use them together instead, in the order of the list")
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func sameSounds(a, b map[string]map[int][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, m := range a {
		if len(m) != len(b[k]) {
			return false
		}
		for n, d := range m {
			if !bytes.Equal(d, b[k][n]) {
				return false
			}
		}
	}
	return true
}

// takeFile stores a file under its name, or a similar one if that is taken.
func (m *Mod) takeFile(name string, d []byte) string {
	ext := path.Ext(name)
	n := name
	for i := 2; m.Files[n] != nil && !bytes.Equal(m.Files[n], d); i++ {
		n = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), i, ext)
	}
	m.Files[n] = d
	return n
}

// dropAll removes every line for exactly this path.
func (m *Mod) dropAll(kind, target, p string) {
	s := m.section(kind, target, false)
	if s == nil {
		return
	}
	p = joinPath(splitPath(p))
	var keep []*Op
	for _, o := range s.Ops {
		if o.note || joinPath(splitPath(o.Path)) != p {
			keep = append(keep, o)
		}
	}
	s.Ops = keep
}

func (m *Mod) dropSection(kind, target string) {
	for i, s := range m.Sections {
		if s.Kind == kind && strings.EqualFold(s.Target, target) {
			m.Sections = append(m.Sections[:i:i], m.Sections[i+1:]...)
			return
		}
	}
}

// tidy removes notes with nothing below them, empty sections and unused files.
func (m *Mod) tidy() {
	used := map[string]bool{}
	for _, s := range m.Sections {
		var keep []*Op
		for i, o := range s.Ops {
			if o.note && (i+1 == len(s.Ops) || s.Ops[i+1].note) {
				continue
			}
			keep = append(keep, o)
			if s.brings(o) {
				used[o.Val] = true
			}
		}
		s.Ops = keep
	}
	m.prune()
	for f := range m.Files {
		if !used[f] {
			delete(m.Files, f)
		}
	}
}

func (a *App) modsByID(ids []string) ([]*Mod, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	a.g.mods()
	var out []*Mod
	for _, id := range a.g.st.Order { // always in the order of the list
		if want[id] {
			m, err := a.g.loadMod(id)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", id, err)
			}
			out = append(out, m)
		}
	}
	return out, nil
}

// merge adds the merged mod where the last of its parts is in the list.
func (a *App) merge(ids []string, choices map[string]string, name string, off bool) (*Mod, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("give the merged mod a name")
	}
	mods, err := a.modsByID(ids)
	if err != nil {
		return nil, err
	}
	m, _, err := mergeMods(a.g, mods, choices, name)
	if err != nil {
		return nil, err
	}
	if len(m.Sections) == 0 {
		return nil, errors.New("nothing is left to merge")
	}
	if err := a.newMod(m); err != nil {
		return nil, err
	}
	g := a.g
	part := map[string]bool{}
	for _, x := range mods {
		part[x.ID] = true
		if off {
			g.st.Enabled[x.ID] = false
		}
	}
	var order []string
	at := 0
	for _, id := range g.st.Order {
		if id == m.ID {
			continue
		}
		order = append(order, id)
		if part[id] {
			at = len(order)
		}
	}
	g.st.Order = append(order[:at:at], append([]string{m.ID}, order[at:]...)...)
	return m, g.save()
}

func (g *Game) originalValue(kind, name, path string) string {
	h := nameHash(name)
	if kind == "text" {
		if b, err := g.entry(h); err == nil {
			if s, err := parseStrings(b); err == nil {
				if it := s.find(path); it != nil {
					return it.Text
				}
			}
		}
		return ""
	}
	if kind == "xml" {
		if b, err := g.entry(h); err == nil {
			if d, err := readXML(b); err == nil {
				if i, ok := d.by[path]; ok {
					return d.value(i)
				}
			}
		}
		return ""
	}
	if t, err := g.tree(h); err == nil {
		if m := match(fieldsOf(t), splitPath(path)); len(m) == 1 {
			return m[0].f.Value
		}
	}
	return ""
}
