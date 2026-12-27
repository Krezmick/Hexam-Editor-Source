package main

// Files of the game as they are, saved to look at or to work on elsewhere:
// one by itself, or the animation table of somebody with the animations it
// names and the models that go with them.

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

const bundleMax = 200 << 20 // of the files in it, before they are packed

func (g *Game) originalFile(name string) ([]byte, error) {
	h, err := entryHash(name)
	if err != nil {
		return nil, err
	}
	return g.entry(h)
}

// fileOfRef finds the file that a table means. Tables leave the end of the
// name out, and a type of resource can have different ones.
func (g *Game) fileOfRef(ref string, ends ...string) (name string, data []byte, ok bool) {
	if i := strings.LastIndexByte(ref, ':'); i >= 0 {
		ref = ref[:i]
	}
	if ref == "" {
		return "", nil, false
	}
	try := []string{ref}
	base := strings.TrimSuffix(ref, filepath.Ext(ref))
	for _, e := range ends {
		try = append(try, base+e)
	}
	for _, n := range try {
		if d, err := g.entry(nameHash(n)); err == nil {
			return n, d, true
		}
	}
	return ref, nil, false
}

// animationSet packs an animation table with what it names.
func (g *Game) animationSet(name string) ([]byte, error) {
	table, err := g.originalFile(name)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(filepath.Ext(name), ".ani") || !looksTagged(table) {
		return nil, errors.New("this is not an animation table")
	}
	nodes, err := parseTagged(table)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	total, note, had := 0, "", map[string]bool{}
	add := func(n string, d []byte) error {
		if total += len(d); total > bundleMax {
			return errors.New("these files are too large together, save them one by one")
		}
		had[strings.ToUpper(n)] = true
		w, err := z.Create(safeName(n))
		if err == nil {
			_, err = w.Write(d)
		}
		return err
	}
	if err := add(name, table); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var walk func(fs []*Field) error
	walk = func(fs []*Field) error {
		for _, f := range fs {
			if err := walk(f.Kids); err != nil {
				return err
			}
			key := strings.ToUpper(f.Value)
			if f.Kind != "ref" || f.Value == "" || seen[key] || !strings.Contains(f.Name, "Animation") {
				continue
			}
			seen[key] = true
			n, d, ok := g.fileOfRef(f.Value, ".CLM", ".HOM")
			if !ok {
				note += "not found: " + f.Value + "\r\n"
			} else if !had[strings.ToUpper(n)] {
				if err := add(n, d); err != nil {
					return err
				}
				note += fmt.Sprintf("%08x %s\r\n", nameHash(n), n)
			}
		}
		return nil
	}
	if err := walk(fieldsOf(nodes)); err != nil {
		return nil, err
	}
	// PC_BUKI.ANI goes with BUKI.HOM and BUKI_*.HOM
	who := strings.ToUpper(strings.TrimSuffix(name, filepath.Ext(name)))
	if _, w, ok := strings.Cut(who, "_"); ok {
		who = strings.TrimSuffix(strings.TrimSuffix(w, "_TSA"), "_HYPNO")
	}
	var models []string
	for h, n := range g.names {
		if u := strings.ToUpper(n); u == who+".HOM" || strings.HasPrefix(u, who+"_") && strings.HasSuffix(u, ".HOM") {
			if g.sizeOf(h) > 0 {
				models = append(models, n)
			}
		}
	}
	sort.Strings(models)
	for _, n := range models[:min(len(models), 12)] {
		if d, err := g.entry(nameHash(n)); err == nil && !had[strings.ToUpper(n)] {
			if err := add(n, d); err != nil {
				return nil, err
			}
			note += "model: " + n + "\r\n"
		}
	}
	if err := add("contents.txt", []byte(note)); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
