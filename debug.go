package main

// Starting in the developer room or at a chapter, and crash reports.
//
// The program still reads the arguments its makers used: -Level starts a level
// without the title screen. Its own test script then sets up the heroes, the
// story and the quest of that chapter. With -DT that script is left out and
// the heroes named are placed instead, which the developer room needs, since
// it has no such script.

import (
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const devRoom = "testroom"

type Level struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Help string `json:"help"`
}

// levels are those with a test script in SOLWORLDM.gex, by chapter.
var levels = []Level{
	{devRoom, "Developer room", ""},
	{"IlluminaCastle", "Chapter 1: Illumina Castle", "The start of the game."},
	{"Illumina_Countryside_NW", "Chapter 1: Illumina Countryside, north-west", "Tal's first tour of duty."},
	{"NewBrightwater", "Chapter 1: New Brightwater", "Find the princess and return her to the castle."},
	{"Illumina_Countryside_SE", "Chapter 1: Illumina Countryside, south-east", "The end of Tal's tour of duty and the Mungo fight."},
	{"Illumina_Countryside_SW", "Chapter 2: Illumina Countryside, south-west", "Ailish follows Tal to Shadani-Mo."},
	{"Shadani_Mo", "Chapter 2: Shadani-Mo", "Ailish follows Tal."},
	{"Temple_of_Mo", "Chapter 2: Temple of Mo", "The heroes have split up into pairs."},
	{"Shadow_World", "Chapter 3: Shadow World", "Find a way home from the realm of shadows."},
	{"Illumina_Countryside_NE", "Chapter 4: Illumina Countryside, north-east", "Ailish and Buki on the way to Transentia."},
	{"Transentia_City", "Chapter 4: Transentia City", "Tal and Elco arrive after Ailish and Buki."},
	{"Transentine_Research_Center", "Chapter 4: Transentine Research Center", "After the crystal that powers Krenn."},
	{"Crystal_Reef", "Chapter 5: Crystal Reef", "The heroes arrive in Kuria."},
	{"Nassaria_Grotto", "Chapter 5: Nassaria's Grotto", "In search of a crystal."},
	{"Devil_Belch", "Chapter 5: Cyantine Wilderness", "Tal and Elco on the way to the citadel."},
	{"Cyantine_Citadel", "Chapter 5: Cyantine Citadel", "Tal and Elco come to the rescue."},
	{"Outpost", "Chapter 6: Aklorian Stronghold", "Tal and the dark selves seek the Vessel of True Sight."},
	{"Illumina_Countryside_Hub", "Chapter 7: Illumina Countryside, center", "Elco returns with Talos after he has taken the crystal."},
}

var heroes = []string{"Tal", "Ailish", "Buki", "Elco"}

func (g *Game) hasDevRoom() bool {
	return g.has(nameHash("testroom.zoneinfo")) && g.has(nameHash("testroom.hom"))
}

// levelArgs is what the game is started with to begin in a level.
func levelArgs(id string, who []string) ([]string, error) {
	if id == "" {
		return nil, nil
	}
	i := -1
	for k, l := range levels {
		if l.ID == id {
			i = k
		}
	}
	if i < 0 {
		return nil, errors.New("the game has no such level to start in")
	}
	a := []string{"-Level", id}
	if id != devRoom {
		return a, nil
	}
	a = append(a, "-DT", "1", "-Cluster", "Default_Cluster")
	n := 0
	for _, h := range heroes {
		for _, w := range who {
			if w == h {
				a = append(a, "-"+h, "1")
				n++
				break
			}
		}
	}
	if n == 0 {
		return nil, errors.New("choose at least one hero for the developer room")
	}
	return a, nil
}

// ------------------------------------------------------------ debug mode

// The forms of State.Debug.
const (
	debugLog  = "log"  // the layer is there to write a report of a crash
	debugKeys = "keys" // and listens to the debug keys
)

func (g *Game) setDebug(v string) error {
	if v != "" && v != debugLog && v != debugKeys {
		return errors.New("no such debug mode")
	}
	if v != "" {
		if err := g.needLayer("a detailed crash log is not possible"); err != nil {
			return err
		}
	}
	g.st.Debug = v
	if err := g.writeDebug(); err != nil {
		return err
	}
	if err := g.layerIdle(); err != nil {
		return err
	}
	return g.save()
}

