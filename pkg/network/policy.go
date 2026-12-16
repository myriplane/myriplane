// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package network

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/myriplane/log"

	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// NetworkPolicyManager handles ClusterWideNetworkPolicy operations
type NetworkPolicyManager struct {
	k8sClient     kubernetes.Interface
	dynamicClient dynamic.Interface
	logger        *log.Sublogger
}

// ClusterWideNetworkPolicy represents a network policy for VirtualCluster isolation
type ClusterWideNetworkPolicy struct {
	Name        string
	Labels      map[string]string
	Annotations map[string]string
	VCNamespace string
	VCUID       string
	VCName      string
	TenantName  string
}

// NewNetworkPolicyManager creates a new network policy manager
func NewNetworkPolicyManager(k8sClient kubernetes.Interface, dynamicClient dynamic.Interface) *NetworkPolicyManager {
	return &NetworkPolicyManager{
		k8sClient:     k8sClient,
		dynamicClient: dynamicClient,
		logger:        log.GetSubLogger("network-policy"),
	}
}

// CreateNetworkPolicyFromVirtualCluster creates a network policy based on VirtualCluster information
func (m *NetworkPolicyManager) CreateNetworkPolicyFromVirtualCluster(vcName, vcNamespace, vcUID, cluster, tenantName string) (*ClusterWideNetworkPolicy, error) {
	// Generate a unique name for the network policy
	policyName := fmt.Sprintf("ccnp-vc-%s-%s", vcName, vcNamespace)

	// Create labels for the policy
	labels := map[string]string{
		"managed-by":               "myriagent",
		"virtualcluster.name":      vcName,
		"virtualcluster.namespace": vcNamespace,
		"virtualcluster.uid":       vcUID,
		"virtualcluster.cluster":   cluster,
		"myriagent.io/policy-type": "virtualcluster-isolation",
	}

	// Create annotations
	annotations := map[string]string{
		"myriagent.io/created-by":     "myriagent",
		"myriagent.io/created-at":     time.Now().Format(time.RFC3339),
		"myriagent.io/virtualcluster": fmt.Sprintf("%s/%s", vcNamespace, vcName),
		"myriagent.io/description":    fmt.Sprintf("Network policy for VirtualCluster %s isolation", vcName),
	}

	return &ClusterWideNetworkPolicy{
		Name:        policyName,
		Labels:      labels,
		Annotations: annotations,
		VCNamespace: vcNamespace,
		VCUID:       vcUID,
		VCName:      vcName,
		TenantName:  tenantName,
	}, nil
}

// DeployClusterWideNetworkPolicy deploys a ClusterWideNetworkPolicy for VirtualCluster isolation
func (m *NetworkPolicyManager) DeployClusterWideNetworkPolicy(policy *ClusterWideNetworkPolicy) error {
	tenantLabel := policy.TenantName
	if tenantLabel == "" {
		return fmt.Errorf("tenant label is empty")
	}
	m.logger.Infof("Deploying ClusterWideNetworkPolicy: %s for tenant: %s VC:%s", policy.Name, tenantLabel, policy.VCName)

	// Create the ClusterWideNetworkPolicy object
	networkPolicy := m.createClusterWideNetworkPolicyObject(policy)

	// Define the GroupVersionResource for ClusterWideNetworkPolicy
	networkPolicyGVR := schema.GroupVersionResource{
		Group:    "cilium.io",
		Version:  "v2",
		Resource: "ciliumclusterwidenetworkpolicies",
	}

	// Deploy the policy
	if m.dynamicClient != nil {
		_, err := m.dynamicClient.Resource(networkPolicyGVR).Create(context.Background(), networkPolicy, metav1.CreateOptions{})
		if err != nil {
			// Check if the error is due to the policy already existing
			if k8serrors.IsAlreadyExists(err) {
				m.logger.Infof("ClusterWideNetworkPolicy %s already exists, skipping creation", policy.Name)
				return nil
			}
			return fmt.Errorf("failed to deploy ClusterWideNetworkPolicy: %w", err)
		}
	} else {
		// Fallback: log that we can't deploy without dynamic client
		m.logger.Warnf("Dynamic client not available, cannot deploy ClusterWideNetworkPolicy: %s", policy.Name)
		return fmt.Errorf("dynamic client not available")
	}

	m.logger.Infof("Successfully deployed ClusterWideNetworkPolicy: %s", policy.Name)
	return nil
}

