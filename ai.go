package main

// How monsters, bosses and the companions decide what to do. The game gives
// each a list of behaviours. Read from Sudeki.exe: a behaviour that rests
// (Cooldown) or is passed over by chance (Fallthrough chance) counts as 0, all
// others count as much as their Weight. "Weighted Random" draws one, each as
// likely as its share; "Weighted Max" takes the largest; "Sequenced" goes on to
// the next one, "Priority" takes the first that does not count as 0. It lasts
// until it is done, or for its Timeout.

import (
	"errors"
	"fmt"
	"strings"
)

type aiRow struct {
	Entry string   `json:"entry"`
	Name  string   `json:"name"`
	Group string   `json:"group"`
	N     int      `json:"n"`
	Mine  int      `json:"mine"`
	Mods  []string `json:"mods,omitempty"`
}

const aiGroup = "CAiUnit"

func isState(f *Field) bool { return child(f, "State Name") != nil }

// aiPart finds the behaviours in a file.
func aiPart(fs []*Field) (at []string, unit *Field, states []groupAt) {
	for _, x := range groupsWhere(fs, nil, func(f *Field) bool { return f.Name == aiGroup }) {
		return x.path, x.f, groupsWhere(x.f.Kids, x.path, isState)
	}
	return
}

func aiKind(n string) string {
	switch k := entities.Layout[n]; k {
	case "", "Monster":
		return "Enemies"
	case "Boss":
		return "Bosses"
	case "Ally":
		return "Allies"
	}
	return "Heroes"
}

func (a *App) aiList() any {
	rows := []aiRow{}
	names := a.others().names
	for _, n := range a.entityFiles(append([]string{"Monster", "Boss", "Ally"}, heroKinds...)...) {
		h := nameHash(n)
		b, c, err := a.treeNow(h)
		if err != nil {
			continue
		}
		at, _, states := aiPart(c)
		if len(states) == 0 {
			continue
		}
		r := aiRow{Entry: n, Name: a.ownerName(n, c), Group: aiKind(n), N: len(states)}
		r.Mine, _, r.Mods = a.tallyOf(h, b, c).under(joinPath(at), names)
		rows = append(rows, r)
	}
	return obj{"rows": rows, "rules": a.aiRules(), "tunes": aiTunes}
}

type aiState struct {
	Path   string  `json:"path"`
	Kind   string  `json:"kind"`
	Fields []*View `json:"fields"`
}

func (a *App) aiUnit(entry string) (any, error) {
	h, err := entryHash(entry)
	if err != nil {
		return nil, err
	}
	_, c, err := a.treeNow(h)
	if err != nil {
		return nil, err
	}
	at, unit, _ := aiPart(c)
	if unit == nil {
		return nil, fmt.Errorf("%s has no behaviours", entry)
	}
	tree, err := a.view(entry, joinPath(at))
	if err != nil {
		return nil, err
	}
	general, states := []*View{}, []aiState{}
	var walk func(l []*View)
	walk = func(l []*View) {
		for _, v := range l {
			if v.Kind != "group" {
				if v.Name != "AI Num States" {
					general = append(general, v)
				}
				continue
			}
			kind := ""
			for _, k := range v.Kids {
				if k.Name == "State Name" {
					kind = k.Value
				}
			}
			if kind == "" {
				walk(v.Kids)
				continue
			}
			s := aiState{Path: v.Path, Kind: kind}
			for _, k := range v.Kids {
				if k.Kind != "group" && k.Name != "State Name" && k.Name != "Name" {
					s.Fields = append(s.Fields, k)
				}
			}
			states = append(states, s)
		}
	}
	walk(tree)
	own := false // changes for this one alone, not from a rule for many
	if a.edit != nil {
		if s := a.edit.section("data", a.g.nameOf(h), false); s != nil {
			for _, o := range s.Ops {
				own = own || !o.note && contains(splitPath(o.Path), aiGroup)
			}
		}
	}
	return obj{"own": own, "entry": a.g.nameOf(h), "name": a.ownerName(entry, c), "group": aiKind(a.g.nameOf(h)), "general": general, "states": states}, nil
}

