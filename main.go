package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const version = "1.2"

var edition string // " experimental" for what is sent out to be tried first, set when it is built

func configPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return "hexameditor.json"
	}
	return filepath.Join(d, "HexamEditor", "config.json")
}

// config is what the program remembers without a game.
type config struct {
	Dir    string
	Dark   bool
	Author string // offered for the next new mod
	Icon   string // program file and version whose icon Windows was told about
}

func readConfig() (c config) {
	b, err := os.ReadFile(configPath())
	if err != nil { // from when the program was called Sudeki Forge
		if d, err := os.UserConfigDir(); err == nil {
			b, _ = os.ReadFile(filepath.Join(d, "SudekiForge", "config.json"))
		}
	}
	json.Unmarshal(b, &c)
	return c
}

func writeConfig(c config) error {
	b, _ := json.Marshal(c)
	os.MkdirAll(filepath.Dir(configPath()), 0o755)
	return writeFileAtomic(configPath(), b)
}

func savedDir() string { return readConfig().Dir }

func saveDir(dir string) {
	c := readConfig()
	c.Dir = dir
	writeConfig(c)
}

// findGames looks where Steam and GOG install games.
func findGames() []string {
	var out []string
	seen := map[string]bool{}
	add := func(d string) {
		d = filepath.Clean(d)
		if k := strings.ToLower(d); !seen[k] && isGameDir(d) {
			seen[k] = true
			out = append(out, d)
		}
	}
	if e, err := os.Executable(); err == nil {
		add(filepath.Dir(e))
	}
	libs := map[string]bool{}
	for _, r := range steamRoots() {
		if r == "" {
			continue
		}
		libs[r] = true
		b, _ := os.ReadFile(filepath.Join(r, "steamapps", "libraryfolders.vdf"))
		for _, m := range regexp.MustCompile(`"path"\s+"([^"]+)"`).FindAllSubmatch(b, -1) {
			libs[strings.ReplaceAll(string(m[1]), `\\`, `\`)] = true
		}
	}
	for l := range libs {
		ds, _ := filepath.Glob(filepath.Join(l, "steamapps", "common", "*", "SOLData.baf"))
		for _, d := range ds {
			add(filepath.Dir(d))
		}
		add(filepath.Join(l, "steamapps", "common", "Sudeki"))
	}
	for _, d := range extraDirs() {
		add(d)
	}
	return out
}

// freshIcon tells Windows once for each version to read the icons again. It
// keeps showing the old one when a program file is replaced by a newer one.
func freshIcon() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if id := exe + " " + version; readConfig().Icon != id {
		iconsChanged(exe)
		c := readConfig()
		c.Icon = id
		writeConfig(c)
	}
}

func windowDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "HexamEditor", "window") }

func main() {
	dir := flag.String("game", "", "game folder")
	demo := flag.String("demo", "", "write a small made-up data set to this folder and open it, to try the program without the game")
	port := flag.Int("port", 0, "port to listen on (for testing)")
	noWin := flag.Bool("no-window", false, "print the address instead of opening a window")
	flag.Parse()
	var asked <-chan struct{}
	if !*noWin {
		var first bool
		if asked, first = onlyOne(); !first {
			return
		}
	}
	freshIcon()
	a := &App{}
	if *demo != "" {
		if err := writeDemo(*demo); err != nil {
			alert(err.Error())
			os.Exit(1)
		}
		*dir = *demo
	}
	start := *dir
	if start == "" {
		start = savedDir()
	}
	if start == "" {
		if f := findGames(); len(f) > 0 {
			start = f[0]
		}
	}
	if start != "" {
		if err := a.open(start); err != nil {
			a.openErr = err.Error()
		}
	}
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		alert("Hexam Editor could not start: " + err.Error())
		os.Exit(1)
	}
	k := make([]byte, 24)
	rand.Read(k)
	a.token, a.host = hex.EncodeToString(k), l.Addr().String()
	url := "http://" + a.host + "/?t=" + a.token
	if *noWin {
		fmt.Println(url)
	} else {
		show := func() {
			if err := openWindow(url); err != nil {
				alert("Open this address in a browser:\n" + url)
			}
		}
		show()
		go func() {
			a.stay(20*time.Second, 2*time.Second, asked, show)
			os.Exit(0)
		}()
	}
	s := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := s.Serve(l); err != nil {
		alert(err.Error())
	}
}
