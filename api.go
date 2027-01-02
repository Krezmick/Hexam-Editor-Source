package main

import (
	"bytes"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web
var webFS embed.FS

type App struct {
	mu          sync.Mutex
	g           *Game
	openErr     string
	token, host string
	edit        *Mod              // mod being edited
	over        map[uint32][]byte // its effect on the original data
	sounded     map[string]map[int][]byte
	editErr     string
	items       map[int]string
	rest        *otherMods         // what the other mods do
	places      map[string]*places // see search.go
	windows     atomic.Int32
	lastSeen    atomic.Int64
}

func (a *App) open(dir string) error {
	g, err := openGame(dir)
	if err != nil {
		return err
	}
	if a.g != nil {
		a.g.dropRemoved()
		a.g.close()
	}
	g.dropRemoved() // what is left when the program was stopped the hard way
	a.g, a.edit, a.over, a.sounded, a.rest, a.openErr = g, nil, nil, nil, nil, ""
	g.mods()
	g.slimAll()
	if g.modPath(g.st.Editing) != "" {
		a.startEdit(g.st.Editing)
	}
	g.renewPatches()
	saveDir(g.Dir)
	return nil
}

func (a *App) startEdit(id string) error {
	m, err := a.g.loadMod(id)
	if err != nil {
		return err
	}
	a.edit = m
	a.g.st.Editing = id
	a.refresh()
	return a.g.save()
}

func (a *App) refresh() {
	a.over, a.editErr, a.items, a.sounded = nil, "", nil, nil
	if a.edit == nil {
		return
	}
	rep, out := compile(a.g, []*Mod{a.edit})
	a.over, a.sounded = out, rep.sounds
	if len(rep.Errors) > 0 {
		a.editErr = rep.Errors[0].Where + ": " + rep.Errors[0].Message
	}
}

func (a *App) saveEdit() error {
	if err := a.edit.save(a.g.modDir()); err != nil {
		return err
	}
	a.refresh()
	return a.g.save()
}

type obj = map[string]any

func (a *App) state() obj {
	s := obj{"layer": layerOf(runtimeDLL), "version": version + edition, "error": a.openErr, "author": readConfig().Author}
	if a.g == nil {
		s["found"] = findGames()
		return s
	}
	g := a.g
	s["dir"] = g.Dir
	s["mods"] = g.mods()
	s["editing"] = g.st.Editing
	if a.edit == nil {
		s["editing"] = ""
	}
	s["editError"] = a.editErr
	fp := g.fingerprint()
	s["pending"] = fp != g.st.Applied
	s["applied"] = g.st.Applied != ""
	s["appliedAt"] = g.st.AppliedAt
	// A game update or another tool may have put a different file there.
	if g.replaced() || g.st.Applied != "" && g.lostPatches() {
		s["pending"], s["replaced"] = fp != "", true
	}
	s["testing"], s["overlay"] = g.st.Testing, g.st.Overlay
	s["editingOff"] = a.edit != nil && !g.st.Enabled[g.st.Editing]
	s["steam"] = steamAppID(g.Dir) != ""
	s["edition"] = g.edition()
	s["otherData"] = g.other()
	s["restoreHint"] = restoreHint(g.Dir)
	s["sudekifix"] = exists(findFold(g.Dir, "SudekiFix"))
	s["sums"] = g.sums
	s["modFolder"] = g.modDir()
	s["runtime"] = g.runtimeState()
	if g.runtimeOld() { // the game may have been changed by another build of this program
		b, _ := os.ReadFile(g.file(runtimeName))
		s["pending"], s["oldLayer"] = true, layerOf(b)
	}
	s["programChanges"] = len(g.st.ByMods)
	s["choices"], s["base"] = g.st.Choices, g.baseState()
	return s
}

func (a *App) effective(entry, path string) (was, now *Field, err error) {
	h, err := entryHash(entry)
	if err != nil {
		return nil, nil, err
	}
	b, c, err := a.treeNow(h)
	if err != nil {
		return nil, nil, err
	}
	x, y := match(b, splitPath(path)), match(c, splitPath(path))
	if len(x) != 1 || len(y) != 1 {
		return nil, nil, fmt.Errorf("%s has no value %s", entry, path)
	}
	return x[0].f, y[0].f, nil
}

// setValue records one changed value in the edited mod.
func (a *App) setValue(entry, path, val string) error {
	if a.edit == nil {
		return errors.New("choose or create a mod to edit first")
	}
	if strings.Contains(path, "*") && !strings.Contains(path, `\*`) {
		return errors.New("patterns cannot be used here")
	}
	kind := "data"
	var orig string
	if isStringsFile(entry) {
		kind = "text"
		s, err := a.bankOf(entry, false)
		if err != nil {
			return err
		}
		it := s.find(path)
		if it == nil {
			return errors.New("there is no text with this number")
		}
		orig = it.Text
	} else {
		w, _, err := a.effective(entry, path)
		if err != nil {
			return err
		}
		orig = w.Value
		if err := w.set("=", val); err != nil { // checks it and gives the stored form
			return err
		}
		val = w.Value
	}
	a.edit.drop(kind, entry, path)
	a.refresh()
	now := orig
	if kind == "data" {
		if _, n, err := a.effective(entry, path); err == nil {
			now = n.Value
		}
	}
	if now != val { // also when a rule such as "all enemies x2" covers it
		a.edit.add(kind, entry, path, val, orig)
	}
	return a.saveEdit()
}

// add appends a change. Single files come after patterns, so that a value
// set by hand wins over a rule for many files.
func (m *Mod) add(kind, target, p, val, was string) {
	s := m.section(kind, target, true)
	s.Ops = append(s.Ops, &Op{Path: p, Op: "=", Val: val, Was: was})
	m.sortSections()
}

// addRule adds a change for many values ahead of the ones set by hand.
func (m *Mod) addRule(target string, o *Op) {
	s := m.section("data", target, true)
	at := 0
	for i, x := range s.Ops {
		if strings.HasPrefix(x.Path, "**") {
			at = i + 1
		}
	}
	s.Ops = append(s.Ops[:at:at], append([]*Op{o}, s.Ops[at:]...)...)
	m.sortSections()
}

func (m *Mod) sortSections() {
	rank := func(s *Section) int {
		if strings.ContainsAny(s.Target, "*?") {
			return 0
		}
		return 1
	}
	sort.SliceStable(m.Sections, func(i, j int) bool { return rank(m.Sections[i]) < rank(m.Sections[j]) })
}

func (a *App) bankOf(entry string, now bool) (*StringBank, error) {
	h := nameHash(entry)
	b, err := a.g.entry(h)
	if err != nil {
		return nil, fmt.Errorf("the game has no file named %s", entry)
	}
	if o, ok := a.over[h]; ok && now {
		b = o
	}
	return parseStrings(b)
}

func (a *App) newMod(m *Mod) error {
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("give the mod a name")
	}
	if m.Files == nil {
		m.Files = map[string][]byte{}
	}
	used := map[string]bool{}
	for _, x := range a.g.mods() {
		used[strings.ToLower(x.Name)] = true
	}
	base := strings.TrimSpace(m.Name)
	for m.Name = base; used[strings.ToLower(m.Name)]; { // two mods of one name cannot be told apart
		for n := 2; used[strings.ToLower(m.Name)]; n++ {
			m.Name = fmt.Sprintf("%s %d", base, n)
		}
	}
	m.ID = a.g.freeID(slug(m.Name))
	if err := m.save(a.g.modDir()); err != nil {
		return err
	}
	a.g.mods()
	a.g.st.Enabled[m.ID] = true
	return a.g.save()
}

