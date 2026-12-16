// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	v1 "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/stretchr/testify/assert"
)

// TestMetaDeploymentOutputDemo demonstrates the actual output format for metadeployments
func TestMetaDeploymentOutputDemo(t *testing.T) {
	printTestHeader("MetaDeploymentOutputDemo - Shows actual metadeployment output formats")
	defer printTestFooter()

	// Create realistic test data
	now := time.Now()
	testMetaDeployments := []*v1.MetaDeployment{
		{
			Name:        "web-app-deployment",
			Status:      "deployed",
			Uuid:        "f47ac10b-58cc-4372-a567-0e02b2c3d479",
			Created:     now.Add(-72 * time.Hour).UnixNano(), // 3 days ago
			Updated:     now.Add(-2 * time.Hour).UnixNano(),  // 2 hours ago
			Version:     3,
			TenantUuid:  "tenant-uuid-1",
			Description: "Main web application deployment",
			Failures:    0,
			Clusters: &v1.ClusterMDSpec{
				DeployOn: "all",
				Clusters: []*v1.ClusterId{},
			},
			VirtualClusters: &v1.VCMDSpec{
				PerCluster: "1",
				Vcs: []*v1.ClusterId{
					{Name: "web-vc", Uuid: "vc-uuid-1"},
				},
			},
			Deployments: map[string]*v1.K8SDeployment{
				"frontend": {
					Name:            "frontend",
					Status:          "deployed",
					Version:         2,
					DeployedVersion: 2,
					Timestamp:       now.Add(-2 * time.Hour).UnixNano(),
					Clusters: []*v1.ClusterId{
						{Name: "prod-cluster-1", Uuid: "cluster-uuid-1"},
					},
					VirtualClusters: []*v1.VCId{
						{Name: "web-vc"},
					},
					DeploymentTxt: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: frontend-app
  namespace: web
---
apiVersion: v1
kind: Service
metadata:
  name: frontend-svc
  namespace: web
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: frontend-config
  namespace: web`,
				},
				"backend": {
					Name:            "backend",
					Status:          "deployed",
					Version:         1,
					DeployedVersion: 1,
					Timestamp:       now.Add(-1 * time.Hour).UnixNano(),
					Clusters: []*v1.ClusterId{
						{Name: "prod-cluster-2", Uuid: "cluster-uuid-2"},
					},
					VirtualClusters: []*v1.VCId{
						{Name: "web-vc"},
					},
					DeploymentTxt: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: backend-app
  namespace: web
---
apiVersion: v1
kind: Service
metadata:
  name: backend-svc
  namespace: web`,
				},
			},
		},
		{
			Name:        "monitoring-stack",
			Status:      "pending",
			Uuid:        "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
			Created:     now.Add(-168 * time.Hour).UnixNano(),  // 1 week ago
			Updated:     now.Add(-30 * time.Minute).UnixNano(), // 30 minutes ago
			Version:     1,
			TenantUuid:  "tenant-uuid-2",
			Description: "Prometheus and Grafana monitoring stack",
			Failures:    2,
			LastFailure: now.Add(-30 * time.Minute).UnixNano(),
			Clusters: &v1.ClusterMDSpec{
				DeployOn: "",
				Clusters: []*v1.ClusterId{
					{Name: "prod-cluster", Uuid: "cluster-uuid-1"},
					{Name: "staging-cluster", Uuid: "cluster-uuid-2"},
				},
			},
			VirtualClusters: &v1.VCMDSpec{
				PerCluster: "all",
				Vcs:        []*v1.ClusterId{},
			},
			Deployments: map[string]*v1.K8SDeployment{
				"prometheus": {
					Name:            "prometheus",
					Status:          "failed",
					Version:         1,
					DeployedVersion: 0,
					Timestamp:       now.Add(-30 * time.Minute).UnixNano(),
					Clusters: []*v1.ClusterId{
						{Name: "prod-cluster", Uuid: "cluster-uuid-1"},
					},
					VirtualClusters: []*v1.VCId{
						{Name: "monitoring-vc"},
					},
					DeploymentTxt: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: prometheus
  namespace: monitoring
---
apiVersion: v1
kind: Service
metadata:
  name: prometheus-svc
  namespace: monitoring
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-config
  namespace: monitoring`,
				},
				"grafana": {
					Name:            "grafana",
					Status:          "pending",
					Version:         1,
					DeployedVersion: 0,
					Timestamp:       now.Add(-30 * time.Minute).UnixNano(),
					Clusters: []*v1.ClusterId{
						{Name: "staging-cluster", Uuid: "cluster-uuid-2"},
					},
					VirtualClusters: []*v1.VCId{
						{Name: "monitoring-vc"},
					},
					DeploymentTxt: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: grafana
  namespace: monitoring
---
apiVersion: v1
kind: Service
metadata:
  name: grafana-svc
  namespace: monitoring`,
				},
				"alertmanager": {
					Name:            "alertmanager",
					Status:          "pending",
					Version:         1,
					DeployedVersion: 0,
					Timestamp:       now.Add(-30 * time.Minute).UnixNano(),
					Clusters: []*v1.ClusterId{
						{Name: "prod-cluster", Uuid: "cluster-uuid-1"},
						{Name: "staging-cluster", Uuid: "cluster-uuid-2"},
					},
					VirtualClusters: []*v1.VCId{
						{Name: "monitoring-vc"},
					},
					DeploymentTxt: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: alertmanager
  namespace: monitoring`,
				},
			},
		},
		{
			Name:        "database-migration",
			Status:      "failed",
			Uuid:        "12345678-90ab-cdef-1234-567890abcdef",
			Created:     now.Add(-24 * time.Hour).UnixNano(), // 1 day ago
			Updated:     now.Add(-4 * time.Hour).UnixNano(),  // 4 hours ago
			Version:     5,
			TenantUuid:  "tenant-uuid-1",
			Description: "Database schema migration job",
			Failures:    3,
			LastFailure: now.Add(-4 * time.Hour).UnixNano(),
			Clusters: &v1.ClusterMDSpec{
				DeployOn: "any",
				Clusters: []*v1.ClusterId{},
			},
			VirtualClusters: &v1.VCMDSpec{
				PerCluster: "1",
				Vcs: []*v1.ClusterId{
					{Name: "db-vc", Uuid: "vc-uuid-2"},
				},
			},
			Deployments: map[string]*v1.K8SDeployment{
				"migration-job": {
					Name:            "migration-job",
					Status:          "failed",
					Version:         5,
					DeployedVersion: 2,
					Timestamp:       now.Add(-4 * time.Hour).UnixNano(),
				},
				"migration-config": {
					Name:            "migration-config",
					Status:          "failed",
					Version:         1,
					DeployedVersion: 0,
					Timestamp:       now.Add(-4 * time.Hour).UnixNano(),
				},
				"db-secret": {
					Name:            "db-secret",
					Status:          "deployed",
					Version:         1,
					DeployedVersion: 1,
					Timestamp:       now.Add(-6 * time.Hour).UnixNano(),
				},
			},
		},
	}

	// Mock tenant data
	testTenants := map[string]*v1.Tenant{
		"tenant-uuid-1": {
			Uuid: "tenant-uuid-1",
			Name: "production-team",
		},
		"tenant-uuid-2": {
			Uuid: "tenant-uuid-2",
			Name: "platform-team",
		},
	}

	fmt.Println("\n" + strings.Repeat("=", 100))
	fmt.Println("🖥️  STANDARD FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 100))

	var standardBuf strings.Builder
	standardWriter := tabwriter.NewWriter(&standardBuf, 0, 0, 2, ' ', 0)
	printMetadeployment(standardWriter, testMetaDeployments, now, testTenants, nil)
	fmt.Print(standardBuf.String())

	fmt.Println("\n" + strings.Repeat("=", 120))
	fmt.Println("🔍 WIDE FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 120))

	// Create tenant lookup map for proper tenant name display
	tenantLookup := map[string]*v1.Tenant{
		"tenant-uuid-1": {
			Uuid: "tenant-uuid-1",
			Name: "Production",
		},
		"tenant-uuid-2": {
			Uuid: "tenant-uuid-2",
			Name: "Development",
		},
	}

	// Mock K8s objects with status for testing resource status display
	testK8SObjects := map[string]*v1.TrackedK8SObj{
		"backend-app": {
			Name:             "backend-app",
			Namespace:        "web",
			Kind:             "Deployment",
			K8Sversion:       "v1",
			Group:            "apps",
			DeploymentStatus: "OK",
		},
		"backend-svc": {
			Name:             "backend-svc",
			Namespace:        "web",
			Kind:             "Service",
			K8Sversion:       "v1",
			Group:            "",
			DeploymentStatus: "OK",
		},
		"frontend-app": {
			Name:             "frontend-app",
			Namespace:        "web",
			Kind:             "Deployment",
			K8Sversion:       "v1",
			Group:            "apps",
			DeploymentStatus: "OK",
		},
		"frontend-svc": {
			Name:             "frontend-svc",
			Namespace:        "web",
			Kind:             "Service",
			K8Sversion:       "v1",
			Group:            "",
			DeploymentStatus: "FAILED",
		},
		"frontend-config": {
			Name:             "frontend-config",
			Namespace:        "web",
			Kind:             "ConfigMap",
			K8Sversion:       "v1",
			Group:            "",
			DeploymentStatus: "OK",
		},
		"alertmanager": {
			Name:             "alertmanager",
			Namespace:        "monitoring",
			Kind:             "Deployment",
			K8Sversion:       "v1",
			Group:            "apps",
			DeploymentStatus: "PENDING",
		},
		"grafana": {
			Name:             "grafana",
			Namespace:        "monitoring",
			Kind:             "Deployment",
			K8Sversion:       "v1",
			Group:            "apps",
			DeploymentStatus: "PENDING",
		},
		"grafana-svc": {
			Name:             "grafana-svc",
			Namespace:        "monitoring",
			Kind:             "Service",
			K8Sversion:       "v1",
			Group:            "",
			DeploymentStatus: "OK",
		},
		"prometheus": {
			Name:             "prometheus",
			Namespace:        "monitoring",
			Kind:             "Deployment",
			K8Sversion:       "v1",
			Group:            "apps",
			DeploymentStatus: "FAILED",
		},
		"prometheus-svc": {
			Name:             "prometheus-svc",
			Namespace:        "monitoring",
			Kind:             "Service",
			K8Sversion:       "v1",
			Group:            "",
			DeploymentStatus: "FAILED",
		},
		"prometheus-config": {
			Name:             "prometheus-config",
			Namespace:        "monitoring",
			Kind:             "ConfigMap",
			K8Sversion:       "v1",
			Group:            "",
			DeploymentStatus: "OK",
		},
	}

	var wideBuf strings.Builder
	wideWriter := tabwriter.NewWriter(&wideBuf, 0, 0, 2, ' ', 0)
	printMetadeploymentWide(wideWriter, testMetaDeployments, now, tenantLookup, testK8SObjects)
	fmt.Print(wideBuf.String())

	fmt.Println("\n" + strings.Repeat("=", 100))
	fmt.Println("📋 JSON FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 100))

	_ = printMetadeploymentJSON(testMetaDeployments)

	fmt.Println("\n" + strings.Repeat("=", 100))
	fmt.Println("🌳 TREE/DETAILED FORMAT OUTPUT:")
	fmt.Println(strings.Repeat("=", 100))

	// Create sample metadeployment with realistic YAML content for tree view
	sampleMetaDeployment := []*v1.MetaDeployment{
		{
			Name:       "demo-load-chain",
			Status:     "deployed",
			Uuid:       "abc123-def456-ghi789",
			Created:    now.Add(-2 * time.Hour).UnixNano(),
			Version:    1,
			TenantUuid: "tenant-uuid-1",
			Failures:   0,
			Clusters: &v1.ClusterMDSpec{
				DeployOn: "specific",
				Clusters: []*v1.ClusterId{
					{Name: "cluster1", Uuid: "cluster-uuid-1"},
					{Name: "cluster2", Uuid: "cluster-uuid-2"},
					{Name: "cluster3", Uuid: "cluster-uuid-3"},
				},
			},
			VirtualClusters: &v1.VCMDSpec{
				PerCluster: "specific",
				Vcs: []*v1.ClusterId{
					{Name: "tenant-vc", Uuid: "vc-uuid-1"},
				},
			},
			Deployments: map[string]*v1.K8SDeployment{
				"c-0": {
					Name:            "c-0",
					Status:          "deployed",
					Version:         1,
					DeployedVersion: 1,
					Clusters: []*v1.ClusterId{
						{Name: "cluster1", Uuid: "cluster-uuid-1"},
					},
					VirtualClusters: []*v1.VCId{
						{Name: "tenant-vc"},
					},
					DeploymentTxt: `apiVersion: v1
kind: Secret
metadata:
  name: test-secret
  namespace: default
type: kubernetes.io/dockerconfigjson
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: demo-comp-start
  namespace: default
data:
  COMP_NAME: "compStart_mqtt"
  PORT: "8080"
---
apiVersion: v1
kind: Service
metadata:
  name: demo-comp-1
  namespace: default
spec:
  ports:
    - port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-comp-start
  namespace: default
spec:
  replicas: 1`,
				},
				"c-1": {
					Name:            "c-1",
					Status:          "deployed",
					Version:         1,
					DeployedVersion: 1,
					Clusters: []*v1.ClusterId{
						{Name: "cluster2", Uuid: "cluster-uuid-2"},
					},
					VirtualClusters: []*v1.VCId{
						{Name: "tenant-vc"},
					},
					DeploymentTxt: `apiVersion: v1
kind: ConfigMap
metadata:
  name: demo-comp-1
  namespace: default
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-comp-1
  namespace: default`,
				},
				"c-2": {
					Name:            "c-2",
					Status:          "failed",
					Version:         1,
					DeployedVersion: 0,
					Clusters: []*v1.ClusterId{
						{Name: "cluster3", Uuid: "cluster-uuid-3"},
					},
					VirtualClusters: []*v1.VCId{
						{Name: "tenant-vc"},
					},
					DeploymentTxt: `apiVersion: v1
kind: ConfigMap
metadata:
  name: demo-comp-2
  namespace: default
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-comp-stop
  namespace: default`,
				},
			},
		},
	}

	err := printMetadeploymentTree(sampleMetaDeployment, now, tenantLookup, testK8SObjects)
	if err != nil {
		fmt.Printf("Error: %v\n", err)
	}

	fmt.Println(strings.Repeat("=", 100))

	// This test always passes - it's just for demonstration
	assert.True(t, true, "Demo test always passes")
}

// TestMetaDeploymentFormatting tests individual formatting functions
func TestMetaDeploymentFormatting(t *testing.T) {
	printTestHeader("MetaDeploymentFormatting")
	defer printTestFooter()

	now := time.Now()

	// Test single metadeployment
	md := &v1.MetaDeployment{
		Name:       "test-deployment",
		Status:     "deployed",
		Uuid:       "test-uuid",
		Created:    now.Add(-24 * time.Hour).UnixNano(),
		Version:    1,
		TenantUuid: "tenant-123",
		Deployments: map[string]*v1.K8SDeployment{
			"app": {
				Name:   "app",
				Status: "deployed",
				DeploymentTxt: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: test-app
  namespace: default`,
			},
		},
		Clusters: &v1.ClusterMDSpec{
			DeployOn: "all",
		},
	}

	tenants := map[string]*v1.Tenant{
		"tenant-123": {Uuid: "tenant-123", Name: "test-tenant"},
	}

	k8sobjs := map[string]*v1.TrackedK8SObj{
		"test-app": {
			Kind:             "Deployment",
			Name:             "test-app",
			Namespace:        "default",
			DeploymentStatus: "OK",
		},
	}

	fmt.Println("\n📋 Testing standard format:")
	var buf strings.Builder
	w := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
	printMetadeployment(w, []*v1.MetaDeployment{md}, now, tenants, k8sobjs)
	output := buf.String()
	fmt.Print(output)

	// Verify the output contains expected elements
	assert.Contains(t, output, "test-deployment", "Should contain deployment name")
	assert.Contains(t, output, "deployed", "Should contain status")
	assert.Contains(t, output, "test-tenant", "Should contain tenant name")
	assert.Contains(t, output, "1.00 days", "Should contain age")
}

// TestYAMLParserClusterRoleBinding tests that the parser correctly identifies ClusterRoleBinding
// and doesn't confuse it with the nested roleRef.kind field
func TestYAMLParserClusterRoleBinding(t *testing.T) {
	printTestHeader("YAMLParserClusterRoleBinding - Fix for nested kind field bug")
	defer printTestFooter()

	// YAML with ClusterRoleBinding that has a roleRef pointing to ClusterRole
	// This used to incorrectly parse as kind: ClusterRole
	yamlContent := `apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: metrics-server:system:auth-delegator
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: system:auth-delegator
subjects:
- kind: ServiceAccount
  name: metrics-server
  namespace: kube-system`

	resources := parseKubernetesResources(yamlContent)

	assert.Len(t, resources, 1, "Should parse exactly one resource")
	assert.Equal(t, "ClusterRoleBinding", resources[0].Kind, "Should correctly identify as ClusterRoleBinding, not ClusterRole")
	assert.Equal(t, "metrics-server:system:auth-delegator", resources[0].Name, "Should have correct name")
	assert.Equal(t, "rbac.authorization.k8s.io/v1", resources[0].APIVersion, "Should have correct apiVersion")
	assert.Equal(t, "", resources[0].Namespace, "ClusterRoleBinding should have no namespace (cluster-scoped)")

	fmt.Printf("\n✅ Correctly parsed as: %s/%s: %s\n", resources[0].Kind, resources[0].APIVersion, resources[0].Name)
	fmt.Printf("   (Not confused with nested roleRef.kind: ClusterRole)\n")
}

// TestYAMLParserMultipleResources tests parsing multiple resources including cluster-scoped ones
func TestYAMLParserMultipleResources(t *testing.T) {
	printTestHeader("YAMLParserMultipleResources - Mixed namespaced and cluster-scoped resources")
	defer printTestFooter()

	yamlContent := `apiVersion: v1
kind: Namespace
metadata:
  name: test-namespace
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: test-sa
  namespace: test-namespace
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: test-cluster-role
rules:
- apiGroups: [""]
  resources: ["pods"]
  verbs: ["get", "list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: test-binding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: test-cluster-role
subjects:
- kind: ServiceAccount
  name: test-sa
  namespace: test-namespace
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: test-app
  namespace: test-namespace
spec:
  replicas: 1`

	resources := parseKubernetesResources(yamlContent)

	assert.Len(t, resources, 5, "Should parse all 5 resources")

	// Verify each resource
	assert.Equal(t, "Namespace", resources[0].Kind)
	assert.Equal(t, "test-namespace", resources[0].Name)
	assert.Equal(t, "", resources[0].Namespace, "Namespace is cluster-scoped")

	assert.Equal(t, "ServiceAccount", resources[1].Kind)
	assert.Equal(t, "test-sa", resources[1].Name)
	assert.Equal(t, "test-namespace", resources[1].Namespace)

	assert.Equal(t, "ClusterRole", resources[2].Kind)
	assert.Equal(t, "test-cluster-role", resources[2].Name)
	assert.Equal(t, "", resources[2].Namespace, "ClusterRole is cluster-scoped")

	assert.Equal(t, "ClusterRoleBinding", resources[3].Kind)
	assert.Equal(t, "test-binding", resources[3].Name)
	assert.Equal(t, "", resources[3].Namespace, "ClusterRoleBinding is cluster-scoped")

	assert.Equal(t, "Deployment", resources[4].Kind)
	assert.Equal(t, "test-app", resources[4].Name)
	assert.Equal(t, "test-namespace", resources[4].Namespace)

	fmt.Println("\n✅ All resources parsed correctly:")
	for i, r := range resources {
		ns := r.Namespace
		if ns == "" {
			ns = "(cluster-scoped)"
		}
		fmt.Printf("   %d. %s/%s: %s [%s]\n", i+1, r.Kind, r.APIVersion, r.Name, ns)
	}
}

// TestYAMLParserDefaultNamespace tests that namespaced resources without explicit namespace get "default"
func TestYAMLParserDefaultNamespace(t *testing.T) {
	printTestHeader("YAMLParserDefaultNamespace - Namespaced resources default to 'default' namespace")
	defer printTestFooter()

	// Resource without namespace specified - should default to "default"
	yamlContent := `apiVersion: v1
kind: Pod
metadata:
  name: test-pod
spec:
  containers:
  - name: nginx
    image: nginx`

	resources := parseKubernetesResources(yamlContent)

	assert.Len(t, resources, 1, "Should parse one resource")
	assert.Equal(t, "Pod", resources[0].Kind)
	assert.Equal(t, "test-pod", resources[0].Name)
	assert.Equal(t, "default", resources[0].Namespace, "Pod without namespace should default to 'default'")

	fmt.Printf("\n✅ Pod without namespace defaulted to: %s\n", resources[0].Namespace)
}

// TestIsClusterScopedResource tests the cluster-scoped resource detection
func TestIsClusterScopedResource(t *testing.T) {
	printTestHeader("IsClusterScopedResource - Cluster-scoped resource detection")
	defer printTestFooter()

	// Test cluster-scoped resources
	clusterScoped := []string{
		"ClusterRole",
		"ClusterRoleBinding",
		"PersistentVolume",
		"StorageClass",
		"Namespace",
		"Node",
		"CustomResourceDefinition",
	}

	// Test namespaced resources
	namespaced := []string{
		"Pod",
		"Service",
		"Deployment",
		"ConfigMap",
		"Secret",
		"ServiceAccount",
	}

	fmt.Println("\n✅ Cluster-scoped resources:")
	for _, kind := range clusterScoped {
		result := isClusterScopedResource(kind)
		assert.True(t, result, "%s should be cluster-scoped", kind)
		fmt.Printf("   - %s: %v\n", kind, result)
	}

	fmt.Println("\n✅ Namespaced resources:")
	for _, kind := range namespaced {
		result := isClusterScopedResource(kind)
		assert.False(t, result, "%s should NOT be cluster-scoped", kind)
		fmt.Printf("   - %s: %v\n", kind, result)
	}
}

// TestFindK8sResourceStatus tests resource status matching with namespace handling
func TestFindK8sResourceStatus(t *testing.T) {
	printTestHeader("FindK8sResourceStatus - Resource status matching with namespace handling")
	defer printTestFooter()

	k8sobjs := map[string]*v1.TrackedK8SObj{
		"pod-default": {
			Kind:             "Pod",
			Name:             "test-pod",
			Namespace:        "default",
			DeploymentStatus: "OK",
		},
		"pod-kube-system": {
			Kind:             "Pod",
			Name:             "kube-proxy",
			Namespace:        "kube-system",
			DeploymentStatus: "OK",
		},
		"clusterrole": {
			Kind:             "ClusterRole",
			Name:             "view",
			Namespace:        "", // cluster-scoped
			DeploymentStatus: "OK",
		},
		"clusterrolebinding": {
			Kind:             "ClusterRoleBinding",
			Name:             "system:discovery",
			Namespace:        "_cluster_", // alternative cluster-scoped marker
			DeploymentStatus: "OK",
		},
		"failed-deployment": {
			Kind:             "Deployment",
			Name:             "failed-app",
			Namespace:        "production",
			DeploymentStatus: "FAILED",
		},
	}

	tests := []struct {
		name           string
		resource       KubernetesResource
		expectedStatus string
	}{
		{
			name: "Pod in default namespace",
			resource: KubernetesResource{
				Kind:      "Pod",
				Name:      "test-pod",
				Namespace: "default",
			},
			expectedStatus: "OK",
		},
		{
			name: "Pod in kube-system namespace",
			resource: KubernetesResource{
				Kind:      "Pod",
				Name:      "kube-proxy",
				Namespace: "kube-system",
			},
			expectedStatus: "OK",
		},
		{
			name: "ClusterRole (cluster-scoped, empty namespace)",
			resource: KubernetesResource{
				Kind:      "ClusterRole",
				Name:      "view",
				Namespace: "",
			},
			expectedStatus: "OK",
		},
		{
			name: "ClusterRoleBinding (cluster-scoped with _cluster_ marker)",
			resource: KubernetesResource{
				Kind:      "ClusterRoleBinding",
				Name:      "system:discovery",
				Namespace: "",
			},
			expectedStatus: "OK",
		},
		{
			name: "Failed deployment",
			resource: KubernetesResource{
				Kind:      "Deployment",
				Name:      "failed-app",
				Namespace: "production",
			},
			expectedStatus: "FAILED",
		},
		{
			name: "Non-existent resource",
			resource: KubernetesResource{
				Kind:      "Pod",
				Name:      "non-existent",
				Namespace: "default",
			},
			expectedStatus: "not-found",
		},
		{
			name: "Wrong namespace",
			resource: KubernetesResource{
				Kind:      "Pod",
				Name:      "test-pod",
				Namespace: "wrong-namespace",
			},
			expectedStatus: "not-found",
		},
	}

	fmt.Println("\n✅ Resource status matching tests:")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := findK8sResourceStatus(tt.resource, k8sobjs)
			assert.Equal(t, tt.expectedStatus, status, "Status mismatch for %s", tt.name)
			fmt.Printf("   - %s: %s (expected: %s)\n", tt.name, status, tt.expectedStatus)
		})
	}
}

