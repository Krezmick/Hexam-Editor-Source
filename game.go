package main

// The installed game: finding it, reading its original data, and keeping the
// originals safe.

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed data/names.txt.gz
var namesGz []byte

var knownNames = func() map[uint32]string {
	r, err := gzip.NewReader(bytes.NewReader(namesGz))
	if err != nil {
		panic(err)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		panic(err)
	}
	m := map[uint32]string{}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if len(l) > 10 && l[0] == '#' {
			if h, err := strconv.ParseUint(l[1:9], 16, 32); err == nil && nameHash(l[10:]) == uint32(h) {
				m[uint32(h)] = l[10:]
			}
		}
	}
	return m
}()

// Checksums of unmodified files.
var knownSums = map[string]string{
	"9e604ec2b4736a99e16a4c76dee5842665cd3d138db44a8a694f105fa7ed360c": "SOLData.baf",
	"4c906e0ebf24edf2f222201ca6296bd187a75a1d3614d1d909be13a01b108677": "Fonts.baf",
	"b4becdd0134cb9917c6f10dce389180ec33e20f93a2a6d1ac4bc2eb61a32aec3": "Sudeki.exe (Steam)",
	"8ceb1d3cf667ad906f13252cb5bdf762eb018ebbecb8bffeb92f3b27b0dfbb94": "Sudeki.exe (GOG)",
}

const (
	homeDir    = "SudekiMods"
	oldHomeDir = "SudekiForge" // up to version 1.4
)

// State is kept in <game>/SudekiMods/state.json.
type State struct {
	Order        []string          `json:"order"` // mod ids, later wins
	Enabled      map[string]bool   `json:"enabled"`
	Editing      string            `json:"editing"`
	Written      map[string]string `json:"written"`             // file -> checksum of what this tool wrote
	Orig         map[string]string `json:"orig"`                // file -> checksum of the backup
	NoRuntime    bool              `json:"noRuntime,omitempty"` // leave d3d9.dll out, see runtime.go
	Hud          Hud               `json:"hud,omitempty"`       // its size and key, see hud.go
	Wind         string            `json:"wind,omitempty"`      // at the stronghold, see wind.go
	Debug        string            `json:"debug,omitempty"`     // crash log and debug keys, see debug.go
	Overlay      bool              `json:"overlay"`             // put changes into Fonts.baf instead of SOLData.baf
	Testing      bool              `json:"testing"`
	Applied      string            `json:"applied"` // fingerprint of the mods in the game
	AppliedAt    string            `json:"appliedAt"`
	Patches      map[string]string `json:"patches"` // engine patches chosen
	Switches     map[string]string `json:"switches"`
	PatchVersion int               `json:"patchVersion,omitempty"`
	Steady       string            `json:"steady,omitempty"` // that patch: "self", it came on by itself; "said", somebody chose on the Launcher page
	ByMods       []string          `json:"byMods,omitempty"` // those of the patches that a mod switched on
	Base         Base              `json:"base"`
	Choices      map[string]string `json:"choices,omitempty"` // clash -> mod that wins, see overlap.go
}

type Game struct {
	Dir     string
	mu      sync.Mutex
	st      State
	sol     *Baf
	fonts   *Baf // always the original
	names   map[uint32]string
	bank    map[int]string
	sums    map[string]string
	banks   map[string]*SoundBank
	infos   map[string]cachedInfo
	anims   *animIndex
	models  []keptModel
	motions []keptModel // changed animations, with the last ones at the end
	trees   map[string]*fileTree
	home    string // name of our folder in the game folder
	gel     scriptBase
	stamp   sumKey // SOLData.baf as we last saw it
	van     *Vanilla
	keys    map[texKey]uint32          // textures by their pixels, see runtime.go
	foreign map[string]map[uint32]bool // files of the archives that are not original
	loose   map[uint32]string          // XML files of the launcher, see xml.go
}

func (g *Game) file(n string) string { return findFold(g.Dir, filepath.FromSlash(n)) }
func (g *Game) forge(p ...string) string {
	return filepath.Join(append([]string{g.Dir, g.home}, p...)...)
}