type tweak struct {
	Name                               string
	EnemyHP, EnemyDamage, XP           float64
	WeaponDamage, Prices, PlayerHealth float64
	Bosses                             bool
}

func tweakMod(t tweak) (*Mod, error) {
	m := &Mod{Name: t.Name, Description: "Made with quick balance"}
	for _, v := range []float64{t.EnemyHP, t.EnemyDamage, t.XP, t.WeaponDamage, t.Prices, t.PlayerHealth} {
		if !(v > 0 && v <= 100) {
			return nil, errors.New("each amount must be more than 0 and at most 100")
		}
	}
	mul := func(target string, v float64, paths ...string) {
		if v == 1 {
			return
		}
		s := m.section("data", target, true)
		for _, p := range paths {
			s.Ops = append(s.Ops, &Op{Path: p, Op: "*=", Val: fmtNum(v)})
		}
	}
	foes := foes[:1]
	if t.Bosses {
		foes = foes[:2]
	}
	for _, f := range foes {
		mul(f, t.EnemyHP, stat("HitPoints"), stat("Maximum HitPoints"))
		mul(f, t.EnemyDamage, "** > Base Weapon Damage", "** > Random Weapon Damage", "** > Attacks > * > Base damage", "** > Attacks > * > Random damage")
		mul(f, t.XP, stat("ExperiencePointValue"))
	}
	mul(itemsFile, t.WeaponDamage, "** > Weapon Properties > ** > Base Damage", "** > Weapon Properties > ** > Random Damage")
	mul(itemsFile, t.Prices, "** > Item Price")
	for _, p := range []string{"PC_TAL.sol", "PC_AILISH.sol", "pc_Buki.sol", "PC_ELCO.sol"} {
		mul(p, t.PlayerHealth, stat("HitPoints"), stat("Maximum HitPoints"))
	}
	if len(m.Sections) == 0 {
		return nil, errors.New("nothing is changed: move at least one slider")
	}
	return m, nil
}

type req struct {
	Hud                                                   Hud
	Dir, Path, Entry, Under, Value, Cat, Q, ID, Name, Src string
	Author, Version, Description, Link                    string
	Op, Set                                               string
	Glob                                                  []string
	On, Baf, Fish, Mine                                   bool
	Sum                                                   string
	N                                                     int
	Save                                                  *saveEdit
	Order                                                 []string
	Values                                                map[string]string
	Tweak                                                 tweak
}

