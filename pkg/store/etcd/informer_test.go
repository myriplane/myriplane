// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package etcd

import (
	"testing"
	"time"

	"github.com/myriplane/pkg/store/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Test utilities

func waitForUpdate(t *testing.T, ch chan *common.Update, timeout time.Duration) *common.Update {
	t.Helper()
	select {
	case u, ok := <-ch:
		if !ok {
			t.Fatal("channel closed while waiting for update")
		}
		return u
	case <-time.After(timeout):
		t.Fatal("timeout waiting for update")
		return nil
	}
}

func assertNoUpdate(t *testing.T, ch chan *common.Update, wait time.Duration) {
	t.Helper()
	select {
	case u := <-ch:
		t.Fatalf("unexpected update: %+v", u)
	case <-time.After(wait):
		// Success - no update received
	}
}

func assertChannelClosed(t *testing.T, ch chan *common.Update, timeout time.Duration) {
	t.Helper()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("channel still open, expected closed")
		}
		// Success - channel is closed
	case <-time.After(timeout):
		t.Fatal("timeout waiting for channel to close")
	}
}

// Test 1: Single Key Put Event
func TestInformerSingleKeyPutEvent(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-put"))
	require.NoError(t, err, "failed to create test store")

	factory := store.GetInformerFactory()
	informer := factory.MakeInformer("/test/watch/")

	updates, errors := informer.Watch("/test/watch/")

	// Give watch time to establish
	time.Sleep(100 * time.Millisecond)

	// Put a key
	err = store.Put("/test/watch/key1", []byte("value1"))
	require.NoError(t, err)

	// Wait for update
	update := waitForUpdate(t, updates, 5*time.Second)

	assert.Equal(t, common.EventPut, update.Type)
	assert.Contains(t, update.Key, "key1")
	assert.Equal(t, []byte("value1"), update.Value)
	assert.Greater(t, update.Version, int64(0))

	// Check no errors
	select {
	case err := <-errors:
		t.Fatalf("unexpected error: %v", err)
	default:
	}

	informer.(*EtcdInformer).Stop()
}

// Test 2: Single Key Delete Event
func TestInformerSingleKeyDeleteEvent(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-delete"))
	require.NoError(t, err, "failed to create test store")

	// Put initial key before starting watch
	err = store.Put("/test/watch/key1", []byte("value1"))
	require.NoError(t, err)

	factory := store.GetInformerFactory()
	informer := factory.MakeInformer("/test/watch/")

	updates, _ := informer.Watch("/test/watch/")

	// Give watch time to establish
	time.Sleep(100 * time.Millisecond)

	// Delete the key
	err = store.Delete("/test/watch/key1")
	require.NoError(t, err)

	// Wait for delete update
	update := waitForUpdate(t, updates, 5*time.Second)

	assert.Equal(t, common.EventDelete, update.Type)
	assert.Contains(t, update.Key, "key1")

	informer.(*EtcdInformer).Stop()
}

// Test 3: Multiple Sequential Events
func TestInformerMultipleSequentialEvents(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-seq"))
	require.NoError(t, err, "failed to create test store")

	factory := store.GetInformerFactory()
	informer := factory.MakeInformer("/test/seq/")

	updates, _ := informer.Watch("/test/seq/")

	// Give watch time to establish
	time.Sleep(100 * time.Millisecond)

	// Perform sequence: Put(key1), Put(key2), Put(key1 update), Delete(key2)
	require.NoError(t, store.Put("/test/seq/key1", []byte("val1")))
	require.NoError(t, store.Put("/test/seq/key2", []byte("val2")))
	require.NoError(t, store.Put("/test/seq/key1", []byte("val1-updated")))
	require.NoError(t, store.Delete("/test/seq/key2"))

	// Collect 4 updates
	var receivedUpdates []*common.Update
	for i := 0; i < 4; i++ {
		u := waitForUpdate(t, updates, 5*time.Second)
		receivedUpdates = append(receivedUpdates, u)
	}

	// Verify order and types
	assert.Equal(t, common.EventPut, receivedUpdates[0].Type)
	assert.Contains(t, receivedUpdates[0].Key, "key1")
	assert.Equal(t, []byte("val1"), receivedUpdates[0].Value)

	assert.Equal(t, common.EventPut, receivedUpdates[1].Type)
	assert.Contains(t, receivedUpdates[1].Key, "key2")

	assert.Equal(t, common.EventPut, receivedUpdates[2].Type)
	assert.Contains(t, receivedUpdates[2].Key, "key1")
	assert.Equal(t, []byte("val1-updated"), receivedUpdates[2].Value)

	assert.Equal(t, common.EventDelete, receivedUpdates[3].Type)
	assert.Contains(t, receivedUpdates[3].Key, "key2")

	// Verify versions are monotonically increasing
	for i := 1; i < len(receivedUpdates); i++ {
		assert.Greater(t, receivedUpdates[i].Version, receivedUpdates[i-1].Version,
			"versions should be monotonically increasing")
	}

	informer.(*EtcdInformer).Stop()
}

