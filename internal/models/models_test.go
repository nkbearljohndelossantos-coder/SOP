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

func TestFormatProperPosition(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"PRODUCTION MANAGER", "Production Manager"},
		{"QA DEPARTMENT HEAD", "QA Department Head"},
		{"IT SYSTEMS ADMINISTRATOR", "IT Systems Administrator"},
		{"qa/qc supervisor", "QA/QC Supervisor"},
		{"SENIOR PURCHASING SPECIALIST II", "Senior Purchasing Specialist II"},
		{"HR & ADMIN OFFICER", "HR & Admin Officer"},
		{"R&D CHEMIST", "R&D Chemist"},
	}
	for _, tc := range cases {
		got := FormatProperPosition(tc.in)
		if got != tc.want {
			t.Errorf("FormatProperPosition(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
