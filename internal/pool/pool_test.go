package pool

import "testing"

func TestNextHistory(t *testing.T) {
	h, r := NextHistory("", true, 10)
	if h != "1" || r != 1 {
		t.Fatalf("%q %v", h, r)
	}
	h, r = NextHistory("1111111111", false, 10)
	if h != "1111111110" || r != 0.9 {
		t.Fatalf("%q %v", h, r)
	}
	h, _ = NextHistory("10", true, 3)
	if h != "101" {
		t.Fatalf("%q", h)
	}
	h, r = NextHistory("101", false, 3)
	if h != "010" || r < 0.33 || r > 0.34 {
		t.Fatalf("%q %v", h, r)
	}
}
