package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// summedBody is a model with the right sum in its header.
func summedBody(t *testing.T) []byte {
	s, err := openShape(demoBody())
	must(t, err)
	d, err := s.build(nil)
	must(t, err)
	return d
}

// demoHeaders is a table like the game's: two models share their words.
func demoHeaders(models map[string][]byte, flags uint32) []byte {
	var hs []uint32
	by := map[uint32][]byte{}
	for n, d := range models {
		hs, by[nameHash(n)] = append(hs, nameHash(n)), d
	}
	slices.Sort(hs)
	le := binary.LittleEndian
	var list, words []byte
	at := map[string]int{}
	for _, h := range hs {
		d := by[h]
		n := int(le.Uint32(d[4:]))
		w := string(d[16 : 16+4*n])
		if _, ok := at[w]; !ok {
			at[w] = len(words) / 4
			words = append(words, w...)
		}
		list = append(list, d[8:12]...)
		list = le.AppendUint16(le.AppendUint16(list, uint16(n)), uint16(at[w]))
	}
	for _, h := range hs {
		list = le.AppendUint32(list, h)
	}
	out := le.AppendUint32(le.AppendUint32(le.AppendUint32(le.AppendUint32(nil, headersMark), flags), uint32(len(hs))), uint32(len(words)/4))
	return append(append(append(out, list...), words...), "the names"...)
}

// asGame reads a model as the game does: the sizes from the table, the parts
// one after the other from the model.
func asGame(t *testing.T, table []byte, name string, d []byte) (secs []homSec) {
	t.Helper()
	h, err := openHeaders(table)
	must(t, err)
	i := h.find(nameHash(name))
	if i < 0 {
		t.Fatal(name, "is not in the table")
	}
	le := binary.LittleEndian
	e := table[16+8*i:]
	at, sum := 0x800, uint32(0)
	for k := 0; k < int(le.Uint16(e[4:])); k++ {
		w := le.Uint32(table[h.list()+4*(int(le.Uint16(e[6:]))+k):])
		s := homSec{w >> 24, at, int(w & 0xffffff)}
		for _, v := range d[s.off : s.off+s.size] {
			sum += uint32(v)
		}
		secs = append(secs, s)
		at = (at + s.size + 0x7ff) &^ 0x7ff
	}
	if sum != le.Uint32(e) {
		t.Error(name, "does not have the sum of the table")
	}
	return
}

func TestHeadersFollowModels(t *testing.T) {
	names := []string{"demo_body.hom", "w001_other.hom", "w002_third.hom"}
	for _, overlay := range []bool{false, true} {
		dir := t.TempDir()
		must(t, writeDemo(dir))
		p := filepath.Join(dir, solName)
		b, err := openBaf(p)
		must(t, err)
		repl, models := map[uint32][]byte{}, map[string][]byte{}
		for _, n := range names {
			models[n], repl[nameHash(n)] = summedBody(t), summedBody(t)
		}
		repl[headersHash] = demoHeaders(models, 3)
		var w bytes.Buffer
		must(t, writeBaf(&w, b, repl, false))
		b.Close()
		must(t, os.WriteFile(p, w.Bytes(), 0o644))
		knownSums[fmt.Sprintf("%x", sha256.Sum256(w.Bytes()))] = solName
		a := &App{}
		must(t, a.open(dir))
		a.g.st.Overlay = overlay
		do(t, a, "newMod", req{Name: "Shapes"})
		do(t, a, "modelLine", req{Name: names[0], Path: "size all", Value: "2"})
		_, out, err := a.g.wanted()
		must(t, err)
		if len(out) != 2 {
			t.Fatal(len(out))
		}
		// the sizes of this one change too: a shape with more triangles
		s, err := openShape(demoBody())
		must(t, err)
		r := s.parts[0].runs[0]
		n := &shaped{}
		for i := 0; i < 900; i++ {
			c := s.parts[0].corners[i%3]
			n.corners, n.base = append(n.corners, c), append(n.base, i%3)
			if i%3 == 0 {
				n.tris = append(n.tris, [3]int{i, i + 1, i + 2})
			}
		}
		big, err := s.build(map[*shapeRun]*shaped{r: n})
		must(t, err)
		a.edit.Files["models/big.hom"] = big
		a.edit.section("file", names[1], true).Ops = []*Op{{Path: "from", Op: "=", Val: "models/big.hom"}}
		must(t, a.saveEdit())
		do(t, a, "apply", req{})
		now, err := openBaf(p)
		must(t, err)
		table, err := now.Get(headersHash)
		must(t, err)
		for i, n := range names {
			d, err := now.Get(nameHash(n))
			must(t, err)
			secs, err := homIndex(d, len(d))
			must(t, err)
			if !slices.Equal(asGame(t, table, n, d), secs) {
				t.Error(n, "is read wrongly")
			}
			if (i == 2) != bytes.Equal(d, summedBody(t)) {
				t.Error(n, "wrong model in the game")
			}
		}
		if !bytes.HasSuffix(table, []byte("the names")) {
			t.Error("the end of the table was lost")
		}
		now.Close()
		f, err := openBaf(filepath.Join(dir, fontsName))
		must(t, err)
		if f.Has(headersHash) || f.Has(nameHash(names[0])) {
			t.Error("models went into Fonts.baf")
		}
		f.Close()
		do(t, a, "enable", req{ID: a.edit.ID, On: false})
		do(t, a, "apply", req{})
		if now, _ := os.ReadFile(p); !bytes.Equal(now, w.Bytes()) {
			t.Error("the original did not come back")
		}
	}
	for _, d := range [][]byte{nil, make([]byte, 40), demoHeaders(map[string][]byte{"a.hom": demoBody()}, 2), demoHeaders(map[string][]byte{"a.hom": demoBody()}, 3)[:20]} {
		if _, err := openHeaders(d); err == nil {
			t.Error("a wrong table was taken")
		}
	}
}