// ApplyRawYaml applies raw multi-document YAML to the cluster.
// Currently supports CiliumClusterwideNetworkPolicy (cluster-scoped) updates via dynamic client.
func (m *NetworkPolicyManager) ApplyRawYaml(yamlDoc string) error {
	if m.dynamicClient == nil {
		return fmt.Errorf("dynamic client not available")
	}

	// Split by document separator
	docs := strings.Split(yamlDoc, "\n---")
	for _, d := range docs {
		doc := strings.TrimSpace(d)
		if doc == "" {
			continue
		}
		// Convert YAML to JSON then into Unstructured
		jsonBytes, err := utilyaml.ToJSON([]byte(doc))
		if err != nil {
			return fmt.Errorf("failed to convert YAML to JSON: %w", err)
		}
		obj := &unstructured.Unstructured{}
		if err := obj.UnmarshalJSON(jsonBytes); err != nil {
			return fmt.Errorf("failed to unmarshal object: %w", err)
		}
		apiVersion := obj.GetAPIVersion()
		kind := obj.GetKind()
		name := obj.GetName()
		if apiVersion == "" || kind == "" || name == "" {
			return fmt.Errorf("invalid object, missing apiVersion/kind/metadata.name")
		}

		// Handle CiliumClusterwideNetworkPolicy
		if apiVersion == "cilium.io/v2" && (kind == "CiliumClusterwideNetworkPolicy" || kind == "CiliumClusterwideNetworkPolicies") {
			gvr := schema.GroupVersionResource{Group: "cilium.io", Version: "v2", Resource: "ciliumclusterwidenetworkpolicies"}
			// Try create, if exists then update
			if _, err := m.dynamicClient.Resource(gvr).Create(context.Background(), obj, metav1.CreateOptions{}); err != nil {
				if k8serrors.IsAlreadyExists(err) {
					// Fetch existing to get resourceVersion, then update
					existing, getErr := m.dynamicClient.Resource(gvr).Get(context.Background(), name, metav1.GetOptions{})
					if getErr != nil {
						return fmt.Errorf("failed to get existing CCNP %s: %w", name, getErr)
					}
					obj.SetResourceVersion(existing.GetResourceVersion())
					if _, updErr := m.dynamicClient.Resource(gvr).Update(context.Background(), obj, metav1.UpdateOptions{}); updErr != nil {
						return fmt.Errorf("failed to update CCNP %s: %w", name, updErr)
					}
					m.logger.Infof("Updated CCNP %s", name)
				} else {
					return fmt.Errorf("failed to apply CCNP %s: %w", name, err)
				}
			} else {
				m.logger.Infof("Created CCNP %s", name)
			}
			continue
		}

		// Unsupported kind - log and continue
		m.logger.Warnf("ApplyRawYaml: unsupported object kind %s apiVersion %s; skipping", kind, apiVersion)
	}

	return nil
}

