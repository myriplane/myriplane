// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer/yaml"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

// var statefulSetYAML = `
// # ---------------------------
// # ServiceAccount and RBAC
// # ---------------------------
// apiVersion: v1
// kind: ServiceAccount
// metadata:
//   name: coredns
//   namespace: kube-system
// ---
// apiVersion: rbac.authorization.k8s.io/v1
// kind: ClusterRole
// metadata:
//   name: coredns
//   labels:
//     k8s-app: kube-dns
// rules:
//   - apiGroups: [""]
//     resources:
//       - endpoints
//       - services
//       - pods
//     verbs:
//       - list
//       - watch
//   - apiGroups: ["discovery.k8s.io"]
//     resources:
//       - endpointslices
//     verbs:
//       - list
//       - watch
// ---
// apiVersion: rbac.authorization.k8s.io/v1
// kind: ClusterRoleBinding
// metadata:
//   name: coredns
//   labels:
//     k8s-app: kube-dns
// roleRef:
//   apiGroup: rbac.authorization.k8s.io
//   kind: ClusterRole
//   name: coredns
// subjects:
//   - kind: ServiceAccount
//     name: coredns
//     namespace: kube-system
//
// # ---------------------------
// # ConfigMap
// # ---------------------------
// apiVersion: v1
// kind: ConfigMap
// metadata:
//   name: coredns
//   namespace: kube-system
// data:
//   Corefile: |
//     .:53 {
//         log
//         whoami
//         debug
//         health {
//           lameduck 5s
//         }
//         ready
//         kubernetes cluster.local in-addr.arpa ip6.arpa {
//           pods insecure
//           fallthrough in-addr.arpa ip6.arpa
//         }
//         forward . /etc/resolv.conf
//         cache 30
//         loop
//         reload
//         loadbalance
//     }
//
// # ---------------------------
// # Service
// # ---------------------------
// apiVersion: v1
// kind: Service
// metadata:
//   name: kube-dns
//   namespace: kube-system
//   annotations:
//     prometheus.io/port: "9153"
//     prometheus.io/scrape: "true"
//   labels:
//     k8s-app: kube-dns
//     kubernetes.io/cluster-service: "true"
//     kubernetes.io/name: "CoreDNS"
// spec:
//   selector:
//     k8s-app: kube-dns
//   ports:
//     - name: dns
//       port: 53
//       protocol: UDP
//     - name: dns-tcp
//       port: 53
//       protocol: TCP
//     - name: metrics
//       port: 9153
//       protocol: TCP
//
// # ---------------------------
// # StatefulSet
// # ---------------------------
// apiVersion: apps/v1
// kind: StatefulSet
// metadata:
//   name: coredns
//   namespace: kube-system
//   labels:
//     k8s-app: kube-dns
//     kubernetes.io/name: "CoreDNS"
// spec:
//   serviceName: "coredns"
//   replicas: 2
//   selector:
//     matchLabels:
//       k8s-app: kube-dns
//   template:
//     metadata:
//       labels:
//         k8s-app: kube-dns
//     spec:
//       serviceAccountName: coredns
//       tolerations:
//         - key: "CriticalAddonsOnly"
//           operator: "Exists"
//       nodeSelector:
//         kubernetes.io/os: linux
//       affinity:
//         podAntiAffinity:
//           requiredDuringSchedulingIgnoredDuringExecution:
//             - labelSelector:
//                 matchExpressions:
//                   - key: k8s-app
//                     operator: In
//                     values: ["kube-dns"]
//               topologyKey: kubernetes.io/hostname
//       dnsPolicy: "None"
//       dnsConfig:
//         nameservers:
//           - 10.96.0.10
//         searches:
//           - svc.cluster.local
//           - cluster.local
//         options:
//           - name: ndots
//             value: "5"
//       containers:
//       - name: coredns
//         image: ghcr.io/myriplane/coredns-vc:latest
//         imagePullPolicy: Always
//         resources:
//           limits:
//             memory: 170Mi
//           requests:
//             cpu: 100m
//             memory: 70Mi
//         command:
//           - /coredns
//           - -conf
//           - /etc/coredns/Corefile
//         volumeMounts:
//           - name: config-volume
//             mountPath: /etc/coredns/
//         ports:
//           - containerPort: 53
//             name: dns
//             protocol: UDP
//           - containerPort: 53
//             name: dns-tcp
//             protocol: TCP
//           - containerPort: 9153
//             name: metrics
//             protocol: TCP
//         securityContext:
//           allowPrivilegeEscalation: false
//           capabilities:
//             add:
//               - NET_BIND_SERVICE
//             drop:
//               - all
//           readOnlyRootFilesystem: true
//         livenessProbe:
//           httpGet:
//             path: /health
//             port: 8080
//             scheme: HTTP
//           initialDelaySeconds: 60
//           timeoutSeconds: 5
//           successThreshold: 1
//           failureThreshold: 5
//         readinessProbe:
//           httpGet:
//             path: /ready
//             port: 8181
//             scheme: HTTP
//       volumes:
//         - name: config-volume
//           configMap:
//             name: coredns
//             items:
//               - key: Corefile
//                 path: Corefile
// `

