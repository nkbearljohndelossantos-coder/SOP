package models

import "testing"

func TestFormatProperName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"JUAN DELA CRUZ", "Juan Dela Cruz"},
		{"MARIA CLARA A. SANTOS", "Maria Clara A. Santos"},
		{"earl john delos santos", "Earl John Delos Santos"},
		{"ANNE-MARIE REYES-CRUZ", "Anne-Marie Reyes-Cruz"},
		{"J.R. O'CONNOR", "J.R. O'Connor"},
		{"  ROBERTO   REYES  ", "Roberto Reyes"},
	}
	for _, tc := range cases {
		got := FormatProperName(tc.in)
		if got != tc.want {
			t.Errorf("FormatProperName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
