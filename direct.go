package main

// Installing into SOLData.baf itself, the archive other Sudeki mods change.
//
// The 800 MB of original data are never overwritten. Changed files are added
// where the index was, and a new index points to them. The original index and
// footer, about 220 KB, are kept in backup/SOLData.undo, so undoing cuts the
// file back and writes them again, which gives the exact original.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
)

const solName = "SOLData.baf"

var undoMagic = []byte("SFUNDO1\n")

func (g *Game) undoPath() string { return g.backup("SOLData.undo") }

// readUndo returns where the original index starts, and the original tail.
func (g *Game) readUndo() (start int64, tail []byte, err error) {
	b, err := os.ReadFile(g.undoPath())
	if err != nil {
		return 0, nil, err
	}
	if len(b) < 48+bafTail || !bytes.HasPrefix(b, undoMagic) {
		return 0, nil, errors.New("the undo file is damaged")
	}
	sum := sha256.Sum256(b[40:])
	if !bytes.Equal(sum[:], b[8:40]) {
		return 0, nil, errors.New("the undo file is damaged")
	}
	for i := 7; i >= 0; i-- {
		start = start<<8 | int64(b[40+i])
	}
	return start, b[48:], nil
}

func (g *Game) writeUndo(start int64, tail []byte) error {
	body := make([]byte, 8, 8+len(tail))
	for i := range 8 {
		body[i] = byte(start >> (8 * i))
	}
	body = append(body, tail...)
	sum := sha256.Sum256(body)
	b := append(append(append([]byte{}, undoMagic...), sum[:]...), body...)
	p := g.undoPath()
	f, err := os.Create(p + ".tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// openSol opens SOLData.baf as it was originally, even while changes are
// installed or an installation was interrupted.
func (g *Game) openSol() (*Baf, error) {
	p := g.file(solName)
	start, tail, uerr := g.readUndo()
	b, err := openBaf(p)
	if err == nil && !b.Marked { // original, or put back by Steam since
		if uerr == nil {
			os.Remove(g.undoPath())
		}
		return b, nil
	}
	b.Close()
	if uerr != nil {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("SOLData.baf was changed by this tool, but its undo file is missing or damaged. %s, then open this folder again", restoreHint(g.Dir))
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	o := &Baf{Path: p, f: f}
	if err := o.parseIndex(tail[len(tail)-bafTail:], tail[:len(tail)-bafTail], start); err != nil {
		f.Close()
		return nil, err
	}
	return o, nil
}

func (g *Game) solChanged() bool { return exists(g.undoPath()) }

func (g *Game) solForWriting() (*os.File, error) {
	f, err := os.OpenFile(g.file(solName), os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("could not change SOLData.baf. Close the game and try again (%v)", err)
	}
	return f, nil
}

// undoSol gives SOLData.baf its original end back.
func (g *Game) undoSol() error {
	delete(g.st.Written, solName)
	if !g.solChanged() {
		return nil
	}
	start, tail, err := g.readUndo()
	if err != nil {
		return err
	}
	f, err := g.solForWriting()
	if err != nil {
		return err
	}
	_, err = f.WriteAt(tail, start)
	if err == nil {
		err = f.Truncate(start + int64(len(tail)))
	}
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Remove(g.undoPath())
}

func (g *Game) installSol(repl map[uint32][]byte) error {
	if err := g.undoSol(); err != nil || len(repl) == 0 {
		return err
	}
	g.st.Written[solName] = "added files" // saved by the caller
	base := g.sol
	f, err := g.solForWriting()
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	tail := make([]byte, st.Size()-base.start)
	if _, err := f.ReadAt(tail, base.start); err != nil {
		return err
	}
	pos := base.start
	if r := pos % bafAlign; r != 0 {
		pos += bafAlign - r
	}
	add := make([]byte, pos-base.start)
	recs := append([]bafRec{}, base.Recs...)
	at := map[uint32]int{}
	for i, r := range recs {
		at[r.Hash] = i
	}
	hs := make([]uint32, 0, len(repl))
	for h := range repl {
		hs = append(hs, h)
	}
	sort.Slice(hs, func(i, j int) bool { return hs[i] < hs[j] })
	for _, h := range hs {
		d := repl[h]
		if pos+int64(len(d))+4*bafAlign > 0xFFFFFFFF {
			return errors.New("SOLData.baf would become larger than 4 GB")
		}
		r := bafRec{uint32(pos), uint32(len(d)), h}
		if i, ok := at[h]; ok {
			recs[i] = r
		} else {
			recs = append(recs, r)
		}
		add = append(add, d...)
		add = append(add, make([]byte, (bafAlign-len(d)%bafAlign)%bafAlign)...)
		pos = base.start + int64(len(add))
	}
	add = append(add, buildTail(recs, pos, base, true)...)
	if err := g.writeUndo(base.start, tail); err != nil { // before the first change
		return err
	}
	_, err = f.WriteAt(add, base.start)
	if err == nil {
		err = f.Truncate(base.start + int64(len(add)))
	}
	if e := f.Sync(); err == nil {
		err = e
	}
	if err == nil {
		err = g.verifySol(repl)
	}
	if err != nil {
		f.Close()
		if e := g.undoSol(); e != nil {
			return fmt.Errorf("%v; undoing also failed: %w", err, e)
		}
	}
	return err
}

// verifySol reads the changed archive back.
func (g *Game) verifySol(repl map[uint32][]byte) error {
	bad := errors.New("the changed SOLData.baf failed its check, so it was put back")
	n, err := openBaf(g.file(solName))
	if err != nil {
		return bad
	}
	defer n.Close()
	for _, r := range g.sol.Recs {
		if _, ok := repl[r.Hash]; !ok {
			if i, ok := n.byHash[r.Hash]; !ok || n.Recs[i] != r {
				return bad
			}
		}
	}
	for h, w := range repl {
		if d, err := n.Get(h); err != nil || !bytes.Equal(d, w) {
			return bad
		}
	}
	return nil
}

// solSum is the checksum SOLData.baf has without our changes.
func (g *Game) solSum() (string, error) {
	f, err := os.Open(g.file(solName))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	var r io.Reader = f
	if g.solChanged() {
		start, tail, err := g.readUndo()
		if err != nil {
			return "", err
		}
		r = io.MultiReader(io.LimitReader(f, start), bytes.NewReader(tail))
	}
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// markTexts puts a star before every text, as an unmistakable sign that the
// game reads what this tool writes.
func (g *Game) markTexts(out map[uint32][]byte) {
	for i := 1; i <= 7; i++ {
		h := nameHash(fmt.Sprintf("Strings.%d.dat", i))
		b, ok := out[h]
		if !ok {
			var err error
			if b, err = g.entry(h); err != nil {
				continue
			}
		}
		s, err := parseStrings(b)
		if err != nil {
			continue
		}
		for i := range s.Groups {
			for j := range s.Groups[i].Items {
				if t := &s.Groups[i].Items[j].Text; *t != "" {
					*t = "*" + *t
				}
			}
		}
		if n, err := s.build(); err == nil {
			out[h] = n
		}
	}
}