// findHome renames the folder of earlier versions, with the mods and backups
// in it. When something there is in use, the old folder serves once more.
func findHome(dir string) string {
	old, now := filepath.Join(dir, oldHomeDir), filepath.Join(dir, homeDir)
	if !exists(filepath.Join(old, "state.json")) && !exists(filepath.Join(old, "mods")) || exists(filepath.Join(now, "state.json")) {
		return homeDir
	}
	if !exists(now) {
		if os.Rename(old, now) == nil {
			return homeDir
		}
		return oldHomeDir
	}
	// The new folder is there without our state, for example because the
	// program was unpacked into it: move the parts one by one.
	es, err := os.ReadDir(old)
	if err != nil {
		return oldHomeDir
	}
	var moved []string
	for _, e := range es {
		to := filepath.Join(now, e.Name())
		err := errors.New("exists")
		if !exists(to) {
			err = os.Rename(filepath.Join(old, e.Name()), to)
		}
		if err != nil {
			for _, m := range moved {
				os.Rename(filepath.Join(now, m), filepath.Join(old, m))
			}
			return oldHomeDir
		}
		moved = append(moved, e.Name())
	}
	os.Remove(old)
	return homeDir
}

// solStamp tells whether SOLData.baf was exchanged behind our back.
func (g *Game) solStamp() sumKey {
	p := g.file(solName)
	st, err := os.Stat(p)
	if err != nil {
		return sumKey{}
	}
	return sumKey{p, st.Size(), st.ModTime()}
}

// follow opens SOLData.baf again when Steam, a mod or a person has put another
// file in its place. The old index would point into the wrong data.
func (g *Game) follow() (bool, error) {
	s := g.solStamp()
	if s == g.stamp || s.path == "" {
		return false, nil
	}
	b, err := g.openSol()
	if err != nil {
		return false, err
	}
	g.sol.Close()
	g.sol, g.stamp = b, s
	g.nameEntries()
	g.trees = nil
	g.anims = nil
	g.learnForeign()
	return true, nil
}

func (g *Game) nameEntries() {
	g.names = map[uint32]string{}
	for _, b := range []*Baf{g.sol, g.fonts} {
		for _, r := range b.Recs {
			if n, ok := knownNames[r.Hash]; ok {
				g.names[r.Hash] = n
			}
		}
	}
	g.findLoose()
}

func (g *Game) modDir() string         { return g.forge("mods") }
func (g *Game) backup(n string) string { return g.forge("backup", filepath.FromSlash(n)) }

// findFold finds a file ignoring case (matters only outside Windows).
func findFold(dir, name string) string {
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	if es, err := os.ReadDir(dir); err == nil {
		for _, e := range es {
			if strings.EqualFold(e.Name(), name) {
				return filepath.Join(dir, e.Name())
			}
		}
	}
	return p
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func isGameDir(d string) bool {
	return d != "" && exists(findFold(d, "SOLData.baf")) && exists(findFold(d, "Fonts.baf"))
}

func sumFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type sumKey struct {
	path string
	size int64
	mod  time.Time
}

var sumCache = map[sumKey]string{}

// quickSum is sumFile for display: it trusts size and date.
func quickSum(p string) (string, error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	k := sumKey{p, st.Size(), st.ModTime()}
	if s, ok := sumCache[k]; ok {
		return s, nil
	}
	s, err := sumFile(p)
	if err == nil {
		sumCache[k] = s
	}
	return s, err
}

func openGame(dir string) (*Game, error) {
	dir = strings.Trim(strings.TrimSpace(dir), `"`)
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		dir = filepath.Dir(dir)
	}
	if !isGameDir(dir) {
		return nil, fmt.Errorf("%s does not contain SOLData.baf and Fonts.baf. Choose the folder that holds Sudeki.exe", dir)
	}
	g := &Game{Dir: dir, names: map[uint32]string{}, sums: map[string]string{}, home: findHome(dir)}
	for _, d := range []string{g.modDir(), g.forge("backup")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, canWrite(err)
		}
	}
	if b, err := os.ReadFile(g.forge("state.json")); err == nil {
		if err := json.Unmarshal(b, &g.st); err != nil {
			return nil, fmt.Errorf("%s/state.json is damaged: %w", g.home, err)
		}
	}
	for _, m := range []*map[string]string{&g.st.Written, &g.st.Orig, &g.st.Patches, &g.st.Switches, &g.st.Choices} {
		if *m == nil {
			*m = map[string]string{}
		}
	}
	if g.st.PatchVersion < 20 { // percent until then
		for _, id := range []string{viewPatch.ID, eyesPatch.ID} {
			if v := angleOf(g.st.Patches[id]); v != "" {
				g.st.Patches[id] = v
			} else {
				delete(g.st.Patches, id)
			}
		}
	}
	if g.st.Enabled == nil {
		g.st.Enabled = map[string]bool{}
	}
	var err error
	if g.sol, err = g.openSol(); err != nil {
		return nil, err
	}
	src, err := g.original("Fonts.baf")
	if err != nil {
		g.close()
		return nil, err
	}
	if g.fonts, err = openBaf(src); err != nil {
		g.close()
		return nil, err
	}
	g.nameEntries()
	g.stamp = g.solStamp()
	g.van, _ = openVanilla(g.vanillaPath()) // made again when it is missing or damaged
	g.learnForeign()
	return g, nil
}

