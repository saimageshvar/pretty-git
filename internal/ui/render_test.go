package ui

import "testing"

func TestMatchSpan(t *testing.T) {
	cases := []struct {
		text, query        string
		wantS, wantE       int
		wantOK             bool
	}{
		{"feature/api", "api", 8, 11, true},
		{"Feature/API", "api", 8, 11, true}, // case-insensitive
		{"feature/api", "", 0, 0, false},    // empty query
		{"feature/api", "xyz", 0, 0, false}, // no match
		{"abcabc", "bc", 1, 3, true},        // first occurrence
	}
	for _, c := range cases {
		s, e, ok := matchSpan(c.text, c.query)
		if s != c.wantS || e != c.wantE || ok != c.wantOK {
			t.Errorf("matchSpan(%q,%q) = (%d,%d,%v), want (%d,%d,%v)",
				c.text, c.query, s, e, ok, c.wantS, c.wantE, c.wantOK)
		}
	}
}
