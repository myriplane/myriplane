// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

// import (
// 	"bytes"
// 	"context"
// 	"encoding/json"
// 	"errors"
// 	"flag"
// 	"fmt"
// 	"io"
// // 	"net"
// 	"net/url"
// 	"os"
// 	"path/filepath"
// 	"time"

// 	"github.com/myriplane/log"
// 	v1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
// 	k8serrors "k8s.io/apimachinery/pkg/api/errors"
// 	"k8s.io/apimachinery/pkg/api/meta"
// 	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
// 	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
// 	"k8s.io/apimachinery/pkg/runtime"
// 	"k8s.io/apimachinery/pkg/runtime/schema"
// 	"k8s.io/apimachinery/pkg/types"
// 	"k8s.io/apimachinery/pkg/util/wait"
// 	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
// 	"k8s.io/client-go/discovery"
// 	"k8s.io/client-go/dynamic"
// 	"k8s.io/client-go/kubernetes"
// 	"k8s.io/client-go/rest"
// 	"k8s.io/client-go/restmapper"
// 	"k8s.io/client-go/tools/clientcmd"
// )

// package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"log"

	apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apiextensionsclientset "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/client-go/tools/clientcmd"
)

type ResourceObjects struct {
	CRDs      []unstructured.Unstructured
	OtherObjs []unstructured.Unstructured
}

func main() {
	filename := flag.String("f", "", "YAML file to apply")
	//	verbose := flag.Bool("v", false, "Enable verbose logging")
	flag.Parse()

	if *filename == "" {
		log.Printf("Please provide a YAML file with -f option.")
		os.Exit(1)
	}

	dynamicClient, kubeClient, config, err := getClients()
	if err != nil {
		log.Printf("Error creating Kubernetes clients: %v", err)
		os.Exit(1)
	}

	mapper, err := getRESTMapper(config)
	if err != nil {
		log.Printf("Error creating REST mapper: %v", err)
		os.Exit(1)
	}

	resources, err := readYamlFile(*filename)
	if err != nil {
		log.Printf("Error reading YAML file: %v", err)
		os.Exit(1)
	}

	// Apply CRDs first
	for _, obj := range resources.CRDs {
		log.Printf("Applying CRD %s/%s", obj.GetKind(), obj.GetName())
		err = applyResourceWithRetry(dynamicClient, mapper, obj)
		if err != nil {
			log.Printf("Failed to apply CRD %s/%s: %v", obj.GetKind(), obj.GetName(), err)
			os.Exit(1)
		} else {
			log.Printf("Applied CRD %s/%s successfully", obj.GetKind(), obj.GetName())
		}
	}

	// Wait for CRDs to be established
	if len(resources.CRDs) > 0 {
		log.Printf("Waiting for CRDs to be established...")
		err = waitForCRDs(kubeClient, resources.CRDs)
		if err != nil {
			log.Printf("Error waiting for CRDs to be established: %v", err)
			os.Exit(1)
		}
		log.Printf("CRDs are established.")
	}

	// Apply other resources
	for _, obj := range resources.OtherObjs {
		// Check if CRD exists for custom resources
		if err := ensureCRDExists(kubeClient, obj); err != nil {
			log.Printf("CRD not found for custom resource %s/%s: %v", obj.GetKind(), obj.GetName(), err)
			os.Exit(1)
		}

		log.Printf("Applying %s/%s", obj.GetKind(), obj.GetName())
		err = applyResourceWithRetry(dynamicClient, mapper, obj)
		if err != nil {
			log.Printf("Failed to apply resource %s/%s: %v", obj.GetKind(), obj.GetName(), err)
			os.Exit(1)
		} else {
			log.Printf("Applied %s/%s successfully", obj.GetKind(), obj.GetName())
		}
	}
}

// getClients creates Kubernetes clients
func getClients() (dynamic.Interface, *kubernetes.Clientset, *rest.Config, error) {
	kubeconfig := filepath.Join(
		os.Getenv("HOME"), ".kube", "config",
	)
	if os.Getenv("KUBECONFIG") != "" {
		kubeconfig = os.Getenv("KUBECONFIG")
	}
	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to build kubeconfig: %w", err)
	}
	dynamicClient, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to create dynamic client: %w", err)
	}
	kubeClient, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to create kube client: %w", err)
	}
	return dynamicClient, kubeClient, config, nil
}

