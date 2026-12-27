package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ------------------------------------------------------------ XML files
//
// The archives hold XML files, for maps of the menus, layouts and tests, and the
// launcher has some beside the game. A mod keeps what it changes in them as
// single values:
//
//	[xml SMAP_Void.xml]
//	UI_MAP > SECTOR_MAP#3 > @scale = 2.5
//
// The rest of the file stays as it is, to the byte.

const looseDir = "LauncherData"

type xmlSpot struct {
	path string
	a, b int  // where the value is in src
	attr byte // the quote around it, or 0 for text between tags
}

type xmlDoc struct {
	src   string // as UTF-8
	pack  func(string) []byte
	spots []xmlSpot
	by    map[string]int
	set   map[int]string // new values
}

// readXML takes a file apart. When its text is no XML the document has no values.
func readXML(b []byte) (*xmlDoc, error) {
	d := &xmlDoc{set: map[int]string{}, by: map[string]int{}}
	d.src, d.pack = decodeText(b)
	var err error
	if d.spots, err = xmlSpots(d.src); err != nil {
		return d, err
	}
	for i, s := range d.spots {
		d.by[s.path] = i
	}
	return d, nil
}

func (d *xmlDoc) value(i int) string {
	if v, ok := d.set[i]; ok {
		return v
	}
	return unescapeXML(d.src[d.spots[i].a:d.spots[i].b])
}

func (d *xmlDoc) text() string {
	var b strings.Builder
	at := 0
	for i, s := range d.spots {
		v, ok := d.set[i]
		if !ok {
			continue
		}
		b.WriteString(d.src[at:s.a])
		b.WriteString(escapeXML(v, s.attr))
		at = s.b
	}
	b.WriteString(d.src[at:])
	return b.String()
}

func (d *xmlDoc) build() []byte { return d.pack(d.text()) }

// decodeText reads UTF-8, UTF-16 and the Windows alphabet, and says how to
// write it the same way again.
func decodeText(b []byte) (string, func(string) []byte) {
	for _, u := range []struct {
		bom   string
		order binary.ByteOrder
	}{{"\xff\xfe", binary.LittleEndian}, {"\xfe\xff", binary.BigEndian}} {
		if strings.HasPrefix(string(b), u.bom) && len(b)%2 == 0 {
			w := make([]uint16, len(b)/2-1)
			for i := range w {
				w[i] = u.order.Uint16(b[2*i+2:])
			}
			return string(utf16.Decode(w)), func(s string) []byte {
				out := []byte(u.bom)
				for _, c := range utf16.Encode([]rune(s)) {
					out = append(out, 0, 0)
					u.order.PutUint16(out[len(out)-2:], c)
				}
				return out
			}
		}
	}
	const mark = "\ufeff"
	if s := string(b); utf8.ValidString(s) {
		if strings.HasPrefix(s, mark) {
			return s[len(mark):], func(s string) []byte { return []byte(mark + s) }
		}
		if strings.IndexFunc(s, func(r rune) bool { return r > 0x7e }) >= 0 || strings.Contains(strings.ToLower(s[:min(len(s), 100)]), "utf-8") {
			return s, func(s string) []byte { return []byte(s) }
		}
	}
	out := make([]rune, len(b))
	for i, c := range b {
		if out[i] = rune(c); c >= 0x80 && c < 0xa0 {
			out[i] = windows1252[c-0x80]
		}
	}
	return string(out), func(s string) []byte {
		var b []byte
		for _, r := range s {
			i := slices.Index(windows1252, r)
			switch {
			case r < 0x80 || r >= 0xa0 && r < 0x100:
				b = append(b, byte(r))
			case i >= 0:
				b = append(b, byte(0x80+i))
			default:
				b = fmt.Appendf(b, "&#%d;", r)
			}
		}
		return b
	}
}

var windows1252 = []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")

var xmlEntity = regexp.MustCompile(`&(#[0-9]+|#x[0-9a-fA-F]+|amp|lt|gt|quot|apos);`)

