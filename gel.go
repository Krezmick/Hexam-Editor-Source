package main

// Reading compiled functions as text, and compiling the text again. The text
// follows what the compiler of the game did closely enough that every
// function of the game comes back byte for byte (see gex_test.go).
//
//	void Door_Open(pointer who, pointer door)
//	{
//	    if (GetStoryFlag("KeyFound")) {
//	        door.SetAnimation("Open", false, 1);
//	        wait until (!IsTalking());
//	        sleep(0.5);
//	    } else {
//	        start ShowHint(who);
//	    }
//	}

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------- the tree

type gelNode struct {
	k    string // num text res bool var ptr call method bin not neg valid invalid time
	s    string // operator or name
	h    uint32 // name as a number
	v    uint32
	typ  byte // N S R B P, 0 when it is not known
	a    []*gelNode
	at   int // where its code starts
	line int
}

type gelStmt struct {
	k         string // expr assign dec if while until block return jump break continue wait sleep start cache label goto
	e         *gelNode
	name      string
	h         uint32
	typ       byte
	body, alt []*gelStmt
	at, line  int
	target    int
	hasAlt    bool
}

var gelTypes = map[byte]string{'N': "number", 'S': "string", 'R': "resource", 'B': "bool", 'P': "pointer", 'V': "void"}

var binText = map[byte]string{1: "+", 2: "-", 3: "/", 4: "*", 0x0d: "<", 0x0e: ">", 0x0f: "<=", 0x10: ">=", 0x11: "==", 0x12: "!=", opPtrEq: "==", opPtrNe: "!=", 0x15: "&&", 0x16: "||"}
var binPrec = map[string]int{"||": 1, "&&": 2, "==": 3, "!=": 3, "<": 4, ">": 4, "<=": 4, ">=": 4, "+": 5, "-": 5, "*": 6, "/": 6}
var binOp = map[string]byte{"+": 1, "-": 2, "/": 3, "*": 4, "<": 0x0d, ">": 0x0e, "<=": 0x0f, ">=": 0x10, "==": 0x11, "!=": 0x12, "&&": 0x15, "||": 0x16}

// ------------------------------------------------------------ reading code

type gelReader struct {
	g      *Gex
	ins    []gelIns
	idx    map[int]int // place to instruction
	local  map[uint32]byte
	end    int // place of the last PopScope or End
	fn     gexFn
	params []gelParam
	labels map[int]bool
}

type gelParam struct {
	typ  byte
	name string
}

var errShape = errors.New("this function is built in a way the editor cannot show as text")

func shapeAt(i int) error { return fmt.Errorf("%w (%d)", errShape, i) }

func (r *gelReader) typeOf(h uint32) byte {
	if t, ok := r.local[h]; ok {
		return t
	}
	return r.g.globalType(h)
}

func (g *Gex) globalType(h uint32) byte {
	return g.vars[h] // P, what the scripts put into it, or 0
}

func (g *Gex) returnType(h uint32, method bool) byte {
	if i, ok := g.byName[h]; ok && !method {
		return g.fns[i].returns()
	}
	if g.ptr[[2]uint32{h, one(method)}] {
		return 'P'
	}
	return 0
}

