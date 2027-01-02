package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func regString(root syscall.Handle, key, val string) string {
	k, err := syscall.UTF16PtrFromString(key)
	if err != nil {
		return ""
	}
	v, _ := syscall.UTF16PtrFromString(val)
	for _, view := range []uint32{0x200, 0x100} { // 32- and 64-bit registry
		var h syscall.Handle
		if syscall.RegOpenKeyEx(root, k, 0, syscall.KEY_READ|view, &h) != nil {
			continue
		}
		var typ uint32
		buf := make([]uint16, 2048)
		n := uint32(len(buf) * 2)
		err := syscall.RegQueryValueEx(h, v, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n)
		syscall.RegCloseKey(h)
		if err == nil && (typ == syscall.REG_SZ || typ == syscall.REG_EXPAND_SZ) {
			return syscall.UTF16ToString(buf)
		}
	}
	return ""
}

func steamRoots() []string {
	return []string{
		regString(syscall.HKEY_CURRENT_USER, `Software\Valve\Steam`, "SteamPath"),
		regString(syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Steam"),
	}
}

func extraDirs() []string {
	out := installed()
	for d := 'C'; d <= 'H'; d++ {
		r := string(d) + `:\`
		out = append(out, r+`GOG Games\Sudeki`, r+`Program Files (x86)\GOG Galaxy\Games\Sudeki`, r+`Program Files\GOG Galaxy\Games\Sudeki`, r+`Games\Sudeki`, r+`Sudeki`)
		for _, p := range []string{`Program Files (x86)\`, `Program Files\`} {
			for _, n := range []string{`Sudeki`, `Climax\Sudeki`, `Zuxxez\Sudeki`, `Zuxxez Entertainment\Sudeki`, `TopWare\Sudeki`, `Microsoft Games\Sudeki`} {
				out = append(out, r+p+n)
			}
		}
	}
	return out
}

func drives() []string {
	var out []string
	for d := 'A'; d <= 'Z'; d++ {
		if r := string(d) + `:\`; exists(r) {
			out = append(out, r)
		}
	}
	return out
}

func openWindow(url string) error {
	data := windowDir()
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
		for _, p := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			if e := filepath.Join(base, p); base != "" && exists(e) {
				return exec.Command(e, "--app="+url, "--user-data-dir="+data, "--window-size=1440,920", "--no-first-run", "--no-default-browser-check").Start()
			}
		}
	}
	return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func showFolder(p string) error { return exec.Command("explorer", p).Start() }

func alert(msg string) {
	t, _ := syscall.UTF16PtrFromString("Hexam Editor")
	m, _ := syscall.UTF16PtrFromString(msg)
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
}

// shadowCopies finds files Windows diverted for old programs that were not
// allowed to write to the game folder.
func shadowCopies(dir string) []string {
	vol := filepath.VolumeName(dir)
	var out []string
	for _, n := range []string{"SOLData.baf", "Fonts.baf", "Sudeki.exe"} {
		if p := filepath.Join(os.Getenv("LOCALAPPDATA"), "VirtualStore", strings.TrimPrefix(dir, vol), n); exists(p) {
			out = append(out, p)
		}
	}
	return out
}

func runningGames() []running {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	query := syscall.NewLazyDLL("kernel32.dll").NewProc("QueryFullProcessImageNameW")
	var out []running
	e := syscall.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if !strings.EqualFold(syscall.UTF16ToString(e.ExeFile[:]), "Sudeki.exe") {
			continue
		}
		h, err := syscall.OpenProcess(0x1000, false, e.ProcessID) // PROCESS_QUERY_LIMITED_INFORMATION
		if err != nil {
			continue
		}
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if ok, _, _ := query.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); ok != 0 {
			r := running{path: syscall.UTF16ToString(buf)}
			var c, x, k, u syscall.Filetime
			if syscall.GetProcessTimes(h, &c, &x, &k, &u) == nil {
				r.start = time.Unix(0, c.Nanoseconds())
			}
			out = append(out, r)
		}
		syscall.CloseHandle(h)
	}
	return out
}

func iconsChanged(exe string) {
	f := syscall.NewLazyDLL("shell32.dll").NewProc("SHChangeNotify")
	if f.Find() != nil {
		return
	}
	if p, err := syscall.UTF16PtrFromString(exe); err == nil {
		f.Call(0x00002000, 0x0005, uintptr(unsafe.Pointer(p)), 0) // SHCNE_UPDATEITEM, SHCNF_PATHW
	}
	f.Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED: all icons
}

// installed asks the lists that installers keep, for the disc and GOG.
func installed() []string {
	var out []string
	for _, l := range []struct {
		key, name string
		dirs      []string
	}{
		{`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, "DisplayName", []string{"InstallLocation", "InstallSource", "UninstallString"}},
		{`SOFTWARE\GOG.com\Games`, "gameName", []string{"path"}},
	} {
		for _, root := range []syscall.Handle{syscall.HKEY_LOCAL_MACHINE, syscall.HKEY_CURRENT_USER} {
			for _, sub := range regKeys(root, l.key) {
				k := l.key + `\` + sub
				if !strings.Contains(strings.ToLower(regString(root, k, l.name)), "sudeki") {
					continue
				}
				for _, v := range l.dirs {
					d := regString(root, k, v)
					if v == "UninstallString" {
						d = strings.TrimPrefix(d, `"`)
						if i := strings.Index(d, `"`); i >= 0 {
							d = d[:i]
						}
						d = filepath.Dir(d)
					}
					if d = strings.Trim(d, `" `); d != "" && d != "." {
						out = append(out, d)
					}
				}
			}
		}
	}
	return out
}

