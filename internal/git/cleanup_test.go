package git

import (
	"reflect"
	"testing"
)

func TestMergedIntoParent(t *testing.T) {
	cases := []struct {
		name string
		b    Branch
		want bool
	}{
		{"merged", Branch{Parent: "main", ParentAhead: 0}, true},
		{"ahead", Branch{Parent: "main", ParentAhead: 3}, false},
		{"no parent", Branch{Parent: "", ParentAhead: 0}, false},
	}
	for _, c := range cases {
		if got := MergedIntoParent(c.b); got != c.want {
			t.Errorf("%s: MergedIntoParent = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestChildren(t *testing.T) {
	branches := []Branch{
		{Name: "main"},
		{Name: "a", Parent: "main"},
		{Name: "b", Parent: "main"},
		{Name: "a1", Parent: "a"},
	}
	got := Children(branches, "main")
	want := []string{"a", "b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Children(main) = %v, want %v", got, want)
	}
	if got := Children(branches, "a"); !reflect.DeepEqual(got, []string{"a1"}) {
		t.Errorf("Children(a) = %v, want [a1]", got)
	}
	if got := Children(branches, "a1"); got != nil {
		t.Errorf("Children(a1) = %v, want nil", got)
	}
}

func TestReparentPlan(t *testing.T) {
	branches := []Branch{
		{Name: "main"},
		{Name: "a", Parent: "main"},
		{Name: "a1", Parent: "a"},
		{Name: "a2", Parent: "a"},
		{Name: "b", Parent: ""}, // root, unaffected
	}

	// Delete "a": its surviving children reparent to grandparent "main".
	got := ReparentPlan(branches, []string{"a"})
	want := map[string]string{"a1": "main", "a2": "main"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delete a: ReparentPlan = %v, want %v", got, want)
	}

	// Delete "a" AND "main": children walk up to the nearest survivor (none) -> root "".
	got = ReparentPlan(branches, []string{"a", "main"})
	want = map[string]string{"a1": "", "a2": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delete a+main: ReparentPlan = %v, want %v", got, want)
	}

	// A deleted child is not a surviving child needing reparent.
	got = ReparentPlan(branches, []string{"a", "a1"})
	want = map[string]string{"a2": "main"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delete a+a1: ReparentPlan = %v, want %v", got, want)
	}
}
