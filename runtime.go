package main

// The runtime layer: a small d3d9.dll beside the game (source in runtime/).
// It draws the textures of the mods in full size and runs shaders over the
// finished picture. This file prepares what it reads.

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"regexp"

	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed runtime/d3d9.dll
var runtimeDLL []byte

const runtimeName = "d3d9.dll"

var runtimeMark = []byte("Hexam Editor runtime")

type Effect struct{ Title, Src string }

func (r *Report) putEffect(e Effect) {
	for i, x := range r.effects {
		if strings.EqualFold(x.Title, e.Title) {
			r.effects[i] = e
			return
		}
	}
	r.effects = append(r.effects, e)
}

const maxEffects = 24

// shaderHead comes before every shader. It is one line, so that the numbers
// in error messages are those of the author.
const shaderHead = "sampler Screen : register(s0); sampler DepthMap : register(s1); sampler LightSpot : register(s2); sampler FirstMap : register(s3); sampler ShineMap : register(s4); " +
	"float4 Size : register(c0); float4 Time : register(c1); float4 View : register(c2); float4 World : register(c4); " +
	"float3 Upward() { return World.w > 0.5 ? World.xyz : float3(0, 1, 0); } " +
	"float3 Pixel(float2 at) { return tex2Dlod(Screen, float4(at, 0, 0)).rgb; } " +
	"float4 First(float2 at) { return tex2Dlod(FirstMap, float4(at, 0, 0)); } " +
	"float4 WideBlur(float2 at) { return First(at); } " +
	"float Farthest() { return View.y / (1 - View.x); } " +
	"float Distance(float2 at) { return View.y / min(tex2Dlod(DepthMap, float4(at, 0, 0)).r - View.x, -1e-7); } " +
	"float3 Position(float2 at) { at = (floor(at * Size.xy) + 0.5) * Size.zw; return float3((at * 2 - 1) * float2(View.z, -View.w), 1) * Distance(at); } " +
	"float Metal(float2 at) { float2 m = tex2Dlod(ShineMap, float4(at, 0, 0)).xy; float d = Distance(at); return abs(m.y - d) < d * 0.02 + 0.02 ? m.x : 0; } " +
	"float3 Moon() { return tex2Dlod(LightSpot, float4(1.5 / 3, 0.5, 0, 0)).xyz; } " +
	"float3 Sun() { float3 s = tex2Dlod(LightSpot, float4(0.5 / 3, 0.5, 0, 0)).xyz; return s.z > 0.01 ? s : Moon(); } " +
	"float3 Brightest() { return tex2Dlod(LightSpot, float4(2.5 / 3, 0.5, 0, 0)).xyz; }\n#line 1\n"

// waterHead comes before a shader for water, waterTail after it. Such a shader
// has a function water instead of main. If it uses Over, the game draws its own
// water and the shader lays something on top: a colour, already times its cover,
// and how much it covers. Otherwise it takes the place of the game's water.
const waterHead = "sampler Screen : register(s0); sampler DepthMap : register(s1); sampler LightSpot : register(s2); sampler AirMap : register(s3); " +
	"float4 Size : register(c0); float4 Time : register(c1); float4 View : register(c2); float4 EyeAt : register(c3); " +
	"float3 Right : register(c4); float3 Up : register(c5); float3 Forward : register(c6); float4 Colour : register(c7); " +
	"static float3 Eye, Normal, Place; static float2 At; static float Away, Reach, Stretch; " +
	"float2 Inside(float2 at) { return clamp(at, Size.zw, 1 - Size.zw); } " +
	"float3 Pixel(float2 at) { return tex2Dlod(Screen, float4(at, 0, 0)).rgb; } " +
	"float Behind(float2 at) { return tex2Dlod(DepthMap, float4(at, 0, 0)).r; } " +
	"float3 Air() { return tex2Dlod(AirMap, float4(0.25, 0.5, 0, 0)).rgb; } float3 SkyAir() { return tex2Dlod(AirMap, float4(0.75, 0.5, 0, 0)).rgb; } " +
	"float Farthest() { return View.y / (1 - View.x); } " +
	"float2 OnScreen(float3 way) { float d = max(dot(way, Forward), 0.001); return float2(0.5, 0.5) + float2(dot(way, Right) / View.z, -dot(way, Up) / View.w) * 0.5 / d; } " +
	"float3 Towards(float2 at) { return normalize(Forward + Right * (at.x * 2 - 1) * View.z + Up * (1 - at.y * 2) * View.w); } " +
	"float3 Moon() { return tex2Dlod(LightSpot, float4(1.5 / 3, 0.5, 0, 0)).xyz; } " +
	"float3 Sun() { float3 s = tex2Dlod(LightSpot, float4(0.5 / 3, 0.5, 0, 0)).xyz; float3 m = Moon(); return s.z > 0.01 ? s : m; } " +
	"float4 Over(float3 colour, float cover) { return float4(colour, cover); }\n#line 1\n"

