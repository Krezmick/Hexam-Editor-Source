package main

// The game program: display settings, start switches, and a few optional
// patches. Patches are found by unique byte patterns, so they work on the
// Steam and GOG versions and refuse anything they do not recognise.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Patch struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Help    string      `json:"help"`
	Options [][2]string `json:"options"`         // value, label; first is the original
	Hidden  bool        `json:"hidden"`          // set through another choice
	Range   []float64   `json:"range,omitempty"` // smallest, largest and step of an angle, see angles in walk.go
	apply   func(b []byte, v string) error
}

// findOnly finds the single place where a byte pattern ("81 e6 ?? 00") occurs.
func findOnly(b []byte, pat string) (int, error) {
	var want []int
	for _, h := range strings.Fields(pat) {
		if h == "??" {
			want = append(want, -1)
			continue
		}
		v, err := strconv.ParseUint(h, 16, 8)
		if err != nil {
			return 0, err
		}
		want = append(want, int(v))
	}
	at := -1
	for i := 0; i+len(want) <= len(b); {
		j := bytes.IndexByte(b[i:], byte(want[0]))
		if j < 0 {
			break
		}
		i += j
		ok := i+len(want) <= len(b)
		for k := 1; ok && k < len(want); k++ {
			ok = want[k] < 0 || b[i+k] == byte(want[k])
		}
		if ok {
			if at >= 0 {
				return 0, errUnknownExe
			}
			at = i
		}
		i++
	}
	if at < 0 {
		return 0, errUnknownExe
	}
	return at, nil
}

var errUnknownExe = errors.New("this version of the game program is not recognised, or is already patched")

var patches = []Patch{
	introPatch,
	{ID: "borderless", Name: "Borderless window", Help: "",
		Options: [][2]string{{"", "Off"}, {"on", "On"}, {"scale", "On, with a resolution of its own"}}, apply: patchBorderless},
	{ID: "shadows", Name: "Shadow detail", Help: "Draws shadows at a higher resolution. The original is 1024 pixels for the main light.",
		Options: [][2]string{{"", "Original"}, {"2", "Double"}, {"4", "Four times"}},
		apply: func(b []byte, v string) error {
			k, err := strconv.Atoi(v)
			if err != nil || k != 2 && k != 4 {
				return errors.New("unknown shadow detail")
			}
			a, err := findOnly(b, "68 00 04 00 00 bf 00 04 00 00 8b f0 e8")
			if err != nil {
				return err
			}
			c, err := findOnly(b, "bd 00 02 00 00 8d 49 00 68 f0 00 00 00 e8")
			if err != nil {
				return err
			}
			binary.LittleEndian.PutUint32(b[a+1:], uint32(1024*k))
			binary.LittleEndian.PutUint32(b[a+6:], uint32(1024*k))
			binary.LittleEndian.PutUint32(b[c+1:], uint32(512*k))
			return nil
		}},
	walkPatch,
	viewPatch,
	eyesPatch,
	mousePatch,
	debrisPatch,
	gravityPatch,
	steadyPatch,
	{ID: "memory", Name: "4GB memory patch", Help: "Lets the 32-bit game use 4 GB instead of 2 GB. Useful with large texture mods.",
		Options: [][2]string{{"", "Off"}, {"on", "On"}},
		apply: func(b []byte, _ string) error {
			pe, err := peHeader(b)
			if err != nil {
				return err
			}
			b[pe+22] |= 0x20 // IMAGE_FILE_LARGE_ADDRESS_AWARE
			return nil
		}},
}

func peHeader(b []byte) (int, error) {
	if len(b) > 0x40 && b[0] == 'M' && b[1] == 'Z' {
		if o := int(binary.LittleEndian.Uint32(b[0x3c:])); o > 0 && o+0x100 < len(b) && string(b[o:o+4]) == "PE\x00\x00" && binary.LittleEndian.Uint16(b[o+4:]) == 0x14c {
			return o, nil
		}
	}
	return 0, errors.New("this is not the game program")
}