func (a *App) post(name string, r *req) (any, error) {
	if name == "open" {
		return nil, a.open(r.Dir)
	}
	if name == "theme" {
		c := readConfig()
		c.Dark = r.On
		return nil, writeConfig(c)
	}
	if name == "browse" {
		want := ""
		if r.Baf {
			want = ".baf"
		} else if r.Fish {
			want = ".fish"
		}
		return browse(r.Dir, want)
	}
	g := a.g
	if g == nil {
		return nil, errors.New("choose the game folder first")
	}
	switch name {
	case "table":
		return a.table(r.Cat, r.Set)
	case "view":
		return a.view(r.Entry, r.Under)
	case "set":
		if err := a.setValue(r.Entry, r.Path, r.Value); err != nil {
			return nil, err
		}
		if isStringsFile(r.Entry) {
			return nil, nil
		}
		w, n, err := a.effective(r.Entry, r.Path)
		if err != nil {
			return nil, err
		}
		return obj{"value": n.Value, "was": w.Value, "hint": a.hint(n)}, nil
	case "rule": // change a whole column
		if a.edit == nil {
			return nil, errors.New("choose or create a mod to edit first")
		}
		if r.Op != "*=" && r.Op != "+=" && r.Op != "=" {
			return nil, errors.New("unknown operation")
		}
		before := a.edit.text()
		for _, t := range r.Glob {
			a.edit.addRule(t, &Op{Path: r.Path, Op: r.Op, Val: strings.TrimSpace(r.Value)})
		}
		rep, _ := compile(g, []*Mod{a.edit})
		if len(rep.Errors) > 0 {
			files := a.edit.Files
			id := a.edit.ID
			a.edit, _ = parseMod(before)
			a.edit.Files, a.edit.ID = files, id
			return nil, errors.New(rep.Errors[0].Message)
		}
		return nil, a.saveEdit()
	case "texts":
		if r.Entry == "" {
			r.Entry = "Strings.1.dat"
		}
		b, err := a.bankOf(r.Entry, false)
		if err != nil {
			return nil, err
		}
		n, err := a.bankOf(r.Entry, true)
		if err != nil {
			return nil, err
		}
		per := textsPerPage
		all := []textLine{}
		marks := a.otherValues(nameHash(r.Entry))
		q := strings.ToLower(r.Q)
		for i := range n.Groups {
			for j, it := range n.Groups[i].Items {
				l := textLine{Key: fmt.Sprintf("%d/%d", n.Groups[i].ID, it.ID), Text: it.Text}
				if i < len(b.Groups) && j < len(b.Groups[i].Items) && b.Groups[i].Items[j].Text != it.Text {
					l.Was = &b.Groups[i].Items[j].Text
				}
				l.Mark = marks[l.Key]
				if q == "" && r.On && l.Was == nil && (l.Mark == nil || r.Mine) || q != "" && !strings.Contains(strings.ToLower(it.Text), q) && !strings.HasSuffix(l.Key, "/"+q) && l.Key != q {
					continue
				}
				all = append(all, l)
			}
		}
		pages := max(1, (len(all)+per-1)/per)
		page := min(max(r.N, 1), pages)
		return obj{"lines": all[(page-1)*per : min(page*per, len(all))], "total": len(all), "page": page, "pages": pages, "per": per, "others": a.others().names}, nil
	case "files":
		return a.files(r.Cat, r.Path, r.Q), nil
	case "aiList":
		return a.aiList(), nil
	case "aiUnit":
		return a.aiUnit(r.Entry)
	case "aiTune":
		return a.aiTune(r.Entry, r.Name, r.Set, r.On)
	case "aiReset":
		return nil, a.aiReset(r.Entry)
	case "models":
		return a.models(), nil
	case "model":
		return a.model(r.Name)
	case "modelLine":
		return nil, a.modelLine(r.Name, r.Path, r.Value)
	case "dropModel":
		return nil, a.dropModel(r.Name)
	case "animSets":
		return a.animSets(), nil
	case "animList":
		return a.animList(r.Name)
	case "animLines":
		return a.animLines(r.Name, r.Values)
	case "dropMotion":
		return a.dropMotion(r.Name, r.N, r.On)
	case "animUses":
		return a.animUses(r.Name)
	case "animBody":
		return a.animBody(r.Name)
	case "sounds":
		return a.sounds(r.Path, r.Q), nil
	case "soundList":
		return a.soundList(r.Entry)
	case "revertSound":
		return nil, a.dropSound(r.Entry, r.N)
	case "revertFile":
		if a.edit == nil {
			return nil, errors.New("choose a mod to edit first")
		}
		a.edit.drop("file", r.Entry, "")
		return nil, a.saveEdit()
	case "newMod":
		m := &Mod{Name: r.Name, Author: r.Author, Version: "1.0", Description: r.Description}
		if c := readConfig(); c.Author != r.Author {
			c.Author = r.Author
			writeConfig(c)
		}
		if err := a.newMod(m); err != nil {
			return nil, err
		}
		return obj{"id": m.ID}, a.startEdit(m.ID)
	case "tweak":
		if r.Tweak.Name == "" {
			r.Tweak.Name = "My balance"
		}
		m, err := tweakMod(r.Tweak)
		if err != nil {
			return nil, err
		}
		if err := a.newMod(m); err != nil {
			return nil, err
		}
		return obj{"id": m.ID}, a.startEdit(m.ID)
	case "editMod":
		return nil, a.startEdit(r.ID)
	case "modInfo":
		m, err := g.loadMod(r.ID)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(r.Name) == "" {
			return nil, errors.New("give the mod a name")
		}
		m.Name, m.Author, m.Version, m.Description, m.Link = r.Name, r.Author, r.Version, r.Description, r.Link
		if err := m.save(g.modDir()); err != nil {
			return nil, err
		}
		return nil, a.reloadIf(r.ID)
	case "source":
		m, err := g.loadMod(r.ID)
		if err != nil {
			return nil, err
		}
		return obj{"src": m.text(), "files": len(m.Files)}, nil
	case "saveSource":
		old, err := g.loadMod(r.ID)
		if err != nil {
			return nil, err
		}
		m, err := parseMod(r.Src)
		if err != nil {
			return nil, err
		}
		m.ID, m.Files = r.ID, old.Files
		if err := m.save(g.modDir()); err != nil {
			return nil, err
		}
		return nil, a.reloadIf(r.ID)
	case "enable":
		g.st.Enabled[r.ID] = r.On
		return nil, g.save()
	case "order":
		g.st.Order = r.Order
		g.mods() // drops unknown names, adds missing ones
		return nil, g.save()
	case "deleteMod":
		return nil, a.removeMod(r.ID)
	case "importBaf":
		if r.Name == "" {
			r.Name = "Imported mod"
		}
		m, notes, err := importBaf(g, r.Path, r.Name)
		if err != nil {
			return nil, err
		}
		if have := a.sameMod(m); have != nil {
			return obj{"id": have.ID, "name": have.Name, "changes": m.changes(), "already": true}, nil
		}
		if err := a.takeMod(m); err != nil {
			return nil, err
		}
		return obj{"id": m.ID, "name": m.Name, "changes": m.changes(), "notes": notes, "risks": m.warn}, nil
	case "findMods":
		return a.findMods(r.Q), nil
	case "check":
		return a.check()
	case "choose": // which mod wins a clash; Path "*" means all without a choice
		if r.Path == "" {
			g.st.Choices = map[string]string{}
		} else if r.ID == "" {
			delete(g.st.Choices, r.Path)
		} else {
			g.st.Choices[r.Path] = r.ID
		}
		if err := g.save(); err != nil {
			return nil, err
		}
		return a.check()
	case "choices": // all of them at once, to undo the quick fix
		g.st.Choices = map[string]string{}
		for k, v := range r.Values {
			g.st.Choices[k] = v
		}
		if err := g.save(); err != nil {
			return nil, err
		}
		return a.check()
	case "quickFix": // for the mods in Order with the choices in Values, or for those in use
		ms, err := g.enabledMods()
		from := g.st.Choices
		if len(r.Order) > 0 {
			ms, err = a.modsByID(r.Order)
			from = r.Values
		}
		if err != nil {
			return nil, err
		}
		rep, _ := compileWith(g, ms, from)
		to, done := quickFix(rep, ms, from)
		if len(r.Order) == 0 {
			g.st.Choices = to
			if err := g.save(); err != nil {
				return nil, err
			}
		}
		rep, _ = compileWith(g, ms, to)
		v := a.reportView(rep, ms, to)
		v["fixed"], v["choices"], v["before"] = done, to, from
		return v, nil
	case "mergeCheck":
		ms, err := a.modsByID(r.Order)
		if err != nil {
			return nil, err
		}
		rep, _ := compileWith(g, ms, r.Values)
		return a.reportView(rep, ms, r.Values), nil
	case "merge":
		m, err := a.merge(r.Order, r.Values, r.Name, r.On)
		if err != nil {
			return nil, err
		}
		return obj{"id": m.ID, "name": m.Name, "changes": m.changes()}, nil
	case "apply":
		rep, err := g.apply()
		if err != nil && (rep == nil || len(rep.Errors) == 0) {
			return nil, err
		}
		ms, _ := g.enabledMods()
		return a.reportView(rep, ms, g.st.Choices), nil
	case "test": // stars before every text, or the end of that
		old := g.st.Testing
		g.st.Testing = r.On
		rep, err := g.apply()
		if err != nil {
			g.st.Testing = old
			g.save()
		}
		return rep, err
	case "scripts":
		return a.scriptList(r.Q, r.Cat, r.On)
	case "script":
		return a.scriptView(r.Name)
	case "checkScript":
		if _, err := a.checkScript(r.Name, strings.ReplaceAll(r.Src, "\r\n", "\n")); err != nil {
			return obj{"error": err.Error()}, nil
		}
		return obj{}, nil
	case "putScript":
		return a.putScript(r.Name, r.Src)
	case "dropScript":
		return nil, a.dropScript(r.Name)
	case "xml":
		return a.xmlView(r.Name)
	case "checkXml":
		if _, _, _, err := a.takeXML(r.Name, r.Src); err != nil {
			return obj{"error": err.Error()}, nil
		}
		return obj{}, nil
	case "putXml":
		return a.putXML(r.Name, r.Src)
	case "dropXml":
		return nil, a.dropXML(r.Name)
	case "shaders":
		if err := a.renewShaders(); err != nil {
			return nil, err
		}
		return a.shaders(), nil
	case "putShader":
		return nil, a.putShader(r.ID, r.Name, r.Src)
	case "dropShader":
		return nil, a.dropShader(r.Name)
	case "runtime":
		g.st.NoRuntime = !r.On
		return nil, g.save()
	case "seen":
		return a.seen()
	case "method":
		g.st.Overlay = r.On
		return nil, g.save()
	case "diagnose":
		return g.diagnose(), nil
	case "restore":
		g.fonts.Close()
		err := g.restore("Fonts.baf")
		if err == nil {
			err = g.undoSol()
			g.restamp()
		}
		if err == nil {
			err = g.installSounds(nil)
		}
		if err == nil {
			err = g.installScripts(nil)
		}
		if err == nil {
			err = g.removeRuntime()
		}
		if err == nil {
			err = g.setWind("")
		}
		g.reopenFonts()
		if err == nil && len(g.st.ByMods) > 0 { // what the mods had switched on in the game program
			want := map[string]string{}
			for k, v := range g.st.Patches {
				if !slices.Contains(g.st.ByMods, k) {
					want[k] = v
				}
			}
			if err = g.setPatches(want); err == nil {
				g.st.ByMods = nil
			}
		}
		if err != nil {
			return nil, err
		}
		g.st.Applied, g.st.AppliedAt, g.st.Testing, g.st.Debug, g.st.Hud = "", "", false, "", Hud{}
		if err := g.save(); err != nil {
			return nil, err
		}
		if len(g.foreign[solName])+len(g.foreign[fontsName]) > 0 {
			// The archives were changed before this program came: bring the
			// original data back as well.
			on := g.st.Enabled
			g.st.Enabled = map[string]bool{}
			_, err := g.apply()
			g.st.Enabled = on
			g.st.Applied, g.st.AppliedAt = "", ""
			if err != nil {
				return nil, err
			}
			return nil, g.save()
		}
		return nil, nil
	case "baseline":
		return a.baseline()
	case "original":
		return a.useOriginal(r.Path, r.On)
	case "verify":
		for _, n := range []string{"SOLData.baf", "Fonts.baf", exeName} {
			var s string
			var err error
			if n == solName {
				s, err = g.solSum()
			} else if p, e := g.original(n); e != nil {
				err = e
			} else {
				s, err = sumFile(p)
			}
			if err != nil {
				g.sums[n] = "missing"
			} else if v, ok := knownSums[s]; ok {
				g.sums[n] = v
			} else {
				g.sums[n] = "unknown"
			}
		}
		return g.sums, nil
	case "engine":
		s, err := g.getSettings()
		own := err == errNoOptions
		if own {
			s, err = append([]Setting{}, settings...), nil
		}
		if err != nil {
			return nil, err
		}
		sw := append([]Setting{}, switches...)
		for i := range sw {
			sw[i].Value = g.st.Switches[sw[i].ID]
		}
		probe, no := "", map[string]string{}
		if !exists(g.file(exeName)) {
			probe = "Sudeki.exe is not in the game folder"
		} else if p, err := g.original(exeName); err != nil {
			probe = err.Error()
		} else if b, err := os.ReadFile(p); err != nil {
			probe = err.Error()
		} else if _, err := peHeader(b); err != nil {
			probe = err.Error()
		} else {
			no = cannot(b)
		}
		cur := map[string]string{}
		for k, v := range g.st.Patches {
			cur[k] = v
		}
		if sum, err := sumFile(g.file(exeName)); err != nil || len(cur) > 0 && sum != g.st.Written[exeName] {
			cur = map[string]string{} // replaced by a game update
		}
		return obj{"settings": s, "switches": sw, "patches": patches, "chosen": cur, "byMods": g.st.ByMods, "problem": probe, "file": optionsPath(), "logos": g.logosSkipped() && (cur["intro"] != "" || no["intro"] != ""), "half": g.logosSkipped() && cur["intro"] == "" && no["intro"] == "", "cannot": no, "ownOptions": own, "folder": g.Dir, "levels": levels, "heroes": heroes, "devRoom": g.hasDevRoom(), "hud": g.st.Hud, "hudSizes": hudSizes, "hudKeys": hudKeys, "wind": g.wind(), "noWind": g.windRel() == ""}, nil
	case "saveEngine":
		if r.Values["patch/borderless"] != "" {
			r.Values["FullScreen/Value"] = "false" // it has no effect in full screen
		}
		if r.Values["patch/mouse"] != "" && r.Values["EnableMouse/Value"] != "" {
			r.Values["EnableMouse/Value"] = "true"
		}
		if err := g.putSettings(r.Values); err != nil {
			return nil, err
		}
		for _, s := range switches {
			if v, ok := r.Values["switch/"+s.ID]; ok {
				g.st.Switches[s.ID] = v
			}
		}
		want := map[string]string{}
		switch r.Values["logos"] {
		case "true":
			want["intro"] = "on"
			if p, err := g.original(exeName); err == nil { // the logos can be skipped with any program
				if b, err := os.ReadFile(p); err == nil && cannot(b)["intro"] != "" {
					want["intro"] = ""
				}
			}
		case "keep":
			want["intro"] = g.st.Patches["intro"]
		}
		for _, p := range patches {
			if v := r.Values["patch/"+p.ID]; v != "" && !p.Hidden {
				want[p.ID] = v
			}
		}
		if want["intro"] == "" {
			delete(want, "intro")
		}
		g.keepForMods(want)
		fresh := g.st.Steady == "" // then it comes on by itself now, and nobody has said no to it
		same := len(want) == len(g.st.Patches) && (len(want) == 0 || g.st.PatchVersion == patchVersion)
		for k, v := range want {
			same = same && g.st.Patches[k] == v
		}
		if sum, err := sumFile(g.file(exeName)); err == nil && len(want) > 0 && sum != g.st.Written[exeName] {
			same = false
		}
		if !same {
			if err := g.setPatches(want); err != nil {
				return nil, err
			}
		}
		if _, ok := r.Values["patch/steady"]; ok && len(want) > 0 && !(fresh && want["steady"] == "") {
			g.st.Steady = "said"
		}
		g.st.PatchVersion = patchVersion
		if v := r.Values["logos"]; v == "true" || v == "false" {
			if err := g.skipLogos(v == "true"); err != nil {
				return nil, err
			}
		}
		return nil, g.save()
	case "launch":
		return nil, g.launch(r.ID, r.Glob)
	case "debug":
		return g.debugState(), nil
	case "setWind":
		return nil, g.setWind(r.Value)
	case "setHud":
		return nil, g.setHud(r.Hud)
	case "setDebug":
		return nil, g.setDebug(r.Value)
	case "crash":
		return g.crashText(r.ID)
	case "dropCrashes":
		return nil, g.dropCrashes()
	case "showCrashes":
		return nil, showFolder(g.crashDir())
	case "saves":
		return a.saveList(), nil
	case "openSave":
		return a.saveView(r.Path)
	case "writeSave":
		if r.Save == nil {
			return nil, errors.New("nothing to save")
		}
		if err := a.writeSave(r.Path, r.Sum, r.Save); err != nil {
			return nil, err
		}
		return a.saveView(r.Path)
	case "restoreSave":
		if err := a.restoreSave(r.Path, r.Sum, r.ID); err != nil {
			return nil, err
		}
		return a.saveView(r.Path)
	case "showMods":
		return nil, showFolder(g.modDir())
	}
	return nil, errors.New("unknown request")
}

