package main

// The .sudekimod format: a small text file that lists changes, readable and
// editable by hand. A mod that also brings pictures or other files is a
// .sudekipack: a zip holding mod.sudekimod and those files.

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	extMod   = ".sudekimod"
	extPack  = ".sudekipack"
	packText = "mod.sudekimod"
	maxAsset = 256 << 20
)

type Op struct {
	Path string // "Group > CStats > HitPoints > Number Value", "12/5854" for texts
	Op   string // = *= += -=
	Val  string
	Was  string
	Note string // a comment or empty line kept as it is; the rest is unused then
	note bool
	line int
}

type Section struct {
	Kind   string // data, text, xml, file, sound, shader, picture, script
	Target string // entry name, or a pattern such as MON_*.sol
	Ops    []*Op
}

type Mod struct {
	ID                                       string
	Name, Author, Version, Description, Link string
	Needs                                    string // a change to the game program that goes with it, see needs()
	Sections                                 []*Section
	Files                                    map[string][]byte
	head                                     []string // comment lines above [mod]
	already                                  bool     // was in the list before
	replaced                                 bool     // took the place of an earlier version
	warn                                     []string // see risks
	poses                                    bool     // see posing
}

func quoteVal(s string, force bool) string {
	plain := s != "" && !force
	for _, r := range s {
		if r < 0x20 || strings.ContainsRune(`"#\ `, r) {
			plain = false
		}
	}
	if plain {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

// takeVal reads a value and returns what follows it.
func takeVal(s string) (val, rest string, err error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, `"`) {
		if i := strings.Index(s, "#"); i >= 0 {
			return strings.TrimSpace(s[:i]), s[i:], nil
		}
		return s, "", nil
	}
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '"':
			return b.String(), strings.TrimSpace(s[i+1:]), nil
		case '\\':
			i++
			if i >= len(s) {
				return "", "", errors.New("text ends in a backslash")
			}
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '"', '\\':
				b.WriteByte(s[i])
			default:
				return "", "", fmt.Errorf("unknown escape \\%c", s[i])
			}
		default:
			b.WriteByte(s[i])
		}
	}
	return "", "", errors.New(`closing " is missing`)
}

var opRe = regexp.MustCompile(`(?:^|[^\\])\s(\*=|\+=|-=|=)(?:\s|$)`)

func parseMod(src string) (*Mod, error) {
	src = strings.TrimPrefix(strings.ReplaceAll(src, "\r\n", "\n"), "\ufeff")
	m := &Mod{Files: map[string][]byte{}}
	var sec *Section
	inMod, seen := false, false
	for i, raw := range strings.Split(strings.TrimRight(src, "\n"), "\n") {
		l := strings.TrimSpace(raw)
		fail := func(f string, a ...any) error { return fmt.Errorf("line %d: %s", i+1, fmt.Sprintf(f, a...)) }
		if l == "" || strings.HasPrefix(l, "#") {
			if sec != nil {
				if l != "" {
					sec.Ops = append(sec.Ops, &Op{Note: l, note: true})
				}
			} else if !seen && l != "" {
				m.head = append(m.head, l)
			}
			continue
		}
		if strings.HasPrefix(l, "[") {
			if !strings.HasSuffix(l, "]") {
				return nil, fail("section heading without ]")
			}
			in := strings.TrimSpace(l[1 : len(l)-1])
			if strings.EqualFold(in, "mod") {
				inMod, seen, sec = true, true, nil
				continue
			}
			k, t, ok := strings.Cut(in, " ")
			k, t = strings.ToLower(k), strings.TrimSpace(t)
			if !ok || t == "" || (k != "data" && k != "text" && k != "file" && k != "sound" && k != "shader" && k != "script" && k != "picture" && k != "xml" && k != "model" && k != "animation") {
				return nil, fail("unknown section [%s]; use [mod], [data NAME], [text NAME], [file NAME], [sound NAME], [shader NAME], [picture NAME], [script NAME], [xml NAME], [model NAME] or [animation NAME]", in)
			}
			if !seen {
				return nil, fail("the file must start with a [mod] section")
			}
			inMod = false
			sec = &Section{Kind: k, Target: t}
			m.Sections = append(m.Sections, sec)
			continue
		}
		loc := opRe.FindStringSubmatchIndex(" " + l)
		if loc == nil {
			return nil, fail("expected NAME = VALUE")
		}
		key, op, tail := strings.TrimSpace((" " + l)[:loc[2]]), (" " + l)[loc[2]:loc[3]], (" " + l)[loc[3]:]
		val, rest, err := takeVal(tail)
		if err != nil {
			return nil, fail("%v", err)
		}
		if rest != "" && !strings.HasPrefix(rest, "#") {
			return nil, fail("unexpected %q after the value", rest)
		}
		if key == "" {
			return nil, fail("the name before %s is missing", op)
		}
		if inMod {
			switch strings.ToLower(key) {
			case "name":
				m.Name = val
			case "id":
				m.ID = val
			case "author":
				m.Author = val
			case "version":
				m.Version = val
			case "description":
				m.Description = val
			case "link":
				m.Link = val
			case "needs":
				m.Needs = strings.ToLower(val)
			}
			continue
		}
		if sec == nil {
			return nil, fail("the file must start with a [mod] section")
		}
		o := &Op{Path: key, Op: op, Val: val, line: i + 1}
		if c := strings.TrimSpace(strings.TrimPrefix(rest, "#")); strings.HasPrefix(c, "was ") {
			if w, _, err := takeVal(c[4:]); err == nil {
				o.Was = w
			}
		}
		if oneFile(sec.Kind) && (key != "from" || op != "=") {
			return nil, fail("a [%s] section takes one line: from = path/in/the/pack", sec.Kind)
		}
		if sec.Kind == "model" {
			if err := modelOp(key, op); err != nil {
				return nil, fail("%v", err)
			}
		}
		if sec.Kind == "animation" {
			if _, err := parseMotionLine(key, op, val); err != nil {
				return nil, fail("%v", err)
			}
		}
		if sec.Kind == "text" && op != "=" {
			return nil, fail("texts can only be set with =")
		}
		if sec.Kind == "sound" {
			if _, err := waveNo(key); err != nil || op != "=" {
				return nil, fail("a line in a [sound] section is: number and name = path/in/the/pack.wav")
			}
		}
		sec.Ops = append(sec.Ops, o)
	}
	if !seen {
		return nil, errors.New("this is not a Sudeki mod file: it has no [mod] section")
	}
	if m.Name == "" {
		return nil, errors.New("the [mod] section needs a name")
	}
	if m.ID == "" || slug(m.ID) != m.ID {
		m.ID = slug(m.Name)
	}
	return m, nil
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 60 {
		out = strings.Trim(out[:60], "-")
	}
	if out == "" {
		out = "mod"
	}
	switch out { // names Windows reserves
	case "con", "prn", "aux", "nul":
		out += "-mod"
	}
	return out
}

