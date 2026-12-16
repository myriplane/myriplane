// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package object

import (
	"fmt"

	"github.com/davecgh/go-spew/spew"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// func unmarshalAnyDynamic(anyMsg *anypb.Any) (proto.Message, error) {
// 	messageType, err := protoregistry.GlobalTypes.FindMessageByURL(anyMsg.TypeUrl)
// 	if err != nil {
// 		return nil, fmt.Errorf("unknown message type: %s", anyMsg.TypeUrl)
// 	}

// 	msg := messageType.New().Interface() // Create a new instance
// 	if err := anyMsg.UnmarshalTo(msg); err != nil {
// 		return nil, fmt.Errorf("failed to unmarshal Any: %w", err)
// 	}

// 	return msg, nil
// }

// func unmarshalAnyDynamic(anyMsg *anypb.Any) (ret interface{}, err error) {
// 	// Lookup the registered protobuf message type using the TypeUrl
// 	// messageType, err := protoregistry.GlobalTypes.FindMessageByURL(anyMsg.TypeUrl)
// 	// if err != nil {
// 	// 	return nil, fmt.Errorf("unknown message type: %s", anyMsg.TypeUrl)
// 	// }

// 	ret, err = anyMsg.UnmarshalNew()
// 	if err != nil {
// 		return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v", err)
// 	}

// 	// Create a new instance of the Go type for this message
// 	// msg := messageType.New().Interface()

// 	// // Unmarshal the Any message into the newly created instance
// 	// if err := anyMsg.UnmarshalTo(msg); err != nil {
// 	// 	return nil, fmt.Errorf("failed to unmarshal Any: %w", err)
// 	// }

// 	return ret, nil
// }

func FromBytesToObj(objtype string, objbytes []byte) (ret interface{}, err error) {
	// if the object does not support a protobuf encoding, then we cannot deep copy
	receivedAny := &anypb.Any{}
	log.Debugf("Unmarshalling %s", objtype)
	spew.Dump(objbytes)
	if err := proto.Unmarshal(objbytes, receivedAny); err != nil {
		log.Errorf("Failed to unmarshal bytes into Any: %v", err)
		return nil, fmt.Errorf("failed to unmarshal bytes into Any: %v", err)
	}

	ret, err = receivedAny.UnmarshalNew()
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v", err)
	}

	return
	// switch objtype {
	// case spec.OBJECT_METADEPLOYMENT:

	// 	return
	// case "hook":
	// 	return hook.FromBytes(objbytes)
	// case "vc":
	// 	return vc.FromBytes(objbytes)
	// case "cluster":
	// 	return cluster.FromBytes(objbytes)
	// default:
	// 	return nil, fmt.Errorf("unknown object type: %s", objtype)
	// }
}

func FromProtojsonToObj(objtype string, objbytes []byte) (ret interface{}, err error) {
	// if the object does not support a protobuf encoding, then we cannot deep copy
	receivedAny := &anypb.Any{}
	log.Debugf("Unmarshalling %s", objtype)
	log.Debugf("JSON %s", string(objbytes))
	//	spew.Dump(objbytes)
	if err := protojson.Unmarshal(objbytes, receivedAny); err != nil {
		log.Errorf("Failed to unmarshal bytes into Any: %v", err)
		return nil, fmt.Errorf("failed to unmarshal bytes into Any: %v", err)
	}

	ret, err = receivedAny.UnmarshalNew()
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v", err)
	}

	return
}
