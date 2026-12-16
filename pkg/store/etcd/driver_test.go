// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package etcd

import (
	"fmt"
	"strings"
	"testing"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
	"github.com/stretchr/testify/assert"
)

func printSetupError(t *testing.T, err error) {
	t.Errorf("Is etcd running? is etcd0 hostname set? Can ssl certs be found? Error: %v", err)
}

func TestEctdPutAndGet(t *testing.T) {

	etcdstore, err := NewEtcdStore(&testetcdconfig, OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	err = etcdstore.Put("key", []byte("value"))
	if err != nil {
		printSetupError(t, err)
	}

	value, err := etcdstore.Get("key")
	if err != nil {
		t.Errorf("Error getting value: %v", err)
	}
	// check result
	if string(value) != "value" {
		t.Errorf("Expected value 'value', got %s", string(value))
	}
}

func TestEmptyGetObject(t *testing.T) {

	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	// obj := &apiobjects.User{}

	// obj.Identity = "test@test.com"
	// obj.Uuid = "1234"
	// wrapper := apiobjects.SerWrapUser(obj)

	result, err := etcdstore.GetObject("NOTEXIST")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}

	if result != nil {
		t.Errorf("Expected nil result, got %v", result)
	}

	// err = etcdstore.PutObject("key", wrapper)
	// if err != nil {
	// 	//		t.Errorf("Error putting object: %v", err)
	// 	printSetupError(t, err)
	// }
}
func TestEtcdPutObjectAndGet(t *testing.T) {

	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	obj := &apiobjects.User{}

	obj.Identity = "test@test.com"
	obj.Uuid = "1234"
	wrapper := apiobjects.SerWrapUser(obj)

	err = etcdstore.PutObject("key", wrapper)
	if err != nil {
		//		t.Errorf("Error putting object: %v", err)
		printSetupError(t, err)
	}

	val, err := etcdstore.GetObject("key")
	retobj, ok := val.(*apiobjects.User)

	if !ok {
		t.Errorf("Error getting object (cast error): %v", err)
		return
	}

	if err != nil {
		t.Errorf("Error getting object: %v", err)
		return
	}

	if retobj.Identity != "test@test.com" {
		t.Errorf("Expected value 'value', got %s", retobj.Identity)
	}

	if retobj.Uuid != "1234" {
		t.Errorf("Expected value 'value', got %s", retobj.Uuid)
	}
}

func TestEtcdPutAllAndGetAll(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	coll := make(map[string][]byte)
	for i := 0; i < 10; i++ {
		coll[fmt.Sprintf("key%d", i)] = []byte(fmt.Sprintf("value%d", i))
	}

	err = etcdstore.DeleteAll("coll")
	if err != nil {
		t.Logf("Error deleting all: %v", err)
	}

	err = etcdstore.PutAll("coll", coll)
	if err != nil {
		printSetupError(t, err)
	}

	vals, err := etcdstore.GetAll("coll")
	if err != nil {
		t.Errorf("Error getting values: %v", err)
	}
	for k, v := range vals {
		t.Logf("Got key: %s, value: %s", k, string(v))
	}

	// test collection of objects
	coll2 := make(map[string]common.SerialAdapter)
	for i := 0; i < 10; i++ {
		obj := &apiobjects.User{}
		obj.Identity = fmt.Sprintf("test%d@test.com", i)
		obj.Uuid = fmt.Sprintf("uuid%d", i)
		wrapper := apiobjects.SerWrapUser(obj)
		coll2[fmt.Sprintf("user%d", i)] = wrapper
	}

	err = etcdstore.PutObjects("coll2", coll2)
	if err != nil {
		t.Errorf("Error putting objects: %v", err)
	}
	// get objects
	vals2, err := etcdstore.GetObjects("coll2")
	if err != nil {
		t.Errorf("Error getting objects: %v", err)
	}
	for k, v := range vals2 {
		t.Logf("Got key: %s, value: %v", k, v)
	}
}

func TestEtcdPutAllEraseAndGetAll(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	coll := make(map[string][]byte)
	for i := 0; i < 10; i++ {
		coll[fmt.Sprintf("key%d", i)] = []byte(fmt.Sprintf("value%d", i))
	}

	err = etcdstore.PutAll("coll", coll)
	if err != nil {
		printSetupError(t, err)
	}

	vals, err := etcdstore.GetAll("coll")
	if err != nil {
		t.Errorf("Error getting values: %v", err)
	}
	for k, v := range vals {
		t.Logf("Got key: %s, value: %s", k, string(v))
	}

	err = etcdstore.DeleteAll("coll")
	if err != nil {
		t.Errorf("Error deleting 'coll'")
	}
	vals, err = etcdstore.GetAll("coll")
	if err != nil {
		t.Errorf("Error getting values: %v", err)
	}
	if len(vals) > 0 {
		t.Errorf("deletion failed (%d)", len(vals))
	}

	err = etcdstore.DeleteAll("coll2/")
	if err != nil {
		t.Errorf("Error deleting all: %v", err)
	}
	vals, err = etcdstore.GetAll("coll2/")
	if err != nil {
		t.Errorf("Error getting values: %v", err)
	}
	if len(vals) > 0 {
		t.Errorf("deletion failed (%d)", len(vals))
	}

	// test collection of objects
	coll2 := make(map[string]common.SerialAdapter)
	for i := 0; i < 10; i++ {
		obj := &apiobjects.User{}
		obj.Identity = fmt.Sprintf("test%d@test.com", i)
		obj.Uuid = fmt.Sprintf("uuid%d", i)
		wrapper := apiobjects.SerWrapUser(obj)
		coll2[fmt.Sprintf("user%d", i)] = wrapper
	}

	_ = etcdstore.PutObjects("coll2/", coll2)
	if err != nil {
		t.Errorf("Error putting objects: %v", err)
	}

	// test collection of objects
	coll3 := make(map[string]common.SerialAdapter)
	for i := 0; i < 10; i++ {
		obj := &apiobjects.User{}
		obj.Identity = fmt.Sprintf("abc%d@test.com", i)
		obj.Uuid = fmt.Sprintf("UUID%d", i)
		wrapper := apiobjects.SerWrapUser(obj)
		coll3[fmt.Sprintf("USER%d", i)] = wrapper
	}

	err = etcdstore.PutObjects("coll2/", coll3, common.OptionRemoveExisting(), common.OptionDebuglevel(2))
	//etcdstore.PutObjects("coll2/", coll3, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error putting objects: %v", err)
	}

	// get objects
	vals2, err := etcdstore.GetObjects("coll2/")
	if err != nil {
		t.Errorf("Error getting objects: %v", err)
	}
	for k, v := range vals2 {
		t.Logf("Got key: %s, value: %v", k, v)
		if strings.HasPrefix(k, "coll2/user") {
			t.Errorf("Found key that should have been removed: %s", k)
		}
		user, ok := v.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if strings.HasPrefix(user.Identity, "test") {
			t.Errorf("Found user (Identity) that should have been removed: %v", user)
		}
	}

}

