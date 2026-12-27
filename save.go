package main

// Saved games. A slot folder holds sudeki.fish (the game itself) and
// fluffy.bunny (the line shown in the load menu). sudeki.fish is a 0x200 byte
// header that starts with the size of the data, then 0x280000 bytes of data
// without any checksum:
//
//	0x0000  u32 15, the version
//	0x0004  four records of 100 bytes, who is there: place, name at +32, at +96 whether it is an ally
//	0x0194  u8 how many
//	0x01e0  u32 money, at most 99999
//	0x01e4  999 bag records: u16 item, u8 count, u8 place among items of its type
//	0x1394  u32 size of the monster book, which starts at 0x1914
//	then    files: u8 name length, name, u32 size, contents; a zero byte ends them
//	        *.purse is the state of a map, PC_*.SOL is a hero
//	then    u32 count and count pairs of u32
//
// Values are changed in place, so the file never changes its size or layout.

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	saveHead    = 0x200
	saveData    = 0x280000
	saveParty   = 0x194
	partyMax    = 4
	saveMoney   = 0x1e0
	saveBag     = 0x1e4
	saveBagMax  = 999
	saveBookLen = 0x1394
	saveBook    = 0x1914
	moneyMax    = 99999
	saveName    = "sudeki.fish"
	labelName   = "fluffy.bunny"
	keepBackups = 30
)

type saveBlob struct {
	name     string
	at, size int
}

type SaveGame struct {
	raw   []byte
	d     []byte // raw after the header
	blobs []saveBlob
	hurt  string // why the list of files could not be read to its end
}

type bagItem struct{ id, count, place int }

var errSave = errors.New("this is not a complete Sudeki save (sudeki.fish), or it comes from another version of the game")

func parseSave(raw []byte) (*SaveGame, error) {
	le := binary.LittleEndian
	if len(raw) != saveHead+saveData || le.Uint32(raw) != saveData || le.Uint32(raw[saveHead:]) != 15 {
		return nil, errSave
	}
	s := &SaveGame{raw: raw, d: raw[saveHead:]}
	// From here on a save that is damaged still opens, with what can be read.
	n := le.Uint32(s.d[saveBookLen:])
	if n > saveData-saveBook-16 {
		s.hurt = "the size of the monster book is wrong"
		return s, nil
	}
	stop := func(o int) (*SaveGame, error) {
		s.hurt = fmt.Sprintf("the list of maps and heroes breaks off at %x", saveHead+o)
		if len(s.blobs) > 0 {
			s.hurt += ", after " + s.blobs[len(s.blobs)-1].name
		}
		return s, nil
	}
	for o := saveBook + int(n); ; {
		if o+5 > saveData {
			return stop(o)
		}
		l := int(s.d[o])
		if l == 0 {
			if int64(le.Uint32(s.d[o+1:]))*8 > int64(saveData-o-5) || le.Uint32(s.d[o+1:]) == 0 && len(s.blobs) == 0 {
				return stop(o)
			}
			return s, nil
		}
		if l > 127 || o+1+l+4 > saveData || s.d[o+l] != 0 {
			return stop(o)
		}
		name := string(s.d[o+1 : o+l])
		size := int64(le.Uint32(s.d[o+1+l:]))
		if size > int64(saveData-o-5-l) || strings.ContainsAny(name, "\\/\x00") {
			return stop(o)
		}
		o += 1 + l + 4
		s.blobs = append(s.blobs, saveBlob{name, o, int(size)})
		o += int(size)
	}
}

// party is who was there when the game was saved.
func (s *SaveGame) party() (n int, names []string) {
	n = int(s.d[saveParty])
	for i := 0; i < min(n, partyMax); i++ {
		r := s.d[4+100*i:]
		name, _, _ := strings.Cut(string(r[32:96]), "\x00")
		names = append(names, name)
	}
	return n, names
}

func (s *SaveGame) money() int { return int(binary.LittleEndian.Uint32(s.d[saveMoney:])) }

