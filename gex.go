package main

// The compiled scripts of the game (SOLWORLDM.gex). The makers called the
// language GEL. The file holds, one after the other:
//
//	"Version:0004"
//	functions  hash table: u32 slots, u32 count, count x {u32 type, u32 name,
//	           u32 start, u32 length}, u32 base, slots x u32 (base + place)
//	code       u32 size, bytes
//	variables  two lists: u32 n, n x {u32 value, u32 name, u8 type, 3 unused};
//	           u32 m, m x 8 bytes the game skips
//	texts      two hash tables: u32 slots, u32 size, u32 count, size bytes of
//	           {u32 hash, text, 0}, u32 base, slots x u32. The first has the
//	           texts scripts use, the second the names of everything.
//	resources  "resstrtbl", 0, u32 count, u32 size, texts with 0 behind each
//	the rest   what each function wants loaded first; kept as it is
//
// Names are known by a hash (FNV-1a of the lower case). A function's name ends
// in the types of its arguments: AddCamera|SS.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
)

func gelHash(s string) uint32 {
	h := uint32(0x811c9dc5)
	for _, c := range toLatin(s) {
		if c >= 'A' && c <= 'Z' {
			c += 32
		}
		h = (h ^ uint32(c)) * 0x1000193
	}
	return h
}

// Texts are one byte a letter.
func toLatin(s string) []byte {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 255 {
			r = '?'
		}
		b = append(b, byte(r))
	}
	return b
}

