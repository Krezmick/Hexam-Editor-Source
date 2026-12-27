package main

import "embed"

//go:embed shaders/*.hlsl
var presetFS embed.FS

func presets() []Effect {
	var out []Effect
	for _, p := range [][2]string{{"New shader", "new"}, {"Colours", "colours"}, {"Sharpen", "sharpen"}, {"Bloom", "bloom"}, {"Comic outlines", "outlines"}, {"Vignette and grain", "vignette"}, {"Dreamlike", "dream"}, {"Ambient occlusion", "ao"}, {"God rays", "godrays"}, {"God rays from bright places", "brightrays"}, {"Surface detail", "detail"}, {"Contact shadows", "contact"}, {"Floor reflections", "reflections"}, {"Armour and weapon reflections", "metal"}, {"HDR look", "hdr"}, {"Depth of field", "dof"}, {"Smooth edges", "smooth"}, {"Water", "water"}, {"Realistic water", "realwater"}, {"Wind in the leaves", "wind"}} {
		b, err := presetFS.ReadFile("shaders/" + p[1] + ".hlsl")
		if err != nil {
			panic(err)
		}
		out = append(out, Effect{p[0], string(b)})
	}
	return out
}
