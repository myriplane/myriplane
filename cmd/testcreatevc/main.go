// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/myriplane/log"
	vccontroller "github.com/myriplane/pkg/controller/vc"
	k8stools "github.com/myriplane/pkg/utils/k8stools"
	"github.com/pkg/errors"

	//	vcclient "sigs.k8s.io/cluster-api-provider-nested/virtualcluster/pkg/client/clientset/versioned"

	"github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/client/clientset/versioned/scheme"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tenancyv1alpha1 "github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/apis/tenancy/v1alpha1"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
	// apiextensions "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	// k8serrors "k8s.io/apimachinery/pkg/api/errors"
	// "k8s.io/apimachinery/pkg/api/meta"
	// metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	// "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	// "k8s.io/apimachinery/pkg/runtime"
	// "k8s.io/apimachinery/pkg/runtime/schema"
	// "k8s.io/apimachinery/pkg/types"
	// "k8s.io/apimachinery/pkg/util/wait"
	// utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	// "k8s.io/client-go/discovery"
	// "k8s.io/client-go/dynamic"
	// "k8s.io/client-go/kubernetes"
	// "k8s.io/client-go/rest"
	// "k8s.io/client-go/restmapper"
	// "k8s.io/client-go/tools/clientcmd"
)

// 	corev1 "k8s.io/api/core/v1"
// 	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
// 	"k8s.io/apimachinery/pkg/runtime"
// 	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
// 	"k8s.io/client-go/tools/clientcmd"
// 	nestedcontrolplanev1beta1 "sigs.k8s.io/cluster-api-provider-nested/controlplane/nested/api/v1alpha4"
// 	nestedinfrav1beta1 "sigs.k8s.io/cluster-api-provider-nested/api/v1alpha4"
// 	clusterapiv1beta1 "sigs.k8s.io/cluster-api/api/v1beta1"

// 	ctrl "sigs.k8s.io/controller-runtime"
// 	"sigs.k8s.io/controller-runtime/pkg/client"
// )

var (
	runscheme = runtime.NewScheme()
	// setupLog = ctrl.Log.WithName("setup")
)

// func init() {
// 	_ = clientgoscheme.AddToScheme(scheme)
// 	_ = clusterapiv1beta1.AddToScheme(scheme)
// 	_ = nestedcontrolplanev1beta1.AddToScheme(scheme)
// 	_ = nestedinfrav1beta1.AddToScheme(scheme)
// }

// func homeDir() string {
// 	if h := os.Getenv("HOME"); h != "" {
// 		return h
// 	}
// 	return os.Getenv("USERPROFILE") // windows
// }

func getClient() (client.Client, error) {
	kubeconfig := filepath.Join(
		os.Getenv("HOME"), ".kube", "config",
	)
	if os.Getenv("KUBECONFIG") != "" {
		kubeconfig = os.Getenv("KUBECONFIG")
	}
	// config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	// if err != nil {
	// 	return nil, err
	// }

	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return nil, fmt.Errorf("failed to build kubeconfig: %w", err)
	}
	// return apiextensionsclientset.NewForConfig(config)

	return client.New(config, client.Options{Scheme: runscheme})
}

// func defineResources(namespace string) (*clusterapiv1beta1.Cluster, *nestedcontrolplanev1beta1.NestedControlPlane, *nestedinfrav1beta1.NestedCluster) {
// 	clusterName := "my-virtual-cluster"

// 	cluster := &clusterapiv1beta1.Cluster{
// 		ObjectMeta: metav1.ObjectMeta{
// 			Name:      clusterName,
// 			Namespace: namespace,
// 		},
// 		Spec: clusterapiv1beta1.ClusterSpec{
// 			ClusterNetwork: &clusterapiv1beta1.ClusterNetwork{
// 				Services: &clusterapiv1beta1.NetworkRanges{
// 					CIDRBlocks: []string{"10.96.0.0/12"},
// 				},
// 				Pods: &clusterapiv1beta1.NetworkRanges{
// 					CIDRBlocks: []string{"192.168.0.0/16"},
// 				},
// 			},
// 			ControlPlaneRef: &corev1.ObjectReference{
// 				APIVersion: "controlplane.cluster.x-k8s.io/v1beta1",
// 				Kind:       "NestedControlPlane",
// 				Name:       clusterName + "-control-plane",
// 				Namespace:  namespace,
// 			},
// 			InfrastructureRef: &corev1.ObjectReference{
// 				APIVersion: "infrastructure.cluster.x-k8s.io/v1beta1",
// 				Kind:       "NestedCluster",
// 				Name:       clusterName + "-infra",
// 				Namespace:  namespace,
// 			},
// 		},
// 	}

// 	nestedControlPlane := &nestedcontrolplanev1beta1.NestedControlPlane{
// 		ObjectMeta: metav1.ObjectMeta{
// 			Name:      clusterName + "-control-plane",
// 			Namespace: namespace,
// 		},
// 		Spec: nestedcontrolplanev1beta1.NestedControlPlaneSpec{
// 			InfrastructureTemplate: corev1.ObjectReference{
// 				APIVersion: "infrastructure.cluster.x-k8s.io/v1beta1",
// 				Kind:       "NestedControlPlaneTemplate",
// 				Name:       "default-control-plane-template",
// 				Namespace:  namespace,
// 			},
// 		},
// 	}

