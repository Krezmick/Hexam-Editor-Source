package main

import (
	"strings"
	"testing"
)

func TestBehaviour(t *testing.T) {
	a := demoApp(t)
	do(t, a, "newMod", req{Name: "Minds"})
	rows := do(t, a, "aiList", req{}).(obj)["rows"].([]aiRow)
	if len(rows) != 6 || rows[0].N != 7 {
		t.Fatalf("%+v", rows)
	}
	type unit struct {
		general map[string]string
		states  []aiState
	}
	look := func(entry string) unit {
		u := do(t, a, "aiUnit", req{Entry: entry}).(obj)
		r := unit{map[string]string{}, u["states"].([]aiState)}
		for _, v := range u["general"].([]*View) {
			r.general[v.Name] = v.Value
		}
		return r
	}
	get := func(u unit, i int, f string) string {
		for _, v := range u.states[i].Fields {
			if v.Name == f {
				return v.Value
			}
		}
		return "?"
	}
	u := look("MON_Grotesque.sol")
	if u.general["AI state machine type"] != "Weighted Random" || u.general["Counter chance"] != "0.2" || len(u.states) != 7 || u.states[3].Kind != "CombatMeleeAttack" || get(u, 3, "Weight") != "1.2" || get(u, 0, "Max attackers on target") != "2" {
		t.Fatalf("%+v", u)
	}
	// for all enemies: rules by the name of the behaviour
	do(t, a, "aiTune", req{Entry: "MON_Grotesque.sol", Name: "bold", Set: "enemies", On: true})
	u = look("MON_Aquaticlaw.sol")
	if get(u, 3, "Weight") != "2.4" || get(u, 4, "Weight") != "1.4" || get(u, 3, "Cooldown") != "0.4" || get(u, 5, "Weight") != "0.2" || get(u, 1, "Weight") != "1.5" {
		t.Fatal(get(u, 3, "Weight"), get(u, 4, "Weight"), get(u, 3, "Cooldown"), get(u, 5, "Weight"), get(u, 1, "Weight"))
	}
	if get(look("BOSS_Talos.sol"), 3, "Weight") != "1.2" {
		t.Error("a boss was changed too")
	}
	// the same once more does not add up, and the file stays short
	do(t, a, "aiTune", req{Entry: "MON_Grotesque.sol", Name: "bold", Set: "enemies"})
	if u = look("MON_Aquaticlaw.sol"); get(u, 3, "Weight") != "1.68" {
		t.Error(get(u, 3, "Weight"))
	}
	if n := len(do(t, a, "aiList", req{}).(obj)["rules"].([]aiLine)); n != 6 || !strings.Contains(a.edit.text(), "** > CAiUnit > ** > *{State Name=CombatMeleeAttack} > Weight *= 1.4") {
		t.Error(n, a.edit.text())
	}
	m, err := parseMod(a.edit.text())
	if err != nil || m.content() != a.edit.content() {
		t.Error("the mod is not the same when it is read again", err)
	}
	// limits: those that are none stay none
	do(t, a, "aiTune", req{Entry: "MON_Grotesque.sol", Name: "gang", Set: "all", On: true})
	if x, y := get(look("MON_Grotesque.sol"), 0, "Max attackers on target"), get(look("BOSS_Talos.sol"), 0, "Max attackers on target"); x != "5" || y != "-1" {
		t.Error(x, y)
	}
	// by hand, over the rules
	w := look("MON_Grotesque.sol").states[3].Path + " > Weight"
	must(t, a.setValue("MON_Grotesque.sol", w, "3"))
	if get(look("MON_Grotesque.sol"), 3, "Weight") != "3" {
		t.Error("a value set by hand does not win")
	}
	do(t, a, "aiReset", req{Entry: "MON_Grotesque.sol"})
	if u = look("MON_Grotesque.sol"); get(u, 3, "Weight") != "1.68" || get(u, 0, "Max attackers on target") != "2" {
		t.Error("reset of one:", get(u, 3, "Weight"), get(u, 0, "Max attackers on target"))
	}
	do(t, a, "aiReset", req{})
	if a.edit.changes() != 0 {
		t.Error(a.edit.text())
	}
	if _, err := a.post("aiTune", &req{Entry: "MON_Grotesque.sol", Name: "fight"}); err == nil {
		if get(look("MON_Grotesque.sol"), 0, "Weight") == "" {
			t.Error("lost")
		}
	}
	for _, x := range aiTunes {
		for _, r := range x.rules {
			if _, ok := parseOp(r); !ok {
				t.Error("unreadable rule", r)
			}
		}
	}
}

func parseOp(r aiRule) (*Op, bool) {
	op := r.op
	if op == "raise" {
		op = "+="
	}
	m, err := parseMod("[mod]\nname = x\n[data MON_*.sol]\n" + r.path() + " " + op + " " + r.a + "\n")
	if err != nil {
		return nil, false
	}
	o := m.Sections[0].Ops[0]
	return o, o.Path == r.path() && o.Op == op && o.Val == r.a
}
