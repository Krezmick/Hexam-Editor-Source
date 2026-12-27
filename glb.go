package main

// Models as .glb files (glTF 2.0), which Blender and most other programs open
// and save. The game counts x the other way round, so x is mirrored, and with
// it the way round of every triangle.

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type glbMesh struct {
	name    string // of the material
	mat     int    // of the model, or -1
	skinned bool
	corners []corner
	index   []int
}

type glbShape struct{ meshes []*glbMesh }

type mat4 [16]float64 // points in front: p' = p * m, as glTF keeps them too

func (a mat4) times(b mat4) (m mat4) {
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			for k := 0; k < 4; k++ {
				m[4*i+j] += a[4*i+k] * b[4*k+j]
			}
		}
	}
	return
}

func (a mat4) point(p [3]float32) (o [3]float64) {
	for k := range o {
		o[k] = float64(p[0])*a[k] + float64(p[1])*a[4+k] + float64(p[2])*a[8+k] + a[12+k]
	}
	return
}

func (a mat4) way(p [3]float32) (o [3]float64) {
	for k := range o {
		o[k] = float64(p[0])*a[k] + float64(p[1])*a[4+k] + float64(p[2])*a[8+k]
	}
	return
}

func (a mat4) back() (mat4, bool) { // for matrices without perspective
	d := a[0]*(a[5]*a[10]-a[6]*a[9]) - a[1]*(a[4]*a[10]-a[6]*a[8]) + a[2]*(a[4]*a[9]-a[5]*a[8])
	if math.Abs(d) < 1e-18 || d != d {
		return a, false
	}
	m := mat4{(a[5]*a[10] - a[6]*a[9]) / d, (a[2]*a[9] - a[1]*a[10]) / d, (a[1]*a[6] - a[2]*a[5]) / d, 0,
		(a[6]*a[8] - a[4]*a[10]) / d, (a[0]*a[10] - a[2]*a[8]) / d, (a[2]*a[4] - a[0]*a[6]) / d, 0,
		(a[4]*a[9] - a[5]*a[8]) / d, (a[1]*a[8] - a[0]*a[9]) / d, (a[0]*a[5] - a[1]*a[4]) / d, 0, 0, 0, 0, 1}
	for k := 0; k < 3; k++ {
		m[12+k] = -(a[12]*m[k] + a[13]*m[4+k] + a[14]*m[8+k])
	}
	return m, true
}

// mirrored turns x round, before and after.
func (a mat4) mirrored() mat4 {
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			if (i == 0) != (j == 0) {
				a[4*i+j] = -a[4*i+j]
			}
		}
	}
	return a
}

// places are where the joints are while the body stands as it was made.
func (s *shape) places() (l []mat4) {
	for j := 0; j < s.joints; j++ {
		var m mat4
		for k := range m {
			m[k] = float64(s.rest[16*j+k])
		}
		b, ok := m.back()
		if !ok {
			b = identity
		}
		l = append(l, b)
	}
	return
}

// plain takes the size out of a place, and leaves where it is and how it is
// turned. Other programs do not keep the size of a bone that rests.
func (a mat4) plain() mat4 {
	row := func(i int) [3]float32 {
		l := math.Sqrt(a[4*i]*a[4*i] + a[4*i+1]*a[4*i+1] + a[4*i+2]*a[4*i+2])
		if l < 1e-12 {
			return [3]float32{}
		}
		return [3]float32{float32(a[4*i] / l), float32(a[4*i+1] / l), float32(a[4*i+2] / l)}
	}
	x, y := row(0), row(1)
	dot := x[0]*y[0] + x[1]*y[1] + x[2]*y[2]
	if x == [3]float32{} || y == [3]float32{} || dot > .99 || dot < -.99 {
		x, y, dot = [3]float32{1, 0, 0}, [3]float32{0, 1, 0}, 0
	}
	y = unit([3]float32{y[0] - dot*x[0], y[1] - dot*x[1], y[2] - dot*x[2]})
	z := [3]float32{x[1]*y[2] - x[2]*y[1], x[2]*y[0] - x[0]*y[2], x[0]*y[1] - x[1]*y[0]}
	m := identity
	for i, r := range [3][3]float32{x, y, z} {
		for k, v := range r {
			m[4*i+k] = float64(v)
		}
	}
	copy(m[12:15], a[12:15])
	return m
}

