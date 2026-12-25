package main

// Sounds. The audio is in wave banks (.xwb, "WBND" version 3), loose files in
// the game's sound folder. A bank is a header, a list of sounds, and the audio
// of each, either Xbox ADPCM or plain PCM. The names of the sounds are not in
// the banks but in the sound scripts (.xsb), which are inside SOLData.baf.
//
// A sound entry is six u32: flags, format, offset, length, loop start, loop
// length. Format: bits 0-1 kind (0 PCM, 1 ADPCM), 2-4 channels, 5-30 sample
// rate, 31 set for 16-bit PCM.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	bankHead = 0x50
	waveSize = 24
	blockLen = 36 // bytes of one ADPCM block of one channel
	blockN   = 65 // samples in it
	maxWaves = 20000
)

type Wave struct {
	Flags, Fmt, Off, Len, LoopAt, LoopLen uint32
}

func (w Wave) adpcm() bool   { return w.Fmt&3 == 1 }
func (w Wave) channels() int { return int(w.Fmt >> 2 & 7) }
func (w Wave) rate() int     { return int(w.Fmt >> 5 & 0x3ffffff) }
func (w Wave) wide() bool    { return w.Fmt>>31 != 0 }
func (w Wave) ok() bool {
	c, r := w.channels(), w.rate()
	return w.Fmt&3 < 2 && (c == 1 || c == 2 || c == 4 && !w.adpcm()) && r >= 1000 && r <= 192000
}

// frames is the number of samples per channel.
func (w Wave) frames() int {
	switch c := w.channels(); {
	case !w.ok():
		return 0
	case w.adpcm():
		return int(w.Len) / (blockLen * c) * blockN
	case w.wide():
		return int(w.Len) / (2 * c)
	default:
		return int(w.Len) / c
	}
}

type Bank struct {
	Path, Name string
	Waves      []Wave
	list       int64 // where the entries are
	data       int64 // where the audio starts
	align      int64
}

var errBank = errors.New("not a wave bank this tool can read")

func openBank(p string) (*Bank, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var h [bankHead]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return nil, errBank
	}
	le := binary.LittleEndian
	u := func(o int) int64 { return int64(le.Uint32(h[o:])) }
	// Everything the rebuilt bank relies on is checked; the rest is copied.
	if string(h[:4]) != "WBND" || u(4) != 3 || u(8) != 0x28 || u(0x10) != bankHead {
		return nil, errBank
	}
	n := u(0x2c)
	b := &Bank{Path: p, Name: strings.TrimRight(string(h[0x30:0x40]), "\x00"), list: bankHead, data: u(0x20), align: max(4, u(0x48))}
	if u(0x40) != waveSize || n > maxWaves || u(0x14) != n*waveSize || b.data < bankHead+n*waveSize || b.data+u(0x24) > st.Size() || b.align > 0x10000 || b.align&(b.align-1) != 0 {
		return nil, errBank
	}
	e := make([]byte, n*waveSize)
	if _, err := io.ReadFull(f, e); err != nil {
		return nil, errBank
	}
	for i := 0; i < int(n); i++ {
		v := func(k int) uint32 { return le.Uint32(e[i*waveSize+4*k:]) }
		w := Wave{v(0), v(1), v(2), v(3), v(4), v(5)}
		if int64(w.Off)+int64(w.Len) > u(0x24) {
			return nil, errBank
		}
		b.Waves = append(b.Waves, w)
	}
	return b, nil
}

