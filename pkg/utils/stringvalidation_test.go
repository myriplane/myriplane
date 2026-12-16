// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"testing"
)

func TestIsValidEmail(t *testing.T) {
	tests := []struct {
		email string
		want  bool
	}{
		// Valid email addresses
		{"user@example.com", true},
		{"user.name@example.com", true},
		{"user+tag@example.com", true},
		{"user@subdomain.example.com", true},
		{"user-name@example.com", true},
		{"user_name@example.com", true},
		{"user123@example.com", true},
		{"user@example.co.uk", true},
		{"user@example.museum", true},
		{"user@1.2.3.4", true},
		{"user@[1.2.3.4]", false}, // This requires specific handling

		// Invalid email addresses
		{"", false},
		{"user", false},
		{"user@", false},
		{"@example.com", false},
		{"user@.com", false},
		{"user@example", false},
		{"user@.example.com", false},
		{"user@example..com", false},
		{"user@example.com.", false},
		{"user name@example.com", false},
		{"user\"name@example.com", false},
		{"user@exam_ple.com", false},
		{"user@example.com\n", true},
		{" user@example.com", true}, // With trimming, this should pass
		{"user@example.com ", true}, // With trimming, this should pass
	}

	for _, tt := range tests {
		t.Run(tt.email, func(t *testing.T) {
			if got := IsValidEmail(tt.email); got != tt.want {
				t.Errorf("IsValidEmail(%q) = %v, want %v", tt.email, got, tt.want)
			}
		})
	}
}

func TestIsValidRFC1123(t *testing.T) {
	tests := []struct {
		hostname string
		want     bool
	}{
		{"", false},
		{".", false},
		{"..", false},
		{"...", false},
		{"....", false},
		{".....", false},
		{".....", false},
		{"a", true},
		{"a.b", true},
		{"a.b.c", true},
		{"a.b.c.d", true},
		{"a.b.c.d.e", true},
		{"a.b.c.d.e.f", true},
		{"Test-A", false},
		{"test-a", true},
		{"test-3a-1.b", true},
		{"test-3a-1.b.c", true},
	}

	for _, tt := range tests {
		t.Run(tt.hostname, func(t *testing.T) {
			if got := IsValidRFC1123(tt.hostname); got != tt.want {
				t.Errorf("IsValidRFC1123(%q) = %v, want %v", tt.hostname, got, tt.want)
			}
		})
	}
}

func TestIsValidRFC1123NoDot(t *testing.T) {
	tests := []struct {
		hostname string
		want     bool
	}{
		{"", false},
		{".", false},
		{"..", false},
		{"...", false},
		{"....", false},
		{".....", false},
		{"a", true},
		{"a.b", false},
		{"a.b.c", false},
		{"a.b.c.d", false},
		{"a.b.c.d.e", false},
		{"a.b.c.d.e.f", false},
		{"test-A", false},
		{"test-a", true},
		{"test-3a-1.b", false},
		{"test-3a-1.b.c", false},
	}

	for _, tt := range tests {
		t.Run(tt.hostname, func(t *testing.T) {
			if got := IsValidRFC1123NoDot(tt.hostname); got != tt.want {
				t.Errorf("IsValidRFC1123NoDot(%q) = %v, want %v", tt.hostname, got, tt.want)
			}
		})
	}
}
