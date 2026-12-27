package main

// Views of the data for the interface: comparison tables and field trees,
// showing the original value beside the one from the mod being edited.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Cell struct {
	Entry  string   `json:"entry,omitempty"` // when it differs from the row's
	Path   string   `json:"path"`
	Kind   string   `json:"kind"`
	Value  string   `json:"value"`
	Was    string   `json:"was"`
	Enum   []string `json:"enum,omitempty"`
	Locked bool     `json:"locked,omitempty"`
	Mark   *Mark    `json:"mark,omitempty"` // what other mods do to it
}
type Row struct {
	Entry string           `json:"entry"`
	Base  string           `json:"base"`
	Name  string           `json:"name"`
	Sub   string           `json:"sub"`
	Group string           `json:"group"` // for the filter above the table
	Cells map[string]*Cell `json:"cells"`
	// Changes anywhere in it, also where no column shows them.
	Mine   int      `json:"mine"`
	Others int      `json:"others"`
	Mods   []string `json:"mods,omitempty"`
}
type Column struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Path  string `json:"path"` // relative to the row, may use ** and *
	Pick  string `json:"pick,omitempty"`
}
type Table struct {
	Sets    []string    `json:"sets,omitempty"`
	Columns []Column    `json:"columns"`
	Rows    []Row       `json:"rows"`
	Globs   []string    `json:"globs"`  // for "change the whole column"
	Prefix  string      `json:"prefix"` // put before a column's path in such a rule
	Items   [][2]string `json:"items,omitempty"`
	Note    string      `json:"note,omitempty"`
	Others  []string    `json:"others"` // the other mods that are on
}

type colSet struct {
	name string
	cols []Column
}
type tableDef struct {
	sets   []colSet
	globs  []string
	prefix string
	note   string
}

const itemsFile = "items.items"

//go:embed data/entities.json
var entitiesJSON []byte

// entities says what the game's .sol files are, and which hold treasure.
var entities = func() (e struct {
	Layout   map[string]string
	Treasure []string
}) {
	if err := json.Unmarshal(entitiesJSON, &e); err != nil {
		panic(err)
	}
	return
}()

func stat(n string) string { return "** > CStats > " + n + " > Number Value" }

func col(key, label, path string) Column { return Column{Key: key, Label: label, Path: path} }

var statCols = []Column{
	col("lvl", "Level", stat("Level")), col("hp", "Hit points", stat("HitPoints")), col("maxhp", "Max hit points", stat("Maximum HitPoints")),
	col("sp", "Skill points", stat("SkillPoints")), col("maxsp", "Max skill points", stat("Maximum SkillPoints")),
	col("pow", "Power", stat("Power")), col("powm", "Power multiplier", stat("Power Damage Multiplier")),
	col("ess", "Essence", stat("Essence")), col("essm", "Essence multiplier", stat("Essence Damage Multiplier")),
}

var foes = []string{"MON_*.sol", "BOSS_*.sol"}