func TestMutateCollection(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	err = etcdstore.DeleteAll("coll2/")
	if err != nil {
		t.Logf("Error deleting all: %v", err)
	}

	// test collection of objects
	coll := make(map[string]common.SerialAdapter)
	for i := 0; i < 10; i++ {
		obj := &apiobjects.User{}
		obj.Identity = fmt.Sprintf("test%d@test.com", i)
		obj.Uuid = fmt.Sprintf("uuid%d", i)
		wrapper := apiobjects.SerWrapUser(obj)
		coll[fmt.Sprintf("user%d", i)] = wrapper
	}

	_ = etcdstore.PutObjects("coll2", coll)
	if err != nil {
		t.Errorf("Error putting objects: %v", err)
	}

	// get objects
	// vals2, err := etcdstore.GetObjects("coll2/")
	// if err != nil {
	// 	t.Errorf("Error getting objects: %v", err)
	// }

	deleteByUuid := "uuid5"
	skipByUuid := "uuid7"

	mutator := func(objs map[string]*common.Unwrappable) (err error) {
		for k, v := range objs {
			err = v.Unwrap()
			if err != nil {
				t.Errorf("Error unwrapping object (%s): %v", k, err)
				return
			}
			user, ok := v.Obj().(*apiobjects.User)
			if !ok {
				t.Errorf("Error casting user: %v", err)
				err = fmt.Errorf("Error casting user")
				return
			}
			if user.Uuid == skipByUuid {
				continue
			}
			if user.Uuid == deleteByUuid {
				delete(objs, k)
			} else {
				user.Identity = "XX-" + user.Identity
				// make sure to set it back in the maps
				// as a SerialAdapter
				t.Logf("mutator rewrap @key: %s", k)
				err2 := v.Rewrap(apiobjects.SerWrapUser(user))
				if err2 != nil {
					t.Errorf("Error rewrapping object (%s): %v", k, err2)
					return
				}
			}
		}
		// add a user
		newuser := &apiobjects.User{}
		newuser.Identity = "newuser@test.com"
		newuser.Uuid = "newuuid"
		obj := apiobjects.SerWrapUser(newuser)
		objs["newuser"] = common.NewUnwrappableFromObj(obj)
		return
	}

	// mutate collection
	err = etcdstore.MutateCollection("coll2/", mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating objects: %v", err)
	}

	// get objects
	vals2, err := etcdstore.GetObjects("coll2/")
	if err != nil {
		t.Errorf("Error getting objects: %v", err)
	}
	for k, v := range vals2 {
		t.Logf("Got key: %s, value: %v", k, v)
		user, ok := v.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if user == nil {
			t.Errorf("Got nil object")
			continue
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			if user.Uuid == skipByUuid {
				continue
			}
			if user.Uuid == "newuuid" {
				continue
			}
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
		if user.Uuid == deleteByUuid {
			t.Errorf("Found user that should have been removed: %v", user)
		}
	}
	_, ok := vals2["newuser"]
	if !ok {
		t.Errorf("Don't have added 'newuser'")
	}

}

// Tests mutate collection and makes sure it will delete a collection member
func TestMutateCollectionDeleteOne(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	err = etcdstore.DeleteAll("coll2deleteone/")
	if err != nil {
		t.Logf("Error deleting all: %v", err)
	}

	// test collection of objects
	// coll := make(map[string]common.SerialAdapter)
	// for i := 0; i < 10; i++ {
	// 	obj := &apiobjects.User{}
	// 	obj.Identity = fmt.Sprintf("test%d@test.com", i)
	// 	obj.Uuid = fmt.Sprintf("uuid%d", i)
	// 	wrapper := apiobjects.SerWrapUser(obj)
	// 	coll[fmt.Sprintf("user%d", i)] = wrapper
	// }

	// etcdstore.PutObjects("coll2deleteone", coll)
	// if err != nil {
	// 	t.Errorf("Error putting objects: %v", err)
	// }

	// get objects
	// vals2, err := etcdstore.GetObjects("coll2/")
	// if err != nil {
	// 	t.Errorf("Error getting objects: %v", err)
	// }

	mutatorcreate := func(m map[string]*common.Unwrappable) (err error) {
		for i := 0; i < 10; i++ {
			obj := &apiobjects.User{}
			obj.Identity = fmt.Sprintf("test%d@test.com", i)
			obj.Uuid = fmt.Sprintf("uuid%d", i)
			wrapper := apiobjects.SerWrapUser(obj)
			m[fmt.Sprintf("user%d", i)] = common.NewUnwrappableFromObj(wrapper)
		}
		return
	}

	err = etcdstore.MutateCollection("coll2deleteone", mutatorcreate, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating objects (at create): %v", err)
		return
	}

	deleteByUuid := "uuid3"
	skipByUuid := "uuid7"

	var diddelete bool

	mutator := func(objs map[string]*common.Unwrappable) (err error) {
		for k, v := range objs {
			err = v.Unwrap()
			if err != nil {
				t.Errorf("Error unwrapping object (%s): %v", k, err)
				return
			}
			user, ok := v.Obj().(*apiobjects.User)
			if !ok {
				t.Errorf("Error casting user: %v", err)
				err = fmt.Errorf("Error casting user")
				return
			}
			if user.Uuid == skipByUuid {
				continue
			}
			if user.Uuid == deleteByUuid {
				diddelete = true
				delete(objs, k)
			} else {
				user.Identity = "XX-" + user.Identity
				// make sure to set it back in the maps
				// as a SerialAdapter
				t.Logf("mutator rewrap @key: %s", k)
				err2 := v.Rewrap(apiobjects.SerWrapUser(user))
				if err2 != nil {
					t.Errorf("Error rewrapping object (%s): %v", k, err2)
					return
				}
			}
		}
		// add a user
		newuser := &apiobjects.User{}
		newuser.Identity = "newuser@test.com"
		newuser.Uuid = "newuuid"
		obj := apiobjects.SerWrapUser(newuser)
		objs["newuser"] = common.NewUnwrappableFromObj(obj)
		return
	}

	// mutate collection
	err = etcdstore.MutateCollection("coll2deleteone", mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating objects: %v", err)
	}

	assert.True(t, diddelete)

	mutator2 := func(objs map[string]*common.Unwrappable) (err error) {
		for k, v := range objs {
			err = v.Unwrap()
			if err != nil {
				t.Errorf("Error unwrapping object (%s): %v", k, err)
				return
			}
			user, ok := v.Obj().(*apiobjects.User)
			if !ok {
				t.Errorf("Error casting user: %v", err)
				err = fmt.Errorf("Error casting user")
				return
			}
			t.Logf("mutator2 rewrap @key: %s", k)
			err2 := v.Rewrap(apiobjects.SerWrapUser(user))
			if err2 != nil {
				t.Errorf("Error rewrapping object (%s): %v", k, err2)
				return
			}
		}
		return
	}

	// mutate collection
	err = etcdstore.MutateCollection("coll2deleteone", mutator2, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating objects: %v", err)
	}

	// get objects
	vals2, err := etcdstore.GetObjects("coll2deleteone/")
	if err != nil {
		t.Errorf("Error getting objects: %v", err)
	}
	for k, v := range vals2 {
		t.Logf("Got key: %s, value: %v", k, v)
		user, ok := v.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if user == nil {
			t.Errorf("Got nil object")
			continue
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			if user.Uuid == skipByUuid {
				continue
			}
			if user.Uuid == "newuuid" {
				continue
			}
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
		if user.Uuid == deleteByUuid {
			t.Errorf("Found user that should have been removed: %v", user)
		}
	}
	_, ok := vals2["newuser"]
	if !ok {
		t.Errorf("Don't have added 'newuser'")
	}

}

func TestMutateCollectionMany(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	err = etcdstore.DeleteAll("coll2many/")
	if err != nil {
		t.Logf("Error deleting all: %v", err)
	}

	// test collection of objects

	offset := 0
	coll := make(map[string]common.SerialAdapter)
	for n := 0; n < 100; n++ {

		offset = n * 10
		for i := 0; i < 10; i++ {
			z := offset + i
			obj := &apiobjects.User{}
			obj.Identity = fmt.Sprintf("test%d@test.com", z)
			obj.Uuid = fmt.Sprintf("uuid%d", z)
			wrapper := apiobjects.SerWrapUser(obj)
			coll[fmt.Sprintf("user%d", z)] = wrapper
		}

	}
	err = etcdstore.PutObjects("coll2many", coll)
	if err != nil {
		t.Errorf("Error putting objects: %v", err)
		return
	}

	// get objects
	// vals2, err := etcdstore.GetObjects("coll2/")
	// if err != nil {
	// 	t.Errorf("Error getting objects: %v", err)
	// }

	deleteByUuid := "uuid5"
	skipByUuid := "uuid7"

	mutator := func(objs map[string]*common.Unwrappable) (err error) {
		for k, v := range objs {
			err = v.Unwrap()
			if err != nil {
				t.Errorf("Error unwrapping object (%s): %v", k, err)
				return
			}
			user, ok := v.Obj().(*apiobjects.User)
			if !ok {
				t.Errorf("Error casting user: %v", err)
				err = fmt.Errorf("Error casting user")
				return
			}
			if user.Uuid == skipByUuid {
				continue
			}
			if user.Uuid == deleteByUuid {
				delete(objs, k)
			} else {
				user.Identity = "XX-" + user.Identity
				// make sure to set it back in the maps
				// as a SerialAdapter
				t.Logf("mutator rewrap @key: %s", k)
				err2 := v.Rewrap(apiobjects.SerWrapUser(user))
				if err2 != nil {
					t.Errorf("Error rewrapping object (%s): %v", k, err2)
					return
				}
			}
		}
		// add a user
		newuser := &apiobjects.User{}
		newuser.Identity = "newuser@test.com"
		newuser.Uuid = "newuuid"
		obj := apiobjects.SerWrapUser(newuser)
		objs["newuser"] = common.NewUnwrappableFromObj(obj)
		return
	}

	// mutate collection
	err = etcdstore.MutateCollection("coll2many/", mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating objects: %v", err)
		return
	}

	// get objects
	vals2, err := etcdstore.GetObjects("coll2many/")
	if err != nil {
		t.Errorf("Error getting objects: %v", err)
	}
	for k, v := range vals2 {
		t.Logf("Got key: %s, value: %v", k, v)
		user, ok := v.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if user == nil {
			t.Errorf("Got nil object")
			continue
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			if user.Uuid == skipByUuid {
				continue
			}
			if user.Uuid == "newuuid" {
				continue
			}
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
		if user.Uuid == deleteByUuid {
			t.Errorf("Found user that should have been removed: %v", user)
		}
	}
	_, ok := vals2["newuser"]
	if !ok {
		t.Errorf("Don't have added 'newuser'")
	}

}

func TestMutateCollectionWithIndexes(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}
	collectionbase := "coll2withindexes"
	err = etcdstore.DeleteAll(collectionbase + "/")
	if err != nil {
		t.Logf("Error deleting all: %v", err)
	}

	// test collection of objects
	coll := make(map[string]common.SerialAdapter)
	for i := 0; i < 10; i++ {
		obj := &apiobjects.User{}
		obj.Identity = fmt.Sprintf("test%d@test.com", i)
		obj.Uuid = fmt.Sprintf("uuid%d", i)
		wrapper := apiobjects.SerWrapUser(obj)
		coll[fmt.Sprintf("user%d", i)] = wrapper
	}

	_ = etcdstore.PutObjects(collectionbase, coll)
	if err != nil {
		t.Errorf("Error putting objects: %v", err)
	}

	// get objects
	// vals2, err := etcdstore.GetObjects("coll2/")
	// if err != nil {
	// 	t.Errorf("Error getting objects: %v", err)
	// }

	deleteByUuid := "uuid5"
	skipByUuid := "uuid7"

	relativeIndex := "byIdentity"
	alternateIndex := "BYIdentityFOOL"
	alternateBase := "TestMutateAnotherIndex"

	mutator := func(objs map[string]*common.Unwrappable) (err error) {
		for k, v := range objs {
			err = v.Unwrap()
			if err != nil {
				t.Errorf("Error unwrapping object (%s): %v", k, err)
				return
			}
			t.Logf("mutator @key: %s", k)
			user, ok := v.Obj().(*apiobjects.User)
			if !ok {
				t.Errorf("Error casting user: %v", err)
				err = fmt.Errorf("Error casting user")
				return
			}
			if user.Uuid == skipByUuid {
				continue
			}
			if user.Uuid == deleteByUuid {
				delete(objs, k)
			} else {
				user.Identity = "XX-" + user.Identity
				// make sure to set it back in the maps
				// as a SerialAdapter
				wrap := apiobjects.SerWrapUser(user)
				wrap.Indexes(common.UpdateIndex(relativeIndex, user.Identity))
				wrap.Indexes(common.UpdateIndex(alternateIndex, user.Identity).Base(alternateBase))
				err2 := v.Rewrap(wrap)
				if err2 != nil {
					t.Errorf("Error rewrapping object (%s): %v", k, err2)
					return
				}
			}
		}
		// add a user
		newuser := &apiobjects.User{}
		newuser.Identity = "newuser@test.com"
		newuser.Uuid = "newuuid"
		obj := apiobjects.SerWrapUser(newuser)
		obj.Indexes(common.UpdateIndex(relativeIndex, newuser.Identity))
		obj.Indexes(common.UpdateIndex(alternateIndex, newuser.Identity).Base(alternateBase))
		objs["newuser"] = common.NewUnwrappableFromObj(obj)
		return
	}

	// mutate collection
	err = etcdstore.MutateCollection(collectionbase, mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating objects: %v", err)
	}

	// get objects
	vals2, err := etcdstore.GetObjects(collectionbase)
	if err != nil {
		t.Errorf("Error getting objects: %v", err)
	}
	for k, v := range vals2 {
		t.Logf("Got key: %s, value: %v", k, v)
		user, ok := v.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			if user.Uuid == skipByUuid {
				continue
			}
			if user.Uuid == "newuuid" {
				continue
			}
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
		if user.Uuid == deleteByUuid {
			t.Errorf("Found user that should have been removed: %v", user)
		}
	}
	_, ok := vals2["newuser"]
	if !ok {
		t.Errorf("Don't have added 'newuser'")
	}

	// now check by the relative index
	vals3, err := etcdstore.GetObjectsByIndex(collectionbase, relativeIndex, "")
	if err != nil {
		t.Errorf("Error getting values: %v", err)
	}
	for k, v := range vals3 {
		t.Logf("Got key: %s, value: %v", k, v)
		user, ok := v.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			if user.Identity != "newuser@test.com" {
				t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
			}
		}
		if user.Uuid == skipByUuid {
			continue
		}
		if user.Uuid == deleteByUuid {
			t.Errorf("Found user that should have been removed: %v", user)
		}
	}
	_, ok = vals3["newuser"]
	if !ok {
		t.Errorf("Don't have added 'newuser'")
	}

	// now check the alternate index
	vals4, err := etcdstore.GetObjectsByOtherIndex(alternateBase, alternateIndex, "")
	if err != nil {
		t.Errorf("Error getting values: %v", err)
	}
	for k, v := range vals4 {
		t.Logf("Got key: %s, value: %v", k, v)
		user, ok := v.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			if user.Identity != "newuser@test.com" {
				t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
			}
		}
		if user.Uuid == skipByUuid {
			continue
		}
		if user.Uuid == deleteByUuid {
			t.Errorf("Found user that should have been removed: %v", user)
		}
	}
	_, ok = vals4["newuser"]
	if !ok {
		t.Errorf("Don't have added 'newuser'")
	}

}

