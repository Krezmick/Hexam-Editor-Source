package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tone(ch, rate, n int, hz float64) *Sound {
	s := &Sound{Ch: ch, Rate: rate, S: make([]int16, n*ch)}
	for i := 0; i < n; i++ {
		for k := 0; k < ch; k++ {
			s.S[i*ch+k] = int16(12000 * math.Sin(2*math.Pi*hz*float64(k+1)*float64(i)/float64(rate)))
		}
	}
	return s
}

func waveFmt(kind, ch, rate, wide int) uint32 {
	return uint32(kind | ch<<2 | rate<<5 | wide<<31)
}

// demoBank builds a bank in the game's layout.
func demoBank(name string, align int) []byte {
	le := binary.LittleEndian
	ws := []Wave{{Flags: 0x10000, Fmt: waveFmt(1, 1, 22050, 0)}, {Fmt: waveFmt(1, 2, 44100, 0)}, {Fmt: waveFmt(0, 2, 22050, 0)}, {Fmt: waveFmt(0, 1, 44100, 1)}}
	head := make([]byte, 0x200)
	copy(head, "WBND")
	for i, v := range []uint32{3, 0x28, 0x28, 0x50, uint32(24 * len(ws)), 0, 0, 0x200, 0, 0, uint32(len(ws))} {
		le.PutUint32(head[4+4*i:], v)
	}
	copy(head[0x30:0x40], name)
	le.PutUint32(head[0x40:], 24)
	le.PutUint32(head[0x44:], 64)
	le.PutUint32(head[0x48:], uint32(align))
	var data []byte
	for i, w := range ws {
		d, err := tone(2, 44100, 9000, 300).encode(w)
		if err != nil {
			panic(err)
		}
		w.Off, w.Len = uint32(len(data)), uint32(len(d))
		if i == 3 {
			w.LoopAt, w.LoopLen = 1000, w.Len-1000
		}
		for k, v := range []uint32{w.Flags, w.Fmt, w.Off, w.Len, w.LoopAt, w.LoopLen} {
			le.PutUint32(head[0x50+24*i+4*k:], v)
		}
		data = append(data, d...)
		for len(data)%align != 0 {
			data = append(data, 0)
		}
	}
	le.PutUint32(head[0x24:], uint32(len(data)))
	return append(head, data...)
}

// demoScript names sounds of its own bank and of another.
func demoScript() []byte {
	le := binary.LittleEndian
	b := make([]byte, 0x30)
	copy(b, "SSBN")
	texts := []string{"kazel", "kazel.xsb", "kazel_hit_1", "kazel_hit_2", "speech_kazel", "hello"}
	at := map[string]uint32{}
	o := 0
	for _, t := range texts {
		at[t] = uint32(o)
		o += len(t) + 1
	}
	add := func(bank, name string, n uint32) {
		for _, v := range []uint32{at[bank], at[name], n, 10000} {
			b = le.AppendUint32(b, v)
		}
		b = append(b, 0)
	}
	add("kazel", "kazel_hit_1", 0)
	add("kazel", "kazel_hit_2", 1)
	add("speech_kazel", "hello", 2)
	b = append(b, 1, 0, 0, 0, 9, 0, 0, 0)
	for _, t := range texts {
		b = append(append(b, t...), 0)
	}
	return b
}

func putDemoSounds(t *testing.T, dir string) {
	t.Helper()
	for p, d := range map[string][]byte{"kazel.xwb": demoBank("kazel", 512), "kazel.xsb": demoScript(), "Speech/speech_kazel.xwb": demoBank("speech_Kazel", 4), "broken.xwb": []byte("WBND....")} {
		p = filepath.Join(dir, "sound", p)
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, d, 0o644))
	}
}

// snr compares two sounds in decibels.
func snr(a, b []int16) float64 {
	var s, e float64
	for i := range a {
		d := float64(a[i]) - float64(b[i])
		s += float64(a[i]) * float64(a[i])
		e += d * d
	}
	return 10 * math.Log10(s/(e+1e-9))
}