// updatedMultiDocYAML is the YAML that uses a ServiceAccount for CoreDNS,
// plus RBAC, ConfigMap, Service, and Deployment. We may have leading or
// inline comments, which we'll strip out before splitting on "---".
var updatedMultiDocYAML = `
# ---------------------------
# ServiceAccount and RBAC
# ---------------------------
apiVersion: v1
kind: ServiceAccount
metadata:
  name: coredns
  namespace: kube-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: coredns
  labels:
    k8s-app: kube-dns
rules:
  - apiGroups: [""]
    resources:
      - endpoints
      - services
      - pods
      - namespaces
    verbs:
      - list
      - watch
  - apiGroups: ["discovery.k8s.io"]
    resources:
      - endpointslices
    verbs:
      - list
      - watch
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: coredns
  labels:
    k8s-app: kube-dns
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: coredns
subjects:
  - kind: ServiceAccount
    name: coredns
    namespace: kube-system
---
apiVersion: v1
kind: Secret
metadata:
  name: coredns-token
  namespace: kube-system
  annotations:
    kubernetes.io/service-account.name: "coredns"
type: kubernetes.io/service-account-token
---
# ---------------------------
# ConfigMap
# ---------------------------
apiVersion: v1
kind: ConfigMap
metadata:
  name: coredns
  namespace: kube-system
data:
  Corefile: |
    .:53 {
        log
        whoami
        debug
        health {
          lameduck 5s
        }
        ready
        # Kubernetes plugin with TLS auth using ServiceAccount token and CA certificate
        kubernetes cluster.local in-addr.arpa ip6.arpa {
            tls /var/run/secrets/kubernetes.io/serviceaccount/ca.crt /var/run/secrets/kubernetes.io/serviceaccount/token
            pods insecure
            fallthrough in-addr.arpa ip6.arpa
        }
        ## No kubeconfig reference here
        ## kubernetes cluster.local in-addr.arpa ip6.arpa {
        ##  pods insecure
        ##   fallthrough in-addr.arpa ip6.arpa
        ##}
        forward . /etc/resolv.conf
        cache 30
        loop
        reload
        loadbalance
    }

# ---------------------------
# Service
# ---------------------------
apiVersion: v1
kind: Service
metadata:
  name: kube-dns
  namespace: kube-system
  annotations:
    prometheus.io/port: "9153"
    prometheus.io/scrape: "true"
  labels:
    k8s-app: kube-dns
    kubernetes.io/cluster-service: "true"
    kubernetes.io/name: "CoreDNS"
spec:
  selector:
    k8s-app: kube-dns
  ports:
    - name: dns
      port: 53
      protocol: UDP
    - name: dns-tcp
      port: 53
      protocol: TCP
    - name: metrics
      port: 9153
      protocol: TCP

# ---------------------------
# Deployment
# ---------------------------
apiVersion: apps/v1
kind: Deployment
metadata:
  name: coredns
  namespace: kube-system
  labels:
    k8s-app: kube-dns
    kubernetes.io/name: "CoreDNS"
spec:
  strategy:
    type: RollingUpdate
    rollingUpdate:
      maxUnavailable: 1
  selector:
    matchLabels:
      k8s-app: kube-dns
  template:
    metadata:
      labels:
        k8s-app: kube-dns
    spec:
      serviceAccountName: coredns
      tolerations:
        - key: "CriticalAddonsOnly"
          operator: "Exists"
      nodeSelector:
        kubernetes.io/os: linux
      affinity:
        podAntiAffinity:
          requiredDuringSchedulingIgnoredDuringExecution:
            - labelSelector:
                matchExpressions:
                  - key: k8s-app
                    operator: In
                    values: ["kube-dns"]
              topologyKey: kubernetes.io/hostname
      dnsPolicy: "None"
      dnsConfig:
        nameservers:
          - 10.96.0.10
        searches:
          - svc.cluster.local
          - cluster.local
        options:
          - name: ndots
            value: "5"
      containers:
      - name: coredns
        image: ghcr.io/myriplane/coredns-vc:latest
        imagePullPolicy: Always
        resources:
          limits:
            memory: 170Mi
          requests:
            cpu: 100m
            memory: 70Mi
        command:
          - /coredns
          - -conf
          - /etc/coredns/Corefile
        volumeMounts:
          - name: config-volume
            mountPath: /etc/coredns/
          - name: serviceaccount
            mountPath: /var/run/secrets/kubernetes.io/serviceaccount
        ports:
          - containerPort: 53
            name: dns
            protocol: UDP
          - containerPort: 53
            name: dns-tcp
            protocol: TCP
          - containerPort: 9153
            name: metrics
            protocol: TCP
        securityContext:
          allowPrivilegeEscalation: false
          capabilities:
            add:
              - NET_BIND_SERVICE
            drop:
              - all
          readOnlyRootFilesystem: true
        livenessProbe:
          httpGet:
            path: /health
            port: 8080
            scheme: HTTP
          initialDelaySeconds: 60
          timeoutSeconds: 5
          successThreshold: 1
          failureThreshold: 5
        readinessProbe:
          httpGet:
            path: /ready
            port: 8181
            scheme: HTTP
      volumes:
        - name: serviceaccount
          secret:
            secretName: coredns-token
        - name: config-volume
          configMap:
            name: coredns
            items:
              - key: Corefile
                path: Corefile
`

