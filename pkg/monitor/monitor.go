// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package monitor

import (
	"context"
	"fmt"
	"sync"
	"time"

	loglib "github.com/myriplane/log"
	"github.com/myriplane/pkg/network"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// VirtualClusterMonitor watches for VirtualCluster creation and manages network policies
type VirtualClusterMonitor struct {
	dynamicClient dynamic.Interface
	k8sClient     kubernetes.Interface
	log           *loglib.TaggedLogger
	stopChan      chan struct{}

	// Track VirtualClusters being processed to avoid duplicates
	processingVCMutex sync.RWMutex
	processingVCs     map[string]bool

	// Component health check configuration
	componentCheckConfig ComponentCheckConfig
}

// ComponentCheckConfig holds configuration for component health checking
type ComponentCheckConfig struct {
	MaxRetries    int           // Maximum number of retries
	InitialDelay  time.Duration // Initial delay before first retry
	MaxDelay      time.Duration // Maximum delay between retries
	BackoffFactor float64       // Exponential backoff factor
	CheckInterval time.Duration // Interval between health checks
}

// VirtualClusterInfo contains information about a VirtualCluster
type VirtualClusterInfo struct {
	Name            string
	Namespace       string
	UID             string
	VCName          string
	VCNamespace     string
	VCUID           string
	Cluster         string
	Status          string
	ComponentsReady bool
	TenantName      string
}

// NewVirtualClusterMonitor creates a new VirtualCluster monitor
func NewVirtualClusterMonitor(dynamicClient dynamic.Interface, k8sClient kubernetes.Interface) *VirtualClusterMonitor {
	return &VirtualClusterMonitor{
		dynamicClient: dynamicClient,
		k8sClient:     k8sClient,
		log:           loglib.GetTaggedLogger("vc-monitor", "vc"),
		stopChan:      make(chan struct{}),
		processingVCs: make(map[string]bool),
		componentCheckConfig: ComponentCheckConfig{
			MaxRetries:    3,
			InitialDelay:  5 * time.Second,
			MaxDelay:      5 * time.Minute,
			BackoffFactor: 2.0,
			CheckInterval: 30 * time.Second,
		},
	}
}

// Start begins monitoring VirtualClusters
func (m *VirtualClusterMonitor) Start(ctx context.Context) error {
	m.log.Infof("Starting VirtualCluster monitor")

	// Define the GroupVersionResource for VirtualCluster
	virtualClusterGVR := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io",
		Version:  "v1alpha1",
		Resource: "virtualclusters",
	}

	m.log.Infof("Using GVR: Group=%s, Version=%s, Resource=%s",
		virtualClusterGVR.Group, virtualClusterGVR.Version, virtualClusterGVR.Resource)

	// First, try to list VirtualClusters to verify access
	m.log.Infof("Verifying access to VirtualCluster resources...")
	vcList, err := m.dynamicClient.Resource(virtualClusterGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		m.log.Errorf("Failed to list VirtualClusters: %v", err)
		m.log.Errorf("This might be due to RBAC permissions or the CRD not being properly installed")
		return fmt.Errorf("failed to access VirtualCluster resources: %w", err)
	}
	m.log.Infof("Successfully verified access to VirtualCluster resources, found %d VirtualClusters", len(vcList.Items))

	// Try different approaches to watch VirtualClusters
	var watcher watch.Interface

	// Approach 1: Try watching all namespaces first
	m.log.Infof("Attempting to watch VirtualClusters across all namespaces...")
	watcher, err = m.dynamicClient.Resource(virtualClusterGVR).Watch(ctx, metav1.ListOptions{})
	if err != nil {
		m.log.Warnf("Failed to watch VirtualClusters across all namespaces: %v", err)
		m.log.Warnf("Error details: %T - %s", err, err.Error())

		// Approach 2: Try watching in default namespace
		m.log.Infof("Attempting to watch VirtualClusters in default namespace...")
		watcher, err = m.dynamicClient.Resource(virtualClusterGVR).Namespace("default").Watch(ctx, metav1.ListOptions{})
		if err != nil {
			m.log.Errorf("Failed to watch VirtualClusters in default namespace: %v", err)
			m.log.Errorf("Error details: %T - %s", err, err.Error())
			return fmt.Errorf("failed to watch VirtualClusters: %w", err)
		}
		m.log.Infof("Successfully started watching VirtualClusters in default namespace")
	} else {
		m.log.Infof("Successfully started watching VirtualClusters across all namespaces")
	}

	defer watcher.Stop()

	m.log.Infof("VirtualCluster watcher started successfully")

	for {
		select {
		case <-ctx.Done():
			m.log.Infof("VirtualCluster monitor stopped")
			return nil
		case <-m.stopChan:
			m.log.Infof("VirtualCluster monitor stopped")
			return nil
		case event := <-watcher.ResultChan():
			switch event.Type {
			case watch.Added, watch.Modified:
				// Check if the object is being deleted
				obj := event.Object.(*unstructured.Unstructured)
				if obj.GetDeletionTimestamp() != nil {
					m.log.Infof("VirtualCluster %s/%s is being deleted (deletionTimestamp: %v), skipping deployment",
						obj.GetNamespace(), obj.GetName(), obj.GetDeletionTimestamp())
					continue
				}

				vc, err := m.extractVirtualClusterInfo(obj)
				if err != nil {
					m.log.Errorf("Failed to extract VirtualCluster info: %v", err)
					continue
				}

				m.log.Debugf("VirtualCluster event: %s - %s/%s (Status: %s)",
					event.Type, vc.Namespace, vc.Name, vc.Status)

				// Check if VirtualCluster is ready
				if m.isVirtualClusterReady(vc) {
					// Process VirtualCluster in a goroutine to handle multiple concurrent creations
					go m.processVirtualCluster(vc)
				}
			case watch.Deleted:
				// For deletions, we only need basic metadata to identify the network policy
				vc, err := m.extractVirtualClusterInfo(event.Object.(*unstructured.Unstructured))
				if err != nil {
					m.log.Errorf("Failed to extract VirtualCluster info for deletion: %v", err)
					continue
				}

				m.log.Infof("VirtualCluster deletion detected: %s/%s", vc.Namespace, vc.Name)

				go m.handleVirtualClusterDeletion(vc)
			}
		}
	}
}

