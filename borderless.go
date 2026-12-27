package main

// The borderless window. The frame goes away, and just before the window is
// made the game asks Windows how large the screen is. The game does not tell
// Windows that it handles display scaling, so with 125 or 150 percent a window
// of "the screen's size" would be larger than the screen. That is told first.

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
)

type peSection struct{ head, vsize, va, rsize, raw int }

func peSections(b []byte) (map[string]peSection, error) {
	pe, err := peHeader(b)
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	out := map[string]peSection{}
	first := pe + 24 + int(le.Uint16(b[pe+20:]))
	for i := 0; i < int(le.Uint16(b[pe+6:])); i++ {
		h := first + 40*i
		if h+40 > len(b) {
			break
		}
		u := func(o int) int { return int(le.Uint32(b[h+o:])) }
		s := peSection{h, u(8), u(12), u(16), u(20)}
		if s.raw < 0 || s.rsize < 0 || s.raw+s.rsize > len(b) {
			return nil, errUnknownExe
		}
		out[string(bytes.TrimRight(b[h:h+8], "\x00"))] = s
	}
	return out, nil
}

// importSlot finds where the program keeps the address of a Windows function.
func importSlot(b []byte, dll, fn string) (int, error) {
	pe, err := peHeader(b)
	if err != nil {
		return 0, err
	}
	secs, err := peSections(b)
	if err != nil {
		return 0, err
	}
	at := func(va int) int {
		for _, s := range secs {
			if va >= s.va && va < s.va+s.rsize {
				return s.raw + va - s.va
			}
		}
		return -1
	}
	u := func(va int) int {
		if o := at(va); o >= 0 && o+4 <= len(b) {
			return int(binary.LittleEndian.Uint32(b[o:]))
		}
		return 0
	}
	text := func(va int) string {
		o := at(va)
		if o < 0 {
			return ""
		}
		e := bytes.IndexByte(b[o:min(len(b), o+200)], 0)
		return string(b[o : o+max(e, 0)])
	}
	dir := int(binary.LittleEndian.Uint32(b[pe+24+104:]))
	for d := dir; d > 0 && u(d+12) != 0; d += 20 {
		if !strings.EqualFold(text(u(d+12)), dll) {
			continue
		}
		names, slots := u(d), u(d+16)
		if names == 0 {
			names = slots
		}
		for i := 0; u(names+4*i) != 0; i++ {
			if n := u(names + 4*i); n&0x80000000 == 0 && text(n+2) == fn {
				return slots + 4*i, nil
			}
		}
	}
	return 0, errUnknownExe
}

// Two pieces of code. The first runs before the window is made:
//
//	if full screen is off:
//	  user32 = GetModuleHandleA("user32")
//	  SetProcessDPIAware(), when Windows has it
//	  height = GetSystemMetrics(1); width = GetSystemMetrics(0)
//	  unless they are too small:
//	    with a resolution of its own: remember the one from the settings
//	    put them where the game keeps its window size
//
// The second runs before Direct3D is started. The game has just chosen the
// nearest size from the list of display modes, which has nothing larger than
// the screen. In a window any size works, and Direct3D fits it to the window:
//
//	if full screen is off:
//	  chosen mode = the remembered resolution, or the size of the window
//
// Everything is relative, as Windows may move the program in memory.
const sizeCode = "9c60e8000000005b8db311111111f7060000100075758d83d500000050ff932222222285c0746489c78d83dc0000005057" +
	"ff933333333385c07402ffd08d83ef0000005057ff933333333385c0743c89c56a01ffd5506a00ffd55a3d800200007c29" +
	"81fae00100007c2180bbd40000000074128b4e04898b555555558b4e08898b66666666894604895608619d5589e583e4f8" +
	"83ec44e944444444f744240400001000752be800000000598b915655555585d2740a89108b9167666666eb0e8b91777777" +
	"7789108b91787878788950048b1083ec2853e945454545007573657233320053657450726f636573734450494177617265" +
	"0047657453797374656d4d65747269637300"

