// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package gossip

import (
	"hash/fnv"
	"math"
)

// BloomFilter is a space-efficient probabilistic data structure for set membership testing.
// Used for efficient gossip synchronization - peers exchange bloom filters of known object UUIDs
// to determine what data needs to be synced.
type BloomFilter struct {
	bits      []byte
	size      uint64 // Number of bits
	hashCount int    // Number of hash functions
}

// NewBloomFilter creates a bloom filter sized for the expected number of elements
// with the specified false positive rate.
func NewBloomFilter(expectedElements int, falsePositiveRate float64) *BloomFilter {
	if expectedElements <= 0 {
		expectedElements = 1000 // Default
	}
	if falsePositiveRate <= 0 || falsePositiveRate >= 1 {
		falsePositiveRate = 0.01 // 1% default
	}

	// Calculate optimal size and hash count
	// m = -n * ln(p) / (ln(2)^2)
	// k = (m/n) * ln(2)
	n := float64(expectedElements)
	p := falsePositiveRate

	m := -n * math.Log(p) / (math.Ln2 * math.Ln2)
	k := (m / n) * math.Ln2

	size := uint64(math.Ceil(m))
	hashCount := int(math.Ceil(k))

	// Minimum values
	if size < 64 {
		size = 64
	}
	if hashCount < 1 {
		hashCount = 1
	}
	if hashCount > 16 {
		hashCount = 16
	}

	// Round up to byte boundary
	byteSize := (size + 7) / 8

	return &BloomFilter{
		bits:      make([]byte, byteSize),
		size:      size,
		hashCount: hashCount,
	}
}

// NewBloomFilterFromBytes recreates a bloom filter from serialized bytes.
func NewBloomFilterFromBytes(data []byte, hashCount int) *BloomFilter {
	if len(data) == 0 {
		return NewBloomFilter(1000, 0.01)
	}

	bits := make([]byte, len(data))
	copy(bits, data)

	return &BloomFilter{
		bits:      bits,
		size:      uint64(len(data)) * 8,
		hashCount: hashCount,
	}
}

// Add adds an item to the bloom filter.
func (bf *BloomFilter) Add(item string) {
	for i := 0; i < bf.hashCount; i++ {
		idx := bf.hash(item, i) % bf.size
		bf.setBit(idx)
	}
}

// MayContain returns true if the item might be in the set.
// False positives are possible, but false negatives are not.
func (bf *BloomFilter) MayContain(item string) bool {
	for i := 0; i < bf.hashCount; i++ {
		idx := bf.hash(item, i) % bf.size
		if !bf.getBit(idx) {
			return false
		}
	}
	return true
}

// Bytes returns the raw bytes of the bloom filter for serialization.
func (bf *BloomFilter) Bytes() []byte {
	result := make([]byte, len(bf.bits))
	copy(result, bf.bits)
	return result
}

// HashCount returns the number of hash functions used.
func (bf *BloomFilter) HashCount() int {
	return bf.hashCount
}

// Size returns the number of bits in the filter.
func (bf *BloomFilter) Size() uint64 {
	return bf.size
}

// EstimatedFillRatio returns the approximate fill ratio of the bloom filter.
func (bf *BloomFilter) EstimatedFillRatio() float64 {
	setBits := 0
	for _, b := range bf.bits {
		setBits += popCount(b)
	}
	return float64(setBits) / float64(bf.size)
}

// hash computes the i-th hash of the item using double hashing.
// h_i(x) = h1(x) + i * h2(x)
func (bf *BloomFilter) hash(item string, i int) uint64 {
	h1 := fnvHash(item, 0)
	h2 := fnvHash(item, h1)
	return h1 + uint64(i)*h2
}

// fnvHash computes FNV-1a hash with a seed.
func fnvHash(s string, seed uint64) uint64 {
	h := fnv.New64a()
	// Mix in seed
	seedBytes := []byte{
		byte(seed >> 56), byte(seed >> 48), byte(seed >> 40), byte(seed >> 32),
		byte(seed >> 24), byte(seed >> 16), byte(seed >> 8), byte(seed),
	}
	h.Write(seedBytes)
	h.Write([]byte(s))
	return h.Sum64()
}

// setBit sets the bit at index idx.
func (bf *BloomFilter) setBit(idx uint64) {
	byteIdx := idx / 8
	bitIdx := idx % 8
	bf.bits[byteIdx] |= 1 << bitIdx
}

// getBit returns true if the bit at index idx is set.
func (bf *BloomFilter) getBit(idx uint64) bool {
	byteIdx := idx / 8
	bitIdx := idx % 8
	return bf.bits[byteIdx]&(1<<bitIdx) != 0
}

// popCount returns the number of set bits in a byte.
func popCount(b byte) int {
	count := 0
	for b != 0 {
		count += int(b & 1)
		b >>= 1
	}
	return count
}

// Union merges another bloom filter into this one (OR operation).
// Both filters must have the same size and hash count.
func (bf *BloomFilter) Union(other *BloomFilter) bool {
	if bf.size != other.size || bf.hashCount != other.hashCount {
		return false
	}
	for i := range bf.bits {
		bf.bits[i] |= other.bits[i]
	}
	return true
}

// Clear resets the bloom filter.
func (bf *BloomFilter) Clear() {
	for i := range bf.bits {
		bf.bits[i] = 0
	}
}
