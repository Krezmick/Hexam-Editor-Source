package main

// The original game data, kept by this program. The SOLData.baf in the game
// folder can already hold somebody's changes, and comparing with that gives
// wrong differences. So a copy of the unmodified data is made once, from a file
// whose checksum is known, and every mod is compared with it from then on.
//
// SudekiMods/original.zip has an index with a checksum of every file in the
// two archives, and the contents of all files that hold values and texts.
// Textures, models and animations are too large to keep: for those the
// checksum tells whether they were changed.

import (
	"archive/zip"
	"bufio"
	"compress/flate"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const fontsName = "Fonts.baf"

type shortSum [16]byte

func sum16(b []byte) shortSum {
	s := sha256.Sum256(b)
	return shortSum(s[:16])
}

type Vanilla struct {
	sums map[string]map[uint32]shortSum // archive, then file
	z    *zip.ReadCloser
	data map[string]*zip.File
}

// Base is what is known about the archives in the game folder, without the
// changes of this program.
type Base struct {
	Stamp   string              `json:"stamp"` // SOLData.baf these facts are about
	Fonts   string              `json:"fonts"`
	Rule    int                 `json:"rule,omitempty"` // how None was decided, see ruleBase
	None    bool                `json:"none"`           // it is not the original, and there is nothing to compare it with
	Foreign map[string][]uint32 `json:"foreign"`        // files somebody else changed
	Unsure  bool                `json:"unsure"`         // the original has a checksum this program does not know
	Seen    string              `json:"seen"`           // foreign changes that were made into a mod already
}

func (g *Game) vanillaPath() string { return g.forge("original.zip") }

func keepsContents(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".sqx", ".hom", ".ani", ".anm", ".clm", ".sph", ".mao", ".pdo":
		return false
	}
	return true
}

func dataName(arch string, h uint32) string { return fmt.Sprintf("%s/%08x", arch, h) }

func openVanilla(p string) (*Vanilla, error) {
	z, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	v := &Vanilla{z: z, sums: map[string]map[uint32]shortSum{}, data: map[string]*zip.File{}}
	bad := errors.New("the kept original data are damaged")
	for _, f := range z.File {
		arch, ok := strings.CutPrefix(f.Name, "index/")
		if !ok {
			v.data[f.Name] = f
			continue
		}
		r, err := f.Open()
		if err != nil {
			z.Close()
			return nil, bad
		}
		b, err := io.ReadAll(io.LimitReader(r, 64<<20))
		r.Close()
		if err != nil || len(b)%20 != 0 {
			z.Close()
			return nil, bad
		}
		m := make(map[uint32]shortSum, len(b)/20)
		for o := 0; o < len(b); o += 20 {
			m[binary.LittleEndian.Uint32(b[o:])] = shortSum(b[o+4 : o+20])
		}
		v.sums[arch] = m
	}
	if len(v.sums[solName]) == 0 {
		z.Close()
		return nil, bad
	}
	return v, nil
}

func (v *Vanilla) close() {
	if v != nil {
		v.z.Close()
	}
}

// get returns the original contents, when they are kept.
func (v *Vanilla) get(arch string, h uint32) ([]byte, bool) {
	f := v.data[dataName(arch, h)]
	if f == nil {
		return nil, false
	}
	r, err := f.Open()
	if err != nil {
		return nil, false
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil || sum16(b) != v.sums[arch][h] {
		return nil, false
	}
	return b, true
}

// writeVanilla keeps the data of unmodified archives.
func (g *Game) writeVanilla(from map[string]*Baf) error {
	tmp := g.vanillaPath() + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	z := zip.NewWriter(w)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, flate.BestSpeed) })
	for _, arch := range []string{solName, fontsName} {
		b := from[arch]
		if b == nil {
			continue
		}
		var idx []byte
		for _, r := range b.Recs {
			d, err := b.Get(r.Hash)
			if err != nil {
				return err
			}
			s := sum16(d)
			idx = binary.LittleEndian.AppendUint32(idx, r.Hash)
			idx = append(idx, s[:]...)
			if n, ok := knownNames[r.Hash]; ok && keepsContents(n) || looksTagged(d) {
				e, err := z.Create(dataName(arch, r.Hash))
				if err == nil {
					_, err = e.Write(d)
				}
				if err != nil {
					return err
				}
			}
		}
		e, err := z.Create("index/" + arch)
		if err == nil {
			_, err = e.Write(idx)
		}
		if err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	v, err := openVanilla(tmp)
	if err != nil {
		return err
	}
	v.close()
	g.van.close()
	g.van = nil
	if err := os.Rename(tmp, g.vanillaPath()); err != nil {
		return err
	}
	g.van, err = openVanilla(g.vanillaPath())
	return err
}

func (k sumKey) String() string { return fmt.Sprintf("%d %d", k.size, k.mod.UnixNano()) }

// restamp notes that SOLData.baf changed through this program. What is known
// about the rest of it stays true.
func (g *Game) restamp() {
	old := g.stamp.String()
	g.stamp = g.solStamp()
	if g.st.Base.Stamp == old {
		g.st.Base.Stamp = g.stamp.String()
	}
}

