// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"bytes"
	"testing"

	iradix "go.izuma.io/go-immutable-radix/v2"
)

func TestNewHashTree(t *testing.T) {
	ht := NewHashTree()
	if ht == nil {
		t.Fatal("NewHashedTree returned nil")
	}
	if ht.tree == nil {
		t.Fatal("tree is nil")
	}
	if ht.checksum != 0 {
		t.Errorf("initial checksum should be 0, got %d", ht.checksum)
	}
}

func TestHashedTree_Insert(t *testing.T) {
	tests := []struct {
		name string
		keys [][]byte
	}{
		{
			name: "single key",
			keys: [][]byte{[]byte("key1")},
		},
		{
			name: "multiple keys",
			keys: [][]byte{[]byte("key1"), []byte("key2"), []byte("key3")},
		},
		{
			name: "empty key",
			keys: [][]byte{[]byte("")},
		},
		{
			name: "binary data",
			keys: [][]byte{{0x00, 0x01, 0x02, 0xff}},
		},
		{
			name: "duplicate keys",
			keys: [][]byte{[]byte("dup"), []byte("dup")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()
			initialChecksum := ht.checksum

			for _, key := range tt.keys {
				ht.Insert(key)
			}

			hasDuplicates := false
			if len(tt.keys) > 1 {
				seen := make(map[string]bool)
				for _, key := range tt.keys {
					if seen[string(key)] {
						hasDuplicates = true
						break
					}
					seen[string(key)] = true
				}
			}

			if len(tt.keys) > 0 && len(tt.keys[0]) > 0 && !hasDuplicates {
				if ht.checksum == initialChecksum {
					t.Error("checksum should change after insert")
				}
			}

			for _, key := range tt.keys {
				if _, ok := ht.tree.Get(key); !ok {
					t.Errorf("key %v not found in tree after insert", key)
				}
			}
		})
	}
}

func TestHashedTree_Delete(t *testing.T) {
	tests := []struct {
		name       string
		insertKeys [][]byte
		deleteKeys [][]byte
	}{
		{
			name:       "delete existing key",
			insertKeys: [][]byte{[]byte("key1")},
			deleteKeys: [][]byte{[]byte("key1")},
		},
		{
			name:       "delete non-existing key",
			insertKeys: [][]byte{[]byte("key1")},
			deleteKeys: [][]byte{[]byte("key2")},
		},
		{
			name:       "delete from empty tree",
			insertKeys: [][]byte{},
			deleteKeys: [][]byte{[]byte("key1")},
		},
		{
			name:       "delete multiple keys",
			insertKeys: [][]byte{[]byte("key1"), []byte("key2"), []byte("key3")},
			deleteKeys: [][]byte{[]byte("key1"), []byte("key3")},
		},
		{
			name:       "delete empty key",
			insertKeys: [][]byte{[]byte("")},
			deleteKeys: [][]byte{[]byte("")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()

			for _, key := range tt.insertKeys {
				ht.Insert(key)
			}

			for _, key := range tt.deleteKeys {
				ht.Delete(key)
			}

			for _, key := range tt.deleteKeys {
				wasInserted := false
				for _, insertedKey := range tt.insertKeys {
					if bytes.Equal(key, insertedKey) {
						wasInserted = true
						break
					}
				}
				if wasInserted {
					if _, ok := ht.tree.Get(key); ok {
						t.Errorf("key %v should be deleted from tree", key)
					}
				}
			}

			for _, insertedKey := range tt.insertKeys {
				wasDeleted := false
				for _, deletedKey := range tt.deleteKeys {
					if bytes.Equal(insertedKey, deletedKey) {
						wasDeleted = true
						break
					}
				}
				if !wasDeleted {
					if _, ok := ht.tree.Get(insertedKey); !ok {
						t.Errorf("key %v should still exist in tree", insertedKey)
					}
				}
			}
		})
	}
}

func TestHashedTree_InsertDeleteChecksum(t *testing.T) {
	ht := NewHashTree()

	key := []byte("testkey")

	ht.Insert(key)
	checksumAfterInsert := ht.checksum

	ht.Delete(key)
	if ht.checksum != 0 {
		t.Errorf("checksum should be 0 after insert then delete, got %d", ht.checksum)
	}

	ht.Insert(key)
	if ht.checksum != checksumAfterInsert {
		t.Errorf("checksum should be same after re-insert, expected %d, got %d", checksumAfterInsert, ht.checksum)
	}
}