// TestYAMLParserEdgeCases tests parser edge cases and malformed input
func TestYAMLParserEdgeCases(t *testing.T) {
	printTestHeader("YAMLParserEdgeCases - Edge cases and malformed input")
	defer printTestFooter()

	tests := []struct {
		name     string
		yaml     string
		expected int
	}{
		{
			name:     "Empty YAML",
			yaml:     "",
			expected: 0,
		},
		{
			name:     "Only separators",
			yaml:     "---\n---\n---",
			expected: 0,
		},
		{
			name: "Missing kind",
			yaml: `apiVersion: v1
metadata:
  name: test`,
			expected: 0,
		},
		{
			name: "Missing name",
			yaml: `apiVersion: v1
kind: Pod
metadata:
  namespace: default`,
			expected: 0,
		},
		{
			name: "Deeply nested with multiple kind fields",
			yaml: `apiVersion: apps/v1
kind: Deployment
metadata:
  name: test-deployment
spec:
  template:
    spec:
      containers:
      - name: test
        image: test`,
			expected: 1, // Should still parse correctly
		},
		{
			name: "Comments and whitespace",
			yaml: `# This is a comment
apiVersion: v1
kind: Service  # inline comment
metadata:
  name: test-svc
  # another comment
  namespace: default`,
			expected: 1,
		},
	}

	fmt.Println("\n✅ Edge case tests:")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resources := parseKubernetesResources(tt.yaml)
			assert.Len(t, resources, tt.expected, "Test case: %s", tt.name)
			fmt.Printf("   - %s: parsed %d resources (expected %d)\n", tt.name, len(resources), tt.expected)
		})
	}
}
