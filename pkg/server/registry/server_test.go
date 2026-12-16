// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package registry

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/myriplane/pkg/store/etcd"
	"github.com/myriplane/pkg/utils"
	"github.com/stretchr/testify/assert"
)

func printSetupError(t *testing.T, err error) {
	t.Errorf("Is etcd running? is etcd0 hostname set? Can ssl certs be found? Error: %v", err)
}

func TestRegistryAuthWithStorage(t *testing.T) {
	// Create a test etcd store
	etcdstore, err := etcd.MakeTestEtcdSessionStore()
	if err != nil {
		printSetupError(t, err)
		return
	}

	// Create a server with storage
	server := NewServer(
		"/reg/",
		etcdstore,
		DEFAULT_STORAGE_BASE_KEY,
		DEFAULT_STORAGE_SUB_KEY_CREDS,
		DEFAULT_STORAGE_SUB_KEY_PUBLISHED_ARTIFACTS,
		DEFAULT_STORAGE_SUB_KEY_ARTIFACTS,
	)

	// Generate test credentials
	testUsername := "test-user-" + uuid.New().String()
	testPassword, err := utils.GenerateBase64RandomStringNoPadding(16)
	assert.NoError(t, err, "Failed to generate test password")

	testCreds := &Creds{
		Uuid:      uuid.New().String(),
		Created:   time.Now().Unix(),
		ClusterId: "test-cluster-123",
		Username:  testUsername,
		Password:  testPassword,
	}

	// Store the credentials in etcd
	wrap := SerWrapCreds(testCreds)
	wrap.SetCollectionBase(server.storageBaseKey)
	wrap.SetCollectionKey(testUsername) // Use username as key for lookup

	credKey := server.storage.Join(server.storageBaseKey, server.storageSubKeyCreds, testUsername)
	err = server.storage.PutObject(credKey, wrap)
	assert.NoError(t, err, "Failed to store test credentials")

	// Test successful authentication
	assert.True(t, server.checkUser(testUsername, testPassword),
		"Authentication should succeed with correct username and password")

	// Test failed authentication with wrong password
	assert.False(t, server.checkUser(testUsername, "wrong-password"),
		"Authentication should fail with wrong password")

	// Test failed authentication with non-existent user
	assert.False(t, server.checkUser("non-existent-user", testPassword),
		"Authentication should fail with non-existent user")

	// Clean up - delete the test credentials
	err = server.storage.Delete(credKey)
	assert.NoError(t, err, "Failed to clean up test credentials")
}

func TestRegistryAuthWithStorageButUserNotFound(t *testing.T) {
	// Create a test etcd store
	etcdstore, err := etcd.MakeTestEtcdSessionStore()
	if err != nil {
		printSetupError(t, err)
		return
	}

	// Create a server with storage
	server := NewServer(
		"/reg/",
		etcdstore,
		DEFAULT_STORAGE_BASE_KEY,
		DEFAULT_STORAGE_SUB_KEY_CREDS,
		DEFAULT_STORAGE_SUB_KEY_PUBLISHED_ARTIFACTS,
		DEFAULT_STORAGE_SUB_KEY_ARTIFACTS,
	)

	// Test authentication with non-existent user in storage
	assert.False(t, server.checkUser("non-existent-user", "any-password"),
		"Authentication should fail when user not found in storage")
}