func TestHashedTree_ChecksumOrderIndependence(t *testing.T) {
	keys1 := [][]byte{[]byte("key1"), []byte("key2"), []byte("key3")}
	keys2 := [][]byte{[]byte("key3"), []byte("key1"), []byte("key2")}

	ht1 := NewHashTree()
	for _, key := range keys1 {
		ht1.Insert(key)
	}

	ht2 := NewHashTree()
	for _, key := range keys2 {
		ht2.Insert(key)
	}

	if ht1.checksum != ht2.checksum {
		t.Errorf("checksums should be equal regardless of insert order, got %d and %d", ht1.checksum, ht2.checksum)
	}
}

func TestHashedTree_Checksum(t *testing.T) {
	tests := []struct {
		name string
		keys [][]byte
	}{
		{
			name: "empty tree",
			keys: [][]byte{},
		},
		{
			name: "single key",
			keys: [][]byte{[]byte("key1")},
		},
		{
			name: "multiple keys",
			keys: [][]byte{[]byte("key1"), []byte("key2"), []byte("key3")},
		},
		{
			name: "with prefix overlap",
			keys: [][]byte{[]byte("test"), []byte("testing"), []byte("test123")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()
			for _, key := range tt.keys {
				ht.Insert(key)
			}

			checksum := ht.Checksum()

			checksum2 := ht.Checksum()
			if checksum != checksum2 {
				t.Errorf("checksum should be deterministic, got %d and %d", checksum, checksum2)
			}
		})
	}
}

func TestSerializeDeserialize(t *testing.T) {
	tests := []struct {
		name string
		keys [][]byte
	}{
		{
			name: "empty tree",
			keys: [][]byte{},
		},
		{
			name: "single key",
			keys: [][]byte{[]byte("key1")},
		},
		{
			name: "multiple keys",
			keys: [][]byte{[]byte("key1"), []byte("key2"), []byte("key3")},
		},
		{
			name: "unicode keys",
			keys: [][]byte{[]byte("hello世界"), []byte("test🚀"), []byte("émoji")},
		},
		{
			name: "special characters",
			keys: [][]byte{[]byte("key/with/slashes"), []byte("key.with.dots"), []byte("key-with-dashes")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := iradix.New[struct{}]()
			for _, key := range tt.keys {
				original, _, _ = original.Insert(key, struct{}{})
			}

			data := Serialize(original)

			deserialized := Deserialize(data)

			for _, key := range tt.keys {
				if _, ok := deserialized.Get(key); !ok {
					t.Errorf("key %v not found after deserialization", key)
				}
			}

			originalCount := 0
			it := original.Root().Iterator()
			for _, _, ok := it.Next(); ok; _, _, ok = it.Next() {
				originalCount++
			}

			deserializedCount := 0
			it2 := deserialized.Root().Iterator()
			for _, _, ok := it2.Next(); ok; _, _, ok = it2.Next() {
				deserializedCount++
			}

			if originalCount != deserializedCount {
				t.Errorf("tree size mismatch: original=%d, deserialized=%d", originalCount, deserializedCount)
			}
		})
	}
}

func TestHashTree_InsertString(t *testing.T) {
	tests := []struct {
		name string
		keys []string
	}{
		{
			name: "single string",
			keys: []string{"hello"},
		},
		{
			name: "multiple strings",
			keys: []string{"hello", "world", "test"},
		},
		{
			name: "empty string",
			keys: []string{""},
		},
		{
			name: "unicode strings",
			keys: []string{"hello世界", "test🚀", "émoji"},
		},
		{
			name: "strings with special characters",
			keys: []string{"path/to/file", "key.value", "key-name"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()
			initialChecksum := ht.checksum

			for _, key := range tt.keys {
				ht.InsertString(key)
			}

			if len(tt.keys) > 0 && tt.keys[0] != "" {
				if ht.checksum == initialChecksum {
					t.Error("checksum should change after InsertString")
				}
			}

			for _, key := range tt.keys {
				if _, ok := ht.tree.Get([]byte(key)); !ok {
					t.Errorf("key %v not found in tree after InsertString", key)
				}
			}
		})
	}
}