func (s *SaveGame) bag() []bagItem {
	var out []bagItem
	for i := 0; i < saveBagMax; i++ {
		r := s.d[saveBag+4*i:]
		if r[2] != 0 {
			out = append(out, bagItem{int(binary.LittleEndian.Uint16(r)), int(r[2]), int(r[3])})
		}
	}
	return out
}

func (s *SaveGame) putBag(b []bagItem) {
	clear(s.d[saveBag : saveBag+4*saveBagMax])
	for i, x := range b {
		r := s.d[saveBag+4*i:]
		binary.LittleEndian.PutUint16(r, uint16(x.id))
		r[2], r[3] = byte(x.count), byte(x.place)
	}
}

func (s *SaveGame) hero(name string) (saveBlob, []*Node, []*Field, error) {
	for _, b := range s.blobs {
		if b.name == name && heroSave.MatchString(name) {
			t, err := parseTagged(s.d[b.at : b.at+b.size])
			if err != nil {
				return b, nil, nil, fmt.Errorf("the record of %s cannot be read", name)
			}
			return b, t, fieldsOf(t), nil
		}
	}
	return saveBlob{}, nil, nil, fmt.Errorf("%s is not in this save", name)
}

var heroSave = regexp.MustCompile(`(?i)^PC_\w+\.sol$`)

// slotsOf is how many different items of a type the game keeps, by the number
// of the type in the game's list. A place beyond that would damage its memory.
func slotsOf(kind int) int {
	switch {
	case kind == 1, kind == 2, kind >= 35 && kind <= 38, kind == 40:
		return 99
	case kind >= 4 && kind <= 7:
		return 12
	case kind >= 18 && kind <= 22:
		return 8
	case kind >= 8 && kind <= 17, kind >= 23 && kind <= 32:
		return 1
	case kind == 33, kind == 34:
		return 200
	}
	return 0
}

type itemInfo struct {
	name, typ string
	kind      int // number of the type, 0 when unknown
	limit     int
}

func (a *App) itemInfos() map[int]itemInfo {
	out := map[int]itemInfo{}
	_, c, err := a.treeNow(nameHash(itemsFile))
	if err != nil {
		return out
	}
	var kinds []string
	if s := schema["Item Type"]; len(s) > 0 {
		kinds = s[0].Enum
	}
	names := a.itemNames()
	for _, g := range groupsWhere(c, nil, func(f *Field) bool { return itemNode.MatchString(f.Name) }) {
		n, _ := strconv.Atoi(itemNode.FindStringSubmatch(g.f.Name)[1])
		i := itemInfo{name: names[n], limit: 1}
		for _, p := range []string{"Item type", "Item Type"} {
			if h := match(g.f.Kids, []string{"**", p}); len(h) > 0 && i.typ == "" {
				i.typ = h[0].f.Value
			}
		}
		for k, t := range kinds {
			if t == i.typ {
				i.kind = k
			}
		}
		if h := match(g.f.Kids, []string{"**", "Inventory Capacity"}); len(h) > 0 {
			if v, err := strconv.Atoi(h[0].f.Value); err == nil {
				i.limit = max(1, min(v, 255))
			}
		}
		out[n] = i
	}
	return out
}

// changeBag puts the wanted counts into the bag. Items keep their place, and
// new ones get the first free place of their type, as in the game.
func changeBag(bag []bagItem, want map[int]int, info map[int]itemInfo) ([]bagItem, error) {
	var out []bagItem
	have := map[int]bool{}
	for _, b := range bag {
		n, ok := want[b.id]
		have[b.id] = true
		if ok && n != b.count {
			if n == 0 {
				continue
			}
			if err := okCount(b.id, n, info); err != nil {
				return nil, err
			}
			b.count = n
		}
		out = append(out, b)
	}
	ids := make([]int, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if have[id] || want[id] == 0 {
			continue
		}
		i, ok := info[id]
		if !ok || slotsOf(i.kind) == 0 {
			return nil, fmt.Errorf("item %d cannot be put into the bag", id)
		}
		if err := okCount(id, want[id], info); err != nil {
			return nil, err
		}
		used := map[int]bool{}
		for _, b := range out {
			o, ok := info[b.id]
			if !ok {
				return nil, fmt.Errorf("the bag holds item %d, which the game data do not have. Remove it first, or put back the mod it came from", b.id)
			}
			if o.kind == i.kind {
				used[b.place] = true
			}
		}
		at := 0
		for used[at] {
			at++
		}
		if at >= slotsOf(i.kind) || len(out) >= saveBagMax {
			return nil, fmt.Errorf("there is no room for %s: the game keeps at most %d different items of this kind", i.name, slotsOf(i.kind))
		}
		out = append(out, bagItem{id, want[id], at})
	}
	// The game writes the bag sorted by type and place.
	sort.SliceStable(out, func(x, y int) bool {
		p, q := info[out[x].id].kind, info[out[y].id].kind
		return p < q || p == q && out[x].place < out[y].place
	})
	return out, nil
}