func (g *Game) putDLL() error {
	if err := writeChanged(filepath.Join(g.Dir, runtimeName), runtimeDLL); err != nil {
		return fmt.Errorf("could not write d3d9.dll. Close the game and try again (%w)", err)
	}
	return nil
}

// writeDebug leaves for the layer what it needs for a report: the mods that
// are in the game, and whether the debug keys are on.
func (g *Game) writeDebug() error {
	p := g.forge("runtime", "debug.txt")
	if g.st.Debug == debugKeys && !g.st.NoRuntime {
		if err := writeChanged(p, []byte("The debug keys are on while this file is here.\r\n")); err != nil {
			return err
		}
	} else {
		os.Remove(p)
	}
	return writeChanged(g.forge("runtime", "about.txt"), []byte(g.aboutMods()))
}

func (g *Game) aboutMods() string {
	var b strings.Builder
	ms, err := g.enabledMods()
	if err != nil {
		fmt.Fprintf(&b, "  the mods cannot be read: %v\r\n", err)
	}
	for _, m := range ms {
		fmt.Fprintf(&b, "  %s %s\r\n", m.Name, m.Version)
	}
	if len(ms) == 0 && err == nil {
		b.WriteString("  none\r\n")
	}
	ks := make([]string, 0, len(g.st.Patches))
	for k, v := range g.st.Patches {
		if v != "" {
			ks = append(ks, k+"="+v)
		}
	}
	sort.Strings(ks)
	fmt.Fprintf(&b, "program changes: %s\r\n", strings.Join(ks, ", "))
	return b.String()
}

// --------------------------------------------------------- crash reports

var crashMu sync.Mutex

type Crash struct {
	ID    string `json:"id"`
	When  string `json:"when"`
	What  string `json:"what"`
	Level string `json:"level"`
}

const maxCrashes = 30

func (g *Game) crashDir(p ...string) string { return g.forge(append([]string{"crashes"}, p...)...) }

// takeCrash moves the report of the layer to the others and adds what it
// means. It tells whether there was one.
func (g *Game) takeCrash() bool {
	crashMu.Lock()
	defer crashMu.Unlock()
	p := g.forge("runtime", "crash.txt")
	st, err := os.Stat(p)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(p)
	if err != nil || !strings.HasSuffix(strings.TrimSpace(string(b)), "end") && time.Since(st.ModTime()) < 5*time.Second {
		return false // still being written
	}
	text := strings.ReplaceAll(string(b), "\r", "")
	if g.putCrash(st.ModTime(), explainCrash(text)+"\n"+nameCalls(text, g.file(exeName))) != nil {
		return false
	}
	os.Remove(p)
	return true
}

