package main

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOriginalFiles(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "Sudeki.exe"), []byte("MZ"), 0o644)
	var kids []*Node
	for _, r := range []string{"A001_WALK:64", "A002_RUN.CLM:64", "a001_walk:64", "A003_GONE:64", ""} {
		s := vR("ArmedAnimation", r)
		if r == "" {
			s = []*Node{vT("ArmedAnimation", ""), vI("ArmedAnimationResourceHash", 0)}
		}
		kids = append(kids, grp("StateDetails Element", append(s, vR("Effect model", "SPARK:41")...)...))
	}
	table := buildTagged([]*Node{grp("AnimScript File", kids...)})
	files := [][2]any{{"PC_BUKI.ANI", table}, {"A001_WALK.CLM", []byte("walk")}, {"A002_RUN.CLM", []byte("run")}, {"SPARK.HOM", []byte("spark")},
		{"BUKI.HOM", []byte("body")}, {"BUKI_HAT.HOM", []byte("hat")}, {"BUKINI.HOM", []byte("other")}}
	a := demoApp(t)
	g := a.g
	for _, f := range files { // beside the archive of the example data
		h := nameHash(f[0].(string))
		n := f[0].(string)
		if err := os.WriteFile(g.file(n), f[1].([]byte), 0o644); err != nil {
			t.Fatal(err)
		}
		g.loose[h], g.names[h] = n, n
	}
	a.token, a.host = "secret", "127.0.0.1:1"
	get := func(q string) (int, []byte, string) {
		r := httptest.NewRequest("GET", "/api/original?"+q, nil)
		r.Host = a.host
		r.AddCookie(&http.Cookie{Name: a.cookieName(), Value: "secret"})
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		b, _ := io.ReadAll(w.Result().Body)
		return w.Code, b, w.Header().Get("Content-Disposition")
	}
	if c, b, n := get("name=A001_WALK.CLM"); c != 200 || string(b) != "walk" || !strings.Contains(n, `"A001_WALK.CLM"`) {
		t.Error(c, string(b), n)
	}
	if c, _, _ := get("name=" + url.QueryEscape("../Sudeki.exe")); c != 400 {
		t.Error("a path outside of the game data", c)
	}
	if c, _, _ := get("name=A001_WALK.CLM&set=1"); c != 400 {
		t.Error("a clip is no table", c)
	}
	c, b, n := get("name=PC_BUKI.ANI&set=1")
	if c != 200 || !strings.Contains(n, `"PC_BUKI.zip"`) {
		t.Fatal(c, string(b), n)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		d, _ := io.ReadAll(r)
		got[f.Name] = string(d)
	}
	if len(got) != 6 || got["A001_WALK.CLM"] != "walk" || got["A002_RUN.CLM"] != "run" || got["BUKI.HOM"] != "body" || got["BUKI_HAT.HOM"] != "hat" ||
		got["PC_BUKI.ANI"] != string(table) || !strings.Contains(got["contents.txt"], "not found: A003_GONE:64") {
		t.Errorf("%d files: %q", len(got), got["contents.txt"])
	}
}