// peChecksum refreshes the header checksum, so tools do not flag the file.
func peChecksum(b []byte) {
	pe, err := peHeader(b)
	if err != nil {
		return
	}
	at := pe + 24 + 64
	binary.LittleEndian.PutUint32(b[at:], 0)
	var s uint64
	for i := 0; i+1 < len(b); i += 2 {
		s += uint64(b[i]) | uint64(b[i+1])<<8
		s = s&0xffff + s>>16
	}
	if len(b)%2 == 1 {
		s += uint64(b[len(b)-1])
	}
	s = s&0xffff + s>>16
	binary.LittleEndian.PutUint32(b[at:], uint32(s)+uint32(len(b)))
}

// cannot lists the changes that this version of the program has no place for.
// When none of those that look for code fit, the program is protected or very
// different, and is better left alone.
func cannot(b []byte) map[string]string {
	out, fit := map[string]string{}, false
	for _, p := range patches {
		if _, err := patchExe(b, map[string]string{p.ID: p.Options[1][0]}); err != nil {
			out[p.ID] = "Not possible with this version of the game program."
		} else if p.ID != "memory" {
			fit = true
		}
	}
	if !fit {
		out["memory"] = "Not possible with this version of the game program."
	}
	return out
}

func patchExe(orig []byte, want map[string]string) ([]byte, error) {
	b := append([]byte{}, orig...)
	var err error
	if needsView(want) {
		if b, err = addSection(b, walkSection, len(walkCode), len(walkCode), 0x60000020); err != nil { // code, to be read and run
			return nil, fmt.Errorf("%s: %w", walkPatch.Name, err)
		}
	}
	if want["debris"] != "" {
		if b, err = addSection(b, debrisSection, len(debrisCode), debrisRoom(), 0xe0000020); err != nil {
			return nil, fmt.Errorf("%s: %w", debrisPatch.Name, err)
		}
	}
	if want["steady"] != "" {
		if b, err = addSection(b, steadySection, len(steadyCode), len(steadyCode), 0xe0000020); err != nil {
			return nil, fmt.Errorf("%s: %w", steadyPatch.Name, err)
		}
		if err := patchSteady(b); err != nil {
			return nil, fmt.Errorf("%s: %w", steadyPatch.Name, err)
		}
	}
	for _, p := range patches {
		v := want[p.ID]
		if v == "" {
			continue
		}
		ok := false
		for _, o := range p.Options {
			ok = ok || o[0] == v
		}
		if n, err := strconv.ParseFloat(v, 64); err == nil && len(p.Range) == 3 {
			ok = n >= p.Range[0] && n <= p.Range[1]
		}
		if !ok {
			return nil, fmt.Errorf("%s has no option %q", p.Name, v)
		}
		if err := p.apply(b, v); err != nil {
			return nil, fmt.Errorf("%s: %w", p.Name, err)
		}
	}
	if needsView(want) {
		if err := patchView(b, want); err != nil {
			return nil, fmt.Errorf("%s: %w", walkPatch.Name, err)
		}
	}
	peChecksum(b)
	return b, nil
}

const exeName = "Sudeki.exe"

// patchVersion goes up when a patch changes, so that a program patched by an
// earlier version is made again.
const patchVersion = 30

// renewPatches does that. It is not urgent, so a running game is no error.
func (g *Game) renewPatches() {
	lost := g.lostPatches()
	if len(g.st.Patches) > 0 && g.st.PatchVersion != patchVersion || lost {
		if sum, err := sumFile(g.file(exeName)); err == nil && (sum == g.st.Written[exeName] || lost) {
			want := map[string]string{}
			for k, v := range g.st.Patches {
				want[k] = v
			}
			g.keepForMods(want)
			g.setPatches(want)
		}
	}
}

// keepForMods puts back what a mod in the game needs. The Launcher page may have
// been opened before the mod came, and then does not know about it.
func (g *Game) keepForMods(want map[string]string) {
	keep := slices.Clone(g.st.ByMods)
	if ms, err := g.enabledMods(); err == nil {
		for _, m := range ms {
			for _, id := range needs(m) {
				if g.st.Patches[id] != "" {
					keep = append(keep, id)
				}
			}
		}
	}
	for _, id := range keep {
		for _, p := range patches {
			if p.ID == id && want[id] == "" {
				if want[id] = g.st.Patches[id]; want[id] == "" {
					want[id] = p.Options[1][0]
				}
			}
		}
	}
}

