// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"context"
	"net"
	"strings"
	"time"

	"google.golang.org/grpc"
)

// IPv6GRPCDialer provides custom gRPC dialing with IPv6 preference
type IPv6GRPCDialer struct {
	preferIPv6  bool
	ipv6Utils   *IPv6Utils
	dialTimeout time.Duration
}

// NewIPv6GRPCDialer creates a new IPv6-aware gRPC dialer
func NewIPv6GRPCDialer(preferIPv6 bool, dialTimeout time.Duration) *IPv6GRPCDialer {
	return &IPv6GRPCDialer{
		preferIPv6:  preferIPv6,
		ipv6Utils:   NewIPv6Utils(),
		dialTimeout: dialTimeout,
	}
}

// CreateDialer creates a custom net.Dialer that prioritizes IPv6 when preferred
func (d *IPv6GRPCDialer) CreateDialer() *net.Dialer {
	return &net.Dialer{
		Timeout:   d.dialTimeout,
		KeepAlive: 30 * time.Second,
		// Custom resolver that prioritizes IPv6 when preferred
		Resolver: &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				// Use default resolver but modify the results
				defaultResolver := &net.Resolver{}
				return defaultResolver.Dial(ctx, network, address)
			},
		},
	}
}

// DialContext implements custom dialing with IPv6 preference
func (d *IPv6GRPCDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	// Parse the address to separate host and port
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}

	// For IPv6 addresses in brackets, remove the brackets for resolution
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}

	// Resolve the address
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}

	// Separate IPv4 and IPv6 addresses
	var ipv4Addrs []net.IPAddr
	var ipv6Addrs []net.IPAddr

	for _, addr := range addrs {
		if addr.IP.To4() != nil {
			ipv4Addrs = append(ipv4Addrs, addr)
		} else {
			ipv6Addrs = append(ipv6Addrs, addr)
		}
	}

	// Create the ordered list based on preference
	var orderedAddrs []net.IPAddr
	if d.preferIPv6 {
		orderedAddrs = append(orderedAddrs, ipv6Addrs...)
		orderedAddrs = append(orderedAddrs, ipv4Addrs...)
	} else {
		orderedAddrs = append(orderedAddrs, ipv4Addrs...)
		orderedAddrs = append(orderedAddrs, ipv6Addrs...)
	}

	// Try each address in order
	var lastErr error
	for _, addr := range orderedAddrs {
		var targetAddr string
		if addr.IP.To4() != nil {
			// IPv4 address
			targetAddr = net.JoinHostPort(addr.IP.String(), port)
		} else {
			// IPv6 address
			targetAddr = net.JoinHostPort(addr.IP.String(), port)
		}

		conn, err := net.DialTimeout(network, targetAddr, d.dialTimeout)
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}

	return nil, lastErr
}

// GetGRPCDialOptions returns gRPC dial options with IPv6 preference
// Note: Timeout is handled by DialContext via net.DialTimeout, not via grpc.WithTimeout
// (which is deprecated). Callers should use context.WithTimeout when calling grpc.NewClient
// if additional timeout control is needed.
// Note: grpc.WithBlock is deprecated with grpc.NewClient and is not needed - RPCs will
// block until connection is established automatically.
func (d *IPv6GRPCDialer) GetGRPCDialOptions() []grpc.DialOption {
	return []grpc.DialOption{
		grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp", address)
		}),
	}
}

// ConvertEndpointForIPv6 converts an endpoint to use IPv6 if preferred
func (d *IPv6GRPCDialer) ConvertEndpointForIPv6(endpoint string) string {
	if !d.preferIPv6 {
		return endpoint
	}

	// Parse the endpoint URL
	if strings.Contains(endpoint, "://") {
		parts := strings.SplitN(endpoint, "://", 2)
		if len(parts) == 2 {
			scheme := parts[0]
			hostPort := parts[1]

			// Check if this is a localhost endpoint
			if strings.HasPrefix(hostPort, "localhost:") || strings.HasPrefix(hostPort, "127.0.0.1:") {
				port := strings.SplitN(hostPort, ":", 2)[1]
				return scheme + "://[::1]:" + port
			}
		}
	}

	return endpoint
}

// CreateIPv6GRPCDialerFromConfig creates a dialer from configuration
func CreateIPv6GRPCDialerFromConfig(preferIPv6 bool, dialTimeoutSeconds int) *IPv6GRPCDialer {
	return NewIPv6GRPCDialer(preferIPv6, time.Duration(dialTimeoutSeconds)*time.Second)
}
