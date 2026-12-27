package main

// The game's tagged data format (.sol, items.items, character.abilities,
// CombatGlobals.dat, .area, .ani, level files): nodes of u32 size (bit 31 =
// value), NUL-terminated name, then a value or child nodes.
//
// The files do not say what type a value has. data/schema.json does: it was
// read out of Sudeki.exe, where every field is loaded through a typed call
// that also carries its limits and, for enumerations, the table of names.

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const leafBit = 0x80000000

type Node struct {
	Name string
	Leaf bool
	Val  []byte
	Kids []*Node
	rest bool // Val holds left-over bytes that are not a node
}

func parseTagged(b []byte) ([]*Node, error) { return parseNodes(b, 0) }

func parseNodes(b []byte, depth int) ([]*Node, error) {
	if depth > 64 {
		return nil, errors.New("data nested too deeply")
	}
	var out []*Node
	for o := 0; o < len(b); {
		// Files changed by hand or by other tools can have a few bytes left at
		// the end of a group. The game skips them, so they are only kept.
		if len(out) > 0 && (o+5 > len(b) || len(bytes.Trim(b[o:], "\x00")) == 0) {
			return append(out, &Node{Leaf: true, rest: true, Val: append([]byte{}, b[o:]...)}), nil
		}
		if o+5 > len(b) {
			return nil, errors.New("the data end too early")
		}
		raw := binary.LittleEndian.Uint32(b[o:])
		size := int(raw &^ leafBit)
		if size < 5 || size > len(b)-o {
			return nil, errors.New("bad node size")
		}
		body := b[o+4 : o+size]
		z := -1
		for i, c := range body {
			if c == 0 {
				z = i
				break
			}
			if i > 255 || c < 0x20 || c > 0x7e {
				return nil, errors.New("bad node name")
			}
		}
		if z < 0 {
			return nil, errors.New("bad node name")
		}
		n := &Node{Name: string(body[:z])}
		if raw&leafBit != 0 {
			n.Leaf = true
			n.Val = append([]byte{}, body[z+1:]...)
		} else {
			k, err := parseNodes(body[z+1:], depth+1)
			if err != nil {
				return nil, err
			}
			n.Kids = k
		}
		out = append(out, n)
		o += size
	}
	return out, nil
}

func buildTagged(nodes []*Node) []byte { return appendNodes(nil, nodes) }

func appendNodes(out []byte, nodes []*Node) []byte {
	for _, n := range nodes {
		if n.rest {
			out = append(out, n.Val...)
			continue
		}
		at := len(out)
		out = append(out, 0, 0, 0, 0)
		out = append(out, n.Name...)
		out = append(out, 0)
		var flag uint32
		if n.Leaf {
			out = append(out, n.Val...)
			flag = leafBit
		} else {
			out = appendNodes(out, n.Kids)
		}
		binary.LittleEndian.PutUint32(out[at:], uint32(len(out)-at)|flag)
	}
	return out
}

func looksTagged(b []byte) bool {
	if len(b) < 8 {
		return false
	}
	s := int(binary.LittleEndian.Uint32(b) &^ leafBit)
	return s > 5 && s <= len(b) && b[4] >= 0x20 && b[4] < 0x7f
}

// ------------------------------------------------------------------ schema

type fieldSpec struct {
	Type  string     `json:"t"`
	Range []*float64 `json:"r,omitempty"`
	Enum  []string   `json:"v,omitempty"`
}

//go:embed data/schema.json
var schemaJSON []byte

var schema = func() map[string][]fieldSpec {
	m := map[string][]fieldSpec{}
	if err := json.Unmarshal(schemaJSON, &m); err != nil {
		panic(err)
	}
	return m
}()

var typeWidth = map[string]int{"f64": 8, "f32": 4, "u32": 4, "i32": 4, "bool": 1, "u16": 2, "i16": 2, "u8": 1, "i8": 1}
var xpName = regexp.MustCompile(`^XP\[\d+\]$|^AAP\[\d+\]$`)