func (m *Mod) text() string {
	var b strings.Builder
	head := m.head
	if len(head) == 0 {
		head = []string{"# Sudeki mod. Open it with Hexam Editor."}
	}
	if len(head) == 1 && head[0] == "# Sudeki mod. Open it with Sudeki Forge." {
		head = []string{"# Sudeki mod. Open it with Hexam Editor."}
	}
	for _, h := range head {
		b.WriteString(h + "\n")
	}
	b.WriteString("[mod]\n")
	for _, kv := range [][2]string{{"name", m.Name}, {"id", m.ID}, {"author", m.Author}, {"version", m.Version}, {"description", m.Description}, {"link", m.Link}, {"needs", m.Needs}} {
		if kv[1] != "" {
			fmt.Fprintf(&b, "%s = %s\n", kv[0], quoteVal(kv[1], false))
		}
	}
	for _, s := range m.Sections {
		if len(s.Ops) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n[%s %s]\n", s.Kind, s.Target)
		for _, o := range s.Ops {
			if o.note {
				b.WriteString(o.Note + "\n")
				continue
			}
			fmt.Fprintf(&b, "%s %s %s", o.Path, o.Op, quoteVal(o.Val, s.Kind == "text"))
			if o.Was != "" {
				fmt.Fprintf(&b, "   # was %s", quoteVal(o.Was, s.Kind == "text"))
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// section returns the section for an exact target, making it if asked to.
func (m *Mod) section(kind, target string, create bool) *Section {
	for _, s := range m.Sections {
		if s.Kind == kind && strings.EqualFold(s.Target, target) {
			return s
		}
	}
	if !create {
		return nil
	}
	s := &Section{Kind: kind, Target: target}
	m.Sections = append(m.Sections, s)
	return s
}

// put records a change; the same value as the original removes it.
func (m *Mod) put(kind, target, p, val, was string) {
	s := m.section(kind, target, true)
	for i, o := range s.Ops {
		if !o.note && o.Path == p {
			s.Ops = append(s.Ops[:i], s.Ops[i+1:]...)
			break
		}
	}
	if val != was {
		s.Ops = append(s.Ops, &Op{Path: p, Op: "=", Val: val, Was: was})
	}
	m.prune()
}

func (m *Mod) drop(kind, target, p string) {
	gone := ""
	if s := m.section(kind, target, false); s != nil {
		same := func(o *Op) bool { return o.Path == p || oneFile(kind) }
		if kind == "sound" { // only the number counts, the name is for people
			n, _ := waveNo(p)
			same = func(o *Op) bool { k, err := waveNo(o.Path); return err == nil && k == n }
		}
		for i, o := range s.Ops {
			if !o.note && same(o) {
				if s.brings(o) {
					gone = o.Val
				}
				s.Ops = append(s.Ops[:i], s.Ops[i+1:]...)
				break
			}
		}
	}
	m.prune()
	for _, s := range m.Sections { // one file can serve several lines
		for _, o := range s.Ops {
			if s.brings(o) && o.Val == gone {
				return
			}
		}
	}
	delete(m.Files, gone)
}

// brings tells whether a line of a section names a file in the pack.
func (s *Section) brings(o *Op) bool {
	return !o.note && (s.Kind == "sound" || oneFile(s.Kind) || s.Kind == "model" && o.Path == "from" ||
		s.Kind == "animation" && strings.HasSuffix(strings.ReplaceAll(o.Path, " ", ""), ">from"))
}

// oneFile tells whether a section is one file of the pack as a whole.
func oneFile(kind string) bool {
	return kind == "file" || kind == "shader" || kind == "script" || kind == "picture"
}

func (m *Mod) prune() {
	var keep []*Section
	for _, s := range m.Sections {
		if len(s.Ops) > 0 {
			keep = append(keep, s)
		}
	}
	m.Sections = keep
}

func (m *Mod) changes() int {
	n := 0
	for _, s := range m.Sections {
		for _, o := range s.Ops {
			if !o.note {
				n++
			}
		}
	}
	return n
}

func (m *Mod) encode() (data []byte, ext string, err error) {
	if len(m.Files) == 0 {
		return []byte(m.text()), extMod, nil
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(n string, d []byte) {
		if err == nil {
			var w io.Writer
			if w, err = z.Create(n); err == nil {
				_, err = w.Write(d)
			}
		}
	}
	add(packText, []byte(m.text()))
	var names []string
	for n := range m.Files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		add(n, m.Files[n])
	}
	if err == nil {
		err = z.Close()
	}
	return b.Bytes(), extPack, err
}

func decodeMod(data []byte) (*Mod, error) {
	if !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		if bytes.IndexByte(data, 0) >= 0 {
			return nil, errors.New("this is not a Sudeki mod file")
		}
		return parseMod(string(data))
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	var text *zip.File
	for _, f := range z.File {
		if path.Base(f.Name) == packText && (text == nil || len(f.Name) < len(text.Name)) {
			text = f
		}
	}
	if text == nil {
		return nil, fmt.Errorf("this zip is not a Sudeki pack: it has no %s", packText)
	}
	read := func(f *zip.File, limit int64) ([]byte, error) {
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		d, err := io.ReadAll(io.LimitReader(r, limit+1))
		if err == nil && int64(len(d)) > limit {
			err = fmt.Errorf("%s is too large", f.Name)
		}
		return d, err
	}
	src, err := read(text, 32<<20)
	if err != nil {
		return nil, err
	}
	m, err := parseMod(string(src))
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, s := range m.Sections {
		for _, o := range s.Ops {
			if s.brings(o) {
				want[o.Val] = true
			}
		}
	}
	root := path.Dir(text.Name)
	var total int64
	for _, f := range z.File { // only files the mod refers to; never written to disk by name
		n := f.Name
		if root != "." {
			n = strings.TrimPrefix(n, root+"/")
		}
		if !want[n] {
			continue
		}
		d, err := read(f, maxAsset)
		if err != nil {
			return nil, err
		}
		if total += int64(len(d)); total > 1<<30 {
			return nil, errors.New("the pack is too large")
		}
		m.Files[n] = d
	}
	for n := range want {
		if m.Files[n] == nil {
			return nil, fmt.Errorf("the pack does not contain %s", n)
		}
	}
	return m, nil
}

func loadMod(p string) (*Mod, error) {
	d, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	m, err := decodeMod(d)
	if err != nil {
		return nil, err
	}
	m.ID = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	return m, nil
}

func writeFileAtomic(p string, d []byte) error {
	t := p + ".tmp"
	if err := os.WriteFile(t, d, 0o644); err != nil {
		return err
	}
	if err := os.Rename(t, p); err != nil {
		os.Remove(t)
		return err
	}
	return nil
}

func (m *Mod) save(dir string) error {
	d, ext, err := m.encode()
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(dir, m.ID+ext), d); err != nil {
		return err
	}
	other := extMod
	if ext == extMod {
		other = extPack
	}
	os.Remove(filepath.Join(dir, m.ID+other))
	return nil
}
