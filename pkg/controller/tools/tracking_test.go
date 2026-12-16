// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tools

import (
	"testing"
)

func TestSeparateYamlDocs(t *testing.T) {
	// Create a temporary file with multiple YAML documents
	multiDoc := `apiVersion: v1
kind: Namespace
metadata:
  name: test-namespace-1
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: test-configmap
  namespace: test---namespace-1
data:
  key1: "---sdasd---"
  key2: value2
# ok another doc
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: test-sa---
  namespace: test-namespace-1
`

	// check that three separate docs come out

	docs, err := SeparateYamlDocs(multiDoc)
	if err != nil {
		t.Fatalf("Failed to separate YAML docs: %v", err)
	}
	if len(docs) != 3 {
		t.Fatalf("Expected 3 documents, got %d", len(docs))
	}
	for i, doc := range docs {
		t.Logf("Document %d: %s", i, doc)
		if len(doc) == 0 {
			t.Fatalf("Document %d is empty", i)
		}
	}
}

func TestSeparateYamlDocs2(t *testing.T) {
	// Create a temporary file with multiple YAML documents
	multiDoc := `apiVersion: v1
kind: Namespace
metadata:
  name: test-namespace-1
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: test-configmap
  namespace: test---namespace-1
data:
  key1: |
    ---sdasd---
	blah: one
	---
	blah: two
  key2: value2
# ok another doc
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: test-sa---
  namespace: test-namespace-1
`

	// check that three separate docs come out

	docs, err := SeparateYamlDocs(multiDoc)
	if err != nil {
		t.Fatalf("Failed to separate YAML docs: %v", err)
	}
	if len(docs) != 3 {
		t.Fatalf("Expected 3 documents, got %d", len(docs))
	}
	for i, doc := range docs {
		t.Logf("Document %d: %s", i, doc)
		if len(doc) == 0 {
			t.Fatalf("Document %d is empty", i)
		}
	}
}

func TestSeparateYamlDocs3(t *testing.T) {
	// Create a temporary file with multiple YAML documents
	multiDoc := `apiVersion: v1
kind: Namespace
metadata:
  name: test-namespace-1
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: test-configmap
  namespace: test---namespace-1
data:
  key1: |
    ---sdasd---
	blah: one
	---
	blah: two
  key2: value2
# ok another doc - but an invalid separator - so keep it as one doc
----
apiVersion: v1
kind: ServiceAccount
metadata:
  name: test-sa---
  namespace: test-namespace-1
`

	// check that three separate docs come out

	docs, err := SeparateYamlDocs(multiDoc)
	if err != nil {
		t.Fatalf("Failed to separate YAML docs: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("Expected 2 documents, got %d", len(docs))
	}
	for i, doc := range docs {
		t.Logf("Document %d: %s", i, doc)
		if len(doc) == 0 {
			t.Fatalf("Document %d is empty", i)
		}
	}
}