func TestMutateObject(t *testing.T) {

	keyname := "usertestmutateobj"
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	obj := &apiobjects.User{}
	obj.Identity = "tester@test.com"
	obj.Uuid = "1234"
	wrapper := apiobjects.SerWrapUser(obj)

	err = etcdstore.PutObject(keyname, wrapper)
	if err != nil {
		printSetupError(t, err)
	}

	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			err = fmt.Errorf("Error casting user")
			return
		}
		user.Identity = "XX-" + user.Identity
		err = obj.Rewrap(apiobjects.SerWrapUser(user))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}

	err = etcdstore.MutateObject(keyname, mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating object: %v", err)
	}

	val, err := etcdstore.GetObject(keyname, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
	}
}

func TestMutateValue(t *testing.T) {

	keyname := "usertestmutateval"
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	stuff := "blahblahsadadssd"
	stuffv := []byte(stuff)

	err = etcdstore.Put(keyname, stuffv)
	if err != nil {
		printSetupError(t, err)
	}

	mutator := func(key string, oldv []byte) (newv []byte, dodel bool, err error) {
		oldvstr := string(oldv)
		newv = []byte(oldvstr + "-newvalue")
		return newv, false, nil
	}

	err = etcdstore.MutateValue(keyname, mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating object: %v", err)
	}

	val, err := etcdstore.Get(keyname, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		vals := string(val)

		if stuff+"-newvalue" != vals {
			t.Errorf("Expected %s but got %s", stuff+"-newvalue", vals)
		}
	}
}

