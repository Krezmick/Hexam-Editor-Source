package main

// One click for all clashes that nobody has decided yet. The rules, in order:
// a mod that only sets the original value gives way, a whole file is not thrown
// away for single values in it, the mod with fewer changes wins over the bigger
// one, as it would have little left otherwise, and then the order of the list.

import "slices"

// settled tells whether somebody has chosen who wins here.
func (o *Overlap) settled(choices map[string]string) bool {
	c := o.choice(choices)
	return c != "" && o.find(c) != nil
}

func openClashes(r *Report, choices map[string]string) (out []*Overlap) {
	for _, o := range r.Conflicts {
		if !o.settled(choices) {
			out = append(out, o)
		}
	}
	return
}

type fixed struct {
	Mod string `json:"mod"`
	Why string `json:"why"`
	N   int    `json:"n"`
}

func quickFix(r *Report, mods []*Mod, choices map[string]string) (map[string]string, []fixed) {
	out, done := map[string]string{}, []fixed{}
	for k, v := range choices {
		out[k] = v
	}
	size, rank := map[string]int{}, map[string]int{}
	for i, m := range mods {
		size[m.key()], rank[m.key()] = m.changes(), i
	}
	for _, o := range openClashes(r, choices) {
		var left []*Touch
		for _, t := range o.Touches {
			if t.Op == "=" || t.Op == "file" || t.Op == "values" {
				left = append(left, t)
			}
		}
		if len(left) == 0 {
			continue
		}
		why := ""
		keep := func(reason string, ok func(*Touch) bool) {
			var some []*Touch
			for _, t := range left {
				if ok(t) {
					some = append(some, t)
				}
			}
			if len(some) > 0 && len(some) < len(left) {
				left, why = some, reason
			}
		}
		if o.Kind == "file" {
			keep("it brings the whole file", func(t *Touch) bool { return t.Op != "values" })
		} else {
			keep("the other one only sets the original value", func(t *Touch) bool { return t.Value != o.Was || o.Was == "" })
		}
		least := size[left[0].ID]
		for _, t := range left {
			least = min(least, size[t.ID])
		}
		keep("it is the smaller mod", func(t *Touch) bool { return size[t.ID] == least })
		win := slices.MaxFunc(left, func(a, b *Touch) int { return rank[a.ID] - rank[b.ID] })
		if len(left) > 1 || why == "" {
			why = "it is lower in the list"
		}
		out[o.Key()] = win.ID
		i := slices.IndexFunc(done, func(f fixed) bool { return f.Mod == win.Mod && f.Why == why })
		if i < 0 {
			i, done = len(done), append(done, fixed{win.Mod, why, 0})
		}
		done[i].N++
	}
	return out, done
}