func one(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// source gives a function as text.
func (g *Gex) source(i int) (string, error) { return g.show(g.fns[i], g.body(i)) }

func (g *Gex) show(f gexFn, code []byte) (src string, err error) {
	defer func() {
		if x := recover(); x != nil {
			src, err = "", fmt.Errorf("%w (%v)", errShape, x)
		}
	}()
	r := &gelReader{g: g, fn: f, idx: map[int]int{}, local: map[uint32]byte{}, labels: map[int]bool{}}
	if r.ins, err = decodeGel(code); err != nil {
		return "", err
	}
	for k, n := range r.ins {
		r.idx[n.at] = k
	}
	name, sig := splitSig(g.name(f.name))
	k, last := 0, len(r.ins)-1
	if last < 0 || r.ins[last].op != opEnd {
		return "", errShape
	}
	r.end = r.ins[last].at
	if r.ins[0].op == opScope {
		k, last = 1, last-1
		if r.ins[last].op != opEndScope {
			return "", errShape
		}
		r.end = r.ins[last].at
	}
	r.params = make([]gelParam, len(sig))
	for p := len(sig) - 1; p >= 0; p-- { // the last one comes off the stack first
		n := r.ins[k]
		if n.op == opPop || n.op == opPopPtr {
			r.params[p] = gelParam{typ: sig[p]}
			k++
			continue
		}
		if n.op < opDec || n.op > opDec+4 || r.ins[k+1].op != opAssign || r.ins[k+1].v != n.v {
			return "", errShape
		}
		t := "NSRBP"[n.op-opDec]
		r.local[n.v] = t
		r.params[p] = gelParam{sig[p], g.name(n.v)}
		k += 2
	}
	body, err := r.block(k, last, -1, -1)
	if err != nil {
		return "", err
	}
	w := &gelWriter{g: g, labels: r.labels}
	args := make([]string, len(r.params))
	for i, p := range r.params {
		args[i] = strings.TrimSpace(gelTypes[p.typ] + " " + p.name)
	}
	fmt.Fprintf(&w.b, "%s %s(%s)\n{\n", gelTypes[f.returns()], name, strings.Join(args, ", "))
	w.block(body, 1)
	w.b.WriteString("}\n")
	return w.b.String(), nil
}

// block reads the instructions k to e as statements. out and top are where
// break and continue go.
func (r *gelReader) block(k, e, out, top int) ([]*gelStmt, error) {
	var st []*gelNode
	list := []*gelStmt{}
	pop := func() *gelNode {
		n := st[len(st)-1]
		st = st[:len(st)-1]
		return n
	}
	popN := func(sig string) []*gelNode {
		a := append([]*gelNode{}, st[len(st)-len(sig):]...)
		st = st[:len(st)-len(sig)]
		for i, n := range a {
			r.settle(n, sig[i])
		}
		return a
	}
	at := func(i int) int { return r.ins[i].at }
	for k < e {
		n := r.ins[k]
		k++
		switch op := n.op; {
		case op == opNum:
			st = append(st, &gelNode{k: "raw", v: n.v, at: n.at})
		case op == opBool:
			st = append(st, &gelNode{k: "bool", v: n.v, typ: 'B', at: n.at})
		case op == opVar || op == opPtr:
			x := &gelNode{k: "var", h: n.v, typ: r.typeOf(n.v), at: n.at}
			if op == opPtr {
				x.typ = 'P'
			}
			st = append(st, x)
		case op == opTime:
			st = append(st, &gelNode{k: "time", typ: 'N', at: n.at})
		case op == opCall || op == opCallClass:
			full := r.g.name(n.v)
			_, sig := splitSig(full)
			x := &gelNode{k: "call", h: n.v, typ: r.g.returnType(n.v, op == opCallClass), at: n.at}
			if op == opCallClass {
				obj := pop()
				x.k = "method"
				x.a = append(popN(sig), obj)
			} else {
				x.a = popN(sig)
			}
			if len(x.a) > 0 {
				x.at = x.a[0].at
			}
			st = append(st, x)
		case binText[op] != "":
			b, a := pop(), pop()
			t := binText[op]
			switch {
			case binPrec[t] >= 5 || strings.ContainsAny(t, "<>"):
				r.settle(a, 'N')
				r.settle(b, 'N')
			case a.k == "raw" && b.k != "raw":
				r.settle(a, b.typ)
			case b.k == "raw":
				r.settle(b, a.typ)
			}
			x := &gelNode{k: "bin", s: t, a: []*gelNode{a, b}, typ: 'B', at: a.at}
			if binPrec[t] >= 5 {
				x.typ = 'N'
			}
			if (op == opPtrEq || op == opPtrNe) != (a.typ == 'P' || b.typ == 'P') {
				return nil, shapeAt(n.at)
			}
			st = append(st, x)
		case op == opNot || op == opNeg || op == opValid || op == opInvalid:
			a := pop()
			x := &gelNode{k: map[byte]string{opNot: "not", opNeg: "neg", opValid: "valid", opInvalid: "invalid"}[op], a: []*gelNode{a}, typ: 'B', at: a.at}
			if op == opNeg {
				x.typ = 'N'
				r.settle(a, 'N')
			}
			st = append(st, x)
		case op == opPop || op == opPopPtr:
			x := pop()
			if (op == opPopPtr) != (x.typ == 'P') {
				return nil, shapeAt(n.at)
			}
			list = append(list, &gelStmt{k: "expr", e: x, at: x.at})
		case op >= opDec && op < opDec+5:
			t := "NSRBP"[op-opDec]
			r.local[n.v] = t
			list = append(list, &gelStmt{k: "dec", typ: t, h: n.v, name: r.g.name(n.v), at: n.at})
		case op == opAssign:
			x := pop()
			r.settle(x, r.typeOf(n.v))
			s := &gelStmt{k: "assign", h: n.v, name: r.g.name(n.v), e: x, at: x.at}
			if i := len(list) - 1; i >= 0 && list[i].k == "dec" && list[i].h == n.v && list[i].e == nil {
				list[i].e = x
				continue
			}
			list = append(list, s)
		case op == opSleep:
			x := pop()
			r.settle(x, 'N')
			list = append(list, &gelStmt{k: "sleep", e: x, at: x.at})
		case op == opWait:
			list = append(list, &gelStmt{k: "wait", at: n.at})
		case op == opCache:
			if n.v != r.fn.name {
				return nil, shapeAt(n.at)
			}
			list = append(list, &gelStmt{k: "cache", at: n.at})
		case op == opRun:
			full := r.g.name(n.v)
			_, sig := splitSig(full)
			x := &gelNode{k: "call", h: n.v, a: popN(sig), at: n.at}
			if int(n.args) != len(sig) {
				return nil, shapeAt(n.at)
			}
			if len(x.a) > 0 {
				x.at = x.a[0].at
			}
			list = append(list, &gelStmt{k: "start", e: x, at: x.at})
		case op == opReturn:
			x := pop()
			r.settle(x, r.fn.returns())
			list = append(list, &gelStmt{k: "return", e: x, at: x.at})
		case op == opScope: // of a block with its own variables: find its end
			depth, j := 1, k
			for ; depth > 0; j++ {
				if r.ins[j].op == opScope {
					depth++
				} else if r.ins[j].op == opEndScope {
					depth--
				}
			}
			body, err := r.block(k, j-1, out, top)
			if err != nil {
				return nil, err
			}
			k = j
			list = append(list, &gelStmt{k: "block", body: body, at: n.at})
		case op == opIf:
			c := pop()
			j := r.ins[k]
			if j.op != opJump || len(st) > 0 {
				return nil, shapeAt(n.at)
			}
			k++
			to, ok := r.idx[int(j.v)]
			if !ok || to > e || to < k {
				return nil, shapeAt(n.at)
			}
			s := &gelStmt{k: "if", e: c, at: c.at}
			if to > k && r.ins[to-1].op == opJump && int(r.ins[to-1].v) == c.at { // a loop
				s.k = "while"
				body, err := r.block(k, to-1, at(to), c.at)
				if err != nil {
					return nil, err
				}
				s.body = body
				k = to
				if len(body) == 1 && body[0].k == "wait" && c.k == "not" {
					s.k, s.e = "until", c.a[0]
				}
				list = append(list, s)
				continue
			}
			if to > k && r.ins[to-1].op == opJump {
				// if and else, or an if whose last word is a jump of its own
				if x, ok := r.idx[int(r.ins[to-1].v)]; ok && x >= to && x <= e && (x > to || int(r.ins[to-1].v) != r.end) {
					body, err := r.block(k, to-1, out, top)
					if err == nil {
						if s.alt, err = r.block(to, x, out, top); err != nil {
							return nil, err
						}
						s.body, s.hasAlt = body, true
						k = x
						list = append(list, s)
						continue
					}
				}
			}
			body, err := r.block(k, to, out, top)
			if err != nil {
				return nil, err
			}
			s.body = body
			k = to
			list = append(list, s)
		case op == opJump:
			s := &gelStmt{k: "goto", target: int(n.v), at: n.at}
			switch int(n.v) {
			case out:
				s.k = "break"
			case top:
				s.k = "continue"
			case r.end:
				s.k = "return"
			default:
				return nil, shapeAt(n.at)
			}
			list = append(list, s)
		default:
			return nil, shapeAt(n.at)
		}
	}
	if len(st) > 0 {
		return nil, errShape
	}
	return list, nil
}

// settle decides what a bare number in the code stands for.
func (r *gelReader) settle(n *gelNode, t byte) {
	if n.k != "raw" {
		return
	}
	_, isText := r.g.texts[0].text[n.v]
	switch {
	case t == 'S' && isText, t == 0 && isText:
		n.k, n.typ = "text", 'S'
	case t == 'R' && int(n.v) < len(r.g.res):
		n.k, n.typ = "res", 'R'
	case t == 'N' || t == 0:
		n.k, n.typ = "num", 'N'
	default:
		panic("value")
	}
}

// ------------------------------------------------------------ writing text

type gelWriter struct {
	g      *Gex
	b      strings.Builder
	labels map[int]bool
}

func numText(v uint32) string {
	f := math.Float32frombits(v)
	if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
		panic("number")
	}
	return strconv.FormatFloat(float64(f), 'f', -1, 32)
}

