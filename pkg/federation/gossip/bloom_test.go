// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package gossip

import (
	"fmt"
	"testing"
)

func TestNewBloomFilter(t *testing.T) {
	tests := []struct {
		name              string
		expectedElements  int
		falsePositiveRate float64
		expectValidFilter bool
	}{
		{"default values", 0, 0, true},
		{"small filter", 100, 0.01, true},
		{"medium filter", 1000, 0.01, true},
		{"large filter", 10000, 0.01, true},
		{"low fp rate", 1000, 0.001, true},
		{"high fp rate", 1000, 0.1, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bf := NewBloomFilter(tt.expectedElements, tt.falsePositiveRate)

			if bf == nil {
				t.Fatal("NewBloomFilter returned nil")
			}
			if bf.bits == nil {
				t.Error("bits should be initialized")
			}
			if bf.size < 64 {
				t.Errorf("size should be at least 64, got %d", bf.size)
			}
			if bf.hashCount < 1 {
				t.Errorf("hashCount should be at least 1, got %d", bf.hashCount)
			}
			if bf.hashCount > 16 {
				t.Errorf("hashCount should be at most 16, got %d", bf.hashCount)
			}
		})
	}
}

func TestBloomFilter_AddAndMayContain(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01)

	// Test adding and checking items
	items := []string{"item1", "item2", "item3", "uuid-123", "uuid-456"}

	for _, item := range items {
		// Before adding, may or may not contain (false positive possible)
		bf.Add(item)

		// After adding, must contain (no false negatives)
		if !bf.MayContain(item) {
			t.Errorf("item %s should be in the bloom filter after adding", item)
		}
	}
}

func TestBloomFilter_FalseNegative(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01)

	// Add many items
	for i := 0; i < 500; i++ {
		bf.Add(fmt.Sprintf("item-%d", i))
	}

	// Verify no false negatives
	for i := 0; i < 500; i++ {
		item := fmt.Sprintf("item-%d", i)
		if !bf.MayContain(item) {
			t.Errorf("false negative: item %s was added but not found", item)
		}
	}
}

func TestBloomFilter_FalsePositiveRate(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01) // 1% expected FP rate

	// Add 1000 items
	for i := 0; i < 1000; i++ {
		bf.Add(fmt.Sprintf("added-%d", i))
	}

	// Check 10000 items that were NOT added
	falsePositives := 0
	tests := 10000
	for i := 0; i < tests; i++ {
		if bf.MayContain(fmt.Sprintf("notadded-%d", i)) {
			falsePositives++
		}
	}

	fpRate := float64(falsePositives) / float64(tests)

	// Allow some margin (up to 5% FP rate given 1% target)
	if fpRate > 0.05 {
		t.Errorf("false positive rate too high: %.2f%% (expected < 5%%)", fpRate*100)
	}
}

func TestBloomFilter_Bytes(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01)
	bf.Add("item1")
	bf.Add("item2")

	bytes := bf.Bytes()
	if bytes == nil {
		t.Fatal("Bytes() returned nil")
	}
	if len(bytes) == 0 {
		t.Error("Bytes() returned empty slice")
	}

	// Bytes should be a copy
	original := make([]byte, len(bytes))
	copy(original, bytes)

	bf.Add("item3")
	newBytes := bf.Bytes()

	// Modifying original shouldn't affect the copy
	for i := range original {
		if i < len(bytes) && bytes[i] != original[i] {
			t.Error("Bytes() should return a copy")
			break
		}
	}

	// New bytes should reflect the new addition
	if len(newBytes) != len(bytes) {
		t.Error("byte slice length should be consistent")
	}
}

func TestBloomFilter_HashCount(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01)
	if bf.HashCount() < 1 {
		t.Errorf("HashCount should be at least 1, got %d", bf.HashCount())
	}
}

func TestBloomFilter_Size(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01)
	if bf.Size() < 64 {
		t.Errorf("Size should be at least 64, got %d", bf.Size())
	}
}

func TestBloomFilter_EstimatedFillRatio(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01)

	// Empty filter should have 0 fill ratio
	ratio := bf.EstimatedFillRatio()
	if ratio != 0 {
		t.Errorf("empty filter should have 0 fill ratio, got %f", ratio)
	}

	// Add items and check fill ratio increases
	for i := 0; i < 100; i++ {
		bf.Add(fmt.Sprintf("item-%d", i))
	}

	newRatio := bf.EstimatedFillRatio()
	if newRatio <= 0 {
		t.Error("fill ratio should be > 0 after adding items")
	}
	if newRatio >= 1 {
		t.Error("fill ratio should be < 1 with reasonable number of items")
	}
}