var textsPerPage = 100

type textLine struct {
	Key  string  `json:"key"`
	Text string  `json:"text"`
	Was  *string `json:"was,omitempty"`
	Mark *Mark   `json:"mark,omitempty"`
}

func (a *App) check() (any, error) {
	ms, err := a.g.enabledMods()
	if err != nil {
		return nil, err
	}
	rep, _ := compile(a.g, ms)
	return a.reportView(rep, ms, a.g.st.Choices), nil
}

func levelFile(l string) bool {
	switch filepath.Ext(l) {
	case ".spawns", ".zoneinfo", ".cameras", ".clusters", ".puzzles", ".audio", ".ai":
		return true
	}
	return false
}

func (a *App) reloadIf(id string) error {
	if a.g.st.Editing == id {
		return a.startEdit(id)
	}
	return nil
}

func browse(dir, ext string) (any, error) {
	if dir == "" {
		return obj{"dir": "", "dirs": drives(), "files": []string{}}, nil
	}
	dir = filepath.Clean(dir)
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s", dir)
	}
	ds, fs := []string{}, []string{}
	for _, e := range es {
		p := filepath.Join(dir, e.Name())
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			if !strings.HasPrefix(e.Name(), "$") && !strings.HasPrefix(e.Name(), ".") {
				ds = append(ds, p)
			}
		} else if ext != "" && strings.EqualFold(filepath.Ext(p), ext) {
			fs = append(fs, p)
		}
	}
	up := filepath.Dir(dir)
	if up == dir {
		up = ""
	}
	return obj{"dir": dir, "up": up, "dirs": ds, "files": fs, "game": isGameDir(dir)}, nil
}