func unescapeXML(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return xmlEntity.ReplaceAllStringFunc(s, func(e string) string {
		e = e[1 : len(e)-1]
		switch e {
		case "amp":
			return "&"
		case "lt":
			return "<"
		case "gt":
			return ">"
		case "quot":
			return `"`
		case "apos":
			return "'"
		}
		n, err := strconv.ParseUint(strings.TrimPrefix(e[1:], "x"), map[bool]int{true: 16, false: 10}[e[1] == 'x'], 32)
		if err != nil || n > utf8.MaxRune || n == 0 {
			return "&" + e + ";"
		}
		return string(rune(n))
	})
}

func escapeXML(s string, quote byte) string {
	r := []string{"&", "&amp;", "<", "&lt;", ">", "&gt;"}
	switch quote {
	case '"':
		r = append(r, `"`, "&quot;")
	case '\'':
		r = append(r, "'", "&apos;")
	}
	return strings.NewReplacer(r...).Replace(s)
}

type xmlTag struct {
	name  string
	line  int
	kids  []*xmlTag
	attrs []xmlSpot // path is only the name here
	texts []xmlSpot
}

// xmlSpots finds every value and gives it a path of its own. Tags with the same
// name are told apart by an id or a name where they have one, else they are counted.
func xmlSpots(s string) ([]xmlSpot, error) {
	root := &xmlTag{}
	open := []*xmlTag{root}
	line, seen := 1, 0
	at := func(i int) int { // the line of a place; places only go up
		if i > seen {
			line += strings.Count(s[seen:i], "\n")
			seen = i
		}
		return line
	}
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }
	name := func(i int) int {
		for i < len(s) && !space(s[i]) && !strings.ContainsRune("=/><\"'&?!\x00", rune(s[i])) {
			i++
		}
		return i
	}
	amps := func(a, b int) error {
		for i := a; i < b; i++ {
			if s[i] == '&' {
				if m := xmlEntity.FindStringIndex(s[i:min(b, i+12)]); m == nil || m[0] != 0 {
					return fmt.Errorf("line %d: write & as &amp;", at(i))
				}
			}
		}
		return nil
	}
	end := len(strings.TrimRight(s, "\x00")) // files in the archives can end in zeros
	for i := 0; i < end; {
		top := open[len(open)-1]
		if s[i] != '<' {
			j := strings.IndexByte(s[i:end], '<')
			if j < 0 {
				j = end - i
			}
			t := strings.TrimSpace(s[i : i+j])
			if t != "" {
				a := i + strings.Index(s[i:i+j], t)
				if len(open) == 1 {
					return nil, fmt.Errorf("line %d: text outside of all tags", at(a))
				}
				if err := amps(a, a+len(t)); err != nil {
					return nil, err
				}
				top.texts = append(top.texts, xmlSpot{a: a, b: a + len(t)})
			}
			i += j
			continue
		}
		skip := func(from, to, what string) (bool, error) {
			if !strings.HasPrefix(s[i:end], from) {
				return false, nil
			}
			j := strings.Index(s[i+len(from):end], to)
			if j < 0 {
				return true, fmt.Errorf("line %d: this %s has no end, %s is missing", at(i), what, to)
			}
			i += len(from) + j + len(to)
			return true, nil
		}
		done := false
		for _, k := range [][3]string{{"<!--", "-->", "remark"}, {"<![CDATA[", "]]>", "block"}, {"<?", "?>", "instruction"}, {"<!", ">", "declaration"}} {
			ok, err := skip(k[0], k[1], k[2])
			if err != nil {
				return nil, err
			}
			if done = ok; ok {
				break
			}
		}
		if done {
			continue
		}
		from := i
		if strings.HasPrefix(s[i:end], "</") {
			j := name(i + 2)
			n := s[i+2 : j]
			for j < end && space(s[j]) {
				j++
			}
			if j >= end || s[j] != '>' {
				return nil, fmt.Errorf("line %d: </%s has no >", at(from), n)
			}
			if len(open) == 1 {
				return nil, fmt.Errorf("line %d: </%s> closes nothing", at(from), n)
			}
			if n != top.name {
				return nil, fmt.Errorf("line %d: </%s> is here, but <%s> of line %d is still open", at(from), n, top.name, top.line)
			}
			open = open[:len(open)-1]
			i = j + 1
			continue
		}
		j := name(i + 1)
		t := &xmlTag{name: s[i+1 : j], line: at(i)}
		if t.name == "" {
			return nil, fmt.Errorf("line %d: a tag needs a name after <. Write a < in a text as &lt;", at(i))
		}
		for i = j; ; {
			for i < end && space(s[i]) {
				i++
			}
			if i >= end || s[i] == '<' {
				return nil, fmt.Errorf("line %d: <%s has no >", t.line, t.name)
			}
			if s[i] == '>' {
				i++
				open = append(open, t)
				break
			}
			if strings.HasPrefix(s[i:end], "/>") {
				i += 2
				break
			}
			j = name(i)
			n := s[i:j]
			if n == "" {
				return nil, fmt.Errorf("line %d: %q does not belong in <%s>", at(i), s[i:i+1], t.name)
			}
			for j < end && space(s[j]) {
				j++
			}
			if j >= end || s[j] != '=' {
				return nil, fmt.Errorf("line %d: %s in <%s> has no value", at(i), n, t.name)
			}
			for j++; j < end && space(s[j]); j++ {
			}
			if j >= end || s[j] != '"' && s[j] != '\'' {
				return nil, fmt.Errorf("line %d: the value of %s must be in quotes", at(i), n)
			}
			k := strings.IndexByte(s[j+1:end], s[j])
			if k < 0 || strings.IndexByte(s[j+1:j+1+k], '<') >= 0 {
				return nil, fmt.Errorf("line %d: the value of %s has no closing quote", at(i), n)
			}
			for _, x := range t.attrs {
				if x.path == n {
					return nil, fmt.Errorf("line %d: <%s> has %s twice", at(i), t.name, n)
				}
			}
			if err := amps(j+1, j+1+k); err != nil {
				return nil, err
			}
			t.attrs = append(t.attrs, xmlSpot{path: n, a: j + 1, b: j + 1 + k, attr: s[j]})
			i = j + k + 2
		}
		top.kids = append(top.kids, t)
	}
	if len(open) > 1 {
		t := open[len(open)-1]
		return nil, fmt.Errorf("line %d: <%s> is never closed", t.line, t.name)
	}
	if len(root.kids) == 0 {
		return nil, errors.New("there are no tags in it")
	}
	var out []xmlSpot
	var walk func(t *xmlTag, at string)
	walk = func(t *xmlTag, at string) {
		for _, x := range t.attrs {
			x.path = at + "@" + x.path
			out = append(out, x)
		}
		for i, x := range t.texts {
			if x.path = at + "text()"; i > 0 {
				x.path += "#" + strconv.Itoa(i+1)
			}
			out = append(out, x)
		}
		names := tagNames(s, t.kids)
		for i, k := range t.kids {
			walk(k, at+names[i]+pathSep)
		}
	}
	walk(root, "")
	sort.SliceStable(out, func(i, j int) bool { return out[i].a < out[j].a })
	return out, nil
}