// plain says that a condition is a bare value, where the compiler adds == true.
func (n *gelNode) plain() bool {
	switch n.k {
	case "call", "method", "var", "bool":
		return true
	}
	return false
}

// cond writes a condition.
func (w *gelWriter) cond(n *gelNode, prec int) string {
	if n.k == "bin" && n.s == "==" && n.a[0].plain() && n.a[1].k == "bool" && n.a[1].v == 1 {
		return w.expr(n.a[0], prec)
	}
	if n.plain() {
		panic("bare condition")
	}
	return w.expr(n, prec)
}

func (w *gelWriter) args(a []*gelNode) string {
	s := make([]string, len(a))
	for i, x := range a {
		s[i] = w.expr(x, 0)
	}
	return "(" + strings.Join(s, ", ") + ")"
}

// callName leaves the types out where the text of the call says enough.
func (w *gelWriter) callName(n *gelNode, args []*gelNode) string {
	full := w.g.name(n.h)
	base, _ := splitSig(full)
	if h, err := w.g.resolve(base, args); err == nil && h == n.h {
		return base
	}
	return full
}

func (w *gelWriter) expr(n *gelNode, prec int) string {
	switch n.k {
	case "num":
		return numText(n.v)
	case "text":
		return quoteVal(w.g.texts[0].text[n.v], true)
	case "res":
		return "<" + w.g.res[n.v] + ">"
	case "bool":
		if n.v > 1 {
			panic("bool")
		}
		return strconv.FormatBool(n.v == 1)
	case "var":
		return w.g.name(n.h)
	case "time":
		return "time"
	case "call":
		return w.callName(n, n.a) + w.args(n.a)
	case "method":
		m := len(n.a) - 1
		return w.expr(n.a[m], 9) + "." + w.callName(n, n.a[:m]) + w.args(n.a[:m])
	case "valid":
		return "valid(" + w.expr(n.a[0], 0) + ")"
	case "invalid":
		return "invalid(" + w.expr(n.a[0], 0) + ")"
	case "not":
		return "!" + w.cond(n.a[0], 8)
	case "neg":
		return "-" + w.expr(n.a[0], 8)
	case "bin":
		p := binPrec[n.s]
		var s string
		if p <= 2 {
			s = w.cond(n.a[0], p) + " " + n.s + " " + w.cond(n.a[1], p+1)
		} else {
			s = w.expr(n.a[0], p) + " " + n.s + " " + w.expr(n.a[1], p+1)
		}
		if p < prec {
			s = "(" + s + ")"
		}
		return s
	}
	panic("expression")
}

func (w *gelWriter) block(list []*gelStmt, depth int) {
	for _, s := range list {
		w.b.WriteString(strings.Repeat("    ", depth))
		w.stmt(s, depth)
		w.b.WriteByte('\n')
	}
}

func (w *gelWriter) braces(list []*gelStmt, depth int) {
	if len(list) == 1 && list[0].k == "block" {
		list = list[0].body // it has variables of its own
	}
	w.b.WriteString("{\n")
	w.block(list, depth+1)
	w.b.WriteString(strings.Repeat("    ", depth) + "}")
}