func TestMutateObjectEmpty(t *testing.T) {
	collname := "usertestmutateobjectempty"
	keyname := "testobj"
	keyfullpath := collname + "/" + keyname
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	err = etcdstore.DeleteAll(collname)
	if err != nil {
		t.Logf("Error deleting all: %v", err)
	}

	// obj := &apiobjects.User{}
	// obj.Identity = "tester@test.com"
	// obj.Uuid = "1234"
	// wrapper := apiobjects.SerWrapUser(obj)

	// err = etcdstore.PutObject(keyname, wrapper)
	// if err != nil {
	// 	printSetupError(t, err)
	// }

	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if ok {
			t.Logf("ok was true")
		}
		if user == nil {
			t.Logf("got nil User as expected")
			user = &apiobjects.User{}
			user.Identity = "test@test.com"
			user.Uuid = "1234"
		} else {
			t.Errorf("expected a nil object")
		}
		// if !ok {
		// 	t.Errorf("Error casting user: %v", err)
		// 	err = fmt.Errorf("Error casting user")
		// 	return
		// }
		err = obj.Rewrap(apiobjects.SerWrapUser(user))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
		}
		return
	}

	err = etcdstore.MutateObject(keyfullpath, mutator, common.OptionDebuglevel(2), common.OptionOrCreate())
	if err != nil {
		t.Errorf("Error mutating object: %v", err)
	}

	val, err := etcdstore.GetObject(keyfullpath, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if user.Identity != "test@test.com" {
			t.Errorf("Expected test@test.com, got %s", user.Identity)
		}
	}
}