func (b *Bank) bytes(i int) ([]byte, error) {
	if i < 0 || i >= len(b.Waves) {
		return nil, fmt.Errorf("%s has no sound %d", filepath.Base(b.Path), i)
	}
	f, err := os.Open(b.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d := make([]byte, b.Waves[i].Len)
	_, err = f.ReadAt(d, b.data+int64(b.Waves[i].Off))
	return d, err
}

// build writes the bank with some sounds replaced. Without replacements the
// result is the same file, byte for byte.
func (b *Bank) build(to string, repl map[int]*Sound) error {
	in, err := os.Open(b.Path)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	defer out.Close()
	head := make([]byte, b.data)
	if _, err := io.ReadFull(in, head); err != nil {
		return err
	}
	if _, err := out.Write(head); err != nil {
		return err
	}
	le := binary.LittleEndian
	var at int64
	pad := func() error {
		n := (b.align - at%b.align) % b.align
		at += n
		_, err := out.Write(make([]byte, n))
		return err
	}
	for i, w := range b.Waves {
		if err := pad(); err != nil {
			return err
		}
		off := at
		if s := repl[i]; s != nil {
			d, err := s.encode(w)
			if err != nil {
				return err
			}
			w.Len = uint32(len(d))
			if w.LoopLen > 0 && uint64(w.LoopAt)+uint64(w.LoopLen) > uint64(w.Len) {
				w.LoopAt, w.LoopLen = 0, w.Len
			}
			if _, err := out.Write(d); err != nil {
				return err
			}
		} else if _, err := io.Copy(out, io.NewSectionReader(in, b.data+int64(w.Off), int64(w.Len))); err != nil {
			return err
		}
		if at += int64(w.Len); at > math.MaxInt32 {
			return errors.New("the sound file would become too large for the game")
		}
		e := head[b.list+int64(i)*waveSize:]
		for k, v := range []uint32{w.Flags, w.Fmt, uint32(off), w.Len, w.LoopAt, w.LoopLen} {
			le.PutUint32(e[4*k:], v)
		}
	}
	if err := pad(); err != nil {
		return err
	}
	le.PutUint32(head[0x24:], uint32(at))
	if _, err := out.WriteAt(head, 0); err != nil {
		return err
	}
	return out.Sync()
}

// ------------------------------------------------------------------ audio

// Sound is 16-bit audio, channels interleaved.
type Sound struct {
	Ch, Rate int
	S        []int16
}

var imaIndex = [16]int{-1, -1, -1, -1, 2, 4, 6, 8, -1, -1, -1, -1, 2, 4, 6, 8}
var imaStep = [89]int{7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66, 73, 80, 88, 97, 107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796, 876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767}

type ima struct{ val, idx int }

func (s *ima) next(n int) int {
	st := imaStep[s.idx]
	d := st >> 3
	if n&4 != 0 {
		d += st
	}
	if n&2 != 0 {
		d += st >> 1
	}
	if n&1 != 0 {
		d += st >> 2
	}
	if n&8 != 0 {
		d = -d
	}
	s.val = min(32767, max(-32768, s.val+d))
	s.idx = min(88, max(0, s.idx+imaIndex[n]))
	return s.val
}

// code picks the step that comes closest to v.
func (s *ima) code(v int) int {
	st, d, n := imaStep[s.idx], v-s.val, 0
	if d < 0 {
		n, d = 8, -d
	}
	n |= min(7, d*4/st)
	s.next(n)
	return n
}

// decode turns a sound of a bank into samples. A block starts with the first
// sample and step number of each channel; then 8 samples of each in turn.
func (w Wave) decode(d []byte) (*Sound, error) {
	if !w.ok() {
		return nil, errors.New("this sound's format is not supported")
	}
	w.Len = uint32(len(d))
	c := w.channels()
	o := &Sound{Ch: c, Rate: w.rate()}
	le := binary.LittleEndian
	switch {
	case w.adpcm():
		o.S = make([]int16, w.frames()*c)
		for b := 0; (b+1)*blockLen*c <= len(d); b++ {
			p := d[b*blockLen*c:]
			for k := 0; k < c; k++ {
				s := ima{int(int16(le.Uint16(p[4*k:]))), min(88, int(p[4*k+2]))}
				q := o.S[b*blockN*c+k:]
				q[0] = int16(s.val)
				for i := 0; i < 64; i++ {
					n := p[4*c+i/8*4*c+4*k+i%8/2] >> (i % 2 * 4) & 15
					q[(i+1)*c] = int16(s.next(int(n)))
				}
			}
		}
	case w.wide():
		o.S = make([]int16, len(d)/2/c*c)
		for i := range o.S {
			o.S[i] = int16(le.Uint16(d[2*i:]))
		}
	default:
		o.S = make([]int16, len(d)/c*c)
		for i := range o.S {
			o.S[i] = int16(int(d[i])-128) << 8
		}
	}
	return o, nil
}

// encode gives the sound the format of the one it replaces.
func (s *Sound) encode(w Wave) ([]byte, error) {
	if !w.ok() {
		return nil, errors.New("this sound's format is not supported")
	}
	c := w.channels()
	x := s.as(c, w.rate()).S
	le := binary.LittleEndian
	switch {
	case w.adpcm():
		n := len(x) / c
		blocks := max(1, (n+blockN-1)/blockN)
		out := make([]byte, blocks*blockLen*c)
		at := func(i, k int) int { // silence after the end
			if i < n {
				return int(x[i*c+k])
			}
			return 0
		}
		st := make([]ima, c)
		for k := range st { // start with a step that fits the first samples
			top := 0
			for i := 1; i < min(n, 16); i++ {
				top = max(top, at(i, k)-at(i-1, k), at(i-1, k)-at(i, k))
			}
			for st[k].idx < 88 && imaStep[st[k].idx] < top/2 {
				st[k].idx++
			}
		}
		for b := 0; b < blocks; b++ {
			p := out[b*blockLen*c:]
			for k := 0; k < c; k++ {
				z := &st[k]
				z.val = at(b*blockN, k)
				le.PutUint16(p[4*k:], uint16(int16(z.val)))
				p[4*k+2] = byte(z.idx)
				for i := 0; i < 64; i++ {
					p[4*c+i/8*4*c+4*k+i%8/2] |= byte(z.code(at(b*blockN+i+1, k)) << (i % 2 * 4))
				}
			}
		}
		return out, nil
	case w.wide():
		out := make([]byte, 2*len(x))
		for i, v := range x {
			le.PutUint16(out[2*i:], uint16(v))
		}
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		return out, nil
	}
	out := make([]byte, len(x))
	for i, v := range x {
		out[i] = byte(min(255, (int(v)+32768+128)>>8))
	}
	for len(out)%4 != 0 {
		out = append(out, 128)
	}
	return out, nil
}

// as changes the number of channels and the sample rate.
func (s *Sound) as(ch, rate int) *Sound {
	o := s
	if ch != s.Ch {
		n := len(s.S) / s.Ch
		o = &Sound{Ch: ch, Rate: s.Rate, S: make([]int16, n*ch)}
		for i := 0; i < n; i++ {
			f := s.S[i*s.Ch : (i+1)*s.Ch]
			for k := 0; k < ch; k++ {
				if ch == 1 {
					sum := 0
					for _, v := range f {
						sum += int(v)
					}
					o.S[i] = int16(sum / s.Ch)
				} else {
					o.S[i*ch+k] = f[k%s.Ch]
				}
			}
		}
	}
	if rate == o.Rate {
		return o
	}
	// A windowed sinc filter, tabulated between samples.
	const half, fine = 16, 256
	ratio := float64(rate) / float64(o.Rate)
	cut := min(1, ratio) * 0.96
	reach := int(math.Ceil(half / cut))
	tab := make([]float32, (reach+1)*fine+2)
	for i := range tab {
		t := float64(i) / fine
		if w := t / float64(reach); w < 1 {
			v := cut
			if t > 0 {
				v = math.Sin(math.Pi*cut*t) / (math.Pi * t)
			}
			tab[i] = float32(v * (0.5 + 0.5*math.Cos(math.Pi*w)))
		}
	}
	n := len(o.S) / ch
	m := int(math.Round(float64(n) * ratio))
	r := &Sound{Ch: ch, Rate: rate, S: make([]int16, m*ch)}
	for i := 0; i < m; i++ {
		p := float64(i) / ratio
		a := int(p)
		for k := 0; k < ch; k++ {
			var sum, all float32
			for j := a - reach + 1; j <= a+reach; j++ {
				w := tab[int(math.Abs(p-float64(j))*fine+0.5)]
				all += w
				if j >= 0 && j < n {
					sum += w * float32(o.S[j*ch+k])
				}
			}
			r.S[i*ch+k] = int16(min(32767, max(-32768, math.Round(float64(sum/all)))))
		}
	}
	return r
}

func (s *Sound) wav() []byte {
	le := binary.LittleEndian
	n := 2 * len(s.S)
	b := make([]byte, 0, 44+n)
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, uint32(36+n))
	b = append(b, "WAVEfmt "...)
	b = le.AppendUint32(b, 16)
	b = le.AppendUint16(b, 1)
	b = le.AppendUint16(b, uint16(s.Ch))
	b = le.AppendUint32(b, uint32(s.Rate))
	b = le.AppendUint32(b, uint32(2*s.Ch*s.Rate))
	b = le.AppendUint16(b, uint16(2*s.Ch))
	b = le.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = le.AppendUint32(b, uint32(n))
	for _, v := range s.S {
		b = le.AppendUint16(b, uint16(v))
	}
	return b
}

