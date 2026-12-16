// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package crdt

import (
	"fmt"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// OutboxEntryAdapter wraps a GossipOutboxEntry for storage.
type OutboxEntryAdapter struct {
	entry *v1.GossipOutboxEntry
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

// NewOutboxEntryAdapter creates a new adapter for an outbox entry.
func NewOutboxEntryAdapter(entry *v1.GossipOutboxEntry) *OutboxEntryAdapter {
	ret := &OutboxEntryAdapter{entry: entry}
	ret.Self = ret
	return ret
}

// Finalize prepares the entry for storage.
func (a *OutboxEntryAdapter) Finalize() error {
	if a.entry == nil {
		return fmt.Errorf("outbox entry is nil")
	}
	if a.entry.Uuid == "" {
		return fmt.Errorf("outbox entry uuid is empty")
	}
	return nil
}

// GetSerialData serializes the entry for storage.
func (a *OutboxEntryAdapter) GetSerialData() ([]byte, error) {
	anyobj, err := anypb.New(a.entry)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %w", err)
	}
	ret, err := proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %w", err)
	}
	return ret, nil
}

// GetEntry returns the underlying outbox entry.
func (a *OutboxEntryAdapter) GetEntry() *v1.GossipOutboxEntry {
	return a.entry
}

// FederationMemberAdapter wraps a FederationMember for storage.
type FederationMemberAdapter struct {
	member *v1.FederationMember
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

// NewFederationMemberAdapter creates a new adapter for a federation member.
func NewFederationMemberAdapter(member *v1.FederationMember) *FederationMemberAdapter {
	ret := &FederationMemberAdapter{member: member}
	ret.Self = ret
	return ret
}

// Finalize prepares the member for storage.
func (a *FederationMemberAdapter) Finalize() error {
	if a.member == nil {
		return fmt.Errorf("federation member is nil")
	}
	if a.member.Apiver == "" {
		a.member.Apiver = v1.APIOBJECTS_VER
	}
	if a.member.Uuid == "" {
		return fmt.Errorf("federation member uuid is empty")
	}
	return nil
}

// GetSerialData serializes the member for storage.
func (a *FederationMemberAdapter) GetSerialData() ([]byte, error) {
	anyobj, err := anypb.New(a.member)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %w", err)
	}
	ret, err := proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %w", err)
	}
	return ret, nil
}

// GetMember returns the underlying federation member.
func (a *FederationMemberAdapter) GetMember() *v1.FederationMember {
	return a.member
}

// FederationConfigAdapter wraps a FederationConfig for storage.
type FederationConfigAdapter struct {
	config *v1.FederationConfig
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

// NewFederationConfigAdapter creates a new adapter for a federation config.
func NewFederationConfigAdapter(config *v1.FederationConfig) *FederationConfigAdapter {
	ret := &FederationConfigAdapter{config: config}
	ret.Self = ret
	return ret
}

// Finalize prepares the config for storage.
func (a *FederationConfigAdapter) Finalize() error {
	if a.config == nil {
		return fmt.Errorf("federation config is nil")
	}
	if a.config.Apiver == "" {
		a.config.Apiver = v1.APIOBJECTS_VER
	}
	return nil
}

// GetSerialData serializes the config for storage.
func (a *FederationConfigAdapter) GetSerialData() ([]byte, error) {
	anyobj, err := anypb.New(a.config)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %w", err)
	}
	ret, err := proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %w", err)
	}
	return ret, nil
}

// GetConfig returns the underlying federation config.
func (a *FederationConfigAdapter) GetConfig() *v1.FederationConfig {
	return a.config
}
