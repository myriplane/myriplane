// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"testing"
)

func TestIPv6Utils_IsIPv6(t *testing.T) {
	utils := NewIPv6Utils()
	
	tests := []struct {
		name     string
		address  string
		expected bool
	}{
		{"IPv6 loopback", "::1", true},
		{"IPv6 full address", "2001:db8:85a3::8a2e:370:7334", true},
		{"IPv6 compressed", "2001:db8::1", true},
		{"IPv4 address", "127.0.0.1", false},
		{"IPv4 mapped", "::ffff:192.0.2.1", false},
		{"Invalid address", "invalid", false},
		{"Empty string", "", false},
	}
	
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := utils.IsIPv6(test.address)
			if result != test.expected {
				t.Errorf("IsIPv6(%s) = %v, expected %v", test.address, result, test.expected)
			}
		})
	}
}

func TestIPv6Utils_IsIPv4(t *testing.T) {
	utils := NewIPv6Utils()
	
	tests := []struct {
		name     string
		address  string
		expected bool
	}{
		{"IPv4 loopback", "127.0.0.1", true},
		{"IPv4 address", "192.168.1.1", true},
		{"IPv6 address", "::1", false},
		{"IPv6 full address", "2001:db8:85a3::8a2e:370:7334", false},
		{"Invalid address", "invalid", false},
		{"Empty string", "", false},
	}
	
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := utils.IsIPv4(test.address)
			if result != test.expected {
				t.Errorf("IsIPv4(%s) = %v, expected %v", test.address, result, test.expected)
			}
		})
	}
}

func TestIPv6Utils_ConvertLoopbackToIPv6(t *testing.T) {
	utils := NewIPv6Utils()
	
	tests := []struct {
		name     string
		address  string
		expected string
	}{
		{"IPv4 loopback", "127.0.0.1", "::1"},
		{"IPv6 loopback", "::1", "::1"},
		{"Other IPv4", "192.168.1.1", "192.168.1.1"},
		{"Hostname", "localhost", "localhost"},
	}
	
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := utils.ConvertLoopbackToIPv6(test.address)
			if result != test.expected {
				t.Errorf("ConvertLoopbackToIPv6(%s) = %s, expected %s", test.address, result, test.expected)
			}
		})
	}
}

func TestIPv6Utils_GenerateDualStackAddresses(t *testing.T) {
	utils := NewIPv6Utils()
	
	tests := []struct {
		name     string
		address  string
		expected []string
	}{
		{"IPv4 loopback", "127.0.0.1", []string{"127.0.0.1", "::1"}},
		{"IPv6 loopback", "::1", []string{"::1", "127.0.0.1"}},
		{"localhost", "localhost", []string{"127.0.0.1", "::1"}},
		{"Other IPv4", "192.168.1.1", []string{"192.168.1.1"}},
		{"Other IPv6", "2001:db8::1", []string{"2001:db8::1"}},
	}
	
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := utils.GenerateDualStackAddresses(test.address)
			if len(result) != len(test.expected) {
				t.Errorf("GenerateDualStackAddresses(%s) = %v, expected %v", test.address, result, test.expected)
				return
			}
			for i, addr := range result {
				if addr != test.expected[i] {
					t.Errorf("GenerateDualStackAddresses(%s)[%d] = %s, expected %s", test.address, i, addr, test.expected[i])
				}
			}
		})
	}
}

func TestIPv6Utils_CreateDualStackEndpoint(t *testing.T) {
	utils := NewIPv6Utils()
	
	tests := []struct {
		name     string
		protocol string
		address  string
		port     string
		expected []string
	}{
		{
			"IPv4 loopback HTTPS",
			"https",
			"127.0.0.1",
			"2379",
			[]string{"https://127.0.0.1:2379", "https://[::1]:2379"},
		},
		{
			"IPv6 loopback HTTP",
			"http",
			"::1",
			"8080",
			[]string{"http://[::1]:8080", "http://127.0.0.1:8080"},
		},
		{
			"localhost HTTP",
			"http",
			"localhost",
			"5555",
			[]string{"http://127.0.0.1:5555", "http://[::1]:5555"},
		},
	}
	
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := utils.CreateDualStackEndpoint(test.protocol, test.address, test.port)
			if len(result) != len(test.expected) {
				t.Errorf("CreateDualStackEndpoint(%s, %s, %s) = %v, expected %v", 
					test.protocol, test.address, test.port, result, test.expected)
				return
			}
			for i, endpoint := range result {
				if endpoint != test.expected[i] {
					t.Errorf("CreateDualStackEndpoint(%s, %s, %s)[%d] = %s, expected %s", 
						test.protocol, test.address, test.port, i, endpoint, test.expected[i])
				}
			}
		})
	}
}

func TestIPv6Utils_GetPreferredIPVersion(t *testing.T) {
	utils := NewIPv6Utils()
	
	tests := []struct {
		name     string
		address  string
		expected string
	}{
		{"IPv4 address", "127.0.0.1", "ipv4"},
		{"IPv6 address", "::1", "ipv6"},
		{"IPv6 full address", "2001:db8::1", "ipv6"},
		{"Invalid address", "invalid", "unknown"},
		{"Empty string", "", "unknown"},
	}
	
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := utils.GetPreferredIPVersion(test.address)
			if result != test.expected {
				t.Errorf("GetPreferredIPVersion(%s) = %s, expected %s", test.address, result, test.expected)
			}
		})
	}
} 