func (a *App) texture(name string, now, others bool) ([]byte, error) {
	h, err := entryHash(name)
	if err != nil {
		return nil, err
	}
	b, err := a.g.entry(h)
	if err != nil {
		return nil, err
	}
	if o, ok := a.over[h]; ok && now {
		b = o
	}
	if others {
		b = a.others().out[h]
	}
	t, err := openSqx(b)
	if err != nil {
		return nil, err
	}
	return pngOf(t)
}

func (a *App) putTexture(name string, d []byte) error {
	if a.edit == nil {
		return errors.New("choose or create a mod to edit first")
	}
	h, err := entryHash(name)
	if err != nil {
		return err
	}
	o, err := a.g.entry(h)
	if err != nil {
		return err
	}
	if _, err := replaceSqx(o, d, false); err != nil {
		return err
	}
	ext := ".png"
	if isDDS(d) {
		ext = ".dds"
	}
	fn := "textures/" + strings.TrimSuffix(safeName(name), filepath.Ext(name)) + ext
	a.edit.drop("file", name, "")
	a.edit.section("file", name, true).Ops = []*Op{{Path: "from", Op: "=", Val: fn}}
	a.edit.Files[fn] = d
	return a.saveEdit()
}

func (a *App) importMod(d []byte) (*Mod, error) {
	m, err := decodeMod(d)
	if err != nil {
		return nil, err
	}
	a.g.slim(m)
	if err := a.dropOlder(m); err != nil {
		return nil, err
	}
	if have := a.sameMod(m); have != nil {
		return have, nil
	}
	return m, a.takeMod(m)
}