var tableDefs = func() map[string]tableDef {
	immune := func(prefix string) []Column {
		var c []Column
		for _, n := range []string{"poison", "slow", "freeze", "concussed", "stun", "weaken", "curse", "haste", "boost", "regen", "protect"} {
			c = append(c, col(n, strings.ToUpper(n[:1])+n[1:], prefix+n))
		}
		return c
	}
	var runes []Column
	for i := 0; i < 4; i++ {
		p := fmt.Sprintf("** > Runes > Element%d > ", i)
		id := col(fmt.Sprintf("r%d", i), fmt.Sprintf("Rune in slot %d", i+1), p+"Rune ID")
		id.Pick = "item"
		runes = append(runes, col(fmt.Sprintf("s%d", i), fmt.Sprintf("Slot %d size", i+1), p+"Slot Size"), id)
	}
	drop := col("item", "Item", "Item ID")
	drop.Pick = "item"
	return map[string]tableDef{
		"items": {[]colSet{
			{"Main", []Column{
				col("type", "Type", "** > Item Type"), col("price", "Price", "** > Item Price"),
				col("dmg", "Base damage", "** > Weapon Properties > ** > Base Damage"), col("rnd", "Random damage", "** > Weapon Properties > ** > Random Damage"),
				col("rate", "Firing rate", "** > Weapon Properties > ** > Firing Rate"), col("crit", "Critical bonus", "** > Weapon Properties > ** > Critical Bonus"),
				col("cap", "Carry limit", "** > Inventory Capacity"),
			}},
			{"Rune slots", runes},
			{"Cures", append(immune("** > Cure Status Effects > Cures "), col("who", "Who is affected", "** > Cure Status Effects > Characters Affected"), col("imm", "Immune for", "** > Cure Status Effects > Immunity Duration"))},
		}, []string{itemsFile}, "", "Items are read when the game starts, so changes also show in saved games."},
		"enemies": {[]colSet{
			{"Main", append(append([]Column{}, statCols[:3]...), col("xp", "Experience given", stat("ExperiencePointValue")), statCols[5], statCols[6], statCols[7],
				col("ssr", "Spirit strike resistance", stat("SpiritStrike Resistance")), col("wd", "Weapon damage", "** > Base Weapon Damage"), col("wr", "Random weapon damage", "** > Random Weapon Damage"))},
			{"Behaviour", []Column{
				col("threat", "Threat", "** > CAiUnit > ** > Threat"), col("counter", "Counter chance", "** > CAiUnit > ** > Counter chance"), col("repost", "Riposte chance", "** > CAiUnit > ** > Repost chance"),
				col("range", "Range", "** > AI Attack Style > Range"), col("tmove", "Turn rate, moving", "** > CTurnController > Moving Turn Rate"), col("tatk", "Turn rate, attacking", "** > CTurnController > Attack Turn Rate"),
				col("kb", "Knockbacks in a row", "** > CCombat > ** > Num KnockBacks in Session"), col("lock", "Lock-on radius", "** > CTargeter > Lockon radius"),
			}},
			{"Immune to", immune("** > Status Effect Immunities > ")},
		}, foes, "", "Damage of single attacks is under Attacks."},
		"attacks": {[]colSet{{"", []Column{
			col("dmg", "Base damage", "Base damage"), col("rnd", "Random damage", "Random damage"), col("weapon", "Adds weapon damage", "Uses Weapon Data"),
			col("crit", "Critical chance", "Chance of causing critical hit"), col("critm", "Critical multiplier", "Critical hit damage multiplier"),
			col("up", "Build-up", "Buildup Speed"), col("rec", "Recovery", "Recovery Speed"), col("str", "Strength", "Attack Strength"), col("type", "Type", `Attack Type\s`),
		}}}, foes, "** > CEntityAttacks > Attacks > * > ", "A rule for a whole column covers enemies and bosses, not the heroes."},
		"loot": {[]colSet{{"", []Column{drop, col("chance", "Chance", "Chance of being picked"), col("from", "From story part", "Min Story Block"), col("to", "To story part", "Max Story Block")}}},
			nil, "", "What enemies drop and chests hold."},
		"characters": {[]colSet{{"", statCols}}, []string{"PC_*.sol"}, "", "Saved games keep their own copy of these. Start a new game to see changes."},
		"levels":     {[]colSet{{"", nil}}, nil, "", "Experience needed for each level, and advancement points given."},
		"abilities": {[]colSet{{"", []Column{
			col("who", "Hero", "Restricted to"), col("lvl", "Level needed", "Level Requirement"), col("cost", "Base cost", "Base Cost"), col("max", "Max advances", "Max advances"),
			col("mod", "Bonus per advance", "Modifier 1"), col("pre", "Needs first", "PreRequisite"),
		}}}, []string{"character.abilities"}, "** > ", ""},
	}
}()

var itemNode = regexp.MustCompile(`^Item (\d+)$`)
var textField = regexp.MustCompile(`(?i)(name|desc|text|description)`)
var itemField = regexp.MustCompile(`^(Item ID|Rune ID|Current Item ID)$`)
var enemyFile = regexp.MustCompile(`(?i)^(MON|BOSS)_.*\.sol$`)