// getRESTMapper retrieves a RESTMapper to map GroupVersionKinds to Resources
func getRESTMapper(config *rest.Config) (meta.RESTMapper, error) {
	dc, err := discovery.NewDiscoveryClientForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create discovery client: %w", err)
	}
	groupResources, err := restmapper.GetAPIGroupResources(dc)
	if err != nil {
		return nil, fmt.Errorf("failed to get API group resources: %w", err)
	}
	return restmapper.NewDiscoveryRESTMapper(groupResources), nil
}

// readYamlFile reads and parses a YAML file into CRDs and other resources
func readYamlFile(filename string) (*ResourceObjects, error) {
	fileData, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", filename, err)
	}

	decoder := utilyaml.NewYAMLOrJSONDecoder(bytes.NewReader(fileData), 1024)
	resources := &ResourceObjects{}

	for {
		var rawObj runtime.RawExtension
		if err := decoder.Decode(&rawObj); err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("failed to decode YAML: %w", err)
		}

		if len(rawObj.Raw) == 0 {
			continue
		}

		obj := &unstructured.Unstructured{}
		_, _, err := unstructured.UnstructuredJSONScheme.Decode(rawObj.Raw, nil, obj)
		if err != nil {
			return nil, fmt.Errorf("failed to decode raw object: %w", err)
		}

		// Separate CRDs from other resources
		if isCRD(obj) {
			resources.CRDs = append(resources.CRDs, *obj)
		} else {
			resources.OtherObjs = append(resources.OtherObjs, *obj)
		}
	}
	return resources, nil
}

// isCRD checks if the object is a CustomResourceDefinition
func isCRD(obj *unstructured.Unstructured) bool {
	gvk := obj.GroupVersionKind()
	return gvk.Group == "apiextensions.k8s.io" && gvk.Kind == "CustomResourceDefinition"
}

// applyResourceWithRetry applies a Kubernetes resource with retries on transient errors
func applyResourceWithRetry(dynamicClient dynamic.Interface, mapper meta.RESTMapper, obj unstructured.Unstructured) error {
	backoff := wait.Backoff{
		Duration: 1 * time.Second,
		Factor:   2.0,
		Jitter:   0.1,
		Steps:    5,
	}

	return retryOnConflictOrTooManyRequests(backoff, func() error {
		return applyResource(dynamicClient, mapper, obj)
	})
}