var identity = mat4{0: 1, 5: 1, 10: 1, 15: 1}

type glbView struct {
	Buffer     int `json:"buffer"`
	ByteOffset int `json:"byteOffset"`
	ByteLength int `json:"byteLength"`
	ByteStride int `json:"byteStride,omitempty"`
	Target     int `json:"target,omitempty"`
}
type glbAccessor struct {
	BufferView    *int            `json:"bufferView,omitempty"`
	ByteOffset    int             `json:"byteOffset,omitempty"`
	ComponentType int             `json:"componentType"`
	Normalized    bool            `json:"normalized,omitempty"`
	Count         int             `json:"count"`
	Type          string          `json:"type"`
	Min           []float32       `json:"min,omitempty"`
	Max           []float32       `json:"max,omitempty"`
	Sparse        json.RawMessage `json:"sparse,omitempty"`
}

// writeGLB saves a model with its skeleton and its pictures. joints may be nil,
// then the bones have only numbers.
func writeGLB(name string, s *shape, joints []homJoint, textures []string, picture func(string) []byte) ([]byte, error) {
	return writeGLBWith(name, s, joints, textures, picture, nil)
}

// glbAnim is where all bones are in each picture, beside the ones they hang on.
type glbAnim struct {
	name  string
	times []float32
	poses [][][10]float32 // by bone and picture
}