func okCount(id, n int, info map[int]itemInfo) error {
	i, ok := info[id]
	if !ok {
		i = itemInfo{name: fmt.Sprintf("Item %d", id), limit: 99}
	}
	if n < 0 || n > i.limit {
		return fmt.Errorf("%s: the game lets you carry 0 to %d", i.name, i.limit)
	}
	return nil
}

// ------------------------------------------------------------ hero values

type saveStat struct {
	name, path string
	max        float64
}

var saveStats = []saveStat{
	{"Level", "Level", 99}, {"Experience", "ExperiencePointValue", 9999999}, {"Unspent advancement points", "AdvancementPoints", 999},
	{"Hit points", "HitPoints", 99999}, {"Max hit points", "Maximum HitPoints", 99999},
	{"Skill points", "SkillPoints", 99999}, {"Max skill points", "Maximum SkillPoints", 99999},
	{"Power", "Power", 999}, {"Essence", "Essence", 999},
}

var gearPaths = [][2]string{{"Weapon", "Group > CCharacterWeapon > Current Item ID"}, {"Armour", "Group > CEquipped > Armour Item ID"}}

var bonusName = regexp.MustCompile(`^AbilityBonus(.+?)(Tal|Alice|Buki|Elco)$`)

// skillOwner is the ending of the ability names of a hero. Those of the Shadow
// World have the abilities of the one they are the shadow of.
func skillOwner(file string) string {
	f := strings.ToUpper(file)
	for _, n := range [][2]string{{"TAL", "Tal"}, {"AILISH", "Alice"}, {"BUKI", "Buki"}, {"ELCO", "Elco"},
		{"KAZEL", "Tal"}, {"ALEXINE", "Alice"}, {"NICO", "Buki"}, {"CAFU", "Elco"}} {
		if strings.Contains(f, n[0]) {
			return n[1]
		}
	}
	return ""
}

func (a *App) levelCount(file string) int {
	n := 0
	if _, c, err := a.treeNow(nameHash(file)); err == nil {
		for _, h := range match(c, splitPath("** > Experience Table > *")) {
			if m := levelNo.FindStringSubmatch(h.f.Name); m != nil && m[1] == "XP" {
				n++
			}
		}
	}
	return n
}

type SaveValue struct {
	Key     string      `json:"key"`
	Name    string      `json:"name"`
	Value   string      `json:"value"`
	Max     float64     `json:"max"`
	Help    string      `json:"help,omitempty"`
	Options [][2]string `json:"options,omitempty"`
	field   *Field
}

type SaveHero struct {
	File   string       `json:"file"`
	Name   string       `json:"name"`
	Stats  []*SaveValue `json:"stats"`
	Gear   []*SaveValue `json:"gear"`
	Skills []*SaveValue `json:"skills"`
	Error  string       `json:"error,omitempty"`
}