const waterTail = "\nfloat4 main(float4 spot : TEXCOORD0, float3 place : TEXCOORD1, float3 up : TEXCOORD2) : COLOR { float3 toEye = EyeAt.xyz - place; " +
	"Reach = length(toEye); Eye = toEye / Reach; Normal = dot(up, up) > 0.25 ? up : float3(0, 1, 0); Place = place; Away = spot.w; " +
	"Stretch = Reach / max(Away, 0.001); At = float2(0.5, 0.5) + float2(spot.x, -spot.y) * 0.5 / max(spot.w, 0.001) + Size.zw * 0.5; return water(); }\n"

var hasWater = regexp.MustCompile(`\bfloat4\s+water\s*\(`)

func (e Effect) water() bool { return hasWater.MatchString(remarks.ReplaceAllString(e.Src, " ")) }

var (
	remarks   = regexp.MustCompile(`(?s)//[^\n]*|/\*.*?\*/`)
	asksDepth = regexp.MustCompile(`\b(Distance|Position|Upward|DepthMap|Farthest|Sun|Moon|Brightest|LightSpot|Metal|ShineMap)\b`)
	asksShine = regexp.MustCompile(`\b(Metal|ShineMap)\b`)
	asksLight = regexp.MustCompile(`\b(Sun|Moon|Brightest|LightSpot)\b`)
	asksOver  = regexp.MustCompile(`\bOver\s*\(`)
	asksWide  = regexp.MustCompile(`\bWideBlur\s*\(`)
	wideKnob  = regexp.MustCompile(`static const float Width = ([0-9.]+);`)
	hasFirst  = regexp.MustCompile(`\bfloat4\s+first\s*\(`)
)

// whole is the text the layer compiles.
func (e Effect) whole() string {
	if e.water() {
		return waterHead + e.Src + waterTail
	}
	if e.steps() {
		// without the remarks: the layer looks for loops in the text
		return stepHead + remarks.ReplaceAllStringFunc(e.Src, func(s string) string { return " " + strings.Repeat("\n", strings.Count(s, "\n")) }) + stepTail
	}
	if e.swarm() && e.number("Fish", 0, 0, 1) >= 0.5 {
		return swarmHead + e.Src + fishTail
	}
	if e.swarm() {
		return swarmHead + e.Src + swarmTail
	}
	return shaderHead + e.Src
}

var presetNumber = regexp.MustCompile(`(static const (?:float|int) (\w+) = )(-?[0-9.]+);`)

// Shaders of earlier versions that have a better one now, by the sums of
// plainShader: water with hard reflections, shadows with grain.
var oldShaders = map[string]string{"ac2a1ca556d2c784": "Water", "9fa34230c3c3e8d8": "Water", "e4d7dcde70375ef4": "Water", "85b34db5555afa07": "Water", "db0fa0bf5f5fd705": "Water",
	"b3460d62a3492706": "Contact shadows", "75c44a03d8a202a7": "God rays", "deb589365be66763": "God rays", "bac1501f4ca1ac03": "God rays",
	"5373f74e22e36639": "Bloom", "41c59f7b21195e68": "Realistic water", "76ccdc6586d6710d": "Realistic water",
	"3942d4a84bfeaf53": "Realistic water", "4358679068c9e55d": "Realistic water",
	"b3b32cdfdd45ef9d": "Ambient occlusion", "898fbad68e1f8335": "Colours", "17e7b1ba9e7af22b": "Contact shadows", "b2c2e522ad910fa8": "HDR look", "f66bfc030324e053": "Surface detail"}

// Their numbers meant something else.
var otherNumbers = map[string]bool{"41c59f7b21195e68": true, "76ccdc6586d6710d": true}

var anyNumber = regexp.MustCompile(`(static const (?:float|int) \w+ = )[^;]*;`)

// plainShader is a sum of what a shader does, without its numbers, remarks and spaces.
func plainShader(src string) string {
	s := strings.Join(strings.Fields(anyNumber.ReplaceAllString(remarks.ReplaceAllString(src, " "), "$1;")), "")
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:16]
}