var plainKey = regexp.MustCompile(`^[\w.:/-]([\w.:/ -]{0,58}[\w.:/-])?$`)

func tagNames(s string, ts []*xmlTag) []string {
	keys := []string{"id", "name", "enum", "stringId", "filename"}
	key := func(t *xmlTag, a string) string {
		for _, x := range t.attrs {
			if x.path == a {
				return s[x.a:x.b]
			}
		}
		return ""
	}
	often, count, used := map[string]int{}, map[string]int{}, map[string]bool{}
	for _, t := range ts {
		for _, a := range keys {
			often[t.name+"\x00"+a+"\x00"+key(t, a)]++
		}
	}
	out := make([]string, len(ts))
	for i, t := range ts {
		count[t.name]++
		for _, a := range keys {
			v := key(t, a)
			if n := t.name + "[" + v + "]"; plainKey.MatchString(v) && often[t.name+"\x00"+a+"\x00"+v] == 1 && !used[n] {
				out[i], used[n] = n, true
				break
			}
		}
		if out[i] == "" {
			if out[i] = t.name; count[t.name] > 1 {
				out[i] += "#" + strconv.Itoa(count[t.name])
			}
		}
	}
	return out
}

// find gives the values a path means. * stands for one step or a part of its
// name, ** for any number of steps.
func (d *xmlDoc) find(path string) []int {
	if i, ok := d.by[path]; ok {
		return []int{i}
	}
	if !strings.Contains(path, "*") {
		return nil
	}
	x := "^"
	steps := strings.Split(path, pathSep)
	for i, p := range steps {
		switch {
		case p == "**" && i < len(steps)-1:
			x += "(?:.* > )?"
			continue
		case p == "**":
			x += ".*"
		default:
			x += strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, "(?:[^>]*)")
		}
		if i < len(steps)-1 {
			x += pathSep
		}
	}
	re, err := regexp.Compile(x + "$")
	if err != nil {
		return nil
	}
	var out []int
	for i, s := range d.spots {
		if re.MatchString(s.path) {
			out = append(out, i)
		}
	}
	return out
}