func (w *gelWriter) stmt(s *gelStmt, depth int) {
	put := func(f string, a ...any) { fmt.Fprintf(&w.b, f, a...) }
	switch s.k {
	case "expr":
		put("%s;", w.expr(s.e, 0))
	case "assign":
		put("%s = %s;", s.name, w.expr(s.e, 0))
	case "dec":
		put("%s %s", gelTypes[s.typ], s.name)
		if s.e != nil {
			put(" = %s", w.expr(s.e, 0))
		}
		put(";")
	case "wait", "cache", "break", "continue":
		put("%s;", s.k)
	case "sleep":
		put("sleep(%s);", w.expr(s.e, 0))
	case "start":
		put("start %s;", w.expr(s.e, 0))
	case "return":
		if s.e != nil {
			put("return %s;", w.expr(s.e, 0))
		} else {
			put("return;")
		}
	case "until":
		put("wait until (%s);", w.cond(s.e, 0))
	case "while":
		put("while (%s) ", w.cond(s.e, 0))
		w.braces(s.body, depth)
	case "block":
		w.braces([]*gelStmt{s}, depth)
	case "if":
		put("if (%s) ", w.cond(s.e, 0))
		w.braces(s.body, depth)
		if s.hasAlt {
			put(" else ")
			if len(s.alt) == 1 && s.alt[0].k == "if" {
				w.stmt(s.alt[0], depth)
			} else {
				w.braces(s.alt, depth)
			}
		}
	}
}

// ------------------------------------------------------------ reading text

type gelToken struct {
	k    byte // i name, n number, s text, r resource, p sign, 0 end
	s    string
	line int
}

type gelError struct {
	line int
	msg  string
}

func (e gelError) Error() string { return fmt.Sprintf("line %d: %s", e.line, e.msg) }

func gelFail(line int, f string, a ...any) { panic(gelError{line, fmt.Sprintf(f, a...)}) }

func isName(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func gelTokens(src string) []gelToken {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	var out []gelToken
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			e := strings.Index(src[i:], "*/")
			if e < 0 {
				gelFail(line, "this comment has no */")
			}
			line += strings.Count(src[i:i+e], "\n")
			i += e + 2
		case c == '"':
			e := i + 1
			for ; e < len(src) && src[e] != '"' && src[e] != '\n'; e++ {
				if src[e] == '\\' {
					e++
				}
			}
			if e >= len(src) || src[e] != '"' {
				gelFail(line, `this text has no closing "`)
			}
			v, _, err := takeVal(src[i : e+1])
			if err != nil {
				gelFail(line, "%v", err)
			}
			for _, r := range v {
				if r > 255 {
					gelFail(line, "the game has no letter %q", r)
				}
			}
			out = append(out, gelToken{'s', v, line})
			i = e + 1
		case c == '<' && resAt(src[i:]) > 0:
			e := i + resAt(src[i:])
			out = append(out, gelToken{'r', src[i+1 : e], line})
			i = e + 1
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			e := i
			for e < len(src) && (isName(src[e]) || src[e] == '.') {
				e++
			}
			out = append(out, gelToken{'n', src[i:e], line})
			i = e
		case isName(c):
			e := i
			for e < len(src) && (isName(src[e]) || strings.HasPrefix(src[e:], "::") || src[e] == ':' && src[e-1] == ':') {
				e++
			}
			// the types of the arguments may follow: Name|PN(
			if e < len(src) && src[e] == '|' {
				x := e + 1
				for x < len(src) && strings.IndexByte("NSRBP", src[x]) >= 0 {
					x++
				}
				if x > e+1 && x < len(src) && src[x] == '(' {
					e = x
				}
			}
			out = append(out, gelToken{'i', src[i:e], line})
			i = e
		default:
			two := ""
			if i+1 < len(src) {
				two = src[i : i+2]
			}
			switch two {
			case "==", "!=", "<=", ">=", "&&", "||":
				out = append(out, gelToken{'p', two, line})
				i += 2
				continue
			}
			if strings.IndexByte("+-*/<>=!(){},;.", c) < 0 {
				gelFail(line, "%q does not belong here", []rune(src[i:])[0])
			}
			out = append(out, gelToken{'p', string(c), line})
			i++
		}
	}
	return append(out, gelToken{0, "the end", line})
}

// resAt tells a resource <NAME.HOM> from a "less than": there is no space in
// it, and a sign follows it.
func resAt(s string) int {
	for i := 1; i < len(s); i++ {
		if s[i] == '>' {
			rest := strings.TrimLeft(s[i+1:], " \t\r\n")
			if rest == "" || strings.IndexByte(",);=!&|", rest[0]) >= 0 {
				return i
			}
			return 0
		}
		if s[i] <= ' ' || strings.IndexByte("<(),;\"=&|", s[i]) >= 0 {
			return 0
		}
	}
	return 0
}

type gelParser struct {
	t []gelToken
	i int
}

func (p *gelParser) peek() gelToken { return p.t[p.i] }
func (p *gelParser) next() gelToken {
	t := p.t[p.i]
	if t.k != 0 {
		p.i++
	}
	return t
}
func (p *gelParser) is(s string) bool {
	t := p.peek()
	return (t.k == 'p' || t.k == 'i') && t.s == s
}
func (p *gelParser) got(s string) bool {
	if p.is(s) {
		p.i++
		return true
	}
	return false
}
func (p *gelParser) want(s string) {
	if !p.got(s) {
		line := p.peek().line
		if s == ";" && p.i > 0 {
			line = p.t[p.i-1].line // it is missing at the end of that line
		}
		gelFail(line, "%s is missing before %s", s, strconv.Quote(p.peek().s))
	}
}

