// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package k8stools

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// NodeStatus holds the name, IP, and readiness information of a Kubernetes node.
type NodeStatus struct {
	Name   string
	IP     string
	Ready  bool
	Reason string
}

// GetAllNodesStatus retrieves the status of every node in the cluster,
// including the InternalIP and whether the node is ready or not.
func GetAllNodesStatus(clientset *kubernetes.Clientset) ([]NodeStatus, error) {
	nodes, err := clientset.CoreV1().Nodes().List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list nodes: %v", err)
	}

	var nodeStatuses []NodeStatus
	for _, node := range nodes.Items {
		var (
			nodeReady  bool
			nodeReason string
			nodeIP     string
		)

		// Find if the node is ready
		for _, cond := range node.Status.Conditions {
			if cond.Type == corev1.NodeReady {
				if cond.Status == corev1.ConditionTrue {
					nodeReady = true
				}
				nodeReason = cond.Reason
			}
		}

		// Retrieve the node's Internal IP address (you could also look for ExternalIP)
		for _, addr := range node.Status.Addresses {
			if addr.Type == corev1.NodeInternalIP {
				nodeIP = addr.Address
				break
			}
		}

		nodeStatuses = append(nodeStatuses, NodeStatus{
			Name:   node.Name,
			IP:     nodeIP,
			Ready:  nodeReady,
			Reason: nodeReason,
		})
	}

	return nodeStatuses, nil
}

// NodeStatusWide holds comprehensive node information.
type NodeStatusWide struct {
	Name                    string
	InternalIP              string
	Ready                   bool
	Reason                  string
	Labels                  map[string]string
	Taints                  []corev1.Taint
	Capacity                corev1.ResourceList
	Allocatable             corev1.ResourceList
	KernelVersion           string
	OSImage                 string
	ContainerRuntimeVersion string
	KubeletVersion          string
	Architecture            string
	OperatingSystem         string
	ProviderID              string
	CreationTimestamp       metav1.Time
}

// GetAllNodesStatusWide retrieves a wide range of information for every node in the cluster.
func GetAllNodesStatusWide(clientset *kubernetes.Clientset) ([]NodeStatusWide, error) {
	// List all nodes
	nodes, err := clientset.CoreV1().Nodes().List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list nodes: %v", err)
	}

	var nodeStatuses []NodeStatusWide
	for _, node := range nodes.Items {
		// Determine if the node is Ready
		var (
			nodeReady  bool
			nodeReason string
		)
		for _, cond := range node.Status.Conditions {
			if cond.Type == corev1.NodeReady {
				if cond.Status == corev1.ConditionTrue {
					nodeReady = true
				}
				nodeReason = cond.Reason
			}
		}

		// Find the node’s InternalIP
		var internalIP string
		for _, addr := range node.Status.Addresses {
			if addr.Type == corev1.NodeInternalIP {
				internalIP = addr.Address
				break
			}
		}

		// Append everything to our slice
		nodeStatuses = append(nodeStatuses, NodeStatusWide{
			Name:                    node.Name,
			InternalIP:              internalIP,
			Ready:                   nodeReady,
			Reason:                  nodeReason,
			Labels:                  node.Labels,
			Taints:                  node.Spec.Taints,
			Capacity:                node.Status.Capacity,
			Allocatable:             node.Status.Allocatable,
			KernelVersion:           node.Status.NodeInfo.KernelVersion,
			OSImage:                 node.Status.NodeInfo.OSImage,
			ContainerRuntimeVersion: node.Status.NodeInfo.ContainerRuntimeVersion,
			KubeletVersion:          node.Status.NodeInfo.KubeletVersion,
			Architecture:            node.Status.NodeInfo.Architecture,
			OperatingSystem:         node.Status.NodeInfo.OperatingSystem,
			ProviderID:              node.Spec.ProviderID,
			CreationTimestamp:       node.CreationTimestamp,
		})
	}

	return nodeStatuses, nil
}