// heroView lists what can be edited. bag limits the gear to what is carried.
func (a *App) heroView(file string, fs []*Field, bag []bagItem, info map[int]itemInfo) *SaveHero {
	h := &SaveHero{File: file, Name: prettyName(file), Stats: []*SaveValue{}, Gear: []*SaveValue{}, Skills: []*SaveValue{}} // the page wants lists, also empty ones
	one := func(path string) *Field {
		if m := match(fs, splitPath(path)); len(m) == 1 && m[0].f.isNumber() {
			return m[0].f
		}
		return nil
	}
	for _, s := range saveStats {
		f := one("Group > CStats > " + s.path + " > Number Value")
		if f == nil || len(f.node.Val) != 4 {
			continue
		}
		f.Kind = "f32" // small whole numbers do not show it
		f.Value = showValue("f32", f.node.Val)
		v := &SaveValue{Key: s.path, Name: s.name, Value: f.Value, Max: s.max, field: f}
		if s.path == "Level" {
			if n := a.levelCount(file); n > 1 {
				v.Max = float64(n - 1) // the game looks one step ahead in its table
			}
			v.Help = "Only the number. Hit points, skill points and the rest do not follow."
		}
		h.Stats = append(h.Stats, v)
	}
	for _, g := range gearPaths {
		f := one(g[1])
		if f == nil {
			continue
		}
		v := &SaveValue{Key: g[0], Name: g[0], Value: f.Value, field: f}
		id, _ := strconv.Atoi(f.Value)
		now, ok := info[id]
		if ok && now.kind > 0 {
			for _, b := range bag {
				if i := info[b.id]; i.kind == now.kind {
					v.Options = append(v.Options, [2]string{strconv.Itoa(b.id), i.name})
				}
			}
		}
		h.Gear = append(h.Gear, v)
	}
	own := skillOwner(file)
	_, ab, _ := a.treeNow(nameHash("character.abilities"))
	for _, m := range match(fs, splitPath("Group > CCharacterExperience > Current Skill Levels > *")) {
		n := bonusName.FindStringSubmatch(m.f.Name)
		if n == nil || n[2] != own || !m.f.isNumber() {
			continue
		}
		v := &SaveValue{Key: m.f.Name, Name: n[1], Value: m.f.Value, field: m.f}
		if g := groupsWhere(ab, nil, func(f *Field) bool { return f.Name == m.f.Name }); len(g) > 0 {
			if f := child(g[0].f, "Name"); f != nil {
				if t := a.hint(f); t != "" {
					v.Name = t
				}
			}
			if f := child(g[0].f, "Max advances"); f != nil {
				v.Max, _ = strconv.ParseFloat(f.Value, 64)
			}
		}
		h.Skills = append(h.Skills, v)
	}
	return h
}

// heroOrNote keeps one record that cannot be read from hiding the others.
func (a *App) heroOrNote(s *SaveGame, file string, info map[int]itemInfo) (h *SaveHero) {
	bad := func(why any) *SaveHero {
		return &SaveHero{File: file, Name: prettyName(file), Stats: []*SaveValue{}, Gear: []*SaveValue{}, Skills: []*SaveValue{}, Error: fmt.Sprint(why)}
	}
	defer func() {
		if x := recover(); x != nil {
			h = bad(x)
		}
	}()
	_, _, fs, err := s.hero(file)
	if err != nil {
		return bad(err)
	}
	return a.heroView(file, fs, s.bag(), info)
}

