package main

// Script functions in mods: the text of a function is a file of the mod, and
// applying compiles it into the script file of the game.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const (
	scriptName  = "SOLWORLDM.gex"
	scriptOther = "WINSOLM.gex" // the game takes this one when there is no other
	maxScript   = 1 << 20
)

// Script is one function as text.
type Script struct {
	Name string // with its types: Door_Open|PP
	Src  string
	mod  string
}

// scriptBase is the script file as the game came, read once.
type scriptBase struct {
	mu   sync.Mutex
	rel  string // data/SOLWORLDM.gex
	sum  string
	gex  *Gex
	text []string // every function as text, for searching
	used map[uint32][]int
}

// scriptFile finds the file inside the game folder, "" when there is none.
func (g *Game) scriptFile() string {
	for _, n := range []string{"data/" + scriptName, scriptName} {
		if exists(g.file(n)) {
			return n
		}
	}
	found, second := "", ""
	filepath.WalkDir(g.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(g.Dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.Count(rel, "/") > 2 || strings.EqualFold(rel, homeDir) || strings.EqualFold(rel, oldHomeDir) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(d.Name(), scriptName) {
			found = rel
			return filepath.SkipAll
		}
		if strings.EqualFold(d.Name(), scriptOther) {
			second = rel
		}
		return nil
	})
	if found == "" {
		return second
	}
	return found
}