// newer gives a mod with a shader of an earlier version the present one, with
// the numbers of the mod. A shader that was changed in any other way stays.
func (e Effect) newer() Effect {
	src := strings.ReplaceAll(e.Src, "\r", "")
	title := oldShaders[plainShader(src)]
	if title == "" {
		return e
	}
	mine := map[string]string{}
	for _, m := range presetNumber.FindAllStringSubmatch(src, -1) {
		if strings.HasPrefix(m[1], "static const float ") && !otherNumbers[plainShader(src)] { // the others are no settings
			mine[m[2]] = m[3]
		}
	}
	for _, p := range presets() {
		if p.Title == title {
			e.Src = presetNumber.ReplaceAllStringFunc(p.Src, func(l string) string {
				m := presetNumber.FindStringSubmatch(l)
				if v := mine[m[2]]; v != "" {
					return m[1] + v + ";"
				}
				return l
			})
			if strings.EqualFold(e.Title, "Glow") { // what Bloom was called
				e.Title = title
			}
		}
	}
	return e
}

// needs tells the layer what a shader uses: d the depth of the scene, l the
// place of the light, f a first step in half size, b that this is spread softly
// and how far (0 to 9), w for water, o on top of it, v for wind and s for a
// swarm, whose numbers follow, and g for footprints.
func (e Effect) needs() string {
	s, out := remarks.ReplaceAllString(e.Src, " "), ""
	if e.wind() {
		return "v"
	}
	if e.steps() {
		return "dg"
	}
	if e.swarm() {
		return "s"
	}
	if e.water() {
		out = "d"
		if asksLight.MatchString(s) {
			out += "l"
		}
		if asksOver.MatchString(s) {
			return out + "wo"
		}
		return out + "w"
	}
	if asksDepth.MatchString(s) {
		out = "d"
	}
	if asksLight.MatchString(s) {
		out += "l"
	}
	if asksShine.MatchString(s) {
		out += "m"
	}
	if hasFirst.MatchString(s) {
		out += "f"
		if asksWide.MatchString(s) {
			w := 0.6
			if m := wideKnob.FindStringSubmatch(e.Src); m != nil {
				w, _ = strconv.ParseFloat(m[1], 64)
			}
			out += fmt.Sprintf("b%d", int(min(max(w, 0), 1)*9+0.5))
		}
	}
	return out
}

var hasMain = regexp.MustCompile(`\bfloat4\s+main\s*\(`)

func checkShader(title, src string) error {
	switch {
	case title == "" || len(title) > 60 || strings.ContainsAny(title, "[]\t\r\n"):
		return errors.New("a shader needs a short name without brackets")
	case len(src) > 256<<10:
		return errors.New("this shader is too long")
	case strings.IndexByte(src, 0) >= 0:
		return errors.New("this is not the text of a shader")
	case strings.Contains(src, "#include"):
		return errors.New("a shader must be one file, without #include")
	case !hasMain.MatchString(src) && !(Effect{Src: src}).water() && !(Effect{Src: src}).wind() && !(Effect{Src: src}).swarm() && !(Effect{Src: src}).blood() && !(Effect{Src: src}).steps():
		return errors.New("a shader needs a function float4 main(float2 uv : TEXCOORD0) : COLOR, or float4 water() : COLOR if it is for water")
	}
	return nil
}

func (g *Game) runtimeOurs() (there, ours bool) {
	b, err := os.ReadFile(g.file(runtimeName))
	if err != nil {
		return exists(g.file(runtimeName)), false
	}
	return true, bytes.Contains(b, runtimeMark)
}

var layerNumber = regexp.MustCompile(`Hexam Editor runtime (\d+)`)

// layerOf reads the number of a layer from its file, or gives "".
func layerOf(dll []byte) string {
	if m := layerNumber.FindSubmatch(dll); m != nil {
		return string(m[1])
	}
	return ""
}

// buildName tells the builds of one version apart.
func buildName() string {
	return fmt.Sprintf("%s%s-%s-%08x", version, edition, layerOf(runtimeDLL), crc32.ChecksumIEEE(runtimeDLL))
}

// runtimeOld is true while the layer of an earlier version is in the game.
func (g *Game) runtimeOld() bool {
	b, _ := os.ReadFile(g.file(runtimeName))
	return bytes.Contains(b, runtimeMark) && !bytes.Equal(b, runtimeDLL)
}

func writeChanged(p string, d []byte) error {
	if b, err := os.ReadFile(p); err == nil && bytes.Equal(b, d) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return writeFileAtomic(p, d)
}