func TestMutateValueEmpty(t *testing.T) {

	keyname := "emptyusertestmutateval"
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	stuff := "blahblahsadadssd"
	//	stuffv := []byte(stuff)

	err = etcdstore.Delete(keyname)
	if err != nil {
		t.Errorf("Error deleting key: %v", err)
	}

	mutator := func(key string, oldv []byte) (newv []byte, dodel bool, err error) {
		newv = []byte(stuff + "-newvalue")
		return newv, false, nil
	}

	err = etcdstore.MutateValue(keyname, mutator, common.OptionDebuglevel(2), common.OptionOrCreate())
	if err != nil {
		t.Errorf("Error mutating object: %v", err)
	}

	val, err := etcdstore.Get(keyname, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		vals := string(val)

		if stuff+"-newvalue" != vals {
			t.Errorf("Expected %s but got %s", stuff+"-newvalue", vals)
		}
	}
}

func TestMutateObjectFromIndex(t *testing.T) {
	basecollection := "usersTestsMutateObjectFromIndex"
	keyname := "usertestmutateobj"
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	obj := &apiobjects.User{}
	obj.Identity = "tester@test.com"
	obj.Uuid = "1234"
	wrapper := apiobjects.SerWrapUser(obj)
	wrapper.SetCollectionBase(basecollection)
	wrapper.Indexes(common.UpdateIndex("byIdentity", obj.Identity))
	err = etcdstore.PutObject(etcdstore.Join(basecollection, keyname), wrapper)
	if err != nil {
		printSetupError(t, err)
	}

	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			err = fmt.Errorf("Error casting user")
			return
		}
		user.Identity = "XX-" + user.Identity
		wrapper := apiobjects.SerWrapUser(user)
		wrapper.Indexes(common.UpdateIndex("byIdentity", user.Identity))
		wrapper.SetCollectionBase(basecollection)

		err = obj.Rewrap(wrapper)
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}

	err = etcdstore.MutateObjectFromIndex(basecollection, obj.Identity, "byIdentity", mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating object: %v", err)
	}

	val, err := etcdstore.GetObject(etcdstore.Join(basecollection, keyname), common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
	}

	// now check the alternate index
	val, err = etcdstore.GetObjectByCollectionIndex(basecollection, "byIdentity", "XX-"+obj.Identity, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
			return
		}
	}

}