// 	nestedCluster := &nestedinfrav1beta1.NestedCluster{
// 		ObjectMeta: metav1.ObjectMeta{
// 			Name:      clusterName + "-infra",
// 			Namespace: namespace,
// 		},
// 		Spec: nestedinfrav1beta1.NestedClusterSpec{
// 			ControlPlaneEndpoint: clusterapiv1beta1.APIEndpoint{
// 				Host: "my-virtual-cluster.api.server",
// 				Port: 6443,
// 			},
// 		},
// 	}

// 	return cluster, nestedControlPlane, nestedCluster
// }

// func createResources(c client.Client, namespace string) error {
// 	ctx := context.Background()
// 	cluster, nestedControlPlane, nestedCluster := defineResources(namespace)

// 	// Create Cluster
// 	if err := c.Create(ctx, cluster); err != nil {
// 		return fmt.Errorf("failed to create Cluster: %w", err)
// 	}
// 	fmt.Println("Cluster created successfully.")

// 	// Create NestedControlPlane
// 	if err := c.Create(ctx, nestedControlPlane); err != nil {
// 		return fmt.Errorf("failed to create NestedControlPlane: %w", err)
// 	}
// 	fmt.Println("NestedControlPlane created successfully.")

// 	// Create NestedCluster
// 	if err := c.Create(ctx, nestedCluster); err != nil {
// 		return fmt.Errorf("failed to create NestedCluster: %w", err)
// 	}
// 	fmt.Println("NestedCluster created successfully.")

// 	return nil
// }

// func readFromFileOrURL(fileName string) ([]byte, error) {
// 	var fileBytes []byte
// 	var err error

// 	if strings.HasPrefix(fileName, "http://") || strings.HasPrefix(fileName, "https://") {
// 		resp, err := http.Get(fileName)
// 		if err != nil {
// 			return nil, err
// 		}
// 		defer resp.Body.Close()

// 		fileBytes, err = ioutil.ReadAll(resp.Body)
// 		if err != nil {
// 			return nil, err
// 		}
// 	} else {
// 		fileBytes, err = ioutil.ReadFile(fileName)
// 		if err != nil {
// 			return nil, err
// 		}
// 		if len(fileBytes) == 0 {
// 			return nil, fmt.Errorf("file %s is empty", fileName)
// 		}
// 	}
// 	return fileBytes, nil
// }

func createVC(specpath string, outputPath string) error {
	//func (o *CreateOptions) Run() error {
	//	var vcclient vcclient.Interface

	f, err := k8stools.NewClientFactory()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to new client factory: %v", err)
		return fmt.Errorf("failed to new client factory: %v", err)
	}

	fileBytes, err := k8stools.ReadFromFileOrURL(specpath)
	if err != nil {
		return errors.Wrapf(err, "read \"%s\"", specpath)
	}

	vcclient, err := f.VirtualClusterClientSet()
	if err != nil {
		return err
	}

	vc := &tenancyv1alpha1.VirtualCluster{}
	codecs := serializer.NewCodecFactory(scheme.Scheme)
	if err = runtime.DecodeInto(codecs.UniversalDecoder(), fileBytes, vc); err != nil {
		return err
	}
	client, err := getClient()
	if err != nil {
		return err
	}
	kubecfgBytes, err := vccontroller.CreateVirtualCluster(client, vcclient, vc, &apiobjects.NoopTranscriptPrinter{})
	if err != nil {
		return err
	}

	// write tenant kubeconfig to outputPath.
	if err := os.WriteFile(filepath.Clean(outputPath), kubecfgBytes, 0600); err != nil { // #nosec G703 -- path comes from operator-provided CLI flags/environment of a dev/test tool
		return err
	}

	log.Printf("VirtualCluster %s/%s setup successfully\n", vc.Namespace, vc.Name)

	return nil
}

func main() {
	//	namespace := "default"

	// needs to args
	if len(os.Args) < 3 {
		log.Fatalf("Usage: %s <vc-spec-file> <output-kubeconfig-path>", os.Args[0])
		os.Exit(1)
	}

	vcspecpath := os.Args[1]
	outputpath := os.Args[2]

	if err := createVC(vcspecpath, outputpath); err != nil {
		log.Errorf("failed to create VC: %v", err)
		os.Exit(1)
	}

	// c, err := getClient()
	// if err != nil {
	// 	log.Errorf("unable to get Kubernetes client: %w", err)
	// 	os.Exit(1)
	// }

	// if err := createResources(c, namespace); err != nil {
	// 	//		setupLog.Error(err, "failed to create resources")
	// 	log.Errorf("failed to create resources: %w", err)
	// 	os.Exit(1)
	// }

	fmt.Println("All resources created successfully.")
}