// baseState is "ok", "none" when an original is needed, or "" before the check.
func (g *Game) baseState() string {
	if g.st.Base.Stamp != g.stamp.String() {
		return ""
	}
	if g.van != nil {
		if s, err := quickSum(g.fonts.Path); err != nil || s != g.st.Base.Fonts {
			return ""
		}
		return "ok"
	}
	if g.st.Base.None && (g.st.Base.Rule >= ruleBase || !g.ownEdition()) {
		return "none"
	}
	return ""
}

// learnForeign makes the lookup of files that somebody else changed.
func (g *Game) learnForeign() {
	g.foreign = map[string]map[uint32]bool{solName: {}, fontsName: {}}
	if g.baseState() == "ok" {
		for arch, l := range g.st.Base.Foreign {
			for _, h := range l {
				if g.foreign[arch] != nil {
					g.foreign[arch][h] = true
				}
			}
		}
	}
	g.bank, g.banks = nil, nil
}

// original contents of a file, from the archive the game would read it from.
func (g *Game) entry(h uint32) ([]byte, error) {
	if n := g.loose[h]; n != "" {
		return g.looseEntry(n)
	}
	arch, b := solName, g.sol
	if g.fonts.Has(h) {
		arch, b = fontsName, g.fonts
	}
	if g.foreign[arch][h] {
		if d, ok := g.van.get(arch, h); ok {
			return d, nil
		}
	}
	return b.Get(h)
}

// putBack lists the files that must be written so that the game has the
// original where no mod changes it, although the archive holds something else.
func (g *Game) putBack(out map[uint32][]byte) {
	for arch, m := range g.foreign {
		for h := range m {
			if _, ok := out[h]; ok || arch == solName && g.fonts.Has(h) {
				continue
			}
			if d, ok := g.van.get(arch, h); ok {
				out[h] = d
			}
		}
	}
}

type baseReport struct {
	State   string   `json:"state"`
	Own     bool     `json:"own"` // the data of an edition this program does not know are the original now
	Mod     string   `json:"mod"` // made of changes that were in the archive
	Changes int      `json:"changes"`
	Notes   []string `json:"notes"`
}

// baseline makes sure there is an original to compare with, and finds what
// others changed in the archives of the game.
func (a *App) baseline() (*baseReport, error) {
	g := a.g
	if g.van == nil {
		s, err := g.solSum()
		if err != nil {
			return nil, err
		}
		own := knownSums[s] != solName && g.ownEdition()
		if knownSums[s] != solName && !own {
			g.st.Base = Base{Stamp: g.stamp.String(), None: true, Rule: ruleBase, Seen: g.st.Base.Seen}
			g.learnForeign()
			a.refresh()
			return &baseReport{State: "none"}, g.save()
		}
		from := map[string]*Baf{solName: g.sol}
		if s, err := quickSum(g.fonts.Path); err == nil && (own || knownSums[s] == fontsName) {
			from[fontsName] = g.fonts
		}
		if err := g.writeVanilla(from); err != nil {
			return nil, fmt.Errorf("the original data could not be kept: %w", err)
		}
		g.st.Base.Unsure = own
		rep, err := a.compareBase()
		if err == nil {
			rep.Own = own
		}
		return rep, err
	}
	return a.compareBase()
}

// useOriginal keeps the data of an unmodified SOLData.baf from anywhere. With
// sure, the person vouches for a version this program does not know.
func (a *App) useOriginal(path string, sure bool) (*baseReport, error) {
	g := a.g
	path = strings.Trim(strings.TrimSpace(path), `"`)
	installed := path == ""
	if x, err := os.Stat(path); err == nil {
		if x.IsDir() {
			path = findFold(path, solName)
			x, err = os.Stat(path)
		}
		if y, e := os.Stat(g.file(solName)); err == nil && e == nil && os.SameFile(x, y) {
			installed = true
		}
	}
	from := map[string]*Baf{}
	var sum string
	var err error
	if installed {
		from[solName] = g.sol
		sum, err = g.solSum()
	} else {
		var b *Baf
		if b, err = openBaf(path); err != nil {
			return nil, fmt.Errorf("this file cannot be read as a SOLData.baf (%v)", err)
		}
		defer b.Close()
		if b.Marked {
			return nil, errors.New("this file was changed by this program, so it is not an original")
		}
		n := 0
		for _, r := range g.sol.Recs {
			if b.Has(r.Hash) {
				n++
			}
		}
		if n*10 < len(g.sol.Recs)*9 {
			return nil, errors.New("this is not a SOLData.baf of this game")
		}
		from[solName] = b
		sum, err = sumFile(path)
	}
	if err != nil {
		return nil, err
	}
	if knownSums[sum] != solName && !sure {
		return nil, errors.New("this file is not the original this program knows, so it is probably modified. If you are certain it is untouched, tick the box below")
	}
	// Texts are in Fonts.baf. Take the one beside it, or that of the game.
	beside := filepath.Join(filepath.Dir(path), fontsName)
	if !installed && exists(findFold(filepath.Dir(path), fontsName)) {
		beside = findFold(filepath.Dir(path), fontsName)
		if s, err := sumFile(beside); err == nil && (knownSums[s] == fontsName || sure) {
			if b, err := openBaf(beside); err == nil && !b.Marked {
				defer b.Close()
				from[fontsName] = b
			} else {
				b.Close()
			}
		}
	}
	if from[fontsName] == nil {
		if s, err := quickSum(g.fonts.Path); err == nil && (knownSums[s] == fontsName || sure && installed) {
			from[fontsName] = g.fonts
		}
	}
	if err := g.writeVanilla(from); err != nil {
		return nil, fmt.Errorf("the original data could not be kept: %w", err)
	}
	g.st.Base.Unsure = knownSums[sum] != solName
	return a.compareBase()
}