// as above but tests a case where the index is not found
// but we want to create it anyway
func TestMutateObjectFromIndexOrCreate(t *testing.T) {
	basecollection := "usersTestsMutateObjectFromIndexOrCreate"
	keyname := "usertestmutateobj"
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	// wipe collection
	err = etcdstore.DeleteAll(basecollection)
	if err != nil {
		t.Errorf("Error deleting collection: %v", err)
	}

	obj := &apiobjects.User{}
	obj.Identity = "tester@test.com"
	obj.Uuid = "1234"
	// 	wrapper := apiobjects.SerWrapUser(obj)
	// 	wrapper.SetCollectionBase(basecollection)

	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}

		if obj.Obj() == nil {
			user := &apiobjects.User{}
			user.Identity = "tester@test.com"
			user.Uuid = "1234"
			wrapper := apiobjects.SerWrapUser(user)
			wrapper.SetCollectionBase(basecollection)
			wrapper.SetCollectionKey(keyname)
			err = obj.Rewrap(wrapper)
			if err != nil {
				t.Errorf("Error rewrapping object: %v", err)
				return
			}
		} else {
			// should not be reachable
			t.Errorf("Test hitting unreachable code - likely did not cleanup db correctly from previous test")
			return

			// user, ok := obj.Obj().(*apiobjects.User)
			// if !ok {
			// 	t.Errorf("Error casting user: %v", err)
			// 	err = fmt.Errorf("Error casting user")
			// 	return
			// }
			// user.Identity = "XX-" + user.Identity
			// wrapper := apiobjects.SerWrapUser(user)
			// wrapper.Indexes(common.UpdateIndex("byIdentity", user.Identity))
			// wrapper.SetCollectionBase(basecollection)

			// err = obj.Rewrap(wrapper)
			// if err != nil {
			// 	t.Errorf("Error rewrapping object: %v", err)
			// 	return
			// }
		}
		return
	}

	err = etcdstore.MutateObjectFromIndex(basecollection, obj.Identity, "byIdentity", mutator, common.OptionDebuglevel(2), common.OptionOrCreate())
	if err != nil {
		t.Errorf("Error mutating object: %v", err)
	}

	val, err := etcdstore.GetObject(etcdstore.Join(basecollection, keyname), common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if !strings.Contains(user.Identity, user.Identity) {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
	}

	// now check the alternate index
	val, err = etcdstore.GetObjectByCollectionIndex(basecollection, "byIdentity", obj.Identity, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if !strings.Contains(user.Identity, user.Identity) {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
			return
		}
	}

}

func TestMutateObjectWithIndexes(t *testing.T) {
	base := "baseofTestMutateObjectWithIndexes"
	baseotherindex := "baseOtherIndex"
	baseotherindexname := "userIdentity"
	keyname := "usertestmutateobj_index_this"
	fullkey := base + "/" + keyname
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	obj := &apiobjects.User{}
	obj.Identity = "tester@test.com"
	obj.Uuid = "1234"
	wrapper := apiobjects.SerWrapUser(obj)

	err = etcdstore.PutObject(fullkey, wrapper)
	if err != nil {
		printSetupError(t, err)
	}

	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			err = fmt.Errorf("Error casting user")
			return
		}
		user.Identity = "XX-" + user.Identity
		user.Uuid = "1234"
		userobj := apiobjects.SerWrapUser(user)
		//		userobj.Indexes(common.UpdateIndex("byIdentity", user.Identity, keyname).Base(base))
		userobj.Indexes(common.UpdateIndex("byIdentity", user.Identity))
		userobj.Indexes(common.UpdateIndex(baseotherindexname, user.Identity).Base(baseotherindex))
		err = obj.Rewrap(userobj)
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}

	err = etcdstore.MutateObject(fullkey, mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating object: %v", err)
	}

	val, err := etcdstore.GetObjectByCollectionIndex(base, "byIdentity", "XX-"+obj.Identity, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
	}
	t.Log("---------------")
	// now check the alternate index
	val, err = etcdstore.GetObjectByOtherIndex(baseotherindex, baseotherindexname, "XX-"+obj.Identity, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			return
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
			return
		}
	}

}

func TestMutateObjects(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	// add a user in
	obj := &apiobjects.User{}
	obj.Identity = "mutate1@test.com"
	obj.Uuid = "mutate1"
	wrapper := apiobjects.SerWrapUser(obj)

	err = etcdstore.PutObject("mutate1", wrapper)
	if err != nil {
		printSetupError(t, err)
	}

	// add a token in
	obj2 := &apiobjects.Session{}
	obj2.UserId = "mutate2"
	obj2.SessionId = "mutate2"
	obj2.TokenId = "tokenid"
	wrapper2 := apiobjects.SerWrapSession(obj2)

	err = etcdstore.PutObject("mutate2", wrapper2)
	if err != nil {
		printSetupError(t, err)
	}

	_ = etcdstore.MutateObjects(common.Mutate("mutate1", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			err = fmt.Errorf("Error casting user")
			return
		}
		user.Identity = "XX-" + user.Identity
		err = obj.Rewrap(apiobjects.SerWrapUser(user))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}), common.Mutate("mutate2", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		session, ok := obj.Obj().(*apiobjects.Session)
		if !ok {
			t.Errorf("Error casting session: %v", err)
			err = fmt.Errorf("Error casting session")
			return
		}
		session.UserId = "XX-" + session.UserId
		err = obj.Rewrap(apiobjects.SerWrapSession(session))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}))

	val, err := etcdstore.GetObject("mutate1")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
	}

	val2, err := etcdstore.GetObject("mutate2")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val2 == nil {
		t.Errorf("Got nil object")
	} else {
		session, ok := val2.(*apiobjects.Session)
		if !ok {
			t.Errorf("Error casting session: %v", err)
		}

		if !strings.HasPrefix(session.UserId, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", session.UserId)
		}
	}

}

func TestMutateObjectsWithDeletion(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	// add a user in
	obj := &apiobjects.User{}
	obj.Identity = "mutate1@test.com"
	obj.Uuid = "mutate1"
	wrapper := apiobjects.SerWrapUser(obj)

	err = etcdstore.PutObject("mutatedelete1", wrapper)
	if err != nil {
		printSetupError(t, err)
	}

	// add a token in
	obj2 := &apiobjects.Session{}
	obj2.UserId = "mutate2"
	obj2.SessionId = "mutate2"
	obj2.TokenId = "tokenid"
	wrapper2 := apiobjects.SerWrapSession(obj2)

	err = etcdstore.PutObject("mutatedelete2", wrapper2)
	if err != nil {
		printSetupError(t, err)
	}

	_ = etcdstore.MutateObjects(common.Mutate("mutate1", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			err = fmt.Errorf("Error casting user")
			return
		}
		user.Identity = "XX-" + user.Identity
		err = obj.Rewrap(apiobjects.SerWrapUser(user))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}), common.Mutate("mutate2", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		dodel = true
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		session, ok := obj.Obj().(*apiobjects.Session)
		if !ok {
			t.Errorf("Error casting session: %v", err)
			err = fmt.Errorf("Error casting session")
			return
		}
		session.UserId = "XX-" + session.UserId
		err = obj.Rewrap(apiobjects.SerWrapSession(session))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}))

	val, err := etcdstore.GetObject("mutate1")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
	}

	val2, err := etcdstore.GetObject("mutate2")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val2 != nil {
		t.Errorf("should have been nil")
	}

}