// needs lists them.
func needs(m *Mod) []string {
	return slices.DeleteFunc(strings.Fields(strings.ReplaceAll(m.Needs, ",", " ")), func(id string) bool { return slices.Contains(gonePatches, id) })
}

// lostPatches tells whether the game program lacks what an applied mod needs.
func (g *Game) lostPatches() bool {
	if len(g.st.ByMods) == 0 {
		return false
	}
	for _, id := range g.st.ByMods {
		if g.st.Patches[id] == "" && !slices.Contains(gonePatches, id) {
			return true
		}
	}
	sum, err := quickSum(g.file(exeName))
	return err == nil && (sum != g.st.Written[exeName] || g.st.PatchVersion != patchVersion)
}

// gonePatches are changes that earlier versions could make: for a save the game
// never writes, until 1.34, and bodies that stay and blood on the ground, until
// 1.2. Whoever still has them on gets the program without them.
var gonePatches = []string{"party", "corpses", "blood"}

// gone says whether a mod is only for such a thing.
func gone(m *Mod) bool {
	n := 0
	for _, s := range m.Sections {
		for _, o := range s.Ops {
			if s.Kind != "shader" || o.note || !(Effect{Src: string(m.Files[o.Val])}).blood() {
				return false
			}
			n++
		}
	}
	return len(needs(m)) == 0 && (n > 0 || m.Needs != "")
}

func (g *Game) setPatches(want map[string]string) error {
	on := map[string]string{}
	for k, v := range want {
		if v != "" && !slices.Contains(gonePatches, k) {
			on[k] = v
		}
	}
	var err error
	if len(on) == 0 {
		err = g.restore(exeName)
	} else {
		err = g.install(exeName, func(orig, tmp string) error {
			o, err := os.ReadFile(orig)
			if err != nil {
				return err
			}
			if g.st.Steady == "" { // on from the start, and off for good once somebody switches it off
				if _, err := patchExe(o, map[string]string{"steady": "on"}); err == nil {
					on["steady"] = "on"
				}
			}
			b, err := patchExe(o, on)
			if err != nil {
				return err
			}
			return os.WriteFile(tmp, b, 0o755)
		})
	}
	if err != nil {
		return err
	}
	g.st.Patches, g.st.PatchVersion = on, patchVersion
	if g.st.Steady == "" && on["steady"] != "" {
		g.st.Steady = "self"
	}
	return g.save()
}

// patchForMods switches on what the mods in the game need, and off again what
// was only on because of a mod.
func (g *Game) patchForMods(rep *Report) error {
	ms, err := g.enabledMods()
	if err != nil {
		return err
	}
	want, by, change := map[string]string{}, []string{}, false
	for _, m := range ms {
		if gone(m) {
			rep.note = strings.TrimSpace(rep.note + " " + m.Name + " has no effect any more: bodies that stay and blood on the ground are no longer part of the editor. You can delete it.")
		}
	}
	for k, v := range g.st.Patches {
		want[k] = v
	}
	for _, m := range ms {
		for _, id := range needs(m) {
			for _, p := range patches {
				if p.ID != id || p.ID == introPatch.ID {
					continue
				}
				if want[id] == "" {
					want[id], change = p.Options[1][0], true
					by = append(by, id)
				} else if slices.Contains(g.st.ByMods, id) && !slices.Contains(by, id) {
					by = append(by, id)
				}
			}
		}
	}
	for _, id := range g.st.ByMods {
		if !slices.Contains(by, id) && want[id] != "" {
			delete(want, id)
			change = true
		}
	}
	if change && len(want) == 1 && want["steady"] != "" && g.st.Steady == "self" { // it only came along with the others
		want, g.st.Steady = map[string]string{}, ""
	}
	if len(by) > 0 && !change { // an update of the game brings its own program back, one of ours has newer changes
		sum, err := sumFile(g.file(exeName))
		change = err == nil && (sum != g.st.Written[exeName] || g.st.PatchVersion != patchVersion)
	}
	if change {
		if err := g.setPatches(want); err != nil {
			if !errors.Is(err, errUnknownExe) && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			by = nil
			rep.note = strings.TrimSpace(rep.note + " This version of the game program does not have the place for a change that a mod needs, so a part of the mod has no effect.")
		}
	}
	g.st.ByMods = by
	return nil
}