// scripts gives the original script file. The result must not be changed.
func (g *Game) scripts() (*Gex, error) {
	s := &g.gel
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rel == "" || !exists(g.file(s.rel)) {
		if s.rel = g.scriptFile(); s.rel == "" {
			return nil, fmt.Errorf("the game folder has no %s, so script functions cannot be read. It normally lies in the folder data", scriptName)
		}
	}
	p, err := g.original(s.rel)
	if err != nil {
		return nil, err
	}
	sum, err := quickSum(p)
	if err != nil {
		return nil, err
	}
	if s.gex != nil && s.sum == sum {
		return s.gex, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	x, err := parseGex(b)
	if err != nil {
		return nil, err
	}
	s.gex, s.sum, s.text, s.used = x, sum, nil, nil
	return x, nil
}

// buildScripts compiles functions into a copy of the original.
func buildScripts(base *Gex, list []Script) (*Gex, map[string]error) {
	bad := map[string]error{}
	g := base.copy()
	g.own()
	fs := make([]*gelFunc, len(list))
	for i, s := range list { // all names first, as they can call each other
		f, err := parseGel(s.Src)
		if err == nil && gelHash(f.name) != gelHash(s.Name) {
			err = fmt.Errorf("the function is called %s, but its section %s", f.name, s.Name)
		}
		if err == nil {
			err = g.announce(f)
		}
		if err != nil {
			bad[s.Name] = err
			continue
		}
		fs[i] = f
	}
	for i, f := range fs {
		if f == nil {
			continue
		}
		code, loads, err := g.compileGel(f)
		if err == nil {
			err = g.put(f.name, 0, code, loads)
		}
		if err != nil {
			bad[list[i].Name] = err
		}
	}
	return g, bad
}

// own gives the copy its own lists of names to add to.
func (g *Gex) own() {
	calls, ptr, over := map[uint32]bool{}, map[[2]uint32]bool{}, map[string][]string{}
	for k, v := range g.calls {
		calls[k] = v
	}
	for k, v := range g.ptr {
		ptr[k] = v
	}
	for k, v := range g.over {
		over[k] = v
	}
	g.calls, g.ptr, g.over = calls, ptr, over
}

func (r *Report) putScript(s Script) {
	for i, x := range r.scripts {
		if strings.EqualFold(x.Name, s.Name) {
			r.scripts[i] = s
			return
		}
	}
	r.scripts = append(r.scripts, s)
}

// checkScripts compiles what the mods bring and reports what does not fit.
func (g *Game) checkScripts(rep *Report) {
	if len(rep.scripts) == 0 {
		return
	}
	base, err := g.scripts()
	if err != nil {
		rep.Errors = append(rep.Errors, Issue{rep.scripts[0].mod, "script functions", err.Error()})
		return
	}
	_, bad := buildScripts(base, rep.scripts)
	for _, s := range rep.scripts {
		if bad[s.Name] != nil {
			rep.Errors = append(rep.Errors, Issue{s.mod, "script " + s.Name, bad[s.Name].Error()})
		}
	}
}

func (g *Game) scriptsWritten() []string {
	var out []string
	for n := range g.st.Written {
		if b := filepath.Base(filepath.FromSlash(n)); strings.EqualFold(b, scriptName) || strings.EqualFold(b, scriptOther) {
			out = append(out, n)
		}
	}
	return out
}

// installScripts writes the script file with these functions in it, or
// brings back the original when there are none.
func (g *Game) installScripts(list []Script) error {
	if len(list) == 0 {
		for _, n := range g.scriptsWritten() {
			if !exists(g.file(n)) {
				delete(g.st.Written, n)
				continue
			}
			if err := g.restore(n); err != nil {
				return err
			}
			os.Remove(g.backup(n))
			delete(g.st.Orig, n)
		}
		return nil
	}
	if _, err := g.scripts(); err != nil {
		return err
	}
	n := g.gel.rel
	if err := os.MkdirAll(filepath.Dir(g.backup(n)), 0o755); err != nil {
		return err
	}
	return g.install(n, func(orig, tmp string) error {
		b, err := os.ReadFile(orig)
		if err != nil {
			return err
		}
		base, err := parseGex(b)
		if err != nil {
			return err
		}
		x, bad := buildScripts(base, list)
		for k, err := range bad {
			return fmt.Errorf("%s: %w", k, err)
		}
		out := x.build()
		if err := checkGex(base, x, out, list); err != nil {
			return err
		}
		return os.WriteFile(tmp, out, 0o644)
	})
}

// checkGex reads the new file back the way the game does.
func checkGex(base, want *Gex, b []byte, list []Script) error {
	broken := errors.New("the new script file failed its check, so the game was left as it was")
	g, err := parseGex(b)
	if err != nil || len(g.fns) != len(want.fns) || !bytes.Equal(g.tail, base.tail) || !bytes.Equal(g.mid, base.mid) {
		return broken
	}
	ours := map[uint32]bool{}
	for _, s := range list {
		ours[gelHash(s.Name)] = true
	}
	for _, f := range want.fns {
		i := g.lookup(f.name)
		if i < 0 {
			return broken
		}
		w := want.body(want.byName[f.name])
		if !ours[f.name] {
			w = base.body(base.byName[f.name])
		}
		if !bytes.Equal(g.body(i), w) {
			return broken
		}
	}
	for k, t := range want.texts {
		for h, s := range t.text {
			if g.texts[k].find(h) != s {
				return broken
			}
		}
	}
	return nil
}

// lookup finds a function through the table, as the game does.
func (g *Gex) lookup(h uint32) int {
	m := uint32(len(g.fslots) - 1)
	for i, n := h&m, uint32(0); g.fslots[i] != 0 && n <= m; i, n = (i+1)&m, n+1 {
		if k := (g.fslots[i] - g.fbase) / 16; int(k) < len(g.fns) && g.fns[k].name == h {
			return int(k)
		}
	}
	return -1
}

func (t *gexTexts) find(h uint32) string {
	m := uint32(len(t.slots) - 1)
	for i, n := h&m, uint32(0); t.slots[i] != 0 && n <= m; i, n = (i+1)&m, n+1 {
		p := t.slots[i] - t.base
		if int64(p)+4 < int64(len(t.data)) && bytes.Equal(t.data[p:p+4], []byte{byte(h), byte(h >> 8), byte(h >> 16), byte(h >> 24)}) {
			return fromLatin(t.data[p+4 : int(p)+4+bytes.IndexByte(t.data[p+4:], 0)])
		}
	}
	return ""
}

// ------------------------------------------------------------ the editor

// texts gives every function as text, and who uses what.
func (g *Game) scriptTexts(x *Gex) ([]string, map[uint32][]int) {
	s := &g.gel
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.text == nil {
		s.text, s.used = make([]string, len(x.fns)), map[uint32][]int{}
		for i := range x.fns {
			s.text[i], _ = x.source(i)
			ins, _ := decodeGel(x.body(i))
			for _, n := range ins {
				if n.op == opCall || n.op == opCallClass || n.op == opRun {
					if l := s.used[n.v]; len(l) == 0 || l[len(l)-1] != i {
						s.used[n.v] = append(l, i)
					}
				}
			}
		}
	}
	return s.text, s.used
}

type scriptRow struct {
	Name  string   `json:"name"` // with its types
	Head  string   `json:"head"`
	Line  string   `json:"line,omitempty"` // where the text was found
	Mine  bool     `json:"mine"`
	New   bool     `json:"new"`     // not in the game
	Built bool     `json:"builtin"` // part of the program
	Mods  []string `json:"mods,omitempty"`
}

// headOf shows a function of the program the way it is called.
func headOf(name string) string {
	base, sig := splitSig(name)
	w := []string{}
	for _, c := range []byte(sig) {
		w = append(w, gelTypes[c])
	}
	return base + "(" + strings.Join(w, ", ") + ")"
}

func (a *App) myScripts() []Script {
	var out []Script
	if a.edit != nil {
		for _, s := range a.edit.Sections {
			for _, o := range s.Ops {
				if s.Kind == "script" && !o.note {
					out = append(out, Script{s.Target, string(a.edit.Files[o.Val]), a.edit.Name})
				}
			}
		}
	}
	return out
}

const scriptMax = 200

func (a *App) scriptList(q, kind string, inside bool) (any, error) {
	x, err := a.g.scripts()
	if err != nil {
		return obj{"missing": err.Error()}, nil
	}
	q = strings.ToLower(strings.TrimSpace(q))
	mine, theirs := map[uint32]string{}, map[uint32][]string{}
	var own []scriptRow
	for _, s := range a.myScripts() {
		h := gelHash(s.Name)
		mine[h] = s.Src
		_, in := x.byName[h]
		own = append(own, scriptRow{Name: s.Name, Head: headOf(s.Name), Mine: true, New: !in})
	}
	sort.Slice(own, func(i, j int) bool { return strings.ToLower(own[i].Name) < strings.ToLower(own[j].Name) })
	var rest []scriptRow
	for _, s := range a.others().scripts {
		by := a.others().who[strings.ToLower(s.Name)]["script|"]
		h := gelHash(s.Name)
		theirs[h] = by
		if _, in := x.byName[h]; !in {
			rest = append(rest, scriptRow{Name: s.Name, Head: headOf(s.Name), Mods: by, New: true})
		}
	}
	rows, total := []scriptRow{}, 0
	add := func(r scriptRow) {
		if total++; len(rows) < scriptMax {
			rows = append(rows, r)
		}
	}
	if kind == "program" {
		var names []string
		for h := range x.calls {
			if _, script := x.byName[h]; !script {
				names = append(names, x.name(h))
			}
		}
		sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
		for _, n := range names {
			if strings.Contains(strings.ToLower(n), q) {
				add(scriptRow{Name: n, Head: headOf(n), Built: true})
			}
		}
	} else {
		var texts []string
		if inside && q != "" {
			texts, _ = a.g.scriptTexts(x)
		}
		type hit struct {
			i    int
			name string
			line string
		}
		var hits []hit
		for i, f := range x.fns {
			n, line := x.name(f.name), ""
			if q != "" && !strings.Contains(strings.ToLower(n), q) {
				if texts == nil {
					continue
				}
				src := texts[i]
				if m, ok := mine[f.name]; ok {
					src = m
				}
				k := strings.Index(strings.ToLower(src), q)
				if k < 0 || k > len(src) {
					continue
				}
				from := strings.LastIndexByte(src[:k], '\n') + 1
				line, _, _ = strings.Cut(src[from:], "\n")
				line = strings.TrimSpace(line)
			}
			hits = append(hits, hit{i, n, line})
		}
		sort.Slice(hits, func(i, j int) bool { return strings.ToLower(hits[i].name) < strings.ToLower(hits[j].name) })
		for _, h := range hits {
			f := x.fns[h.i]
			_, m := mine[f.name]
			add(scriptRow{Name: h.name, Head: headOf(h.name), Line: h.line, Mine: m, Mods: theirs[f.name]})
		}
	}
	return obj{"mine": own, "others": rest, "rows": rows, "total": total, "scripts": len(x.fns), "file": strings.ReplaceAll(a.g.gel.rel, "/", `\`)}, nil
}

func (a *App) scriptView(name string) (any, error) {
	x, err := a.g.scripts()
	if err != nil {
		return nil, err
	}
	h := gelHash(name)
	_, used := a.g.scriptTexts(x)
	users := []string{}
	for _, i := range used[h] {
		users = append(users, x.name(x.fns[i].name))
	}
	sort.Strings(users)
	v := obj{"name": name, "head": headOf(name), "users": len(users), "usedBy": users[:min(len(users), 60)], "mods": a.others().who[strings.ToLower(name)]["script|"]}
	if i, ok := x.byName[h]; ok {
		v["name"] = x.name(h)
		src, err := x.source(i)
		if err != nil {
			v["closed"] = "This one function is built in a way that cannot be shown as text, so it cannot be edited."
		}
		v["original"] = src
	} else {
		v["builtin"] = x.calls[h]
	}
	for _, s := range a.myScripts() {
		if gelHash(s.Name) == h {
			v["src"], v["mine"] = s.Src, true
		}
	}
	return v, nil
}

// checkScript compiles a text together with the other functions of the mod.
func (a *App) checkScript(old, src string) (*gelFunc, error) {
	if len(src) > maxScript {
		return nil, errors.New("this function is too long")
	}
	x, err := a.g.scripts()
	if err != nil {
		return nil, err
	}
	f, err := parseGel(src)
	if err != nil {
		return nil, err
	}
	list := []Script{{Name: f.name, Src: src}}
	have := map[string]bool{strings.ToLower(f.name): true, strings.ToLower(old): true}
	for _, l := range [][]Script{a.myScripts(), a.others().scripts} { // it may call functions of other mods
		for _, s := range l {
			if !have[strings.ToLower(s.Name)] {
				have[strings.ToLower(s.Name)] = true
				list = append(list, s)
			}
		}
	}
	_, bad := buildScripts(x, list)
	return f, bad[f.name]
}

func (a *App) putScript(old, src string) (any, error) {
	if a.edit == nil {
		return nil, errors.New("choose or create a mod to edit first")
	}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	f, err := a.checkScript(old, src)
	if err != nil {
		return nil, err
	}
	x, err := a.g.scripts()
	if err != nil {
		return nil, err
	}
	if h := gelHash(old); old != "" && h != gelHash(f.name) {
		if _, in := x.byName[h]; !in { // a new function got another name
			a.edit.drop("script", old, "")
		}
	}
	name := f.name
	a.edit.drop("script", name, "")
	if i, ok := x.byName[gelHash(name)]; ok {
		name = x.name(gelHash(name))
		if was, err := x.source(i); err == nil && strings.TrimSpace(was) == strings.TrimSpace(src) {
			return obj{"name": name, "same": true}, a.saveEdit()
		}
	}
	fn := a.edit.takeFile("scripts/"+slug(name)+".gel", []byte(src))
	a.edit.section("script", name, true).Ops = []*Op{{Path: "from", Op: "=", Val: fn}}
	return obj{"name": name}, a.saveEdit()
}

func (a *App) dropScript(name string) error {
	if a.edit == nil {
		return errors.New("choose a mod to edit first")
	}
	a.edit.drop("script", name, "")
	return a.saveEdit()
}

func sameScripts(a, b []Script) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]string{}
	for _, s := range a {
		m[strings.ToLower(s.Name)] = s.Src
	}
	for _, s := range b {
		if t, ok := m[strings.ToLower(s.Name)]; !ok || t != s.Src {
			return false
		}
	}
	return true
}
