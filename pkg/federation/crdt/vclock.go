// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package crdt

// VClockComparison represents the result of comparing two vector clocks.
type VClockComparison int

const (
	// VClockEqual indicates both vector clocks are identical.
	VClockEqual VClockComparison = iota
	// VClockBefore indicates the first clock happened-before the second.
	VClockBefore
	// VClockAfter indicates the first clock happened-after the second.
	VClockAfter
	// VClockConcurrent indicates the clocks are concurrent (neither happened-before the other).
	VClockConcurrent
)

// String returns a human-readable representation of the comparison result.
func (c VClockComparison) String() string {
	switch c {
	case VClockEqual:
		return "equal"
	case VClockBefore:
		return "before"
	case VClockAfter:
		return "after"
	case VClockConcurrent:
		return "concurrent"
	default:
		return "unknown"
	}
}

// CompareVClocks compares two vector clocks and returns their causal relationship.
//
// Vector clock comparison rules:
//   - a < b (a before b): for all keys, a[key] <= b[key], and at least one a[key] < b[key]
//   - a > b (a after b): for all keys, a[key] >= b[key], and at least one a[key] > b[key]
//   - a == b: for all keys, a[key] == b[key]
//   - concurrent: neither a < b nor a > b (some keys are greater, some are lesser)
func CompareVClocks(a, b map[string]uint64) VClockComparison {
	if a == nil {
		a = make(map[string]uint64)
	}
	if b == nil {
		b = make(map[string]uint64)
	}

	aLessThanB := false  // Is there at least one key where a < b?
	bLessThanA := false  // Is there at least one key where b < a?

	// Check all entries in a
	for key, aVal := range a {
		bVal := b[key] // defaults to 0 if not present
		if aVal < bVal {
			aLessThanB = true
		} else if aVal > bVal {
			bLessThanA = true
		}
	}

	// Check entries in b that aren't in a
	for key, bVal := range b {
		if _, exists := a[key]; !exists && bVal > 0 {
			aLessThanB = true
		}
	}

	// Determine relationship
	if aLessThanB && bLessThanA {
		return VClockConcurrent
	} else if aLessThanB {
		return VClockBefore
	} else if bLessThanA {
		return VClockAfter
	}
	return VClockEqual
}

// MergeVClocks merges two vector clocks by taking the maximum value for each key.
// This is used after resolving concurrent updates to create a new merged clock.
func MergeVClocks(a, b map[string]uint64) map[string]uint64 {
	merged := make(map[string]uint64)

	// Copy all entries from a
	for key, val := range a {
		merged[key] = val
	}

	// Merge entries from b, taking the maximum
	for key, val := range b {
		if existing, ok := merged[key]; !ok || val > existing {
			merged[key] = val
		}
	}

	return merged
}

// IncrementVClock increments the vector clock entry for the given node.
// Returns a new vector clock (does not modify the input).
func IncrementVClock(vclock map[string]uint64, nodeID string) map[string]uint64 {
	result := make(map[string]uint64)
	for k, v := range vclock {
		result[k] = v
	}
	result[nodeID]++
	return result
}

// CopyVClock creates a deep copy of a vector clock.
func CopyVClock(vclock map[string]uint64) map[string]uint64 {
	if vclock == nil {
		return nil
	}
	result := make(map[string]uint64, len(vclock))
	for k, v := range vclock {
		result[k] = v
	}
	return result
}

// VClockDominates returns true if clock a dominates clock b.
// a dominates b if a >= b for all keys and a > b for at least one key.
// This is equivalent to CompareVClocks(a, b) == VClockAfter.
func VClockDominates(a, b map[string]uint64) bool {
	return CompareVClocks(a, b) == VClockAfter
}

// VClockEquals returns true if both vector clocks are identical.
func VClockEquals(a, b map[string]uint64) bool {
	return CompareVClocks(a, b) == VClockEqual
}

// GetVClockVersion returns the logical timestamp for a specific node in the vector clock.
// Returns 0 if the node is not present.
func GetVClockVersion(vclock map[string]uint64, nodeID string) uint64 {
	if vclock == nil {
		return 0
	}
	return vclock[nodeID]
}

// SumVClock returns the sum of all values in the vector clock.
// This can be used as a rough measure of "total events" seen by this clock.
func SumVClock(vclock map[string]uint64) uint64 {
	var sum uint64
	for _, v := range vclock {
		sum += v
	}
	return sum
}
