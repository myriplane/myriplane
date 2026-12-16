// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package teststore

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/store/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

// TestInformer is an in-memory informer implementation for testing
type TestInformer struct {
	prefix  string
	updates chan *common.Update
	errors  chan error
	stopCh  chan struct{}
	started bool
	mu      sync.Mutex
}

func (ti *TestInformer) Watch(prefix string) (chan *common.Update, chan error) {
	ti.mu.Lock()
	defer ti.mu.Unlock()

	if ti.started {
		return ti.updates, ti.errors
	}

	ti.updates = make(chan *common.Update, 100)
	ti.errors = make(chan error, 10)
	ti.stopCh = make(chan struct{})
	ti.started = true

	return ti.updates, ti.errors
}

func (ti *TestInformer) emit(update *common.Update) {
	ti.mu.Lock()
	defer ti.mu.Unlock()

	if !ti.started {
		return
	}

	select {
	case ti.updates <- update:
	case <-ti.stopCh:
	default:
		// Buffer full, drop
	}
}

func (ti *TestInformer) Stop() {
	ti.mu.Lock()
	defer ti.mu.Unlock()

	if !ti.started {
		return
	}

	close(ti.stopCh)
	close(ti.updates)
	close(ti.errors)
	ti.started = false
}

// TestInformerFactory creates and manages TestInformer instances
type TestInformerFactory struct {
	informers map[string]*TestInformer
	mu        sync.Mutex
	version   int64
}

func NewTestInformerFactory() *TestInformerFactory {
	return &TestInformerFactory{
		informers: make(map[string]*TestInformer),
	}
}

func (f *TestInformerFactory) MakeInformer(prefix string) common.Informer {
	f.mu.Lock()
	defer f.mu.Unlock()

	if informer, ok := f.informers[prefix]; ok {
		return informer
	}

	informer := &TestInformer{prefix: prefix}
	f.informers[prefix] = informer
	return informer
}

func (f *TestInformerFactory) Start() error {
	return nil
}

func (f *TestInformerFactory) Stop() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, informer := range f.informers {
		informer.Stop()
	}
	return nil
}

func (f *TestInformerFactory) notifyAll(key string, value []byte, eventType common.EventType) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.version++
	for prefix, informer := range f.informers {
		if strings.HasPrefix(key, prefix) {
			informer.emit(&common.Update{
				Type:    eventType,
				Key:     key,
				Value:   value,
				Version: f.version,
			})
		}
	}
}

// TestStore is an in-memory storage implementation for testing
type TestStore struct {
	store           map[string][]byte
	informerFactory *TestInformerFactory
	mu              sync.RWMutex
}

func NewTestStore() *TestStore {
	return &TestStore{
		store:           make(map[string][]byte),
		informerFactory: NewTestInformerFactory(),
	}
}

func (ts *TestStore) GetInformerFactory() common.InformerFactory {
	return ts.informerFactory
}

func (ts *TestStore) Get(key string) ([]byte, error) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.store[key], nil
}

func (ts *TestStore) GetAll(prefix string) (map[string][]byte, error) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	ret := make(map[string][]byte)
	for k, v := range ts.store {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			ret[k] = v
		}
	}
	return ret, nil
}

func (ts *TestStore) Put(key string, value []byte) error {
	ts.mu.Lock()
	ts.store[key] = value
	ts.mu.Unlock()

	ts.informerFactory.notifyAll(key, value, common.EventPut)
	return nil
}

func (ts *TestStore) PutAll(prefix string, values map[string][]byte) error {
	for k, v := range values {
		err := ts.Put(prefix+k, v)
		if err != nil {
			return fmt.Errorf("Error putting value: %v", err)
		}
	}
	return nil
}

func (ts *TestStore) Delete(key string) error {
	ts.mu.Lock()
	delete(ts.store, key)
	ts.mu.Unlock()

	ts.informerFactory.notifyAll(key, nil, common.EventDelete)
	return nil
}

func (ts *TestStore) PutObject(key string, obj common.SerialAdapter) error {
	err := obj.Finalize()
	if err != nil {
		return fmt.Errorf("Error finalizing object: %v", err)
	}
	raw, err := obj.GetSerialData()
	if err != nil {
		return fmt.Errorf("Error getting serial data: %v", err)
	}
	return ts.Put(key, raw)
}