func readWav(b []byte) (*Sound, error) {
	le := binary.LittleEndian
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New("this is not a WAV file")
	}
	var kind, ch, bits, rate int
	var data []byte
	for o := 12; o+8 <= len(b) && data == nil; {
		n := int(le.Uint32(b[o+4:]))
		d := b[o+8:]
		if n < 0 || n > len(d) {
			n = len(d) // some programs leave the size open
		}
		d = d[:n]
		switch string(b[o : o+4]) {
		case "fmt ":
			if n < 16 {
				return nil, errors.New("this WAV file is damaged")
			}
			kind, ch, rate, bits = int(le.Uint16(d)), int(le.Uint16(d[2:])), int(le.Uint32(d[4:])), int(le.Uint16(d[14:]))
			if kind == 0xfffe && n >= 26 {
				kind = int(le.Uint16(d[24:]))
			}
		case "data":
			data = d
		}
		o += 8 + n + n&1
	}
	if data == nil || ch < 1 || ch > 8 || rate < 1000 || rate > 384000 {
		return nil, errors.New("this WAV file is damaged")
	}
	w := bits / 8
	if !(kind == 1 && (bits == 8 || bits == 16 || bits == 24 || bits == 32) || kind == 3 && bits == 32) {
		return nil, errors.New("this kind of WAV is not supported. Save it as 16-bit PCM")
	}
	n := len(data) / w / ch * ch
	if n == 0 {
		return nil, errors.New("this WAV file holds no sound")
	}
	s := &Sound{Ch: ch, Rate: rate, S: make([]int16, n)}
	for i := range s.S {
		d := data[i*w:]
		switch {
		case kind == 3:
			v := float64(math.Float32frombits(le.Uint32(d)))
			if v != v {
				v = 0
			}
			s.S[i] = int16(math.Round(min(1, max(-1, v)) * 32767))
		case w == 1:
			s.S[i] = int16(int(d[0])-128) << 8
		default:
			s.S[i] = int16(le.Uint16(d[w-2:]))
		}
	}
	return s, nil
}