// Stop stops the VirtualCluster monitor
func (m *VirtualClusterMonitor) Stop() {
	close(m.stopChan)
}

// processVirtualCluster handles a single VirtualCluster with proper concurrency control
func (m *VirtualClusterMonitor) processVirtualCluster(vc *VirtualClusterInfo) {
	vcKey := fmt.Sprintf("%s/%s", vc.Namespace, vc.Name)

	// Check if already processing this VirtualCluster
	m.processingVCMutex.Lock()
	if m.processingVCs[vcKey] {
		m.processingVCMutex.Unlock()
		m.log.Debugf("Already processing VirtualCluster %s, skipping", vcKey)
		return
	}
	m.processingVCs[vcKey] = true
	m.processingVCMutex.Unlock()

	// Ensure cleanup on exit
	defer func() {
		m.processingVCMutex.Lock()
		delete(m.processingVCs, vcKey)
		m.processingVCMutex.Unlock()
	}()

	m.log.Infof("Processing VirtualCluster %s/%s", vc.Namespace, vc.Name)

	// Wait for components to be ready with exponential backoff
	if m.waitForComponentsReady(vc) {
		m.log.Infof("All components ready for VirtualCluster %s/%s, deploying network policy",
			vc.Namespace, vc.Name)

		// Deploy ClusterWideNetworkPolicy
		if err := m.deployNetworkPolicy(vc); err != nil {
			m.log.Errorf("Failed to deploy network policy for VirtualCluster %s/%s: %v",
				vc.Namespace, vc.Name, err)
		} else {
			m.log.Infof("Successfully deployed network policy for VirtualCluster %s/%s",
				vc.Namespace, vc.Name)
		}
	} else {
		m.log.Errorf("Components not ready for VirtualCluster %s/%s after maximum retries",
			vc.Namespace, vc.Name)
	}
}