func writeGLBWith(name string, s *shape, joints []homJoint, textures []string, picture func(string) []byte, anim *glbAnim) ([]byte, error) {
	var bin []byte
	views, accessors := []glbView{}, []glbAccessor{}
	view := func(b []byte, target int) int {
		for len(bin)&3 != 0 {
			bin = append(bin, 0)
		}
		views = append(views, glbView{ByteOffset: len(bin), ByteLength: len(b), Target: target})
		bin = append(bin, b...)
		return len(views) - 1
	}
	accessor := func(b []byte, target, typ, count int, kind string, norm bool) int {
		v := view(b, target)
		accessors = append(accessors, glbAccessor{BufferView: &v, ComponentType: typ, Count: count, Type: kind, Normalized: norm})
		return len(accessors) - 1
	}
	f32 := func(b []byte, v ...float32) []byte {
		for _, x := range v {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
		}
		return b
	}
	images, texs, mats := []obj{}, []obj{}, []obj{}
	seen := map[string]int{}
	for i := 0; i < s.mats; i++ {
		t := ""
		if i < len(textures) {
			t = textures[i]
		}
		short := strings.TrimSuffix(t, filepath.Ext(t))
		m := obj{"name": strings.TrimSpace(fmt.Sprintf("m%d %s", i, short)), "doubleSided": true}
		look := obj{"metallicFactor": 0.0, "roughnessFactor": 0.9}
		if t != "" {
			at, in := seen[t]
			if p := []byte(nil); !in {
				if p = picture(t); p != nil {
					at = len(images)
					images = append(images, obj{"name": short, "mimeType": "image/png", "bufferView": view(p, 0)})
					texs = append(texs, obj{"source": at})
				} else {
					at = -1
				}
				seen[t] = at
			}
			if at >= 0 {
				look["baseColorTexture"] = obj{"index": at}
				if im, err := readPicture(picture(t)); err == nil && cutOut(im.Pix) {
					m["alphaMode"], m["alphaCutoff"] = "MASK", 0.5
				}
			}
		}
		m["pbrMetallicRoughness"] = look
		mats = append(mats, m)
	}
	var prims []obj
	for i := 0; i < s.mats; i++ {
		index := map[corner]int{}
		var place, normal, uv, joint, weight, faces []byte
		n, count := 0, 0
		low, high := none3, none3n
		for _, z := range s.parts {
			for _, r := range z.runs {
				if r.mat != i {
					continue
				}
				for _, t := range r.tris {
					for _, k := range [3]int{t[0], t[2], t[1]} {
						c := z.corners[k]
						at, in := index[c]
						if !in {
							at = n
							index[c] = n
							n++
							p := [3]float32{-c.p[0], c.p[1], c.p[2]}
							for a, v := range p {
								low[a], high[a] = min(low[a], v), max(high[a], v)
							}
							place = f32(place, p[:]...)
							u := unit(c.n)
							normal = f32(normal, -u[0], u[1], u[2])
							uv = f32(uv, c.uv[:]...)
							sum := 0
							for a, w := range c.weight {
								sum += int(w)
								j := c.joint[a]
								if w == 0 {
									j = 0
								}
								joint = binary.LittleEndian.AppendUint16(joint, j)
							}
							for _, w := range c.weight {
								weight = f32(weight, float32(w)/float32(max(sum, 1)))
							}
						}
						faces = binary.LittleEndian.AppendUint32(faces, uint32(at))
						count++
					}
				}
			}
		}
		if count == 0 {
			continue
		}
		a := accessor(place, 34962, 5126, n, "VEC3", false)
		accessors[a].Min, accessors[a].Max = low[:], high[:]
		prims = append(prims, obj{"material": i, "indices": accessor(faces, 34963, 5125, count, "SCALAR", false), "attributes": obj{"POSITION": a, "NORMAL": accessor(normal, 34962, 5126, n, "VEC3", false),
			"TEXCOORD_0": accessor(uv, 34962, 5126, n, "VEC2", false), "JOINTS_0": accessor(joint, 34962, 5123, n, "VEC4", false), "WEIGHTS_0": accessor(weight, 34962, 5126, n, "VEC4", false)}})
	}
	if len(prims) == 0 {
		return nil, errors.New("this model has nothing to show")
	}
	world := s.places()
	for j := range world {
		world[j] = world[j].plain() // the shape does not depend on it: each is undone below
	}
	nodes := []obj{{"name": name, "mesh": 0, "skin": 0}}
	top := []int{0}
	var inverse []byte
	list := []int{}
	kids := map[int][]int{}
	for j, m := range world {
		b := boneName(j, joints)
		parent := -1
		if j < len(joints) && len(joints) == len(world) {
			parent = joints[j].Parent
		}
		local := m
		if parent >= 0 {
			if back, ok := world[parent].back(); ok {
				local = m.times(back)
			}
			kids[parent] = append(kids[parent], j+1)
		} else {
			top = append(top, j+1)
		}
		local = local.mirrored()
		n := obj{"name": b}
		if anim != nil { // what moves has no matrix
			o := local.trs()
			n["translation"], n["rotation"] = o[:3:3], o[3:7:7]
		} else if local != identity {
			n["matrix"] = local[:]
		}
		nodes = append(nodes, n)
		list = append(list, j+1)
		r, _ := m.back()
		r = r.mirrored()
		for k, v := range r {
			if k&3 == 3 { // exactly, or programs complain
				v = map[bool]float64{true: 1, false: 0}[k == 15]
			}
			inverse = f32(inverse, float32(v))
		}
	}
	for p, l := range kids {
		nodes[p+1]["children"] = l
	}
	doc := obj{"asset": obj{"version": "2.0", "generator": "Hexam Editor"}, "scene": 0, "scenes": []obj{{"nodes": top}}, "nodes": nodes,
		"meshes": []obj{{"name": name, "primitives": prims}}, "materials": mats,
		"skins": []obj{{"joints": list, "inverseBindMatrices": accessor(inverse, 0, 5126, len(world), "MAT4", false)}}}
	if len(images) > 0 {
		doc["images"], doc["textures"] = images, texs
	}
	if anim != nil {
		var channels, samplers []obj
		clock := accessor(f32(nil, anim.times...), 0, 5126, len(anim.times), "SCALAR", false)
		accessors[clock].Min, accessors[clock].Max = anim.times[:1], anim.times[len(anim.times)-1:]
		for j, l := range anim.poses {
			for _, x := range []struct {
				path     string
				from, to int
				kind     string
			}{{"translation", 0, 3, "VEC3"}, {"rotation", 3, 7, "VEC4"}, {"scale", 7, 10, "VEC3"}} {
				var b []byte
				for _, o := range l {
					b = f32(b, o[x.from:x.to]...)
				}
				channels = append(channels, obj{"sampler": len(samplers), "target": obj{"node": j + 1, "path": x.path}})
				samplers = append(samplers, obj{"input": clock, "output": accessor(b, 0, 5126, len(l), x.kind, false)})
			}
		}
		doc["animations"] = []obj{{"name": anim.name, "channels": channels, "samplers": samplers}}
	}
	for len(bin)&3 != 0 {
		bin = append(bin, 0)
	}
	doc["bufferViews"], doc["accessors"], doc["buffers"] = views, accessors, []obj{{"byteLength": len(bin)}}
	return packGLB(doc, bin)
}