// takeMod adds a mod that came from somewhere. One that can do more than set
// values, or says it is by somebody it is not, stays off until it is allowed.
func (a *App) takeMod(m *Mod) error {
	m.warn = a.g.risks(m)
	m.poses = m.posing()
	if err := a.newMod(m); err != nil {
		return err
	}
	if len(m.warn) == 0 && !m.poses {
		return nil
	}
	a.g.st.Enabled[m.ID] = false
	return a.g.save()
}

const ownAuthor = "Hexam Editor"

// formerNames are those that mods of this program had before.
var formerNames = map[string]string{"View toggle unlocked": "first person that stays"}

// dropOlder takes earlier versions of a mod that comes with this program out of
// the list. Two of them at once do not work.
func (a *App) dropOlder(m *Mod) error {
	if !m.genuine() { // anybody can write this name
		return nil
	}
	for _, x := range a.g.mods() {
		n := strings.ToLower(x.Name)
		if i := strings.LastIndexByte(n, ' '); i > 0 && strings.Trim(n[i+1:], "0123456789") == "" {
			n = n[:i] // the number a second one gets
		}
		old := n == strings.ToLower(m.Name) && lower(x.Version, m.Version) || n == formerNames[m.Name] && !lower(m.Version, x.Version)
		if x.Author != ownAuthor || !old {
			continue
		}
		if err := a.removeMod(x.ID); err != nil {
			return err
		}
		m.replaced = true
	}
	return nil
}

// lower compares versions such as 1.9 and 1.10.
func lower(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(x), len(y)); i++ {
		var p, q int
		if i < len(x) {
			p, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			q, _ = strconv.Atoi(y[i])
		}
		if p != q {
			return p < q
		}
	}
	return false
}

