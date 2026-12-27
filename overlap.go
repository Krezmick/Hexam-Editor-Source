package main

// Where several mods change the same thing. Setting a value throws away what
// another mod did to it, which is a clash. Multiplying or adding builds on the
// other change, and the same value twice does no harm.

import (
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Touch is what one mod does to one value, text, sound or file.
type Touch struct {
	ID, Mod   string
	Op, Given string // as in the mod; several steps are joined
	Value     string // what it was after this mod
	Lost      bool   // has no effect, because another mod wins
	skipped   bool
	before    string
}

// Overlap is one place, with every mod that changes it, in order.
type Overlap struct {
	Kind, Where, Path string
	Was               string
	Touches           []*Touch
	clash             bool
	chosen            bool
	key               string // instead of Path, when that is only a description
	back              string // the value to return to after a change that was not taken
	f                 *Field
}

type Shared struct {
	Where string   `json:"where"`
	Mods  []string `json:"mods"`
}

func (m *Mod) key() string {
	if m.ID != "" {
		return m.ID
	}
	return m.Name
}

// Key names the place in the list of choices.
func (o *Overlap) Key() string {
	p := o.key
	if p == "" {
		p = o.Path
	}
	return o.Kind + "|" + strings.ToLower(o.Where) + "|" + p
}

func (o *Overlap) find(id string) *Touch {
	for _, t := range o.Touches {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// everyClash is the choice for all places without one of their own.
const everyClash = "*"

func (o *Overlap) choice(choices map[string]string) string {
	if c, ok := choices[o.Key()]; ok && o.find(c) != nil {
		return c
	}
	return choices[everyClash]
}

// set records a change and says whether it takes effect. When it does not,
// back is the value from before this mod.
func (o *Overlap) set(m *Mod, op, given, before, value string, choices map[string]string) bool {
	id := m.key()
	if len(o.Touches) == 0 {
		o.Was = before
	}
	t := o.find(id)
	if t == nil {
		t = &Touch{ID: id, Mod: m.Name, before: before}
		o.Touches = append(o.Touches, t)
	}
	whole := op == "=" || op == "file"
	if whole || t.Op == "" {
		t.Op, t.Given = op, given
	} else {
		t.Given += ", then " + opWord(op) + given
	}
	if t.skipped {
		o.back = before
		return false
	}
	t.Value = value
	if !whole {
		return true
	}
	if c := o.choice(choices); c != "" && c != id {
		if w := o.find(c); w != nil && !w.Lost {
			o.chosen = true
			t.Lost, t.skipped = true, true
			if w.Value != value {
				o.clash = true
			}
			o.back = t.before
			return false
		}
	}
	for _, x := range o.Touches {
		if x != t && !x.Lost && x.Value != value {
			x.Lost, o.clash = true, true
		}
	}
	return true
}

func opWord(op string) string {
	return map[string]string{"*=": "times ", "+=": "plus ", "-=": "minus ", "=": "set to "}[op]
}

func (r *Report) sortOverlaps(all []*Overlap) {
	for _, o := range all {
		if len(o.Touches) < 2 {
			continue
		}
		same := true
		for _, t := range o.Touches {
			same = same && (t.Op == "=" || t.Op == "file") && t.Value == o.Touches[0].Value
		}
		switch {
		case o.clash:
			r.Conflicts = append(r.Conflicts, o)
		case same:
			r.Agreed = append(r.Agreed, o)
		default:
			r.Combined = append(r.Combined, o)
		}
	}
	for _, l := range [][]*Overlap{r.Conflicts, r.Combined, r.Agreed} {
		sort.SliceStable(l, func(i, j int) bool {
			a, b := l[i], l[j]
			if x, y := strings.ToLower(a.Where), strings.ToLower(b.Where); x != y {
				return x < y
			}
			return a.Path < b.Path
		})
	}
}

// ------------------------------------------------------------ for the window

type touchView struct {
	ID    string `json:"id"`
	Mod   string `json:"mod"`
	Does  string `json:"does"`  // "times 2"; empty when it sets a value
	Value string `json:"value"` // with the name of an item or text
	Lost  bool   `json:"lost"`
}

type spotView struct {
	Key     string      `json:"key"`
	Title   string      `json:"title"` // Grotesque
	File    string      `json:"file"`  // MON_Grotesque.sol
	What    string      `json:"what"`  // CStats > HitPoints
	Path    string      `json:"path"`
	Was     string      `json:"was"`
	Final   string      `json:"final"`
	Chosen  bool        `json:"chosen"`
	Settled bool        `json:"settled"` // somebody has decided who wins
	Touches []touchView `json:"touches"`
}

type modView struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Works int      `json:"works"` // changes in places other mods change too, that count
	Lost  int      `json:"lost"`
	Total int      `json:"total"`
	Open  int      `json:"open"` // clashes nobody has decided
	With  []string `json:"with"` // the other mods in those
}

const spotMax = 400

func (a *App) spotViews(in []*Overlap) []spotView {
	out := []spotView{}
	items := map[int]string(nil)
	for _, o := range in[:min(len(in), spotMax)] {
		v := spotView{Key: o.Key(), File: o.Where, Path: o.Path, What: o.Path, Title: prettyName(o.Where), Was: o.Was, Chosen: o.chosen}
		shown := func(s string) string {
			if o.f != nil {
				f := *o.f
				f.Value = s
				if h := a.hint(&f); h != "" {
					return s + " (" + h + ")"
				}
			}
			return s
		}
		switch o.Kind {
		case "data":
			p := splitPath(o.Path)
			if len(p) > 1 && p[0] == "Group" {
				p = p[1:]
			}
			if len(p) > 1 && p[len(p)-1] == "Number Value" {
				p = p[:len(p)-1]
			}
			if len(p) > 2 {
				if m := itemNode.FindStringSubmatch(p[1]); m != nil {
					if items == nil {
						items = a.itemNames()
					}
					n := atoi(m[1])
					v.Title = p[1]
					if items[n] != "" {
						v.Title = items[n] + " (" + p[1] + ")"
					}
					p = p[2:]
				}
			}
			v.What = joinPath(p)
			v.Was = shown(o.Was)
		case "text":
			v.Title, v.What = "Text "+o.Path, languageOf(o.Where)
		case "xml":
			v.Title = o.Where
		case "sound":
			v.Title, v.What, v.Was = "Sound "+o.Path, strings.TrimSuffix(o.Where, filepath.Ext(o.Where)), ""
		case "shader":
			v.Title, v.What, v.Was = "Shader "+o.Where, "The whole shader", ""
		case "picture":
			v.Title, v.What, v.Was = "Picture "+o.Where, "The whole picture", ""
		case "model":
			v.Title, v.What, v.Was = "Model "+o.Where, "The shape", ""
		case "animation":
			v.Title, v.What, v.Was = "Animations of "+strings.TrimSuffix(o.Where, filepath.Ext(o.Where)), o.Path, ""
		case "script":
			v.Title, v.What, v.Was = headOf(o.Where), "The whole script function", ""
		case "file":
			v.Title, v.What, v.Was = o.Where, "The whole file", ""
		}
		for _, t := range o.Touches {
			x := touchView{ID: t.ID, Mod: t.Mod, Lost: t.Lost, Value: shown(t.Value)}
			switch {
			case t.Op == "values":
				x.Value = "changes single values in it"
			case o.Kind == "sound":
				x.Value = "its own sound"
			case o.Kind == "picture":
				x.Value = "its own picture"
			case o.Kind == "model":
				x.Value = "its own shape"
			case o.Kind == "animation" && strings.HasSuffix(o.Path, "from"):
				x.Value = "its own movement"
			case o.Kind == "shader":
				x.Value = "its own shader"
			case o.Kind == "script":
				x.Value = "its own version"
			case o.Kind == "file":
				x.Value = "its own file"
			case t.Op != "=":
				x.Does = opWord(t.Op) + t.Given
			}
			if !t.Lost {
				v.Final = x.Value
			}
			v.Touches = append(v.Touches, x)
		}
		out = append(out, v)
	}
	return out
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' || n > 1<<24 {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func languageOf(file string) string {
	for i, l := range []string{"English", "Japanese", "German", "French", "Spanish", "Italian", "Russian"} {
		if strings.EqualFold(file, "Strings."+string(rune('1'+i))+".dat") {
			return l
		}
	}
	return file
}

// reportView is the report with everything the window shows about overlaps.
func (a *App) reportView(r *Report, mods []*Mod, choices map[string]string) obj {
	lost, works := map[string]int{}, map[string]int{}
	for _, l := range [][]*Overlap{r.Conflicts, r.Combined, r.Agreed} {
		for _, o := range l {
			for _, t := range o.Touches {
				if t.Lost {
					lost[t.ID]++
				} else {
					works[t.ID]++
				}
			}
		}
	}
	open := openClashes(r, choices)
	undecided, with := map[string]int{}, map[string][]string{}
	for _, o := range open {
		for _, t := range o.Touches {
			undecided[t.ID]++
			for _, x := range o.Touches {
				if x != t && !slices.Contains(with[t.ID], x.Mod) {
					with[t.ID] = append(with[t.ID], x.Mod)
				}
			}
		}
	}
	clashes := slices.Clone(r.Conflicts) // those to decide first
	sort.SliceStable(clashes, func(i, j int) bool { return !clashes[i].settled(choices) && clashes[j].settled(choices) })
	views := a.spotViews(clashes)
	for i := range views {
		views[i].Settled = clashes[i].settled(choices)
	}
	ms := []modView{}
	for _, m := range mods {
		ms = append(ms, modView{m.key(), m.Name, works[m.key()], lost[m.key()], m.changes(), undecided[m.key()], with[m.key()]})
	}
	shared := r.Shared
	if shared == nil {
		shared = []Shared{}
	}
	return obj{"errors": r.Errors, "warnings": r.Warnings, "files": r.Files, "values": r.Values, "sounds": r.Sounds, "shaders": len(r.effects), "scripts": len(r.scripts), "note": r.note,
		"conflicts": views, "combined": a.spotViews(r.Combined), "agreed": a.spotViews(r.Agreed), "shared": shared[:min(len(shared), spotMax)],
		"counts": obj{"conflicts": len(r.Conflicts), "open": len(open), "combined": len(r.Combined), "agreed": len(r.Agreed), "shared": len(r.Shared)},
		"mods":   ms, "favourite": choices[everyClash], "own": ownChoices(choices)}
}

func ownChoices(c map[string]string) int {
	n := len(c)
	if c[everyClash] != "" {
		n--
	}
	return n
}
