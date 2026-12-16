// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

// func main() {
// 	// Load the kubeconfig file to create a client configuration.
// 	kubeconfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
// 		clientcmd.NewDefaultClientConfigLoadingRules(),
// 		&clientcmd.ConfigOverrides{},
// 	)

// 	// Build the client configuration.
// 	restConfig, err := kubeconfig.ClientConfig()
// 	if err != nil {
// 		fmt.Printf("Error creating REST config: %v\n", err)
// 		os.Exit(1)
// 	}

// 	// Create a dynamic client.
// 	dynClient, err := dynamic.NewForConfig(restConfig)
// 	if err != nil {
// 		fmt.Printf("Error creating dynamic client: %v\n", err)
// 		os.Exit(1)
// 	}

// 	// Define the GroupVersionResource for 'virtualclusters'.
// 	gvr := schema.GroupVersionResource{
// 		Group:    "tenancy.x-k8s.io", // Replace with the actual group of your CRD
// 		Version:  "v1alpha1",         // Replace with the actual version of your CRD
// 		Resource: "virtualclusters",
// 	}

// 	// List the 'virtualclusters' resources.
// 	uList, err := dynClient.Resource(gvr).List(context.TODO(), metav1.ListOptions{})
// 	if err != nil {
// 		fmt.Printf("Error listing virtualclusters: %v\n", err)
// 		os.Exit(1)
// 	}

// 	// Marshal the list to YAML.
// 	yamlBytes, err := yaml.Marshal(uList)
// 	if err != nil {
// 		fmt.Printf("Error marshaling to YAML: %v\n", err)
// 		os.Exit(1)
// 	}

// 	// Output the YAML.
// 	fmt.Println(string(yamlBytes))
// }