func TestHashTree_DeleteString(t *testing.T) {
	tests := []struct {
		name       string
		insertKeys []string
		deleteKeys []string
	}{
		{
			name:       "delete existing string",
			insertKeys: []string{"hello"},
			deleteKeys: []string{"hello"},
		},
		{
			name:       "delete non-existing string",
			insertKeys: []string{"hello"},
			deleteKeys: []string{"world"},
		},
		{
			name:       "delete from empty tree",
			insertKeys: []string{},
			deleteKeys: []string{"hello"},
		},
		{
			name:       "delete multiple strings",
			insertKeys: []string{"hello", "world", "test"},
			deleteKeys: []string{"hello", "test"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()

			for _, key := range tt.insertKeys {
				ht.InsertString(key)
			}

			for _, key := range tt.deleteKeys {
				ht.DeleteString(key)
			}

			for _, key := range tt.deleteKeys {
				wasInserted := false
				for _, insertedKey := range tt.insertKeys {
					if key == insertedKey {
						wasInserted = true
						break
					}
				}
				if wasInserted {
					if _, ok := ht.tree.Get([]byte(key)); ok {
						t.Errorf("key %v should be deleted from tree", key)
					}
				}
			}

			for _, insertedKey := range tt.insertKeys {
				wasDeleted := false
				for _, deletedKey := range tt.deleteKeys {
					if insertedKey == deletedKey {
						wasDeleted = true
						break
					}
				}
				if !wasDeleted {
					if _, ok := ht.tree.Get([]byte(insertedKey)); !ok {
						t.Errorf("key %v should still exist in tree", insertedKey)
					}
				}
			}
		})
	}
}

func TestHashTree_StringMethodsChecksum(t *testing.T) {
	ht1 := NewHashTree()
	ht2 := NewHashTree()

	keys := []string{"hello", "world", "test"}

	for _, key := range keys {
		ht1.InsertString(key)
		ht2.Insert([]byte(key))
	}

	if ht1.checksum != ht2.checksum {
		t.Errorf("InsertString and Insert should produce same checksum, got %d and %d", ht1.checksum, ht2.checksum)
	}

	ht1.DeleteString("hello")
	ht2.Delete([]byte("hello"))

	if ht1.checksum != ht2.checksum {
		t.Errorf("DeleteString and Delete should produce same checksum, got %d and %d", ht1.checksum, ht2.checksum)
	}
}

func TestHashTree_FindByPrefix(t *testing.T) {
	tests := []struct {
		name     string
		keys     []string
		prefix   string
		expected []string
	}{
		{
			name:     "exact prefix match",
			keys:     []string{"hello", "hello-world", "hello-test", "goodbye"},
			prefix:   "hello",
			expected: []string{"hello", "hello-test", "hello-world"},
		},
		{
			name:     "partial prefix match",
			keys:     []string{"test", "testing", "tester", "other"},
			prefix:   "test",
			expected: []string{"test", "tester", "testing"},
		},
		{
			name:     "no matches",
			keys:     []string{"apple", "banana", "cherry"},
			prefix:   "orange",
			expected: []string{},
		},
		{
			name:     "empty prefix returns all",
			keys:     []string{"apple", "banana", "cherry"},
			prefix:   "",
			expected: []string{"apple", "banana", "cherry"},
		},
		{
			name:     "prefix on empty tree",
			keys:     []string{},
			prefix:   "test",
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()

			for _, key := range tt.keys {
				ht.InsertString(key)
			}

			results := ht.FindByPrefix(tt.prefix)

			if len(results) != len(tt.expected) {
				t.Errorf("expected %d results, got %d. Results: %v, Expected: %v",
					len(tt.expected), len(results), results, tt.expected)
				return
			}

			resultMap := make(map[string]bool)
			for _, r := range results {
				resultMap[r] = true
			}

			for _, expected := range tt.expected {
				if !resultMap[expected] {
					t.Errorf("expected key %q not found in results", expected)
				}
			}
		})
	}
}

func TestHashTree_HasPrefix(t *testing.T) {
	tests := []struct {
		name     string
		keys     []string
		prefix   string
		expected bool
	}{
		{
			name:     "has matching prefix",
			keys:     []string{"hello", "hello-world", "goodbye"},
			prefix:   "hello",
			expected: true,
		},
		{
			name:     "no matching prefix",
			keys:     []string{"hello", "world", "test"},
			prefix:   "goodbye",
			expected: false,
		},
		{
			name:     "empty prefix on non-empty tree",
			keys:     []string{"hello", "world"},
			prefix:   "",
			expected: true,
		},
		{
			name:     "prefix on empty tree",
			keys:     []string{},
			prefix:   "test",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()

			for _, key := range tt.keys {
				ht.InsertString(key)
			}

			result := ht.HasPrefix(tt.prefix)

			if result != tt.expected {
				t.Errorf("HasPrefix(%q) = %v, expected %v (keys: %v)",
					tt.prefix, result, tt.expected, tt.keys)
			}
		})
	}
}