func packGLB(doc any, bin []byte) ([]byte, error) {
	j, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	for len(j)&3 != 0 {
		j = append(j, ' ')
	}
	out := []byte("glTF")
	u := func(v int) { out = binary.LittleEndian.AppendUint32(out, uint32(v)) }
	u(2)
	u(12 + 8 + len(j) + 8 + len(bin))
	u(len(j))
	out = append(append(out, "JSON"...), j...)
	u(len(bin))
	return append(append(out, "BIN\x00"...), bin...), nil
}

func boneName(j int, joints []homJoint) string {
	if j < len(joints) && !strings.HasPrefix(joints[j].Name, "#") {
		return fmt.Sprintf("b%d %s", j, joints[j].Name)
	}
	return fmt.Sprintf("b%d", j)
}

// cutOut tells whether a picture has holes. Many keep something else in that
// place, how much they shine, which has all the shades between.
func cutOut(px []byte) bool {
	low, high, n := 0, 0, 0
	for i := 3; i < len(px); i += 4 {
		if n++; px[i] < 24 {
			low++
		} else if px[i] > 230 {
			high++
		}
	}
	return low*20 > n && high*5 > n && (low+high)*100 > n*88
}

var (
	matNo  = regexp.MustCompile(`^m(\d+)(\D|$)`)
	boneNo = regexp.MustCompile(`^b(\d+)(\D|$)`)
)

func numbered(re *regexp.Regexp, s string) int {
	if m := re.FindStringSubmatch(s); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}
	return -1
}

type glbDoc struct {
	Scene  int
	Scenes []struct{ Nodes []int }
	Nodes  []glbNode
	Meshes []struct {
		Name       string
		Primitives []struct {
			Attributes map[string]int
			Indices    *int
			Material   *int
			Mode       *int
			Extensions map[string]json.RawMessage
		}
	}
	Skins []struct {
		Joints              []int
		InverseBindMatrices *int
	}
	Materials   []struct{ Name string }
	Accessors   []glbAccessor
	BufferViews []glbView
	Buffers     []struct{ Uri string }
	Animations  []struct {
		Name     string
		Channels []struct {
			Sampler int
			Target  struct {
				Node *int
				Path string
			}
		}
		Samplers []struct {
			Input, Output int
			Interpolation string
		}
		Extras json.RawMessage
	}
}

type glbNode struct {
	Name                         string
	Mesh, Skin                   *int
	Children                     []int
	Matrix                       []float64
	Translation, Rotation, Scale []float64
}

func (x *glbNode) place() mat4 {
	own := identity
	if len(x.Matrix) == 16 {
		copy(own[:], x.Matrix)
	} else {
		t, q, z := []float64{0, 0, 0}, []float64{0, 0, 0, 1}, []float64{1, 1, 1}
		if len(x.Translation) == 3 {
			t = x.Translation
		}
		if len(x.Rotation) == 4 {
			q = x.Rotation
		}
		if len(x.Scale) == 3 {
			z = x.Scale
		}
		own = fromTRS(t, q, z)
	}
	return own
}

