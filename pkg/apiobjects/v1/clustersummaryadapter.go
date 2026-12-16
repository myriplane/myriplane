// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"time"

	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
)

// ClusterSummaryAdapter wraps a ClusterSummary for storage with CRDT support.
type ClusterSummaryAdapter struct {
	summary *ClusterSummary
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

// SerWrapClusterSummary creates a new adapter for a ClusterSummary.
func SerWrapClusterSummary(summary *ClusterSummary) *ClusterSummaryAdapter {
	ret := &ClusterSummaryAdapter{summary: summary}
	ret.Self = ret
	return ret
}

// Finalize prepares the ClusterSummary for storage.
func (a *ClusterSummaryAdapter) Finalize() error {
	if a.summary == nil {
		return fmt.Errorf("cluster summary is nil")
	}
	if a.summary.Apiver == "" {
		a.summary.Apiver = APIOBJECTS_VER
	}
	if a.summary.ClusterUuid == "" {
		return fmt.Errorf("cluster summary cluster_uuid is empty")
	}
	return nil
}

// GetSerialData serializes the ClusterSummary for storage.
func (a *ClusterSummaryAdapter) GetSerialData() ([]byte, error) {
	anyobj, err := MakeAnyObject(a.summary)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %w", err)
	}
	ret, err := proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %w", err)
	}
	return ret, nil
}

// GetClusterSummary returns the underlying ClusterSummary.
func (a *ClusterSummaryAdapter) GetClusterSummary() *ClusterSummary {
	return a.summary
}

// GetCRDTMetadata returns the CRDT metadata for this object.
func (a *ClusterSummaryAdapter) GetCRDTMetadata() *CRDTMetadata {
	if a.summary == nil {
		return nil
	}
	return a.summary.Crdt
}

// SetCRDTMetadata sets the CRDT metadata for this object.
func (a *ClusterSummaryAdapter) SetCRDTMetadata(meta *CRDTMetadata) {
	if a.summary != nil {
		a.summary.Crdt = meta
	}
}

// GetObjectType returns the type identifier for this object.
func (a *ClusterSummaryAdapter) GetObjectType() string {
	return "cluster_summary"
}

// GetObjectUUID returns the unique identifier for this object.
func (a *ClusterSummaryAdapter) GetObjectUUID() string {
	if a.summary == nil {
		return ""
	}
	return a.summary.ClusterUuid
}

// Merge combines this ClusterSummary with another version.
// ClusterSummary uses Last-Writer-Wins semantics based on HLC timestamp.
// This method satisfies the crdt.CRDTObject interface.
func (a *ClusterSummaryAdapter) Merge(other interface{}) (interface{}, error) {
	otherAdapter, ok := other.(*ClusterSummaryAdapter)
	if !ok {
		return nil, fmt.Errorf("cannot merge with non-ClusterSummaryAdapter object")
	}

	local := a.summary
	remote := otherAdapter.summary

	// Use HLC for conflict resolution (Last-Writer-Wins)
	localHLC := local.Crdt.GetHlc()
	remoteHLC := remote.Crdt.GetHlc()

	var winner *ClusterSummary
	if compareHLCTimestamps(localHLC, remoteHLC) >= 0 {
		winner = proto.Clone(local).(*ClusterSummary)
	} else {
		winner = proto.Clone(remote).(*ClusterSummary)
	}

	var result interface{} = SerWrapClusterSummary(winner)
	return result, nil
}

// NewClusterSummary creates a new ClusterSummary with initialized fields.
func NewClusterSummary(clusterUUID, clusterName, ownerMemberID, region, provider string) *ClusterSummary {
	now := time.Now().UnixNano()
	return &ClusterSummary{
		Apiver:        APIOBJECTS_VER,
		ClusterUuid:   clusterUUID,
		ClusterName:   clusterName,
		OwnerMemberId: ownerMemberID,
		Region:        region,
		Provider:      provider,
		Status:        "unknown",
		CreatedAtNs:   now,
		UpdatedAtNs:   now,
		Crdt: &CRDTMetadata{
			Vclock:        make(map[string]uint64),
			OwnerMemberId: ownerMemberID,
		},
	}
}

// ClusterSummaryFromCluster creates a ClusterSummary from a Cluster object.
// This extracts only the non-sensitive metadata suitable for federation replication.
func ClusterSummaryFromCluster(cluster *Cluster, ownerMemberID, region string) *ClusterSummary {
	now := time.Now().UnixNano()

	// Count VCs
	vcCount := int32(len(cluster.VcMap))

	// Count ready nodes
	nodeCount := int32(len(cluster.NodeWide))
	readyNodeCount := int32(0)
	for _, node := range cluster.NodeWide {
		if node.Ready {
			readyNodeCount++
		}
	}
	// Also check the non-wide node status
	if len(cluster.Node) > 0 {
		nodeCount = int32(len(cluster.Node))
		readyNodeCount = 0
		for _, node := range cluster.Node {
			if node.Ready {
				readyNodeCount++
			}
		}
	}

	// Get status from cluster stats
	status := "unknown"
	var lastContactNs int64
	if cluster.Stats != nil {
		status = cluster.Stats.CurrentStatus
		lastContactNs = int64(cluster.Stats.LastContact)
	}

	// Determine provider from cluster addresses or other heuristics
	provider := "unknown"
	// Provider detection could be enhanced based on cluster characteristics

	return &ClusterSummary{
		Apiver:         APIOBJECTS_VER,
		ClusterUuid:    cluster.Uuid,
		ClusterName:    cluster.Name,
		OwnerMemberId:  ownerMemberID,
		Region:         region,
		Provider:       provider,
		VcCapacity:     100, // Default capacity, could be configurable
		VcCount:        vcCount,
		Status:         status,
		LastContactNs:  lastContactNs,
		NodeCount:      nodeCount,
		ReadyNodeCount: readyNodeCount,
		CreatedAtNs:    cluster.Created,
		UpdatedAtNs:    now,
		Crdt: &CRDTMetadata{
			Vclock:        make(map[string]uint64),
			OwnerMemberId: ownerMemberID,
		},
	}
}

// NewClusterSummaryAdapter creates a new ClusterSummaryAdapter from a ClusterSummary.
// This is an alias for SerWrapClusterSummary for consistency with other adapters.
func NewClusterSummaryAdapter(summary *ClusterSummary) *ClusterSummaryAdapter {
	return SerWrapClusterSummary(summary)
}

// UpdateClusterSummaryFromCluster updates an existing ClusterSummary from a Cluster.
func UpdateClusterSummaryFromCluster(summary *ClusterSummary, cluster *Cluster) {
	now := time.Now().UnixNano()

	// Update VC count
	summary.VcCount = int32(len(cluster.VcMap))

	// Update node counts
	summary.NodeCount = int32(len(cluster.NodeWide))
	summary.ReadyNodeCount = 0
	for _, node := range cluster.NodeWide {
		if node.Ready {
			summary.ReadyNodeCount++
		}
	}
	if len(cluster.Node) > 0 {
		summary.NodeCount = int32(len(cluster.Node))
		summary.ReadyNodeCount = 0
		for _, node := range cluster.Node {
			if node.Ready {
				summary.ReadyNodeCount++
			}
		}
	}

	// Update status from cluster stats
	if cluster.Stats != nil {
		summary.Status = cluster.Stats.CurrentStatus
		summary.LastContactNs = int64(cluster.Stats.LastContact)
	}

	summary.UpdatedAtNs = now
}