// ------------------------------------------------------------ names of sounds

// soundNames reads which name a sound script gives to which sound of which
// bank. A mention is four u32: the bank's name, the sound's name (both as
// offsets into the texts at the end), its number, and how often it is chosen,
// in 1/10000. Offset 0 is the script's own name and stands for its own bank.
func soundNames(b []byte, put func(bank string, n int, name string, sure bool)) {
	if len(b) < 0x30 || string(b[:4]) != "SSBN" {
		return
	}
	i := len(b) - 1
	for i > 0 && (b[i] >= 32 && b[i] < 127 || b[i] == 0 && b[i-1] != 0) {
		i--
	}
	base := i + 1
	names := map[uint32]string{}
	for o := base; o < len(b); {
		e := o
		for e < len(b) && b[e] != 0 {
			e++
		}
		names[uint32(o-base)] = string(b[o:e])
		o = e + 1
	}
	le := binary.LittleEndian
	for o := 0x20; o+16 <= base; o++ {
		at := le.Uint32(b[o+4:])
		if at == 0 {
			continue
		}
		name, ok := names[at]
		if !ok {
			continue
		}
		from, share := le.Uint32(b[o:]), le.Uint32(b[o+12:])
		bank, ok := names[from]
		n := le.Uint32(b[o+8:])
		if !ok || from == at || n >= 2000 || share == 0 || share > 10000 || share%500 != 0 || from == 0 && share != 10000 {
			continue
		}
		put(strings.ToLower(bank), int(n), name, from != 0)
	}
}

// ------------------------------------------------------------- the game's