func main() {
	// Add a --delete flag
	deleteFlag := flag.Bool("delete", false, "If set, delete the resources instead of creating/updating.")
	flag.Parse()

	// 1) Load Kubeconfig from KUBECONFIG env var or use default path.
	configPath := os.Getenv("KUBECONFIG")
	if configPath == "" {
		// Fallback, e.g., ~/.kube/config (adjust as needed).
		configPath = os.ExpandEnv("$HOME/.kube/config")
	}

	config, err := clientcmd.BuildConfigFromFlags("", configPath)
	if err != nil {
		log.Fatalf("Failed to load kubeconfig from %q: %v", configPath, err)
	}

	// 2) Create a dynamic client
	dynClient, err := dynamic.NewForConfig(config)
	if err != nil {
		log.Fatalf("Failed to create dynamic client: %v", err)
	}

	// -----------------------------------------------------
	// Strip lines beginning with '#' to remove comments
	// -----------------------------------------------------
	cleanedYAML := stripCommentLines(updatedMultiDocYAML)

	// 3) Split the YAML on '---' to handle multiple documents
	docs := strings.Split(cleanedYAML, "---")
	decUnstructured := yaml.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)

	// We'll store all decoded objects in a slice so that we can:
	// - create/update in the original order
	// - if deleting, delete in *reverse* order
	var objects []*unstructured.Unstructured

	for _, doc := range docs {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}

		obj := &unstructured.Unstructured{}
		_, gvk, decodeErr := decUnstructured.Decode([]byte(doc), nil, obj)
		if decodeErr != nil {
			log.Printf("Skipping invalid doc: %v\n", decodeErr)
			continue
		}

		obj.SetGroupVersionKind(*gvk)
		objects = append(objects, obj)
	}

	if *deleteFlag {
		// DELETE in reverse order
		for i := len(objects) - 1; i >= 0; i-- {
			deleteObj(dynClient, objects[i])
		}
	} else {
		// CREATE/UPDATE in forward order
		for _, obj := range objects {
			createOrUpdateObj(dynClient, obj)
		}
	}
}