func typeWord(s string) byte {
	for c, w := range gelTypes {
		if w == s {
			return c
		}
	}
	return 0
}

var gelWords = map[string]bool{"if": true, "else": true, "while": true, "wait": true, "until": true, "sleep": true, "start": true, "return": true, "break": true, "continue": true, "cache": true,
	"true": true, "false": true, "valid": true, "invalid": true, "time": true, "number": true, "string": true, "resource": true, "bool": true, "pointer": true, "void": true}

func (p *gelParser) ident(what string) gelToken {
	t := p.next()
	if t.k != 'i' || strings.Contains(t.s, "|") {
		gelFail(t.line, "%s is missing before %q", what, t.s)
	}
	if gelWords[t.s] {
		gelFail(t.line, "%q is a word of the language, so it cannot be %s", t.s, what)
	}
	return t
}

func (p *gelParser) block() []*gelStmt {
	open := p.peek().line
	p.want("{")
	out := []*gelStmt{}
	for !p.got("}") {
		if p.peek().k == 0 {
			gelFail(open, "the block that opens here has no }")
		}
		if p.got(";") {
			continue
		}
		out = append(out, p.stmt())
	}
	return out
}

// body is a block, or a single statement without braces.
func (p *gelParser) body() []*gelStmt {
	if p.is("{") {
		return p.block()
	}
	return []*gelStmt{p.stmt()}
}

func (p *gelParser) stmt() *gelStmt {
	t := p.peek()
	s := &gelStmt{line: t.line}
	paren := func() *gelNode {
		p.want("(")
		e := p.expr(0)
		p.want(")")
		return e
	}
	if t.k == 'p' && t.s == "{" {
		s.k, s.body = "block", p.block()
		return s
	}
	if t.k == 'i' {
		switch t.s {
		case "if":
			p.i++
			s.k, s.e = "if", paren()
			s.body = p.body()
			if p.got("else") {
				s.hasAlt = true
				s.alt = p.body()
			}
			return s
		case "while":
			p.i++
			s.k, s.e = "while", paren()
			s.body = p.body()
			return s
		case "wait":
			p.i++
			s.k = "wait"
			if p.got("until") {
				s.k, s.e = "until", paren()
			}
			p.want(";")
			return s
		case "sleep":
			p.i++
			s.k, s.e = "sleep", paren()
			p.want(";")
			return s
		case "start":
			p.i++
			s.k, s.e = "start", p.expr(0)
			if s.e.k != "call" {
				gelFail(t.line, "start needs a function: start Name(…);")
			}
			p.want(";")
			return s
		case "return":
			p.i++
			s.k = "return"
			if !p.is(";") {
				s.e = p.expr(0)
			}
			p.want(";")
			return s
		case "break", "continue", "cache":
			p.i++
			s.k = t.s
			p.want(";")
			return s
		case "else":
			gelFail(t.line, "this else has no if before it")
		case "number", "string", "resource", "bool", "pointer":
			p.i++
			s.k, s.typ, s.name = "dec", typeWord(t.s), p.ident("a name").s
			if p.got("=") {
				s.e = p.expr(0)
			}
			p.want(";")
			return s
		}
		if n := p.t[p.i+1]; n.k == 'p' && n.s == "=" {
			s.k, s.name = "assign", p.ident("a name").s
			p.i++
			s.e = p.expr(0)
			p.want(";")
			return s
		}
	}
	s.k, s.e = "expr", p.expr(0)
	switch s.e.k { // the game's own code has a few lines such as -1; that do nothing
	case "var", "text", "res", "bool":
		gelFail(t.line, "this line does nothing: a statement is a call, an = or one of the words if, while, wait, sleep, start, return")
	}
	p.want(";")
	return s
}

func (p *gelParser) expr(prec int) *gelNode {
	a := p.unary()
	for {
		t := p.peek()
		q := binPrec[t.s]
		if t.k != 'p' || q == 0 || q < prec || q == prec && prec > 0 {
			return a
		}
		p.i++
		a = &gelNode{k: "bin", s: t.s, a: []*gelNode{a, p.expr(q)}, line: t.line}
	}
}

func (p *gelParser) unary() *gelNode {
	t := p.peek()
	switch {
	case p.got("!"):
		return &gelNode{k: "not", a: []*gelNode{p.unary()}, line: t.line}
	case p.got("-"):
		return &gelNode{k: "neg", a: []*gelNode{p.unary()}, line: t.line}
	}
	n := p.primary()
	for p.got(".") {
		m := p.next()
		if m.k != 'i' || !p.is("(") {
			gelFail(m.line, "after the . comes a function: thing.Name(…)")
		}
		n = &gelNode{k: "method", s: m.s, a: append(p.args(), n), line: m.line}
	}
	return n
}

func (p *gelParser) args() []*gelNode {
	p.want("(")
	a := []*gelNode{}
	for !p.got(")") {
		if len(a) > 0 {
			p.want(",")
		}
		a = append(a, p.expr(0))
	}
	return a
}

