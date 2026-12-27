package main

// Strings.N.dat: u16 version, u16 groups, table of (u16 group, u16 count,
// u32 offset, u32 size); a group is (u16 id, u16 chars, u32 offset) records
// followed by NUL-terminated UTF-16LE text.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

type strItem struct {
	ID   uint16
	Text string
}
type strGroup struct {
	ID    uint16
	Items []strItem
}
type StringBank struct {
	Version uint16
	Groups  []strGroup
}

func parseStrings(b []byte) (*StringBank, error) {
	bad := errors.New("not a Strings file")
	if len(b) < 4 {
		return nil, bad
	}
	le := binary.LittleEndian
	s := &StringBank{Version: le.Uint16(b)}
	n := int(le.Uint16(b[2:]))
	if 4+12*n > len(b) {
		return nil, bad
	}
	for i := 0; i < n; i++ {
		t := b[4+12*i:]
		g := strGroup{ID: le.Uint16(t)}
		cnt, off := int(le.Uint16(t[2:])), int(le.Uint32(t[4:]))
		base := off + 8*cnt
		if off < 0 || base > len(b) {
			return nil, bad
		}
		for j := 0; j < cnt; j++ {
			r := b[off+8*j:]
			ln, so := int(le.Uint16(r[2:])), int(le.Uint32(r[4:]))
			if base+so < 0 || base+so+2*ln > len(b) {
				return nil, bad
			}
			u := make([]uint16, ln)
			for k := range u {
				u[k] = le.Uint16(b[base+so+2*k:])
			}
			g.Items = append(g.Items, strItem{le.Uint16(r), string(utf16.Decode(u))})
		}
		s.Groups = append(s.Groups, g)
	}
	return s, nil
}

func (s *StringBank) build() ([]byte, error) {
	le := binary.LittleEndian
	head := le.AppendUint16(nil, s.Version)
	head = le.AppendUint16(head, uint16(len(s.Groups)))
	var body []byte
	off := 4 + 12*len(s.Groups)
	for _, g := range s.Groups {
		var recs, strs []byte
		for _, it := range g.Items {
			u := utf16.Encode([]rune(it.Text))
			if len(u) > 0xFFFF {
				return nil, fmt.Errorf("text %d/%d is too long", g.ID, it.ID)
			}
			recs = le.AppendUint16(recs, it.ID)
			recs = le.AppendUint16(recs, uint16(len(u)))
			recs = le.AppendUint32(recs, uint32(len(strs)))
			for _, c := range u {
				strs = le.AppendUint16(strs, c)
			}
			strs = append(strs, 0, 0)
		}
		head = le.AppendUint16(head, g.ID)
		head = le.AppendUint16(head, uint16(len(g.Items)))
		head = le.AppendUint32(head, uint32(off+len(body)))
		head = le.AppendUint32(head, uint32(len(recs)+len(strs)))
		body = append(append(body, recs...), strs...)
	}
	return append(head, body...), nil
}

func (s *StringBank) find(key string) *strItem {
	for i := range s.Groups {
		g := &s.Groups[i]
		if !strings.HasPrefix(key, fmt.Sprintf("%d/", g.ID)) {
			continue
		}
		for j := range g.Items {
			if key == fmt.Sprintf("%d/%d", g.ID, g.Items[j].ID) {
				return &g.Items[j]
			}
		}
	}
	return nil
}

// byID maps text numbers, as used in "Item Name", to texts.
func (s *StringBank) byID() map[int]string {
	m := map[int]string{}
	for _, g := range s.Groups {
		for _, it := range g.Items {
			if _, ok := m[int(it.ID)]; !ok {
				m[int(it.ID)] = it.Text
			}
		}
	}
	return m
}

func isStringsFile(name string) bool {
	l := strings.ToLower(name)
	return strings.HasPrefix(l, "strings.") && strings.HasSuffix(l, ".dat")
}