// Counts the reader uses to size arrays. Changing one without adding the
// matching data makes the game read past it.
var structural = regexp.MustCompile(`(?i)^(number of (elements|items|spawn points|spawn descriptions|triggers)|num (elements|objects|splines|state details)|ai num states|number simple|solo spawn points|spawn groups|actual num|numblocks|length)$`)

// Choices that decide which values the game expects next. Changing one
// without replacing those values makes the game misread the rest.
var decides = regexp.MustCompile(`(?i)^(item type|group layout name|groupname|ai unit type|ai state machine type|state name|camera type|projection type)$`)

func specFor(name string, width int) (fieldSpec, bool) {
	if xpName.MatchString(name) {
		return fieldSpec{Type: "f32"}, width == 4
	}
	for _, s := range schema[name] {
		if s.Type != "enum" && typeWidth[s.Type] == width {
			return s, true
		}
	}
	return fieldSpec{}, false
}

// ------------------------------------------------------------------ fields

// Field is an editable view of one value: enum pairs, texts and resource
// references, stored as two or three nodes, are one Field.
type Field struct {
	Name   string   `json:"name"`
	Kind   string   `json:"kind"` // group, f32, i32, ..., bool, enum, text, ref, hex
	Value  string   `json:"value,omitempty"`
	Enum   []string `json:"enum,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
	Sure   bool     `json:"sure"`             // type known from the executable
	Locked bool     `json:"locked,omitempty"` // decides how the game reads what follows
	Kids   []*Field `json:"kids,omitempty"`

	node *Node // value node, or the text container
	aux  *Node // enum text container, or ResourceHash leaf
}

func isText(n *Node) bool {
	if n.Leaf || len(n.Kids) != 2 || n.Kids[0].Name != "length" || n.Kids[1].Name != "string" {
		return false
	}
	l, s := n.Kids[0], n.Kids[1]
	if !l.Leaf || !s.Leaf || len(l.Val) != 4 || len(s.Val) == 0 {
		return false
	}
	return int(binary.LittleEndian.Uint32(l.Val)) == len(s.Val) && s.Val[len(s.Val)-1] == 0
}

// textOf stops at the first zero byte, as the game does. Texts shortened in a
// hex editor still have the end of the old text behind it.
func textOf(n *Node) string {
	v := n.Kids[1].Val
	return latin1(v[:bytes.IndexByte(v, 0)])
}

func latin1(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

func toLatin1(s string) ([]byte, error) {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r == 0 || r > 255 {
			return nil, fmt.Errorf("the character %q cannot be stored here", r)
		}
		out = append(out, byte(r))
	}
	return out, nil
}

func setText(n *Node, s string) error {
	b, err := toLatin1(s)
	if err != nil {
		return err
	}
	b = append(b, 0)
	n.Kids[0].Val = binary.LittleEndian.AppendUint32(nil, uint32(len(b)))
	n.Kids[1].Val = b
	return nil
}

func fieldsOf(nodes []*Node) []*Field {
	floats := map[string]bool{}
	collectFloats(nodes, "", floats)
	return fields(nodes, "", floats)
}

func fields(nodes []*Node, parent string, floats map[string]bool) []*Field {
	var out []*Field
	seen := map[string]int{}
	used := map[*Node]bool{}
	find := func(i int, name string) *Node { // nearest later sibling of that name
		for _, n := range nodes[i+1:] {
			if n.Name == name && !used[n] {
				return n
			}
		}
		return nil
	}
	for i, n := range nodes {
		if used[n] || n.rest {
			continue
		}
		f := &Field{Name: n.Name, node: n}
		const es = ":enum_int_value"
		switch {
		case n.Leaf && strings.HasSuffix(n.Name, es) && len(n.Val) == 4:
			f.Name = strings.TrimSuffix(n.Name, es)
			f.Kind, f.Sure = "enum", true
			v := int(binary.LittleEndian.Uint32(n.Val))
			txt := ""
			if t := find(i, f.Name); t != nil && isText(t) {
				f.aux = t
				used[t] = true
				txt = textOf(t)
			}
			f.Enum = enumFor(f.Name, v, txt)
			if txt != "" {
				f.Value = txt
			} else if v < len(f.Enum) {
				f.Value = f.Enum[v]
			} else {
				f.Value = strconv.Itoa(v)
			}
		case isText(n):
			f.Kind, f.Value, f.Sure = "text", textOf(n), true
			if h := find(i, n.Name+"ResourceHash"); h != nil && h.Leaf && len(h.Val) == 4 {
				f.Kind = "ref"
				f.aux = h
				used[h] = true
			}
		case n.Leaf:
			f.describeLeaf(parent, floats)
		default:
			f.Kind, f.Sure = "group", true
			f.Kids = fields(n.Kids, n.Name, floats)
		}
		if decides.MatchString(f.Name) {
			f.Locked = true
		}
		f.Name = escSeg(f.Name)
		seen[f.Name]++
		if c := seen[f.Name]; c > 1 {
			f.Name += "#" + strconv.Itoa(c)
		}
		out = append(out, f)
	}
	return out
}

func enumFor(name string, v int, txt string) []string {
	var first []string
	for _, s := range schema[name] {
		if s.Type != "enum" {
			continue
		}
		if first == nil {
			first = s.Enum
		}
		if txt != "" && v >= 0 && v < len(s.Enum) && strings.EqualFold(s.Enum[v], txt) {
			return s.Enum
		}
	}
	if txt != "" { // no table agrees with the file: do not offer a wrong one
		return nil
	}
	return first
}

func (f *Field) describeLeaf(parent string, floats map[string]bool) {
	n := f.node
	f.Locked = structural.MatchString(n.Name)
	if s, ok := specFor(n.Name, len(n.Val)); ok {
		f.Kind, f.Sure = s.Type, true
		if len(s.Range) == 2 {
			f.Min, f.Max = s.Range[0], s.Range[1]
		}
	} else {
		f.Kind = guessType(n, floats[parent+"\x00"+n.Name])
	}
	f.Value = showValue(f.Kind, n.Val)
}

func f32Of(b []byte) float64 {
	return float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
}

func collectFloats(nodes []*Node, parent string, m map[string]bool) {
	for _, n := range nodes {
		if !n.Leaf {
			collectFloats(n.Kids, n.Name, m)
		} else if len(n.Val) == 4 && guessType(n, false) == "f32" {
			m[parent+"\x00"+n.Name] = true
		}
	}
}

func guessType(n *Node, float bool) string {
	switch len(n.Val) {
	case 1:
		return "u8"
	case 2:
		return "i16"
	case 4:
		if strings.HasSuffix(n.Name, "Hash") {
			return "hash"
		}
		i := int32(binary.LittleEndian.Uint32(n.Val))
		a := math.Abs(f32Of(n.Val))
		if float && i == 0 {
			return "f32"
		}
		if (i > -0x100000 && i < 0x100000) || !(a > 1e-6 && a < 1e7) {
			return "i32"
		}
		return "f32"
	}
	return "hex"
}

func showValue(kind string, v []byte) string {
	le := binary.LittleEndian
	switch kind {
	case "f32":
		return strconv.FormatFloat(f32Of(v), 'g', -1, 32)
	case "f64":
		return strconv.FormatFloat(math.Float64frombits(le.Uint64(v)), 'g', -1, 64)
	case "i32":
		return strconv.Itoa(int(int32(le.Uint32(v))))
	case "u32":
		return strconv.FormatUint(uint64(le.Uint32(v)), 10)
	case "i16":
		return strconv.Itoa(int(int16(le.Uint16(v))))
	case "u16":
		return strconv.Itoa(int(le.Uint16(v)))
	case "i8":
		return strconv.Itoa(int(int8(v[0])))
	case "u8":
		return strconv.Itoa(int(v[0]))
	case "bool":
		switch v[0] {
		case 0:
			return "false"
		case 1:
			return "true"
		}
		return strconv.Itoa(int(v[0]))
	case "hash":
		return fmt.Sprintf("%08x", le.Uint32(v))
	}
	return fmt.Sprintf("%x", v)
}

func (f *Field) limits() (lo, hi float64) {
	switch f.Kind {
	case "f32":
		lo, hi = -math.MaxFloat32, math.MaxFloat32
	case "f64":
		lo, hi = -math.MaxFloat64, math.MaxFloat64
	case "i32":
		lo, hi = math.MinInt32, math.MaxInt32
	case "u32":
		lo, hi = 0, math.MaxUint32
	case "i16":
		lo, hi = math.MinInt16, math.MaxInt16
	case "u16":
		lo, hi = 0, math.MaxUint16
	case "i8":
		lo, hi = -128, 127
	case "u8":
		lo, hi = 0, 255
	}
	if f.Min != nil {
		lo = math.Max(lo, *f.Min)
	}
	if f.Max != nil {
		hi = math.Min(hi, *f.Max)
	}
	return
}

func (f *Field) isNumber() bool {
	switch f.Kind {
	case "f32", "f64", "i32", "u32", "i16", "u16", "i8", "u8":
		return true
	}
	return false
}

func fmtNum(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

// set stores a new value, given as text. op is "=", "*=", "+=" or "-=".
func (f *Field) set(op, val string) error {
	if f.isNumber() {
		v, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%q is not a number", val)
		}
		if op != "=" {
			cur, _ := strconv.ParseFloat(f.Value, 64)
			switch op {
			case "*=":
				v = cur * v
			case "+=":
				v = cur + v
			case "-=":
				v = cur - v
			}
		}
		whole := f.Kind != "f32" && f.Kind != "f64"
		if whole {
			if op == "=" && v != math.Trunc(v) {
				return fmt.Errorf("%s must be a whole number", val)
			}
			v = math.Round(v)
		}
		lo, hi := f.limits()
		if v < lo || v > hi {
			if op == "=" {
				return fmt.Errorf("%s is outside the allowed range %s to %s", val, fmtNum(lo), fmtNum(hi))
			}
			v = math.Max(lo, math.Min(hi, v))
		}
		le := binary.LittleEndian
		switch f.Kind {
		case "f32":
			f.node.Val = le.AppendUint32(nil, math.Float32bits(float32(v)))
		case "f64":
			f.node.Val = le.AppendUint64(nil, math.Float64bits(v))
		case "i32", "u32":
			f.node.Val = le.AppendUint32(nil, uint32(int64(v)))
		case "i16", "u16":
			f.node.Val = le.AppendUint16(nil, uint16(int64(v)))
		default:
			f.node.Val = []byte{byte(int64(v))}
		}
		f.Value = showValue(f.Kind, f.node.Val)
		return nil
	}
	if op != "=" {
		return fmt.Errorf("%s only works on numbers", op)
	}
	switch f.Kind {
	case "group":
		return errors.New("this is a group of values, not a value")
	case "bool":
		switch strings.ToLower(val) {
		case "true", "1", "yes", "on":
			f.node.Val = []byte{1}
		case "false", "0", "no", "off":
			f.node.Val = []byte{0}
		default:
			return fmt.Errorf("%q must be true or false", val)
		}
	case "enum":
		at := -1
		for i, e := range f.Enum {
			if strings.EqualFold(e, val) {
				at = i
				break
			}
		}
		if at < 0 {
			if len(f.Enum) == 0 {
				return errors.New("the possible values of this field are not known, so it cannot be changed safely")
			}
			return fmt.Errorf("%q is not one of: %s", val, strings.Join(f.Enum, ", "))
		}
		// The game trusts the number in one mode and the text in another.
		f.node.Val = binary.LittleEndian.AppendUint32(nil, uint32(at))
		if f.aux != nil {
			if err := setText(f.aux, f.Enum[at]); err != nil {
				return err
			}
		}
		f.Value = f.Enum[at]
		return nil
	case "text", "ref":
		if err := setText(f.node, val); err != nil {
			return err
		}
		if f.aux != nil {
			f.aux.Val = binary.LittleEndian.AppendUint32(nil, refHash(val))
		}
		f.Value = val
		return nil
	case "hash":
		h, err := strconv.ParseUint(val, 16, 32)
		if err != nil {
			return fmt.Errorf("%q must be 8 hex digits", val)
		}
		f.node.Val = binary.LittleEndian.AppendUint32(nil, uint32(h))
	default:
		return errors.New("this field holds raw data and cannot be edited")
	}
	f.Value = showValue(f.Kind, f.node.Val)
	return nil
}

// refHash is the hash stored beside a reference such as "GROTESQUE.HOM:41":
// that of the name without type number and extension.
func refHash(ref string) uint32 {
	if i := strings.LastIndexByte(ref, ':'); i >= 0 {
		ref = ref[:i]
	}
	if i := strings.LastIndexByte(ref, '.'); i >= 0 {
		ref = ref[:i]
	}
	return nameHash(ref)
}

// ------------------------------------------------------------------ paths

const pathSep = " > "

// escSeg protects characters that mean something in a mod file.
func escSeg(s string) string {
	s = strings.NewReplacer(`\`, `\\`, "#", `\#`, "=", `\=`, ">", `\>`, "*", `\*`).Replace(s)
	if strings.HasSuffix(s, " ") { // a few field names really end in a space
		s = s[:len(s)-1] + `\s`
	}
	return s
}

