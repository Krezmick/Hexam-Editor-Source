package main

// hom.inf is a table of the headers of all models. The game reads the sizes of
// the parts of a model from there and not from the model, so a changed model
// needs its new sizes in the table too: with the old ones the game reads it
// wrongly and crashes.
//
// The table: a mark, flags (1: hashes of the names, 2: the names themselves),
// how many models, how many words. For each model its sum, the number of its
// parts and where their words begin; the hashes, in rising order; the words,
// each a kind and a size as in the model; the names.

import (
	"encoding/binary"
	"errors"
	"slices"
	"sort"
	"strings"
)

const headersMark = 0x484d4601

var headersHash = nameHash("hom.inf")

type headers struct {
	d             []byte
	models, words int
}

func openHeaders(d []byte) (*headers, error) {
	bad := errors.New("the table of the models (hom.inf) is not as this program knows it")
	if len(d) < 16 {
		return nil, bad
	}
	u := func(at int) int { return int(binary.LittleEndian.Uint32(d[at:])) }
	h := &headers{append([]byte(nil), d...), u(8), u(12)}
	if u(0) != headersMark || u(4)&1 == 0 || h.models > 1<<20 || h.words > 1<<20 || len(d) < 16+12*h.models+4*h.words {
		return nil, bad
	}
	return h, nil
}

func (h *headers) hashes() int { return 16 + 8*h.models }
func (h *headers) list() int   { return 16 + 12*h.models }

func (h *headers) find(name uint32) int {
	at := func(i int) uint32 { return binary.LittleEndian.Uint32(h.d[h.hashes()+4*i:]) }
	i := sort.Search(h.models, func(i int) bool { return at(i) >= name })
	if i < h.models && at(i) == name {
		return i
	}
	return -1
}

// set writes the header of a model. The new words come after all others, since
// models can share theirs. A model that is not in the table is left alone;
// the game has to read the header of such a one from the model.
func (h *headers) set(name uint32, model []byte) (changed bool, err error) {
	secs, err := homIndex(model, len(model))
	if err != nil {
		return false, err
	}
	i := h.find(name)
	if i < 0 {
		return false, nil
	}
	e := h.d[16+8*i:]
	n, at := int(binary.LittleEndian.Uint16(e[4:])), int(binary.LittleEndian.Uint16(e[6:]))
	words := model[16 : 16+4*len(secs)]
	same := n == len(secs) && at+n <= h.words && slices.Equal(h.d[h.list()+4*at:h.list()+4*(at+n)], words)
	if same && slices.Equal(e[:4], model[8:12]) {
		return false, nil
	}
	copy(e, model[8:12])
	if same {
		return true, nil
	}
	if h.words > 65535 {
		return false, errors.New("too many changed models: the game's table of models is full")
	}
	binary.LittleEndian.PutUint16(e[4:], uint16(len(secs)))
	binary.LittleEndian.PutUint16(e[6:], uint16(h.words))
	h.d = slices.Insert(h.d, h.list()+4*h.words, words...)
	h.words += len(secs)
	binary.LittleEndian.PutUint32(h.d[12:], uint32(h.words))
	return true, nil
}

func isModel(d []byte) bool { return strings.HasPrefix(string(d[:min(4, len(d))]), "HOM\x05") }

// tellHeaders brings the table up to date with the models that are written.
func (g *Game) tellHeaders(out map[uint32][]byte) error {
	var l []uint32
	for k, d := range out {
		if isModel(d) {
			l = append(l, k)
		}
	}
	if len(l) == 0 || !g.has(headersHash) {
		return nil
	}
	slices.Sort(l)
	d := out[headersHash]
	if d == nil {
		var err error
		if d, err = g.entry(headersHash); err != nil {
			return err
		}
	}
	h, err := openHeaders(d)
	if err != nil {
		return err
	}
	any := false
	for _, k := range l {
		c, err := h.set(k, out[k])
		if err != nil {
			return errors.New(g.nameOf(k) + ": " + err.Error())
		}
		any = any || c
	}
	if any {
		out[headersHash] = h.d
	}
	return nil
}
