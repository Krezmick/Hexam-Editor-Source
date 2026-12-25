package main

import (
	"os"
	"testing"
)

func TestSliderNumbers(t *testing.T) {
	exe := os.Getenv("SUDEKI_EXE")
	if exe == "" {
		t.Skip()
	}
	b, err := os.ReadFile(exe)
	must(t, err)
	for v, good := range map[string]bool{"50": true, "66": true, "80": true, "105": true, "106": false, "49": false, "1.3": false, "x": false, "NaN": false} {
		if _, err := patchExe(b, map[string]string{"fov": v}); (err == nil) != good {
			t.Errorf("%s: %v", v, err)
		}
	}
	if _, err := patchExe(b, map[string]string{"mouse": "1.1"}); err == nil {
		t.Error("only what can be chosen")
	}
}

// Percent of earlier versions become degrees, and those stay as they are.
func TestAngleOf(t *testing.T) {
	for v, w := range map[string]string{"": "", "1": "", "1.3": "79", "0.7": "50", "1.8": "98", "79": "79", "105": "105"} {
		if n := angleOf(v); n != w {
			t.Errorf("%q: %q", v, n)
		}
	}
}