func TestSoundFormats(t *testing.T) {
	for _, w := range []Wave{{Fmt: waveFmt(1, 1, 22050, 0)}, {Fmt: waveFmt(1, 2, 44100, 0)}, {Fmt: waveFmt(0, 2, 22050, 0)}, {Fmt: waveFmt(0, 1, 44100, 1)}} {
		in := tone(w.channels(), w.rate(), 65*200, 440)
		d, err := in.encode(w)
		must(t, err)
		w.Len = uint32(len(d))
		if w.frames() != 65*200 {
			t.Errorf("%x: %d frames", w.Fmt, w.frames())
		}
		out, err := w.decode(d)
		must(t, err)
		if q := snr(in.S, out.S); q < 25 {
			t.Errorf("%x: %.1f dB", w.Fmt, q)
		}
		// Converting to another rate and back keeps the sound.
		back := in.as(w.channels(), 48000).as(w.channels(), w.rate())
		if q := snr(in.S[2000:20000/2], back.S[2000:20000/2]); q < 40 {
			t.Errorf("%x: resampling %.1f dB", w.Fmt, q)
		}
	}
	if s, err := readWav(tone(2, 22050, 100, 200).wav()); err != nil || s.Ch != 2 || len(s.S) != 200 {
		t.Error("WAV files are not read back")
	}
}

func TestSoundsInMods(t *testing.T) {
	a := demoApp(t)
	putDemoSounds(t, a.g.Dir)
	a.g.banks = nil
	file := filepath.Join(a.g.Dir, "sound", "kazel.xwb")
	orig, _ := os.ReadFile(file)
	l := do(t, a, "sounds", req{Q: "hit_2"}).(obj)
	if l["total"] != 8 {
		t.Errorf("sounds: %v", l)
	}
	rows := do(t, a, "soundList", req{Entry: "KAZEL.xwb"}).(obj)["sounds"].([]soundRow)
	if len(rows) != 4 || rows[1].Name != "kazel_hit_2" || rows[1].Format != "stereo, 44.1 kHz" {
		t.Errorf("rows: %+v", rows)
	}
	if n := a.g.soundBank(`Speech\speech_kazel.xwb`).Names[2]; n != "hello" {
		t.Errorf("speech name %q", n)
	}
	do(t, a, "newMod", req{Name: "Loud Kazel"})
	must(t, a.putSound("kazel.xwb", 1, tone(1, 48000, 48000, 500).wav()))
	must(t, a.putSound("kazel.xwb", 3, tone(2, 44100, 2000, 500).wav()))
	if !strings.Contains(a.edit.text(), "[sound kazel.xwb]\n1 kazel_hit_2 = sounds/kazel-1.wav\n3 = sounds/kazel-3.wav") {
		t.Error(a.edit.text())
	}
	d, _, err := a.edit.encode()
	must(t, err)
	m, err := decodeMod(d)
	must(t, err)
	if len(m.Files) != 2 {
		t.Error("the pack lost its sounds")
	}
	for range 2 { // applying twice must start from the original again
		if r, err := a.g.apply(); err != nil || len(r.Errors) > 0 || r.Sounds != 2 {
			t.Fatalf("%+v", r)
		}
	}
	b, err := openBank(file)
	must(t, err)
	if s := float64(b.Waves[1].frames()) / 44100; math.Abs(s-1) > 0.01 {
		t.Errorf("the new sound lasts %.3f s", s)
	}
	if w := b.Waves[3]; w.LoopAt != 0 || w.LoopLen != w.Len {
		t.Errorf("loop outside the sound: %+v", w)
	}
	if w := b.Waves[0]; w.Flags != 0x10000 || w.Off%512 != 0 || b.Waves[1].Off%512 != 0 {
		t.Error("the bank's layout changed")
	}
	if a.state()["replaced"] == true {
		t.Error("our own file counts as replaced")
	}
	must(t, a.dropSound("kazel.xwb", 1))
	do(t, a, "apply", req{})
	if b, _ = openBank(file); b.Waves[1].frames() > 20000 {
		t.Error("the original sound did not come back")
	}
	do(t, a, "restore", req{})
	if now, _ := os.ReadFile(file); !bytes.Equal(now, orig) {
		t.Error("restore did not bring the sound file back")
	}
	// Steam puts the original back: that is noticed, and applying works again.
	do(t, a, "apply", req{})
	must(t, os.WriteFile(file, orig, 0o644))
	if a.state()["replaced"] != true {
		t.Error("a replaced sound file was not noticed")
	}
	do(t, a, "apply", req{})
	if now, _ := os.ReadFile(file); bytes.Equal(now, orig) {
		t.Error("not applied again")
	}
}

