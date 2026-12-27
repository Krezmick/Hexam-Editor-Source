package main

// Folders for long lists. The archives have no folders, only names such as
// SUI_Monster_Grotesque.sqx, so folders are made from the parts of the names.

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type dir struct {
	Name  string // as in a path
	Label string
	Dirs  []*dir
	Items []int // what lies directly in it, as numbers in the list
	Count int   // everything below
}

const dirFull = 40 // a folder with fewer entries is not divided further
const dirMin = 4   // fewer entries of one kind do not get a folder

var lettersDigits = regexp.MustCompile(`^([A-Za-z]+)(\d.*)$`)

// nameParts cuts a name where people would: W049_KazelSword is W, 049, KazelSword.
func nameParts(n string) []string {
	n = strings.TrimSuffix(n, filepath.Ext(n))
	var out []string
	for _, p := range strings.FieldsFunc(n, func(r rune) bool { return r == '_' || r == ' ' || r == '-' || r == '.' }) {
		rest := ""
		if m := lettersDigits.FindStringSubmatch(p); m != nil {
			p, rest = m[1], m[2]
		}
		if len(out) == 0 && len(p) > 3 && len(p) <= 7 && strings.EqualFold(p[:3], "sfx") {
			out = append(out, p[:3])
			p = p[3:]
		}
		out = append(out, p)
		if rest != "" {
			out = append(out, rest)
		}
	}
	return out
}

// group divides the entries by the part of their names at depth.
func (d *dir) group(names []string, parts [][]string, in []int, depth int, labels map[string]string) {
	d.Count = len(in)
	if len(in) <= dirFull {
		d.Items = in
		return
	}
	by := map[string][]int{}
	for _, i := range in {
		k := ""
		if depth < len(parts[i]) {
			k = strings.ToLower(parts[i][depth])
		}
		by[k] = append(by[k], i)
	}
	if len(by) == 1 {
		if _, end := by[""]; !end {
			d.group(names, parts, in, depth+1, labels)
			return
		}
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m := by[k]
		if k == "" || len(m) < dirMin {
			d.Items = append(d.Items, m...)
			continue
		}
		s := &dir{Name: k, Label: spelling(parts, m, depth)}
		if l := labels[k]; depth == 0 && l != "" {
			s.Label = l
		}
		s.group(names, parts, m, depth+1, nil)
		d.Dirs = append(d.Dirs, s)
	}
	d.letters(parts, depth)
	sort.SliceStable(d.Items, func(i, j int) bool { return strings.ToLower(names[d.Items[i]]) < strings.ToLower(names[d.Items[j]]) })
}

// letters puts the small folders and single files of a crowded folder into
// folders from A to Z.
func (d *dir) letters(parts [][]string, depth int) {
	if len(d.Dirs)+len(d.Items) <= 2*dirFull {
		return
	}
	by := map[string]*dir{}
	in := func(s string) *dir {
		k := strings.ToUpper(s[:1])
		if k[0] < 'A' || k[0] > 'Z' {
			k = "0-9"
		}
		if by[k] == nil {
			by[k] = &dir{Name: "=" + strings.ToLower(k), Label: k}
		}
		return by[k]
	}
	var dirs []*dir
	var items []int
	for _, s := range d.Dirs {
		if s.Count >= 2*dirFull || s.Label != "" && strings.Contains(s.Label, "(") {
			dirs = append(dirs, s)
			continue
		}
		l := in(s.Name)
		l.Dirs = append(l.Dirs, s)
		l.Count += s.Count
	}
	for _, i := range d.Items {
		if depth >= len(parts[i]) || parts[i][depth] == "" {
			items = append(items, i)
			continue
		}
		l := in(parts[i][depth])
		l.Items = append(l.Items, i)
		l.Count++
	}
	for _, k := range strings.Split("A B C D E F G H I J K L M N O P Q R S T U V W X Y Z 0-9", " ") {
		if by[k] != nil {
			dirs = append(dirs, by[k])
		}
	}
	d.Dirs, d.Items = dirs, items
}