func (a *App) treeNow(h uint32) (base, cur []*Field, err error) {
	t, err := a.g.tree(h)
	if err != nil {
		return nil, nil, err
	}
	base = fieldsOf(t)
	cur = base
	if o, ok := a.over[h]; ok {
		if t, err := parseTagged(o); err == nil {
			cur = fieldsOf(t)
		}
	}
	return base, cur, nil
}

// itemNames maps item numbers to names, as the mod being edited has them.
func (a *App) itemNames() map[int]string {
	if a.items != nil {
		return a.items
	}
	a.items = map[int]string{}
	_, c, err := a.treeNow(nameHash(itemsFile))
	if err != nil {
		return a.items
	}
	for _, i := range groupsWhere(c, nil, func(f *Field) bool { return itemNode.MatchString(f.Name) }) {
		n, _ := strconv.Atoi(itemNode.FindStringSubmatch(i.f.Name)[1])
		a.items[n] = a.itemName(i.f)
	}
	return a.items
}

func (a *App) itemName(f *Field) string {
	if h := match(f.Kids, []string{"**", "Item Name"}); len(h) > 0 {
		if h[0].f.Kind == "text" {
			return h[0].f.Value
		}
		if s := a.hint(h[0].f); s != "" {
			return s
		}
	}
	return f.Name
}

func (a *App) itemList() [][2]string {
	m := a.itemNames()
	ids := make([]int, 0, len(m))
	for n := range m {
		ids = append(ids, n)
	}
	sort.Slice(ids, func(i, j int) bool {
		if x, y := strings.ToLower(m[ids[i]]), strings.ToLower(m[ids[j]]); x != y {
			return x < y
		}
		return ids[i] < ids[j]
	})
	out := [][2]string{{"-1", "Nothing"}}
	for _, n := range ids {
		out = append(out, [2]string{strconv.Itoa(n), fmt.Sprintf("%s (%d)", m[n], n)})
	}
	return out
}

func (a *App) hint(f *Field) string {
	if !f.isNumber() {
		return ""
	}
	v, err := strconv.ParseFloat(f.Value, 64)
	if err != nil || v < 0 {
		return ""
	}
	if itemField.MatchString(f.Name) {
		return a.itemNames()[int(v)]
	}
	if v < 1 || !textField.MatchString(f.Name) {
		return ""
	}
	return a.g.textByID()[int(v)]
}

type groupAt struct {
	path []string
	f    *Field
}

func groupsWhere(fs []*Field, at []string, want func(*Field) bool) []groupAt {
	var out []groupAt
	for _, f := range fs {
		if f.Kind != "group" {
			continue
		}
		p := append(at[:len(at):len(at)], f.Name)
		if want(f) {
			out = append(out, groupAt{p, f})
			continue
		}
		out = append(out, groupsWhere(f.Kids, p, want)...)
	}
	return out
}

func child(f *Field, name string) *Field {
	for _, k := range f.Kids {
		if k.Name == name {
			return k
		}
	}
	return nil
}

// ownerName is the name the game shows for a character, if it has one.
func (a *App) ownerName(file string, fs []*Field) string {
	for _, p := range []string{"** > CStats > NameStringID", "** > CStats > CompendiumNameID > Number Value"} {
		if h := match(fs, splitPath(p)); len(h) > 0 {
			if v, err := strconv.ParseFloat(h[0].f.Value, 64); err == nil && v >= 1 {
				if s := a.g.textByID()[int(v)]; s != "" && len(s) < 60 {
					return s
				}
			}
		}
	}
	if h := match(fs, splitPath("** > CStats > Name > String Value")); len(h) > 0 && strings.TrimSpace(h[0].f.Value) != "" && !strings.EqualFold(h[0].f.Value, "none") {
		return h[0].f.Value
	}
	return prettyName(file)
}