func (ts *TestStore) PutObjects(prefix string, objs map[string]common.SerialAdapter) error {
	for k, v := range objs {
		err := ts.PutObject(prefix+k, v)
		if err != nil {
			return fmt.Errorf("Error putting object: %v", err)
		}
	}
	return nil
}

func (ts *TestStore) GetObjectByIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (ret interface{}, err error) {
	return nil, fmt.Errorf("not implemented")
}

func (ts *TestStore) GetObjects(prefix string) (map[string]interface{}, error) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	ret := make(map[string]interface{})
	for k := range ts.store {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			obj, err := ts.GetObject(k)
			if err != nil {
				return nil, fmt.Errorf("Error getting object: %v", err)
			}
			ret[k] = obj
		}
	}
	return ret, nil
}

func (ts *TestStore) GetKeys(prefix string) (ret []string, err error) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	ret = []string{}
	for k := range ts.store {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			ret = append(ret, k)
		}
	}
	return ret, nil
}

func (ts *TestStore) GetObject(key string) (ret interface{}, err error) {
	var data []byte
	data, err = ts.Get(key)
	if err != nil {
		return nil, fmt.Errorf("Error getting object: %v", err)
	}
	anyobj := &anypb.Any{}
	err = proto.Unmarshal(data, anyobj)
	if err != nil {
		return nil, fmt.Errorf("Error unmarshalling protobuf from store: %v", err)
	}
	ret, err = anyobj.UnmarshalNew()
	if err != nil {
		return nil, fmt.Errorf("Error unmarshalling protobuf from 'any': %v", err)
	}
	return
}

// ============================================================================
// Tests
// ============================================================================

func TestSerialize(t *testing.T) {
	store := NewTestStore()
	err := store.Put("key", []byte("value"))
	if err != nil {
		t.Errorf("Error putting value: %v", err)
	}
	value, err := store.Get("key")
	if err != nil {
		t.Errorf("Error getting value: %v", err)
	}
	assert.Equal(t, "value", string(value))
	//
	user := &apiobjects.User{}

	user.Identity = "test@test.com"
	user.Uuid = "1234"
	wrapper := apiobjects.SerWrapUser(user)
	// serialized, err := wrapper.Serialize()
	// if err != nil {
	// 	t.Errorf("Error serializing user: %v", err)
	// }
	// t.Logf("Serialized user: %v", serialized)

	err = store.PutObject("user", wrapper)
	if err != nil {
		t.Errorf("Error putting user: %v", err)
	}
	result, err := store.GetObject("user")
	if err != nil {
		t.Errorf("Error getting user: %v", err)
	}
	t.Logf("Got user: %v", result)
	user2, ok := result.(*apiobjects.User)
	if !ok {
		t.Errorf("Error casting user: %v", err)
	}
	assert.Equal(t, user.Identity, user2.Identity)
	fmt.Printf("User: %+v\n", user2)

}

func TestSerializeCollections(t *testing.T) {
	store := NewTestStore()

	mapvals := make(map[string][]byte)
	for i := 0; i < 10; i++ {
		mapvals[fmt.Sprintf("key%d", i)] = []byte(fmt.Sprintf("value%d", i))
	}
	err := store.PutAll("prefix", mapvals)
	if err != nil {
		t.Errorf("Error putting values: %v", err)
	}
	values, err := store.GetAll("prefix")
	if err != nil {
		t.Errorf("Error getting values: %v", err)
	}
	for k, v := range values {
		t.Logf("Key: %s, Value: %s", k, string(v))
	}

	objs := make(map[string]common.SerialAdapter)
	for i := 0; i < 10; i++ {
		user := &apiobjects.User{}
		user.Identity = fmt.Sprintf("test%d@test.com", i)
		user.Uuid = fmt.Sprintf("uuid%d", i)
		wrapper := apiobjects.SerWrapUser(user)
		objs[fmt.Sprintf("user%d", i)] = wrapper
	}
	err = store.PutObjects("userprefix", objs)
	if err != nil {
		t.Errorf("Error putting objects: %v", err)
	}
	objs2, err := store.GetObjects("userprefix")
	if err != nil {
		t.Errorf("Error getting objects: %v", err)
	}
	for k, v := range objs2 {
		t.Logf("Key: %s, Value: %v", k, v)
	}
}

