package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
)

// Hud is how life, map and quick slots are shown in the game. The layer does
// it, see "the display in the game" in runtime/d3d9.c.
type Hud struct {
	Size int `json:"size,omitempty"` // in percent, 0 is the original
	Key  int `json:"key,omitempty"`  // code of the key that shows and hides it
}

var hudSizes = []int{50, 60, 70, 80, 90, 100, 110, 125, 150}

// hudKeys are keys that the game does not use from the start.
var hudKeys = [][2]any{{0, "No key"}, {0x2d, "Insert"}, {0x24, "Home"}, {0x23, "End"}, {0x2e, "Delete"}, {0x48, "H"}}

func (h Hud) on() bool { return h != Hud{} }

func (g *Game) writeHud() error {
	p, h := g.forge("runtime", "hud.txt"), g.st.Hud
	if !h.on() || g.st.NoRuntime {
		os.Remove(p)
		return nil
	}
	size := h.Size
	if size == 0 {
		size = 100
	}
	return writeChanged(p, []byte(fmt.Sprintf("%d\r\n%d\r\n0\r\nsize in percent, key, hidden at the start\r\n", size, h.Key)))
}

// setHud also works while the game runs, if the layer was there when it started.
func (g *Game) setHud(h Hud) error {
	if h.Size == 100 {
		h.Size = 0
	}
	if h.Size != 0 && !slices.Contains(hudSizes, h.Size) || !slices.ContainsFunc(hudKeys, func(k [2]any) bool { return k[0] == h.Key }) {
		return errors.New("no such choice for the HUD")
	}
	if h.on() {
		if err := g.needLayer("the HUD stays as it is"); err != nil {
			return err
		}
	}
	g.st.Hud = h
	if err := g.writeHud(); err != nil {
		return err
	}
	if err := g.layerIdle(); err != nil {
		return err
	}
	return g.save()
}

// needLayer puts the layer into the game for something else than a mod.
func (g *Game) needLayer(otherwise string) error {
	if g.st.NoRuntime {
		return errors.New("the runtime layer is switched off on the Shaders page. Tick it there first")
	}
	if there, ours := g.runtimeOurs(); there && !ours {
		return errors.New("another program's d3d9.dll is in the game folder, such as ReShade. It is left alone, so " + otherwise)
	}
	return g.putDLL()
}

// layerIdle takes the layer out again when nothing needs it.
func (g *Game) layerIdle() error {
	fx, _ := os.ReadFile(g.forge("runtime", "effects.txt"))
	idx, _ := os.ReadFile(g.forge("runtime", "textures.idx"))
	if g.st.Debug == "" && !g.st.Hud.on() && len(fx) == 0 && len(idx) <= 8 {
		return g.removeRuntime()
	}
	return nil
}