func (v *SaveValue) set(s string) error {
	s = strings.TrimSpace(s)
	if s == v.Value {
		return nil
	}
	if v.Options != nil {
		for _, o := range v.Options {
			if o[0] == s {
				return v.field.set("=", s)
			}
		}
		return fmt.Errorf("%s: choose something from the bag that this hero can use", v.Name)
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n != float64(int64(n)) {
		return fmt.Errorf("%s must be a whole number", v.Name)
	}
	lo := 0.0
	if v.Key == "Level" || strings.HasPrefix(v.Key, "Maximum HitPoints") || v.Key == "HitPoints" {
		lo = 1
	}
	if n < lo || n > v.Max {
		return fmt.Errorf("%s must be between %g and %g", v.Name, lo, v.Max)
	}
	return v.field.set("=", s)
}

// ------------------------------------------------------- changing a save

type saveEdit struct {
	Money  string                       `json:"money"`
	Bag    map[string]int               `json:"bag"`    // item number to count, only what changed
	Heroes map[string]map[string]string `json:"heroes"` // file, then key to value
	Repair bool                         `json:"repair"` // see partyMax
}

func (a *App) editSave(s *SaveGame, e *saveEdit) error {
	if e.Repair && s.d[saveParty] > partyMax {
		// What was written behind the fourth has been overwritten since, so
		// there is nothing to lose.
		s.d[saveParty] = partyMax
	}
	info := a.itemInfos()
	if e.Money != "" && e.Money != strconv.Itoa(s.money()) {
		n, err := strconv.Atoi(strings.TrimSpace(e.Money))
		if err != nil || n < 0 || n > moneyMax {
			return fmt.Errorf("Money must be between 0 and %d", moneyMax)
		}
		binary.LittleEndian.PutUint32(s.d[saveMoney:], uint32(n))
	}
	if len(e.Bag) > 0 {
		want := map[int]int{}
		for k, n := range e.Bag {
			id, err := strconv.Atoi(k)
			if err != nil || id < 0 || id > 998 {
				return fmt.Errorf("%q is not an item number", k)
			}
			want[id] = n
		}
		b, err := changeBag(s.bag(), want, info)
		if err != nil {
			return err
		}
		s.putBag(b)
	}
	bag := s.bag()
	carried := map[string]bool{}
	for _, b := range bag {
		carried[strconv.Itoa(b.id)] = true
	}
	known := map[string]bool{}
	for _, b := range s.blobs {
		if !heroSave.MatchString(b.name) {
			continue
		}
		known[b.name] = true
		_, tree, fs, err := s.hero(b.name)
		if err != nil {
			if len(e.Heroes[b.name]) > 0 {
				return err
			}
			continue
		}
		h := a.heroView(b.name, fs, bag, info)
		left := map[string]string{}
		for k, v := range e.Heroes[b.name] {
			left[k] = v
		}
		for _, v := range append(append(append([]*SaveValue{}, h.Stats...), h.Skills...), h.Gear...) {
			if n, ok := left[v.Key]; ok {
				if err := v.set(n); err != nil {
					return fmt.Errorf("%s: %w", h.Name, err)
				}
				delete(left, v.Key)
			}
		}
		for k := range left {
			return fmt.Errorf("%s has no value called %q", h.Name, k)
		}
		for _, p := range [][2]string{{"HitPoints", "Maximum HitPoints"}, {"SkillPoints", "Maximum SkillPoints"}} {
			var v [2]float64
			for _, x := range h.Stats {
				for i := range p {
					if x.Key == p[i] {
						v[i] = f32Of(x.field.node.Val)
					}
				}
			}
			if len(e.Heroes[b.name]) > 0 && v[0] > v[1] {
				return fmt.Errorf("%s: %s cannot be higher than the maximum (%g)", h.Name, map[string]string{"HitPoints": "Hit points", "SkillPoints": "Skill points"}[p[0]], v[1])
			}
		}
		for _, g := range h.Gear {
			id := showValue("i32", g.field.node.Val)
			if n, ok := e.Bag[id]; ok && n == 0 || !carried[id] && e.Heroes[b.name][g.Key] != "" {
				i, _ := strconv.Atoi(id)
				return fmt.Errorf("%s is using %s. Choose another %s first", h.Name, info[i].name, strings.ToLower(g.Name))
			}
		}
		n := buildTagged(tree)
		if len(n) != b.size {
			return errors.New("the record of " + h.Name + " would change its size")
		}
		copy(s.d[b.at:], n)
	}
	for n := range e.Heroes {
		if !known[n] {
			return fmt.Errorf("%s is not in this save", n)
		}
	}
	return nil
}

// --------------------------------------------------------- files on disk

func savesDir() string { return filepath.Join(filepath.Dir(optionsPath()), "Save") }

func saveSum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b))[:32] }