// UpdateNetworkPolicyForVC updates (or creates) the CCNP for a given VC using the provided single YAML document.
// The policy name is constructed as "ccnp-vc-<vcName>-<vcNamespace>" (same as creator logic).
// If vcNamespace is empty, defaults to tunables.GetDefaultClusterNamespaceForVC().
// UpdateNetworkPolicyForVC updates/creates the CCNP for a VC. If vcName looks like a VC UUID, we will
// attempt to resolve a friendly name by leaving the policy name as derived from defaults, since name
// format is ccnp-vc-<vcName>-<vcNamespace> where namespace comes from tunables when empty.
// tenantName, if provided, is used to inject labels, but is optional.
func (m *NetworkPolicyManager) UpdateNetworkPolicyForVC(vcName, vcNamespace, tenantName, yamlDoc string, restrictTenantTraffic bool) error {
	if m.dynamicClient == nil {
		return fmt.Errorf("dynamic client not available")
	}
	if vcName == "" {
		return fmt.Errorf("vcName required")
	}
	if vcNamespace == "" {
		return fmt.Errorf("vcNamespace required")
	}
	policyName := fmt.Sprintf("ccnp-vc-%s-%s", vcName, vcNamespace)

	var obj *unstructured.Unstructured

	// Handle restrict-tenant-traffic flag
	if restrictTenantTraffic && yamlDoc == "" {
		// Create a hard deny policy using ingressDeny
		obj = m.createHardDenyNetworkPolicyObject(&ClusterWideNetworkPolicy{
			Name:        policyName,
			Labels:      map[string]string{},
			Annotations: map[string]string{},
			VCNamespace: vcNamespace,
			VCUID:       "",
			VCName:      vcName,
			TenantName:  tenantName,
		})

		m.logger.Infof("Created hard deny policy with restrict-tenant-traffic for VC %s", vcName)
	} else {
		if yamlDoc == "" {
			return fmt.Errorf("empty policy yaml")
		}

		// Parse single YAML
		jsonBytes, err := utilyaml.ToJSON([]byte(yamlDoc))
		if err != nil {
			return fmt.Errorf("failed to convert YAML to JSON: %w", err)
		}

		obj = &unstructured.Unstructured{}
		if err := obj.UnmarshalJSON(jsonBytes); err != nil {
			return fmt.Errorf("failed to unmarshal object: %w", err)
		}

		// Force correct identity for CCNP and metadata
		obj.SetAPIVersion("cilium.io/v2")
		obj.SetKind("CiliumClusterwideNetworkPolicy")
		obj.SetName(policyName)
	}

	// ensure cluster-scoped (no namespace set)
	ns := obj.GetNamespace()
	if ns != "" && ns != "default" {
		return fmt.Errorf("namespace must be empty or default")
	}
	obj.SetNamespace("")

	gvr := schema.GroupVersionResource{Group: "cilium.io", Version: "v2", Resource: "ciliumclusterwidenetworkpolicies"}
	if _, err := m.dynamicClient.Resource(gvr).Create(context.Background(), obj, metav1.CreateOptions{}); err != nil {
		if k8serrors.IsAlreadyExists(err) {
			existing, getErr := m.dynamicClient.Resource(gvr).Get(context.Background(), policyName, metav1.GetOptions{})
			if getErr != nil {
				return fmt.Errorf("failed to get existing CCNP %s: %w", policyName, getErr)
			}
			obj.SetResourceVersion(existing.GetResourceVersion())
			if _, updErr := m.dynamicClient.Resource(gvr).Update(context.Background(), obj, metav1.UpdateOptions{}); updErr != nil {
				return fmt.Errorf("failed to update CCNP %s: %w", policyName, updErr)
			}
			m.logger.Infof("Updated CCNP %s", policyName)
		} else {
			return fmt.Errorf("failed to apply CCNP %s: %w", policyName, err)
		}
	} else {
		m.logger.Infof("Created CCNP %s", policyName)
	}
	return nil
}

// DeleteClusterWideNetworkPolicy deletes a ClusterWideNetworkPolicy by name
func (m *NetworkPolicyManager) DeleteClusterWideNetworkPolicy(policyName string) error {
	m.logger.Infof("Deleting ClusterWideNetworkPolicy: %s", policyName)

	// Define the GroupVersionResource for ClusterWideNetworkPolicy
	networkPolicyGVR := schema.GroupVersionResource{
		Group:    "cilium.io",
		Version:  "v2",
		Resource: "ciliumclusterwidenetworkpolicies",
	}

	if m.dynamicClient != nil {
		err := m.dynamicClient.Resource(networkPolicyGVR).Delete(context.Background(), policyName, metav1.DeleteOptions{})
		if err != nil && !k8serrors.IsNotFound(err) {
			return fmt.Errorf("failed to delete ClusterWideNetworkPolicy %s: %w", policyName, err)
		}
	} else {
		return fmt.Errorf("dynamic client not available")
	}

	m.logger.Infof("Successfully deleted ClusterWideNetworkPolicy: %s", policyName)
	return nil
}