type glbFile struct {
	doc glbDoc
	bin []byte
}

// openGLB takes a .glb file apart. Damage makes it panic with homShort.
func openGLB(d []byte) (*glbFile, error) {
	if len(d) < 20 || string(d[:4]) != "glTF" {
		return nil, errors.New("this is not a .glb file. Export from Blender as glTF 2.0 with the format glTF Binary (.glb)")
	}
	c := &cursor{d, 12}
	var text, bin []byte
	for c.at+8 <= len(d) {
		n, kind := int(c.u()), c.u()
		c.need(n)
		switch b := d[c.at : c.at+n]; {
		case kind == 0x4e4f534a && text == nil:
			text = b
		case kind == 0x4e4942 && bin == nil:
			bin = b
		}
		c.at += n
		c.at = min(c.at, len(d))
	}
	g := &glbFile{bin: bin}
	if err := json.Unmarshal(text, &g.doc); err != nil {
		panic(homShort{})
	}
	return g, nil
}

// numbers reads a list, each entry as so many numbers.
func (g *glbFile) numbers(at, each int) []float64 {
	bad := func() { panic(homShort{}) }
	doc, bin := &g.doc, g.bin
	if at < 0 || at >= len(doc.Accessors) {
		bad()
	}
	a := doc.Accessors[at]
	if len(a.Sparse) > 0 || a.BufferView == nil || *a.BufferView < 0 || *a.BufferView >= len(doc.BufferViews) {
		bad()
	}
	v := doc.BufferViews[*a.BufferView]
	size := map[int]int{5120: 1, 5121: 1, 5122: 2, 5123: 2, 5125: 4, 5126: 4}[a.ComponentType]
	if size == 0 || v.Buffer != 0 || map[string]int{"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT4": 16}[a.Type] != each {
		bad()
	}
	step := v.ByteStride
	if step == 0 {
		step = size * each
	}
	if a.Count < 0 || a.Count > 1<<24 || v.ByteOffset < 0 || a.ByteOffset < 0 || v.ByteLength < 0 || step < size*each || step > 1<<16 ||
		a.Count > 0 && (v.ByteOffset+a.ByteOffset+step*(a.Count-1)+size*each > len(bin) || a.ByteOffset+step*(a.Count-1)+size*each > v.ByteLength) {
		bad()
	}
	l := make([]float64, 0, a.Count*each)
	for i := 0; i < a.Count; i++ {
		for k := 0; k < each; k++ {
			b := bin[v.ByteOffset+a.ByteOffset+step*i+size*k:]
			var x, top float64
			switch a.ComponentType {
			case 5120:
				x, top = float64(int8(b[0])), 127
			case 5121:
				x, top = float64(b[0]), 255
			case 5122:
				x, top = float64(int16(binary.LittleEndian.Uint16(b))), 32767
			case 5123:
				x, top = float64(binary.LittleEndian.Uint16(b)), 65535
			case 5125:
				x, top = float64(binary.LittleEndian.Uint32(b)), 1
			default:
				x, top = float64(math.Float32frombits(binary.LittleEndian.Uint32(b))), 1
			}
			if a.Normalized {
				x /= top
			}
			if math.IsNaN(x) || math.IsInf(x, 0) {
				bad()
			}
			l = append(l, x)
		}
	}
	return l
}