// spelling is the way most names write this part.
func spelling(parts [][]string, in []int, depth int) string {
	n := map[string]int{}
	best := ""
	for _, i := range in {
		s := parts[i][depth]
		n[s]++
		if n[s] > n[best] || n[s] == n[best] && s < best {
			best = s
		}
	}
	if len(best) > 4 && strings.ToUpper(best) == best { // long words need no capitals
		best = strings.ToLower(best)
	}
	return strings.ToUpper(best[:1]) + best[1:]
}

func groupNames(names []string, in []int, labels map[string]string) *dir {
	parts := make([][]string, len(names))
	for _, i := range in {
		parts[i] = nameParts(names[i])
	}
	d := &dir{}
	d.group(names, parts, in, 0, labels)
	return d
}

// open follows a path such as "sqx/sui/monster" as far as it exists.
func (d *dir) open(path string) (*dir, []crumb) {
	crumbs := []crumb{}
	at := ""
	for _, p := range strings.Split(path, "/") {
		var next *dir
		for _, s := range d.Dirs {
			if s.Name == p {
				next = s
			}
		}
		if next == nil {
			break
		}
		d = next
		at += p + "/"
		crumbs = append(crumbs, crumb{d.Label, strings.TrimSuffix(at, "/")})
	}
	return d, crumbs
}

func (d *dir) all() []int {
	out := append([]int{}, d.Items...)
	for _, s := range d.Dirs {
		out = append(out, s.all()...)
	}
	return out
}

type crumb struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type folder struct {
	Label   string `json:"label"`
	Path    string `json:"path"`
	Count   int    `json:"count"`
	Changed int    `json:"changed"`
	Others  int    `json:"others"` // files other mods change
}

// folders lists the folders in d for the window.
func (d *dir) folders(crumbs []crumb, changed, others func(int) bool) []folder {
	at := ""
	if len(crumbs) > 0 {
		at = crumbs[len(crumbs)-1].Path + "/"
	}
	out := []folder{}
	for _, s := range d.Dirs {
		f := folder{Label: s.Label, Path: at + s.Name, Count: s.Count}
		for _, i := range s.all() {
			if changed(i) {
				f.Changed++
			}
			if others(i) {
				f.Others++
			}
		}
		out = append(out, f)
	}
	return out
}

var typeLabels = map[string]string{
	"sqx": "Textures (.sqx)", "sol": "People, monsters and objects (.sol)", "hom": "Models (.hom)", "xsb": "Sound scripts (.xsb)",
	"xml": "XML files (.xml)", "dat": "Texts and rules (.dat)", "uidata": "Menu layouts (.uidata)", "cameras": "Map cameras (.cameras)",
	"spawns": "Map spawns (.spawns)", "zoneinfo": "Map zones (.zoneinfo)", "puzzles": "Map puzzles (.puzzles)", "audio": "Map sounds (.audio)",
}

var nameLabels = map[string]string{
	"npc": "People (NPC)", "mon": "Monsters (MON)", "boss": "Bosses (BOSS)", "pc": "Heroes (PC)", "sfx": "Effects (SFX)", "sui": "Menus (SUI)",
	"w": "Weapons (W)",
}

// fileTree is the tree of one tab: "files" by type, "texture" by name,
// "level" by map.
type fileTree struct {
	root   *dir
	hashes []uint32
	names  []string
}

