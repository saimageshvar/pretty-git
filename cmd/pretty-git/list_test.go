package main

import "testing"

func TestDividerWidth(t *testing.T) {
	cases := []struct {
		w    int
		ok   bool
		want int
	}{
		{100, true, 100},  // tty, normal
		{200, true, 120},  // tty, capped at 120
		{0, false, 80},    // piped — fallback
		{-1, true, 80},    // bogus — fallback
	}
	for _, c := range cases {
		if got := dividerWidth(c.w, c.ok); got != c.want {
			t.Errorf("dividerWidth(%d,%v) = %d, want %d", c.w, c.ok, got, c.want)
		}
	}
}
