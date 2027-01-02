package main

// Characters stay where a cutscene puts them. In the game itself they can push
// each other away: somebody who walks shoves those who stand, and two who stand
// too close slide apart. The scripts of some scenes switch that off, most do
// not. Here they do not touch each other while a cutscene plays.
//
// With several hundred pictures a second it is worse, everywhere. A step gets so
// short that the game does not look at what is in the way, so somebody who walks
// ends up inside of somebody else. And who gets stuck is moved on by the same
// step in each picture, however many there are.
// See runtime/steady/steady.s.

import (
	_ "embed"
	"encoding/binary"
	"strconv"
	"strings"
)

var steadyPatch = Patch{ID: "steady", Name: "Steady characters", Help: "In cutscenes characters no longer push each other out of their places, and very high frame rates no longer let them slide or walk into each other.",
	Options: [][2]string{{"", "Off"}, {"on", "On"}}, apply: later}

//go:embed runtime/steady/steady.bin
var steadyCode []byte

//go:embed runtime/steady/steady.rel
var steadyMoves string

const steadySection = ".hexas"

func patchSteady(b []byte) error {
	le := binary.LittleEndian
	secs, err := peSections(b)
	if err != nil {
		return err
	}
	pe, _ := peHeader(b)
	base := int(le.Uint32(b[pe+24+28:]))
	text, own := secs[".text"], secs[steadySection]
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
	global := func(at int) int { return int(le.Uint32(b[at:])) }
	tsa := find("a1 ?? ?? ?? ?? 85 c0 74 04 8a 40 74 c3 32 c0 c3")           // does a cutscene play
	pad := find("a1 ?? ?? ?? ?? 83 88 d0 01 00 00 01 8a 85 90 00 00 00") + 1 // what the player steers with
	apart := find("d9 44 24 1c 83 ec 08 d9 5c 24 04 8d 4c 24 60 d9 44 24 20 d9 1c 24 51 56 53 57 e8") + 26
	meets := find("c6 44 24 0f 01 8d 54 24 20 52 8d 44 24 30 50 53 8b fe e8 ?? ?? ?? ?? 3c 01 75 0c") + 18
	speed := find("d9 5e 38 d9 43 0c 51 d9 1c 24 e8 ?? ?? ?? ?? 80 8e be 00 00 00 08") + 10
	step := find("d9 5c 24 08 d9 05 ?? ?? ?? ?? d9 c0 d8 0c 24 d9 5c 24 0c") + 6
	way := find("dc 44 24 48 d9 5c 24 24 d9 44 24 24 d8 1d ?? ?? ?? ?? df e0 f6 c4 41 0f 85") + 14
	if err != nil {
		return err
	}
	from := []int{global(tsa + 1), global(pad), call(apart), call(meets), call(speed), global(step)}
	if err != nil {
		return err
	}
	if own.rsize < len(steadyCode) {
		return errUnknownExe
	}
	c, at := append([]byte{}, steadyCode...), base+own.va
	var moves []int
	for _, f := range strings.Fields(steadyMoves) {
		o, _ := strconv.ParseUint(f, 16, 32)
		le.PutUint32(c[o:], le.Uint32(c[o:])+uint32(at))
		moves = append(moves, int(o))
	}
	for i, v := range from {
		le.PutUint32(c[4*i:], uint32(v))
		moves = append(moves, 4*i)
	}
	if err := addMoves(b, own.va, moves); err != nil {
		return err
	}
	copy(b[own.raw:], c)
	for i, p := range []int{apart, meets, speed} {
		le.PutUint32(b[p+1:], uint32(int32(at+48+5*i-(run(p)+5))))
	}
	le.PutUint32(b[step:], uint32(at+24)) // these places are already in the list of addresses
	le.PutUint32(b[way:], uint32(at+28))
	return nil
}

// later is for a patch that patchExe makes before the others.
func later([]byte, string) error { return nil }