// ------------------------------------------------------------ ready-made

// aiRule is one change, by a for a little and by b for a lot. "raise" adds to a
// limit in each file by itself: -1 and 255 stand for no limit there, and one
// more than that would mean nobody.
type aiRule struct{ state, field, op, a, b string }

type aiTune struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Says  string `json:"says"`
	Hero  bool   `json:"hero"`
	rules []aiRule
}

func (r aiRule) path() string {
	p := "** > " + aiGroup + " > ** > "
	if r.state != "" {
		p += "*{State Name=" + r.state + "} > "
	}
	return p + r.field
}

var aiTunes = func() []aiTune {
	each := func(field, op, a, b string, states ...string) (l []aiRule) {
		for _, s := range states {
			l = append(l, aiRule{s, field, op, a, b})
		}
		return
	}
	join := func(l ...[]aiRule) (out []aiRule) {
		for _, x := range l {
			out = append(out, x...)
		}
		return
	}
	hits := []string{"CombatMeleeAttack", "CombatMissileAttack", "CombatDoubleAttack", "BossAttack", "BossAttackMissile"}
	waits := []string{"IdleWait", "AwareWatchCombat", "AwareBackOff", "CombatOnGuard", "CombatBackOff"}
	near := []string{"AwareCloseIn", "AwareForceIn", "AwareBargeThrough", "CombatCloseIn"}
	flees := []string{"AwareRouted", "CombatRouted", "CombatFlee", "AwareBackOff", "CombatBackOff"}
	return []aiTune{
		{"bold", "Attack more", "Chooses attacks more often, waits less, and rests less between them.", false,
			join(each("Weight", "*=", "1.4", "2", hits...), each("Cooldown", "*=", "0.7", "0.4", hits...), each("Weight", "*=", "0.75", "0.4", waits...))},
		{"calm", "Attack less", "Waits, guards and steps back more often, and attacks less.", false,
			join(each("Weight", "*=", "0.75", "0.5", hits...), each("Weight", "*=", "1.4", "2", waits...))},
		{"gang", "Gang up", "More of them attack one hero at the same time, and fewer stand and watch.", false,
			join([]aiRule{{"", "Max attackers on target", "raise", "1", "3"}, {"", "Max ranged attackers on target", "raise", "1", "3"}}, each("Weight", "*=", "0.75", "0.4", "AwareWatchCombat"))},
		{"counter", "Counter more", "Answers your attacks with a counter or a riposte more often.", false,
			[]aiRule{{"", "Counter chance", "+=", "0.1", "0.25"}, {"", "Repost chance", "+=", "0.1", "0.25"}}},
		{"chase", "Close in faster", "Comes up to you more often and rests less before it does so again.", false,
			join(each("Weight", "*=", "1.4", "2", near...), each("Cooldown", "*=", "0.7", "0.4", near...))},
		{"brave", "Never back off", "Does not step back or run away.", false, each("Weight", "=", "0", "0", flees...)},
		{"fight", "Fight harder", "Attacks again sooner and counters more often while you play somebody else.", true,
			[]aiRule{{"", "Min attack cooldown", "*=", "0.7", "0.4"}, {"", "Max attack cooldown", "*=", "0.7", "0.4"}, {"", "Counter chance", "+=", "0.1", "0.25"}}},
		{"stay", "Stay in the fight", "Retreats and falls back into line less often.", true, each("Weight", "*=", "0.6", "0.3", "Retreat", "Formation")},
		{"safe", "Keep safe", "Retreats more often and lets others attack.", true, join(each("Weight", "*=", "1.4", "2", "Retreat", "Formation"), []aiRule{{"", "Min attack cooldown", "*=", "1.4", "2"}, {"", "Max attack cooldown", "*=", "1.4", "2"}})},
	}
}()

// aiTargets says which files a ready-made change is for.
func aiTargets(entry, who string) ([]string, error) {
	switch who {
	case "":
		return []string{entry}, nil
	case "enemies":
		return []string{"MON_*.sol"}, nil
	case "all":
		return []string{"MON_*.sol", "BOSS_*.sol"}, nil
	case "heroes":
		return []string{"PC_*.sol"}, nil
	}
	return nil, errors.New("unknown choice")
}