// stripCommentLines removes any lines that *begin* with "#"
func stripCommentLines(yamlStr string) string {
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
func createOrUpdateObj(dynClient dynamic.Interface, obj *unstructured.Unstructured) {
	gvr, err := gvkToGVR(obj.GroupVersionKind())
	if err != nil {
		log.Printf("Skipping doc due to unsupported GVK %v: %v\n", obj.GroupVersionKind(), err)
		return
	}

	var resourceIface dynamic.ResourceInterface
	// Only use Namespace(...) if the resource is namespaced
	if isNamespaced(gvr) {
		ns := obj.GetNamespace()
		if ns == "" {
			ns = "default"
		}
		resourceIface = dynClient.Resource(gvr).Namespace(ns)
	} else {
		resourceIface = dynClient.Resource(gvr)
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
func deleteObj(dynClient dynamic.Interface, obj *unstructured.Unstructured) {
	gvr, err := gvkToGVR(obj.GroupVersionKind())
	if err != nil {
		log.Printf("Skipping doc due to unsupported GVK %v: %v\n", obj.GroupVersionKind(), err)
		return
	}

	var resourceIface dynamic.ResourceInterface
	// Only use Namespace(...) if the resource is namespaced
	if isNamespaced(gvr) {
		ns := obj.GetNamespace()
		if ns == "" {
			ns = "default"
		}
		resourceIface = dynClient.Resource(gvr).Namespace(ns)
	} else {
		resourceIface = dynClient.Resource(gvr)
	}

	name := obj.GetName()
	if name == "" {
		log.Printf("Skipping doc because it has no metadata.name\n")
		return
	}

	err = resourceIface.Delete(context.TODO(), name, metav1.DeleteOptions{})
	if err != nil {
		log.Printf("Failed to delete %s/%s: %v\n", obj.GetNamespace(), name, err)
	} else {
		fmt.Printf("Deleted %s: %s/%s\n", obj.GetKind(), obj.GetNamespace(), name)
	}
}

// gvkToGVR maps a GroupVersionKind to a GroupVersionResource
func gvkToGVR(gvk schema.GroupVersionKind) (schema.GroupVersionResource, error) {
	switch gvk.Group {
	case "":
		if gvk.Version == "v1" {
			switch gvk.Kind {
			case "ServiceAccount":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "serviceaccounts"}, nil
			case "ConfigMap":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}, nil
			case "Service":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}, nil
			case "Secret":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}, nil
			case "Pod":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}, nil
			}
		}
	case "rbac.authorization.k8s.io":
		if gvk.Version == "v1" {
			switch gvk.Kind {
			case "ClusterRole":
				return schema.GroupVersionResource{
					Group:    "rbac.authorization.k8s.io",
					Version:  "v1",
					Resource: "clusterroles",
				}, nil
			case "ClusterRoleBinding":
				return schema.GroupVersionResource{
					Group:    "rbac.authorization.k8s.io",
					Version:  "v1",
					Resource: "clusterrolebindings",
				}, nil
			}
		}
	case "apps":
		if gvk.Version == "v1" {
			switch gvk.Kind {
			case "Deployment":
				return schema.GroupVersionResource{
					Group:    "apps",
					Version:  "v1",
					Resource: "deployments",
				}, nil
			case "StatefulSet":
				return schema.GroupVersionResource{
					Group:    "apps",
					Version:  "v1",
					Resource: "statefulsets",
				}, nil
			}
		}
	}
	return schema.GroupVersionResource{}, fmt.Errorf("unsupported GVK: %s", gvk)
}

// isNamespaced returns true if the resource is typically namespaced, false otherwise.
func isNamespaced(gvr schema.GroupVersionResource) bool {
	// Manually define which resources are cluster-scoped vs. namespaced.
	switch gvr.Resource {
	case "clusterroles", "clusterrolebindings":
		return false // cluster-scoped
	default:
		// Everything else in this example is namespaced
		return true
	}
}
