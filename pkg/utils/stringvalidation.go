// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"regexp"
	"strings"
)

var EmailRegex = regexp.MustCompile(
	`^[a-zA-Z0-9.!#$%&'*+/=?^_\x60{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`,
)

// IsValidEmail checks if the provided string is a valid email address
// following RFC 5322 standards.
func IsValidEmail(email string) bool {
	if email == "" {
		return false
	}

	// Trim leading/trailing whitespace
	email = strings.TrimSpace(email)

	// Check again after trimming
	if email == "" {
		return false
	}

	// Basic pattern for RFC 5322 compliant email
	// This pattern handles most common email formats while following RFC standards
	//	pattern := `^[a-zA-Z0-9.!#$%&'*+/=?^_\x60{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`

	//re := regexp.MustCompile(pattern)
	if !EmailRegex.MatchString(email) {
		return false
	}

	// Additional check that we have at least one dot in the domain part
	parts := strings.Split(email, "@")
	if len(parts) != 2 || !strings.Contains(parts[1], ".") {
		return false
	}

	return true
}

// RFC1123Regex matches a valid RFC 1123 hostname (no trailing dot allowed).
var RFC1123Regex = regexp.MustCompile(
	`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([\-a-z0-9]*[a-z0-9])?)*$`, // dot-labels
)

// RFC1123RegexNoDot matches a single-label RFC-1123 name (no dots).
var RFC1123RegexNoDot = regexp.MustCompile(
	`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`,
)

// IsValidRFC1123 returns true if s is ≤255 chars and matches RFC1123Regex.
func IsValidRFC1123(s string) bool {
	if len(s) == 0 || len(s) > 255 {
		return false
	}
	return RFC1123Regex.MatchString(s)
}

// IsValidRFC1123NoDot returns true if s is 1–255 chars and is a single label (no dots).
func IsValidRFC1123NoDot(s string) bool {
	if len(s) == 0 || len(s) > 255 {
		return false
	}
	return RFC1123RegexNoDot.MatchString(s)
}