// applyResource applies a single Kubernetes resource to the cluster
func applyResource(dynamicClient dynamic.Interface, mapper meta.RESTMapper, obj unstructured.Unstructured) error {
	gvk := obj.GroupVersionKind()

	mapping, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return fmt.Errorf("failed to get REST mapping: %w", err)
	}

	var dr dynamic.ResourceInterface
	if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
		if obj.GetNamespace() == "" {
			obj.SetNamespace("default")
		}
		dr = dynamicClient.Resource(mapping.Resource).Namespace(obj.GetNamespace())
	} else {
		dr = dynamicClient.Resource(mapping.Resource)
	}

	data, err := json.Marshal(obj.Object)
	if err != nil {
		return fmt.Errorf("failed to marshal object: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Apply the resource using server-side apply
	_, err = dr.Patch(ctx, obj.GetName(), types.ApplyPatchType, data, metav1.PatchOptions{
		FieldManager: "go-client",
	})

	if err != nil {
		if k8serrors.IsConflict(err) {
			return fmt.Errorf("conflict error: %w", err)
		} else if k8serrors.IsTooManyRequests(err) || isTimeoutError(err) {
			return fmt.Errorf("transient error: %w", err)
		} else if k8serrors.IsInvalid(err) {
			return fmt.Errorf("invalid resource: %w", err)
		} else if k8serrors.IsNotFound(err) {
			return fmt.Errorf("resource not found: %w", err)
		} else {
			return fmt.Errorf("failed to apply resource: %w", err)
		}
	}

	return nil
}

// ensureCRDExists checks if the CRD for a custom resource exists
func ensureCRDExists(kubeClient *kubernetes.Clientset, obj unstructured.Unstructured) error {
	gvk := obj.GroupVersionKind()
	if isBuiltInResource(gvk) {
		// Built-in resources are always available
		return nil
	}

	apiGroup := gvk.Group
	apiVersion := gvk.Version
	resource := gvk.Kind

	apiResourceList, err := kubeClient.Discovery().ServerResourcesForGroupVersion(apiGroup + "/" + apiVersion)
	if err != nil {
		if k8serrors.IsNotFound(err) {
			return fmt.Errorf("CRD not found for group %s, version %s", apiGroup, apiVersion)
		}
		return fmt.Errorf("failed to get API resources: %w", err)
	}

	for _, apiResource := range apiResourceList.APIResources {
		if apiResource.Kind == resource {
			return nil
		}
	}

	return fmt.Errorf("CRD not found for kind %s in group %s, version %s", resource, apiGroup, apiVersion)
}

// isBuiltInResource checks if the resource is a built-in Kubernetes resource
func isBuiltInResource(gvk schema.GroupVersionKind) bool {
	// Empty group indicates core API group (e.g., pods, services)
	return gvk.Group == ""
}

// waitForCRDs waits until all CRDs are established
func waitForCRDs(kubeClient *kubernetes.Clientset, crds []unstructured.Unstructured) error {
	apiExtensionsClient, err := getAPIExtensionsClient()
	if err != nil {
		return fmt.Errorf("failed to create API extensions client: %w", err)
	}

	for _, crd := range crds {
		name := crd.GetName()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err = wait.PollUntilContextTimeout(ctx, 2*time.Second, 60*time.Second, true, func(ctx context.Context) (bool, error) {
			res, err := apiExtensionsClient.ApiextensionsV1().CustomResourceDefinitions().Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return false, err
			}
			for _, cond := range res.Status.Conditions {
				if cond.Type == apiextensions.Established && cond.Status == apiextensions.ConditionTrue {
					return true, nil
				}
				if cond.Type == apiextensions.NamesAccepted && cond.Status == apiextensions.ConditionFalse {
					return false, fmt.Errorf("CRD name conflict: %s", cond.Reason)
				}
			}
			return false, nil
		})
		if err != nil {
			return fmt.Errorf("CRD %s not established: %w", name, err)
		}
	}
	return nil
}

// getAPIExtensionsClient creates a client for the apiextensions.k8s.io API group
func getAPIExtensionsClient() (*apiextensionsclientset.Clientset, error) {
	kubeconfig := filepath.Join(
		os.Getenv("HOME"), ".kube", "config",
	)
	if os.Getenv("KUBECONFIG") != "" {
		kubeconfig = os.Getenv("KUBECONFIG")
	}
	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return nil, fmt.Errorf("failed to build kubeconfig: %w", err)
	}
	return apiextensionsclientset.NewForConfig(config)
}

// retryOnConflictOrTooManyRequests retries the function on specific errors
func retryOnConflictOrTooManyRequests(backoff wait.Backoff, fn func() error) error {
	return wait.ExponentialBackoff(backoff, func() (bool, error) {
		err := fn()
		if err == nil {
			return true, nil
		}
		if errors.Is(err, context.DeadlineExceeded) {
			// Do not retry on context deadline exceeded
			return false, err
		}
		if isRetryableError(err) {
			log.Printf("Transient error occurred, retrying: %v", err)
			return false, nil
		}
		return false, err
	})
}

// isRetryableError checks if an error is transient and should be retried
func isRetryableError(err error) bool {
	if k8serrors.IsConflict(err) || k8serrors.IsTooManyRequests(err) || isTimeoutError(err) {
		return true
	}
	return false
}

// isTimeoutError checks if an error is a timeout error
func isTimeoutError(err error) bool {
	if urlError, ok := err.(*url.Error); ok {
		if errors.Is(urlError.Err, context.DeadlineExceeded) {
			return true
		}
	}
	if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		return true
	}
	return false
}