func TestMutateObjectsWithIndexes(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}
	baseUserIndex := "TestMutateObjects_Users"
	relativeIndex := "byIdentity"
	alternateBase := "altbaseofTestMutateObjectWithIndexes"
	alternateIndex := "BYIdentity"

	// add a user in
	obj := &apiobjects.User{}
	obj.Identity = "mutate1@test.com"
	obj.Uuid = "mutate1"
	wrapper := apiobjects.SerWrapUser(obj)

	err = etcdstore.PutObject(baseUserIndex+"/mutateuser", wrapper)
	if err != nil {
		printSetupError(t, err)
	}

	// add a token in
	obj2 := &apiobjects.Session{}
	obj2.UserId = "mutate2"
	obj2.SessionId = "mutate2"
	obj2.TokenId = "tokenid"
	wrapper2 := apiobjects.SerWrapSession(obj2)

	err = etcdstore.PutObject("mutate2", wrapper2)
	if err != nil {
		printSetupError(t, err)
	}

	err = etcdstore.MutateObjects(common.Mutate(baseUserIndex+"/mutateuser", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			err = fmt.Errorf("Error casting user")
			return
		}
		user.Identity = "XX-" + user.Identity
		wrap := apiobjects.SerWrapUser(user)
		wrap.Indexes(common.UpdateIndex(relativeIndex, user.Identity))
		wrap.Indexes(common.UpdateIndex(alternateIndex, user.Identity).Base(alternateBase))
		err = obj.Rewrap(wrap)
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}), common.Mutate("mutate2", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		session, ok := obj.Obj().(*apiobjects.Session)
		if !ok {
			t.Errorf("Error casting session: %v", err)
			err = fmt.Errorf("Error casting session")
			return
		}
		session.UserId = "XX-" + session.UserId
		err = obj.Rewrap(apiobjects.SerWrapSession(session))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}))

	if err != nil {
		t.Errorf("Error mutating objects: %v", err)
	}

	val, err := etcdstore.GetObject(baseUserIndex + "/mutateuser")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
		}
	}

	val2, err := etcdstore.GetObject("mutate2")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val2 == nil {
		t.Errorf("Got nil object")
	} else {
		session, ok := val2.(*apiobjects.Session)
		if !ok {
			t.Errorf("Error casting session: %v", err)
		}

		if !strings.HasPrefix(session.UserId, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", session.UserId)
		}
	}

	// now check the alternate index
	t.Log("---------------")
	val, err = etcdstore.GetObjectByOtherIndex(alternateBase, alternateIndex, "XX-"+obj.Identity, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			return
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
			return
		}
	}

	t.Log("---------------")
	// now check the collection index
	val, err = etcdstore.GetObjectByCollectionIndex(baseUserIndex, "byIdentity", "XX-"+obj.Identity, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			return
		}
		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Expected 'XX-' prefix, got %s", user.Identity)
			return
		}
	}

}

func TestEmptyMutateObjects(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	// add a user in
	obj := &apiobjects.User{}
	obj.Identity = "mutate1@test.com"
	obj.Uuid = "mutate1"
	wrapper := apiobjects.SerWrapUser(obj)

	err = etcdstore.PutObject("mutate1", wrapper)
	if err != nil {
		printSetupError(t, err)
	}

	err = etcdstore.Delete("mutate2")
	if err != nil {
		t.Errorf("could not delete mutate2 key - to clear for test. %v", err)
	}
	// // add a token in
	// obj2 := &apiobjects.Session{}
	// obj2.UserId = "mutate2"
	// obj2.SessionId = "mutate2"
	// obj2.TokenId = "tokenid"
	// wrapper2 := apiobjects.SerWrapSession(obj2)

	// err = etcdstore.PutObject("mutate2", wrapper2)
	// if err != nil {
	// 	printSetupError(t, err)
	// }

	err = etcdstore.MutateObjects(common.Mutate("mutate1", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			err = fmt.Errorf("Error casting user")
			return
		}
		user.Identity = "XX-" + user.Identity
		err = obj.Rewrap(apiobjects.SerWrapUser(user))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}), common.Mutate("mutate2", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		session, ok := obj.Obj().(*apiobjects.Session)
		if !ok {
			t.Logf("expected Error casting session. It's nil.")
		}
		if session != nil {
			t.Errorf("Expected nil session, got %v", session)
			return
		}
		session = &apiobjects.Session{}
		session.UserId = "test@test.com"
		session.SessionId = "123"
		session.TokenId = "123"
		err = obj.Rewrap(apiobjects.SerWrapSession(session))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return
	}), common.OptionDebuglevel(2), common.OptionOrCreate())

	if err != nil {
		t.Errorf("Got error: %v", err)
	}

	val, err := etcdstore.GetObject("mutate1")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if !strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Should not have 'XX-' prefix, got %s", user.Identity)
		}
	}

	val2, err := etcdstore.GetObject("mutate2")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val2 == nil {
		t.Errorf("Got nil object")
	} else {
		session, ok := val2.(*apiobjects.Session)
		if !ok {
			t.Errorf("Error casting session: %v", err)
		}

		if session.UserId != "test@test.com" {
			t.Errorf("Should have created new session value, got %s", session.UserId)
		}
	}
}