type SoundBank struct {
	Key   string // path inside the sound folder, as used in mods
	Rel   string // path inside the game folder
	Size  int64
	Waves []Wave
	Names map[int]string
}

const soundKey = "sound/"

// soundBanks lists the game's banks by their lower-case key.
func (g *Game) soundBanks() map[string]*SoundBank {
	if g.banks != nil {
		return g.banks
	}
	g.banks = map[string]*SoundBank{}
	root := findFold(g.Dir, "sound")
	names := map[string]map[int]string{}
	sure := map[string]map[int]bool{}
	learn := func(b []byte) {
		soundNames(b, func(bank string, n int, name string, s bool) {
			if names[bank] == nil {
				names[bank], sure[bank] = map[int]string{}, map[int]bool{}
			}
			if names[bank][n] == "" || s && !sure[bank][n] {
				names[bank][n], sure[bank][n] = name, s
			}
		})
	}
	var hs []uint32
	for h, n := range g.names {
		if strings.EqualFold(filepath.Ext(n), ".xsb") {
			hs = append(hs, h)
		}
	}
	sort.Slice(hs, func(i, j int) bool { return hs[i] < hs[j] })
	for _, h := range hs {
		if b, err := g.entry(h); err == nil {
			learn(b)
		}
	}
	inner := map[string]string{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".xsb" {
			if st, err := d.Info(); err == nil && st.Size() < 4<<20 {
				if b, err := os.ReadFile(p); err == nil {
					learn(b)
				}
			}
		}
		if ext != ".xwb" {
			return nil
		}
		rel, err := filepath.Rel(g.Dir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		b, err := openBank(g.soundFile(rel))
		if err != nil {
			return nil
		}
		s := &SoundBank{Key: rel[len(soundKey):], Rel: rel, Waves: b.Waves}
		if st, err := d.Info(); err == nil {
			s.Size = st.Size()
		}
		g.banks[strings.ToLower(s.Key)] = s
		inner[strings.ToLower(s.Key)] = strings.ToLower(b.Name)
		return nil
	})
	for k, s := range g.banks {
		s.Names = names[inner[k]]
	}
	return g.banks
}

// soundFile is the original of a bank, for looking at it.
func (g *Game) soundFile(rel string) string {
	if g.st.Written[rel] != "" {
		if s, err := quickSum(filepath.Join(g.Dir, filepath.FromSlash(rel))); err == nil && s == g.st.Written[rel] && exists(g.backup(rel)) {
			return g.backup(rel)
		}
	}
	return filepath.Join(g.Dir, filepath.FromSlash(rel))
}

