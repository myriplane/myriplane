// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package etcd

import (
	"testing"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
)

func TestPutGetRootUser(t *testing.T) {

	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	obj := &apiobjects.RootUser{}
	obj.Apiver = "1"
	obj.Email = "test@test.com"

	wrapper := apiobjects.SerWrapRootUser(obj)

	err = etcdstore.PutObject("key", wrapper)
	if err != nil {
		//		t.Errorf("Error putting object: %v", err)
		printSetupError(t, err)
	}

	val, err := etcdstore.GetObject("key")
	retobj, ok := val.(*apiobjects.RootUser)

	if !ok {
		t.Errorf("Error getting object (cast error): %v", err)
		return
	}

	if err != nil {
		t.Errorf("Error getting object: %v", err)
		return
	}

	if retobj.Email != "test@test.com" {
		t.Errorf("Expected value 'value', got %s", retobj.Email)
	}

}
