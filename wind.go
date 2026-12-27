package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The wind at the Aklorian Stronghold. Four sounds stand in its gatehouse and
// more in its towers and yards, and all play the loudest recording of wind at
// full volume, while most other wind is 6 to 20 dB lower. How loud a sound is
// played is in a sound script (.xsb, "SSBN") beside the wave banks, and nothing
// but the stronghold uses this one. The game reads the loose file, not the one
// in SOLData.baf.
const windFile = "sound/Envir_KMO.XSB"

// How loud the recordings are by themselves, in hundredths of a decibel.
var windLoud = map[string]int{
	"wind_hallway": -1380, "wind_hallway_360": -1380, "KMO_wind_hallway_108": -1380, "KMO_wind_hallway_168": -1380, "KMO_wind_hallway_204": -1380,
	"KMO_courtyard_180": -1740, "KMO_courtyard_360": -1740, "KMO_courtyard_quiet_180": -1740, "KMO_courtyard_quiet_360": -1740, "KMO_courtyard_quiet_big_360": -1740,
	"Environmental_cortyard_wind_loop1a": -1740, "KMO_wind_whistlng_360_surround": -1660, "wind_whistlng_surround": -1660, "KMO_wind_whistlng_128": -3030,
	"KMO_wind_v_whistling_222": -1760, "KMO_wind_v_whistling_360_surround": -1720, "KMO_wind_pathtop_surround": -1520, "KMO_wind_sheltered_360_surround": -1700,
	"environmental_wind_sheltered_1": -2280,
}

// What is chosen, and how loud a sound may be then.
var windLevels = map[string]int{"low": -2800, "lower": -3600, "off": -9600}

// calmWind lowers what is louder than that and leaves the rest.
func calmWind(b []byte, most int) ([]byte, int, error) {
	if len(b) < 0x100 || string(b[:4]) != "SSBN" {
		return nil, 0, errors.New("this is not a sound script of the game")
	}
	le := binary.LittleEndian
	base := bytes.LastIndex(b, []byte("Envir_KMO.xsb\x00")) // the names are at the end, and the first two are those of the file
	for base > 0 && !(b[base-1] == 0 && b[base-2] == 0) && base > len(b)-20000 && (b[base-1] >= 32 && b[base-1] < 127 || b[base-1] == 0) {
		base--
	}
	if base <= 0x100 {
		return nil, 0, errors.New("the names of the sounds were not found")
	}
	names := map[uint32]string{}
	for o := base; o < len(b); {
		e := bytes.IndexByte(b[o:], 0)
		if e < 0 {
			e = len(b) - o
		}
		names[uint32(o-base)] = string(b[o : o+e])
		o += e + 1
	}
	out, n := append([]byte{}, b...), 0
	for o := 0x18; o+0x1c <= base; o++ {
		// a sound: name, 0, its first number (-208 for all), 1, 0, how many tracks, the volume of the first
		loud, ok := windLoud[names[le.Uint32(b[o:])]]
		if !ok || le.Uint32(b[o+4:]) != 0 || int32(le.Uint32(b[o+8:])) != -208 || le.Uint32(b[o+12:]) != 1 || le.Uint32(b[o+16:]) != 0 {
			continue
		}
		v := int(int32(le.Uint32(b[o+24:])))
		if v > 0 || v < -9600 {
			return nil, 0, errors.New("the volume of a sound is not where it should be")
		}
		n++
		if to := max(-9600, most-loud); most == windLevels["off"] || v > to {
			if most == windLevels["off"] {
				to = -9600
			}
			le.PutUint32(out[o+24:], uint32(int32(to)))
		}
	}
	if n < len(windLoud)/2 {
		return nil, 0, errors.New("the sounds of the wind were not found")
	}
	return out, n, nil
}

func (g *Game) windRel() string {
	p := findFold(findFold(g.Dir, "sound"), filepath.Base(windFile))
	if !exists(p) {
		return ""
	}
	r, err := filepath.Rel(g.Dir, p)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(r)
}

// wind is what is in the game now; a file that was replaced since is the original.
func (g *Game) wind() string {
	n := g.windRel()
	if n == "" || g.st.Written[n] == "" {
		return ""
	}
	if s, err := sumFile(g.file(n)); err != nil || s != g.st.Written[n] {
		return ""
	}
	return g.st.Wind
}

func (g *Game) setWind(v string) error {
	most, ok := windLevels[v]
	if !ok && v != "" {
		return errors.New("no such choice for the wind")
	}
	n := g.windRel()
	if n == "" {
		if v == "" {
			return nil
		}
		return errors.New("the file " + windFile + " is not in the game folder")
	}
	if v == "" {
		if g.st.Written[n] != "" {
			if err := g.restore(n); err != nil {
				return err
			}
			os.Remove(g.backup(n))
			delete(g.st.Orig, n)
		}
		g.st.Wind = ""
		return g.save()
	}
	if err := os.MkdirAll(filepath.Dir(g.backup(n)), 0o755); err != nil {
		return err
	}
	if err := g.install(n, func(orig, tmp string) error {
		b, err := os.ReadFile(orig)
		if err != nil {
			return err
		}
		if b, _, err = calmWind(b, most); err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		return os.WriteFile(tmp, b, 0o644)
	}); err != nil {
		return err
	}
	g.st.Wind = v
	return g.save()
}

func isBank(rel string) bool { return strings.EqualFold(filepath.Ext(rel), ".xwb") }