func (p *gelParser) primary() *gelNode {
	t := p.next()
	n := &gelNode{line: t.line}
	switch t.k {
	case 'n':
		f, err := strconv.ParseFloat(t.s, 32)
		if err != nil {
			gelFail(t.line, "%q is not a number", t.s)
		}
		n.k, n.v = "num", math.Float32bits(float32(f))
		return n
	case 's':
		n.k, n.s = "text", t.s
		return n
	case 'r':
		n.k, n.s = "res", t.s
		return n
	case 'p':
		if t.s == "(" {
			e := p.expr(0)
			p.want(")")
			return e
		}
	case 'i':
		switch t.s {
		case "true", "false":
			n.k = "bool"
			if t.s == "true" {
				n.v = 1
			}
			return n
		case "time":
			n.k = "time"
			return n
		case "valid", "invalid":
			n.k = t.s
			if n.a = p.args(); len(n.a) != 1 {
				gelFail(t.line, "%s takes one pointer", t.s)
			}
			return n
		}
		if p.is("(") {
			if b, _, _ := strings.Cut(t.s, "|"); gelWords[b] {
				gelFail(t.line, "%q does not belong here", t.s)
			}
			n.k, n.s, n.a = "call", t.s, p.args()
			return n
		}
		if gelWords[t.s] || strings.Contains(t.s, "|") {
			gelFail(t.line, "%q does not belong here", t.s)
		}
		n.k, n.s = "var", t.s
		return n
	}
	gelFail(t.line, "a value is missing before %q", t.s)
	return nil
}

// --------------------------------------------------------------- compiling

// resolve finds the function a call means, by its name and arguments.
func (g *Gex) resolve(name string, args []*gelNode) (uint32, error) {
	if strings.Contains(name, "|") {
		h := gelHash(name)
		if _, ok := g.texts[1].text[h]; !ok {
			return 0, fmt.Errorf("there is no function %s", name)
		}
		return h, nil
	}
	list := g.over[fmt.Sprintf("%s/%d", strings.ToLower(name), len(args))]
	var fit []string
	for _, s := range list {
		_, sig := splitSig(s)
		ok := true
		for i, a := range args {
			if a.typ != 0 && a.typ != sig[i] {
				ok = false
			}
		}
		if ok {
			fit = append(fit, s)
		}
	}
	switch {
	case len(fit) == 1:
		return gelHash(fit[0]), nil
	case len(fit) > 1:
		return 0, fmt.Errorf("the game has %s. Write the one you mean with its types, such as %s(…)", strings.Join(fit, " and "), fit[0])
	case len(list) == 1:
		_, sig := splitSig(list[0])
		for i, a := range args {
			if a.typ != 0 && a.typ != sig[i] {
				return 0, fmt.Errorf("argument %d of %s must be a %s, not a %s", i+1, name, gelTypes[sig[i]], gelTypes[a.typ])
			}
		}
	case len(list) > 1:
		return 0, fmt.Errorf("no %s takes these arguments. The game has %s", name, strings.Join(list, ", "))
	}
	for n := 0; n < 16; n++ {
		if l := g.over[fmt.Sprintf("%s/%d", strings.ToLower(name), n)]; len(l) > 0 {
			_, sig := splitSig(l[0])
			w := []string{}
			for _, c := range []byte(sig) {
				w = append(w, gelTypes[c])
			}
			return 0, fmt.Errorf("%s takes %d: (%s), not %d", name, n, strings.Join(w, ", "), len(args))
		}
	}
	return 0, fmt.Errorf("there is no function %s", name)
}

type gelLoop struct {
	top   int
	outs  []int
	depth int
}

type gelCompiler struct {
	g      *Gex
	c      []byte
	scopes []map[uint32]byte
	loops  []*gelLoop
	ret    byte
	rets   []int // jumps to the end
	name   uint32
	loads  bool
	params int
}

func (c *gelCompiler) op(op byte, v ...uint32) {
	c.c = append(c.c, op)
	for _, x := range v {
		c.c = binary.LittleEndian.AppendUint32(c.c, x)
	}
}

func (c *gelCompiler) jump() int { c.op(opJump, 0); return len(c.c) }
func (c *gelCompiler) land(from, to int) {
	binary.LittleEndian.PutUint32(c.c[from-4:], uint32(int32(to-from)))
}

func (c *gelCompiler) lookup(h uint32) (byte, bool) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if t, ok := c.scopes[i][h]; ok {
			return t, true
		}
	}
	t, ok := c.g.vars[h]
	return t, ok
}

// check finds the names and types, from the inside out.
func (c *gelCompiler) check(n *gelNode) byte {
	for _, a := range n.a {
		c.check(a)
	}
	need := func(a *gelNode, t byte, what string) {
		if a.typ != 0 && a.typ != t {
			gelFail(n.line, "%s needs a %s here, not a %s", what, gelTypes[t], gelTypes[a.typ])
		}
	}
	switch n.k {
	case "num", "neg", "time":
		if n.k == "neg" {
			need(n.a[0], 'N', "-")
		}
		n.typ = 'N'
	case "text":
		n.typ = 'S'
	case "res":
		n.typ = 'R'
	case "bool", "not":
		n.typ = 'B'
	case "valid", "invalid":
		need(n.a[0], 'P', n.k)
		n.a[0].typ = 'P'
		n.typ = 'B'
	case "var":
		n.h = gelHash(n.s)
		t, ok := c.lookup(n.h)
		if !ok {
			gelFail(n.line, "there is no variable %s. Write its type to make one: number %s = 0;", n.s, n.s)
		}
		n.typ = t
	case "call", "method":
		a := n.a
		if n.k == "method" {
			m := n.a[len(n.a)-1]
			need(m, 'P', "."+n.s)
			m.typ = 'P'
			a = n.a[:len(n.a)-1]
		}
		h, err := c.g.resolve(n.s, a)
		if err != nil {
			gelFail(n.line, "%v", err)
		}
		n.h = h
		_, sig := splitSig(c.g.name(h))
		if len(sig) != len(a) {
			gelFail(n.line, "%s takes %d arguments, not %d", n.s, len(sig), len(a))
		}
		for i, x := range a {
			need(x, sig[i], n.s)
		}
		n.typ = c.g.returnType(h, n.k == "method")
	case "bin":
		a, b := n.a[0], n.a[1]
		switch p := binPrec[n.s]; {
		case p <= 2:
			n.typ = 'B'
		case p >= 5:
			need(a, 'N', n.s)
			need(b, 'N', n.s)
			n.typ = 'N'
		default:
			if a.typ != 0 && b.typ != 0 && a.typ != b.typ {
				gelFail(n.line, "%s compares a %s with a %s", n.s, gelTypes[a.typ], gelTypes[b.typ])
			}
			if p == 4 {
				need(a, 'N', n.s)
				need(b, 'N', n.s)
			}
			n.typ = 'B'
		}
	}
	return n.typ
}