func main() {
	// Load the kubeconfig file to create a client configuration.
	kubeconfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{},
	)

	// Build the client configuration.
	restConfig, err := kubeconfig.ClientConfig()
	if err != nil {
		fmt.Printf("Error creating REST config: %v\n", err)
		os.Exit(1)
	}

	// Create a dynamic client.
	dynClient, err := dynamic.NewForConfig(restConfig)
	if err != nil {
		fmt.Printf("Error creating dynamic client: %v\n", err)
		os.Exit(1)
	}

	// Define the GroupVersionResource for 'virtualclusters'.
	gvr := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io", // Replace with the actual group of your CRD
		Version:  "v1alpha1",         // Replace with the actual version of your CRD
		Resource: "virtualclusters",
	}

	// List the 'virtualclusters' resources.
	uList, err := dynClient.Resource(gvr).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		fmt.Printf("Error listing virtualclusters: %v\n", err)
		os.Exit(1)
	}

	// Find specific information within the UnstructuredList.
	results := findResources(uList, "status", "clusterNamespace")
	if results != nil {
		fmt.Printf("Found Data: %v\n", results)
	} else {
		fmt.Println("No matching data found.")
	}

	// // Marshal the list to YAML.
	// yamlBytes, err := yaml.Marshal(uList)
	// if err != nil {
	// 	fmt.Printf("Error marshaling to YAML: %v\n", err)
	// 	os.Exit(1)
	// }

	// // Output the YAML.
	// fmt.Println(string(yamlBytes))

	if len(results) > 0 {
		fmt.Printf("Found Data: %v\n", results)
		// print out the golang type
		fmt.Printf("Type: %T\n", results[0])
		switch t := results[0].(type) {
		case map[string]interface{}:
			fmt.Printf("Map: %v\n", t)
			fmt.Printf("Map[clusterNamespace]: %v\n", t["clusterNamespace"])

			secretdata, err := findSecret(dynClient, t["clusterNamespace"].(string), "admin-kubeconfig")
			if err != nil {
				fmt.Printf("Error finding secret: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("Secret: %+v\n", secretdata)
			decodeddat, err := decodeSecret(secretdata)
			if err != nil {
				fmt.Printf("Error decoding secret: %v\n", err)
				os.Exit(1)
			}
			for k, v := range decodeddat {
				fmt.Printf("Key: %s, Value: %s\n", k, v)
			}
		case []interface{}:
			fmt.Printf("Slice: %v\n", t)
		default:
			fmt.Printf("Default: %v\n", t)
		}
	} else {
		fmt.Println("No matching data found.")
		os.Exit(1)
	}
}

func decodeSecret(data map[string]interface{}) (decoded map[string][]byte, err error) {
	decoded = make(map[string][]byte)
	// need the 'data' field
	if data["data"] != nil {
		// data should be a map
		if data["data"].(map[string]interface{}) != nil {
			// now go through the map and decode the data eack key / value pair use base64 decode
			for k, v := range data["data"].(map[string]interface{}) {
				// decode the data
				decoded[k], err = base64.StdEncoding.DecodeString(v.(string))
				if err != nil {
					return nil, fmt.Errorf("failed to decode secret: %v", err)
				}
			}
		}
	}
	return decoded, nil
}

// findSecret retrieves a secret from the Kubernetes cluster using the dynamic client.
func findSecret(dynClient dynamic.Interface, namespace, secretName string) (map[string]interface{}, error) {
	// Define the GroupVersionResource for secrets.
	secretGVR := schema.GroupVersionResource{
		Group:    "",        // Secrets are in the core API group
		Version:  "v1",      // API version
		Resource: "secrets", // Resource type
	}

	// Get the secret using the dynamic client.
	secret, err := dynClient.Resource(secretGVR).Namespace(namespace).Get(context.TODO(), secretName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to get secret: %v", err)
	}

	// Return the secret's data.
	return secret.Object, nil
}

// findResources traverses the nested fields in an UnstructuredList to find the specified path.
func findResources(uList *unstructured.UnstructuredList, keys ...string) []interface{} {
	var results []interface{}

	// Iterate through each item in the UnstructuredList.
	for _, item := range uList.Items {
		// Start searching from the root of the item's Object.
		value := findNestedField(item.Object, keys...)
		if value != nil {
			results = append(results, value)
		}
	}

	// Return all matching results found.
	return results
}

// findNestedField recursively navigates through nested maps and slices to find the specified path.
func findNestedField(data map[string]interface{}, keys ...string) interface{} {
	// Start at the root of the data structure.
	current := data

	// Traverse the keys to find the specified path.
	for _, key := range keys {
		// If the current level is a map, navigate to the next key.
		if next, exists := current[key]; exists {
			switch nextTyped := next.(type) {
			case map[string]interface{}:
				// Continue traversing the map.
				current = nextTyped
			default:
				// Reached the desired key, return the value.
				if len(keys) == 1 {
					fmt.Printf("found: %v\n", nextTyped)
					return nextTyped

				}
				current = map[string]interface{}{key: nextTyped}
			}
		} else {
			// Key not found, return nil.
			return nil
		}
	}
	fmt.Printf("returning: %v\n", current)
	return current
}

// // findResources traverses the nested maps and slices in the provided data
// // to find the specified fields based on the variadic keys.
// func findResources(data map[string]interface{}, keys ...string) interface{} {
// 	// Navigate through the keys one by one.
// 	current := interface{}(data)
// 	for _, key := range keys {
// 		switch curr := current.(type) {
// 		case map[string]interface{}:
// 			// If the current level is a map, check for the key.
// 			if val, exists := curr[key]; exists {
// 				current = val
// 			} else {
// 				return nil // Key not found, exit early.
// 			}
// 		case []interface{}:
// 			// If the current level is a slice, iterate over each item.
// 			for _, item := range curr {
// 				if itemMap, ok := item.(map[string]interface{}); ok {
// 					// Recursively call findResources for each map in the slice.
// 					if result := findResources(itemMap, keys...); result != nil {
// 						return result
// 					}
// 				}
// 			}
// 			return nil // Reached the end of the slice without finding the key.
// 		default:
// 			return nil // Reached an unexpected type.
// 		}
// 	}
// 	return current
// }

// func main() {
// 	// Define the path to the kubeconfig file
// 	kubeconfig := filepath.Join(homedir.HomeDir(), ".kube", "testapply-kmaster")

// 	// Build the configuration from the kubeconfig file
// 	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
// 	if err != nil {
// 		fmt.Printf("Error building kubeconfig: %v\n", err)
// 		os.Exit(1)
// 	}

// 	// Create the apiextensions clientset
// 	clientset, err := apiextensionsclient.NewForConfig(config)
// 	if err != nil {
// 		fmt.Printf("Error creating apiextensions clientset: %v\n", err)
// 		os.Exit(1)
// 	}

// 	// List CRDs with a context and timeout
// 	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
// 	defer cancel()

// 	crdList, err := clientset.ApiextensionsV1().CustomResourceDefinitions().List(ctx, metav1.ListOptions{})
// 	if err != nil {
// 		fmt.Printf("Error listing CRDs: %v\n", err)
// 		os.Exit(1)
// 	}

// 	// Filter CRDs containing "virtualclusters"
// 	found := false
// 	for _, crd := range crdList.Items {
// 		if strings.Contains(crd.Name, "virtualclusters") {
// 			fmt.Printf("Found CRD: %s\n", crd.Name)
// 			found = true

// 			// Check for the field status.clusterNamespace
// 			checkStatusClusterNamespace(crd)
// 		}
// 	}

// 	if !found {
// 		fmt.Println("No CRDs containing 'virtualclusters' found.")
// 	}
// }

// // checkStatusClusterNamespace looks for the field 'status.clusterNamespace' in the CRD status
// func checkStatusClusterNamespace(crd apiextensionsv1.CustomResourceDefinition) {
// 	// Check if status exists and clusterNamespace is present
// 	if crd.Status.StoredVersions != nil {
// 		// Attempt to locate `clusterNamespace` in the custom status fields
// 		for _, condition := range crd.Status.Conditions {
// 			// Check if the condition type might relate to `clusterNamespace` or look through details
// 			if strings.Contains(strings.ToLower(string(condition.Type)), "clusternamespace") {
// 				fmt.Printf("Found 'status.clusterNamespace' related info in condition: %s\n", condition.Message)
// 				return
// 			}
// 		}
// 		fmt.Println("'status.clusterNamespace' not explicitly found in the known CRD status fields.")
// 	} else {
// 		fmt.Println("No status fields present in the CRD.")
// 	}
// }