// removeMod takes a mod out of the list. The file is kept until the program
// closes, so a slip can be undone by hand.
func (a *App) removeMod(id string) error {
	g := a.g
	p := g.modPath(id)
	if p == "" {
		return errors.New("this mod no longer exists")
	}
	if err := os.MkdirAll(g.forge("removed"), 0o755); err != nil {
		return err
	}
	if err := os.Rename(p, g.forge("removed", time.Now().Format("20060102-150405-")+filepath.Base(p))); err != nil {
		return err
	}
	delete(g.st.Enabled, id)
	for k, x := range g.st.Choices {
		if x == id {
			delete(g.st.Choices, k)
		}
	}
	if g.st.Editing == id {
		g.st.Editing, a.edit = "", nil
		a.refresh()
	}
	return g.save()
}

// dropRemoved empties the folder of removed mods.
func (g *Game) dropRemoved() { os.RemoveAll(g.forge("removed")) }

// sameMod finds a mod in the list that does exactly the same.
func (a *App) sameMod(m *Mod) *Mod {
	c := m.content()
	for _, x := range a.g.mods() {
		if x.content == c && x.Changes > 0 {
			return &Mod{ID: x.ID, Name: x.Name, Sections: m.Sections, already: true}
		}
	}
	return nil
}

// handler answers only this program's own window: requests need the right
// host name, the cookie set by the start address, and for changes a header
// other sites cannot send.
func (a *App) handler() http.Handler {
	web, _ := fs.Sub(webFS, "web")
	files := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self'; style-src 'self' 'unsafe-inline'")
		if r.Host != a.host {
			http.Error(w, "wrong address", http.StatusForbidden)
			return
		}
		same := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(a.token)) == 1 }
		if t := r.URL.Query().Get("t"); t != "" && r.URL.Path == "/" && same(t) {
			http.SetCookie(w, &http.Cookie{Name: a.cookieName(), Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			// A page that reloads itself, as a strict cookie is not sent on a redirect from outside.
			h.Set("Content-Type", "text/html; charset=utf-8")
			h.Del("Content-Security-Policy")
			io.WriteString(w, `<!doctype html><title>Hexam Editor</title><script>location.replace("/")</script>`)
			return
		}
		c, err := r.Cookie(a.cookieName())
		if err != nil || !same(c.Value) {
			http.Error(w, "This window does not belong to the running editor. Close it and start Hexam Editor again.", http.StatusForbidden)
			return
		}
		a.lastSeen.Store(time.Now().UnixNano())
		p, api := strings.CutPrefix(r.URL.Path, "/api/")
		if !api {
			if r.URL.Path == "/" && readConfig().Dark { // from the first moment, without a white flash
				b, _ := webFS.ReadFile("web/index.html")
				h.Set("Content-Type", "text/html; charset=utf-8")
				w.Write(bytes.Replace(b, []byte("<html"), []byte(`<html class="dark"`), 1))
				return
			}
			files.ServeHTTP(w, r)
			return
		}
		if p == "alive" {
			a.alive(w, r)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		reply := func(v any, err error) {
			h.Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				v = obj{"error": err.Error()}
			}
			if v == nil {
				v = obj{}
			}
			json.NewEncoder(w).Encode(v)
		}
		if a.g != nil {
			if changed, err := a.g.follow(); err != nil && p != "state" {
				reply(nil, fmt.Errorf("SOLData.baf was replaced and cannot be read now: %w", err))
				return
			} else if changed {
				a.refresh()
			}
		}
		if r.Method == http.MethodGet {
			q := r.URL.Query()
			switch {
			case p == "state":
				reply(a.state(), nil)
			case a.g == nil:
				http.NotFound(w, r)
			case p == "texture":
				b, err := a.texture(q.Get("name"), q.Get("orig") == "", q.Get("others") != "")
				if err != nil {
					reply(nil, err)
					return
				}
				h.Set("Content-Type", "image/png")
				if q.Get("dds") != "" {
					if b, err = a.textureDDS(q.Get("name")); err != nil {
						reply(nil, err)
						return
					}
					h.Set("Content-Type", "application/octet-stream")
					download(h, strings.TrimSuffix(safeName(q.Get("name")), filepath.Ext(q.Get("name")))+".dds")
				} else if q.Get("save") != "" {
					download(h, strings.TrimSuffix(safeName(q.Get("name")), filepath.Ext(q.Get("name")))+".png")
				}
				w.Write(b)
			case p == "sound":
				n, err := strconv.Atoi(q.Get("n"))
				var b []byte
				var name string
				if err == nil {
					b, name, err = a.soundWav(q.Get("bank"), n, q.Get("orig") == "")
				}
				if err != nil {
					reply(nil, err)
					return
				}
				h.Set("Content-Type", "audio/wav")
				if q.Get("save") != "" {
					download(h, safeName(name))
				}
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
			case p == "animation":
				n, err := strconv.Atoi(q.Get("n"))
				var b []byte
				if err == nil {
					var try map[string]string
					if t := q.Get("try"); t != "" {
						err = json.Unmarshal([]byte(t), &try)
					}
					if err == nil {
						b, err = a.animBake(q.Get("name"), n, try)
					}
				}
				if err != nil {
					reply(nil, err)
					return
				}
				h.Set("Content-Type", "application/octet-stream")
				w.Write(b)
			case p == "motion":
				n, _ := strconv.Atoi(q.Get("n"))
				b, file, err := a.motionGLB(q.Get("name"), n, q.Get("body"))
				if err != nil {
					reply(nil, err)
					return
				}
				h.Set("Content-Type", "model/gltf-binary")
				download(h, safeName(file)+".glb")
				w.Write(b)
			case p == "model":
				n := q.Get("name")
				b, err := a.modelGLB(n, q.Get("orig") == "")
				if err != nil {
					reply(nil, err)
					return
				}
				h.Set("Content-Type", "model/gltf-binary")
				download(h, strings.TrimSuffix(safeName(n), filepath.Ext(n))+".glb")
				w.Write(b)
			case p == "original":
				n := q.Get("name")
				b, err := a.g.originalFile(n)
				if q.Get("set") != "" {
					b, err = a.g.animationSet(n)
					n = strings.TrimSuffix(n, filepath.Ext(n)) + ".zip"
				}
				if err != nil {
					reply(nil, err)
					return
				}
				h.Set("Content-Type", "application/octet-stream")
				download(h, safeName(n))
				w.Write(b)
			case p == "export":
				f := a.g.modPath(q.Get("id"))
				b, err := os.ReadFile(f)
				if f == "" || err != nil {
					http.NotFound(w, r)
					return
				}
				h.Set("Content-Type", "application/octet-stream")
				download(h, filepath.Base(f))
				w.Write(b)
			default:
				http.NotFound(w, r)
			}
			return
		}
		if r.Method != http.MethodPost || r.Header.Get("X-Forge") != "1" {
			http.Error(w, "not allowed", http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<30))
		if err != nil {
			reply(nil, errors.New("the file is too large"))
			return
		}
		if (p == "importMod" || p == "putTexture" || p == "putSound" || p == "putModel" || p == "putMotion") && a.g == nil {
			reply(nil, errors.New("choose the game folder first"))
			return
		}
		switch p {
		case "importMod":
			m, err := a.importMod(body)
			if err != nil {
				reply(nil, err)
				return
			}
			reply(obj{"id": m.ID, "name": m.Name, "changes": m.changes(), "already": m.already, "replaced": m.replaced, "risks": m.warn, "poses": m.poses, "link": m.Link}, nil)
		case "putTexture":
			reply(nil, a.putTexture(r.URL.Query().Get("name"), body))
		case "putMotion":
			n, _ := strconv.Atoi(r.URL.Query().Get("n"))
			reply(a.putMotion(r.URL.Query().Get("name"), n, r.URL.Query().Get("body"), body))
		case "putModel":
			reply(a.putModel(r.URL.Query().Get("name"), body))
		case "putSound":
			n, err := strconv.Atoi(r.URL.Query().Get("n"))
			if err == nil {
				err = a.putSound(r.URL.Query().Get("bank"), n, body)
			}
			reply(nil, err)
		default:
			defer func() { // say what happened, where the window would only see a broken connection
				if x := recover(); x != nil {
					reply(nil, fmt.Errorf("something went wrong in the editor (%v). Please report it", x))
				}
			}()
			var q req
			if len(bytes.TrimSpace(body)) > 0 {
				if err := json.Unmarshal(body, &q); err != nil {
					reply(nil, errors.New("bad request"))
					return
				}
			}
			reply(a.post(p, &q))
		}
	})
}

