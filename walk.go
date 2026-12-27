package main

// Walking in first person. The game's own first person view is for looking
// around: the walking keys turn the view, and a key that is held when it begins
// stays held. So that view is not used. The camera behind the hero stays, with
// its controls, and a piece of code puts the picture to the hero's eyes after
// the camera has moved, looking freely where the mouse or the right stick says.
// The game's key to hold for first person switches it, its other key does
// nothing. The same piece of code changes the field of view, and moves the
// camera around the hero with the mouse. In first person, fights,
// scenes and climbing have cameras of their own, so they look as always. What
// Ailish can reveal only in the first person view of the game works here too.
// The code is runtime/walk/walk.c.

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"strings"
)

var walkPatch = Patch{ID: "walk", Name: "View toggle", Help: "Allows Sudeki to be played in first person or third person as any character using the existing camera toggle key (with mod enabled).",
	Options: [][2]string{{"", "Off"}, {"on", "On"}}, apply: none}

//go:embed runtime/walk/walk.bin
var walkCode []byte

//go:embed runtime/walk/walk.rel
var walkMoves string // where the code holds addresses of its own

// How wide the view is from left to right, in degrees. The original has
// ownAngle in most places and 70 in some, see camera.cfg.
const ownAngle = 65

var angles, angleRange = [][2]string{{"", "Original"}, {"80", "80\u00b0"}}, []float64{50, 105, 1}

// angleOf turns what versions up to 1.42 kept, how much wider the picture is, into degrees.
func angleOf(v string) string {
	k, err := strconv.ParseFloat(v, 64)
	if err != nil || k <= 0 || k > 5 {
		return v
	}
	a := math.Round(math.Atan(k*math.Tan(ownAngle*math.Pi/360)) * 360 / math.Pi)
	if a == ownAngle {
		return ""
	}
	return strconv.Itoa(int(min(max(a, angleRange[0]), angleRange[1])))
}

var viewPatch = Patch{ID: "fov", Name: "FOV", Help: "Third person camera field of view", Options: angles, Range: angleRange, apply: none}
var eyesPatch = Patch{ID: "eyesfov", Name: "FPV FOV", Help: "First person camera field of view.", Options: angles, Range: angleRange, apply: none}

var mousePatch = Patch{ID: "mouse", Name: "Free camera control",
	Options: [][2]string{{"", "Off"}, {"0.6", "Slow"}, {"1", "Normal"}, {"1.6", "Fast"}, {"2.5", "Very fast"}}, apply: none}

func none([]byte, string) error { return nil } // patchView does all three at once

// needsView tells whether the piece of code is used.
func needsView(want map[string]string) bool {
	return want["walk"] != "" || want["fov"] != "" || want["eyesfov"] != "" || want["mouse"] != ""
}

