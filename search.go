package main

// The search on the Mods page looks at what a mod is called and says about
// itself, and at every single place it changes, by the names the window uses:
// "ailish health" finds the mod that sets it, also if its own text never says so.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// what a mod holds, for the choice next to the search
var kindsOfMods = []struct{ id, name string }{
	{"values", "values numbers"}, {"texts", "texts words translation"}, {"textures", "textures pictures"}, {"models", "models shapes"}, {"animations", "animations movements"},
	{"sounds", "sounds music voices"}, {"shaders", "shaders effects"}, {"scripts", "scripts functions"}, {"files", "whole files"}, {"program", "game program engine"},
}

func (m *Mod) holds() []string {
	has := map[string]bool{"program": m.Needs != ""}
	for _, s := range m.Sections {
		if !slices.ContainsFunc(s.Ops, func(o *Op) bool { return !o.note }) {
			continue
		}
		switch s.Kind {
		case "data", "xml":
			has["values"] = true
		case "text", "model", "animation", "sound", "shader", "script":
			has[s.Kind+"s"] = true
		case "picture":
			has["textures"] = true
		case "file":
			for _, o := range s.Ops {
				if !o.note {
					has[map[bool]string{true: "textures", false: "files"}[isPicture(m.Files[o.Val])]] = true
				}
			}
		}
	}
	out := []string{}
	for _, h := range kindsOfMods {
		if has[h.id] {
			out = append(out, h.id)
		}
	}
	return out
}

type foundAt struct {
	Title string `json:"title"`
	What  string `json:"what"`
}

type place struct {
	foundAt
	low string // all of it to look in, in small letters
}

// places is what the search knows of one mod.
type places struct {
	key  sumKey
	head string
	list []place
}

type foundMod struct {
	N     int       `json:"n"` // places with the words, 0 when the mod itself is called so
	First []foundAt `json:"first"`
}

const foundMax = 4

func (a *App) placesOf(i modInfo) *places {
	p := a.g.modPath(i.ID)
	key := sumKey{path: p}
	if s, err := os.Stat(p); err == nil {
		key.size, key.mod = s.Size(), s.ModTime()
	}
	if x := a.places[i.ID]; x != nil && x.key == key {
		return x
	}
	x := &places{key: key}
	words := []string{i.Name, i.Author, i.Description, i.Link, i.ID}
	for _, h := range kindsOfMods {
		if slices.Contains(i.Holds, h.id) {
			words = append(words, h.name)
		}
	}
	x.head = strings.ToLower(strings.Join(words, "\n"))
	if m, err := loadMod(p); err == nil {
		for _, s := range m.Sections {
			for _, o := range s.Ops {
				if o.note {
					continue
				}
				l := place{}
				l.Title, l.What = a.placeName(s.Kind, s.Target, o.Path)
				said := []string{l.Title, l.What, s.Target, o.Path, o.Note}
				if !s.brings(o) {
					said = append(said, o.Val)
				}
				l.low = strings.ToLower(strings.Join(said, "\n"))
				x.list = append(x.list, l)
			}
		}
	}
	if a.places == nil {
		a.places = map[string]*places{}
	}
	a.places[i.ID] = x
	return x
}

// findMods gives the mods with all the words. A word may be in what the mod says
// about itself; the others have to be together in one of its places.
func (a *App) findMods(q string) map[string]foundMod {
	out := map[string]foundMod{}
	words := strings.Fields(strings.ToLower(q))
	for _, i := range a.g.mods() {
		p, rest := a.placesOf(i), []string{}
		for _, w := range words {
			if !strings.Contains(p.head, w) {
				rest = append(rest, w)
			}
		}
		f := foundMod{First: []foundAt{}}
		if len(rest) > 0 {
			for _, l := range p.list {
				if slices.ContainsFunc(rest, func(w string) bool { return !strings.Contains(l.low, w) }) {
					continue
				}
				if f.N++; len(f.First) < foundMax && !slices.Contains(f.First, l.foundAt) {
					f.First = append(f.First, l.foundAt)
				}
			}
			if f.N == 0 {
				continue
			}
		}
		out[i.ID] = f
	}
	return out
}

// placeName is what the window calls a place that mods change: what it belongs
// to, and what of it.
func (a *App) placeName(kind, where, path string) (title, what string) {
	bare := strings.TrimSuffix(where, filepath.Ext(where))
	switch kind {
	case "data":
		title = prettyName(where)
		p := splitPath(path)
		if len(p) > 1 && p[0] == "Group" {
			p = p[1:]
		}
		if len(p) > 1 && p[len(p)-1] == "Number Value" {
			p = p[:len(p)-1]
		}
		if len(p) > 2 {
			if m := itemNode.FindStringSubmatch(p[1]); m != nil {
				title = p[1]
				if n := a.itemNames()[atoi(m[1])]; n != "" {
					title = n + " (" + p[1] + ")"
				}
				p = p[2:]
			}
		}
		return title, joinPath(p)
	case "text":
		return "Text " + path, languageOf(where)
	case "xml":
		return where, path
	case "sound":
		return "Sound " + path, bare
	case "shader":
		return "Shader " + where, "The whole shader"
	case "picture":
		return "Picture " + where, "The whole picture"
	case "model":
		return "Model " + where, "The shape"
	case "animation":
		return "Animations of " + bare, path
	case "script":
		return headOf(where), "The whole script function"
	case "file":
		return where, "The whole file"
	}
	return prettyName(where), path
}
