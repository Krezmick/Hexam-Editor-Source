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
)

// parts of skies that say which world it is, added to what they are
const (
	skyDark   = 0x100
	skyBright = 0x200
)

var worldSkies = map[string]uint32{
	"shadow_skydome3.sqx": skyDark, "shadow_skydome4.sqx": skyDark, "shadow_skydome_clouds02.sqx": skyDark,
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
	isSwarm  = regexp.MustCompile(`\bfloat4\s+swarm\s*\(`)
	moreLeaf = regexp.MustCompile(`(?m)^//\s*(Also|Not):[ \t]*(.*)$`)
)

func (e Effect) wind() bool  { return isWind.MatchString(remarks.ReplaceAllString(e.Src, " ")) }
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

// numbers are those the layer needs, as whole thousandths.
func (e Effect) numbers(front, back float64) string {
	var l []float64
	switch {
	case e.wind():
		l = []float64{e.number("Strength", 1, 0, 5), e.number("Speed", 1, 0, 5), e.number("Flutter", 1, 0, 5), e.number("Gusts", 0.7, 0, 1), e.number("Direction", 40, 0, 360), e.number("Indoors", 0.15, 0, 1)}
	case e.swarm():
		low := e.number("Low", 0.5, -1, 20)
		l = []float64{e.number("Count", 12, 0, 64), e.number("Size", 9, 0.5, 200), e.number("Speed", 1, 0, 10), e.number("Radius", 3, 0.5, 20),
			low, max(e.number("High", 2, -1, 20), low), e.number("World", 0, 0, 2), e.number("Indoors", 0, 0, 1), e.number("Flap", 8, 0, 25), front, back,
			e.number("Swing", 1.05, 0, 1.5), e.number("Raise", 0.35, -1, 1.5), e.number("Flutter", 1, 0, 3)}
		if b := e.number("Birds", 0, 0, 1); b >= 0.5 {
			l = append(l, b, e.number("Shy", 3, 0.5, 20), e.number("Away", 15, 1, 600), e.number("Stay", 45, 3, 3600), e.number("Flock", 5, 1, 24), e.number("Walk", 0, 0, 1), e.number("Sorts", 1, 1, 8))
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
// With "Pictures:" they are whole insects, pictures of the mods: Place is where
// in the picture the piece is, Insect reads it there, and Which says which it is.
const swarmHead = "sampler Screen : register(s0); float4 Time : register(c0); sampler Wings : register(s1); static float2 At; static float Body, Seed, Glow, Side; " +
	"float3 Around() { float3 s = 0; for (int y = 0; y < 4; y++) for (int x = 0; x < 4; x++) s += tex2Dlod(Screen, float4((x + 0.5) / 4, (y + 0.5) / 4, 0, 0)).rgb; return s / 16; } " +
	"float Kinds() { return abs(Time.w); } float Which() { return floor(min(Seed, 0.999) * max(Kinds(), 1)); } " +
	"float2 Place() { return float2(0.5 + (Body > 0.5 ? (At.x - 0.5) * 0.36 : Side * At.x * 0.5), At.y); } " +
	"float4 Insect(float2 at) { return tex2D(Wings, float2((Which() + clamp(at.x, 0.005, 0.995)) / max(Kinds(), 1), clamp(at.y, 0.005, 0.995))); } " +
	"float4 Wing(float2 at) { float n = max(Kinds(), 1); return tex2D(Wings, float2((floor(min(Seed, 0.999) * n) + clamp(at.x, 0.03, 0.97)) / n, clamp(at.y, 0.03, 0.97))); }\n#line 1\n"

const swarmTail = "\nfloat4 main(float4 a : TEXCOORD0, float4 b : TEXCOORD1) : COLOR { At = a.xy; Body = a.z; Seed = a.w; Side = b.z; Glow = 0; float4 c = swarm(); clip(c.a - (Body > 3.5 ? 0.02 : 0.3)); " +
	"float3 l = saturate(sqrt(Around()) * 1.25); return float4(c.rgb * b.x * lerp(l, 1, Glow), saturate(c.a) * b.y); }\n"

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
