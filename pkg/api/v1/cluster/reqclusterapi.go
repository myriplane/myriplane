// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package cluster

import (
	"context"
	"fmt"
	"net"

	spec "github.com/myriplane/pkg/apispec/v1/cluster"
)

func parseSubnet(subnet string) (*net.IPNet, error) {
	ip, ipnet, err := net.ParseCIDR(subnet)
	if err != nil {
		return nil, fmt.Errorf("invalid subnet: %w", err)
	}
	// Ensure the IP is either IPv4 or IPv6
	if ip.To4() == nil && ip.To16() == nil {
		return nil, fmt.Errorf("invalid IP address: %s", subnet)
	}
	return ipnet, nil
}

func NewClusterTemplateReq(ctx context.Context, req *spec.CreateClusterRequest) (resp *spec.CreateClusterResponse, err error) {
	if req == nil {
		return nil, fmt.Errorf("nil request")
	}
	if req.Options != nil {
		if req.Options.NodeSubnetRange != nil && len(*req.Options.NodeSubnetRange) > 0 {
			_, err = parseSubnet(*req.Options.NodeSubnetRange)
			if err != nil {
				return nil, fmt.Errorf("invalid node subnet range: %w", err)
			}
		}
	}

	// var jsonreq []byte
	// // encode json
	// jsonreq, err = json.Marshal(req)

	if err != nil {
		return nil, fmt.Errorf("failed to json marshal request: %w", err)
	}

	return &spec.CreateClusterResponse{}, nil
}