// waitForComponentsReady waits for components to be ready with exponential backoff
func (m *VirtualClusterMonitor) waitForComponentsReady(vc *VirtualClusterInfo) bool {
	delay := m.componentCheckConfig.InitialDelay

	for attempt := 0; attempt <= m.componentCheckConfig.MaxRetries; attempt++ {
		m.log.Debugf("Checking components for VirtualCluster %s/%s (attempt %d/%d)",
			vc.Namespace, vc.Name, attempt+1, m.componentCheckConfig.MaxRetries+1)

		if m.checkComponentsReady(vc) {
			m.log.Infof("Components ready for VirtualCluster %s/%s after %d attempts",
				vc.Namespace, vc.Name, attempt+1)
			return true
		}

		if attempt < m.componentCheckConfig.MaxRetries {
			m.log.Debugf("Components not ready for VirtualCluster %s/%s, retrying in %v",
				vc.Namespace, vc.Name, delay)
			time.Sleep(delay)

			// Calculate next delay with exponential backoff
			delay = time.Duration(float64(delay) * m.componentCheckConfig.BackoffFactor)
			if delay > m.componentCheckConfig.MaxDelay {
				delay = m.componentCheckConfig.MaxDelay
			}
		}
	}

	return false
}

// extractVirtualClusterInfo extracts VirtualCluster information from an unstructured object
func (m *VirtualClusterMonitor) extractVirtualClusterInfo(obj *unstructured.Unstructured) (*VirtualClusterInfo, error) {
	// Extract basic metadata
	name := obj.GetName()
	namespace := obj.GetNamespace()
	uid := string(obj.GetUID())
	jsonBytes, _ := obj.MarshalJSON()
	m.log.Infof("Extracted VirtualCluster info: %s/%s (UID: %s)\n%v", namespace, name, uid, string(jsonBytes))
	// Extract status

	status, _, _ := unstructured.NestedString(obj.Object, "status", "phase")
	if status == "" {
		status = "Unknown"
	}

	var clusterNameSpace string
	if statusObj, ok := obj.Object["status"].(map[string]interface{}); ok {
		if clusterNS, ok := statusObj["clusterNamespace"].(string); ok {
			clusterNameSpace = clusterNS
		}
	}

	var vcName, vcUID string
	if metadataObj, ok := obj.Object["metadata"].(map[string]interface{}); ok {
		if name, ok := metadataObj["name"].(string); ok {
			vcName = name
		}
		if uid, ok := metadataObj["uid"].(string); ok {
			vcUID = uid
		}
	}

	// Extract tenantName from spec
	tenantName, _, _ := unstructured.NestedString(obj.Object, "spec", "tenantName")

	m.log.Infof("Cluster namespace: %s", clusterNameSpace)
	m.log.Infof("VC Name: %s, VC Namespace: %s, VC UID: %s", vcName, namespace, vcUID)

	// Check if we have the required clusterNamespace
	if clusterNameSpace == "" {
		m.log.Debugf("VirtualCluster %s/%s does not have clusterNamespace yet, skipping", namespace, name)
		return nil, fmt.Errorf("VirtualCluster does not have clusterNamespace yet")
	}

	return &VirtualClusterInfo{
		Name:        name,
		Namespace:   namespace,
		UID:         uid,
		VCName:      vcName,
		VCNamespace: clusterNameSpace,
		VCUID:       vcUID,
		Status:      status,
		TenantName:  tenantName,
	}, nil
}