func (g *Game) putCrash(t time.Time, text string) error {
	name := "crash " + t.Format("2006-01-02 15-04-05") + ".txt"
	if err := os.MkdirAll(g.crashDir(), 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(g.crashDir(name), []byte(strings.ReplaceAll(text, "\n", "\r\n"))); err != nil {
		return err
	}
	if l, _ := filepath.Glob(g.crashDir("crash *.txt")); len(l) > maxCrashes {
		sort.Strings(l)
		for _, p := range l[:len(l)-maxCrashes] {
			os.Remove(p)
		}
	}
	return nil
}

// ended is called when a game started from here has closed.
func (g *Game) ended(started time.Time, code uint32, args []string) {
	if g.takeCrash() || !crashCode(code) {
		return
	}
	crashMu.Lock()
	defer crashMu.Unlock()
	l, _ := filepath.Glob(g.crashDir("crash *.txt"))
	for _, p := range l {
		if st, err := os.Stat(p); err == nil && st.ModTime().After(started) {
			return // its report has been taken already
		}
	}
	text := fmt.Sprintf("time: %s\nerror: %08x\nrunning for: %d seconds\nstarted with: %s\nmods:\n%s", time.Now().Format(time.DateTime), code, int(time.Since(started).Seconds()), strings.Join(args, " "), strings.ReplaceAll(g.aboutMods(), "\r", ""))
	g.putCrash(time.Now(), explainCrash(text)+"There are no details, because the runtime layer did not see it. Turn on the crash log on the Launcher page for a full report.\n\n"+text)
}

// crashCode: errors of Windows, and that of abort(). -1 is the game's own way
// to say that it did not start, and c000013a is a window closed by the user.
func crashCode(c uint32) bool {
	return c >= 0xc0000000 && c != 0xffffffff && c != 0xc000013a || c == 3
}

var crashWords = map[string]string{
	"c0000005": "The game used memory that is not there",
	"c00000fd": "The game called itself without end (stack overflow)",
	"c0000094": "The game divided by zero",
	"c000001d": "The game ran into something that is not program code",
	"c0000096": "The game ran into something that is not program code",
	"c0000409": "The game found its own memory damaged and stopped",
	"c0000374": "The game found its own memory damaged and stopped",
	"c0000017": "The game ran out of memory",
	"c0000135": "A file the game needs is missing (DLL)",
	"c0000142": "A file the game needs could not start (DLL)",
	"e06d7363": "The game stopped with an error of its own (C++)",
	"00000003": "The game stopped itself",
}

func crashLine(text, key string) string {
	for _, l := range strings.Split(text, "\n") {
		if v, ok := strings.CutPrefix(l, key+": "); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

var memoryLine = regexp.MustCompile(`^(\d+) of (\d+) MB`)

// explainCrash says in plain words what a report shows, and no more than that.
func explainCrash(text string) string {
	e := crashLine(text, "error")
	code, at, _ := strings.Cut(e, " at ")
	w := crashWords[code]
	if w == "" {
		w = "The game stopped with error " + code
	}
	out := w + "."
	if v := crashLine(text, "loading"); v != "" {
		out += " It was loading the level " + v + "."
	} else if v := crashLine(text, "level"); v != "" && v != "none" {
		out += " It was in the level " + v + "."
	}
	mod, _, _ := strings.Cut(at, "+")
	switch l := strings.ToLower(mod); {
	case at == "" || l == "sudeki.exe":
	case l == runtimeName:
		out += " It happened in d3d9.dll, which can be the runtime layer of this editor or that of Windows. Untick the runtime layer on the Shaders page to see whether it is the layer."
	case strings.HasPrefix(l, "address"):
		out += " It happened outside of any program file, so the calls below matter more than the address."
	default:
		out += " It happened in " + mod + ", not in the game's own code."
	}
	if m := memoryLine.FindStringSubmatch(crashLine(text, "memory")); m != nil {
		if n, _ := strconv.Atoi(m[1]); n < 150 {
			out += " Hardly any memory was left. Use fewer or smaller textures, or turn on \"4GB memory patch\" on the Launcher page."
		}
	}
	return out + "\n"
}

// ---- names for addresses

type exeNames struct {
	code []byte
	base uint32
	at   []uint32
	name map[uint32]string
}

// readExports lists the functions the game program gives a name.
func readExports(file string) (*exeNames, error) {
	f, err := pe.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h, ok := f.OptionalHeader.(*pe.OptionalHeader32)
	if !ok || len(h.DataDirectory) == 0 {
		return nil, errors.New("not a 32-bit program")
	}
	read := func(rva, n uint32) []byte {
		for _, s := range f.Sections {
			if rva >= s.VirtualAddress && rva-s.VirtualAddress < s.Size {
				b := make([]byte, min(n, s.Size-(rva-s.VirtualAddress)))
				if _, err := s.ReadAt(b, int64(rva-s.VirtualAddress)); err == nil {
					return b
				}
			}
		}
		return nil
	}
	u := func(b []byte, i uint32) uint32 {
		if uint64(i)*4+4 > uint64(len(b)) {
			return 0
		}
		return binary.LittleEndian.Uint32(b[i*4:])
	}
	d := read(h.DataDirectory[0].VirtualAddress, 40)
	if len(d) < 40 {
		return nil, errors.New("no names in it")
	}
	n := min(u(d, 6), 65536)
	funcs, names, ords := read(u(d, 7), min(u(d, 5), 65536)*4), read(u(d, 8), n*4), read(u(d, 9), n*2)
	out := &exeNames{name: map[uint32]string{}}
	for i := uint32(0); i < n && int(i)*2+2 <= len(ords); i++ {
		s := read(u(names, i), 200)
		if k := strings.IndexByte(string(s), 0); k > 0 {
			a := u(funcs, uint32(binary.LittleEndian.Uint16(ords[i*2:])))
			if out.name[a] == "" {
				out.at = append(out.at, a)
				out.name[a] = plainName(string(s[:k]))
			} else {
				out.name[a] = "-" // shared by several empty functions, so it says nothing
			}
		}
	}
	sort.Slice(out.at, func(i, j int) bool { return out.at[i] < out.at[j] })
	for _, s := range f.Sections {
		if s.Name == ".text" {
			out.base = s.VirtualAddress
			out.code, err = s.Data()
		}
	}
	return out, err
}

// plainName turns ?SetZone@CWorld@@QAEX... into CWorld::SetZone.
func plainName(s string) string {
	if !strings.HasPrefix(s, "?") || strings.HasPrefix(s, "??") {
		return s
	}
	a, _, _ := strings.Cut(s[1:], "@@")
	p := strings.Split(a, "@")
	for i, j := 0, len(p)-1; i < j; i, j = i+1, j-1 {
		p[i], p[j] = p[j], p[i]
	}
	return strings.Join(p, "::")
}

// of names the function an address is in. Functions without a name are common:
// between two functions there is filling, so an address behind that is not in
// the named one.
func (x *exeNames) of(a uint32) string {
	i := sort.Search(len(x.at), func(i int) bool { return x.at[i] > a }) - 1
	if i < 0 || x.name[x.at[i]] == "-" || a-x.at[i] > 0x4000 {
		return ""
	}
	from, to := int64(x.at[i])-int64(x.base), int64(a)-int64(x.base)
	if from < 0 || to > int64(len(x.code)) || strings.Contains(string(x.code[from:to]), "\xcc\xcc") {
		return ""
	}
	return x.name[x.at[i]]
}

var exeAddress = regexp.MustCompile(`(?im)^(  sudeki\.exe\+([0-9a-f]+))$`)

func nameCalls(text, exe string) string {
	x, err := readExports(exe)
	if err != nil {
		return text
	}
	return exeAddress.ReplaceAllStringFunc(text, func(l string) string {
		v, _ := strconv.ParseUint(l[strings.IndexByte(l, '+')+1:], 16, 32)
		if n := x.of(uint32(v)); n != "" {
			return l + "  in " + n
		}
		return l
	})
}

func (g *Game) crashes() []Crash {
	g.takeCrash()
	out := []Crash{}
	l, _ := filepath.Glob(g.crashDir("crash *.txt"))
	sort.Sort(sort.Reverse(sort.StringSlice(l)))
	for _, p := range l {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		t := strings.ReplaceAll(string(b), "\r", "")
		first, _, _ := strings.Cut(t, "\n")
		what, _, _ := strings.Cut(first, ". ")
		id := filepath.Base(p)
		lev := crashLine(t, "level")
		if lev == "none" {
			lev = crashLine(t, "loading")
		}
		out = append(out, Crash{id, strings.TrimSuffix(strings.TrimPrefix(id, "crash "), ".txt"), strings.TrimSuffix(what, "."), lev})
	}
	return out
}

var crashFile = regexp.MustCompile(`^crash \d{4}-\d\d-\d\d \d\d-\d\d-\d\d\.txt$`)

func (g *Game) crashText(id string) (any, error) {
	if !crashFile.MatchString(id) {
		return nil, errors.New("no such report")
	}
	b, err := os.ReadFile(g.crashDir(id))
	if err != nil {
		return nil, errors.New("this report is no longer there")
	}
	return obj{"text": strings.ReplaceAll(string(b), "\r", "")}, nil
}

func (g *Game) dropCrashes() error {
	crashMu.Lock()
	defer crashMu.Unlock()
	l, _ := filepath.Glob(g.crashDir("crash *.txt"))
	for _, p := range l {
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	return nil
}

func (g *Game) debugState() obj {
	b, _ := os.ReadFile(g.forge("runtime", "log.txt"))
	notes := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
		if v, ok := strings.CutPrefix(l, "debug: "); ok && strings.Contains(v, " at ") {
			notes = append(notes, v)
		}
	}
	return obj{"mode": g.st.Debug, "crashes": g.crashes(), "places": notes, "folder": g.crashDir()}
}