func (g *Game) close() { g.sol.Close(); g.fonts.Close(); g.van.close() }

func (g *Game) save() error {
	b, _ := json.MarshalIndent(g.st, "", "  ")
	return writeFileAtomic(g.forge("state.json"), b)
}

// original returns where the unmodified version of a game file is: the
// backup while our version is installed, otherwise the file itself.
func (g *Game) original(n string) (string, error) {
	cur, bak := g.file(n), g.backup(n)
	sum, err := sumFile(cur)
	if err != nil {
		return "", err
	}
	marked := false
	if strings.HasSuffix(n, ".baf") {
		b, err := openBaf(cur)
		if err == nil {
			marked = b.Marked
			b.Close()
		}
	}
	ours := marked || (g.st.Written[n] != "" && g.st.Written[n] == sum)
	if !ours {
		return cur, nil // untouched, or replaced since by a game update or by hand
	}
	bs, err := sumFile(bak)
	if err != nil || (g.st.Orig[n] != "" && bs != g.st.Orig[n]) {
		return "", fmt.Errorf("%s was changed by this tool, but its backup is missing or damaged. %s, then open this folder again", n, restoreHint(g.Dir))
	}
	return bak, nil
}

// install replaces a game file, backing up the original first. write gets
// the path of the original.
func (g *Game) install(n string, build func(orig, tmp string) error) error {
	orig, err := g.original(n)
	if err != nil {
		return err
	}
	bak := g.backup(n)
	if orig != bak {
		if err := copyFile(orig, bak); err != nil {
			return fmt.Errorf("could not back up %s: %w", n, err)
		}
		a, err1 := sumFile(orig)
		b, err2 := sumFile(bak)
		if err1 != nil || err2 != nil || a != b {
			return fmt.Errorf("the backup of %s does not match the original, so nothing was changed", n)
		}
		g.st.Orig[n] = b
		if err := g.save(); err != nil {
			return err
		}
	}
	cur := g.file(n)
	tmp := cur + ".forge-tmp"
	defer os.Remove(tmp)
	if err := build(bak, tmp); err != nil {
		return err
	}
	sum, err := sumFile(tmp)
	if err != nil {
		return err
	}
	g.st.Written[n] = sum // recorded first: an interrupted swap is still recognised
	if err := g.save(); err != nil {
		return err
	}
	return swap(tmp, cur)
}

func (g *Game) restore(n string) error {
	orig, err := g.original(n)
	if err != nil {
		return err
	}
	if orig == g.backup(n) {
		tmp := g.file(n) + ".forge-tmp"
		defer os.Remove(tmp)
		if err := copyFile(orig, tmp); err != nil {
			return err
		}
		if err := swap(tmp, g.file(n)); err != nil {
			return err
		}
	}
	delete(g.st.Written, n)
	return g.save()
}

func swap(tmp, dst string) error {
	if err := os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("could not replace %s. Close the game and try again (%v)", filepath.Base(dst), err)
	}
	return nil
}

func copyFile(a, b string) error {
	in, err := os.Open(a)
	if err != nil {
		return err
	}
	defer in.Close()
	t := b + ".part"
	out, err := os.Create(t)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Sync(); err == nil {
		err = e
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(t, b)
	}
	if err != nil {
		os.Remove(t)
	}
	return err
}

// ------------------------------------------------------------ reading data

func (g *Game) has(h uint32) bool { return g.fonts.Has(h) || g.sol.Has(h) || g.loose[h] != "" }

func (g *Game) nameOf(h uint32) string {
	if n, ok := g.names[h]; ok {
		return n
	}
	return fmt.Sprintf("#%08x", h)
}