// oneWater leaves out all shaders for water but the last, as there is one water
// to draw. So a new one can be tried without taking the other out.
func oneWater(fx []Effect) []Effect {
	out, have := []Effect{}, false
	for i := len(fx) - 1; i >= 0; i-- {
		if fx[i].water() {
			if have {
				continue
			}
			have = true
		}
		out = append(out, fx[i])
	}
	slices.Reverse(out)
	return out
}

// writeEffects can run while the game does; it reads them again by itself.
func (g *Game) writeEffects(fx []Effect, pictures map[string][]byte) error {
	fx = slices.DeleteFunc(slices.Clone(fx), Effect.retired)
	var list strings.Builder
	fx = oneWater(fx)
	n := min(len(fx), maxEffects)
	for i, e := range fx[:n] {
		e = e.newer()
		// The name follows the contents, so a file is never changed while it is read.
		f := fmt.Sprintf("shaders/%02d-%08x.hlsl", i, crc32.ChecksumIEEE([]byte(e.Src)))
		if err := writeChanged(g.forge("runtime", filepath.FromSlash(f)), []byte(e.whole())); err != nil {
			return err
		}
		fmt.Fprintf(&list, "%s\t%s", strings.ReplaceAll(f, "/", `\`), e.Title)
		if u := e.needs(); u != "" {
			list.WriteString("\t" + u)
			pic, dds, kinds, front, back := g.wings(e, pictures)
			if kinds == 0 {
				front, back = 0.62, -0.62
			} else if err := writeChanged(g.forge("runtime", filepath.FromSlash(pic)), dds); err != nil {
				return err
			}
			if n := e.numbers(front, back); n != "" {
				list.WriteString("\t" + n)
			}
			if kinds > 0 {
				fmt.Fprintf(&list, "\t%s\t%d", strings.ReplaceAll(pic, "/", `\`), kinds)
				if e.wholeInsects() {
					list.WriteString("w") // whole insects
				}
			}
			if z := e.zones(); z != "" {
				if kinds == 0 {
					list.WriteString("\t\t")
				}
				list.WriteString("\t" + z)
			}
		}
		list.WriteString("\n")
	}
	if err := writeChanged(g.forge("runtime", "effects.txt"), []byte(list.String())); err != nil {
		return err
	}
	old, _ := filepath.Glob(g.forge("runtime", "shaders", "*.hlsl"))
	pics, _ := filepath.Glob(g.forge("runtime", "wings", "*.dds"))
	old = append(old, pics...)
	for _, p := range old {
		if !strings.Contains(list.String(), filepath.Base(p)) {
			os.Remove(p)
		}
	}
	return nil
}

// picFile is the texture the layer uses in place of the game's.
func picFile(pic []byte, orig *Sqx) ([]byte, error) {
	im, err := readPicture(pic)
	if err != nil {
		return nil, err
	}
	if orig.Fmt == sqxBGRX { // the game expects no holes in it
		c := *im
		c.Pix = append([]byte{}, im.Pix...)
		for i := 3; i < len(c.Pix); i += 4 {
			c.Pix[i] = 255
		}
		im = &c
	}
	w, h := im.Rect.Dx(), im.Rect.Dy()
	if w > 4096 || h > 4096 {
		s := float64(max(w, h)) / 4096
		w, h = max(1, int(float64(w)/s)), max(1, int(float64(h)/s))
		im = resize(im, w, h)
	}
	f := sqxBGRA
	if w*h > 1024*1024 { // the game has 2 GB for everything
		w, h = (w+3)&^3, (h+3)&^3
		im = resize(im, w, h)
		f = sqxDXT5
	}
	mips := 1
	if orig.Mips > 1 {
		for x := max(w, h); x > 1; x /= 2 {
			mips++
		}
	}
	t := blank(f, w, h, mips)
	t.fill(im)
	return t.dds(), nil
}

// skyParts are the pictures the skies are made of. The layer follows the sun and
// the moon by them. The numbers are those in d3d9.c.
var skyParts = map[string]uint32{
	"castle_sun.sqx": 3, "glow_white.sqx": 5, "exponential_star.sqx": 2, "sky_moon.sqx": 1, "sky_moon_night.sqx": 4, "sky_moon_castle.sqx": 1, // the moon of a day does not shine
	"stars.sqx":     1,
	"moon_halo.sqx": 1, "saturn_ring.sqx": 1, "light_sdome_sky2.sqx": 1, "light_sdome_skycastle.sqx": 1, "light_top_sdome.sqx": 1,
	"cloud_01.sqx": 1, "cloud_02.sqx": 1, "cloud_03.sqx": 1, "transentia_skydome.sqx": 1, "trans_snow_moun_skybox.sqx": 1,
	"sky_dome_storm.sqx": 1, "sky_dome_storm_clouds.sqx": 1, "shadow_skydome3.sqx": 1, "shadow_skydome4.sqx": 1, "shadow_skydome_clouds02.sqx": 1,
}

// shineMaps are the pictures that say where armour, weapons and machines shine,
// one name a line. Skin, hair, wood and ice have such pictures too and are left out.
//
//go:embed data/shine.txt
var shineMaps string

const shinePart = 6

// writeSky tells the layer how to know them, as they are and as mods make them.
func (g *Game) writeSky(out map[uint32][]byte, shine bool, fx []Effect) error {
	names, kind, named := make([]string, 0, len(skyParts)), map[string]uint32{}, map[string]bool{}
	for n, k := range skyParts {
		names, kind[n] = append(names, n), k
	}
	if shine {
		for _, n := range strings.Fields(shineMaps) {
			names, kind[n] = append(names, n), shinePart
		}
	}
	if slices.ContainsFunc(fx, Effect.swarm) {
		for n, w := range worldSkies {
			if kind[n] == 0 {
				names = append(names, n)
			}
			kind[n] |= w
		}
	}
	if slices.ContainsFunc(fx, func(e Effect) bool { return e.swarm() || e.steps() }) {
		for _, n := range snowPictures {
			names, kind[n] = append(names, n), snowPart
		}
	}
	if slices.ContainsFunc(fx, func(e Effect) bool { return e.wind() || e.swarm() && e.number("Land", 0, 0, 0.95) > 0 }) { // to move them, or to sit on them
		leaf := leafRules(fx)
		all := leafFiles(fx)
		for _, n := range g.names {
			all = append(all, n)
		}
		for _, n := range all {
			if n = strings.ToLower(n); strings.HasSuffix(n, ".sqx") && kind[n] == 0 {
				if k, own := leaf(n); k != 0 {
					names, kind[n], named[n] = append(names, n), k, own
				}
			}
		}
	}
	sort.Strings(names)
	n, b := 0, []byte("HXT1\x00\x00\x00\x00")
	var told strings.Builder // what was found, to look up why something does not move
	for _, name := range names {
		h := nameHash(name)
		orig, err := g.entry(h)
		if err != nil {
			continue
		}
		green := kind[name] == leafPart || kind[name] == lowPart
		for i, d := range [][]byte{orig, out[h]} {
			t, err := openSqx(d)
			if err == nil && i == 0 && green {
				how := "moves"
				if kind[name] == lowPart {
					how = "moves a little"
				}
				if !named[name] && !t.cutOut() {
					how = "stays still, it has no holes"
				}
				fmt.Fprintf(&told, "%s\t%d x %d\t%s\r\n", name, t.W, t.H, how)
			}
			if err == nil && (!green || named[name] || t.cutOut()) {
				for _, k := range t.keys() {
					for _, v := range []uint32{k.A, k.B, k.Size, kind[name]} {
						b = binary.LittleEndian.AppendUint32(b, v)
					}
					n++
				}
			}
		}
	}
	binary.LittleEndian.PutUint32(b[4:], uint32(n))
	if told.Len() > 0 {
		if err := writeChanged(g.forge("runtime", "leaves.txt"), []byte(told.String())); err != nil {
			return err
		}
		if err := g.writePictures(); err != nil {
			return err
		}
	} else {
		os.Remove(g.forge("runtime", "leaves.txt"))
		os.Remove(g.forge("runtime", "pictures.txt"))
	}
	return writeChanged(g.forge("runtime", "sky.idx"), b)
}

// plantLike are the pictures of the places that may have holes. The layer names
// them in its log when they have a shadow and are not known as leaves.
var plantLike = regexp.MustCompile(`(?i)^(nbw_|dark_nbw_|ill_?c?_|ill_coun|t_[abl]_)|tree|leaf|leav|board|alpha|fence|rail|rope|grass|net|vine|ivy|plant|flower|pettle|branch|bush|web|moss|hedge`)

// writePictures writes how the layer knows them. The pictures of the game stay
// the same, so once is enough.
func (g *Game) writePictures() error {
	p := g.forge("runtime", "pictures.txt")
	if exists(p) {
		return nil
	}
	var l []string
	for h, n := range g.names {
		if !strings.HasSuffix(strings.ToLower(n), ".sqx") || !plantLike.MatchString(n) {
			continue
		}
		d, err := g.entry(h)
		if err != nil {
			continue
		}
		t, err := openSqx(d)
		if err != nil {
			continue
		}
		for _, k := range t.keys() {
			l = append(l, fmt.Sprintf("%08x %08x %08x %s\r\n", k.A, k.B, k.Size, n))
		}
	}
	sort.Strings(l)
	return writeChanged(p, []byte(strings.Join(l, "")))
}

func (g *Game) writeTextures(pics, out map[uint32][]byte) error {
	type line struct {
		k  texKey
		id uint32
	}
	var ls []line
	keep := map[string]bool{}
	hs := make([]uint32, 0, len(pics))
	for h := range pics {
		hs = append(hs, h)
	}
	sort.Slice(hs, func(i, j int) bool { return hs[i] < hs[j] })
	for _, h := range hs {
		o, err := g.entry(h)
		if err != nil {
			continue
		}
		orig, err := openSqx(o)
		if err != nil {
			continue
		}
		id := crc32.ChecksumIEEE(append([]byte{byte(orig.Fmt), byte(min(orig.Mips, 2)), 1}, pics[h]...))
		f := fmt.Sprintf("%08x.dds", id)
		if keep[strings.ToLower(f)] = true; !exists(g.forge("runtime", "textures", f)) {
			d, err := picFile(pics[h], orig)
			if err != nil {
				return fmt.Errorf("%s: %w", g.nameOf(h), err)
			}
			if err := writeChanged(g.forge("runtime", "textures", f), d); err != nil {
				return err
			}
		}
		// Known by the original pixels, and by those now in the archive.
		ls = append(ls, line{orig.key(), id})
		if t, err := openSqx(out[h]); err == nil {
			ls = append(ls, line{t.key(), id})
		}
	}
	b := []byte("HXT1")
	b = binary.LittleEndian.AppendUint32(b, uint32(len(ls)))
	for _, l := range ls {
		for _, v := range []uint32{l.k.A, l.k.B, l.k.Size, l.id} {
			b = binary.LittleEndian.AppendUint32(b, v)
		}
	}
	if err := writeChanged(g.forge("runtime", "textures.idx"), b); err != nil {
		return err
	}
	old, _ := filepath.Glob(g.forge("runtime", "textures", "*.dds"))
	for _, p := range old {
		if !keep[strings.ToLower(filepath.Base(p))] {
			os.Remove(p)
		}
	}
	return nil
}

// installRuntime puts the layer in place when a mod needs it, and removes it
// when none does.
func (g *Game) installRuntime(rep *Report, out map[uint32][]byte) (string, error) {
	if err := g.writeDebug(); err != nil {
		return "", err
	}
	if err := g.writeHud(); err != nil {
		return "", err
	}
	if g.st.NoRuntime || g.st.Debug == "" && !g.st.Hud.on() && len(rep.pics)+len(rep.effects) == 0 {
		note := ""
		if g.st.NoRuntime && len(rep.effects) > 0 {
			note = "Shaders are not used, because the runtime layer is switched off on the Shaders page."
		}
		return note, g.removeRuntime()
	}
	if there, ours := g.runtimeOurs(); there && !ours {
		return "Another program's d3d9.dll is in the game folder, such as ReShade or a graphics wrapper. It was left alone, so shaders are not used. Textures are still replaced in the game's data.", nil
	}
	if err := g.writeTextures(rep.pics, out); err != nil {
		return "", err
	}
	shine := slices.ContainsFunc(rep.effects, func(e Effect) bool { return strings.Contains(e.needs(), "m") })
	if err := g.writeSky(out, shine, rep.effects); err != nil {
		return "", err
	}
	os.Remove(g.forge("runtime", "slow.txt")) // shaders that took too long get another chance
	if err := g.writeEffects(rep.effects, rep.pictures); err != nil {
		return "", err
	}
	if err := g.putDLL(); err != nil {
		return "", err
	}
	if len(oneWater(rep.effects)) > maxEffects {
		return fmt.Sprintf("Only the first %d shaders are used.", maxEffects), nil
	}
	return "", nil
}

func (g *Game) removeRuntime() error {
	if _, ours := g.runtimeOurs(); ours {
		if err := os.Remove(g.file(runtimeName)); err != nil {
			return fmt.Errorf("could not remove d3d9.dll. Close the game and try again (%w)", err)
		}
	}
	for _, p := range []string{"textures", "shaders", "wings", "textures.idx", "sky.idx", "leaves.txt", "pictures.txt", "effects.txt", "debug.txt", "hud.txt", "slow.txt"} {
		os.RemoveAll(g.forge("runtime", p))
	}
	return nil
}

// runtimeState is what the window shows about the layer.
func (g *Game) runtimeState() obj {
	there, ours := g.runtimeOurs()
	s := obj{"on": !g.st.NoRuntime, "installed": ours, "foreign": there && !ours, "old": ours && g.runtimeOld()}
	st, err := os.Stat(g.forge("runtime", "log.txt"))
	if err != nil {
		return s
	}
	b, _ := os.ReadFile(g.forge("runtime", "log.txt"))
	s["ran"] = st.ModTime().Format("2006-01-02 15:04")
	var bad, ready []string
	n, waits := 0, false
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
		switch {
		case l == "reading effects":
			bad, ready = nil, nil
		case strings.HasPrefix(l, "effect error"):
			bad = append(bad, strings.TrimPrefix(strings.TrimPrefix(l, "effect error"), ": "))
		case strings.HasPrefix(l, "effect ready: "):
			ready = append(ready, l[14:])
		case strings.HasPrefix(l, "depth: ready"):
			waits = true
		case l == "scene found":
			waits = false
		case strings.HasPrefix(l, "texture ") && strings.HasSuffix(l, " replaced"):
			n++
		case len(bad) > 0 && strings.TrimSpace(l) != "" && strings.HasPrefix(l, "("): // more lines of an error
			bad = append(bad, l)
		}
	}
	s["errors"], s["ready"], s["textures"], s["waits"] = bad, ready, n, waits
	return s
}

// ------------------------------------------------------- textures in use

type seenRow struct {
	fileRow
	W int `json:"w"`
	H int `json:"h"`
}

// seen lists the textures the game used when it last ran, the latest first.
func (a *App) seen() (any, error) {
	g := a.g
	b, err := os.ReadFile(g.forge("runtime", "seen.bin"))
	if err != nil || len(b) < 16 {
		return nil, errors.New("the game has not run with the runtime layer yet. Add a texture or a shader to a mod, press Apply to game and play for a moment")
	}
	if g.keys == nil {
		g.keys = map[texKey]uint32{}
		for _, x := range []*Baf{g.sol, g.fonts} { // the game asks Fonts.baf first
			for _, r := range x.Recs {
				if d, err := g.entry(r.Hash); err == nil {
					if t, err := openSqx(d); err == nil {
						g.keys[t.key()] = r.Hash
					}
				}
			}
		}
	}
	keys := map[texKey]uint32{}
	if _, out, err := g.wanted(); err == nil {
		for h, d := range out {
			if t, err := openSqx(d); err == nil {
				keys[t.key()] = h
			}
		}
	}
	o := a.others()
	rows, unknown := []seenRow{}, 0
	done := map[uint32]bool{}
	for i := len(b)/16 - 1; i >= 0; i-- {
		u := func(k int) uint32 { return binary.LittleEndian.Uint32(b[i*16+4*k:]) }
		k := texKey{u(0), u(1), u(2)}
		h, ok := g.keys[k]
		if !ok {
			h, ok = keys[k]
		}
		if !ok {
			unknown++
			continue
		}
		if done[h] {
			continue
		}
		done[h] = true
		_, ch := a.over[h]
		rows = append(rows, seenRow{fileRow{g.nameOf(h), "texture", max(g.fonts.Size(h), g.sol.Size(h)), ch, o.mods(h)}, int(k.Size & 0xffff), int(k.Size >> 16)})
	}
	st, _ := os.Stat(g.forge("runtime", "seen.bin"))
	return obj{"files": rows, "unknown": unknown, "when": st.ModTime().Format(time.DateTime), "others": o.names}, nil
}

func (a *App) textureDDS(name string) ([]byte, error) {
	h, err := entryHash(name)
	if err != nil {
		return nil, err
	}
	b, err := a.g.entry(h)
	if o, ok := a.over[h]; ok {
		b, err = o, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := openSqx(b)
	if err != nil {
		return nil, err
	}
	return t.dds(), nil
}

// --------------------------------------------------------------- shaders

type shaderView struct {
	Title string   `json:"title"`
	Src   string   `json:"src"`
	Knobs []Knob   `json:"knobs"`
	Mods  []string `json:"mods,omitempty"`
	Depth bool     `json:"depth"`
	Water bool     `json:"water"`
	World bool     `json:"world"` // wind or a swarm: things of the game, and not the picture
}

// Knob is a line such as "static const float Strength = 0.5; // 0 to 2".
type Knob struct {
	Name  string  `json:"name"`
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
}

var knobLine = regexp.MustCompile(`(?m)^\s*static\s+const\s+float\s+(\w+)\s*=\s*(-?[\d.]+)f?\s*;\s*//\s*(-?[\d.]+)\s+to\s+(-?[\d.]+)(?:,\s*(.*?))?\s*$`)

func knobs(src string) []Knob {
	out := []Knob{}
	for _, m := range knobLine.FindAllStringSubmatch(src, 40) {
		v, e1 := strconv.ParseFloat(m[2], 64)
		lo, e2 := strconv.ParseFloat(m[3], 64)
		hi, e3 := strconv.ParseFloat(m[4], 64)
		if e1 != nil || e2 != nil || e3 != nil || lo >= hi {
			continue
		}
		k := Knob{m[1], m[5], v, lo, hi}
		if k.Label == "" {
			k.Label = m[1]
		}
		out = append(out, k)
	}
	return out
}

// renewShaders brings the shaders of the edited mod up to date, so that the
// page shows what runs in the game, with the sliders it has now.
func (a *App) renewShaders() error {
	if a.edit == nil {
		return nil
	}
	did := false
	for _, s := range a.edit.Sections {
		for _, o := range s.Ops {
			if s.Kind != "shader" || o.note {
				continue
			}
			e := Effect{s.Target, string(a.edit.Files[o.Val])}
			n := e.newer()
			if n.Src == e.Src {
				continue
			}
			delete(a.edit.Files, o.Val)
			if n.Title != e.Title && a.edit.section("shader", n.Title, false) == nil {
				s.Target = n.Title
			}
			o.Val = a.edit.takeFile("shaders/"+slug(s.Target)+".hlsl", []byte(n.Src))
			did = true
		}
	}
	if !did {
		return nil
	}
	return a.savedShader()
}

func (a *App) shaders() any {
	mine, rest := []shaderView{}, []shaderView{}
	if a.edit != nil {
		for _, s := range a.edit.Sections {
			for _, o := range s.Ops {
				if s.Kind == "shader" && !o.note {
					src := string(a.edit.Files[o.Val])
					mine = append(mine, shaderView{Title: s.Target, Src: src, Knobs: knobs(src), Depth: strings.HasPrefix(Effect{Src: src}.needs(), "d"), Water: Effect{Src: src}.water(), World: Effect{Src: src}.wind() || Effect{Src: src}.swarm() || Effect{Src: src}.blood() || Effect{Src: src}.steps()})
				}
			}
		}
	}
	for _, s := range a.others().fx {
		rest = append(rest, shaderView{Title: s.Title, Mods: a.others().who[strings.ToLower(s.Title)]["shader|"]})
	}
	pre := []shaderView{}
	for _, e := range presets() {
		pre = append(pre, shaderView{Title: e.Title, Src: e.Src})
	}
	return obj{"mine": mine, "others": rest, "presets": pre, "runtime": a.g.runtimeState()}
}

// putShader stores a shader in the edited mod. With the layer in place the
// running game shows it a moment later.
func (a *App) putShader(old, title, src string) error {
	if a.edit == nil {
		return errors.New("choose or create a mod to edit first")
	}
	title = strings.Join(strings.Fields(title), " ")
	src = strings.ReplaceAll(src, "\r\n", "\n")
	if err := checkShader(title, src); err != nil {
		return err
	}
	if !strings.EqualFold(old, title) && a.edit.section("shader", title, false) != nil {
		return fmt.Errorf("this mod already has a shader called %s", title)
	}
	if s := a.edit.section("shader", old, false); old != "" && s != nil { // keeps its place
		for _, o := range s.Ops {
			if !o.note {
				delete(a.edit.Files, o.Val)
			}
		}
		s.Target = title
	}
	fn := a.edit.takeFile("shaders/"+slug(title)+".hlsl", []byte(src))
	a.edit.section("shader", title, true).Ops = []*Op{{Path: "from", Op: "=", Val: fn}}
	return a.savedShader()
}

func (a *App) dropShader(title string) error {
	if a.edit == nil {
		return errors.New("choose a mod to edit first")
	}
	a.edit.drop("shader", title, "")
	return a.savedShader()
}

func (a *App) savedShader() error {
	if err := a.saveEdit(); err != nil {
		return err
	}
	if _, ours := a.g.runtimeOurs(); !ours || a.g.st.NoRuntime || a.g.runtimeOld() {
		return nil
	}
	ms, err := a.g.enabledMods()
	if err != nil {
		return err
	}
	rep, _ := compile(a.g, ms)
	return a.g.writeEffects(rep.effects, rep.pictures)
}