func (c *gelCompiler) cond(n *gelNode) {
	if n.plain() {
		if n.typ != 0 && n.typ != 'B' {
			gelFail(n.line, "a condition needs a comparison, such as == 1; this is a %s", gelTypes[n.typ])
		}
		c.emit(n)
		c.c = append(c.c, opBool, 1)
		c.op(0x11)
		return
	}
	if n.typ != 'B' && n.typ != 0 {
		gelFail(n.line, "a condition needs a comparison, such as == 1")
	}
	c.emit(n)
}

func (c *gelCompiler) emit(n *gelNode) {
	switch n.k {
	case "num":
		c.op(opNum, n.v)
	case "text":
		h, err := c.g.texts[0].add(n.s)
		if err != nil {
			gelFail(n.line, "%v", err)
		}
		c.op(opNum, h)
	case "res":
		c.op(opNum, c.g.addRes(n.s))
	case "bool":
		c.c = append(c.c, opBool, byte(n.v))
	case "time":
		c.op(opTime)
	case "var":
		if n.typ == 'P' {
			c.op(opPtr, n.h)
		} else {
			c.op(opVar, n.h)
		}
	case "call", "method":
		for _, a := range n.a {
			c.emit(a)
		}
		if n.k == "method" {
			c.op(opCallClass, n.h)
		} else {
			c.op(opCall, n.h)
		}
	case "neg":
		c.emit(n.a[0])
		c.op(opNeg)
	case "not":
		c.cond(n.a[0])
		c.op(opNot)
	case "valid":
		c.emit(n.a[0])
		c.op(opValid)
	case "invalid":
		c.emit(n.a[0])
		c.op(opInvalid)
	case "bin":
		if binPrec[n.s] <= 2 {
			c.cond(n.a[0])
			c.cond(n.a[1])
			c.op(binOp[n.s])
			return
		}
		c.emit(n.a[0])
		c.emit(n.a[1])
		op := binOp[n.s]
		if n.a[0].typ == 'P' || n.a[1].typ == 'P' {
			op += opPtrEq - 0x11
		}
		c.op(op)
	}
}

func (c *gelCompiler) value(e *gelNode, t byte, line int, what string) {
	c.check(e)
	if e.typ != 0 && t != 0 && e.typ != t {
		gelFail(line, "%s is a %s, so it cannot be a %s", what, gelTypes[t], gelTypes[e.typ])
	}
	c.emit(e)
}

func (c *gelCompiler) block(list []*gelStmt) {
	own := false // a block with variables of its own gets a scope
	for _, s := range list {
		own = own || s.k == "dec"
	}
	if own {
		c.op(opScope)
	}
	c.scopes = append(c.scopes, map[uint32]byte{})
	c.list(list)
	c.scopes = c.scopes[:len(c.scopes)-1]
	if own {
		c.op(opEndScope)
	}
}

func (c *gelCompiler) list(list []*gelStmt) {
	for _, s := range list {
		c.stmt(s)
	}
}

func (c *gelCompiler) declare(name string, t byte, line int) uint32 {
	h := gelHash(name)
	top := c.scopes[len(c.scopes)-1]
	if old, ok := top[h]; ok && old != t { // twice the same is in the game's own
		gelFail(line, "there is already a variable %s", name)
	}
	if old, ok := c.g.texts[1].text[h]; !ok {
		if _, err := c.g.texts[1].add(name); err != nil {
			gelFail(line, "%v", err)
		}
	} else if !strings.EqualFold(old, name) {
		gelFail(line, "%s has the same number as %s in the game; use another name", name, old)
	}
	top[h] = t
	c.op(opDec+byte(strings.IndexByte("NSRBP", t)), h)
	return h
}