// isVirtualClusterReady checks if a VirtualCluster is in a ready state
func (m *VirtualClusterMonitor) isVirtualClusterReady(vc *VirtualClusterInfo) bool {
	// Check if VirtualCluster status indicates it's ready
	// Based on the logs, VirtualClusters can have status like "TenantControlPlaneRunning"
	return vc.Status == "Ready" || vc.Status == "Running" || vc.Status == "TenantControlPlaneRunning"
}

// checkComponentsReady verifies that all required components are running
func (m *VirtualClusterMonitor) checkComponentsReady(vc *VirtualClusterInfo) bool {
	// Check for required components in the VirtualCluster namespace
	// Based on the cluster version spec, all components are StatefulSets
	components := []string{"apiserver", "etcd", "controller-manager"}

	for _, component := range components {
		// Check if the component StatefulSet exists and is ready
		sts, err := m.k8sClient.AppsV1().StatefulSets(vc.VCNamespace).Get(
			context.Background(), component, metav1.GetOptions{})

		if err != nil {
			m.log.Debugf("StatefulSet %s not found in namespace %s: %v", component, vc.Namespace, err)
			return false
		}

		// Check if StatefulSet is ready
		if sts.Status.ReadyReplicas == 0 ||
			sts.Status.ReadyReplicas < *sts.Spec.Replicas {
			m.log.Debugf("StatefulSet %s not ready in namespace %s (Ready: %d/%d)",
				component, vc.Namespace, sts.Status.ReadyReplicas, *sts.Spec.Replicas)
			return false
		}

		// Additional check: verify the pod is actually running
		pods, err := m.k8sClient.CoreV1().Pods(vc.VCNamespace).List(context.Background(), metav1.ListOptions{
			LabelSelector: fmt.Sprintf("component-name=%s", component),
		})
		if err != nil {
			m.log.Debugf("Failed to list pods for %s in namespace %s: %v", component, vc.Namespace, err)
			return false
		}

		// Check if any pod is running
		podRunning := false
		for _, pod := range pods.Items {
			if pod.Status.Phase == "Running" {
				podRunning = true
				break
			}
		}

		if !podRunning {
			m.log.Debugf("No running pods found for %s in namespace %s", component, vc.Namespace)
			return false
		}
	}

	return true
}

// deployNetworkPolicy deploys a ClusterWideNetworkPolicy for the VirtualCluster
func (m *VirtualClusterMonitor) deployNetworkPolicy(vc *VirtualClusterInfo) error {
	m.log.Infof("Deploying network policy for VirtualCluster %s/%s", vc.Namespace, vc.Name)

	// Create network policy manager
	networkMgr := network.NewNetworkPolicyManager(m.k8sClient, m.dynamicClient)

	// Create network policy based on VirtualCluster annotations
	policy, err := networkMgr.CreateNetworkPolicyFromVirtualCluster(
		vc.VCName,
		vc.VCNamespace,
		vc.VCUID,
		vc.Cluster,
		vc.TenantName,
	)
	if err != nil {
		return fmt.Errorf("failed to create network policy: %w", err)
	}

	// Inject tenant name from VC spec into the policy
	policy.TenantName = vc.TenantName

	// Deploy the network policy
	if err := networkMgr.DeployClusterWideNetworkPolicy(policy); err != nil {
		return fmt.Errorf("failed to deploy network policy: %w", err)
	}

	m.log.Infof("Successfully deployed network policy: %s for tenant: %s VC:%s", policy.Name, policy.TenantName, policy.VCName)
	return nil
}