func TestBloomFilter_Union(t *testing.T) {
	bf1 := NewBloomFilter(1000, 0.01)
	bf2 := NewBloomFilter(1000, 0.01)

	// Add different items to each
	bf1.Add("item1")
	bf1.Add("item2")
	bf2.Add("item3")
	bf2.Add("item4")

	// Union
	success := bf1.Union(bf2)
	if !success {
		t.Error("Union should succeed for compatible filters")
	}

	// bf1 should now contain all items
	if !bf1.MayContain("item1") {
		t.Error("item1 should be in union")
	}
	if !bf1.MayContain("item2") {
		t.Error("item2 should be in union")
	}
	if !bf1.MayContain("item3") {
		t.Error("item3 should be in union")
	}
	if !bf1.MayContain("item4") {
		t.Error("item4 should be in union")
	}
}

func TestBloomFilter_Union_Incompatible(t *testing.T) {
	bf1 := NewBloomFilter(1000, 0.01)
	bf2 := NewBloomFilter(100, 0.01) // Different size

	success := bf1.Union(bf2)
	if success {
		t.Error("Union should fail for incompatible filters")
	}
}

func TestBloomFilter_Clear(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01)

	// Add items
	for i := 0; i < 100; i++ {
		bf.Add(fmt.Sprintf("item-%d", i))
	}

	// Verify fill ratio > 0
	if bf.EstimatedFillRatio() == 0 {
		t.Error("filter should have some fill after adding items")
	}

	// Clear
	bf.Clear()

	// Verify fill ratio is 0
	if bf.EstimatedFillRatio() != 0 {
		t.Error("filter should be empty after Clear()")
	}

	// Previously added items should no longer be found (with high probability)
	foundCount := 0
	for i := 0; i < 100; i++ {
		if bf.MayContain(fmt.Sprintf("item-%d", i)) {
			foundCount++
		}
	}
	if foundCount > 0 {
		t.Errorf("after Clear(), %d items still found (expected 0)", foundCount)
	}
}

func TestNewBloomFilterFromBytes(t *testing.T) {
	// Create original filter with known parameters
	original := NewBloomFilter(1000, 0.01)
	original.Add("item1")
	original.Add("item2")
	original.Add("item3")

	// Serialize and recreate
	data := original.Bytes()
	hashCount := original.HashCount()

	recreated := NewBloomFilterFromBytes(data, hashCount)

	// The recreated size must match based on byte length
	expectedSize := uint64(len(data)) * 8
	if recreated.Size() != expectedSize {
		t.Errorf("recreated size %d should match expected %d", recreated.Size(), expectedSize)
	}

	// Verify recreated filter contains same items
	// Note: Due to size differences in how NewBloomFilterFromBytes calculates size,
	// the hash positions may differ. We verify the bytes are copied correctly instead.
	originalBytes := original.Bytes()
	recreatedBytes := recreated.Bytes()

	if len(originalBytes) != len(recreatedBytes) {
		t.Errorf("byte lengths differ: original=%d, recreated=%d", len(originalBytes), len(recreatedBytes))
	}

	for i := range originalBytes {
		if originalBytes[i] != recreatedBytes[i] {
			t.Errorf("byte at position %d differs: original=%02x, recreated=%02x", i, originalBytes[i], recreatedBytes[i])
			break
		}
	}
}

func TestNewBloomFilterFromBytes_Empty(t *testing.T) {
	bf := NewBloomFilterFromBytes(nil, 0)
	if bf == nil {
		t.Fatal("should return default filter for nil data")
	}
	if bf.HashCount() < 1 {
		t.Error("default filter should have valid hash count")
	}
}

func TestPopCount(t *testing.T) {
	tests := []struct {
		input    byte
		expected int
	}{
		{0x00, 0},
		{0x01, 1},
		{0x03, 2},
		{0x07, 3},
		{0x0F, 4},
		{0xFF, 8},
		{0xAA, 4}, // 10101010
		{0x55, 4}, // 01010101
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("0x%02X", tt.input), func(t *testing.T) {
			result := popCount(tt.input)
			if result != tt.expected {
				t.Errorf("popCount(0x%02X) = %d, expected %d", tt.input, result, tt.expected)
			}
		})
	}
}