func patchBorderless(b []byte, v string) error {
	// and esi, WS_BORDER / or esi, WS_DLGFRAME before CreateWindowEx
	m, err := findOnly(b, "81 e6 00 00 80 00 81 ce 00 00 40 00")
	if err != nil {
		return err
	}
	// The start of the same function, and where it reads the display settings.
	at, err := findOnly(b, "55 8b ec 83 e4 f8 83 ec 44 53 8b 5d 0c 56 57 33 ff 57 68")
	if err != nil {
		return err
	}
	cfg, err := findOnly(b, "8b 0d ?? ?? ?? ?? a1 ?? ?? ?? ?? 8b 15 ?? ?? ?? ?? 8d 34 cd 00 00 00 00 f7 d6 81 e6 00 00 80 00")
	if err != nil {
		return err
	}
	// Where the chosen display mode is read, in front of CreateDevice.
	dev, err := findOnly(b, "a1 ?? ?? ?? ?? 8b 10 83 ec 28 53 55 56 89 15 ?? ?? ?? ?? 8b 70 04 89 35 ?? ?? ?? ?? 8b 48 0c 83 c1 eb 57")
	if err != nil {
		return err
	}
	le := binary.LittleEndian
	pe, _ := peHeader(b)
	base := le.Uint32(b[pe+24+28:])
	options := int(le.Uint32(b[cfg+2:]) - base)
	if int(le.Uint32(b[cfg+7:])-base) != options+4 || int(le.Uint32(b[cfg+13:])-base) != options+8 || at > m || m-at > 400 {
		return errUnknownExe
	}
	find, err := importSlot(b, "KERNEL32.dll", "GetModuleHandleA")
	if err != nil {
		return err
	}
	proc, err := importSlot(b, "KERNEL32.dll", "GetProcAddress")
	if err != nil {
		return err
	}
	secs, err := peSections(b)
	if err != nil {
		return err
	}
	text, ok := secs[".text"]
	data, ok2 := secs[".data"]
	own := (data.vsize+3)&^3 + 8 // two zeroed numbers behind the data, beside the mark of intro.go
	if !ok || !ok2 || own&0xfff < 8 || own&0xfff > 0xff0 || dev < text.raw || dev >= text.raw+text.vsize || at < text.raw || at >= text.raw+text.vsize {
		return errUnknownExe
	}
	c, _ := hex.DecodeString(sizeCode)
	cave := (text.vsize + 15) &^ 15
	here, fn := text.va+cave, text.va+at-text.raw
	put := func(o, v int) { le.PutUint32(c[o:], uint32(int32(v))) }
	at1, at2 := here+7, here+170 // what the pieces measure from
	second, back := here+155, text.va+dev-text.raw+5
	put(10, options-at1)
	put(31, find-at1)
	put(51, proc-at1)
	put(71, proc-at1)
	put(120, data.va+own-at1)
	put(129, data.va+own+4-at1)
	put(151, fn+9-(here+155))
	put(173, data.va+own-at2)
	put(185, data.va+own+4-at2)
	put(193, int(le.Uint32(b[dev+15:])-base)-at2)
	put(201, int(le.Uint32(b[dev+24:])-base)-at2)
	put(215, back+6-(here+219))
	if v == "scale" {
		c[219] = 1
	}
	room := b[text.raw+cave:]
	if cave+len(c) > text.rsize || len(bytes.Trim(room[:len(c)], "\x00\xcc")) > 0 {
		return errors.New("there is no room for this change in this version of the game program")
	}
	copy(room, c)
	le.PutUint32(b[text.head+8:], uint32(cave+len(c)))
	copy(b[at:], []byte{0xe9, 0, 0, 0, 0, 0x90, 0x90, 0x90, 0x90})
	le.PutUint32(b[at+1:], uint32(int32(here-(fn+5))))
	copy(b[dev+5:], []byte{0xe9, 0, 0, 0, 0, 0x90})
	le.PutUint32(b[dev+6:], uint32(int32(second-(back+5))))
	copy(b[m+6:], []byte{0xBE, 0, 0, 0, 0x80, 0x90}) // mov esi, WS_POPUP
	return nil
}