func joinPath(p []string) string { return strings.Join(p, pathSep) }

func splitPath(s string) []string {
	var out []string
	for _, p := range strings.Split(s, pathSep) {
		out = append(out, strings.TrimSuffix(strings.TrimPrefix(p, " "), " "))
	}
	return out
}

type hit struct {
	path []string
	f    *Field
}

// holds says whether a group is what a step such as *{State Name=CombatFlee}
// asks for: any one with that value in it.
func holds(f *Field, step string) bool {
	in, ok := strings.CutPrefix(step, "*{")
	k, v, eq := strings.Cut(strings.TrimSuffix(in, "}"), "=")
	if !ok || !eq || !strings.HasSuffix(step, "}") {
		return false
	}
	for _, x := range f.Kids {
		if x.Kind != "group" && x.Name == strings.TrimSpace(k) && x.Value == strings.TrimSpace(v) {
			return true
		}
	}
	return false
}

// match finds the fields a path means. "*" stands for one level, "**" for
// any number of levels.
func match(fs []*Field, path []string) []hit {
	var out []hit
	got := map[*Field]bool{}
	var walk func(fs []*Field, p, at []string)
	walk = func(fs []*Field, p, at []string) {
		if len(p) == 0 {
			return
		}
		if p[0] == "**" {
			walk(fs, p[1:], at)
			for _, f := range fs {
				if f.Kind == "group" {
					walk(f.Kids, p, append(at[:len(at):len(at)], f.Name))
				}
			}
			return
		}
		for _, f := range fs {
			if p[0] != "*" && p[0] != f.Name && !holds(f, p[0]) {
				continue
			}
			np := append(at[:len(at):len(at)], f.Name)
			if len(p) == 1 {
				if f.Kind != "group" && !got[f] {
					got[f] = true
					out = append(out, hit{np, f})
				}
			} else if f.Kind == "group" {
				walk(f.Kids, p[1:], np)
			}
		}
	}
	walk(fs, path, nil)
	return out
}

// sameShape reports whether two trees differ only in values.
func sameShape(a, b []*Node) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Name != y.Name || x.Leaf != y.Leaf || x.rest != y.rest {
			return false
		}
		if x.Leaf {
			if len(x.Val) != len(y.Val) && x.Name != "string" {
				return false
			}
		} else if !sameShape(x.Kids, y.Kids) {
			return false
		}
	}
	return true
}