// tree returns a fresh copy of an entry's nodes.
func (g *Game) tree(h uint32) ([]*Node, error) {
	b, err := g.entry(h)
	if err != nil {
		return nil, err
	}
	if !looksTagged(b) {
		return nil, fmt.Errorf("%s does not hold editable values", g.nameOf(h))
	}
	t, err := parseTagged(b)
	if err != nil {
		return nil, fmt.Errorf("%s in your game's SOLData.baf cannot be read (%w). The file is damaged or was changed by another tool. %s, then press Apply to game to put your mods back", g.nameOf(h), err, restoreHint(g.Dir))
	}
	return t, nil
}

func (g *Game) textByID() map[int]string {
	if g.bank == nil {
		g.bank = map[int]string{}
		if b, err := g.entry(nameHash("Strings.1.dat")); err == nil {
			if s, err := parseStrings(b); err == nil {
				g.bank = s.byID()
			}
		}
	}
	return g.bank
}

// glob lists the entries a [data ...] target means.
func (g *Game) glob(target string) ([]uint32, error) {
	if !strings.ContainsAny(target, "*?") {
		h, err := entryHash(target)
		if err != nil {
			return nil, err
		}
		if !g.has(h) {
			return nil, fmt.Errorf("the game has no file named %s", target)
		}
		return []uint32{h}, nil
	}
	var out []uint32
	pat := strings.ToLower(target)
	for h, n := range g.names {
		if ok, err := path.Match(pat, strings.ToLower(n)); err != nil {
			return nil, fmt.Errorf("%s is not a valid pattern", target)
		} else if ok {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return g.names[out[i]] < g.names[out[j]] })
	return out, nil
}

// kindOf classifies an entry without reading all of it.
func (g *Game) kindOf(h uint32) string {
	n := strings.ToLower(g.names[h])
	if isStringsFile(n) {
		return "text"
	}
	if isXML(n) {
		return "xml"
	}
	b := g.sol
	if g.fonts.Has(h) {
		b = g.fonts
	}
	r := b.Recs[b.byHash[h]]
	if r.Size >= 0x800 && r.Size%0x800 == 0 {
		var w [4]byte
		if _, err := b.f.ReadAt(w[:], int64(r.Off)+int64(r.Size)-4); err == nil {
			if v := binary.LittleEndian.Uint32(w[:]); v&0xff == 0x23 && v>>28 == 0 && v>>16&15 != 0 {
				return "texture"
			}
		}
	}
	var hd [16]byte
	c, _ := b.f.ReadAt(hd[:min(16, int(r.Size))], int64(r.Off))
	if c >= 8 {
		s := binary.LittleEndian.Uint32(hd[:]) &^ leafBit
		if s > 5 && s <= r.Size && isWord(hd[4:min(c, 9)]) {
			return "data"
		}
	}
	return "other"
}

