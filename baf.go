package main

// Reading and writing Sudeki .baf archives.
//
// Layout (checked against the reader in Sudeki.exe): entry data on 0x800
// boundaries, then 256 index buckets (count, then offset/size/hash records,
// bucket = low byte of the hash), then a footer at file size - 0x80c:
// "baf" + version, index size, entry count. The rest of the footer is not read
// by the game.

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	bafAlign = 0x800
	bafTail  = 0x80C
)

// forgeMark sits in footer bytes the game ignores, so an archive written by
// this tool can always be told apart from an original.
var forgeMark = []byte("SUDEKIFORGE\x00")

type bafRec struct{ Off, Size, Hash uint32 }

type Baf struct {
	Path    string
	Version byte
	Flag    uint32
	Check   uint32
	Filler  byte
	Marked  bool
	Recs    []bafRec // in data order
	byHash  map[uint32]int
	start   int64 // where the index begins
	f       *os.File
	mu      sync.Mutex
}

// nameHash is the game's hash of an entry name.
func nameHash(name string) uint32 {
	var h uint32
	up := strings.ToUpper(name)
	for i := 0; i < len(up); i++ {
		if i&1 == 1 {
			h *= uint32(up[i])
		} else {
			h += uint32(up[i])
		}
	}
	return h
}

// entryHash accepts a name or "#80b93434" (optionally with an extension).
func entryHash(name string) (uint32, error) {
	if strings.HasPrefix(name, "#") {
		d := strings.SplitN(name[1:], ".", 2)[0]
		if len(d) != 8 {
			return 0, fmt.Errorf("%q: a hash name needs 8 hex digits", name)
		}
		v, err := strconv.ParseUint(d, 16, 32)
		if err != nil {
			return 0, fmt.Errorf("%q is not a valid hash name", name)
		}
		return uint32(v), nil
	}
	if name == "" {
		return 0, errors.New("empty file name")
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 0x20 || name[i] > 0x7e {
			return 0, fmt.Errorf("%q: file names must be plain ASCII", name)
		}
	}
	return nameHash(name), nil
}

func openBaf(path string) (*Baf, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	b := &Baf{Path: path, f: f}
	if err := b.readIndex(); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return b, nil
}

func (b *Baf) readIndex() error {
	st, err := b.f.Stat()
	if err != nil {
		return err
	}
	size := st.Size()
	if size < bafTail {
		return errors.New("too small to be a Sudeki archive")
	}
	foot := make([]byte, bafTail)
	if _, err := b.f.ReadAt(foot, size-bafTail); err != nil {
		return err
	}
	if string(foot[:3]) != "baf" || foot[3] < 2 || foot[3] > 4 {
		return errors.New("not a Sudeki .baf archive")
	}
	isz := int64(binary.LittleEndian.Uint32(foot[4:]))
	start := size - bafTail - isz
	if start < 0 {
		return errors.New("archive index is damaged")
	}
	idx := make([]byte, isz)
	if _, err := b.f.ReadAt(idx, start); err != nil {
		return err
	}
	return b.parseIndex(foot, idx, start)
}

// parseIndex reads the footer and index of an archive whose data ends at start.
func (b *Baf) parseIndex(foot, idx []byte, start int64) error {
	if len(foot) != bafTail || string(foot[:3]) != "baf" || foot[3] < 2 || foot[3] > 4 {
		return errors.New("not a Sudeki .baf archive")
	}
	b.start = start
	b.Version = foot[3]
	count := int(binary.LittleEndian.Uint32(foot[8:]))
	b.Flag = binary.LittleEndian.Uint32(foot[16:])
	b.Check = binary.LittleEndian.Uint32(foot[20:])
	b.Filler = foot[len(foot)-1]
	b.Marked = bytes.HasPrefix(foot[24:], forgeMark)
	if len(idx) != 256*4+count*12 {
		return errors.New("archive index is damaged")
	}
	b.byHash = make(map[uint32]int, count)
	o := 0
	for k := 0; k < 256; k++ {
		if o+4 > len(idx) {
			return errors.New("archive index is damaged")
		}
		n := int(binary.LittleEndian.Uint32(idx[o:]))
		o += 4
		if n < 0 || n > count || o+12*n > len(idx) {
			return errors.New("archive index is damaged")
		}
		for i := 0; i < n; i++ {
			r := bafRec{binary.LittleEndian.Uint32(idx[o:]), binary.LittleEndian.Uint32(idx[o+4:]), binary.LittleEndian.Uint32(idx[o+8:])}
			if int64(r.Off)+int64(r.Size) > start || int(r.Hash&0xff) != k {
				return errors.New("archive index is damaged")
			}
			b.Recs = append(b.Recs, r)
			o += 12
		}
	}
	if o != len(idx) || len(b.Recs) != count {
		return errors.New("archive index is damaged")
	}
	sort.SliceStable(b.Recs, func(i, j int) bool { return b.Recs[i].Off < b.Recs[j].Off })
	for i, r := range b.Recs {
		b.byHash[r.Hash] = i
	}
	return nil
}

