// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package cluster

import (
	"context"
	"errors"
	"fmt"
	"testing"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	spec "github.com/myriplane/pkg/apispec/v1/cluster"
	"github.com/myriplane/pkg/store/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Fake in-memory storage for ModifyCluster tests

// noopStorage satisfies every method of common.Storage with a safe no-op.
// Embed this in a test-specific struct and override only the methods
// that the code under test actually calls.
type noopStorage struct{}

func (noopStorage) Join(_ ...string) string                                    { return "" }
func (noopStorage) Get(_ string, _ ...func(*common.StoreOpts)) ([]byte, error) { return nil, nil }
func (noopStorage) GetAll(_ string, _ ...func(*common.StoreOpts)) (map[string][]byte, error) {
	return nil, nil
}
func (noopStorage) Put(_ string, _ []byte, _ ...func(*common.StoreOpts)) error { return nil }
func (noopStorage) PutAll(_ string, _ map[string][]byte, _ ...func(*common.StoreOpts)) error {
	return nil
}
func (noopStorage) PutObject(_ string, _ common.SerialAdapter, _ ...func(*common.StoreOpts)) error {
	return nil
}
func (noopStorage) MutateObject(_ string, _ common.MutateKVFunc, _ ...func(*common.StoreOpts)) error {
	return nil
}
func (noopStorage) MutateObjectFromIndex(_, _, _ string, _ common.MutateKVFunc, _ ...func(*common.StoreOpts)) error {
	return nil
}
func (noopStorage) MutateValue(_ string, _ common.MutateKVDataFunc, _ ...func(*common.StoreOpts)) error {
	return nil
}
func (noopStorage) PutObjects(_ string, _ map[string]common.SerialAdapter, _ ...func(*common.StoreOpts)) error {
	return nil
}
func (noopStorage) GetObject(_ string, _ ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (noopStorage) GetObjectBytes(_ string, _ ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, nil
}
func (noopStorage) GetObjectJson(_ string, _ ...func(*common.StoreOpts)) ([]byte, error) {
	return nil, nil
}
func (noopStorage) GetObjectByCollectionIndex(_, _, _ string, _ ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (noopStorage) GetObjectByOtherIndex(_, _, _ string, _ ...func(*common.StoreOpts)) (interface{}, error) {
	return nil, nil
}
func (noopStorage) GetObjects(_ string, _ ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return nil, nil
}
func (noopStorage) GetObjectsByIndex(_, _, _ string, _ ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return nil, nil
}
func (noopStorage) GetObjectsByOtherIndex(_, _, _ string, _ ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	return nil, nil
}
func (noopStorage) GetKeys(_ string, _ ...func(*common.StoreOpts)) ([]string, error) {
	return nil, nil
}
func (noopStorage) Delete(_ string, _ ...func(*common.StoreOpts)) error    { return nil }
func (noopStorage) DeleteAll(_ string, _ ...func(*common.StoreOpts)) error { return nil }
func (noopStorage) MutateCollection(_ string, _ common.MutateCollectionFunc, _ ...func(*common.StoreOpts)) error {
	return nil
}
func (noopStorage) GetInformerFactory() common.InformerFactory { return nil }

// fakeStorage is the test-specific storage backend.
// It embeds noopStorage so the compiler is satisfied, then overrides only
// MutateObjects — the single method ModifyCluster calls.
type fakeStorage struct {
	noopStorage // satisfies the full common.Storage interface

	// serialisedClustersByKey is the in-memory "database":
	//   key  = hostsIndexBaseKey + "/" + clusterUUID
	//   value = protobuf-encoded anypb.Any bytes (same format as real etcd storage)
	serialisedClustersByKey map[string][]byte

	// forceErrorOnMutateObjects makes MutateObjects return an error so we can
	// test the error-handling path in ModifyCluster.
	forceErrorOnMutateObjects bool
}

func newFakeStorage() *fakeStorage {
	return &fakeStorage{
		serialisedClustersByKey: make(map[string][]byte),
	}
}

// storeCluster serialises cluster and stores it under its natural key so
// that MutateObjects can find and process it.
func (f *fakeStorage) storeCluster(baseKey string, cluster *apiobjects.Cluster) error {
	clusterBytes, err := apiobjects.SerWrapCluster(cluster).GetSerialData()
	if err != nil {
		return fmt.Errorf("storeCluster: failed to serialise cluster %s: %w", cluster.Uuid, err)
	}
	f.serialisedClustersByKey[baseKey+"/"+cluster.Uuid] = clusterBytes
	return nil
}

// readClusterAfterMutation deserialises and returns the cluster that was
// saved during a MutateObjects call, so tests can assert its final state.
func (f *fakeStorage) readClusterAfterMutation(baseKey, clusterUUID string) (*apiobjects.Cluster, error) {
	rawBytes, exists := f.serialisedClustersByKey[baseKey+"/"+clusterUUID]
	if !exists {
		return nil, fmt.Errorf("readClusterAfterMutation: no entry for key %s/%s", baseKey, clusterUUID)
	}
	unwrappable := common.NewUnwrappable(rawBytes)
	if err := unwrappable.Unwrap(); err != nil {
		return nil, fmt.Errorf("readClusterAfterMutation: Unwrap failed: %w", err)
	}
	cluster, ok := unwrappable.Obj().(*apiobjects.Cluster)
	if !ok {
		return nil, fmt.Errorf("readClusterAfterMutation: stored object is not a *Cluster")
	}
	return cluster, nil
}

// MutateObjects is the heart of the mock.  It mirrors how real storage works:
//  1. Extract each (key, mutatorFn) pair from the options.
//  2. Build an Unwrappable from the stored bytes for that key.
//  3. Call the mutatorFn — this is where ModifyCluster's label logic runs.
//  4. Serialise the mutated cluster back into the in-memory store so tests
//     can inspect it afterwards via readClusterAfterMutation.
func (f *fakeStorage) MutateObjects(opts ...func(*common.StoreOpts)) error {
	if f.forceErrorOnMutateObjects {
		return errors.New("simulated storage failure in MutateObjects")
	}

	storeOptions := &common.StoreOpts{}
	for _, applyOption := range opts {
		applyOption(storeOptions)
	}

	for _, mutatorEntry := range storeOptions.MutatorList {
		storedBytes, keyExists := f.serialisedClustersByKey[mutatorEntry.Key]
		if !keyExists {
			return fmt.Errorf("MutateObjects: no cluster found for key %q", mutatorEntry.Key)
		}

		clusterUnwrappable := common.NewUnwrappable(storedBytes)
		mutationErr, doDelete := mutatorEntry.Mutate(mutatorEntry.Key, clusterUnwrappable)
		if mutationErr != nil {
			return mutationErr
		}
		if doDelete {
			delete(f.serialisedClustersByKey, mutatorEntry.Key)
			continue
		}

		// Persist the mutated cluster back so readClusterAfterMutation works.
		updatedBytes, err := clusterUnwrappable.GetSerialData()
		if err != nil {
			return fmt.Errorf("MutateObjects: could not re-serialise mutated cluster: %w", err)
		}
		f.serialisedClustersByKey[mutatorEntry.Key] = updatedBytes
	}
	return nil
}

// Test helpers

const testClusterBaseKey = "clusters"

func initTestSetup(storage *fakeStorage) {
	setup = &ClusterServiceSetup{
		hostsIndexBaseKey: testClusterBaseKey,
		storage:           storage,
	}
}

func buildClusterWithLabels(uuid, name string, initialLabels map[string]string) *apiobjects.Cluster {
	return &apiobjects.Cluster{
		Uuid:   uuid,
		Name:   name,
		Apiver: apiobjects.APIOBJECTS_VER,
		Labels: initialLabels,
	}
}

func assertGrpcCode(t *testing.T, err error, expectedCode codes.Code) {
	t.Helper()
	require.Error(t, err)
	grpcStatus, isGrpcError := status.FromError(err)
	require.True(t, isGrpcError, "expected a gRPC status error, got: %v", err)
	assert.Equal(t, expectedCode, grpcStatus.Code())
}

// Tests

func TestModifyCluster_NilStorage(t *testing.T) {
	setup = &ClusterServiceSetup{
		hostsIndexBaseKey: testClusterBaseKey,
		storage:           nil,
	}

	_, err := ClusterServiceImpl{}.ModifyCluster(context.Background(), &spec.ModifyClusterRequest{
		ClusterId: "some-cluster-uuid",
		Cluster:   &apiobjects.Cluster{Labels: map[string]string{"env": "prod"}},
	})

	assertGrpcCode(t, err, codes.Internal)
}

func TestModifyCluster_EmptyClusterID(t *testing.T) {
	initTestSetup(newFakeStorage())

	_, err := ClusterServiceImpl{}.ModifyCluster(context.Background(), &spec.ModifyClusterRequest{
		ClusterId: "",
		Cluster:   &apiobjects.Cluster{Labels: map[string]string{"env": "prod"}},
	})

	assertGrpcCode(t, err, codes.InvalidArgument)
}

func TestModifyCluster_NilClusterPayload(t *testing.T) {
	initTestSetup(newFakeStorage())

	_, err := ClusterServiceImpl{}.ModifyCluster(context.Background(), &spec.ModifyClusterRequest{
		ClusterId: "some-cluster-uuid",
		Cluster:   nil,
	})

	assertGrpcCode(t, err, codes.InvalidArgument)
}

// TestModifyCluster_LabelMutations covers all label add / overwrite / remove
// paths through ModifyCluster.  Each test case defines the cluster's starting
// state, what the request sends, and what the cluster labels should look like
// after the call completes.
func TestModifyCluster_LabelMutations(t *testing.T) {
	const clusterUUID = "test-cluster-uuid"
	const clusterName = "test-cluster"

	testCases := []struct {
		name string

		// State of the cluster before ModifyCluster is called.
		initialLabels map[string]string

		// Labels sent in the ModifyClusterRequest.
		// An empty string value means "delete this label".
		// A nil map means "no label changes requested".
		requestedLabels map[string]string

		// Labels that must be present with these exact values after the call.
		expectedLabels map[string]string

		// Label keys that must have been removed (absent from the cluster).
		deletedLabelKeys []string
	}{
		{
			name:            "add new label to cluster with no existing labels",
			initialLabels:   map[string]string{},
			requestedLabels: map[string]string{"env": "prod"},
			expectedLabels:  map[string]string{"env": "prod"},
		},
		{
			name:            "overwrite existing label value",
			initialLabels:   map[string]string{"env": "dev"},
			requestedLabels: map[string]string{"env": "prod"},
			expectedLabels:  map[string]string{"env": "prod"},
		},
		{
			name:          "add multiple labels in a single request",
			initialLabels: map[string]string{},
			requestedLabels: map[string]string{
				"env":    "prod",
				"region": "us-east",
				"tier":   "frontend",
			},
			expectedLabels: map[string]string{
				"env":    "prod",
				"region": "us-east",
				"tier":   "frontend",
			},
		},
		{
			name:             "remove existing label with empty value",
			initialLabels:    map[string]string{"env": "prod"},
			requestedLabels:  map[string]string{"env": ""},
			deletedLabelKeys: []string{"env"},
		},
		{
			name:            "remove non-existent label succeeds with a warning",
			initialLabels:   map[string]string{},
			requestedLabels: map[string]string{"does-not-exist": ""},
			expectedLabels:  map[string]string{},
		},
		{
			name: "mix: remove one existing label and add a new one in same request",
			initialLabels: map[string]string{
				"env":    "prod",
				"region": "us-east",
			},
			requestedLabels: map[string]string{
				"region": "",     // remove
				"zone":   "us-a", // add
			},
			expectedLabels:   map[string]string{"env": "prod", "zone": "us-a"},
			deletedLabelKeys: []string{"region"},
		},
		{
			name:            "nil labels in request leaves existing labels untouched",
			initialLabels:   map[string]string{"env": "prod"},
			requestedLabels: nil,
			expectedLabels:  map[string]string{"env": "prod"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			storage := newFakeStorage()
			existingCluster := buildClusterWithLabels(clusterUUID, clusterName, tc.initialLabels)
			require.NoError(t, storage.storeCluster(testClusterBaseKey, existingCluster))
			initTestSetup(storage)

			response, err := ClusterServiceImpl{}.ModifyCluster(context.Background(), &spec.ModifyClusterRequest{
				ClusterId: clusterUUID,
				Cluster:   &apiobjects.Cluster{Labels: tc.requestedLabels},
			})

			require.NoError(t, err)
			assert.Equal(t, "ok", response.Status)
			assert.Equal(t, clusterUUID, response.ClusterId)

			mutatedCluster, readErr := storage.readClusterAfterMutation(testClusterBaseKey, clusterUUID)
			require.NoError(t, readErr)

			for labelKey, expectedValue := range tc.expectedLabels {
				assert.Equal(t, expectedValue, mutatedCluster.Labels[labelKey],
					"label %q should have value %q", labelKey, expectedValue)
			}
			for _, deletedKey := range tc.deletedLabelKeys {
				_, stillExists := mutatedCluster.Labels[deletedKey]
				assert.False(t, stillExists, "label %q should have been deleted", deletedKey)
			}
		})
	}
}

func TestModifyCluster_LabelValidation(t *testing.T) {
	const clusterUUID = "label-validation-cluster"
	const clusterName = "label-validation"

	over63 := func(n int) string {
		b := make([]byte, n)
		for i := range b {
			b[i] = 'a'
		}
		return string(b)
	}

	testCases := []struct {
		name            string
		requestedLabels map[string]string
		wantCode        codes.Code
	}{
		// ── Valid labels that must pass validation ────────────────────────────
		{
			name:            "simple alphanumeric key and value",
			requestedLabels: map[string]string{"env": "prod"},
			wantCode:        codes.OK,
		},
		{
			name:            "key with dashes and dots",
			requestedLabels: map[string]string{"my-app.io/tier": "frontend"},
			wantCode:        codes.OK,
		},
		{
			name:            "key exactly 63 chars",
			requestedLabels: map[string]string{over63(63): "val"},
			wantCode:        codes.OK,
		},
		{
			name:            "value exactly 63 chars",
			requestedLabels: map[string]string{"key": over63(63)},
			wantCode:        codes.OK,
		},
		{
			name:            "myriplane capability label (real-world use case)",
			requestedLabels: map[string]string{"myriplane/capability-tsn": "true"},
			wantCode:        codes.OK,
		},
		{
			name:            "empty value is the delete sentinel — skips value validation",
			requestedLabels: map[string]string{"env": ""},
			wantCode:        codes.OK,
		},

		// ── Invalid keys ──────────────────────────────────────────────────────
		{
			name:            "key with illegal exclamation character",
			requestedLabels: map[string]string{"tsn!": "true"},
			wantCode:        codes.InvalidArgument,
		},
		{
			name:            "key with space",
			requestedLabels: map[string]string{"my key": "val"},
			wantCode:        codes.InvalidArgument,
		},
		{
			name:            "key exceeds 63 chars (no prefix)",
			requestedLabels: map[string]string{over63(64): "val"},
			wantCode:        codes.InvalidArgument,
		},
		{
			name:            "key prefix exceeds 253 chars",
			requestedLabels: map[string]string{over63(254) + "/name": "val"},
			wantCode:        codes.InvalidArgument,
		},

		// ── Invalid values ────────────────────────────────────────────────────
		{
			name:            "value with illegal exclamation character",
			requestedLabels: map[string]string{"env": "prod!"},
			wantCode:        codes.InvalidArgument,
		},
		{
			name:            "value exceeds 63 chars",
			requestedLabels: map[string]string{"env": over63(64)},
			wantCode:        codes.InvalidArgument,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			storage := newFakeStorage()
			existingCluster := buildClusterWithLabels(clusterUUID, clusterName, map[string]string{})
			require.NoError(t, storage.storeCluster(testClusterBaseKey, existingCluster))
			initTestSetup(storage)

			_, err := ClusterServiceImpl{}.ModifyCluster(context.Background(), &spec.ModifyClusterRequest{
				ClusterId: clusterUUID,
				Cluster:   &apiobjects.Cluster{Labels: tc.requestedLabels},
			})

			if tc.wantCode == codes.OK {
				require.NoError(t, err, "expected validation to pass for %q", tc.name)
			} else {
				assertGrpcCode(t, err, tc.wantCode)
			}
		})
	}
}

func TestModifyCluster_StorageFailure(t *testing.T) {
	clusterUUID := "cluster-storage-failure"
	storage := newFakeStorage()

	existingCluster := buildClusterWithLabels(clusterUUID, "test-cluster", map[string]string{})
	require.NoError(t, storage.storeCluster(testClusterBaseKey, existingCluster))
	storage.forceErrorOnMutateObjects = true // simulate a storage-level failure
	initTestSetup(storage)

	_, err := ClusterServiceImpl{}.ModifyCluster(context.Background(), &spec.ModifyClusterRequest{
		ClusterId: clusterUUID,
		Cluster:   &apiobjects.Cluster{Labels: map[string]string{"env": "prod"}},
	})

	assertGrpcCode(t, err, codes.Internal)
}