func fromLatin(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

type gexFn struct {
	kind, name, at, size uint32 // the low byte of kind is the type it returns
}

type gexVar struct {
	val, name uint32
	typ       byte
}

type gexTexts struct {
	data  []byte
	count uint32
	base  uint32
	slots []uint32
	text  map[uint32]string
}

type Gex struct {
	fns    []gexFn
	fbase  uint32
	fslots []uint32
	code   []byte
	mid    []byte            // the two lists of variables, as they are
	vars   map[uint32]byte   // the types of variables all functions share
	vals   map[uint32]uint32 // what they start with
	texts  [2]*gexTexts
	res    []string
	tail   []byte

	byName map[uint32]int
	resNo  map[string]uint32
	ptr    map[[2]uint32]bool  // calls that give a pointer: name, 1 for a call on a thing
	calls  map[uint32]bool     // names that are called somewhere
	over   map[string][]string // "name/arguments" and the full names there are
}

var errGex = errors.New("this is not a script file of the game (SOLWORLDM.gex), or it comes from another version")

const gexVersion = "Version:0004"

func parseGex(b []byte) (g *Gex, err error) {
	defer func() {
		if x := recover(); x != nil { // read past the end
			g, err = nil, errGex
		}
	}()
	if !bytes.HasPrefix(b, []byte(gexVersion)) {
		return nil, errGex
	}
	le := binary.LittleEndian
	o := len(gexVersion)
	u := func() uint32 { v := le.Uint32(b[o:]); o += 4; return v }
	take := func(n uint32) []byte { v := b[o : o+int(n) : o+int(n)]; o += int(n); return v }
	list := func(n uint32) []uint32 {
		if int64(n)*4 > int64(len(b)-o) {
			panic("size")
		}
		v := make([]uint32, n)
		for i := range v {
			v[i] = u()
		}
		return v
	}
	g = &Gex{vars: map[uint32]byte{}, vals: map[uint32]uint32{}, byName: map[uint32]int{}, resNo: map[string]uint32{}}
	slots, n := u(), u()
	if slots == 0 || slots&(slots-1) != 0 || int64(n)*16 > int64(len(b)) {
		return nil, errGex
	}
	for i := uint32(0); i < n; i++ {
		f := gexFn{u(), u(), u(), u()}
		g.byName[f.name] = len(g.fns)
		g.fns = append(g.fns, f)
	}
	g.fbase, g.fslots = u(), list(slots)
	g.code = take(u())
	from := o
	for i := 0; i < 2; i++ {
		for n := u(); n > 0; n-- {
			v := gexVar{u(), u(), byte(u())}
			g.vars[v.name] = 0
			if v.typ == 1 {
				g.vars[v.name] = 'P'
			} else if v.val != 0 {
				g.vals[v.name] = v.val
			}
		}
		take(u() * 8)
	}
	g.mid = b[from:o]
	for i := range g.texts {
		slots, size, count := u(), u(), u()
		if slots == 0 || slots&(slots-1) != 0 {
			return nil, errGex
		}
		t := &gexTexts{data: take(size), count: count, text: map[uint32]string{}}
		for p := 0; p < len(t.data); {
			e := p + 4 + bytes.IndexByte(t.data[p+4:], 0)
			if e < p+4 {
				return nil, errGex
			}
			t.text[le.Uint32(t.data[p:])] = fromLatin(t.data[p+4 : e])
			p = e + 1
		}
		t.base, t.slots = u(), list(slots)
		g.texts[i] = t
	}
	if string(take(10)) != "resstrtbl\x00" {
		return nil, errGex
	}
	count, size := u(), u()
	for _, r := range bytes.SplitAfter(take(size), []byte{0}) {
		if len(r) > 0 {
			t := fromLatin(r[:len(r)-1])
			if _, ok := g.resNo[strings.ToUpper(t)]; !ok {
				g.resNo[strings.ToUpper(t)] = uint32(len(g.res))
			}
			g.res = append(g.res, t)
		}
	}
	if len(g.res) != int(count) {
		return nil, errGex
	}
	g.tail = b[o:]
	for _, f := range g.fns {
		if int64(f.at)+int64(f.len()) > int64(len(g.code)) {
			return nil, errGex
		}
	}
	g.learn()
	return g, nil
}

func (f gexFn) len() uint32      { return f.size &^ (1 << 31) } // the top bit: it loads things first
func (f gexFn) returns() byte    { return "NSRBPV"[min(f.kind&0xff, 5)] }
func (g *Gex) body(i int) []byte { f := g.fns[i]; return g.code[f.at : f.at+f.len()] }

func (g *Gex) name(h uint32) string {
	if s, ok := g.texts[1].text[h]; ok {
		return s
	}
	return g.texts[0].text[h]
}

// build writes the file. Unchanged, it is the same byte for byte.
func (g *Gex) build() []byte {
	le := binary.LittleEndian
	b := []byte(gexVersion)
	put := func(v ...uint32) {
		for _, x := range v {
			b = le.AppendUint32(b, x)
		}
	}
	put(uint32(len(g.fslots)), uint32(len(g.fns)))
	for _, f := range g.fns {
		put(f.kind, f.name, f.at, f.size)
	}
	put(g.fbase)
	put(g.fslots...)
	put(uint32(len(g.code)))
	b = append(b, g.code...)
	b = append(b, g.mid...)
	for _, t := range g.texts {
		put(uint32(len(t.slots)), uint32(len(t.data)), t.count)
		b = append(b, t.data...)
		put(t.base)
		put(t.slots...)
	}
	b = append(b, "resstrtbl\x00"...)
	var r []byte
	for _, s := range g.res {
		r = append(append(r, toLatin(s)...), 0)
	}
	put(uint32(len(g.res)), uint32(len(r)))
	b = append(b, r...)
	return append(b, g.tail...)
}

// claim puts something into the first free slot, where the game looks for it.
func claim(slots []uint32, hash, val uint32) error {
	m := uint32(len(slots) - 1)
	for i := hash & m; ; i = (i + 1) & m {
		if slots[i] == 0 {
			slots[i] = val
			return nil
		}
		if (i+1)&m == hash&m {
			return errors.New("the script file has no room for more names")
		}
	}
}

func (t *gexTexts) add(s string) (uint32, error) {
	h := gelHash(s)
	if old, ok := t.text[h]; ok {
		if !strings.EqualFold(old, s) {
			return 0, fmt.Errorf("%q has the same number as %q in the game. Write it a little differently", s, old)
		}
		return h, nil
	}
	if err := claim(t.slots, h, t.base+uint32(len(t.data))); err != nil {
		return 0, err
	}
	t.data = append(append(binary.LittleEndian.AppendUint32(t.data, h), toLatin(s)...), 0)
	t.text[h] = s
	t.count++
	return h, nil
}

func (g *Gex) addRes(s string) uint32 {
	k := strings.ToUpper(s)
	if n, ok := g.resNo[k]; ok {
		return n
	}
	n := uint32(len(g.res))
	g.res = append(g.res, k)
	g.resNo[k] = n
	return n
}

// copy is one that can be changed without touching this one.
func (g *Gex) copy() *Gex {
	c := *g
	c.fns = append([]gexFn{}, g.fns...)
	c.fslots = append([]uint32{}, g.fslots...)
	c.byName = map[uint32]int{}
	for k, v := range g.byName {
		c.byName[k] = v
	}
	for i, t := range g.texts {
		n := *t
		n.data = append([]byte{}, t.data...)
		n.slots = append([]uint32{}, t.slots...)
		n.text = map[uint32]string{}
		for k, v := range t.text {
			n.text[k] = v
		}
		c.texts[i] = &n
	}
	c.res = append([]string{}, g.res...)
	c.resNo = map[string]uint32{}
	for k, v := range g.resNo {
		c.resNo[k] = v
	}
	c.code = append([]byte{}, g.code...)
	return &c
}

// put gives a function new code, at the end of the code. The old code stays
// behind unused, so nothing else moves.
func (g *Gex) put(name string, kind uint32, code []byte, loads bool) error {
	h := gelHash(name)
	size := uint32(len(code))
	if loads {
		size |= 1 << 31
	}
	at := uint32(len(g.code))
	g.code = append(g.code, code...)
	if i, ok := g.byName[h]; ok {
		if n := int(g.fns[i].len()); n >= len(code) { // it fits in its old place
			g.code = g.code[:at]
			at = g.fns[i].at
			copy(g.code[at:], code)
		}
		g.fns[i].at, g.fns[i].size = at, size
		return nil
	}
	if _, err := g.texts[1].add(name); err != nil {
		return err
	}
	if err := claim(g.fslots, h, g.fbase+16*uint32(len(g.fns))); err != nil {
		return err
	}
	g.byName[h] = len(g.fns)
	g.fns = append(g.fns, gexFn{0x170000 | kind, h, at, size})
	return nil
}

// ------------------------------------------------------- the instructions

const (
	opNum       = 0x06 // a number, the hash of a text or the number of a resource
	opBool      = 0x07
	opVar       = 0x08
	opPtr       = 0x09
	opPop       = 0x0a
	opPopPtr    = 0x0b
	opAssign    = 0x0c
	opPtrEq     = 0x13
	opPtrNe     = 0x14
	opNot       = 0x17
	opNeg       = 0x05
	opPrint     = 0x18
	opScope     = 0x19
	opEndScope  = 0x1a
	opDec       = 0x1b // number, string, resource, bool, pointer
	opJump      = 0x20
	opValid     = 0x22
	opInvalid   = 0x23
	opWait      = 0x24
	opSleep     = 0x25
	opIf        = 0x26 // true: skips the jump that follows
	opCall      = 0x27
	opCallClass = 0x28
	opRun       = 0x29
	opReturn    = 0x2a
	opEnd       = 0x2b
	opTime      = 0x2e
	opCache     = 0x2f
)

// opNames are the names the program itself has for them.
var opNames = [...]string{0: "", 1: "Add", 2: "Subtract", 3: "Divide", 4: "Multiply", 5: "Negate", 6: "Push", 7: "PushBool", 8: "PushVariable", 9: "PushPointerVariable",
	10: "Pop", 11: "PopPointer", 12: "Assign", 13: "LessThan", 14: "GreaterThan", 15: "LessThanEqual", 16: "GreaterThanEqual", 17: "Equality", 18: "Inequality",
	19: "PointerEquality", 20: "PointerInequality", 21: "And", 22: "Or", 23: "Not", 24: "Print", 25: "PushScope", 26: "PopScope",
	27: "VariableDecNumber", 28: "VariableDecString", 29: "VariableDecResource", 30: "VariableDecBool", 31: "VariableDecPointer", 32: "JumpOffset", 33: "Tag",
	34: "IsValidPointer", 35: "IsInValidPointer", 36: "Wait", 37: "Sleep", 38: "If", 39: "CallFunction", 40: "CallClassFunction", 41: "RunGELFunction", 42: "Return",
	43: "EndFunction", 44: "DecPtrRef", 45: "DecVariablePtrRef", 46: "PushTime", 47: "CacheResources"}

type gelIns struct {
	at   int
	op   byte
	v    uint32 // for a jump, where it goes
	args uint32 // of RunGELFunction
}

// opSize is how many bytes follow an instruction, apart from Print.
func opSize(op byte) int {
	switch op {
	case opBool:
		return 1
	case opRun:
		return 8
	case opNum, opVar, opPtr, opAssign, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f, opJump, 0x21, opCall, opCallClass, 0x2d, opCache:
		return 4
	}
	return 0
}

func decodeGel(c []byte) ([]gelIns, error) {
	var out []gelIns
	for i := 0; i < len(c); {
		n := gelIns{at: i, op: c[i]}
		size := opSize(n.op)
		if n.op == 0 || int(n.op) >= len(opNames) || n.op == opPrint || i+1+size > len(c) {
			return nil, fmt.Errorf("unknown instruction %02x at %d", n.op, i)
		}
		switch size {
		case 1:
			n.v = uint32(c[i+1])
		case 8:
			n.args = binary.LittleEndian.Uint32(c[i+5:])
			fallthrough
		case 4:
			n.v = binary.LittleEndian.Uint32(c[i+1:])
		}
		i += 1 + size
		if n.op == opJump {
			n.v += uint32(i)
		}
		out = append(out, n)
	}
	at := map[uint32]bool{uint32(len(c)): true}
	for _, n := range out {
		at[uint32(n.at)] = true
	}
	for _, n := range out {
		if n.op == opJump && !at[n.v] {
			return nil, fmt.Errorf("a jump at %d goes nowhere", n.at)
		}
	}
	return out, nil
}

func splitSig(name string) (base, sig string) {
	i := strings.LastIndexByte(name, '|')
	if i < 0 || strings.Trim(name[i+1:], "NSRPB") != "" {
		return name, ""
	}
	return name[:i], name[i+1:]
}

// learn looks through all functions for what the file does not say: which
// names are called, and which of the program's own functions give a pointer.
func (g *Gex) learn() {
	g.ptr, g.calls, g.over = map[[2]uint32]bool{}, map[uint32]bool{}, map[string][]string{}
	isVar := map[uint32]bool{}
	for h := range g.vars {
		isVar[h] = true
	}
	for i, f := range g.fns {
		g.calls[f.name] = true
		if f.returns() == 'P' {
			g.ptr[[2]uint32{f.name, 0}] = true
		}
		ins, err := decodeGel(g.body(i))
		if err != nil {
			continue
		}
		for k, n := range ins {
			if n.op >= opDec && n.op < opDec+5 {
				isVar[n.v] = true
			}
			if n.op != opCall && n.op != opCallClass {
				continue
			}
			g.calls[n.v] = true
			if k+1 < len(ins) {
				switch ins[k+1].op {
				case opPopPtr, opCallClass, opValid, opInvalid, opPtrEq, opPtrNe:
					g.ptr[[2]uint32{n.v, one(n.op == opCallClass)}] = true
				}
			}
		}
	}
	g.guessVars()
	for h := range g.calls {
		if s := g.texts[1].text[h]; s != "" {
			base, sig := splitSig(s)
			k := fmt.Sprintf("%s/%d", strings.ToLower(base), len(sig))
			g.over[k] = append(g.over[k], s)
		}
	}
	for h, s := range g.texts[1].text { // the program has it, but no script calls it
		if base, sig := splitSig(s); !g.calls[h] && !isVar[h] && !strings.Contains(s, "::") {
			k := fmt.Sprintf("%s/%d", strings.ToLower(base), len(sig))
			g.over[k] = append(g.over[k], s)
		}
	}
	for _, l := range g.over {
		sort.Strings(l)
	}
}

// guessVars finds the types of the shared variables: the file only says
// which are pointers.
func (g *Gex) guessVars() {
	seen := map[uint32]map[byte]bool{}
	note := func(h uint32, t byte) {
		if old, ok := g.vars[h]; ok && old == 0 {
			if seen[h] == nil {
				seen[h] = map[byte]bool{}
			}
			seen[h][t] = true
		}
	}
	lit := func(n gelIns) byte {
		if n.op == opBool {
			return 'B'
		}
		if n.op != opNum || n.v == 0 {
			return 0
		}
		if _, ok := g.texts[0].text[n.v]; ok {
			return 'S'
		}
		return 'N'
	}
	for i := range g.fns {
		ins, err := decodeGel(g.body(i))
		if err != nil {
			continue
		}
		local := map[uint32]byte{}
		for k, n := range ins {
			if n.op >= opDec && n.op < opDec+5 {
				local[n.v] = "NSRBP"[n.op-opDec]
			}
			if n.op == opAssign && local[n.v] == 0 && k > 0 {
				p := ins[k-1]
				if t := lit(p); t != 0 {
					note(n.v, t)
				} else if p.op == opVar && local[p.v] != 0 && local[p.v] != 'P' {
					note(n.v, local[p.v])
				}
			}
			if n.op == opVar && local[n.v] == 0 && k+2 < len(ins) && binText[ins[k+2].op] != "" {
				if t := lit(ins[k+1]); t != 0 {
					note(n.v, t)
				}
			}
		}
	}
	for h, v := range g.vals {
		note(h, lit(gelIns{op: opNum, v: v}))
	}
	for h, l := range seen {
		if len(l) == 1 {
			for t := range l {
				g.vars[h] = t
			}
		}
	}
}