// change works out a new value. Numbers keep as many places as they had.
func changeXML(old, op, val string) (string, error) {
	if op == "=" {
		return val, nil
	}
	a, err := strconv.ParseFloat(strings.TrimSpace(old), 64)
	if err != nil {
		return "", fmt.Errorf("%q is not a number, so %s does not work", old, op)
	}
	b, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
	if err != nil {
		return "", fmt.Errorf("%q is not a number", val)
	}
	switch op {
	case "*=":
		a *= b
	case "+=":
		a += b
	case "-=":
		a -= b
	}
	_, frac, dot := strings.Cut(strings.TrimSpace(old), ".")
	if !dot {
		return strconv.FormatFloat(a, 'f', 0, 64), nil
	}
	return strconv.FormatFloat(a, 'f', len(frac), 64), nil
}

// diffXML writes the difference of two files as single values. It does so only
// when nothing else differs, such as another tag or a remark.
func diffXML(m *Mod, name string, o, d []byte) bool {
	if o == nil || !isXML(name) {
		return false
	}
	a, err1 := readXML(o)
	b, err2 := readXML(d)
	if err1 != nil || err2 != nil || len(a.spots) != len(b.spots) {
		return false
	}
	rest := func(x *xmlDoc) string {
		var s strings.Builder
		at := 0
		for _, p := range x.spots {
			s.WriteString(x.src[at:p.a] + "\x01")
			at = p.b
		}
		return strings.ReplaceAll(s.String()+x.src[at:], "\r\n", "\n")
	}
	if rest(a) != rest(b) {
		return false
	}
	var ops []*Op
	for i := range a.spots {
		v, w := a.value(i), b.value(i)
		if strings.ReplaceAll(v, "\r\n", "\n") == strings.ReplaceAll(w, "\r\n", "\n") {
			continue
		}
		if a.spots[i].attr == 0 && strings.TrimSpace(w) != w || a.by[a.spots[i].path] != i || strings.Contains(a.spots[i].path, "*") {
			return false
		}
		ops = append(ops, &Op{Path: a.spots[i].path, Op: "=", Val: w, Was: v})
	}
	if len(ops) > 0 {
		m.section("xml", name, true).Ops = ops
	}
	return len(ops) > 0
}

func isXML(name string) bool { return strings.EqualFold(filepath.Ext(name), ".xml") }

// ---------------------------------------------- files beside the archives

// findLoose lists the XML files of the launcher. They get a number like the
// files of the archives, made from their path.
func (g *Game) findLoose() {
	g.loose = map[uint32]string{}
	top := findFold(g.Dir, looseDir)
	filepath.WalkDir(top, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !isXML(p) {
			return nil
		}
		rel, err := filepath.Rel(top, p)
		n := looseDir + "/" + filepath.ToSlash(rel)
		h, bad := entryHash(n)
		if err != nil || bad != nil || g.sol.Has(h) || g.fonts.Has(h) || g.loose[h] != "" {
			return nil
		}
		g.loose[h], g.names[h] = n, n
		return nil
	})
}

func isLoose(name string) bool {
	return len(name) > len(looseDir) && strings.EqualFold(name[:len(looseDir)+1], looseDir+"/")
}