func (g *Game) soundBank(key string) *SoundBank {
	return g.soundBanks()[strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), `\`, "/"))]
}

// waveNo reads the number that starts a line such as "4 kazel_hit_1".
func waveNo(s string) (int, error) {
	a, _, _ := strings.Cut(strings.TrimSpace(s), " ")
	n, err := strconv.Atoi(a)
	if err != nil || n < 0 {
		return 0, errors.New("a line in a [sound] section starts with the number of the sound")
	}
	return n, nil
}

func (s *SoundBank) label(n int) string {
	if s.Names[n] != "" {
		return fmt.Sprintf("%d %s", n, s.Names[n])
	}
	return strconv.Itoa(n)
}

// installSounds puts these changes into the banks and brings back every bank
// without changes.
func (g *Game) installSounds(want map[string]map[int][]byte) error {
	g.banks = nil // the game may have been updated
	rel := map[string]map[int]*Sound{}
	for k, m := range want {
		b := g.soundBank(k)
		if b == nil {
			return fmt.Errorf("the sound file %s is missing from the game", k)
		}
		rel[b.Rel] = map[int]*Sound{}
		for n, d := range m {
			s, err := readWav(d)
			if err != nil {
				return fmt.Errorf("%s, sound %d: %w", k, n, err)
			}
			rel[b.Rel][n] = s
		}
	}
	for _, n := range g.soundsWritten() {
		if rel[n] == nil {
			if !exists(filepath.Join(g.Dir, filepath.FromSlash(n))) {
				delete(g.st.Written, n)
				continue
			}
			if err := g.restore(n); err != nil {
				return err
			}
			os.Remove(g.backup(n)) // the original is back in its place
			delete(g.st.Orig, n)
		}
	}
	names := make([]string, 0, len(rel))
	for n := range rel {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := os.MkdirAll(filepath.Dir(g.backup(n)), 0o755); err != nil {
			return err
		}
		err := g.install(n, func(orig, tmp string) error {
			b, err := openBank(orig)
			if err != nil {
				return fmt.Errorf("%s: %w", n, err)
			}
			if err := b.build(tmp, rel[n]); err != nil {
				return err
			}
			return checkBank(b, tmp, rel[n])
		})
		if err != nil {
			return err
		}
	}
	g.banks = nil
	return g.save()
}

// checkBank reads a new bank back: sounds that were not replaced must be the same.
func checkBank(b *Bank, p string, repl map[int]*Sound) error {
	n, err := openBank(p)
	if err != nil || len(n.Waves) != len(b.Waves) {
		return errors.New("the new sound file failed its check, so the game was left as it was")
	}
	for i := range b.Waves {
		x, err1 := b.bytes(i)
		y, err2 := n.bytes(i)
		if err1 != nil || err2 != nil || n.Waves[i].Fmt != b.Waves[i].Fmt || repl[i] == nil && string(x) != string(y) {
			return errors.New("the new sound file failed its check, so the game was left as it was")
		}
	}
	return nil
}

func (g *Game) soundsWritten() []string {
	var out []string
	for n := range g.st.Written {
		if len(n) > len(soundKey) && strings.EqualFold(n[:len(soundKey)], soundKey) && isBank(n) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// ------------------------------------------------------------ the editor

type soundRow struct {
	N       int      `json:"n"`
	Name    string   `json:"name"`
	Seconds float64  `json:"seconds"`
	Format  string   `json:"format"`
	Changed bool     `json:"changed"`
	Plays   bool     `json:"plays"`
	Mods    []string `json:"mods,omitempty"` // other mods that replace it
}

var soundLabels = map[string]string{"speech": "Voices (speech)", "bs": "Battle music (BS)", "env": "Surroundings (Env)", "envir": "Surroundings (Envir)"}

// bankTree keeps the real folders of the sound folder and divides each by name.
func (g *Game) bankTree() (*dir, []*SoundBank) {
	var all []*SoundBank
	for _, s := range g.soundBanks() {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool { return strings.ToLower(all[i].Key) < strings.ToLower(all[j].Key) })
	names := make([]string, len(all))
	in := map[string][]int{}
	var subs []string
	for i, s := range all {
		sub, n := filepath.Split(s.Key)
		names[i] = n
		if sub = strings.Trim(sub, "/"); in[sub] == nil && sub != "" {
			subs = append(subs, sub)
		}
		in[sub] = append(in[sub], i)
	}
	root := groupNames(names, in[""], soundLabels)
	var real []*dir
	for _, s := range subs {
		d := groupNames(names, in[s], soundLabels)
		d.Name, d.Label = "+"+strings.ToLower(strings.ReplaceAll(s, "/", "+")), s
		real = append(real, d)
	}
	root.Dirs = append(real, root.Dirs...)
	root.Count = len(all)
	return root, all
}

func (a *App) sounds(path, q string) any {
	type bank struct {
		Key     string   `json:"key"`
		Name    string   `json:"name"`
		Count   int      `json:"count"`
		Hits    int      `json:"hits"` // sounds whose name matches
		Changed int      `json:"changed"`
		Mods    []string `json:"mods,omitempty"`
		Seconds float64  `json:"seconds"`
	}
	root, all := a.g.bankTree()
	d, crumbs := root.open(path)
	o := a.others()
	in, dirs := d.Items, d.folders(crumbs, func(i int) bool { return len(a.sounded[strings.ToLower(all[i].Key)]) > 0 },
		func(i int) bool { return len(o.sounds[strings.ToLower(all[i].Key)]) > 0 })
	if q = strings.ToLower(strings.TrimSpace(q)); q != "" {
		in, dirs = d.all(), []folder{}
		sort.Ints(in)
	}
	out, total := []bank{}, 0
	for _, i := range d.all() {
		total += len(all[i].Waves)
	}
	for _, i := range in {
		s := all[i]
		k := strings.ToLower(s.Key)
		b := bank{Key: s.Key, Name: strings.TrimSuffix(filepath.Base(s.Key), filepath.Ext(s.Key)), Count: len(s.Waves), Changed: len(a.sounded[k]), Mods: o.bankMods(k)}
		for n, w := range s.Waves {
			if w.ok() {
				b.Seconds += float64(w.frames()) / float64(w.rate())
			}
			if q != "" && strings.Contains(strings.ToLower(s.Names[n]), q) {
				b.Hits++
			}
		}
		if q == "" || b.Hits > 0 || strings.Contains(k, q) {
			out = append(out, b)
		}
	}
	return obj{"banks": out, "folders": dirs, "crumbs": crumbs, "total": total, "others": o.names, "dir": filepath.Join(a.g.Dir, "sound")}
}

func (a *App) soundList(key string) (any, error) {
	s := a.g.soundBank(key)
	if s == nil {
		return nil, fmt.Errorf("the game has no sound file %s", key)
	}
	rows := []soundRow{}
	for i, w := range s.Waves {
		r := soundRow{N: i, Name: s.Names[i], Plays: w.ok(), Mods: a.others().soundMods(s.Key, i)}
		d := a.sounded[strings.ToLower(s.Key)][i]
		r.Changed = d != nil
		if w.ok() {
			r.Seconds = float64(w.frames()) / float64(w.rate())
			if d != nil {
				if x, err := readWav(d); err == nil {
					r.Seconds = float64(len(x.S)/x.Ch) / float64(x.Rate)
				}
			}
			r.Format = fmt.Sprintf("%s, %g kHz", map[int]string{1: "mono", 2: "stereo", 4: "4 channels"}[w.channels()], float64(w.rate())/1000)
		} else {
			r.Format = "unknown format"
		}
		rows = append(rows, r)
	}
	return obj{"key": s.Key, "sounds": rows}, nil
}

// soundWav is a sound as a WAV file, with the edited mod's change or without.
func (a *App) soundWav(key string, n int, now bool) (wav []byte, name string, err error) {
	s := a.g.soundBank(key)
	if s == nil || n < 0 || n >= len(s.Waves) {
		return nil, "", errors.New("the game has no such sound")
	}
	name = strings.TrimSuffix(filepath.Base(s.Key), filepath.Ext(s.Key)) + " " + s.label(n) + ".wav"
	if d := a.sounded[strings.ToLower(s.Key)][n]; d != nil && now {
		return d, name, nil
	}
	b, err := openBank(a.g.soundFile(s.Rel))
	if err != nil {
		return nil, "", err
	}
	d, err := b.bytes(n)
	if err != nil {
		return nil, "", err
	}
	x, err := b.Waves[n].decode(d)
	if err != nil {
		return nil, "", err
	}
	if x.Ch > 2 { // browsers and most editors expect two
		x = x.as(2, x.Rate)
	}
	return x.wav(), name, nil
}

func (a *App) putSound(key string, n int, d []byte) error {
	if a.edit == nil {
		return errors.New("choose or create a mod to edit first")
	}
	s := a.g.soundBank(key)
	if s == nil || n < 0 || n >= len(s.Waves) {
		return errors.New("the game has no such sound")
	}
	w := s.Waves[n]
	if !w.ok() {
		return errors.New("this sound's format is not supported")
	}
	x, err := readWav(d)
	if err != nil {
		return err
	}
	if len(x.S)/x.Ch > x.Rate*1200 {
		return errors.New("the sound is longer than 20 minutes")
	}
	// Kept in the game's own rate, so that packs stay small.
	x = x.as(w.channels(), w.rate())
	a.edit.drop("sound", s.Key, s.label(n))
	fn := fmt.Sprintf("sounds/%s-%d.wav", safeName(strings.TrimSuffix(s.Key, filepath.Ext(s.Key))), n)
	a.edit.Files[fn] = x.wav()
	a.edit.add("sound", s.Key, s.label(n), fn, "")
	return a.saveEdit()
}

func (a *App) dropSound(key string, n int) error {
	s := a.g.soundBank(key)
	if a.edit == nil || s == nil {
		return errors.New("choose a mod to edit first")
	}
	a.edit.drop("sound", s.Key, strconv.Itoa(n))
	return a.saveEdit()
}