// GetClusterWideNetworkPolicy retrieves a ClusterWideNetworkPolicy by name
func (m *NetworkPolicyManager) GetClusterWideNetworkPolicy(policyName string) (*ClusterWideNetworkPolicy, error) {
	// Define the GroupVersionResource for ClusterWideNetworkPolicy
	networkPolicyGVR := schema.GroupVersionResource{
		Group:    "cilium.io",
		Version:  "v2",
		Resource: "ciliumclusterwidenetworkpolicies",
	}

	if m.dynamicClient == nil {
		return nil, fmt.Errorf("dynamic client not available")
	}

	obj, err := m.dynamicClient.Resource(networkPolicyGVR).Get(context.Background(), policyName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to get ClusterWideNetworkPolicy %s: %w", policyName, err)
	}

	// Convert to ClusterWideNetworkPolicy
	policy := &ClusterWideNetworkPolicy{
		Name:        obj.GetName(),
		Labels:      obj.GetLabels(),
		Annotations: obj.GetAnnotations(),
	}

	// Extract VirtualCluster information from labels
	if labels := obj.GetLabels(); labels != nil {
		policy.VCName = labels["virtualcluster.name"]
		policy.VCNamespace = labels["virtualcluster.namespace"]
		policy.VCUID = labels["virtualcluster.uid"]
	}

	return policy, nil
}

// ListClusterWideNetworkPolicies lists all ClusterWideNetworkPolicies managed by myriagent
func (m *NetworkPolicyManager) ListClusterWideNetworkPolicies() ([]*ClusterWideNetworkPolicy, error) {
	// Define the GroupVersionResource for ClusterWideNetworkPolicy
	networkPolicyGVR := schema.GroupVersionResource{
		Group:    "cilium.io",
		Version:  "v2",
		Resource: "ciliumclusterwidenetworkpolicies",
	}

	if m.dynamicClient == nil {
		return nil, fmt.Errorf("dynamic client not available")
	}

	// List with label selector to get only policies managed by myriagent
	listOptions := metav1.ListOptions{
		LabelSelector: "managed-by=myriagent",
	}

	list, err := m.dynamicClient.Resource(networkPolicyGVR).List(context.Background(), listOptions)
	if err != nil {
		return nil, fmt.Errorf("failed to list ClusterWideNetworkPolicies: %w", err)
	}

	var policies []*ClusterWideNetworkPolicy
	for _, item := range list.Items {
		policy := &ClusterWideNetworkPolicy{
			Name:        item.GetName(),
			Labels:      item.GetLabels(),
			Annotations: item.GetAnnotations(),
		}

		// Extract VirtualCluster information from labels
		if labels := item.GetLabels(); labels != nil {
			policy.VCName = labels["virtualcluster.name"]
			policy.VCNamespace = labels["virtualcluster.namespace"]
			policy.VCUID = labels["virtualcluster.uid"]
		}

		policies = append(policies, policy)
	}

	return policies, nil
}