// ------------------------------------------------------- PlayerOptions.xml

type Setting struct {
	ID      string      `json:"id"` // "Resolution/Width"
	Name    string      `json:"name"`
	Kind    string      `json:"kind"` // int, bool, choice, slider
	Options [][2]string `json:"options,omitempty"`
	Min     float64     `json:"min,omitempty"`
	Max     float64     `json:"max,omitempty"`
	Value   string      `json:"value"`
}

var settings = []Setting{
	{ID: "Resolution/Width", Name: "Width", Kind: "int", Min: 640, Max: 16384},
	{ID: "Resolution/Height", Name: "Height", Kind: "int", Min: 480, Max: 16384},
	{ID: "Refresh/Refresh", Name: "Refresh rate", Kind: "int", Min: 24, Max: 1000},
	{ID: "FullScreen/Value", Name: "Full screen", Kind: "bool"},
	{ID: "AntiAliasing/Value", Name: "Anti-aliasing", Kind: "choice", Options: [][2]string{{"0", "Off"}, {"2", "2x"}, {"4", "4x"}, {"8", "8x"}}},
	{ID: "Shadows/Value", Name: "Shadows", Kind: "bool"},
	{ID: "Gamma/Value", Name: "Gamma", Kind: "slider", Min: 0.5, Max: 2},
	{ID: "AudioQuality/Value", Name: "Audio quality", Kind: "choice", Options: [][2]string{{"High", "High"}, {"Medium", "Medium"}, {"Low", "Low"}}},
	{ID: "EnableMouse/Value", Name: "Mouse look", Kind: "bool"},
	{ID: "InvertX/Value", Name: "Invert left and right", Kind: "bool"},
	{ID: "InvertY/Value", Name: "Invert up and down", Kind: "bool"},
	{ID: "ForceFeedback/Value", Name: "Controller vibration", Kind: "bool"},
}

func optionsPath() string {
	if d := os.Getenv("APPDATA"); d != "" {
		return filepath.Join(d, "Sudeki", "PlayerOptions.xml")
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "Sudeki", "PlayerOptions.xml")
}

// An edition without the launcher of the later versions keeps its settings in
// its own way. They are left to the game then.
var errNoOptions = errors.New("this edition of the game keeps its display settings in its own way")

func (g *Game) optionsXML() (string, error) {
	if b, err := os.ReadFile(optionsPath()); err == nil && strings.Contains(string(b), "<launcher_options>") {
		return string(b), nil
	}
	b, err := os.ReadFile(filepath.Join(findFold(g.Dir, "LauncherData"), "DefaultOptions.xml"))
	if err != nil {
		return "", errNoOptions
	}
	return string(b), nil
}

func optRe(id string) *regexp.Regexp {
	s, v, _ := strings.Cut(id, "/")
	return regexp.MustCompile(`(?s)(<setting id=['"]` + regexp.QuoteMeta(s) + `['"]\s*>(?:[^<]|<Variant[^>]*>)*?<Variant id=['"]` + regexp.QuoteMeta(v) + `['"][^>]*?value=['"])([^'"]*)`)
}

func getOpt(xml, id string) (string, bool) {
	m := optRe(id).FindStringSubmatch(xml)
	if m == nil {
		return "", false
	}
	return m[2], true
}

func setOpt(xml string, s Setting, v string) (string, error) {
	switch s.Kind {
	case "bool":
		if v == "true" {
			v = "True"
		} else {
			v = "False"
		}
	case "int", "slider":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || !(f >= s.Min && f <= s.Max) {
			return "", fmt.Errorf("%s must be between %g and %g", s.Name, s.Min, s.Max)
		}
		if s.Kind == "int" {
			v = strconv.Itoa(int(f))
		} else {
			v = strconv.FormatFloat(f, 'f', 6, 64)
		}
	case "choice":
		ok := false
		for _, o := range s.Options {
			ok = ok || o[0] == v
		}
		if !ok {
			return "", fmt.Errorf("%s has no option %q", s.Name, v)
		}
	}
	re := optRe(s.ID)
	m := re.FindStringSubmatchIndex(xml)
	if m == nil {
		sid, vid, _ := strings.Cut(s.ID, "/")
		t := map[string]string{"int": "Integer", "bool": "Bool", "slider": "Float", "choice": "String"}[s.Kind]
		add := fmt.Sprintf("\t<setting id='%s'>\n\t\t<Variant id='%s' type='%s' value='%s' />\n\t</setting>\n", sid, vid, t, v)
		return strings.Replace(xml, "</launcher_options>", add+"</launcher_options>", 1), nil
	}
	return xml[:m[4]] + v + xml[m[5]:], nil
}