// readGLB takes the shape out of a .glb file, as it stands in the scene.
func readGLB(d []byte) (out *glbShape, err error) {
	broken := errors.New("this .glb file is damaged")
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(homShort); !ok {
				panic(r)
			}
			err = broken
		}
	}()
	g, err := openGLB(d)
	if err != nil {
		return nil, err
	}
	doc, numbers := &g.doc, g.numbers
	bad := func() { panic(homShort{}) }
	world := make([]mat4, len(doc.Nodes))
	seen := make([]bool, len(doc.Nodes))
	var walk func(n int, m mat4, deep int)
	walk = func(n int, m mat4, deep int) {
		if n < 0 || n >= len(doc.Nodes) || seen[n] || deep > 1000 {
			bad()
		}
		seen[n] = true
		x := doc.Nodes[n]
		own := x.place()
		world[n] = own.times(m)
		for _, k := range x.Children {
			walk(k, world[n], deep+1)
		}
	}
	if len(doc.Scenes) > 0 {
		if doc.Scene < 0 || doc.Scene >= len(doc.Scenes) {
			bad()
		}
		for _, n := range doc.Scenes[doc.Scene].Nodes {
			walk(n, identity, 0)
		}
	}
	out = &glbShape{}
	total := 0
	for ni, n := range doc.Nodes {
		if !seen[ni] || n.Mesh == nil {
			continue
		}
		if *n.Mesh < 0 || *n.Mesh >= len(doc.Meshes) {
			bad()
		}
		var bones []mat4
		var which []int
		if n.Skin != nil {
			if *n.Skin < 0 || *n.Skin >= len(doc.Skins) {
				bad()
			}
			s := doc.Skins[*n.Skin]
			var inv []float64
			if s.InverseBindMatrices != nil {
				inv = numbers(*s.InverseBindMatrices, 16)
			}
			for i, j := range s.Joints {
				if j < 0 || j >= len(doc.Nodes) {
					bad()
				}
				m := identity
				if len(inv) >= 16*(i+1) {
					copy(m[:], inv[16*i:])
				}
				bones = append(bones, m.times(world[j]))
				which = append(which, numbered(boneNo, doc.Nodes[j].Name))
			}
		}
		for _, p := range doc.Meshes[*n.Mesh].Primitives {
			if p.Mode != nil && *p.Mode != 4 {
				continue // lines and points
			}
			if p.Extensions["KHR_draco_mesh_compression"] != nil {
				return nil, errors.New("this file is compressed. Switch off Compression when you export it")
			}
			at, ok := p.Attributes["POSITION"]
			if !ok {
				bad()
			}
			place := numbers(at, 3)
			count := len(place) / 3
			some := func(name string, each int) []float64 {
				at, ok := p.Attributes[name]
				if !ok {
					return nil
				}
				l := numbers(at, each)
				if len(l) != each*count {
					bad()
				}
				return l
			}
			normal, uv := some("NORMAL", 3), some("TEXCOORD_0", 2)
			var joint, weight [][]float64
			for _, k := range []string{"0", "1"} {
				if j, w := some("JOINTS_"+k, 4), some("WEIGHTS_"+k, 4); j != nil && w != nil {
					joint, weight = append(joint, j), append(weight, w)
				}
			}
			m := &glbMesh{mat: -1}
			if p.Material != nil && *p.Material >= 0 && *p.Material < len(doc.Materials) {
				m.name = doc.Materials[*p.Material].Name
				m.mat = numbered(matNo, m.name)
			}
			known := false
			for _, w := range which {
				known = known || w >= 0
			}
			m.skinned = known && len(joint) > 0
			if p.Indices != nil {
				for _, v := range numbers(*p.Indices, 1) {
					if int(v) >= count {
						bad()
					}
					m.index = append(m.index, int(v))
				}
			} else {
				for i := 0; i < count; i++ {
					m.index = append(m.index, i)
				}
			}
			if total += len(m.index) / 3; total > 1000000 {
				return nil, errors.New("this shape has more than a million triangles, far too many for the game")
			}
			own := world[ni]
			flip := own[0]*(own[5]*own[10]-own[6]*own[9])-own[1]*(own[4]*own[10]-own[6]*own[8])+own[2]*(own[4]*own[9]-own[5]*own[8]) < 0
			for i := 0; i < count; i++ {
				c := corner{n: [3]float32{0, 1, 0}}
				src := [3]float32{float32(place[3*i]), float32(place[3*i+1]), float32(place[3*i+2])}
				var nor [3]float32
				if normal != nil {
					nor = [3]float32{float32(normal[3*i]), float32(normal[3*i+1]), float32(normal[3*i+2])}
				}
				var pos, dir [3]float64
				if len(bones) > 0 && len(joint) > 0 {
					sum := 0.0
					byBone := map[int]float64{}
					for k := range joint {
						for a := 0; a < 4; a++ {
							w, j := weight[k][4*i+a], int(joint[k][4*i+a])
							if w <= 0 {
								continue
							}
							if j < 0 || j >= len(bones) {
								bad()
							}
							q, v := bones[j].point(src), bones[j].way(nor)
							for x := range pos {
								pos[x] += w * q[x]
								dir[x] += w * v[x]
							}
							sum += w
							if which[j] >= 0 {
								byBone[which[j]] += w
							}
						}
					}
					if sum > 0 {
						for x := range pos {
							pos[x] /= sum
						}
					} else {
						pos, dir = own.point(src), own.way(nor)
					}
					c.joint, c.weight = heaviest(byBone)
				} else {
					pos, dir = own.point(src), own.way(nor)
				}
				c.p = [3]float32{float32(-pos[0]), float32(pos[1]), float32(pos[2])}
				if normal != nil {
					c.n = unit([3]float32{float32(-dir[0]), float32(dir[1]), float32(dir[2])})
				}
				for _, v := range c.p {
					if v > 1e5 || v < -1e5 {
						bad()
					}
				}
				if uv != nil {
					c.uv = [2]float32{float32(uv[2*i]), float32(uv[2*i+1])}
				}
				m.corners = append(m.corners, c)
			}
			for i := 0; i+2 < len(m.index); i += 3 {
				if !flip || len(bones) > 0 {
					m.index[i+1], m.index[i+2] = m.index[i+2], m.index[i+1]
				}
			}
			if normal == nil {
				m.shade()
			}
			out.meshes = append(out.meshes, m)
		}
	}
	if len(out.meshes) == 0 {
		return nil, errors.New("there is no shape in this file")
	}
	return out, nil
}