func (c *gelCompiler) stmt(s *gelStmt) {
	switch s.k {
	case "expr":
		c.check(s.e)
		c.emit(s.e)
		if s.e.typ == 'P' {
			c.op(opPopPtr)
		} else {
			c.op(opPop)
		}
	case "assign":
		h := gelHash(s.name)
		t, ok := c.lookup(h)
		if !ok {
			gelFail(s.line, "there is no variable %s. Write its type to make one: number %s = 0;", s.name, s.name)
		}
		c.value(s.e, t, s.line, s.name)
		c.op(opAssign, h)
	case "dec":
		h := c.declare(s.name, s.typ, s.line)
		if s.e != nil {
			c.value(s.e, s.typ, s.line, s.name)
			c.op(opAssign, h)
		}
	case "wait":
		c.op(opWait)
	case "cache":
		c.loads = true
		c.op(opCache, c.name)
	case "sleep":
		c.value(s.e, 'N', s.line, "the time")
		c.op(opSleep)
	case "start":
		c.check(s.e)
		if _, ok := c.g.byName[s.e.h]; !ok {
			gelFail(s.line, "%s is part of the program, and only script functions can be started", s.e.s)
		}
		for _, a := range s.e.a {
			c.emit(a)
		}
		c.op(opRun, s.e.h, uint32(len(s.e.a)))
	case "return":
		if s.e != nil {
			if c.ret == 'V' { // some of the game's own do this with a call
				if c.check(s.e) != 0 && s.e.typ != 'V' {
					gelFail(s.line, "a void function returns nothing: return;")
				}
				c.emit(s.e)
			} else {
				c.value(s.e, c.ret, s.line, "what this function returns")
			}
			c.op(opReturn)
			return
		}
		c.rets = append(c.rets, c.jump())
	case "break", "continue":
		if len(c.loops) == 0 {
			gelFail(s.line, "%s only works in a while", s.k)
		}
		l := c.loops[len(c.loops)-1]
		if s.k == "break" {
			l.outs = append(l.outs, c.jump())
		} else {
			c.land(c.jump(), l.top)
		}
	case "until":
		top := len(c.c)
		c.check(s.e)
		c.cond(s.e)
		c.op(opNot)
		c.op(opIf)
		out := c.jump()
		c.op(opWait)
		c.land(c.jump(), top)
		c.land(out, len(c.c))
	case "while":
		l := &gelLoop{top: len(c.c)}
		c.check(s.e)
		c.cond(s.e)
		c.op(opIf)
		l.outs = append(l.outs, c.jump())
		c.loops = append(c.loops, l)
		c.block(s.body)
		c.loops = c.loops[:len(c.loops)-1]
		c.land(c.jump(), l.top)
		for _, o := range l.outs {
			c.land(o, len(c.c))
		}
	case "block":
		c.block(s.body)
	case "if":
		c.check(s.e)
		c.cond(s.e)
		c.op(opIf)
		no := c.jump()
		c.block(s.body)
		if s.hasAlt {
			end := c.jump()
			c.land(no, len(c.c))
			c.block(s.alt)
			c.land(end, len(c.c))
		} else {
			c.land(no, len(c.c))
		}
	}
}

type gelFunc struct {
	name   string // with its types: Door_Open|PP
	ret    byte
	params []gelParam
	body   []*gelStmt
	line   int
}

func parseGel(src string) (f *gelFunc, err error) {
	defer func() {
		if x := recover(); x != nil {
			e, ok := x.(gelError)
			if !ok {
				panic(x)
			}
			f, err = nil, e
		}
	}()
	p := &gelParser{t: gelTokens(src)}
	f = &gelFunc{}
	t := p.next()
	f.line = t.line
	if f.ret = typeWord(t.s); t.k != 'i' || f.ret == 0 {
		gelFail(t.line, "a function starts with what it returns: void Name(…)")
	}
	name := p.ident("the name of the function").s
	p.want("(")
	sig := ""
	for !p.got(")") {
		if len(f.params) > 0 {
			p.want(",")
		}
		t := p.next()
		q := gelParam{typ: typeWord(t.s)}
		if t.k != 'i' || q.typ == 0 || q.typ == 'V' {
			gelFail(t.line, "an argument needs a type: number, string, resource, bool or pointer")
		}
		if !p.is(",") && !p.is(")") {
			q.name = p.ident("a name").s
		}
		f.params = append(f.params, q)
		sig += string(q.typ)
	}
	f.name = name
	if sig != "" {
		f.name += "|" + sig
	}
	f.body = p.block()
	if t := p.next(); t.k != 0 {
		gelFail(t.line, "only one function goes here, and %q comes after its last }", t.s)
	}
	return f, nil
}

// announce makes a function known, so others can call it before it is built.
func (g *Gex) announce(f *gelFunc) error {
	h := gelHash(f.name)
	if i, ok := g.byName[h]; ok {
		if have := g.fns[i].returns(); have != f.ret {
			return gelError{f.line, fmt.Sprintf("%s must stay a %s function, as others call it", f.name, gelTypes[have])}
		}
		return nil
	}
	if g.calls[h] {
		return gelError{f.line, fmt.Sprintf("%s is part of the program, so a script cannot replace it", f.name)}
	}
	if err := g.put(f.name, uint32(strings.IndexByte("NSRBPV", f.ret)), []byte{opEnd}, false); err != nil {
		return err
	}
	g.calls[h] = true
	if f.ret == 'P' {
		g.ptr[[2]uint32{h, 0}] = true
	}
	base, sig := splitSig(f.name)
	k := fmt.Sprintf("%s/%d", strings.ToLower(base), len(sig))
	g.over[k] = append(append([]string{}, g.over[k]...), f.name)
	return nil
}

func (g *Gex) compileGel(f *gelFunc) (code []byte, loads bool, err error) {
	defer func() {
		if x := recover(); x != nil {
			e, ok := x.(gelError)
			if !ok {
				panic(x)
			}
			code, err = nil, e
		}
	}()
	c := &gelCompiler{g: g, ret: f.ret, name: gelHash(f.name), scopes: []map[uint32]byte{{}}}
	own := false
	for _, p := range f.params {
		own = own || p.name != ""
	}
	for _, s := range f.body {
		own = own || s.k == "dec"
	}
	if own {
		c.op(opScope)
	}
	for i := len(f.params) - 1; i >= 0; i-- {
		switch p := f.params[i]; {
		case p.name != "":
			c.op(opAssign, c.declare(p.name, p.typ, f.line))
		case p.typ == 'P':
			c.op(opPopPtr)
		default:
			c.op(opPop)
		}
	}
	c.list(f.body)
	for _, r := range c.rets {
		c.land(r, len(c.c))
	}
	if own {
		c.op(opEndScope)
	}
	c.op(opEnd)
	return c.c, c.loads, nil
}
