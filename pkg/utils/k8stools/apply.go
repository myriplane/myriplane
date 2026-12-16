// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package k8stools

import (
	"context"
	"fmt"
	"strings"

	"github.com/myriplane/log"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
)

// stripCommentLines removes any lines that *begin* with "#"
func StripCommentLinesOfYaml(yamlStr string) string {
	var lines []string
	for _, line := range strings.Split(yamlStr, "\n") {
		trimmed := strings.TrimSpace(line)
		// Skip if it's empty or starts with '#'
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// createOrUpdateObj attempts to GET the resource; if found, updates it, otherwise creates it.
func CreateOrUpdateObj(dynClient dynamic.Interface, mapper meta.RESTMapper, obj *unstructured.Unstructured) {
	gvk := obj.GroupVersionKind()
	mapping, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		log.Printf("Skipping doc due to unmapped GVK %v: %v\n", gvk, err)
		return
	}

	var resourceIface dynamic.ResourceInterface
	// Only use Namespace(...) if the resource is namespaced
	if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
		ns := obj.GetNamespace()
		if ns == "" {
			ns = "default"
		}
		resourceIface = dynClient.Resource(mapping.Resource).Namespace(ns)
	} else {
		resourceIface = dynClient.Resource(mapping.Resource)
	}

	name := obj.GetName()
	if name == "" {
		log.Printf("Skipping doc because it has no metadata.name\n")
		return
	}

	existing, getErr := resourceIface.Get(context.TODO(), name, metav1.GetOptions{})
	if getErr == nil && existing != nil {
		// Update
		obj.SetResourceVersion(existing.GetResourceVersion())
		updated, updateErr := resourceIface.Update(context.TODO(), obj, metav1.UpdateOptions{})
		if updateErr != nil {
			log.Printf("Failed to update %s/%s: %v\n", obj.GetNamespace(), name, updateErr)
		} else {
			fmt.Printf("Updated %s: %s/%s\n", obj.GetKind(), obj.GetNamespace(), updated.GetName())
		}
	} else {
		// Create
		created, createErr := resourceIface.Create(context.TODO(), obj, metav1.CreateOptions{})
		if createErr != nil {
			log.Printf("Failed to create %s/%s: %v\n", obj.GetNamespace(), name, createErr)
		} else {
			fmt.Printf("Created %s: %s/%s\n", obj.GetKind(), obj.GetNamespace(), created.GetName())
		}
	}
}

// deleteObj attempts to DELETE the resource
func DeleteObj(dynClient dynamic.Interface, mapper meta.RESTMapper, obj *unstructured.Unstructured) (err error) {
	gvk := obj.GroupVersionKind()
	mapping, mapErr := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if mapErr != nil {
		log.Printf("Skipping doc due to unmapped GVK %v: %v\n", gvk, mapErr)
		return fmt.Errorf("skipping doc due to unmapped GVK %v: %w", gvk, mapErr)
	}

	var resourceIface dynamic.ResourceInterface
	// Only use Namespace(...) if the resource is namespaced
	if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
		ns := obj.GetNamespace()
		if ns == "" {
			ns = "default"
		}
		resourceIface = dynClient.Resource(mapping.Resource).Namespace(ns)
	} else {
		resourceIface = dynClient.Resource(mapping.Resource)
	}

	name := obj.GetName()
	if name == "" {
		log.Printf("Skipping doc because it has no metadata.name\n")
		err = fmt.Errorf("skipping doc because it has no metadata.name")
		return
	}

	err = resourceIface.Delete(context.TODO(), name, metav1.DeleteOptions{})
	if err != nil {
		log.Printf("Failed to delete %s/%s: %v\n", obj.GetNamespace(), name, err)
		err = fmt.Errorf("failed to delete %s/%s: %v", obj.GetNamespace(), name, err)
		return err
	} else {
		fmt.Printf("Deleted %s: %s/%s\n", obj.GetKind(), obj.GetNamespace(), name)
	}
	return nil
}
