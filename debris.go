package main

// Broken barrels, crates and pots stay. In the game the pieces are part of the
// thing: one clip lets them fly apart and then go. A piece of code looks through
// that clip when a thing breaks and leaves out the end, and the game then does
// not remove the thing, see
// runtime/debris/debris.c. It needs room of its own, so its section can be
// written to as well.

import (
	_ "embed"
	"encoding/binary"
	"strconv"
	"strings"
)

var debrisPatch = Patch{ID: "debris", Name: "No destruction fade", Help: "The pieces of barrels, crates and pots lie where they fell until you leave the area.",
	Options: [][2]string{{"", "Off"}, {"on", "On"}}, apply: patchDebris}

//go:embed runtime/debris/debris.bin
var debrisCode []byte

//go:embed runtime/debris/debris.rel
var debrisMoves string

//go:embed runtime/debris/debris.size
var debrisSize string

const debrisSection = ".hexad"

func debrisRoom() int { n, _ := strconv.Atoi(strings.TrimSpace(debrisSize)); return n }

func patchDebris(b []byte, _ string) error {
	le := binary.LittleEndian
	secs, err := peSections(b)
	if err != nil {
		return err
	}
	pe, _ := peHeader(b)
	base := int(le.Uint32(b[pe+24+28:]))
	text, rdata, own := secs[".text"], secs[".rdata"], secs[debrisSection]
	find := func(pat string) int {
		at, e := findOnly(b, pat)
		if e == nil && (at < text.raw || at+200 > text.raw+text.vsize) {
			e = errUnknownExe
		}
		if e != nil {
			err = e
			return text.raw + 200
		}
		return at
	}
	run := func(at int) int { return base + text.va + at - text.raw }
	call := func(at int) int {
		if b[at] != 0xe8 {
			err = errUnknownExe
		}
		return run(at) + 5 + int(int32(le.Uint32(b[at+1:])))
	}
	// where each animated thing is moved on, and the two places where a clip is read
	frame := find("55 8b ec 83 e4 f8 8b 45 08 83 ec 34 53 56 57 50 8b d9 e8 ?? ?? ?? ?? 8b 4b 10 8b 41 44") + 18
	many := find("52 8b 14 19 52 50 e8 ?? ?? ?? ?? 47 83 c3 24 3b be a0 00 00 00") + 6
	one := find("c7 41 08 ff ff ff ff 8b 57 08 56 52 e8 ?? ?? ?? ?? 80 7f 6f 00") + 12
	// what happens when that clip has ended, and in it the removal
	over := find("83 fa 03 76 ?? 81 fe bf 00 00 00 74") + 3
	gone := find("6a 01 50 57 e8 ?? ?? ?? ?? 8d 4c 24 14 e8 ?? ?? ?? ?? 5f 5e 5b 8b e5 5d c2 04 00") + 4
	class := func(name string) int {
		v, e := classTable(b, name, 0)
		if err == nil {
			err = e
		}
		return v
	}
	kind, number, colour := class(".?AVBreakableEntity@@"), class(".?AVcFloatAnim@@"), class(".?AVcVector4Anim@@")
	if err != nil {
		return err
	}
	read, on, removal := call(many), call(frame), call(gone)
	over += 3 + int(int8(b[over+1])) // the jump goes to a push and a call
	end := frame + 11
	if string(b[end:end+4]) != "\x85\xc0\x0f\x84" {
		return errUnknownExe
	}
	finish, rest := call(over), run(end+8)+int(int32(le.Uint32(b[end+4:])))
	if err != nil {
		return err
	}
	if call(one) != read || own.rsize < len(debrisCode) || kind < base+rdata.va {
		return errUnknownExe
	}
	c, at := append([]byte{}, debrisCode...), base+own.va
	var moves []int
	for _, f := range strings.Fields(debrisMoves) {
		o, _ := strconv.ParseUint(f, 16, 32)
		le.PutUint32(c[o:], le.Uint32(c[o:])+uint32(at))
		moves = append(moves, int(o))
	}
	for _, v := range [][2]int{{0, read}, {1, kind}, {2, on}, {4, finish}, {5, rest}, {6, removal}, {7, number}, {8, colour}} {
		le.PutUint32(c[4*v[0]:], uint32(v[1]))
		moves = append(moves, 4*v[0])
	}
	if err := addMoves(b, own.va, moves); err != nil {
		return err
	}
	copy(b[own.raw:], c)
	for _, p := range [][2]int{{frame, 64}, {many, 69}, {one, 69}, {gone, 74}} {
		le.PutUint32(b[p[0]+1:], uint32(int32(at+p[1]-(run(p[0])+5))))
	}
	return nil
}

// classTable finds the table of functions of a class by the class's name, which
// the program holds as well. A class can have more than one; part says for which
// of its bases.
func classTable(b []byte, name string, part uint32) (int, error) {
	le := binary.LittleEndian
	secs, err := peSections(b)
	if err != nil {
		return 0, err
	}
	pe, _ := peHeader(b)
	base := int(le.Uint32(b[pe+24+28:]))
	r, d := secs[".rdata"], secs[".data"]
	if r.raw <= 0 || r.raw+r.rsize > len(b) || d.raw <= 0 || d.raw+d.rsize > len(b) {
		return 0, errUnknownExe
	}
	at := strings.Index(string(b[d.raw:d.raw+d.rsize]), name+"\x00")
	if at < 8 {
		return 0, errUnknownExe
	}
	class, found := uint32(base+d.va+at-8), 0
	ro := b[r.raw : r.raw+r.rsize]
	for o := 0; o+20 <= len(ro); o += 4 {
		if le.Uint32(ro[o+12:]) != class || le.Uint32(ro[o:]) != 0 || le.Uint32(ro[o+4:]) != part {
			continue
		}
		info := uint32(base + r.va + o)
		for q := 0; q+8 <= len(ro); q += 4 {
			if le.Uint32(ro[q:]) == info {
				if found != 0 {
					return 0, errUnknownExe
				}
				found = base + r.va + q + 4
			}
		}
	}
	if found == 0 {
		return 0, errUnknownExe
	}
	return found, nil
}