func TestHashTree_Serialize(t *testing.T) {
	tests := []struct {
		name string
		keys []string
	}{
		{
			name: "empty tree",
			keys: []string{},
		},
		{
			name: "single key",
			keys: []string{"hello"},
		},
		{
			name: "multiple keys",
			keys: []string{"hello", "world", "test"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()

			for _, key := range tt.keys {
				ht.InsertString(key)
			}

			data := ht.Serialize()

			if data == nil {
				t.Fatal("Serialize returned nil")
			}

			if len(tt.keys) > 0 && len(data) == 0 {
				t.Error("Serialize returned empty data for non-empty tree")
			}
		})
	}
}

func TestHashTree_Deserialize(t *testing.T) {
	tests := []struct {
		name string
		keys []string
	}{
		{
			name: "empty tree",
			keys: []string{},
		},
		{
			name: "single key",
			keys: []string{"hello"},
		},
		{
			name: "multiple keys",
			keys: []string{"hello", "world", "test"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := NewHashTree()
			for _, key := range tt.keys {
				original.InsertString(key)
			}

			data := original.Serialize()

			restored := NewHashTree()
			err := restored.Deserialize(data)
			if err != nil {
				t.Fatalf("Deserialize failed: %v", err)
			}

			for _, key := range tt.keys {
				if _, ok := restored.tree.Get([]byte(key)); !ok {
					t.Errorf("key %v not found after deserialization", key)
				}
			}

			if original.checksum != restored.checksum {
				t.Errorf("checksum mismatch: original=%d, restored=%d",
					original.checksum, restored.checksum)
			}
		})
	}
}

func TestHashTree_DeserializeInvalidData(t *testing.T) {
	ht := NewHashTree()

	invalidData := []byte{0x00, 0x01, 0x02, 0xff}
	err := ht.Deserialize(invalidData)
	if err == nil {
		t.Error("Deserialize should fail with invalid data")
	}
}

func TestHashTree_DeserializeEmptyData(t *testing.T) {
	ht := NewHashTree()

	err := ht.Deserialize([]byte{})
	if err == nil {
		t.Error("Deserialize should fail with empty data")
	}
}

func TestHashTree_MatchWithWildcards(t *testing.T) {
	tests := []struct {
		name     string
		keys     []string
		query    string
		expected bool
	}{
		{
			name:     "exact match",
			keys:     []string{"tenant.abc.vc.create"},
			query:    "tenant.abc.vc.create",
			expected: true,
		},
		{
			name:     "universal wildcard matches anything",
			keys:     []string{"*"},
			query:    "tenant.abc.vc.create",
			expected: true,
		},
		{
			name:     "first segment wildcard",
			keys:     []string{"tenant.*"},
			query:    "tenant.abc.vc.create",
			expected: true,
		},
		{
			name:     "deeper wildcard",
			keys:     []string{"tenant.abc.*"},
			query:    "tenant.abc.vc.create",
			expected: true,
		},
		{
			name:     "no match - different prefix",
			keys:     []string{"admin.*"},
			query:    "tenant.abc.vc.create",
			expected: false,
		},
		{
			name:     "no match - wildcard too specific",
			keys:     []string{"tenant.abc.vc.xyz.*"},
			query:    "tenant.abc.vc.create",
			expected: false,
		},
		{
			name:     "multiple wildcards - first matches",
			keys:     []string{"admin.*", "tenant.*"},
			query:    "tenant.abc.vc.create",
			expected: true,
		},
		{
			name:     "exact permission in tree",
			keys:     []string{"superadmin.kv.read"},
			query:    "superadmin.kv.read",
			expected: true,
		},
		{
			name:     "wildcard at end segment",
			keys:     []string{"tenant.abc.vc.xyz.member.*"},
			query:    "tenant.abc.vc.xyz.member.add",
			expected: true,
		},
		{
			name:     "empty tree returns false",
			keys:     []string{},
			query:    "anything",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ht := NewHashTree()
			for _, key := range tt.keys {
				ht.InsertString(key)
			}

			result := ht.MatchWithWildcards(tt.query)
			if result != tt.expected {
				t.Errorf("MatchWithWildcards(%q) = %v, expected %v (keys: %v)",
					tt.query, result, tt.expected, tt.keys)
			}
		})
	}
}