func TestFailMutateObjects(t *testing.T) {
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}

	// add a user in
	obj := &apiobjects.User{}
	obj.Identity = "mutate1@test.com"
	obj.Uuid = "mutate1"
	wrapper := apiobjects.SerWrapUser(obj)

	err = etcdstore.PutObject("mutate1", wrapper)
	if err != nil {
		printSetupError(t, err)
	}

	// // add a token in
	// obj2 := &apiobjects.Session{}
	// obj2.UserId = "mutate2"
	// obj2.SessionId = "mutate2"
	// obj2.TokenId = "tokenid"
	// wrapper2 := apiobjects.SerWrapSession(obj2)

	// err = etcdstore.PutObject("mutate2", wrapper2)
	// if err != nil {
	// 	printSetupError(t, err)
	// }

	err = etcdstore.MutateObjects(common.Mutate("mutate1", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		user, ok := obj.Obj().(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
			err = fmt.Errorf("Error casting user")
			return
		}
		user.Identity = "XX-" + user.Identity
		err = obj.Rewrap(apiobjects.SerWrapUser(user))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return fmt.Errorf("Synthetic error for test"), false
	}), common.Mutate("mutate2", func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			t.Errorf("Error unwrapping object: %v", err)
			return
		}
		_, ok := obj.Obj().(*apiobjects.Session)
		if !ok {
			t.Logf("expected Error casting session: %v", err)
			return
		}
		session := &apiobjects.Session{}
		session.UserId = "test@test.com"
		err = obj.Rewrap(apiobjects.SerWrapSession(session))
		if err != nil {
			t.Errorf("Error rewrapping object: %v", err)
			return
		}
		return fmt.Errorf("Synthetic error for test"), false
	}), common.OptionDebuglevel(2), common.OptionOrCreate())

	if err == nil {
		t.Errorf("Expected error, got nil")
	} else {
		t.Logf("Got expected error: %v", err)
	}

	val, err := etcdstore.GetObject("mutate1")
	if err != nil {
		t.Errorf("Error getting object: %v", err)
	}
	if val == nil {
		t.Errorf("Got nil object")
	} else {
		user, ok := val.(*apiobjects.User)
		if !ok {
			t.Errorf("Error casting user: %v", err)
		}

		if strings.HasPrefix(user.Identity, "XX-") {
			t.Errorf("Should not have 'XX-' prefix, got %s", user.Identity)
		}
	}

}

func TestMutateObjectFromIndexWithDeletion(t *testing.T) {
	basecollection := "usersTestsMutateObjectFromIndexWithDeletion"
	keyname := "usertestmutateobj"
	etcdstore, err := MakeTestEtcdSessionStore()
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
		return
	}

	// Clean up collection first
	err = etcdstore.DeleteAll(basecollection)
	if err != nil {
		t.Logf("Error deleting collection: %v", err)
	}

	obj := &apiobjects.User{}
	obj.Identity = "tester@test.com"
	obj.Uuid = "1234"
	wrapper := apiobjects.SerWrapUser(obj)
	wrapper.SetCollectionBase(basecollection)
	wrapper.Indexes(common.UpdateIndex("byIdentity", obj.Identity))
	wrapper.Indexes(common.UpdateIndex("byUuid", obj.Uuid))
	err = etcdstore.PutObject(etcdstore.Join(basecollection, keyname), wrapper)
	if err != nil {
		printSetupError(t, err)
		return
	}

	// Verify the object and indexes exist before deletion
	val, err := etcdstore.GetObject(etcdstore.Join(basecollection, keyname), common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object before deletion: %v", err)
		return
	}
	if val == nil {
		t.Errorf("Object should exist before deletion")
		return
	}

	// Verify indexes exist
	valByIdentity, err := etcdstore.GetObjectByCollectionIndex(basecollection, "byIdentity", obj.Identity, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object by identity index: %v", err)
		return
	}
	if valByIdentity == nil {
		t.Errorf("Object should be findable by identity index before deletion")
		return
	}

	valByUuid, err := etcdstore.GetObjectByCollectionIndex(basecollection, "byUuid", obj.Uuid, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object by uuid index: %v", err)
		return
	}
	if valByUuid == nil {
		t.Errorf("Object should be findable by uuid index before deletion")
		return
	}

	// Now delete the object using MutateObjectFromIndex
	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		// Return dodel = true to delete the object
		dodel = true
		return
	}

	err = etcdstore.MutateObjectFromIndex(basecollection, obj.Identity, "byIdentity", mutator, common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error mutating object for deletion: %v", err)
		return
	}

	// Verify the object is deleted
	val, err = etcdstore.GetObject(etcdstore.Join(basecollection, keyname), common.OptionDebuglevel(2))
	if err != nil {
		t.Errorf("Error getting object after deletion: %v", err)
		return
	}
	if val != nil {
		t.Errorf("Object should be nil after deletion, got: %v", val)
		return
	}

	// Verify all indexes are deleted - this is the key test
	valByIdentity, err = etcdstore.GetObjectByCollectionIndex(basecollection, "byIdentity", obj.Identity, common.OptionDebuglevel(2))
	if err != nil && !strings.Contains(err.Error(), "not found") {
		t.Errorf("Error getting object by identity index after deletion: %v", err)
		return
	}
	if valByIdentity != nil {
		t.Errorf("Object should NOT be findable by identity index after deletion, but got: %v", valByIdentity)
		return
	}

	valByUuid, err = etcdstore.GetObjectByCollectionIndex(basecollection, "byUuid", obj.Uuid, common.OptionDebuglevel(2))
	if err != nil && !strings.Contains(err.Error(), "not found") {
		t.Errorf("Error getting object by uuid index after deletion: %v", err)
		return
	}
	if valByUuid != nil {
		t.Errorf("Object should NOT be findable by uuid index after deletion, but got: %v", valByUuid)
		return
	}

	t.Log("✅ Reverse index deletion test passed - all indexes were properly cleaned up")
}
