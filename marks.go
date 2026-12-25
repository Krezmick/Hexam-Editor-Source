package main

// What the other mods that are switched on change, so that the lists can show
// it beside the changes of the mod being edited.

import (
	"fmt"
	"os"
	"strings"
)

// Mark is a change by other mods: the value they give, and who does it.
type Mark struct {
	Value string   `json:"value"`
	Mods  []string `json:"mods"`
}

type otherMods struct {
	key     string
	out     map[uint32][]byte
	sounds  map[string]map[int][]byte
	fx      []Effect
	scripts []Script
	names   []string                       // of the mods, in order
	who     map[string]map[string][]string // file, place in it, mods that have a say there
	by      map[uint32][]string            // mods that change something in a file
	whole   map[uint32]string              // mod that replaces a file
	vals    map[uint32]map[string]*Mark    // made when asked for
}

// others is made again only when one of those mods, or their order, changes.
func (a *App) others() *otherMods {
	g := a.g
	var ids []string
	key := g.st.Base.Stamp
	for _, id := range g.st.Order {
		if !g.st.Enabled[id] || a.edit != nil && id == a.edit.ID {
			continue
		}
		if st, err := os.Stat(g.modPath(id)); err == nil {
			ids = append(ids, id)
			key += fmt.Sprintf("|%s %d %d", id, st.Size(), st.ModTime().UnixNano())
		}
	}
	key += fmt.Sprint(g.st.Choices) // maps print in the order of their keys
	if a.rest != nil && a.rest.key == key {
		return a.rest
	}
	o := &otherMods{key: key, who: map[string]map[string][]string{}, by: map[uint32][]string{}, whole: map[uint32]string{}, vals: map[uint32]map[string]*Mark{}}
	a.rest = o
	var mods []*Mod
	for _, id := range ids {
		if m, err := g.loadMod(id); err == nil {
			mods = append(mods, m)
			o.names = append(o.names, m.Name)
		}
	}
	if len(mods) == 0 {
		return o
	}
	rep, out := compile(g, mods)
	o.out, o.sounds, o.by, o.whole, o.fx = out, rep.sounds, rep.by, rep.whole, rep.effects
	o.scripts = rep.scripts
	for _, s := range rep.spots {
		var by []string
		for _, t := range s.Touches {
			if !t.Lost {
				by = append(by, t.Mod)
			}
		}
		f := strings.ToLower(s.Where)
		if o.who[f] == nil {
			o.who[f] = map[string][]string{}
		}
		p := s.key
		if p == "" {
			p = s.Path
		}
		o.who[f][s.Kind+"|"+p] = by
	}
	return o
}

// mods names the mods that change a file.
func (o *otherMods) mods(h uint32) []string {
	if _, ok := o.out[h]; !ok {
		return nil
	}
	return o.by[h]
}

func (o *otherMods) soundMods(bank string, n int) []string {
	return o.who[strings.ToLower(bank)]["sound|"+fmt.Sprint(n)]
}

func (o *otherMods) bankMods(bank string) []string {
	var l []string
	for n := range o.sounds[strings.ToLower(bank)] {
		for _, m := range o.soundMods(bank, n) {
			if !contains(l, m) {
				l = append(l, m)
			}
		}
	}
	var out []string
	for _, n := range o.names {
		if contains(l, n) {
			out = append(out, n)
		}
	}
	return out
}

// leaves lists every value with its place.
func leaves(fs []*Field, at string, out map[string]string) map[string]string {
	for _, f := range fs {
		if f.Kind == "group" {
			leaves(f.Kids, at+f.Name+pathSep, out)
		} else {
			out[at+f.Name] = f.Value
		}
	}
	return out
}

// values lists what other mods change in a file of values or texts.
func (a *App) otherValues(h uint32) map[string]*Mark {
	o := a.others()
	if v, ok := o.vals[h]; ok {
		return v
	}
	res := map[string]*Mark{}
	o.vals[h] = res
	d, ok := o.out[h]
	if !ok {
		return res
	}
	orig, err := a.g.entry(h)
	if err != nil {
		return res
	}
	var was, now map[string]string
	kind := "data"
	if x, err := parseStrings(orig); err == nil && isStringsFile(a.g.nameOf(h)) {
		y, err := parseStrings(d)
		if err != nil {
			return res
		}
		kind, was, now = "text", x.texts(), y.texts()
	} else {
		if !looksTagged(orig) {
			return res
		}
		x, err := parseTagged(orig)
		if err != nil {
			return res
		}
		d, _ = readable(orig, d)
		y, err := parseTagged(d)
		if err != nil {
			return res
		}
		was, now = leaves(fieldsOf(x), "", map[string]string{}), leaves(fieldsOf(y), "", map[string]string{})
	}
	who := o.who[strings.ToLower(a.g.nameOf(h))]
	for p, v := range now {
		if w, ok := was[p]; ok && w == v {
			continue
		}
		m := &Mark{v, who[kind+"|"+p]}
		if len(m.Mods) == 0 {
			m.Mods = []string{o.whole[h]}
		}
		res[p] = m
	}
	return res
}

func (s *StringBank) texts() map[string]string {
	out := map[string]string{}
	for _, g := range s.Groups {
		for _, it := range g.Items {
			out[fmt.Sprintf("%d/%d", g.ID, it.ID)] = it.Text
		}
	}
	return out
}

// tally counts the changes in one row's part of a file.
type tally struct {
	mine   []string
	others map[string]*Mark
}

func (a *App) tallyOf(h uint32, was, now []*Field) tally {
	t := tally{others: a.otherValues(h)}
	if _, ok := a.over[h]; ok {
		b := leaves(was, "", map[string]string{})
		for p, v := range leaves(now, "", map[string]string{}) {
			if w, ok := b[p]; !ok || w != v {
				t.mine = append(t.mine, p)
			}
		}
	}
	return t
}

func (t tally) under(base string, order []string) (mine, others int, mods []string) {
	in := func(p string) bool { return base == "" || strings.HasPrefix(p, base+pathSep) }
	for _, p := range t.mine {
		if in(p) {
			mine++
		}
	}
	by := map[string]bool{}
	for p, m := range t.others {
		if in(p) {
			others++
			for _, n := range m.Mods {
				by[n] = true
			}
		}
	}
	for _, n := range order {
		if by[n] {
			mods = append(mods, n)
		}
	}
	return
}