// shade works out which way each corner faces.
func (m *glbMesh) shade() {
	sum := make([][3]float32, len(m.corners))
	for i := 0; i+2 < len(m.index); i += 3 {
		a, b, c := m.corners[m.index[i]].p, m.corners[m.index[i+1]].p, m.corners[m.index[i+2]].p
		u, v := [3]float32{b[0] - a[0], b[1] - a[1], b[2] - a[2]}, [3]float32{c[0] - a[0], c[1] - a[1], c[2] - a[2]}
		n := [3]float32{u[1]*v[2] - u[2]*v[1], u[2]*v[0] - u[0]*v[2], u[0]*v[1] - u[1]*v[0]}
		for _, k := range m.index[i : i+3] {
			for x := range n {
				sum[k][x] += n[x]
			}
		}
	}
	for i := range m.corners {
		m.corners[i].n = unit(sum[i])
	}
}

func heaviest(by map[int]float64) (j [4]uint16, w [4]byte) {
	total := 0.0
	var pick [4]int
	var much [4]float64
	for k := range pick {
		pick[k] = -1
		for b, v := range by {
			if (v > much[k] || v == much[k] && v > 0 && b < pick[k]) && b < 65536 && b != pick[0] && (k < 2 || b != pick[1]) && (k < 3 || b != pick[2]) {
				pick[k], much[k] = b, v
			}
		}
		total += much[k]
	}
	if total <= 0 {
		return
	}
	for k := range pick {
		if pick[k] >= 0 {
			j[k], w[k] = uint16(pick[k]), byte(math.Round(much[k]/total*255))
		}
	}
	return
}

func fromTRS(t, q, s []float64) mat4 {
	l := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])
	if l < 1e-9 {
		l = 1
	}
	x, y, z, w := q[0]/l, q[1]/l, q[2]/l, q[3]/l
	return mat4{(1 - 2*(y*y+z*z)) * s[0], 2 * (x*y + w*z) * s[0], 2 * (x*z - w*y) * s[0], 0,
		2 * (x*y - w*z) * s[1], (1 - 2*(x*x+z*z)) * s[1], 2 * (y*z + w*x) * s[1], 0,
		2 * (x*z + w*y) * s[2], 2 * (y*z - w*x) * s[2], (1 - 2*(x*x+y*y)) * s[2], 0, t[0], t[1], t[2], 1}
}