func TestSoundRefusals(t *testing.T) {
	a := demoApp(t)
	putDemoSounds(t, a.g.Dir)
	a.g.banks = nil
	if a.putSound("kazel.xwb", 0, tone(1, 8000, 100, 100).wav()) == nil {
		t.Error("changed without a mod")
	}
	do(t, a, "newMod", req{Name: "x"})
	for name, e := range map[string]error{
		"no bank": a.putSound("../../Sudeki.exe", 0, tone(1, 8000, 100, 100).wav()), "no sound": a.putSound("kazel.xwb", 4, tone(1, 8000, 100, 100).wav()),
		"not a WAV": a.putSound("kazel.xwb", 0, []byte("ID3 mp3")), "empty": a.putSound("kazel.xwb", 0, (&Sound{Ch: 1, Rate: 8000}).wav()),
	} {
		if e == nil {
			t.Error(name + " was accepted")
		}
	}
	mod := func(s string) *Report {
		m, err := parseMod("[mod]\nname = y\n" + s)
		must(t, err)
		m.Files["a.wav"] = tone(1, 8000, 100, 100).wav()
		r, _ := compile(a.g, []*Mod{m})
		return r
	}
	if r := mod("[sound speech_other.xwb]\n1 = a.wav\n"); len(r.Errors) > 0 || len(r.Warnings) != 1 {
		t.Error("a missing voice file should only warn")
	}
	if r := mod("[sound kazel.xwb]\n9 = a.wav\n"); len(r.Errors) != 1 {
		t.Error("a missing sound was accepted")
	}
	if _, err := parseMod("[mod]\nname = y\n[sound kazel.xwb]\nkazel_hit = a.wav\n"); err == nil {
		t.Error("a line without a number was accepted")
	}
	w := httptest.NewRecorder()
	a.host, a.token = "h", "t"
	r := httptest.NewRequest("GET", "http://h/api/sound?bank=kazel.xwb&n=0", nil)
	r.AddCookie(&http.Cookie{Name: a.cookieName(), Value: "t"})
	r.Header.Set("Range", "bytes=0-43")
	a.handler().ServeHTTP(w, r)
	if w.Code != 206 || !strings.HasPrefix(w.Body.String(), "RIFF") {
		t.Error("the sound cannot be played", w.Code)
	}
}

func FuzzSound(f *testing.F) {
	f.Add(demoBank("a", 4)[:0x400])
	f.Add(demoScript())
	f.Add(tone(1, 8000, 50, 90).wav())
	f.Fuzz(func(t *testing.T, d []byte) {
		readWav(d)
		soundNames(d, func(string, int, string, bool) {})
		p := filepath.Join(t.TempDir(), "x")
		os.WriteFile(p, d, 0o644)
		if b, err := openBank(p); err == nil {
			for i := range b.Waves {
				if x, err := b.bytes(i); err == nil {
					b.Waves[i].decode(x)
				}
			}
		}
	})
}

// Runs against the game's sound files when SUDEKI_SOUND points to a folder.
func TestRealSounds(t *testing.T) {
	dir := os.Getenv("SUDEKI_SOUND")
	if dir == "" {
		t.Skip("SUDEKI_SOUND not set")
	}
	fs, _ := filepath.Glob(filepath.Join(dir, "*.[xX][wW][bB]"))
	tmp := filepath.Join(t.TempDir(), "x.xwb")
	n, low := 0, 99.0
	for _, p := range fs {
		b, err := openBank(p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		must(t, b.build(tmp, nil))
		x, _ := os.ReadFile(p)
		y, _ := os.ReadFile(tmp)
		if !bytes.Equal(x, y) {
			t.Errorf("%s is not rebuilt byte for byte", filepath.Base(p))
		}
		for i, w := range b.Waves {
			d, err := b.bytes(i)
			must(t, err)
			s, err := w.decode(d)
			if err != nil {
				t.Errorf("%s %d: %v", p, i, err)
				continue
			}
			n++
			e, err := s.encode(w)
			must(t, err)
			if len(e) != len(d) && w.Len%4 == 0 {
				t.Errorf("%s %d: %d bytes became %d", filepath.Base(p), i, len(d), len(e))
			}
			if s2, _ := w.decode(e); len(s.S) > 1000 {
				if q := snr(s.S, s2.S[:len(s.S)]); q < low && q > -20 {
					low = q
					t.Logf("%s %d %x %.1f dB", filepath.Base(p), i, w.Fmt, q)
				}
			}
		}
	}
	t.Log(len(fs), "banks,", n, "sounds")
	g := &Game{Dir: filepath.Dir(dir)}
	named, all := 0, 0
	for _, b := range g.soundBanks() {
		all += len(b.Waves)
		named += len(b.Names)
	}
	t.Log(named, "of", all, "named")
}