// createClusterWideNetworkPolicyObject creates the unstructured object for ClusterWideNetworkPolicy
func (m *NetworkPolicyManager) createClusterWideNetworkPolicyObject(policy *ClusterWideNetworkPolicy) *unstructured.Unstructured {
	// Create the network policy specification based on the correct CiliumClusterwideNetworkPolicy format
	spec := map[string]interface{}{
		"description": fmt.Sprintf("Policy for %s network isolation", policy.VCName),
		"endpointSelector": map[string]interface{}{
			"matchLabels": map[string]interface{}{
				"tenancy.x-k8s.io/tenant": policy.TenantName,
				"tenancy.x-k8s.io/vcname": policy.VCName,
			},
		},
		"ingress": []map[string]interface{}{
			{
				"fromEndpoints": []map[string]interface{}{},
			},
		},

		// Commenting for now, will come up with accurate policies later
		// "egress": []map[string]interface{}{
		// 	{
		// 		"toEntities": []interface{}{"host"},
		// 	},
		// 	{
		// 		"toEndpoints": []map[string]interface{}{
		// 			{
		// 				"matchLabels": map[string]interface{}{
		// 					"tenancy.x-k8s.io/vcname": policy.VCName,
		// 				},
		// 			},
		// 		},
		// 	},
		// 	{
		// 		"toEndpoints": []map[string]interface{}{
		// 			{
		// 				"matchLabels": map[string]interface{}{
		// 					"k8s:io.kubernetes.pod.namespace": "kube-system",
		// 				},
		// 			},
		// 		},
		// 	},
		// 	{
		// 		"toFQDNs": []map[string]interface{}{
		// 			{
		// 				"matchPattern": "*.cluster.local",
		// 			},
		// 		},
		// 	},
		// 	{
		// 		"toServices": []map[string]interface{}{
		// 			{
		// 				"k8sService": map[string]interface{}{
		// 					"serviceName": "kubernetes",
		// 					"namespace":   "default",
		// 				},
		// 			},
		// 		},
		// 	},
		// },
	}

	// Create the unstructured object
	obj := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "cilium.io/v2",
			"kind":       "CiliumClusterwideNetworkPolicy",
			"metadata": map[string]interface{}{
				"name":        policy.Name,
				"labels":      policy.Labels,
				"annotations": policy.Annotations,
			},
			"spec": spec,
		},
	}

	return obj
}

// createHardDenyNetworkPolicyObject creates a hard deny network policy using ingressDeny
func (m *NetworkPolicyManager) createHardDenyNetworkPolicyObject(policy *ClusterWideNetworkPolicy) *unstructured.Unstructured {
	// Create the network policy specification with hard deny using ingressDeny
	spec := map[string]interface{}{
		"description": fmt.Sprintf("Policy for network isolation of %s", policy.VCName),
		"endpointSelector": map[string]interface{}{
			"matchLabels": map[string]interface{}{
				"tenancy.x-k8s.io/vcname": policy.VCName,
				"tenancy.x-k8s.io/tenant": policy.TenantName,
			},
		},
		"ingressDeny": []interface{}{
			map[string]interface{}{
				"fromEndpoints": []interface{}{
					map[string]interface{}{
						"matchExpressions": []interface{}{
							map[string]interface{}{
								"key":      "tenancy.x-k8s.io/vcname",
								"operator": "Exists",
							},
							map[string]interface{}{
								"key":      "tenancy.x-k8s.io/vcname",
								"operator": "NotIn",
								"values": []interface{}{
									policy.VCName,
								},
							},
						},
					},
				},
			},
		},
	}

	// Create labels for the policy
	labels := map[string]string{
		"managed-by":               "myriagent",
		"virtualcluster.name":      policy.VCName,
		"virtualcluster.namespace": policy.VCNamespace,
		"myriagent.io/policy-type": "virtualcluster-isolation",
	}
	if policy.VCUID != "" {
		labels["virtualcluster.uid"] = policy.VCUID
	}

	// Create annotations
	annotations := map[string]string{
		"myriagent.io/created-by":     "myriagent",
		"myriagent.io/created-at":     time.Now().Format(time.RFC3339),
		"myriagent.io/virtualcluster": fmt.Sprintf("%s/%s", policy.VCNamespace, policy.VCName),
		"myriagent.io/description":    "Network policy for VirtualCluster isolation with hard deny",
	}

	// Create the unstructured object
	obj := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "cilium.io/v2",
			"kind":       "CiliumClusterwideNetworkPolicy",
			"metadata": map[string]interface{}{
				"name":        policy.Name,
				"labels":      labels,
				"annotations": annotations,
			},
			"spec": spec,
		},
	}

	return obj
}