func (b *Baf) Close() {
	if b != nil && b.f != nil {
		b.f.Close()
	}
}

func (b *Baf) Has(h uint32) bool { _, ok := b.byHash[h]; return ok }

func (b *Baf) Size(h uint32) int64 {
	if i, ok := b.byHash[h]; ok {
		return int64(b.Recs[i].Size)
	}
	return -1
}

func (b *Baf) Get(h uint32) ([]byte, error) {
	i, ok := b.byHash[h]
	if !ok {
		return nil, fmt.Errorf("entry #%08x is not in %s", h, b.Path)
	}
	r := b.Recs[i]
	out := make([]byte, r.Size)
	_, err := b.f.ReadAt(out, int64(r.Off))
	return out, err
}

// writeBaf writes base with entries replaced or added. With nothing changed
// and mark false the result is byte for byte the original.
func writeBaf(w io.Writer, base *Baf, repl map[uint32][]byte, mark bool) error {
	bw := bufio.NewWriterSize(w, 1<<20)
	var pos int64
	var recs []bafRec
	pad := make([]byte, bafAlign)
	put := func(h uint32, d []byte) error {
		if pos+int64(len(d))+bafAlign > 0xFFFFFFFF {
			return errors.New("the merged archive would be larger than 4 GB")
		}
		recs = append(recs, bafRec{uint32(pos), uint32(len(d)), h})
		if _, err := bw.Write(d); err != nil {
			return err
		}
		pos += int64(len(d))
		if r := pos % bafAlign; r != 0 {
			bw.Write(pad[:bafAlign-r])
			pos += bafAlign - r
		}
		return nil
	}
	for _, r := range base.Recs {
		d, ok := repl[r.Hash]
		if !ok {
			var err error
			if d, err = base.Get(r.Hash); err != nil {
				return err
			}
		}
		if err := put(r.Hash, d); err != nil {
			return err
		}
	}
	var added []uint32
	for h := range repl {
		if !base.Has(h) {
			added = append(added, h)
		}
	}
	sort.Slice(added, func(i, j int) bool { return added[i] < added[j] })
	for _, h := range added {
		if err := put(h, repl[h]); err != nil {
			return err
		}
	}
	bw.Write(buildTail(recs, pos, base, mark))
	return bw.Flush()
}

// buildTail makes everything after the data: a gap, the index, the footer.
func buildTail(recs []bafRec, pos int64, base *Baf, mark bool) []byte {
	sort.SliceStable(recs, func(i, j int) bool {
		a, b := recs[i], recs[j]
		if a.Hash&0xff != b.Hash&0xff {
			return a.Hash&0xff < b.Hash&0xff
		}
		return a.Hash < b.Hash
	})
	var idx bytes.Buffer
	le := binary.LittleEndian
	u32 := func(v uint32) { idx.Write(le.AppendUint32(nil, v)) }
	k := 0
	for bucket := uint32(0); bucket < 256; bucket++ {
		n := k
		for n < len(recs) && recs[n].Hash&0xff == bucket {
			n++
		}
		u32(uint32(n - k))
		for ; k < n; k++ {
			u32(recs[k].Off)
			u32(recs[k].Size)
			u32(recs[k].Hash)
		}
	}
	end := pos + int64(idx.Len()) + 12
	end += (bafAlign-end%bafAlign)%bafAlign + bafAlign
	out := make([]byte, end-12-int64(idx.Len())-pos)
	out = append(out, idx.Bytes()...)
	foot := bytes.Repeat([]byte{base.Filler}, bafTail)
	copy(foot, "baf")
	foot[3] = base.Version
	le.PutUint32(foot[4:], uint32(idx.Len()))
	le.PutUint32(foot[8:], uint32(len(recs)))
	le.PutUint32(foot[12:], uint32(end))
	le.PutUint32(foot[16:], base.Flag)
	le.PutUint32(foot[20:], base.Check)
	if mark {
		copy(foot[24:], forgeMark)
	}
	return append(out, foot...)
}

// whole returns a file with the bytes behind it, when its first node says it
// is a little longer than the index does. That is what inserting bytes in a
// hex editor leads to.
func (b *Baf) whole(r bafRec, d []byte) []byte {
	if len(d) < 8 || !looksTagged(append(d[:len(d):len(d)], make([]byte, bafAlign)...)) {
		return d
	}
	n := int64(binary.LittleEndian.Uint32(d) &^ leafBit)
	if n <= int64(len(d)) || n > int64(len(d))+bafAlign || int64(r.Off)+n > b.start {
		return d
	}
	out := make([]byte, n)
	if _, err := b.f.ReadAt(out, int64(r.Off)); err != nil {
		return d
	}
	return out
}