func download(h http.Header, name string) {
	h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
}

// alive stays open as long as the window does.
func (a *App) alive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	f, ok := w.(http.Flusher)
	if !ok {
		return
	}
	a.windows.Add(1)
	defer func() { a.windows.Add(-1); a.lastSeen.Store(time.Now().UnixNano()) }()
	for {
		if _, err := io.WriteString(w, ": here\n\n"); err != nil {
			return
		}
		f.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

// dropWindow removes what the browser wrote for the window. It lets go of its
// files a little after the window has closed. Its lock file cannot be removed
// while another window is open, and then nothing is touched. It ends early, and
// says so, when the program is started again meanwhile.
func dropWindow(dir string, wait time.Duration, asked <-chan struct{}) (again bool) {
	if filepath.Base(dir) != "HexamEditor" {
		return false
	}
	for end := time.Now().Add(wait); ; {
		if err := os.Remove(filepath.Join(dir, "window", "lockfile")); err == nil || errors.Is(err, os.ErrNotExist) {
			if os.RemoveAll(filepath.Join(dir, "window")) == nil {
				os.Remove(dir) // only when nothing else is in it
				end = time.Time{}
			}
		}
		if time.Now().After(end) {
			select {
			case <-asked:
				return true
			default:
				return false
			}
		}
		select {
		case <-asked:
			return true
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// stay runs until the window has been closed for a while. When the program is
// started a second time, asked says so, and this one shows its window again.
func (a *App) stay(after, tick time.Duration, asked <-chan struct{}, show func()) {
	opened := time.Now()
	open := func() {
		a.lastSeen.Store(0)
		opened = time.Now()
		show()
	}
	for {
		select {
		case <-asked:
			if a.lastSeen.Load() != 0 || time.Since(opened) > 15*time.Second { // else it is just coming up
				open()
			}
			continue
		case <-time.After(tick):
		}
		s := a.lastSeen.Load()
		if s == 0 || a.windows.Load() != 0 || time.Since(time.Unix(0, s)) <= after {
			continue
		}
		a.mu.Lock() // let a running change finish
		if a.g != nil {
			a.g.dropRemoved()
		}
		if !dropWindow(filepath.Dir(windowDir()), 15*time.Second, asked) {
			return // still locked, so nothing can begin
		}
		a.mu.Unlock()
		open()
	}
}

// cookieName is a different one for each port, as browsers do not keep the
// cookies of two ports apart.
func (a *App) cookieName() string {
	_, port, _ := strings.Cut(a.host, ":")
	return "forge" + port
}
