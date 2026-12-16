// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"net"
	"strings"
)

// IPv6Utils provides utility functions for IPv6 address handling
type IPv6Utils struct{}

// IsIPv6 checks if the given string is a valid IPv6 address
func (u *IPv6Utils) IsIPv6(address string) bool {
	ip := net.ParseIP(address)
	return ip != nil && ip.To4() == nil
}

// IsIPv4 checks if the given string is a valid IPv4 address
func (u *IPv6Utils) IsIPv4(address string) bool {
	ip := net.ParseIP(address)
	return ip != nil && ip.To4() != nil
}

// IsDualStack checks if the given address supports both IPv4 and IPv6
func (u *IPv6Utils) IsDualStack(address string) bool {
	// For dual stack, we typically expect "::" or "0.0.0.0" or explicit dual stack notation
	return address == "::" || address == "0.0.0.0" || strings.Contains(address, "::ffff:")
}

// NormalizeAddress normalizes IPv6 addresses to their canonical form
func (u *IPv6Utils) NormalizeAddress(address string) string {
	ip := net.ParseIP(address)
	if ip != nil {
		return ip.String()
	}
	return address
}

// GetPreferredIPVersion returns the preferred IP version for dual stack environments
// Returns "ipv6" for IPv6, "ipv4" for IPv4, or "unknown" for invalid addresses
func (u *IPv6Utils) GetPreferredIPVersion(address string) string {
	if u.IsIPv6(address) {
		return "ipv6"
	}
	if u.IsIPv4(address) {
		return "ipv4"
	}
	return "unknown"
}

// ConvertLoopbackToIPv6 converts IPv4 loopback (127.0.0.1) to IPv6 loopback (::1)
func (u *IPv6Utils) ConvertLoopbackToIPv6(address string) string {
	if address == "127.0.0.1" {
		return "::1"
	}
	return address
}

// GenerateDualStackAddresses generates both IPv4 and IPv6 versions of an address
func (u *IPv6Utils) GenerateDualStackAddresses(baseAddress string) []string {
	var addresses []string
	
	// If it's a loopback address, include both IPv4 and IPv6 versions
	switch baseAddress {
	case "127.0.0.1", "localhost":
		addresses = append(addresses, "127.0.0.1", "::1")
	case "::1":
		addresses = append(addresses, "::1", "127.0.0.1")
	default:
		// For other addresses, try to parse and determine the type
		if u.IsIPv4(baseAddress) {
			addresses = append(addresses, baseAddress)
			// Could potentially add IPv6 mapped IPv4 address
		} else if u.IsIPv6(baseAddress) {
			addresses = append(addresses, baseAddress)
		} else {
			// For hostnames, include the original
			addresses = append(addresses, baseAddress)
		}
	}
	
	return addresses
}

// CreateDualStackEndpoint creates endpoint URLs for both IPv4 and IPv6
func (u *IPv6Utils) CreateDualStackEndpoint(protocol string, address string, port string) []string {
	var endpoints []string
	
	addresses := u.GenerateDualStackAddresses(address)
	
	for _, addr := range addresses {
		var endpoint string
		if u.IsIPv6(addr) {
			// IPv6 addresses need to be wrapped in brackets
			endpoint = protocol + "://[" + addr + "]:" + port
		} else {
			endpoint = protocol + "://" + addr + ":" + port
		}
		endpoints = append(endpoints, endpoint)
	}
	
	return endpoints
}

// NewIPv6Utils creates a new instance of IPv6Utils
func NewIPv6Utils() *IPv6Utils {
	return &IPv6Utils{}
} 