// compareBase finds the files in the game's archives that are not original,
// and makes a mod of the changes, so that they are neither lost nor hidden.
func (a *App) compareBase() (*baseReport, error) {
	g := a.g
	rep := &baseReport{State: "ok", Notes: []string{}}
	m := &Mod{Name: "Changes found in SOLData.baf", Files: map[string][]byte{}, Description: "These changes were already in the game's archives"}
	base := Base{Stamp: g.stamp.String(), Foreign: map[string][]uint32{}, Seen: g.st.Base.Seen, Unsure: g.st.Base.Unsure}
	fs, err := quickSum(g.fonts.Path)
	if err != nil {
		return nil, err
	}
	base.Fonts = fs
	seen := sha256.New()
	for _, arch := range []string{solName, fontsName} {
		b := map[string]*Baf{solName: g.sol, fontsName: g.fonts}[arch]
		sums := g.van.sums[arch]
		if len(sums) == 0 {
			continue // no original of Fonts.baf: the game's own counts as one
		}
		for _, r := range b.Recs {
			d, err := b.Get(r.Hash)
			if err != nil {
				return nil, err
			}
			s := sum16(d)
			if sums[r.Hash] == s {
				continue
			}
			base.Foreign[arch] = append(base.Foreign[arch], r.Hash)
			fmt.Fprintf(seen, "%s %08x %x\n", arch, r.Hash, s)
			if arch == solName && g.fonts.Has(r.Hash) {
				continue // the game does not read this one
			}
			o, _ := g.van.get(arch, r.Hash)
			if n := takeDiff(g, m, r.Hash, o, b.whole(r, d)); n != "" {
				rep.Notes = append(rep.Notes, n)
			}
		}
		for h := range sums {
			if !b.Has(h) {
				base.Foreign[arch] = append(base.Foreign[arch], h)
			}
		}
		sort.Slice(base.Foreign[arch], func(i, j int) bool { return base.Foreign[arch][i] < base.Foreign[arch][j] })
	}
	key := hex.EncodeToString(seen.Sum(nil))
	fresh := key != base.Seen
	base.Seen = key
	g.st.Base = base
	g.learnForeign()
	a.refresh()
	if fresh && len(m.Sections) > 0 && a.sameMod(m) == nil {
		if err := a.newMod(m); err != nil {
			return nil, err
		}
		// They were below everything this program put into the game.
		order := []string{m.ID}
		for _, id := range g.st.Order {
			if id != m.ID {
				order = append(order, id)
			}
		}
		g.st.Order = order
		rep.Mod, rep.Changes = m.Name, m.changes()
	}
	if l := g.slimAll(); len(l) > 0 {
		a.reloadIf(g.st.Editing)
	}
	return rep, g.save()
}

// takeDiff writes the difference of one file into a mod: as values, as texts,
// or else as the whole file. It returns a note about the last two cases.
func takeDiff(g *Game, m *Mod, h uint32, o, d []byte) string {
	n := g.nameOf(h)
	if diffAny(m, n, o, d) {
		return ""
	}
	if o != nil && looksTagged(o) && !looksTagged(d) {
		return n + " is destroyed in this archive, so it was left out"
	}
	fn := m.takeFile("files/"+safeName(n), d)
	m.section("file", n, true).Ops = []*Op{{Path: "from", Op: "=", Val: fn}}
	if _, ok := readable(o, d); !ok && o != nil && looksTagged(o) {
		return n + " is kept as a whole file, and its values cannot be read"
	}
	return n + " is kept as a whole file"
}

// slimAll turns whole files in the mods of the list into the values they
// change, now that there is an original to compare with. The earlier form is
// kept in the removed folder until the program closes.
func (g *Game) slimAll() (done []string) {
	if g.baseState() != "ok" {
		return nil
	}
	for _, x := range g.mods() {
		if !x.Pack || x.Error != "" {
			continue
		}
		m, err := g.loadMod(x.ID)
		if err != nil {
			continue
		}
		had := len(m.Files)
		g.slim(m)
		if len(m.Files) == had {
			continue
		}
		p := g.modPath(x.ID)
		if os.MkdirAll(g.forge("removed"), 0o755) != nil || copyFile(p, g.forge("removed", "before-"+filepath.Base(p))) != nil {
			continue
		}
		if m.save(g.modDir()) == nil {
			done = append(done, x.Name)
		}
	}
	return done
}
