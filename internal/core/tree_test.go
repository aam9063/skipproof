package core

import "testing"

func TestDiff(t *testing.T) {
	file := func(h string) Entry { return Entry{Mode: "100644", Hash: h} }
	base := Tree{"a": file("1"), "d/x": file("2"), "d/sub/y": file("3"), "m": {Mode: "160000", Hash: "1"}}
	with := func(edit func(Tree)) Tree {
		head := Tree{}
		for k, v := range base {
			head[k] = v
		}
		edit(head)
		return head
	}
	cases := []struct {
		name string
		obs  Observation
		head Tree
		want bool
	}{
		{"same content", Observation{"a", KindContent}, base, false},
		{"edited content", Observation{"a", KindContent}, with(func(t Tree) { t["a"] = file("9") }), true},
		{"exists sees size", Observation{"a", KindExists}, with(func(t Tree) { t["a"] = Entry{Mode: "100644", Hash: "2", Size: "9"} }), true},
		{"listing a submodule that moved", Observation{"m", KindListing}, with(func(t Tree) { t["m"] = Entry{Mode: "160000", Hash: "2"} }), true},
		{"absent below a submodule that moved", Observation{"m/x", KindAbsent}, with(func(t Tree) { t["m"] = Entry{Mode: "160000", Hash: "2"} }), true},
		{"absent path reached by a new link", Observation{"new/a", KindAbsent}, with(func(t Tree) { t["new"] = Entry{Mode: "120000", Hash: "7"} }), true},
		{"mode change", Observation{"a", KindContent}, with(func(t Tree) { t["a"] = Entry{Mode: "100755", Hash: "1"} }), true},
		{"deleted content", Observation{"a", KindContent}, with(func(t Tree) { delete(t, "a") }), true},
		{"exists ignores content", Observation{"a", KindExists}, with(func(t Tree) { t["a"] = file("9") }), false},
		{"exists sees mode", Observation{"a", KindExists}, with(func(t Tree) { t["a"] = Entry{Mode: "120000", Hash: "1"} }), true},
		{"exists sees removal", Observation{"a", KindExists}, with(func(t Tree) { delete(t, "a") }), true},
		{"directory exists", Observation{"d", KindExists}, with(func(t Tree) { t["d/x"] = file("9") }), false},
		{"directory became file", Observation{"d", KindExists}, Tree{"a": file("1"), "d": file("2")}, true},
		{"listing ignores edits", Observation{"d", KindListing}, with(func(t Tree) { t["d/x"] = file("9") }), false},
		{"listing ignores grandchildren", Observation{"d", KindListing}, with(func(t Tree) { t["d/sub/z"] = file("4") }), false},
		{"listing sees addition", Observation{"d", KindListing}, with(func(t Tree) { t["d/z"] = file("4") }), true},
		{"listing sees rename", Observation{"d", KindListing}, with(func(t Tree) { t["d/z"] = t["d/x"]; delete(t, "d/x") }), true},
		{"root listing sees new directory", Observation{".", KindListing}, with(func(t Tree) { t["n/f"] = file("4") }), true},
		{"still absent", Observation{"n", KindAbsent}, base, false},
		{"created", Observation{"n", KindAbsent}, with(func(t Tree) { t["n"] = file("4") }), true},
		{"created as directory", Observation{"n", KindAbsent}, with(func(t Tree) { t["n/f"] = file("4") }), true},
		{"observed absent but tracked", Observation{"a", KindAbsent}, base, true},
		{"untracked content", Observation{"gen.js", KindContent}, base, true},
		{"untracked existence", Observation{"node_modules", KindExists}, base, true},
		{"untracked listing", Observation{"node_modules", KindListing}, base, true},
		{"git directory read", Observation{".git/HEAD", KindContent}, base, true},
		{"git directory existence is part of any checkout", Observation{".git", KindExists}, base, false},
		{"unknown kind", Observation{"a", Kind("other")}, base, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Diff([]Observation{tc.obs}, base, tc.head)
			if (len(got) > 0) != tc.want {
				t.Errorf("Diff = %v, want changed=%v", got, tc.want)
			}
		})
	}
}