func (g *Game) looseEntry(n string) ([]byte, error) {
	p, err := g.original(n)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func (g *Game) looseWritten() (out []string) {
	for n := range g.st.Written {
		if isLoose(n) && isXML(n) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return
}

// installLoose writes the changed files of the launcher and brings the others back.
func (g *Game) installLoose(out map[uint32][]byte) error {
	want := map[string][]byte{}
	for h, d := range out {
		if n := g.loose[h]; n != "" {
			want[n] = d
		}
	}
	for _, n := range g.looseWritten() {
		if want[n] != nil {
			continue
		}
		if !exists(g.file(n)) {
			delete(g.st.Written, n)
			continue
		}
		if err := g.restore(n); err != nil {
			return err
		}
		os.Remove(g.backup(n))
		delete(g.st.Orig, n)
	}
	for n, d := range want {
		if err := os.MkdirAll(filepath.Dir(g.backup(n)), 0o755); err != nil {
			return err
		}
		if err := g.install(n, func(_, tmp string) error { return os.WriteFile(tmp, d, 0o644) }); err != nil {
			return err
		}
	}
	return nil
}

// ------------------------------------------------------------ the editor

func (a *App) xmlView(name string) (any, error) {
	h, err := entryHash(name)
	if err != nil {
		return nil, err
	}
	o, err := a.g.entry(h)
	if err != nil {
		return nil, err
	}
	show := func(b []byte) string {
		s, _ := decodeText(b)
		return strings.ReplaceAll(strings.TrimRight(s, "\x00"), "\r\n", "\n")
	}
	v := obj{"name": a.g.nameOf(h), "original": show(o), "src": show(o), "mine": false, "launcher": a.g.loose[h] != ""}
	if d := a.over[h]; d != nil {
		v["src"], v["mine"] = show(d), true
	}
	if m := a.others().mods(h); m != nil {
		v["mods"] = m
	}
	if _, err := readXML(o); err != nil {
		v["odd"] = err.Error()
	}
	if a.edit != nil {
		if s := a.edit.section("xml", name, false); s != nil {
			n := 0
			for _, o := range s.Ops {
				if !o.note {
					n++
				}
			}
			v["values"] = n
		}
		v["whole"] = a.edit.section("file", name, false) != nil
	}
	return v, nil
}

// takeXML brings a text from the window into the form of the original file.
func (a *App) takeXML(name, src string) (h uint32, orig, now []byte, err error) {
	if h, err = entryHash(name); err != nil {
		return
	}
	if orig, err = a.g.entry(h); err != nil {
		return
	}
	s, pack := decodeText(orig)
	src = strings.ReplaceAll(src, "\r\n", "\n")
	if _, bad := xmlSpots(src); bad != nil {
		if _, odd := xmlSpots(s); odd == nil { // else the game takes what is no proper XML
			return h, nil, nil, bad
		}
	}
	if strings.Contains(s, "\r\n") {
		src = strings.ReplaceAll(src, "\n", "\r\n")
	}
	src += s[len(strings.TrimRight(s, "\x00")):]
	now = pack(src)
	if a.g.loose[h] != "" {
		if err = launcherSafe(orig, now); err != nil {
			return h, nil, nil, err
		}
	}
	return h, orig, now, nil
}

func (a *App) putXML(name, src string) (any, error) {
	if a.edit == nil {
		return nil, errors.New("choose or create a mod to edit first")
	}
	h, o, d, err := a.takeXML(name, src)
	if err != nil {
		return nil, err
	}
	name = a.g.nameOf(h)
	a.edit.dropSection("xml", name)
	a.edit.drop("file", name, "")
	same := bytes.Equal(o, d)
	if !same && !diffXML(a.edit, name, o, d) {
		s, _ := decodeText(o)
		t, _ := decodeText(d)
		if same = strings.ReplaceAll(s, "\r\n", "\n") == strings.ReplaceAll(t, "\r\n", "\n"); !same {
			fn := a.edit.takeFile("xml/"+safeName(name), d)
			a.edit.section("file", name, true).Ops = []*Op{{Path: "from", Op: "=", Val: fn}}
		}
	}
	return obj{"same": same}, a.saveEdit()
}

func (a *App) dropXML(name string) error {
	if a.edit == nil {
		return errors.New("choose a mod to edit first")
	}
	a.edit.dropSection("xml", name)
	a.edit.drop("file", name, "")
	return a.saveEdit()
}