// readSave opens only a file called sudeki.fish of the right size.
func readSave(p string) (*SaveGame, error) {
	if !strings.EqualFold(filepath.Base(p), saveName) {
		return nil, errors.New("choose a file called " + saveName)
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s", p)
	}
	if st.Size() != saveHead+saveData {
		return nil, errSave
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s", p)
	}
	return parseSave(b)
}

// saveLabel is the place and playing time shown in the game's load menu.
func saveLabel(dir string) (place, played string) {
	b, err := os.ReadFile(findFold(dir, labelName))
	if err != nil || len(b) < saveHead+0x1b8+4 {
		return "", ""
	}
	var u []uint16
	for i := saveHead + 0x1b8; i+1 < len(b) && len(u) < 120; i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	place, played, _ = strings.Cut(string(utf16.Decode(u)), "\n")
	clean := func(s string) string {
		return strings.TrimSpace(strings.Map(func(r rune) rune {
			if r < 32 || r == 0xfffd {
				return -1
			}
			return r
		}, s))
	}
	return clean(place), clean(played)
}

func (a *App) saveList() any {
	type slot struct {
		Path   string `json:"path"`
		Name   string `json:"name"`
		Place  string `json:"place"`
		Played string `json:"played"`
		When   string `json:"when"`
		t      time.Time
	}
	out := []slot{}
	dir := savesDir()
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		p := findFold(filepath.Join(dir, e.Name()), saveName)
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		s := slot{Path: p, Name: slotName(e.Name()), When: st.ModTime().Format("2 Jan 2006 15:04"), t: st.ModTime()}
		s.Place, s.Played = saveLabel(filepath.Dir(p))
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].t.After(out[j].t) })
	return obj{"slots": out, "dir": dir}
}

func slotName(dir string) string {
	if n, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(dir), "SAVESLOT")); err == nil {
		return fmt.Sprintf("Slot %d", n+1)
	}
	return dir
}

func (a *App) saveView(p string) (any, error) {
	s, err := readSave(p)
	if err != nil {
		return nil, err
	}
	info := a.itemInfos()
	type item struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Group string `json:"group"`
		Count int    `json:"count"`
		Limit int    `json:"limit"`
	}
	bag, all := []item{}, []item{}
	for _, b := range s.bag() {
		i, ok := info[b.id]
		if !ok {
			i = itemInfo{name: fmt.Sprintf("Item %d", b.id), limit: 99}
		}
		bag = append(bag, item{b.id, i.name, itemGroup(i.typ), b.count, max(i.limit, b.count)})
	}
	for id, i := range info {
		if slotsOf(i.kind) > 0 && i.typ != "QuestDummy" {
			all = append(all, item{id, i.name, itemGroup(i.typ), 0, i.limit})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		x, y := all[i], all[j]
		if x.Group != y.Group {
			return x.Group < y.Group
		}
		if x.Name != y.Name {
			return x.Name < y.Name
		}
		return x.ID < y.ID
	})
	heroes := []*SaveHero{}
	for _, b := range s.blobs {
		if !heroSave.MatchString(b.name) {
			continue
		}
		heroes = append(heroes, a.heroOrNote(s, b.name, info))
	}
	place, played := saveLabel(filepath.Dir(p))
	n, party := s.party()
	return obj{"party": party, "partyCount": n, "partyMax": partyMax, "hurt": s.hurt, "path": p, "name": slotName(filepath.Base(filepath.Dir(p))), "sum": saveSum(s.raw), "money": strconv.Itoa(s.money()), "moneyMax": moneyMax,
		"bag": bag, "items": all, "heroes": heroes, "place": place, "played": played, "backups": a.saveBackups(p), "running": len(runningGames()) > 0}, nil
}

// backupDir belongs to one save file, so saves of the same name do not mix.
func (a *App) saveBackupDir(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	return a.g.forge("backup", "saves", slug(filepath.Base(filepath.Dir(abs)))+"-"+saveSum([]byte(strings.ToLower(abs)))[:6])
}

type saveBackup struct {
	ID    string `json:"id"`
	When  string `json:"when"`
	Place string `json:"place"`
	Time  string `json:"played"`
}

var backupID = regexp.MustCompile(`^\d{8}-\d{6}(-\d+)?$`)

