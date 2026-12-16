// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package filter

import "testing"

func TestMatchGlob(t *testing.T) {
	f, err := NewFilter("*.log")
	if err != nil {
		t.Fatalf("unexpected error creating glob filter: %v", err)
	}

	cases := []struct {
		input string
		want  bool
	}{
		{"error.log", true},
		{"access.log", true},
		{"image.png", false},
		{"logfile.txt", false},
	}

	for _, tc := range cases {
		got := f.Match(tc.input)
		if got != tc.want {
			t.Errorf("Match(%q) = %v; want %v", tc.input, got, tc.want)
		}
	}
}

// test a more complex glob
func TestMatchGlob2(t *testing.T) {
	f, err := NewFilter("[a-i]*")
	if err != nil {
		t.Fatalf("unexpected error creating glob filter: %v", err)
	}

	cases := []struct {
		input string
		want  bool
	}{
		{"error.log", true},
		{"access.log", true},
		{"image.png", true},
		{"logfile.txt", false},
		{"a.log", true},
	}

	for _, tc := range cases {
		got := f.Match(tc.input)
		if got != tc.want {
			t.Errorf("Match(%q) = %v; want %v", tc.input, got, tc.want)
		}
	}
}

func TestMatchRegex(t *testing.T) {
	f, err := NewFilter("regex:^file[0-9]+\\.txt$")
	if err != nil {
		t.Fatalf("unexpected error creating regex filter: %v", err)
	}

	cases := []struct {
		input string
		want  bool
	}{
		{"file123.txt", true},
		{"file1.txt", true},
		{"fileXYZ.txt", false},
		{"file123.log", false},
	}

	for _, tc := range cases {
		got := f.Match(tc.input)
		if got != tc.want {
			t.Errorf("Match(%q) = %v; want %v", tc.input, got, tc.want)
		}
	}
}
