package main

// The opening movies. After the logos, a game script plays fma01_poem.bik
// before the title screen. The same movie is used again later, so its file
// must stay. When a new game starts, another script plays fma02_ic.bik, and
// only then. A few instructions in front of the game's PlayMovie function make
// the first use of the one, and every use of the other, return at once. Later
// movies are named with their folder and are not touched.

import (
	"bytes"
	"encoding/binary"
	"errors"
)

var introPatch = Patch{ID: "intro", Name: "Skip the opening movies", Options: [][2]string{{"", "Off"}, {"on", "On"}}, Hidden: true,
	apply: func(b []byte, _ string) error {
		at, err := findOnly(b, "55 8b ec 83 e4 f8 83 ec 14 53 56 57 e8 ?? ?? ?? ?? a1 ?? ?? ?? ?? 8b 0d ?? ?? ?? ?? 8b 51 48 8b 78 44 8b 45 08 52 33 db 50")
		if err != nil {
			return err
		}
		pe, err := peHeader(b)
		if err != nil {
			return err
		}
		le := binary.LittleEndian
		type section struct{ head, vsize, va, rsize, raw int }
		find := func(name string) (s section, ok bool) {
			first := pe + 24 + int(le.Uint16(b[pe+20:]))
			for i := 0; i < int(le.Uint16(b[pe+6:])); i++ {
				h := first + 40*i
				if h+40 > len(b) {
					break
				}
				if string(bytes.TrimRight(b[h:h+8], "\x00")) == name {
					u := func(o int) int { return int(le.Uint32(b[h+o:])) }
					return section{h, u(8), u(12), u(16), u(20)}, true
				}
			}
			return s, false
		}
		text, ok1 := find(".text")
		data, ok2 := find(".data")
		if !ok1 || !ok2 || at < text.raw || at >= text.raw+text.vsize {
			return errUnknownExe
		}
		// The code goes into the unused end of the code section, and the
		// "already skipped" mark into the unused, zeroed end of the data.
		// Everything is relative, as Windows may move the program in memory.
		cave := (text.vsize + 15) &^ 15
		mark := (data.vsize + 3) &^ 3
		if mark&0xfff == 0 || mark&0xfff > 0xff0 {
			return errors.New("there is no room for this change in this version of the game program")
		}
		caveVA, markVA, playVA := text.va+cave, data.va+mark, text.va+at-text.raw
		c := []byte{0xe8, 0, 0, 0, 0, 0x59, 0x8d, 0x89} // call next; pop ecx; lea ecx, [ecx+mark]
		c = le.AppendUint32(c, uint32(int32(markVA-(caveVA+5))))
		c = append(c, 0x8b, 0x54, 0x24, 0x04, 0x8b, 0x02, 0x0d, 0x20, 0x20, 0x20, 0x20) // first four letters, in lower case
		c = append(c, 0x3d, 'f', 'm', 'a', '0', 0x75, 0x11)                             // not "fma0": play
		c = append(c, 0x80, 0x7a, 0x04, '2', 0x74, 0x08)                                // fma02, the one of a new game: skip
		c = append(c, 0x80, 0x39, 0x00, 0x75, 0x06, 0xc6, 0x01, 0x01)                   // marked already: play; mark
		c = append(c, 0xb0, 0x01, 0xc3)                                                 // return true
		play := len(c)
		c = append(c, 0x55, 0x8b, 0xec, 0x83, 0xe4, 0xf8, 0xe9) // the replaced instructions, then back
		c = le.AppendUint32(c, uint32(int32(playVA+6-(caveVA+play+11))))
		room := b[text.raw+cave:]
		if cave+len(c) > text.rsize || len(room) < len(c) || len(bytes.Trim(room[:len(c)], "\x00\xcc")) > 0 {
			return errors.New("there is no room for this change in this version of the game program")
		}
		copy(room, c)
		le.PutUint32(b[text.head+8:], uint32(cave+len(c)))
		b[at] = 0xe9
		le.PutUint32(b[at+1:], uint32(int32(caveVA-(playVA+5))))
		b[at+5] = 0x90
		return nil
	}}