func (a *App) saveBackups(p string) []saveBackup {
	out := []saveBackup{}
	d := a.saveBackupDir(p)
	es, _ := os.ReadDir(d)
	for i := len(es) - 1; i >= 0; i-- {
		n := es[i].Name()
		if !backupID.MatchString(n) || !exists(filepath.Join(d, n, saveName)) {
			continue
		}
		t, _ := time.Parse("20060102-150405", n[:15])
		b := saveBackup{ID: n, When: t.Format("2 Jan 2006 15:04:05")}
		b.Place, b.Time = saveLabel(filepath.Join(d, n))
		out = append(out, b)
	}
	return out
}

// keepSave copies the save as it is now, unless the newest copy is the same.
func (a *App) keepSave(p string, raw []byte) error {
	d := a.saveBackupDir(p)
	old := a.saveBackups(p)
	if len(old) > 0 {
		if b, err := os.ReadFile(filepath.Join(d, old[0].ID, saveName)); err == nil && bytes.Equal(b, raw) {
			return nil
		}
	}
	id := time.Now().Format("20060102-150405")
	for i := 2; exists(filepath.Join(d, id)); i++ {
		id = id[:15] + "-" + strconv.Itoa(i)
	}
	to := filepath.Join(d, id)
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	if l := findFold(filepath.Dir(p), labelName); exists(l) {
		if err := copyFile(l, filepath.Join(to, labelName)); err != nil {
			return err
		}
	}
	if err := writeFileAtomic(filepath.Join(to, saveName), raw); err != nil {
		return err
	}
	if b, err := os.ReadFile(filepath.Join(to, saveName)); err != nil || !bytes.Equal(b, raw) {
		return errors.New("the backup of the save could not be checked, so nothing was changed")
	}
	// The very first copy always stays.
	for i := keepBackups - 1; i < len(old)-1; i++ {
		os.RemoveAll(filepath.Join(d, old[i].ID))
	}
	return nil
}

// openForChange reads a save and makes sure it is the one that was shown.
func openForChange(p, sum string) (*SaveGame, error) {
	s, err := readSave(p)
	if err != nil {
		return nil, err
	}
	if saveSum(s.raw) != sum {
		return nil, errors.New("the game has written this save since you opened it. Open it again, then make your changes")
	}
	return s, nil
}

func (a *App) writeSave(p, sum string, e *saveEdit) error {
	s, err := openForChange(p, sum)
	if err != nil {
		return err
	}
	before := append([]byte{}, s.raw...)
	if err := a.editSave(s, e); err != nil {
		return err
	}
	if bytes.Equal(before, s.raw) {
		return nil
	}
	if _, err := parseSave(s.raw); err != nil || len(s.raw) != len(before) {
		return errors.New("the changed save did not pass its check, so nothing was written")
	}
	if err := a.keepSave(p, before); err != nil {
		return fmt.Errorf("no backup could be made, so nothing was changed (%v)", err)
	}
	if err := writeFileAtomic(p, s.raw); err != nil {
		return fmt.Errorf("could not write the save. Close the game and try again (%v)", err)
	}
	return nil
}

func (a *App) restoreSave(p, sum, id string) error {
	if !backupID.MatchString(id) {
		return errors.New("that backup does not exist")
	}
	cur, err := openForChange(p, sum)
	if err != nil {
		return err
	}
	d := filepath.Join(a.saveBackupDir(p), id)
	old, err := readSave(filepath.Join(d, saveName))
	if err != nil {
		return err
	}
	label, lerr := os.ReadFile(filepath.Join(d, labelName))
	if err := a.keepSave(p, cur.raw); err != nil {
		return fmt.Errorf("no backup could be made, so nothing was changed (%v)", err)
	}
	if err := writeFileAtomic(p, old.raw); err != nil {
		return fmt.Errorf("could not write the save. Close the game and try again (%v)", err)
	}
	if lerr == nil {
		return writeFileAtomic(findFold(filepath.Dir(p), labelName), label)
	}
	return nil
}