func isWord(b []byte) bool {
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// ------------------------------------------------------------------ mods

type modInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Author      string   `json:"author"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Link        string   `json:"link"`
	Changes     int      `json:"changes"`
	Needs       string   `json:"needs,omitempty"`
	Holds       []string `json:"holds"`           // see search.go
	Risks       []string `json:"risks,omitempty"` // see safety.go
	Bytes       int64    `json:"bytes"`
	Pack        bool     `json:"pack"`
	Enabled     bool     `json:"enabled"`
	Error       string   `json:"error,omitempty"`
	Same        string   `json:"same,omitempty"` // earlier mod with the same contents
	content     string
}

type cachedInfo struct {
	key  sumKey
	info modInfo
}

func (g *Game) modPath(id string) string {
	if slug(id) != id {
		return ""
	}
	for _, e := range []string{extMod, extPack} {
		if p := filepath.Join(g.modDir(), id+e); exists(p) {
			return p
		}
	}
	return ""
}

func (g *Game) loadMod(id string) (*Mod, error) {
	p := g.modPath(id)
	if p == "" {
		return nil, fmt.Errorf("there is no mod named %q", id)
	}
	return loadMod(p)
}

// mods lists the mods in load order, picking up files added by hand.
func (g *Game) mods() []modInfo {
	have := map[string]bool{}
	es, _ := os.ReadDir(g.modDir())
	for _, e := range es {
		ext := filepath.Ext(e.Name())
		id := strings.TrimSuffix(e.Name(), ext)
		if ext != extMod && ext != extPack {
			continue
		}
		if s := slug(id); s != id { // give hand-copied files a usable name
			s = g.freeID(s)
			if os.Rename(filepath.Join(g.modDir(), e.Name()), filepath.Join(g.modDir(), s+ext)) != nil {
				continue
			}
			id = s
		}
		have[id] = true
	}
	var order []string
	for _, id := range g.st.Order {
		if have[id] {
			order = append(order, id)
			delete(have, id)
		}
	}
	var fresh []string
	for id := range have {
		fresh = append(fresh, id)
	}
	sort.Strings(fresh)
	g.st.Order = append(order, fresh...)
	out := []modInfo{}
	for _, id := range g.st.Order {
		i := modInfo{ID: id, Name: id, Enabled: g.st.Enabled[id]}
		p := g.modPath(id)
		var key sumKey
		if s, err := os.Stat(p); err == nil {
			i.Bytes = s.Size()
			key = sumKey{p, s.Size(), s.ModTime()}
		}
		if c, ok := g.infos[id]; ok && c.key == key {
			c.info.Enabled = i.Enabled
			out = append(out, c.info)
			continue
		}
		if m, err := loadMod(p); err != nil {
			i.Error = err.Error()
		} else {
			i.Name, i.Author, i.Version, i.Description, i.Link = m.Name, m.Author, m.Version, m.Description, m.Link
			i.Needs, i.Risks, i.Holds = m.Needs, g.risks(m), m.holds()
			i.Changes, i.Pack, i.content = m.changes(), len(m.Files) > 0, m.content()
		}
		if g.infos == nil {
			g.infos = map[string]cachedInfo{}
		}
		g.infos[id] = cachedInfo{key, i}
		out = append(out, i)
	}
	first := map[string]string{}
	for k := range out {
		if c := out[k].content; c != "" && out[k].Changes > 0 {
			if first[c] != "" {
				out[k].Same = first[c]
			} else {
				first[c] = out[k].Name
			}
		}
	}
	return out
}

// content identifies what a mod does, whatever it is called.
func (m *Mod) content() string {
	h := sha256.New()
	for _, s := range m.Sections {
		fmt.Fprintf(h, "[%s %s]\n", s.Kind, strings.ToLower(s.Target))
		for _, o := range s.Ops {
			if !o.note {
				fmt.Fprintf(h, "%q %s ", o.Path, o.Op)
				if f := m.Files[o.Val]; f != nil && s.brings(o) {
					fmt.Fprintf(h, "%x\n", sha256.Sum256(f))
				} else {
					fmt.Fprintf(h, "%q\n", o.Val)
				}
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (g *Game) freeID(id string) string {
	base := id
	for n := 2; g.modPath(id) != ""; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

// fingerprint identifies the enabled mods and their contents.
func (g *Game) fingerprint() string {
	h := sha256.New()
	n := 0
	for _, id := range g.st.Order {
		if g.st.Enabled[id] {
			if b, err := os.ReadFile(g.modPath(id)); err == nil {
				fmt.Fprintf(h, "%s %d\n", id, len(b))
				h.Write(b)
				n++
			}
		}
	}
	if g.st.Testing {
		h.Write([]byte("test"))
		n++
	}
	if n == 0 {
		return ""
	}
	for _, a := range []string{solName, fontsName} {
		if len(g.foreign[a]) > 0 {
			fmt.Fprintln(h, a, g.st.Base.Foreign[a])
		}
	}
	if len(g.st.Choices) > 0 {
		b, _ := json.Marshal(g.st.Choices) // sorted by key
		h.Write(b)
	}
	if !g.st.Overlay {
		h.Write([]byte("direct"))
	}
	if g.st.NoRuntime {
		h.Write([]byte("no runtime"))
	}
	h.Write([]byte("textures 2, models 2, shaders 53")) // raised when what is written for the layer, or the layer itself, changes
	return hex.EncodeToString(h.Sum(nil))
}

func (g *Game) enabledMods() ([]*Mod, error) {
	var out []*Mod
	for _, id := range g.st.Order {
		if !g.st.Enabled[id] || g.modPath(id) == "" {
			continue
		}
		m, err := g.loadMod(id)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		out = append(out, m)
	}
	return out, nil
}

// target splits changes between the archives. The game finds files in
// Fonts.baf first, so what the original Fonts.baf holds must stay there.
func (g *Game) target(out map[uint32][]byte) (sol, fonts map[uint32][]byte) {
	sol, fonts = map[uint32][]byte{}, map[uint32][]byte{}
	for h, d := range out {
		if g.loose[h] != "" {
			continue
		}
		// The table of the models may be read before Fonts.baf is there, so
		// models never go into it.
		if g.fonts.Has(h) || g.st.Overlay && h != headersHash && !isModel(d) {
			fonts[h] = d
		} else {
			sol[h] = d
		}
	}
	return
}

func (g *Game) wanted() (*Report, map[uint32][]byte, error) {
	ms, err := g.enabledMods()
	if err != nil {
		return nil, nil, err
	}
	rep, out := compile(g, ms)
	if len(rep.Errors) > 0 {
		return rep, nil, errors.New("some changes do not fit the game's data, so nothing was applied")
	}
	if g.st.Testing {
		g.markTexts(out)
	}
	g.putBack(out)
	if err := g.tellHeaders(out); err != nil {
		return rep, nil, err
	}
	return rep, out, nil
}

func (g *Game) apply() (*Report, error) {
	rep, out, err := g.wanted()
	if err != nil {
		return rep, err
	}
	sol, fonts := g.target(out)
	fp := g.fingerprint()
	g.st.Applied = "unfinished"
	if err := g.save(); err != nil {
		return rep, err
	}
	g.fonts.Close() // Windows does not replace open files
	defer g.reopenFonts()
	if len(fonts) == 0 {
		err = g.restore("Fonts.baf")
	} else {
		err = g.install("Fonts.baf", func(orig, tmp string) error {
			base, err := openBaf(orig)
			if err != nil {
				return err
			}
			defer base.Close()
			f, err := os.Create(tmp)
			if err != nil {
				return err
			}
			err = writeBaf(f, base, fonts, true)
			if e := f.Sync(); err == nil {
				err = e
			}
			if e := f.Close(); err == nil {
				err = e
			}
			if err != nil {
				return err
			}
			return verifyBaf(tmp, base, fonts)
		})
	}
	if err == nil {
		err = g.installSol(sol)
		g.restamp()
	}
	if err == nil {
		err = g.installSounds(rep.sounds)
	}
	if err == nil {
		err = g.installLoose(out)
	}
	if err == nil {
		rep.note, err = g.installRuntime(rep, out)
	}
	if err == nil {
		err = g.installScripts(rep.scripts)
	}
	if err == nil {
		err = g.patchForMods(rep)
	}
	if err != nil {
		return rep, err
	}
	g.st.Applied, g.st.AppliedAt = fp, time.Now().Format("2006-01-02 15:04")
	return rep, g.save()
}

// replaced reports whether something else changed the files we installed.
func (g *Game) replaced() bool {
	if g.st.Applied == "" {
		return false
	}
	if w := g.st.Written["Fonts.baf"]; w != "" {
		if s, err := quickSum(g.file("Fonts.baf")); err == nil && s != w {
			return true
		}
	}
	for _, n := range slices.Concat(g.soundsWritten(), g.scriptsWritten(), g.looseWritten()) {
		if s, err := quickSum(g.file(n)); err != nil || s != g.st.Written[n] {
			return true
		}
	}
	if g.st.Written[solName] != "" {
		b, err := openBaf(g.file(solName))
		if err != nil {
			return true
		}
		defer b.Close()
		return !b.Marked
	}
	return false
}

func (g *Game) reopenFonts() {
	g.fonts.Close()
	p, err := g.original("Fonts.baf")
	if err != nil {
		p = g.backup("Fonts.baf")
	}
	if b, err := openBaf(p); err == nil {
		g.fonts = b
	}
}

// verifyBaf reads the new archive back and compares every entry.
func verifyBaf(p string, base *Baf, repl map[uint32][]byte) error {
	b, err := openBaf(p)
	if err != nil {
		return fmt.Errorf("the new archive could not be read back: %w", err)
	}
	defer b.Close()
	want := map[uint32]bool{}
	for _, r := range base.Recs {
		want[r.Hash] = true
	}
	for h := range repl {
		want[h] = true
	}
	if len(want) != len(b.byHash) {
		return errors.New("the new archive has the wrong number of files")
	}
	for h := range want {
		w, ok := repl[h]
		if !ok {
			if w, err = base.Get(h); err != nil {
				return err
			}
		}
		if d, err := b.Get(h); err != nil || !bytes.Equal(d, w) {
			return errors.New("the new archive failed its check, so the game was left as it was")
		}
	}
	return nil
}
