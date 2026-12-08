package core

import "testing"

func TestTypedSourceLiterals(t *testing.T) {
	cases := []struct {
		kind, value string
		ok          bool
	}{
		{"decimal", "-12.5e2", true}, {"decimal", "0x1p2", false}, {"decimal", "Inf", false}, {"decimal", "NaN", false},
		{"integer", "9223372036854775807", true}, {"integer", "9223372036854775808", false}, {"integer", "1.5", false},
		{"boolean", "false", true}, {"boolean", "1", false}, {"date", "2024-02-29", true}, {"date", "2025-02-29", false}, {"text", "<literal>", true}, {"unknown", "a", false},
	}
	for _, c := range cases {
		if ValidSourceValue(c.kind, c.value) != c.ok {
			t.Fatalf("unexpected validation for %q as %s", c.value, c.kind)
		}
	}
}