// entityFiles lists .sol files of the given kinds that this game has.
func (a *App) entityFiles(kinds ...string) []string {
	want := map[string]bool{}
	for _, k := range kinds {
		want[k] = true
	}
	seen := map[uint32]bool{}
	var out []string
	add := func(n string) {
		if h := nameHash(n); !seen[h] && a.g.has(h) {
			seen[h] = true
			out = append(out, a.g.nameOf(h))
		}
	}
	for n, l := range entities.Layout {
		if want[l] {
			add(n)
		}
	}
	if want["Monster"] {
		for _, n := range a.g.names {
			if _, known := entities.Layout[n]; !known && enemyFile.MatchString(n) {
				add(n)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

var heroKinds = []string{"Tal", "Ailish", "Buki", "Elco", "DarkTal", "DarkAilish", "DarkBuki", "DarkElco"}

func (a *App) table(cat, set string) (*Table, error) {
	d, ok := tableDefs[cat]
	if !ok {
		return nil, fmt.Errorf("unknown list %q", cat)
	}
	cs := d.sets[0]
	t := &Table{Globs: d.globs, Prefix: d.prefix, Note: d.note, Rows: []Row{}, Others: a.others().names}
	for _, s := range d.sets {
		if len(d.sets) > 1 {
			t.Sets = append(t.Sets, s.name)
		}
		if s.name == set {
			cs = s
		}
	}
	t.Columns = cs.cols
	for _, c := range cs.cols {
		if c.Pick == "item" {
			t.Items = a.itemList()
		}
	}
	var marks tally // of the file being read
	cell := func(entry string, base []string, was, now []*Field, path string) *Cell {
		x, y := match(was, splitPath(path)), match(now, splitPath(path))
		if len(x) == 0 || len(y) == 0 {
			return nil
		}
		f := x[0].f
		p := joinPath(append(base[:len(base):len(base)], x[0].path...))
		return &Cell{Path: p, Mark: marks.others[p], Kind: f.Kind, Value: y[0].f.Value, Was: f.Value, Enum: f.Enum, Locked: f.Locked}
	}
	add := func(r Row, base []string, was, now []*Field) {
		r.Base, r.Cells = joinPath(base), map[string]*Cell{}
		for _, c := range t.Columns {
			if v := cell(r.Entry, base, was, now, c.Path); v != nil {
				r.Cells[c.Key] = v
			}
		}
		r.Mine, r.Others, r.Mods = marks.under(r.Base, t.Others)
		if len(r.Cells) > 0 {
			t.Rows = append(t.Rows, r)
		}
	}
	switch cat {
	case "items", "abilities":
		file := d.globs[0]
		b, c, err := a.treeNow(nameHash(file))
		if err != nil {
			return nil, err
		}
		marks = a.tallyOf(nameHash(file), b, c)
		want := func(f *Field) bool { return itemNode.MatchString(f.Name) }
		if cat == "abilities" {
			want = func(f *Field) bool { return child(f, "Level Requirement") != nil }
		}
		x, y := groupsWhere(b, nil, want), groupsWhere(c, nil, want)
		if len(x) != len(y) {
			return nil, fmt.Errorf("the mod being edited replaces %s with a different layout, so it cannot be shown as a table", file)
		}
		for i := range x {
			r := Row{Entry: file, Name: x[i].f.Name, Sub: x[i].f.Name}
			if cat == "items" {
				r.Name = a.itemName(y[i].f)
				if h := match(y[i].f.Kids, []string{"**", "Item Type"}); len(h) > 0 {
					r.Group = itemGroup(h[0].f.Value)
				}
			} else {
				if n := child(y[i].f, "Name"); n != nil {
					if s := a.hint(n); s != "" {
						r.Name = s
					}
				}
				if n := child(y[i].f, "Restricted to"); n != nil {
					r.Group = n.Value
				}
			}
			add(r, x[i].path, x[i].f.Kids, y[i].f.Kids)
		}
	case "levels":
		return a.levelTable(t)
	default:
		var files []string
		switch cat {
		case "characters":
			files = a.entityFiles(heroKinds...)
		case "enemies":
			files = a.entityFiles("Monster", "Boss")
		case "attacks":
			files = a.entityFiles(append([]string{"Monster", "Boss", "Ally"}, heroKinds...)...)
		case "loot":
			for _, n := range entities.Treasure {
				if a.g.has(nameHash(n)) {
					files = append(files, n)
				}
			}
		}
		for _, n := range files {
			b, c, err := a.treeNow(nameHash(n))
			if err != nil {
				continue
			}
			marks = a.tallyOf(nameHash(n), b, c)
			who := a.ownerName(n, c)
			kind := entities.Layout[n]
			switch kind {
			case "", "Monster":
				kind = "Enemies"
			case "Boss":
				kind = "Bosses"
			case "Ally":
				kind = "Allies"
			default:
				kind = "Heroes"
			}
			if cat == "enemies" || cat == "characters" {
				r := Row{Entry: n, Name: who, Sub: n}
				if cat == "enemies" {
					r.Group = kind
				}
				add(r, nil, b, c)
				continue
			}
			key := "Attack Name"
			if cat == "loot" {
				key = "Chance of being picked"
				if entities.Layout[n] == "" && !enemyFile.MatchString(n) {
					kind = "Chests and objects"
				}
			}
			want := func(f *Field) bool { return child(f, key) != nil && (cat == "loot" || child(f, "Base damage") != nil) }
			x, y := groupsWhere(b, nil, want), groupsWhere(c, nil, want)
			if len(x) != len(y) {
				continue
			}
			for i := range x {
				r := Row{Entry: n, Name: who, Sub: n, Group: kind}
				if cat == "attacks" {
					r.Name = child(y[i].f, key).Value
					r.Sub = who + ", " + n
				}
				add(r, x[i].path, x[i].f.Kids, y[i].f.Kids)
			}
		}
	}
	return t, nil
}

func itemGroup(t string) string {
	for _, p := range []string{"Weapon", "Armour", "Trade", "Quest"} {
		if strings.HasPrefix(t, p) {
			return map[string]string{"Weapon": "Weapons", "Armour": "Armour", "Trade": "Trade goods", "Quest": "Quest items"}[p]
		}
	}
	if t == "Stat" {
		return "Consumables and effects"
	}
	return "Other"
}

var levelNo = regexp.MustCompile(`^(XP|AAP)\[(\d+)\]$`)

// levelTable has a row per level and two columns per hero.
func (a *App) levelTable(t *Table) (*Table, error) {
	rows := map[int]*Row{}
	top := -1
	for _, n := range a.entityFiles(heroKinds...) {
		b, c, err := a.treeNow(nameHash(n))
		if err != nil {
			continue
		}
		x, y := match(b, splitPath("** > Experience Table > *")), match(c, splitPath("** > Experience Table > *"))
		if len(x) == 0 || len(x) != len(y) {
			continue
		}
		who := prettyName(n)
		marks := a.otherValues(nameHash(n))
		for i := range x {
			m := levelNo.FindStringSubmatch(x[i].f.Name)
			if m == nil {
				continue
			}
			l, _ := strconv.Atoi(m[2])
			if rows[l] == nil {
				rows[l] = &Row{Entry: n, Name: fmt.Sprintf("Step %d", l), Cells: map[string]*Cell{}}
				top = max(top, l)
			}
			p := joinPath(x[i].path)
			if k := marks[p]; k != nil {
				rows[l].Others++
				for _, m := range k.Mods {
					if !contains(rows[l].Mods, m) {
						rows[l].Mods = append(rows[l].Mods, m)
					}
				}
			}
			if x[i].f.Value != y[i].f.Value {
				rows[l].Mine++
			}
			rows[l].Cells[m[1]+n] = &Cell{Entry: n, Path: p, Mark: marks[p], Kind: x[i].f.Kind, Value: y[i].f.Value, Was: x[i].f.Value}
		}
		t.Columns = append(t.Columns, Column{Key: "XP" + n, Label: who + " XP"}, Column{Key: "AAP" + n, Label: who + " points"})
	}
	for l := 0; l <= top; l++ {
		if rows[l] != nil {
			t.Rows = append(t.Rows, *rows[l])
		}
	}
	return t, nil
}

func prettyName(n string) string {
	n = strings.TrimSuffix(strings.TrimSuffix(n, ".sol"), ".SOL")
	if i := strings.IndexByte(n, '_'); i >= 0 && !strings.HasPrefix(strings.ToUpper(n), "BOSS") && !strings.HasPrefix(strings.ToUpper(n), "ELITE") {
		n = n[i+1:]
	}
	ws := strings.Fields(strings.ReplaceAll(n, "_", " "))
	for i, w := range ws {
		if len(w) > 2 && w == strings.ToUpper(w) || i == 0 && w == strings.ToLower(w) {
			w = strings.ToLower(w)
			ws[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(ws, " ")
}

type View struct {
	Name   string   `json:"name"`
	Path   string   `json:"path"`
	Kind   string   `json:"kind"`
	Value  string   `json:"value"`
	Was    *string  `json:"was,omitempty"`
	Enum   []string `json:"enum,omitempty"`
	Lo     string   `json:"lo,omitempty"`
	Hi     string   `json:"hi,omitempty"`
	Hint   string   `json:"hint,omitempty"`
	Sure   bool     `json:"sure"`
	Locked bool     `json:"locked"`
	Mark   *Mark    `json:"mark,omitempty"`
	Kids   []*View  `json:"kids,omitempty"`
}

func (a *App) view(entry, under string) ([]*View, error) {
	h, err := entryHash(entry)
	if err != nil {
		return nil, err
	}
	b, c, err := a.treeNow(h)
	if err != nil {
		return nil, err
	}
	was := map[string]string{}
	var walk func(fs []*Field, at string)
	walk = func(fs []*Field, at string) {
		for _, f := range fs {
			if f.Kind == "group" {
				walk(f.Kids, at+f.Name+pathSep)
			} else {
				was[at+f.Name] = f.Value
			}
		}
	}
	walk(b, "")
	marks := a.otherValues(h)
	var conv func(fs []*Field, at string) []*View
	conv = func(fs []*Field, at string) []*View {
		out := []*View{}
		for _, f := range fs {
			v := &View{Name: showName(f), Path: at + f.Name, Kind: f.Kind, Value: f.Value, Enum: f.Enum, Sure: f.Sure, Locked: f.Locked}
			if f.Kind == "group" {
				v.Kids = conv(f.Kids, at+f.Name+pathSep)
			} else {
				if w, ok := was[v.Path]; ok && w != f.Value {
					v.Was = &w
				}
				v.Mark = marks[v.Path]
				v.Hint = a.hint(f)
				if f.Min != nil {
					v.Lo = fmtNum(*f.Min)
				}
				if f.Max != nil {
					v.Hi = fmtNum(*f.Max)
				}
			}
			out = append(out, v)
		}
		return out
	}
	at := ""
	if under != "" {
		for _, s := range splitPath(under) {
			var next *Field
			for _, f := range c {
				if f.Name == s && f.Kind == "group" {
					next = f
				}
			}
			if next == nil {
				return nil, fmt.Errorf("%s has no group %s", entry, under)
			}
			c, at = next.Kids, at+s+pathSep
		}
	}
	return conv(c, at), nil
}

// showName labels a field; numbered list entries also get what they are.
func showName(f *Field) string {
	n := strings.TrimSpace(strings.ReplaceAll(f.Name, `\s`, ""))
	if f.Kind == "group" && (strings.HasPrefix(n, "Element") || strings.HasPrefix(n, "[") || strings.HasPrefix(n, "Key ")) {
		for _, k := range f.Kids {
			if (strings.HasSuffix(k.Name, "Name") || k.Name == "Effect type") && (k.Kind == "text" || k.Kind == "enum") && k.Value != "" {
				return n + ": " + k.Value
			}
		}
	}
	return n
}