// TestInformerViaStorageInterface verifies the informer is accessible through the Storage interface
func TestInformerViaStorageInterface(t *testing.T) {
	store := NewTestStore()

	// Get factory through interface
	factory := store.GetInformerFactory()
	require.NotNil(t, factory)

	// Create informer
	informer := factory.MakeInformer("/test/")
	updates, errors := informer.Watch("/test/")

	// Put a key
	err := store.Put("/test/key1", []byte("value1"))
	require.NoError(t, err)

	// Should receive update
	select {
	case u := <-updates:
		assert.Equal(t, common.EventPut, u.Type)
		assert.Equal(t, "/test/key1", u.Key)
		assert.Equal(t, []byte("value1"), u.Value)
		assert.Greater(t, u.Version, int64(0))
	case err := <-errors:
		t.Fatalf("unexpected error: %v", err)
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for update")
	}

	// Delete the key
	err = store.Delete("/test/key1")
	require.NoError(t, err)

	// Should receive delete update
	select {
	case u := <-updates:
		assert.Equal(t, common.EventDelete, u.Type)
		assert.Contains(t, u.Key, "key1")
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for delete update")
	}

	// Stop factory
	err = factory.Stop()
	require.NoError(t, err)
}

// TestInformerPrefixFiltering verifies that prefix filtering works correctly
func TestInformerPrefixFiltering(t *testing.T) {
	store := NewTestStore()
	factory := store.GetInformerFactory()

	informer := factory.MakeInformer("/filtered/a/")
	updates, _ := informer.Watch("/filtered/a/")

	// Put keys under different prefixes
	err := store.Put("/filtered/a/key1", []byte("match"))
	require.NoError(t, err)
	err = store.Put("/filtered/b/key1", []byte("nomatch"))
	require.NoError(t, err)

	// Should only receive one update (for /filtered/a/key1)
	select {
	case u := <-updates:
		assert.Contains(t, u.Key, "/filtered/a/")
		assert.Equal(t, common.EventPut, u.Type)
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected update for /filtered/a/key1")
	}

	// Should NOT receive update for /filtered/b/
	select {
	case u := <-updates:
		t.Fatalf("unexpected update: %+v", u)
	case <-time.After(100 * time.Millisecond):
		// Success - no update for non-matching prefix
	}

	_ = factory.Stop()
}

// TestInformerMultipleWatchers verifies multiple watchers on different prefixes
func TestInformerMultipleWatchers(t *testing.T) {
	store := NewTestStore()
	factory := store.GetInformerFactory()

	informer1 := factory.MakeInformer("/watch/a/")
	informer2 := factory.MakeInformer("/watch/b/")

	updates1, _ := informer1.Watch("/watch/a/")
	updates2, _ := informer2.Watch("/watch/b/")

	// Put to both prefixes
	_ = store.Put("/watch/a/key1", []byte("a-val"))
	_ = store.Put("/watch/b/key1", []byte("b-val"))

	// Each should receive their respective update
	select {
	case u := <-updates1:
		assert.Contains(t, u.Key, "/watch/a/")
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected update for /watch/a/")
	}

	select {
	case u := <-updates2:
		assert.Contains(t, u.Key, "/watch/b/")
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected update for /watch/b/")
	}

	_ = factory.Stop()
}

// TestInformerVersionIncrementing verifies versions are monotonically increasing
func TestInformerVersionIncrementing(t *testing.T) {
	store := NewTestStore()
	factory := store.GetInformerFactory()

	informer := factory.MakeInformer("/version/")
	updates, _ := informer.Watch("/version/")

	_ = store.Put("/version/key1", []byte("val1"))
	_ = store.Put("/version/key2", []byte("val2"))
	_ = store.Delete("/version/key1")

	var versions []int64
	for i := 0; i < 3; i++ {
		select {
		case u := <-updates:
			versions = append(versions, u.Version)
		case <-time.After(100 * time.Millisecond):
			t.Fatalf("expected update %d", i+1)
		}
	}

	// Versions should be monotonically increasing
	for i := 1; i < len(versions); i++ {
		assert.Greater(t, versions[i], versions[i-1], "versions should be monotonically increasing")
	}

	_ = factory.Stop()
}