func patchView(b []byte, want map[string]string) error {
	le := binary.LittleEndian
	secs, err := peSections(b)
	if err != nil {
		return err
	}
	pe, _ := peHeader(b)
	base := int(le.Uint32(b[pe+24+28:]))
	text, data, own := secs[".text"], secs[".data"], secs[walkSection]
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
	run := func(at int) int { return base + text.va + at - text.raw } // its address in the running program
	call := func(at int) int {
		if b[at] != 0xe8 {
			err = errUnknownExe
		}
		return run(at) + 5 + int(int32(le.Uint32(b[at+1:])))
	}
	global := func(at int) int { return int(le.Uint32(b[at:])) }
	start := find("d9 42 0c d9 5c 24 44 e8 ?? ?? ?? ?? 8b 43 30 85 c0 74 2f") + 7
	end := find("8b 50 0c 56 ff d2 8b bb d0 00 00 00 85 ff 74 18 83 c7 04") + 6
	key := find("8b 0d ?? ?? ?? ?? 51 e8 ?? ?? ?? ?? 8b f5 e8 ?? ?? ?? ?? d9 05")
	hold := find("56 e8 ?? ?? ?? ?? 6a 01 8b c6 eb 15") + 1
	look := find("f6 40 60 01 0f 84 ?? ?? ?? ?? 8b 43 44 8b 51 44")
	act := find("0f 84 ?? ?? ?? ?? f6 46 60 01 0f 85 ?? ?? ?? ?? 53 8b 9d 8c 00 00 00") + 6
	flag := find("8a 51 60 32 d0 80 e2 01 30 51 60 83 ec 18 57 84 c0 75 6d a1")
	party := find("a1 ?? ?? ?? ?? 83 ec 0c 57 85 c0 74 29 8d 88 90 00 00 00")
	pad := find("a1 ?? ?? ?? ?? 83 88 d0 01 00 00 01 8a 85 90 00 00 00")
	config := find("b8 97 00 00 00 8b ce e8 ?? ?? ?? ?? d9 5c 24 10 b8 96") + 7
	drop := find("8d 4c 24 18 e8 ?? ?? ?? ?? 8b 6c 24 30 85 db") + 4
	hide := find("b8 04 00 00 00 e8 ?? ?? ?? ?? eb 07 6a 04 e8 ?? ?? ?? ?? 8b 4c 24 0c 8b b9 c0 00 00 00")
	arms := find("8b c7 e8 ?? ?? ?? ?? 84 c0 74 08 53 8b cf e8 ?? ?? ?? ??")
	way := find("51 53 55 56 8b 74 24 1c 32 db 57 85 f6 74 04 d9 e8 d9 1e 8b 68 38 85 ed 74 22") // how far the camera can go from the hero
	enter := find("83 ec 0c 80 7c 24 10 00 b9 f8 c7 99 02 75 05 b9 f8 d7 99 02 8b 47 50")        // may somebody who shoots go into first person
	wheel := find("db 44 24 1c 8b 44 24 1c dc 35 ?? ?? ?? ?? d9 5c 24 10 83 f8 01 7e")
	blur := find("51 8b 0d ?? ?? ?? ?? d9 1c 24 e8 ?? ?? ?? ?? 80 8d 58 02 00 00 01") // the game's own way into first person
	kept := find("d9 81 d0 00 00 00 d9 58 40 8b 4a 34 d9 81 d4 00 00 00 d9 58 44")    // reads the angle, to keep the view as it is
	may := find("8b 56 50 f7 c2 60 c5 89 02 0f 87 ?? ?? ?? ?? 8b 4e 10 8b 81 94 00 00 00")
	if err != nil {
		return err
	}
	to := func(at int) int { return at + 4 + int(int32(le.Uint32(b[at:]))) } // where a jump goes, in the file
	seen := to(act + 6)
	if seen < text.raw || seen+24 > text.raw+text.vsize {
		return errUnknownExe
	}
	mem := (data.vsize+3)&^3 + 16 // zeroed room behind the data, after the marks of the other changes
	if mem&0xfff < 16 || mem&0xfff > 0xe00 || own.rsize < len(walkCode) {
		return errUnknownExe
	}
	c, at := append([]byte{}, walkCode...), base+own.va
	table := []int{base + data.va + mem, global(key + 2), global(flag + 0x14), global(party + 1), global(pad + 1),
		call(config), call(drop), call(hide + 14), call(hide + 5), call(arms + 14), call(arms + 2), run(may), call(flag + 0x7b), call(start), call(key + 7),
		call(seen + 0x13), call(hold), run(hold + 0x41), run(to(look + 6)), run(seen), run(to(act - 4))}
	if err != nil {
		return err
	}
	var moves []int
	for i, v := range table {
		le.PutUint32(c[4*i:], uint32(v))
		moves = append(moves, 4*i)
	}
	for _, f := range strings.Fields(walkMoves) {
		o, _ := strconv.ParseUint(f, 16, 32)
		le.PutUint32(c[o:], le.Uint32(c[o:])+uint32(at))
		moves = append(moves, int(o))
	}
	for i, id := range []string{"fov", "eyesfov"} {
		k := 0.0 // as the game has it
		if v := want[id]; v != "" {
			if k, err = strconv.ParseFloat(v, 64); err != nil || !(k >= angleRange[0] && k <= angleRange[1]) {
				return errors.New("unknown field of view")
			}
			k = math.Tan(k * math.Pi / 360)
		}
		le.PutUint32(c[4*(21+i):], math.Float32bits(float32(k)))
	}
	speed := 0.0
	if v := want["mouse"]; v != "" {
		if speed, err = strconv.ParseFloat(v, 32); err != nil || speed < 0.1 || speed > 5 {
			return errors.New("unknown speed of the camera")
		}
	}
	le.PutUint32(c[4*24:], math.Float32bits(float32(speed)))
	le.PutUint32(c[4*23:], uint32(run(way)))
	le.PutUint32(c[4*26:], uint32(run(enter)+8))
	le.PutUint32(c[4*27:], uint32(call(blur+10)))
	le.PutUint32(c[4*28:], uint32(global(blur+3)))
	if err != nil {
		return err
	}
	moves = append(moves, 4*23, 4*26, 4*27, 4*28)
	if want["walk"] != "" {
		le.PutUint32(c[4*25:], 1)
	}
	if err := addMoves(b, own.va, moves); err != nil {
		return err
	}
	copy(b[own.raw:], c)
	for i, p := range []int{start, end, key + 7, hold, look, act, enter, wheel, kept} {
		if i > 1 && i < 7 && want["walk"] == "" || i == 7 && speed == 0 {
			continue
		}
		b[p] = 0xe8
		if i == 6 {
			b[p] = 0xe9
		}
		le.PutUint32(b[p+1:], uint32(int32(at+120+5*i-(run(p)+5))))
		if i == 6 || i == 7 {
			copy(b[p+5:], "\x90\x90\x90")
		} else if i == 8 {
			b[p+5] = 0x90
		}
	}
	b[end+5] = 0x90
	if want["walk"] != "" {
		copy(b[look+5:], "\x90\x90\x90\x90\x90")
		copy(b[act+5:], "\x90\x90\x90\x90\x90")
	}
	return nil
}