func (g *Game) fileTree(cat string) *fileTree {
	if t := g.trees[cat]; t != nil {
		return t
	}
	t := &fileTree{root: &dir{}}
	seen := map[uint32]bool{}
	groups := map[string][]int{}
	var nameless []int
	var loose []bafRec
	for h := range g.loose {
		loose = append(loose, bafRec{Hash: h})
	}
	sort.Slice(loose, func(i, j int) bool { return g.loose[loose[i].Hash] < g.loose[loose[j].Hash] })
	for _, recs := range [][]bafRec{g.sol.Recs, g.fonts.Recs, loose} {
		for _, r := range recs {
			n := g.nameOf(r.Hash)
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(n), "."))
			unnamed := n[0] == '#'
			if seen[r.Hash] || cat == "texture" && (!unnamed && ext != "sqx" || unnamed && g.kindOf(r.Hash) != "texture") || cat == "level" && !levelFile(strings.ToLower(n)) || cat == "xml" && ext != "xml" {
				continue
			}
			seen[r.Hash] = true
			i := len(t.names)
			t.names = append(t.names, n)
			t.hashes = append(t.hashes, r.Hash)
			switch {
			case unnamed:
				nameless = append(nameless, i)
			case cat == "level":
				k := strings.TrimSuffix(n, filepath.Ext(n))
				groups[strings.ToLower(k)] = append(groups[strings.ToLower(k)], i)
			case cat == "texture" || cat == "xml":
				groups[""] = append(groups[""], i)
			default:
				groups[ext] = append(groups[ext], i)
			}
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
		sort.Slice(groups[k], func(i, j int) bool {
			return strings.ToLower(t.names[groups[k][i]]) < strings.ToLower(t.names[groups[k][j]])
		})
	}
	if cat == "texture" || cat == "xml" {
		t.root = groupNames(t.names, groups[""], nameLabels)
	} else {
		sort.Slice(keys, func(i, j int) bool {
			a, b := keys[i], keys[j]
			if cat == "files" && len(groups[a]) != len(groups[b]) { // the large ones first
				return len(groups[a]) > len(groups[b])
			}
			return a < b
		})
		for _, k := range keys {
			d := &dir{Items: groups[k], Count: len(groups[k])}
			if cat == "files" {
				d = groupNames(t.names, groups[k], nameLabels)
				d.Label = typeLabels[k]
				if d.Label == "" {
					d.Label = "." + k + " files"
				}
				if k == "" {
					d.Label = "Files without a type"
				}
			} else {
				n := t.names[groups[k][0]]
				d.Label = strings.ReplaceAll(strings.TrimSuffix(n, filepath.Ext(n)), "_", " ")
				d.Label = strings.ToUpper(d.Label[:1]) + d.Label[1:]
			}
			if d.Name = k; k == "" {
				d.Name = "-"
			}
			t.root.Dirs = append(t.root.Dirs, d)
		}
	}
	if len(nameless) > 0 {
		t.root.Dirs = append(t.root.Dirs, &dir{Name: "nameless", Label: "Files without a known name", Items: nameless, Count: len(nameless)})
	}
	t.root.Count = len(t.names)
	if g.trees == nil {
		g.trees = map[string]*fileTree{}
	}
	g.trees[cat] = t
	return t
}

const listMax = 500

type fileRow struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Size    int64    `json:"size"`
	Changed bool     `json:"changed"`
	Mods    []string `json:"mods,omitempty"` // other mods that change it
}

func (g *Game) sizeOf(h uint32) int64 {
	if n := g.loose[h]; n != "" {
		if st, err := os.Stat(g.file(n)); err == nil {
			return st.Size()
		}
		return 0
	}
	return max(g.fonts.Size(h), g.sol.Size(h))
}

// files lists a folder, or what matches q anywhere below it.
func (a *App) files(cat, path, q string) any {
	g := a.g
	t := g.fileTree(cat)
	d, crumbs := t.root.open(path)
	changed := func(i int) bool { _, ok := a.over[t.hashes[i]]; return ok }
	o := a.others()
	in := d.Items
	dirs := d.folders(crumbs, changed, func(i int) bool { return o.mods(t.hashes[i]) != nil })
	if q = strings.ToLower(strings.TrimSpace(q)); q != "" {
		in, dirs = nil, []folder{}
		for _, i := range d.all() {
			if strings.Contains(strings.ToLower(t.names[i]), q) {
				in = append(in, i)
			}
		}
		sort.SliceStable(in, func(x, y int) bool { return strings.ToLower(t.names[in[x]]) < strings.ToLower(t.names[in[y]]) })
	}
	out := []fileRow{}
	for _, i := range in[:min(len(in), listMax)] {
		h := t.hashes[i]
		out = append(out, fileRow{t.names[i], g.kindOf(h), g.sizeOf(h), changed(i), o.mods(h)})
	}
	return obj{"folders": dirs, "crumbs": crumbs, "files": out, "total": len(in), "below": d.Count, "others": o.names}
}