// bareGLB takes everything out of a file that a mod does not need: pictures,
// animations and lights. Mods stay small that way, and pictures of the game do
// not travel with them.
func bareGLB(d []byte) ([]byte, error) {
	in, err := readGLB(d)
	if err != nil {
		return nil, err
	}
	var bin []byte
	views, accessors := []glbView{}, []glbAccessor{}
	put := func(b []byte, typ, count int, kind string) int {
		for len(bin)&3 != 0 {
			bin = append(bin, 0)
		}
		v := len(views)
		views = append(views, glbView{ByteOffset: len(bin), ByteLength: len(b)})
		bin = append(bin, b...)
		accessors = append(accessors, glbAccessor{BufferView: &v, ComponentType: typ, Count: count, Type: kind})
		return len(accessors) - 1
	}
	f32 := func(b []byte, v ...float32) []byte {
		for _, x := range v {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
		}
		return b
	}
	var prims, mats []obj
	bones := 0
	for _, m := range in.meshes {
		// each corner once
		index := map[corner]int{}
		var place, normal, uv, joint, weight, faces []byte
		n := 0
		low, high := none3, none3n
		for i := 0; i+2 < len(m.index); i += 3 {
			for _, k := range [3]int{m.index[i], m.index[i+2], m.index[i+1]} {
				c := m.corners[k]
				at, seen := index[c]
				if !seen {
					at = n
					index[c] = n
					n++
					p := [3]float32{-c.p[0], c.p[1], c.p[2]}
					for a, v := range p {
						low[a], high[a] = min(low[a], v), max(high[a], v)
					}
					place, normal, uv = f32(place, p[:]...), f32(normal, -c.n[0], c.n[1], c.n[2]), f32(uv, c.uv[:]...)
					for a, j := range c.joint {
						if c.weight[a] == 0 {
							j = 0
						}
						bones = max(bones, int(j)+1)
						joint = binary.LittleEndian.AppendUint16(joint, j)
					}
					weight = append(weight, c.weight[:]...)
				}
				faces = binary.LittleEndian.AppendUint32(faces, uint32(at))
			}
		}
		if n == 0 {
			continue
		}
		at := put(place, 5126, n, "VEC3")
		accessors[at].Min, accessors[at].Max = low[:], high[:]
		has := obj{"POSITION": at, "NORMAL": put(normal, 5126, n, "VEC3"), "TEXCOORD_0": put(uv, 5126, n, "VEC2")}
		if m.skinned {
			has["JOINTS_0"] = put(joint, 5123, n, "VEC4")
			has["WEIGHTS_0"] = put(weight, 5121, n, "VEC4")
			accessors[len(accessors)-1].Normalized = true
		}
		prims = append(prims, obj{"material": len(mats), "indices": put(faces, 5125, len(faces)/4, "SCALAR"), "attributes": has})
		mats = append(mats, obj{"name": m.name})
	}
	if len(prims) == 0 {
		return nil, errors.New("there are no triangles in this file")
	}
	nodes := []obj{{"name": "shape", "mesh": 0}}
	top := []int{0}
	doc := obj{"asset": obj{"version": "2.0", "generator": "Hexam Editor"}, "scene": 0, "meshes": []obj{{"primitives": prims}}, "materials": mats}
	if bones > 0 {
		list := []int{}
		for j := 0; j < bones; j++ { // the shape stands as it is; the bones are only named
			nodes = append(nodes, obj{"name": fmt.Sprintf("b%d", j)})
			top, list = append(top, j+1), append(list, j+1)
		}
		nodes[0]["skin"] = 0
		doc["skins"] = []obj{{"joints": list}}
	}
	for len(bin)&3 != 0 {
		bin = append(bin, 0)
	}
	doc["scenes"], doc["nodes"], doc["bufferViews"], doc["accessors"], doc["buffers"] = []obj{{"nodes": top}}, nodes, views, accessors, []obj{{"byteLength": len(bin)}}
	return packGLB(doc, bin)
}
