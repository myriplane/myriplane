// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package registry

import (
	"fmt"
	"time"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// Artifact is commented out in the protobuf, so commenting out the adapter too
// type ArtifactAdapter struct {
// 	a *Artifact
// 	common.DefaultIndexHandler
// 	common.DeepCopyHandler
// }

const ()

// func SerWrapaArtifact(art *Artifact) *ArtifactAdapter {
// 	ret := &ArtifactAdapter{
// 		a: art,
// 	}
// 	ret.Self = ret
// 	return ret
// }

// func (ua *ArtifactAdapter) Finalize() error {
// 	if ua.a == nil {
// 		return fmt.Errorf("cluster is nil")
// 	}
// 	if ua.a.Uuid == "" {
// 		return fmt.Errorf("artifact uuid is empty")
// 	}
// 	now := time.Now().UnixNano()
// 	if ua.a.Created == 0 {
// 		ua.a.Created = now
// 	}
// 	return nil
// }

// func (ua *UserAdapter) GetProtoMsg() (proto.Message, bool) {
// 	return ua.user, true
// }

// func (ua *ArtifactAdapter) GetSerialData() (ret []byte, err error) {
// 	var anyobj *anypb.Any
// 	anyobj, err = apiobjects.MakeAnyObject(ua.a)
// 	if err != nil {
// 		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
// 	}
// 	ret, err = proto.Marshal(anyobj)
// 	if err != nil {
// 		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
// 	}
// 	return
// }

type CredsAdapter struct {
	c *Creds
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapCreds(creds *Creds) *CredsAdapter {
	ret := &CredsAdapter{
		c: creds,
	}
	ret.Self = ret
	return ret
}

func (ca *CredsAdapter) Finalize() error {
	if ca.c == nil {
		return fmt.Errorf("creds is nil")
	}
	if ca.c.Uuid == "" {
		return fmt.Errorf("creds uuid is empty")
	}
	if ca.c.Created == 0 {
		ca.c.Created = time.Now().Unix()
	}
	return nil
}

func (ca *CredsAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = apiobjects.MakeAnyObject(ca.c)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}

type PublishedArtifactAdapter struct {
	pa *PublishedArtifact
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapPublishedArtifact(pa *PublishedArtifact) *PublishedArtifactAdapter {
	ret := &PublishedArtifactAdapter{
		pa: pa,
	}
	ret.Self = ret
	return ret
}

func (pa *PublishedArtifactAdapter) Finalize() error {
	if pa.pa == nil {
		return fmt.Errorf("published artifact is nil")
	}
	if pa.pa.Uuid == "" {
		return fmt.Errorf("published artifact uuid is empty")
	}
	if pa.pa.Created == 0 {
		pa.pa.Created = time.Now().Unix()
	}
	return nil
}

func (pa *PublishedArtifactAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = apiobjects.MakeAnyObject(pa.pa)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}

type ManifestReferenceAdapter struct {
	mr *ManifestReference
	common.DefaultIndexHandler
	common.DeepCopyHandler
}

func SerWrapManifestReference(mr *ManifestReference) *ManifestReferenceAdapter {
	ret := &ManifestReferenceAdapter{
		mr: mr,
	}
	ret.Self = ret
	return ret
}

func (mr *ManifestReferenceAdapter) Finalize() error {
	if mr.mr == nil {
		return fmt.Errorf("manifest reference is nil")
	}
	if mr.mr.Uuid == "" {
		return fmt.Errorf("manifest reference uuid is empty")
	}
	if mr.mr.Created == 0 {
		mr.mr.Created = time.Now().Unix()
	}
	return nil
}

func (mr *ManifestReferenceAdapter) GetSerialData() (ret []byte, err error) {
	var anyobj *anypb.Any
	anyobj, err = apiobjects.MakeAnyObject(mr.mr)
	if err != nil {
		return nil, fmt.Errorf("error creating 'any' for protobuf: %v", err)
	}
	ret, err = proto.Marshal(anyobj)
	if err != nil {
		return nil, fmt.Errorf("error marshalling protobuf: %v", err)
	}
	return
}