// Test 4: Prefix Watch Filtering
func TestInformerPrefixWatchFiltering(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-filter"))
	require.NoError(t, err, "failed to create test store")

	factory := store.GetInformerFactory()
	// Only watch /test/filtered/a/
	informer := factory.MakeInformer("/test/filtered/a/")

	updates, _ := informer.Watch("/test/filtered/a/")

	// Give watch time to establish
	time.Sleep(100 * time.Millisecond)

	// Put keys under different prefixes
	require.NoError(t, store.Put("/test/filtered/a/key1", []byte("match1")))     // Should match
	require.NoError(t, store.Put("/test/filtered/b/key1", []byte("nomatch")))    // Should NOT match
	require.NoError(t, store.Put("/test/filtered/a/sub/key1", []byte("match2"))) // Should match

	// Should receive exactly 2 updates
	u1 := waitForUpdate(t, updates, 5*time.Second)
	u2 := waitForUpdate(t, updates, 5*time.Second)

	assert.Contains(t, u1.Key, "/a/")
	assert.Contains(t, u2.Key, "/a/")

	// Verify no third update arrives
	assertNoUpdate(t, updates, 500*time.Millisecond)

	informer.(*EtcdInformer).Stop()
}

// Test 5: Watch Stop/Cleanup
func TestInformerWatchStopCleanup(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-stop"))
	require.NoError(t, err, "failed to create test store")

	factory := store.GetInformerFactory()
	informer := factory.MakeInformer("/test/stop/")

	updates, errors := informer.Watch("/test/stop/")

	// Give watch time to establish
	time.Sleep(100 * time.Millisecond)

	// Confirm watch works
	require.NoError(t, store.Put("/test/stop/key1", []byte("val1")))
	u := waitForUpdate(t, updates, 5*time.Second)
	assert.Equal(t, common.EventPut, u.Type)

	// Stop the informer
	informer.(*EtcdInformer).Stop()

	// Both channels should be closed
	assertChannelClosed(t, updates, 2*time.Second)

	// errors channel should also be closed
	select {
	case _, ok := <-errors:
		if ok {
			t.Fatal("errors channel still open")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for errors channel to close")
	}

	// Put another key - should not panic
	require.NoError(t, store.Put("/test/stop/key2", []byte("val2")))
}

// Test 6: Factory Stop Cascades to Informers
func TestInformerFactoryStopCascades(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-cascade"))
	require.NoError(t, err, "failed to create test store")
	// Don't defer close - we'll close via factory.Stop()

	factory := store.GetInformerFactory().(*EtcdInformerFactory)

	// Create 3 informers
	informer1 := factory.MakeInformer("/test/cascade/a/")
	informer2 := factory.MakeInformer("/test/cascade/b/")
	informer3 := factory.MakeInformer("/test/cascade/c/")

	updates1, _ := informer1.Watch("/test/cascade/a/")
	updates2, _ := informer2.Watch("/test/cascade/b/")
	updates3, _ := informer3.Watch("/test/cascade/c/")

	// Give watches time to establish
	time.Sleep(100 * time.Millisecond)

	// Verify all are working
	require.NoError(t, store.Put("/test/cascade/a/key", []byte("a")))
	require.NoError(t, store.Put("/test/cascade/b/key", []byte("b")))
	require.NoError(t, store.Put("/test/cascade/c/key", []byte("c")))

	_ = waitForUpdate(t, updates1, 5*time.Second)
	_ = waitForUpdate(t, updates2, 5*time.Second)
	_ = waitForUpdate(t, updates3, 5*time.Second)

	// Stop factory
	err = factory.Stop()
	require.NoError(t, err)

	// All channels should be closed
	assertChannelClosed(t, updates1, 2*time.Second)
	assertChannelClosed(t, updates2, 2*time.Second)
	assertChannelClosed(t, updates3, 2*time.Second)
}

// Test 8: Concurrent Watchers on Same Prefix
func TestInformerConcurrentWatchers(t *testing.T) {
	// Create two separate stores so they have independent factories
	store1, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-concurrent"))
	require.NoError(t, err, "failed to create test store 1")

	store2, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-concurrent"))
	require.NoError(t, err, "failed to create test store 2")

	// Each factory creates its own informer for the same prefix
	factory1 := store1.GetInformerFactory()
	factory2 := store2.GetInformerFactory()

	informer1 := factory1.MakeInformer("/test/concurrent/")
	informer2 := factory2.MakeInformer("/test/concurrent/")

	updates1, _ := informer1.Watch("/test/concurrent/")
	updates2, _ := informer2.Watch("/test/concurrent/")

	// Give watches time to establish
	time.Sleep(100 * time.Millisecond)

	// Put a key (using either store - they share the same namespace)
	require.NoError(t, store1.Put("/test/concurrent/key1", []byte("val1")))

	// Both should receive the update
	u1 := waitForUpdate(t, updates1, 5*time.Second)
	u2 := waitForUpdate(t, updates2, 5*time.Second)

	assert.Contains(t, u1.Key, "key1")
	assert.Contains(t, u2.Key, "key1")

	// Stop one informer
	informer1.(*EtcdInformer).Stop()

	// Put another key
	require.NoError(t, store1.Put("/test/concurrent/key2", []byte("val2")))

	// Only informer2 should receive
	u3 := waitForUpdate(t, updates2, 5*time.Second)
	assert.Contains(t, u3.Key, "key2")

	// updates1 should be closed
	assertChannelClosed(t, updates1, 500*time.Millisecond)

	informer2.(*EtcdInformer).Stop()
}

// Test 9: High-Volume Events
func TestInformerHighVolumeEvents(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-volume"))
	require.NoError(t, err, "failed to create test store")

	factory := store.GetInformerFactory()
	informer := factory.MakeInformer("/test/volume/")

	updates, _ := informer.Watch("/test/volume/")

	// Give watch time to establish
	time.Sleep(100 * time.Millisecond)

	numKeys := 100

	// Rapidly put keys without reading between puts
	for i := 0; i < numKeys; i++ {
		key := "/test/volume/key" + string(rune('0'+i/10)) + string(rune('0'+i%10))
		require.NoError(t, store.Put(key, []byte("val")))
	}

	// Read all from updates channel
	received := 0
	timeout := time.After(30 * time.Second)
	for received < numKeys {
		select {
		case _, ok := <-updates:
			if !ok {
				t.Fatalf("channel closed after receiving %d updates", received)
			}
			received++
		case <-timeout:
			t.Fatalf("timeout after receiving %d/%d updates", received, numKeys)
		}
	}

	assert.Equal(t, numKeys, received, "should receive all updates")

	informer.(*EtcdInformer).Stop()
}

// Test 10: Watch Before Any Keys Exist
func TestInformerWatchBeforeKeysExist(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-empty"))
	require.NoError(t, err, "failed to create test store")

	factory := store.GetInformerFactory()
	informer := factory.MakeInformer("/test/empty/")

	updates, _ := informer.Watch("/test/empty/")

	// Verify no immediate events (non-blocking)
	assertNoUpdate(t, updates, 200*time.Millisecond)

	// Put first key
	require.NoError(t, store.Put("/test/empty/first", []byte("first-val")))

	// Should receive update
	u := waitForUpdate(t, updates, 5*time.Second)
	assert.Equal(t, common.EventPut, u.Type)
	assert.Contains(t, u.Key, "first")

	informer.(*EtcdInformer).Stop()
}

// Test 12: Version/Revision Tracking
func TestInformerVersionTracking(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-version"))
	require.NoError(t, err, "failed to create test store")

	factory := store.GetInformerFactory()
	informer := factory.MakeInformer("/test/version/")

	updates, _ := informer.Watch("/test/version/")

	// Give watch time to establish
	time.Sleep(100 * time.Millisecond)

	// Put key1
	require.NoError(t, store.Put("/test/version/key1", []byte("val1")))
	u1 := waitForUpdate(t, updates, 5*time.Second)
	v1 := u1.Version

	// Update key1
	require.NoError(t, store.Put("/test/version/key1", []byte("val1-updated")))
	u2 := waitForUpdate(t, updates, 5*time.Second)
	v2 := u2.Version

	assert.Greater(t, v2, v1, "V2 should be greater than V1")

	// Delete key1
	require.NoError(t, store.Delete("/test/version/key1"))
	u3 := waitForUpdate(t, updates, 5*time.Second)
	v3 := u3.Version

	assert.Greater(t, v3, v2, "V3 should be greater than V2")

	informer.(*EtcdInformer).Stop()
}

// Test: Double Watch returns same channels
func TestInformerDoubleWatchReturnsSameChannels(t *testing.T) {
	store, err := MakeTestEtcdSessionStore(OptionSubNamespace("informer-test-double"))
	require.NoError(t, err, "failed to create test store")

	factory := store.GetInformerFactory()
	informer := factory.MakeInformer("/test/double/")

	updates1, errors1 := informer.Watch("/test/double/")
	updates2, errors2 := informer.Watch("/test/double/")

	// Should return same channels
	assert.Equal(t, updates1, updates2, "should return same updates channel")
	assert.Equal(t, errors1, errors2, "should return same errors channel")

	informer.(*EtcdInformer).Stop()
}