// TestVirtualClusterAccess tests if the monitor can access VirtualCluster resources
func (m *VirtualClusterMonitor) TestVirtualClusterAccess(ctx context.Context) error {
	m.log.Infof("Testing VirtualCluster resource access...")

	// Define the GroupVersionResource for VirtualCluster
	virtualClusterGVR := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io",
		Version:  "v1alpha1",
		Resource: "virtualclusters",
	}

	m.log.Infof("Testing GVR: Group=%s, Version=%s, Resource=%s",
		virtualClusterGVR.Group, virtualClusterGVR.Version, virtualClusterGVR.Resource)

	// Test 1: Try to list VirtualClusters
	m.log.Infof("Test 1: Listing VirtualClusters...")
	vcList, err := m.dynamicClient.Resource(virtualClusterGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		m.log.Errorf("❌ Failed to list VirtualClusters: %v", err)
		return fmt.Errorf("failed to list VirtualClusters: %w", err)
	}
	m.log.Infof("✅ Successfully listed VirtualClusters, found %d items", len(vcList.Items))

	// Test 2: Try to list VirtualClusters in default namespace
	m.log.Infof("Test 2: Listing VirtualClusters in default namespace...")
	vcListDefault, err := m.dynamicClient.Resource(virtualClusterGVR).Namespace("default").List(ctx, metav1.ListOptions{})
	if err != nil {
		m.log.Errorf("❌ Failed to list VirtualClusters in default namespace: %v", err)
		return fmt.Errorf("failed to list VirtualClusters in default namespace: %w", err)
	}
	m.log.Infof("✅ Successfully listed VirtualClusters in default namespace, found %d items", len(vcListDefault.Items))

	// Test 3: Try to watch VirtualClusters (all namespaces)
	m.log.Infof("Test 3: Testing watch VirtualClusters across all namespaces...")
	watcher, err := m.dynamicClient.Resource(virtualClusterGVR).Watch(ctx, metav1.ListOptions{})
	if err != nil {
		m.log.Errorf("❌ Failed to watch VirtualClusters across all namespaces: %v", err)
		m.log.Errorf("Error type: %T, Error: %s", err, err.Error())
	} else {
		m.log.Infof("✅ Successfully started watching VirtualClusters across all namespaces")
		watcher.Stop()
	}

	// Test 4: Try to watch VirtualClusters in default namespace
	m.log.Infof("Test 4: Testing watch VirtualClusters in default namespace...")
	watcherDefault, err := m.dynamicClient.Resource(virtualClusterGVR).Namespace("default").Watch(ctx, metav1.ListOptions{})
	if err != nil {
		m.log.Errorf("❌ Failed to watch VirtualClusters in default namespace: %v", err)
		m.log.Errorf("Error type: %T, Error: %s", err, err.Error())
		return fmt.Errorf("failed to watch VirtualClusters in default namespace: %w", err)
	} else {
		m.log.Infof("✅ Successfully started watching VirtualClusters in default namespace")
		watcherDefault.Stop()
	}

	m.log.Infof("✅ All VirtualCluster access tests passed!")
	return nil
}

// CheckRBACPermissions checks if the current service account has proper RBAC permissions
func (m *VirtualClusterMonitor) CheckRBACPermissions(ctx context.Context) error {
	m.log.Infof("Checking RBAC permissions for VirtualCluster resources...")

	// Check if we can access the API server
	_, err := m.k8sClient.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		m.log.Errorf("❌ Failed to access Kubernetes API: %v", err)
		return fmt.Errorf("failed to access Kubernetes API: %w", err)
	}
	m.log.Infof("✅ Successfully accessed Kubernetes API")

	// Check if we can access the tenancy.x-k8s.io API group
	_, err = m.k8sClient.Discovery().ServerResourcesForGroupVersion("tenancy.x-k8s.io/v1alpha1")
	if err != nil {
		m.log.Errorf("❌ Failed to access tenancy.x-k8s.io/v1alpha1 API group: %v", err)
		m.log.Errorf("This might indicate the CRD is not properly installed or accessible")
	} else {
		m.log.Infof("✅ Successfully accessed tenancy.x-k8s.io/v1alpha1 API group")
	}

	return nil
}