// addMoves lists the addresses in a new piece of code, as Windows may put the
// program somewhere else in memory. The list has a part for each page.
func addMoves(b []byte, page int, at []int) error {
	le := binary.LittleEndian
	pe, _ := peHeader(b)
	dir := pe + 24 + 96 + 5*8
	secs, err := peSections(b)
	if err != nil {
		return err
	}
	s, size := secs[".reloc"], int(le.Uint32(b[dir+4:]))
	pages := map[int][]int{}
	last := 0
	for _, o := range at {
		pages[o>>12] = append(pages[o>>12], o&0xfff)
		last = max(last, o>>12)
	}
	var add []byte
	for i := 0; i <= last; i++ {
		l := pages[i]
		if len(l) == 0 {
			continue
		}
		add = le.AppendUint32(add, uint32(page+i*0x1000))
		add = le.AppendUint32(add, uint32(8+(len(l)+1)&^1*2))
		for _, o := range l {
			add = le.AppendUint16(add, uint16(3<<12|o))
		}
		if len(l)%2 == 1 {
			add = le.AppendUint16(add, 0)
		}
	}
	if s.va != int(le.Uint32(b[dir:])) || size%4 != 0 || size > s.vsize || size+len(add) > s.rsize || len(bytes.Trim(b[s.raw+size:s.raw+size+len(add)], "\x00")) > 0 {
		return errUnknownExe
	}
	copy(b[s.raw+size:], add)
	le.PutUint32(b[dir+4:], uint32(size+len(add)))
	le.PutUint32(b[s.head+8:], uint32(max(s.vsize, size+len(add))))
	return nil
}

// The end of the code section is nearly full, so this code has a section of
// its own.
const walkSection = ".hexam"

// addSection makes room for size bytes, of which the first full are in the file.
func addSection(b []byte, name string, full, size int, kind uint32) ([]byte, error) {
	pe, err := peHeader(b)
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	n := int(le.Uint16(b[pe+6:]))
	head := pe + 24 + int(le.Uint16(b[pe+20:])) + 40*n
	round := func(v, to int) int { return (v + to - 1) / to * to }
	page, unit := int(le.Uint32(b[pe+24+32:])), int(le.Uint32(b[pe+24+36:]))
	if n == 0 || page <= 0 || unit <= 0 || head+40 > int(le.Uint32(b[pe+24+60:])) || head+40 > len(b) || len(bytes.Trim(b[head:head+40], "\x00")) > 0 {
		return nil, errUnknownExe
	}
	secs, err := peSections(b)
	if err != nil {
		return nil, err
	}
	va := 0
	for _, s := range secs {
		va = max(va, round(s.va+max(s.vsize, s.rsize), page))
	}
	raw, rsize := round(len(b), unit), round(full, unit)
	out := make([]byte, raw+rsize)
	copy(out, b)
	h := out[head:]
	copy(h[:8], name)
	for i, v := range []int{size, va, rsize, raw} {
		le.PutUint32(h[8+4*i:], uint32(v))
	}
	le.PutUint32(h[36:], kind)
	le.PutUint16(out[pe+6:], uint16(n+1))
	le.PutUint32(out[pe+24+56:], uint32(va+round(size, page)))
	return out, nil
}