func regKeys(root syscall.Handle, key string) []string {
	k, err := syscall.UTF16PtrFromString(key)
	if err != nil {
		return nil
	}
	var out []string
	for _, view := range []uint32{0x200, 0x100} {
		var h syscall.Handle
		if syscall.RegOpenKeyEx(root, k, 0, syscall.KEY_READ|view, &h) != nil {
			continue
		}
		for i := uint32(0); i < 5000; i++ {
			buf := make([]uint16, 256)
			n := uint32(len(buf))
			if syscall.RegEnumKeyEx(h, i, &buf[0], &n, nil, nil, nil, nil) != nil {
				break
			}
			out = append(out, syscall.UTF16ToString(buf))
		}
		syscall.RegCloseKey(h)
	}
	return out
}

// onlyOne tells whether this is the only editor running. Two would write over
// each other's list of mods. If there is one already, its window comes to the
// front, or that editor is asked to open it again, as it stays a little while
// after its window has closed. Another build of the editor is another matter: it
// must not stand in for this one, so this one waits until that is gone.
func onlyOne() (<-chan struct{}, bool) {
	k, u := syscall.NewLazyDLL("kernel32.dll"), syscall.NewLazyDLL("user32.dll")
	str := func(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
	class, title, name := str("Chrome_WidgetWin_1"), str("Hexam Editor"), str("HexamEditor-"+buildName())
	h, _, err := k.NewProc("CreateEventW").Call(0, 0, 0, uintptr(unsafe.Pointer(name)))
	there := h == 0 || err == syscall.ERROR_ALREADY_EXISTS
	any := str("HexamEditor-1.1") // all builds since 1.1 have this one, whatever their version, and those of 1.1 no other
	others := func() bool {
		o, _, _ := k.NewProc("OpenEventW").Call(0x100000, 0, uintptr(unsafe.Pointer(any)))
		if o != 0 {
			syscall.CloseHandle(syscall.Handle(o))
		}
		return o != 0
	}
	window, _, _ := u.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
	switch {
	case there && window != 0:
		if min, _, _ := u.NewProc("IsIconic").Call(window); min != 0 {
			u.NewProc("ShowWindow").Call(window, 9)
		}
		u.NewProc("SetForegroundWindow").Call(window)
		return nil, false
	case there && h != 0:
		k.NewProc("SetEvent").Call(h)
		return nil, false
	case window != 0: // of another version
		alert("Another version of Hexam Editor is still open. Close its window, then start this one again.")
		return nil, false
	}
	for end := time.Now().Add(time.Minute); others(); time.Sleep(300 * time.Millisecond) { // its window is closed, and it ends soon
		if time.Now().After(end) {
			alert("Another version of Hexam Editor is still running. End \"Hexam Editor\" in the Task Manager, then start this one again.")
			return nil, false
		}
	}
	asked := make(chan struct{}, 1)
	all, _, _ := k.NewProc("CreateEventW").Call(0, 0, 0, uintptr(unsafe.Pointer(any)))
	for _, h := range []uintptr{h, all} {
		if h == 0 {
			continue
		}
		go func() {
			for {
				if r, _ := syscall.WaitForSingleObject(syscall.Handle(h), syscall.INFINITE); r != 0 {
					return
				}
				select {
				case asked <- struct{}{}:
				default:
				}
			}
		}()
	}
	return asked, true
}