// aiTune writes a ready-made change down as rules, instead of those it wrote
// for the same files before. The result says how many values they change.
func (a *App) aiTune(entry, key, who string, lot bool) (any, error) {
	if a.edit == nil {
		return nil, errors.New("choose or create a mod to edit first")
	}
	var t *aiTune
	for i := range aiTunes {
		if aiTunes[i].Key == key {
			t = &aiTunes[i]
		}
	}
	if t == nil {
		return nil, errors.New("unknown choice")
	}
	targets, err := aiTargets(entry, who)
	if err != nil {
		return nil, err
	}
	before, files, id := a.edit.text(), a.edit.Files, a.edit.ID
	n := 0
	for _, g := range targets {
		hs, err := a.g.glob(g)
		if err != nil {
			return nil, err
		}
		for _, r := range t.rules {
			v := r.a
			if lot {
				v = r.b
			}
			found := 0
			for _, h := range hs {
				orig, _, err := a.treeNow(h)
				if err != nil {
					continue
				}
				for _, x := range match(orig, splitPath(r.path())) {
					if r.op != "raise" {
						found++
					} else if was := atoi(x.f.Value); was > 0 && was < 200 {
						a.edit.put("data", a.g.nameOf(h), joinPath(x.path), fmt.Sprint(was+atoi(v)), x.f.Value)
						n++
					}
				}
			}
			a.edit.dropRule(g, r.path())
			if found == 0 {
				continue
			}
			n += found
			a.edit.addRule(g, &Op{Path: r.path(), Op: r.op, Val: v})
		}
	}
	a.edit.prune()
	if n == 0 {
		a.edit, _ = parseMod(before)
		a.edit.Files, a.edit.ID = files, id
		return nil, errors.New("this has none of the behaviours that would be changed")
	}
	rep, _ := compile(a.g, []*Mod{a.edit})
	if len(rep.Errors) > 0 {
		a.edit, _ = parseMod(before)
		a.edit.Files, a.edit.ID = files, id
		return nil, errors.New(rep.Errors[0].Message)
	}
	return obj{"n": n}, a.saveEdit()
}

func (m *Mod) dropRule(target, p string) {
	if s := m.section("data", target, false); s != nil {
		var keep []*Op
		for _, o := range s.Ops {
			if o.note || o.Path != p {
				keep = append(keep, o)
			}
		}
		s.Ops = keep
	}
}

type aiLine struct {
	Target string `json:"target"`
	Path   string `json:"path"`
	Says   string `json:"says"`
}

// aiRules are the rules about behaviour in the mod being edited.
func (a *App) aiRules() []aiLine {
	out := []aiLine{}
	if a.edit == nil {
		return out
	}
	for _, s := range a.edit.Sections {
		for _, o := range s.Ops {
			if s.Kind != "data" || o.note || !strings.Contains(o.Path, "*") || !strings.Contains(o.Path, aiGroup) {
				continue
			}
			p := splitPath(o.Path)
			what := p[len(p)-1]
			if len(p) > 1 && strings.HasPrefix(p[len(p)-2], "*{") {
				_, v, _ := strings.Cut(strings.TrimSuffix(p[len(p)-2], "}"), "=")
				what = v + ", " + what
			}
			out = append(out, aiLine{s.Target, o.Path, what + ": " + map[string]string{"*=": "times ", "+=": "plus ", "-=": "minus ", "=": ""}[o.Op] + o.Val})
		}
	}
	return out
}

// aiReset takes back what the mod does to the behaviour of one file, all rules
// for the files that a pattern means, or everything.
func (a *App) aiReset(target string) error {
	if a.edit == nil {
		return nil
	}
	for _, s := range a.edit.Sections {
		if s.Kind != "data" || target != "" && !strings.EqualFold(s.Target, target) {
			continue
		}
		var keep []*Op
		for _, o := range s.Ops {
			if o.note || !contains(splitPath(o.Path), aiGroup) {
				keep = append(keep, o)
			}
		}
		s.Ops = keep
	}
	a.edit.prune()
	return a.saveEdit()
}
