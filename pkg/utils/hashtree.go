// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"bytes"
	"encoding/gob"

	"github.com/cespare/xxhash/v2"
	iradix "go.izuma.io/go-immutable-radix/v2"
)

func (t *HashTree) Checksum() uint64 {
	h := xxhash.New()
	it := t.tree.Root().Iterator()
	for key, _, ok := it.Next(); ok; key, _, ok = it.Next() {
		_, _ = h.Write(key)
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

type HashTree struct {
	tree     *iradix.Tree[struct{}]
	checksum uint64
}

func NewHashTree() *HashTree {
	return &HashTree{
		tree:     iradix.New[struct{}](),
		checksum: 0,
	}
}

func (h *HashTree) Insert(key []byte) {
	h.tree, _, _ = h.tree.Insert(key, struct{}{})
	h.checksum ^= xxhash.Sum64(key) // XOR is order-independent
}

func (h *HashTree) Delete(key []byte) {
	h.tree, _, _ = h.tree.Delete(key)
	h.checksum ^= xxhash.Sum64(key) // XOR again removes it
}

func (h *HashTree) InsertString(key string) {
	h.Insert([]byte(key))
}

func (h *HashTree) DeleteString(key string) {
	h.Delete([]byte(key))
}

func (h *HashTree) FindByPrefix(prefix string) []string {
	matches := make([]string, 0)
	it := h.tree.Root().Iterator()
	it.SeekPrefix([]byte(prefix))
	for key, _, ok := it.Next(); ok; key, _, ok = it.Next() {
		matches = append(matches, string(key))
	}
	return matches
}

func (h *HashTree) HasPrefix(prefix string) bool {
	it := h.tree.Root().Iterator()
	it.SeekPrefix([]byte(prefix))
	_, _, ok := it.Next()
	return ok
}

// Serialize: dump the keys using gob encoding
func (h *HashTree) Serialize() []byte {
	var keys []string
	it := h.tree.Root().Iterator()
	for key, _, ok := it.Next(); ok; key, _, ok = it.Next() {
		keys = append(keys, string(key))
	}
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	_ = enc.Encode(keys)
	return buf.Bytes()
}

// Deserialize: rebuild the tree from gob encoded data and recalculate checksum
func (h *HashTree) Deserialize(data []byte) error {
	var keys []string
	buf := bytes.NewReader(data)
	dec := gob.NewDecoder(buf)
	if err := dec.Decode(&keys); err != nil {
		return err
	}

	r := iradix.New[struct{}]()
	h.checksum = 0
	for _, k := range keys {
		r, _, _ = r.Insert([]byte(k), struct{}{})
		h.checksum ^= xxhash.Sum64([]byte(k))
	}
	h.tree = r
	return nil
}

// Standalone Serialize function for backward compatibility
func Serialize(r *iradix.Tree[struct{}]) []byte {
	var keys []string
	it := r.Root().Iterator()
	for key, _, ok := it.Next(); ok; key, _, ok = it.Next() {
		keys = append(keys, string(key))
	}
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	_ = enc.Encode(keys)
	return buf.Bytes()
}

// Standalone Deserialize function for backward compatibility
func Deserialize(data []byte) *iradix.Tree[struct{}] {
	var keys []string
	buf := bytes.NewReader(data)
	dec := gob.NewDecoder(buf)
	_ = dec.Decode(&keys)

	r := iradix.New[struct{}]()
	for _, k := range keys {
		r, _, _ = r.Insert([]byte(k), struct{}{})
	}
	return r
}

// MatchWithWildcards checks if a key exists in the tree, considering wildcard patterns
// at each dot-separated segment. For example, given key "tenant.abc123.vc.xyz789.member.add",
// it will check for matches against:
//   - "*"
//   - "tenant.*"
//   - "tenant.abc123.*"
//   - "tenant.abc123.vc.*"
//   - "tenant.abc123.vc.xyz789.*"
//   - "tenant.abc123.vc.xyz789.member.*"
//   - "tenant.abc123.vc.xyz789.member.add" (exact match)
//
// This function performs a single tree traversal, checking for wildcard matches during
// the descent through the radix tree structure. It has O(k) complexity where k is the
// key length, with the search integrated into a single tree walk.
func (h *HashTree) MatchWithWildcards(key string) bool {
	return h.tree.Root().MatchWithWildcards([]byte(key))
}