func (g *Game) getSettings() ([]Setting, error) {
	xml, err := g.optionsXML()
	if err != nil {
		return nil, err
	}
	out := append([]Setting{}, settings...)
	for i := range out {
		v, _ := getOpt(xml, out[i].ID)
		if out[i].Kind == "bool" {
			v = strconv.FormatBool(strings.EqualFold(v, "true"))
		}
		out[i].Value = v
	}
	return out, nil
}

func (g *Game) putSettings(vals map[string]string) error {
	xml, err := g.optionsXML()
	if err == errNoOptions {
		return nil
	}
	if err != nil {
		return err
	}
	for _, s := range settings {
		if v := vals[s.ID]; v != "" {
			if xml, err = setOpt(xml, s, v); err != nil {
				return err
			}
		}
	}
	p := optionsPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if o, err := os.ReadFile(p); err == nil && !exists(p+".before-forge") {
		os.WriteFile(p+".before-forge", o, 0o644)
	}
	return writeFileAtomic(p, []byte(xml))
}

// ---------------------------------------------------------------- starting

// Start switches the game still understands but the launcher never offered.
var switches = []Setting{
	{ID: "TriLinear", Name: "Smoother texture distance (trilinear)", Kind: "bool"},
	{ID: "ShadowFilter", Name: "Shadow softness", Kind: "choice", Options: [][2]string{{"", "Original"}, {"1", "Low"}, {"2", "Medium"}, {"3", "High"}}},
	{ID: "relax_audio_cap", Name: "Fix speech that plays too fast or slow", Kind: "bool"},
	{ID: "dpi", Name: "Ignore Windows display scaling", Kind: "bool"},
}

func startArgs(sw map[string]string) []string {
	var a []string
	if sw["TriLinear"] == "true" {
		a = append(a, "-TriLinear")
	}
	if v := sw["ShadowFilter"]; v == "1" || v == "2" || v == "3" {
		a = append(a, "-ShadowFilter:"+v)
	}
	if sw["relax_audio_cap"] == "true" {
		a = append(a, "-relax_audio_cap")
	}
	return a
}

// steamAppID reads the id from Steam's own manifest beside the game.
func steamAppID(dir string) string {
	apps := filepath.Dir(filepath.Dir(dir))
	fs, _ := filepath.Glob(filepath.Join(apps, "appmanifest_*.acf"))
	for _, f := range fs {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		m := regexp.MustCompile(`"installdir"\s+"([^"]*)"`).FindSubmatch(b)
		if m != nil && strings.EqualFold(string(m[1]), filepath.Base(dir)) {
			return strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "appmanifest_"), ".acf")
		}
	}
	return ""
}

func (g *Game) launch(level string, who []string) error {
	exe := g.file(exeName)
	if !exists(exe) {
		return errors.New("Sudeki.exe is not in the game folder")
	}
	args, err := levelArgs(level, who)
	if err != nil {
		return err
	}
	if level == devRoom && !g.hasDevRoom() {
		return errors.New("this version of the game does not have the developer room in its data")
	}
	args = append(startArgs(g.st.Switches), args...)
	g.takeCrash() // one from before is not from this time
	c := exec.Command(exe, args...)
	c.Dir = g.Dir
	c.Env = os.Environ()
	if id := steamAppID(g.Dir); id != "" { // as if started by Steam, but with our switches
		c.Env = append(c.Env, "SteamAppId="+id, "SteamGameId="+id)
	}
	if g.st.Switches["dpi"] == "true" {
		c.Env = append(c.Env, "__COMPAT_LAYER=HighDpiAware")
	}
	if err := c.Start(); err != nil {
		return fmt.Errorf("the game did not start: %w", err)
	}
	t := time.Now()
	go func() {
		c.Wait()
		g.ended(t, uint32(c.ProcessState.ExitCode()), args)
	}()
	return nil
}
