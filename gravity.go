package main

import (
	"encoding/binary"
	"math"
	"strconv"
)

// Everybody who can fall has a pull of his own, and all get it from one number
// that nothing else in the program uses.
var gravityPatch = Patch{ID: "gravity", Name: "Gravity", Help: "How fast everybody falls. Jumps and hits that throw somebody follow the animations, so only the way down from an edge changes.",
	Options: [][2]string{{"", "Original"}, {"0.5", "Half"}, {"0.17", "As on the moon"}, {"2", "Double"}},
	apply: func(b []byte, v string) error {
		k, err := strconv.ParseFloat(v, 32)
		if err != nil || k < 0.1 || k > 5 {
			return errUnknownExe
		}
		at, err := findOnly(b, "d9 05 ?? ?? ?? ?? d9 5e 4c d9 c9 d9 5e 2c")
		if err != nil {
			return err
		}
		le := binary.LittleEndian
		secs, err := peSections(b)
		if err != nil {
			return err
		}
		pe, _ := peHeader(b)
		r, t := secs[".rdata"], secs[".text"]
		addr := le.Uint32(b[at+2:])
		o := int(addr) - int(le.Uint32(b[pe+24+28:])) - r.va
		if o < 0 || o+4 > r.rsize || r.raw+o+4 > len(b) || math.Float32frombits(le.Uint32(b[r.raw+o:])) != 9.8 {
			return errUnknownExe
		}
		uses := 0
		for i := t.raw; i+4 <= t.raw+t.vsize && i+4 <= len(b); i++ {
			if le.Uint32(b[i:]) == addr {
				uses++
			}
		}
		if uses != 1 {
			return errUnknownExe
		}
		le.PutUint32(b[r.raw+o:], math.Float32bits(float32(9.8*k)))
		return nil
	}}
