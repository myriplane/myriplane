// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"context"
	"testing"
	"time"
)

func TestNewIPv6GRPCDialer(t *testing.T) {
	dialer := NewIPv6GRPCDialer(true, 5*time.Second)
	
	if dialer == nil {
		t.Fatal("NewIPv6GRPCDialer returned nil")
	}
	
	if !dialer.preferIPv6 {
		t.Error("Expected preferIPv6 to be true")
	}
	
	if dialer.dialTimeout != 5*time.Second {
		t.Error("Expected dialTimeout to be 5 seconds")
	}
	
	if dialer.ipv6Utils == nil {
		t.Error("Expected ipv6Utils to be initialized")
	}
}

func TestIPv6GRPCDialer_ConvertEndpointForIPv6(t *testing.T) {
	tests := []struct {
		name       string
		preferIPv6 bool
		endpoint   string
		expected   string
	}{
		{
			name:       "IPv6 preferred - localhost",
			preferIPv6: true,
			endpoint:   "https://localhost:2379",
			expected:   "https://[::1]:2379",
		},
		{
			name:       "IPv6 preferred - 127.0.0.1",
			preferIPv6: true,
			endpoint:   "https://127.0.0.1:2379",
			expected:   "https://[::1]:2379",
		},
		{
			name:       "IPv6 not preferred - localhost",
			preferIPv6: false,
			endpoint:   "https://localhost:2379",
			expected:   "https://localhost:2379",
		},
		{
			name:       "IPv6 preferred - other host",
			preferIPv6: true,
			endpoint:   "https://example.com:2379",
			expected:   "https://example.com:2379",
		},
		{
			name:       "IPv6 preferred - no protocol",
			preferIPv6: true,
			endpoint:   "localhost:2379",
			expected:   "localhost:2379",
		},
	}
	
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dialer := NewIPv6GRPCDialer(test.preferIPv6, 5*time.Second)
			result := dialer.ConvertEndpointForIPv6(test.endpoint)
			
			if result != test.expected {
				t.Errorf("ConvertEndpointForIPv6(%s) = %s, expected %s", 
					test.endpoint, result, test.expected)
			}
		})
	}
}

func TestIPv6GRPCDialer_GetGRPCDialOptions(t *testing.T) {
	dialer := NewIPv6GRPCDialer(true, 5*time.Second)
	options := dialer.GetGRPCDialOptions()
	
	if len(options) == 0 {
		t.Error("Expected at least one gRPC dial option")
	}
	
	// We can't easily test the actual dialing without setting up a real server,
	// but we can verify that the options are created without error
	if options == nil {
		t.Error("Expected gRPC dial options to be non-nil")
	}
}

func TestCreateIPv6GRPCDialerFromConfig(t *testing.T) {
	dialer := CreateIPv6GRPCDialerFromConfig(true, 10)
	
	if dialer == nil {
		t.Fatal("CreateIPv6GRPCDialerFromConfig returned nil")
	}
	
	if !dialer.preferIPv6 {
		t.Error("Expected preferIPv6 to be true")
	}
	
	if dialer.dialTimeout != 10*time.Second {
		t.Error("Expected dialTimeout to be 10 seconds")
	}
}

func TestIPv6GRPCDialer_CreateDialer(t *testing.T) {
	grpcDialer := NewIPv6GRPCDialer(true, 5*time.Second)
	dialer := grpcDialer.CreateDialer()
	
	if dialer == nil {
		t.Fatal("CreateDialer returned nil")
	}
	
	if dialer.Timeout != 5*time.Second {
		t.Error("Expected dialer timeout to be 5 seconds")
	}
	
	if dialer.KeepAlive != 30*time.Second {
		t.Error("Expected dialer keep-alive to be 30 seconds")
	}
}

// Note: Testing actual dialing would require setting up mock servers
// These tests focus on the configuration and setup aspects
func TestIPv6GRPCDialer_DialContext_ParseAddress(t *testing.T) {
	dialer := NewIPv6GRPCDialer(true, 5*time.Second)
	
	// Test that the function doesn't panic with various address formats
	ctx := context.Background()
	
	// These will fail to connect but shouldn't panic
	testAddresses := []string{
		"localhost:8080",
		"[::1]:8080",
		"127.0.0.1:8080",
		"example.com:8080",
	}
	
	for _, addr := range testAddresses {
		t.Run("address_"+addr, func(t *testing.T) {
			// We expect this to fail (no server running), but it shouldn't panic
			_, err := dialer.DialContext(ctx, "tcp", addr)
			if err == nil {
				t.Logf("Unexpected success for address %s", addr)
			}
			// We're just testing that parsing doesn't panic
		})
	}
} 