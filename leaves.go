package main

// Two kinds of shaders that do not work on the finished picture: wind, that
// moves the leaves of the game, and swarms, small things that fly around the
// heroes. The layer (runtime/d3d9.c) does the moving; this gives it the numbers.

import (
	_ "embed"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The second is for what grows on the ground and on walls. It moves less.
const (
	leafPart = 7
	lowPart  = 8
	snowPart = 9 // no insects near it
)

// parts of skies that say which world it is, added to what they are
const (
	skyDark   = 0x100
	skyBright = 0x200
)

// snowPictures lie on the ground of the Aklorian Stronghold, of the end of the
// Cyantine Wilderness towards it (Devil_Belch) and of Transentia.
var snowPictures = []string{"ko_snow_ground.sqx", "ko_snow_ground_track.sqx", "ko_snow_patch.sqx", "ko_corner_snow.sqx", "ko_snow_corner_alpha.sqx",
	"devil_db_rock_snow.sqx", "trans_snow.sqx", "trans_snow2.sqx", "trans_snow_edge.sqx", "snow_grass_trans01.sqx"}

var worldSkies = map[string]uint32{
	"shadow_skydome3.sqx": skyDark, "shadow_skydome4.sqx": skyDark, "shadow_skydome_clouds02.sqx": skyDark,
	"sky_dome_storm.sqx": skyDark, "sky_dome_storm_clouds.sqx": skyDark, // Akloria
	"light_sdome_sky2.sqx": skyBright, "light_sdome_skycastle.sqx": skyBright, "light_top_sdome.sqx": skyBright, "transentia_skydome.sqx": skyBright,
	"cas_skydome.sqx": skyBright, "cas_skydome_b.sqx": skyBright, "sky_dome_01.sqx": skyBright, "sky_dome_02.sqx": skyBright, "temple_mo_sky_dome.sqx": skyBright,
	"trans_snow_moun_skybox.sqx": skyBright, "sky_moon_night.sqx": skyBright, "sky_moon_castle.sqx": skyBright, "castle_sun.sqx": skyBright,
}

// leafNames are patterns for the pictures of leaves, "!" before those that are
// something else, "~" before those that grow on the ground or on walls. A
// picture also has to be cut out by its alpha, unless a shader names it or it is
// surely one, "+". The game calls the leaves of trees T_L_ and those of firs
// Fur_Leaf, and bark T_B_. All of it is from the list of all pictures that the
// game has; some of them are not in names.txt.
//
//go:embed data/leaves.txt
var leafNames string

var (
	isWind   = regexp.MustCompile(`(?m)^\s*wind\s*;`)
	isBlood  = regexp.MustCompile(`\bfloat4\s+blood\s*\(`)
	isStep   = regexp.MustCompile(`\bfloat4\s+footprint\s*\(`)
	isSwarm  = regexp.MustCompile(`\bfloat4\s+swarm\s*\(`)
	moreLeaf = regexp.MustCompile(`(?m)^//\s*(Also|Not):[ \t]*(.*)$`)
)

func (e Effect) wind() bool  { return isWind.MatchString(remarks.ReplaceAllString(e.Src, " ")) }
func (e Effect) blood() bool { return isBlood.MatchString(remarks.ReplaceAllString(e.Src, " ")) }
func (e Effect) steps() bool { return isStep.MatchString(remarks.ReplaceAllString(e.Src, " ")) }
func (e Effect) swarm() bool { return isSwarm.MatchString(remarks.ReplaceAllString(e.Src, " ")) }

// number is one of the settings at the top of a shader, kept inside of what the
// layer can take.
func (e Effect) number(name string, other, low, high float64) float64 {
	v := other
	for _, m := range presetNumber.FindAllStringSubmatch(e.Src, -1) {
		if m[2] == name {
			if f, err := strconv.ParseFloat(m[3], 64); err == nil {
				v = f
			}
		}
	}
	return min(max(v, low), high)
}

// animals are the swarms that do more than fly around, with the number the layer
// knows them by and what holds when a shader does not say.
var animals = []struct {
	name                   string
	kind, shy, stay, flock float64
}{{"Birds", 1, 3, 45, 5}, {"Fish", 2, 2.5, 90, 6}, {"Lizards", 4, 2.5, 60, 2}, {"Snakes", 5, 2.5, 90, 1}}

// retired says whether a shader is for something that is no longer there. The
// rats did not look right in the world of the game; mods that still have them
// go on working without. The same goes for blood on the ground.
func (e Effect) retired() bool { return e.blood() || e.swarm() && e.number("Rats", 0, 0, 1) >= 0.5 }

var zoneNames = regexp.MustCompile(`(?m)^//\s*Zones:[ \t]*(.*)$`)
var noZone = regexp.MustCompile(`[^a-z0-9_*]`)

// zones are the only areas of the game a swarm is in, by their names, in which *
// stands for anything. Without any it is everywhere.
func (e Effect) zones() string {
	m := zoneNames.FindStringSubmatch(e.Src)
	if m == nil || !e.swarm() {
		return ""
	}
	var l []string
	n := 0
	for _, z := range strings.Split(strings.ToLower(m[1]), ",") {
		if z = noZone.ReplaceAllString(strings.TrimSpace(z), ""); z != "" && n+len(z) < 180 {
			l = append(l, z)
			n += len(z) + 1
		}
	}
	return strings.Join(l, ",")
}

// numbers are those the layer needs, as whole thousandths.
func (e Effect) numbers(front, back float64) string {
	var l []float64
	switch {
	case e.wind():
		l = []float64{e.number("Strength", 1, 0, 5), e.number("Speed", 1, 0, 5), e.number("Flutter", 1, 0, 5), e.number("Gusts", 0.7, 0, 1), e.number("Direction", 40, 0, 360), e.number("Indoors", 0.15, 0, 1)}
	case e.steps():
		l = []float64{e.number("Most", 200, 1, 320), e.number("Size", 1, 0.3, 3), e.number("Depth", 4, 0, 15), e.number("Stay", 180, 0, 3600), e.number("Direction", 40, 0, 360)}
	case e.swarm():
		low := e.number("Low", 0.5, -1, 20)
		l = []float64{e.number("Count", 12, 0, 64), e.number("Size", 9, 0.5, 200), e.number("Speed", 1, 0, 10), e.number("Radius", 3, 0.5, 20),
			low, max(e.number("High", 2, -1, 20), low), e.number("World", 0, 0, 2), e.number("Indoors", 0, 0, 1), e.number("Flap", 8, 0, 25), front, back,
			e.number("Swing", 1.05, 0, 1.5), e.number("Raise", 0.35, -1, 1.5), e.number("Flutter", 1, 0, 3)}
		for _, a := range animals {
			if e.number(a.name, 0, 0, 1) >= 0.5 {
				l = append(l, a.kind, e.number("Shy", a.shy, 0.5, 20), e.number("Away", 15, 1, 600), e.number("Stay", a.stay, 3, 3600), e.number("Flock", a.flock, 1, 24), e.number("Walk", 0, 0, 1), e.number("Sorts", 1, 1, 8), e.number("Jump", 0, 0, 120))
				break
			}
		}
		if land := e.number("Land", 0, 0, 0.95); land > 0 && len(l) == 14 { // insects; the numbers of the animals are between
			l = append(append(l, make([]float64, 8)...), land, e.number("Fold", 0, 0, 1))
		}
	}
	var s []string
	for _, v := range l {
		s = append(s, fmt.Sprint(int(v*1000+0.5*sign(v))))
	}
	return strings.Join(s, " ")
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

// swarmHead and swarmTail come around the shader of a swarm. swarm paints one
// piece: a wing, At.x from the body to the tip and At.y from the front to the
// back, or the body, with At.y from head to tail. Wing gives the wings of the
// models of the game that are named after "Wings of:", Kinds how many there are.
// With "Pictures:" they are whole insects, pictures of the mods, and with
// "Insects of:" whole ones of the game: Place is where
// in the picture the piece is, Insect reads it there, and Which says which it is.
const swarmHead = "sampler Screen : register(s0); float4 Time : register(c0); sampler Wings : register(s1); static float2 At; static float Body, Seed, Glow, Side; " +
	"float3 Around() { float3 s = 0; for (int y = 0; y < 4; y++) for (int x = 0; x < 4; x++) s += tex2Dlod(Screen, float4((x + 0.5) / 4, (y + 0.5) / 4, 0, 0)).rgb; return s / 16; } " +
	"float Kinds() { return abs(Time.w); } float Which() { return floor(min(Seed, 0.999) * max(Kinds(), 1)); } " +
	"float2 Place() { return float2(0.5 + (Body > 0.5 ? (At.x - 0.5) * 0.36 : Side * At.x * 0.5), At.y); } " +
	"float4 Insect(float2 at) { return tex2D(Wings, float2((Which() + clamp(at.x, 0.005, 0.995)) / max(Kinds(), 1), clamp(at.y, 0.005, 0.995))); } " +
	"float4 Wing(float2 at) { float n = max(Kinds(), 1); return tex2D(Wings, float2((floor(min(Seed, 0.999) * n) + clamp(at.x, 0.03, 0.97)) / n, clamp(at.y, 0.03, 0.97))); }\n#line 1\n"

const swarmTail = "\nfloat4 main(float4 a : TEXCOORD0, float4 b : TEXCOORD1) : COLOR { At = a.xy; Body = a.z; Seed = a.w; Side = b.z; Glow = 0; float4 c = swarm(); clip(c.a - (Body > 3.5 ? 0.02 : 0.3)); " +
	"float3 l = saturate(sqrt(Around()) * 1.25); return float4(c.rgb * b.x * lerp(l, 1, Glow), saturate(c.a) * b.y); }\n"

// Fish are drawn after the water, whose surface moves. fishTail leaves out what
// is behind the ground or a rock, as it was seen before there was any water.
var fishTail = "\nsampler Behind_ : register(s2); float4 Water_ : register(c1);" +
	strings.Replace(swarmTail, "b : TEXCOORD1) : COLOR {", "b : TEXCOORD1, float2 on_ : VPOS) : COLOR { clip(lerp(1, tex2Dlod(Behind_, float4((on_ + 0.5) / Time.yz, 0, 0)).r * 1.01 + 0.08 - b.w, Water_.x));", 1)

// stepHead and stepTail come around the shader of footprints. footprint paints one
// of them: At is where in it this is, from -1 to 1, with the toes towards larger
// At.y. The tail finds the place from the depth of the scene, and leaves out what
// is no ground: what is steep, what is higher or lower than the print, and the
// legs of the heroes. Sole(p) reads the pictures of the soles. There is no loop
// in it: d3dx9 can work for minutes on a long shader that has one.
const stepHead = "sampler Screen : register(s0); sampler DepthMap : register(s1); sampler Soles : register(s2); float4 Which_ : register(c7); float4 Size_ : register(c0); float4 View : register(c1); float4 Mid : register(c2); " +
	"float4 Side_ : register(c3); float4 Way : register(c4); float4 Flat : register(c5); float4 Mark : register(c6); float4 Above : register(c8); float4 Hero[4] : register(c9); float4 Light_ : register(c13); " +
	"static float2 At; static float3 Under, Look, Sun; static float Seed, Age, Left, Kind, Foot, Deep, Up_, Fine; static float3 P_, Tu_, Tv_; " +
	"float Sole(float2 p) { float2 s = clamp(float2(p.x * Foot, -p.y) * 0.5 + 0.5, 0.02, 0.98); return (tex2Dlod(Soles, float4((s.x + Which_.x) * Which_.y, s.y, 0, Fine)).r * 1.25 - 0.25) * Which_.z; } " +
	"float Legs_(float3 h) { float high = dot(h, Above.xyz); return step(0.05, high) * step(length(h - Above.xyz * high), 0.45); } " +
	"float3 Ground(float2 p) { float3 q = P_ + Tu_ * (p.x - At.x) + Tv_ * (p.y - At.y); float2 s = q.xy / (max(q.z, 0.001) * View.zw); " +
	"return tex2Dlod(Screen, float4(float2(0.5, 0.5) + float2(s.x, -s.y) * 0.5 + Size_.xy * 0.5, 0, 0)).rgb; }\n#line 1\n"

const stepTail = "\nfloat4 main(float4 a : TEXCOORD0, float4 b : TEXCOORD1) : COLOR { float2 at = float2(0.5, 0.5) + float2(a.x, -a.y) / a.z * 0.5 + Size_.xy * 0.5; " +
	"float e = View.y / min(tex2Dlod(DepthMap, float4(at, 0, 0)).r - View.x, -0.0000001); float3 p = float3(a.xy / a.z * View.zw, 1) * e; float3 r = p - Mid.xyz; " +
	"At = float2(dot(r, Side_.xyz), dot(r, Way.xyz)); Up_ = dot(r, Flat.xyz); " +
	"Seed = Side_.w; Age = Way.w; Left = Mid.w; Kind = Mark.x; Foot = Mark.y; Deep = Mark.w; Under = tex2Dlod(Screen, float4(at, 0, 0)).rgb; " +
	"float3 v = normalize(p), n = cross(ddx(p), ddy(p)); n /= max(length(n), 0.0000001); float level = dot(n, Flat.xyz); n *= level < 0 ? -1 : 1; level = abs(level); " +
	"float3 m = n / max(level, 0.3), u_ = Side_.xyz * Mark.z, w_ = Way.xyz * Mark.z; P_ = p; Tu_ = (u_ - Flat.xyz * dot(u_, m)) * Mark.z; Tv_ = (w_ - Flat.xyz * dot(w_, m)) * Mark.z; " +
	"Look = float3(dot(v, u_), dot(v, w_), dot(v, m)); Sun = float3(dot(Light_.xyz, u_), dot(Light_.xyz, w_), max(dot(Light_.xyz, m), 0.35)); " +
	"float legs = max(max(Legs_(p - Hero[0].xyz), Legs_(p - Hero[1].xyz)), max(Legs_(p - Hero[2].xyz), Legs_(p - Hero[3].xyz))); " +
	"float2 x_ = ddx(At), y_ = ddy(At); Fine = clamp(0.5 * log2(max(max(dot(x_, x_), dot(y_, y_)) * 16384, 1)), 0, 4); " +
	"float4 c = footprint(); float in_ = step(abs(At.x), 1) * step(abs(At.y), 1) * step(abs(Up_) * Flat.w, 1) * smoothstep(0.35, 0.6, level) * (1 - legs); " +
	"c.a = saturate(c.a) * in_; clip(c.a - 0.004); return c; }\n"

// leafRules says of a picture of the game whether it shows leaves that can
// move, as a part for sky.idx, and whether a shader names it itself.
func leafRules(fx []Effect) func(string) (uint32, bool) {
	var yes, low, sure, no []string
	add := func(l []string, not bool) {
		for _, p := range l {
			p = strings.ToLower(strings.Trim(p, " ,\r"))
			q, neg := strings.CutPrefix(p, "!")
			q, ground := strings.CutPrefix(q, "~")
			q, certain := strings.CutPrefix(q, "+")
			if _, err := path.Match(q, ""); err != nil || q == "" {
				continue
			}
			if neg || not {
				no = append(no, q)
			} else if ground {
				low = append(low, q)
			} else {
				yes = append(yes, q)
			}
			if certain {
				sure = append(sure, q)
			}
		}
	}
	add(strings.Fields(leafNames), false)
	var mine []string
	for _, e := range fx {
		if e.wind() {
			for _, m := range moreLeaf.FindAllStringSubmatch(e.Src, -1) {
				l := strings.FieldsFunc(m[2], func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\r' })
				if add(l, m[1] == "Not"); m[1] == "Also" {
					for _, p := range l {
						mine = append(mine, strings.ToLower(p))
					}
				}
			}
		}
	}
	in := func(l []string, n string) bool {
		return slices.ContainsFunc(l, func(p string) bool { ok, _ := path.Match(p, n); return ok })
	}
	return func(n string) (uint32, bool) {
		n = strings.ToLower(n)
		own := in(mine, n) || in(sure, n) && !in(no, n)
		switch {
		case !own && in(no, n):
			return 0, false
		case in(low, n):
			return lowPart, own
		case own || in(yes, n):
			return leafPart, own
		}
		return 0, false
	}
}

// leafFiles are the names in leafNames and in the shaders that are whole ones.
func leafFiles(fx []Effect) []string {
	l := strings.Fields(leafNames)
	for _, e := range fx {
		if e.wind() {
			for _, m := range moreLeaf.FindAllStringSubmatch(e.Src, -1) {
				if m[1] == "Also" {
					l = append(l, strings.FieldsFunc(m[2], func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\r' })...)
				}
			}
		}
	}
	var out []string
	for _, n := range l {
		if n = strings.ToLower(strings.TrimLeft(n, "+~")); strings.HasSuffix(n, ".sqx") && !strings.ContainsAny(n, "*?[!") {
			out = append(out, n)
		}
	}
	return out
}

// cutOut says whether a picture has holes, as leaves do.
func (t *Sqx) cutOut() bool {
	im := t.image(0)
	none, full, n := 0, 0, len(im.Pix)/4
	for i := 3; i < len(im.Pix); i += 4 {
		if im.Pix[i] < 60 {
			none++
		} else if im.Pix[i] > 90 {
			full++
		}
	}
	return none*40 > n && full*20 > n
}