func (m *VirtualClusterMonitor) handleVirtualClusterDeletion(vc *VirtualClusterInfo) {
	vcKey := fmt.Sprintf("%s/%s", vc.Namespace, vc.Name)

	// Check if we're already processing this VirtualCluster for deletion
	m.processingVCMutex.Lock()
	if m.processingVCs[vcKey] {
		m.processingVCMutex.Unlock()
		m.log.Debugf("Already processing VirtualCluster deletion %s, skipping", vcKey)
		return
	}
	m.processingVCs[vcKey] = true
	m.processingVCMutex.Unlock()

	// Ensure cleanup on exit
	defer func() {
		m.processingVCMutex.Lock()
		delete(m.processingVCs, vcKey)
		m.processingVCMutex.Unlock()
	}()

	m.log.Infof("Processing VirtualCluster deletion %s/%s", vc.Namespace, vc.Name)

	// Delete the associated network policy
	if err := m.deleteNetworkPolicy(vc); err != nil {
		m.log.Errorf("Failed to delete network policy for VirtualCluster %s/%s: %v",
			vc.Namespace, vc.Name, err)
	} else {
		m.log.Infof("Successfully deleted network policy for VirtualCluster %s/%s",
			vc.Namespace, vc.Name)
	}
}

func (m *VirtualClusterMonitor) deleteNetworkPolicy(vc *VirtualClusterInfo) error {
	m.log.Infof("Deleting network policy for VirtualCluster %s/%s", vc.Namespace, vc.Name)

	networkMgr := network.NewNetworkPolicyManager(m.k8sClient, m.dynamicClient)
	policyName := fmt.Sprintf("ccnp-vc-%s-%s", vc.VCName, vc.VCNamespace)

	if err := networkMgr.DeleteClusterWideNetworkPolicy(policyName); err != nil {
		return fmt.Errorf("failed to delete network policy: %w", err)
	}

	m.log.Infof("Successfully deleted network policy: %s for VirtualCluster: %s", policyName, vc.VCName)
	return nil
}

// CleanupOrphanedNetworkPolicies cleans up network policies that no longer have corresponding VirtualClusters
func (m *VirtualClusterMonitor) CleanupOrphanedNetworkPolicies(ctx context.Context) error {
	m.log.Infof("Starting cleanup of orphaned network policies...")

	networkMgr := network.NewNetworkPolicyManager(m.k8sClient, m.dynamicClient)

	policies, err := networkMgr.ListClusterWideNetworkPolicies()
	if err != nil {
		return fmt.Errorf("failed to list network policies: %w", err)
	}

	// Get all existing VirtualClusters
	virtualClusterGVR := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io",
		Version:  "v1alpha1",
		Resource: "virtualclusters",
	}

	// When we delete the pd and restart it , i think the vc list here is empty.
	//  Because of that all ccnp policies are being treated as orphaned
	vcList, err := m.dynamicClient.Resource(virtualClusterGVR).List(ctx, metav1.ListOptions{})

	if err != nil {
		return fmt.Errorf("failed to list VirtualClusters: %w", err)
	}

	// Create a set of existing VirtualCluster names
	existingVCs := make(map[string]bool)
	for _, item := range vcList.Items {
		vcName := item.GetName()
		existingVCs[vcName] = true

	}
	m.log.Infof("Existing VirtualCluster: %v", existingVCs)
	// Check each network policy
	orphanedCount := 0
	for _, policy := range policies {
		if !existingVCs[policy.VCName] {
			m.log.Infof("Found orphaned network policy: %s (VirtualCluster %s no longer exists)", policy.Name, policy.VCName)
			if err := networkMgr.DeleteClusterWideNetworkPolicy(policy.Name); err != nil {
				m.log.Errorf("Failed to delete orphaned network policy %s: %v", policy.Name, err)
			} else {
				m.log.Infof("Successfully deleted orphaned network policy: %s", policy.Name)
				orphanedCount++
			}
		}

	}

	m.log.Infof("Cleanup completed. Deleted %d orphaned network policies", orphanedCount)
	return nil
}
