package main

// Files changed in a hex editor. The game takes a text from where the word
// "string" ends, as many bytes as "length" says, and stops at a zero. It does
// not mind when a longer name runs into the bytes behind it, or when sizes no
// longer fit. So such files work in the game although they are not well formed.
// Here they are read the same way, with the original as the guide.

import (
	"bytes"
	"encoding/binary"
)

// placed is a value of the original and where its bytes are.
type placed struct {
	n        *Node
	from, to int // the whole node, with its header
	val      int // where the value begins; for a text, the characters
	text     bool
}

func placesOf(ns []*Node, at int, out *[]placed) int {
	for _, n := range ns {
		if n.rest {
			at += len(n.Val)
			continue
		}
		from := at
		at += 4 + len(n.Name) + 1
		if isText(n) {
			// length: 4 bytes size, "length", 0, 4 bytes; string: 4 bytes size, "string", 0
			v := at + 4 + 7 + 4 + 4 + 7
			at = v + len(n.Kids[1].Val)
			*out = append(*out, placed{n, from, at, v, true})
			continue
		}
		if n.Leaf {
			v := at
			at += len(n.Val)
			*out = append(*out, placed{n, from, at, v, false})
			continue
		}
		at = placesOf(n.Kids, at, out)
	}
	return at
}

// textAt reads a name or text up to its zero. ok is false when it does not
// look like one.
func textAt(d []byte, at int) (s []byte, ok bool) {
	for i := at; i < len(d) && i-at < 256; i++ {
		if d[i] == 0 {
			return d[at:i], true
		}
		if d[i] < 0x20 || d[i] == 0x7f {
			return nil, false
		}
	}
	return nil, false
}

// repairInPlace handles bytes typed over the old ones, which moves nothing.
// It returns the file as it should have been written.
func repairInPlace(o, d []byte) ([]byte, bool) {
	if len(o) != len(d) {
		return nil, false
	}
	tree, err := parseTagged(o)
	if err != nil {
		return nil, false
	}
	var ps []placed
	placesOf(tree, 0, &ps)
	known := make([]bool, len(o)) // bytes whose difference is understood
	mark := func(a, b int) {
		for i := a; i < b && i < len(known); i++ {
			known[i] = true
		}
	}
	over := 0 // end of a text that ran into what follows
	for _, p := range ps {
		if p.from < over && p.val < over {
			mark(p.from, p.to)
			continue // written over, so the original stands
		}
		if !p.text {
			if p.to <= over {
				continue
			}
			p.n.Val = append([]byte{}, d[p.val:p.to]...)
			mark(p.val, p.to)
			continue
		}
		s, ok := textAt(d, p.val)
		if !ok {
			if bytes.Equal(o[p.from:p.to], d[p.from:p.to]) {
				continue
			}
			return nil, false
		}
		if setText(p.n, latin1(s)) != nil {
			return nil, false
		}
		mark(p.from, max(p.to, p.val+len(s)+1))
		if e := p.val + len(s) + 1; e > p.to {
			over = e
			// The header that was hit belongs to the next value; all of it is lost.
		}
	}
	for i := range o {
		if o[i] != d[i] && !known[i] {
			return nil, false
		}
	}
	return buildTagged(tree), true
}

// parseLoose reads as much as it can: what cannot be read at the end of a
// group is kept as left-over bytes.
func parseLoose(b []byte, depth int) (out []*Node, bad int) {
	rest := func(o int) []*Node {
		return append(out, &Node{Leaf: true, rest: true, Val: append([]byte{}, b[o:]...)})
	}
	for o := 0; o < len(b); {
		if o+5 > len(b) || depth > 64 {
			return rest(o), bad + 1
		}
		raw := binary.LittleEndian.Uint32(b[o:])
		size := int(raw &^ leafBit)
		if size < 5 || size > len(b)-o {
			return rest(o), bad + 1
		}
		z := bytes.IndexByte(b[o+4:o+size], 0)
		if z < 0 || z > 255 || !isWord(b[o+4:o+4+z]) {
			return rest(o), bad + 1
		}
		n := &Node{Name: string(b[o+4 : o+4+z])}
		body := b[o+5+z : o+size]
		if raw&leafBit != 0 {
			n.Leaf, n.Val = true, append([]byte{}, body...)
		} else {
			var k int
			n.Kids, k = parseLoose(body, depth+1)
			bad += k
		}
		out = append(out, n)
		o += size
	}
	return out, bad
}

// repairByName handles files in which sizes were changed as well: every value
// of the original is looked up by its name. It gives up when the file has
// something the original does not have, because that would be lost.
func repairByName(o, d []byte) ([]byte, bool) {
	tree, err := parseTagged(o)
	if err != nil {
		return nil, false
	}
	got, _ := parseLoose(d, 0)
	missing, all := 0, 0
	var walk func(a, b []*Node) bool
	walk = func(a, b []*Node) bool {
		j := 0
		for _, x := range a {
			if x.rest {
				continue
			}
			all++
			k := j
			for k < len(b) && (b[k].rest || b[k].Name != x.Name) {
				k++
			}
			if k == len(b) {
				missing++
				continue
			}
			for ; j < k; j++ {
				if !b[j].rest {
					return false
				}
			}
			y := b[k]
			j = k + 1
			switch {
			case isText(x):
				if y.Leaf {
					return false
				}
				for _, s := range y.Kids {
					if s.Name == "string" && s.Leaf {
						t, ok := textAt(append(s.Val[:len(s.Val):len(s.Val)], 0), 0)
						if !ok || setText(x, latin1(t)) != nil {
							return false
						}
					}
				}
			case x.Leaf:
				if !y.Leaf || len(y.Val) != len(x.Val) {
					return false
				}
				x.Val = y.Val
			default:
				if y.Leaf || !walk(x.Kids, y.Kids) {
					return false
				}
			}
		}
		for ; j < len(b); j++ {
			if !b[j].rest {
				return false
			}
		}
		return true
	}
	if !walk(tree, got) || missing*50 > all {
		return nil, false
	}
	return buildTagged(tree), true
}

// readable returns d in good form: as it is, or repaired with the original.
func readable(o, d []byte) ([]byte, bool) {
	if t, err := parseTagged(d); err == nil && o != nil {
		if a, err := parseTagged(o); err != nil || sameShape(a, t) || !looksTagged(o) {
			return d, true
		}
	}
	if o != nil && looksTagged(o) {
		if r, ok := repairInPlace(o, d); ok {
			return r, true
		}
		if r, ok := repairByName(o, d); ok {
			return r, true
		}
	}
	_, err := parseTagged(d)
	return d, err == nil
}

// diffAny writes the difference of one file as values or texts, if it can.
func diffAny(m *Mod, name string, o, d []byte) bool {
	if diffData(m, name, o, d) || diffText(m, name, o, d) || diffXML(m, name, o, d) {
		return true
	}
	if o == nil || !looksTagged(o) {
		return false
	}
	for _, f := range []func(o, d []byte) ([]byte, bool){repairInPlace, repairByName} {
		if r, ok := f(o, d); ok && diffData(m, name, o, r) {
			return true
		}
	}
	return false
}
