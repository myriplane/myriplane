// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package k8stools

// import (
// 	"context"
// 	"errors"
// 	"fmt"

// 	corev1 "k8s.io/api/core/v1"
// 	"k8s.io/apimachinery/pkg/types"
// 	"k8s.io/client-go/tools/clientcmd"
// 	"sigs.k8s.io/cluster-api-provider-nested/virtualcluster/pkg/syncer/conversion"
// 	"sigs.k8s.io/controller-runtime/pkg/client"

// 	tenancyv1alpha1 "sigs.k8s.io/cluster-api-provider-nested/virtualcluster/pkg/apis/tenancy/v1alpha1"
// 	netutil "sigs.k8s.io/cluster-api-provider-nested/virtualcluster/pkg/controller/util/net"
// )

// const (
// 	APIServerSvcName = "apiserver-svc"
// )

// // These function are originally pulled from the cluster-api-provider-nested project
// // https://github.com/kubernetes-sigs/cluster-api-provider-nested/virtualcluster/cmd/kubectl-vc/create.go

// // getAPISvcPort gets the apiserver service port if not specified
// func getAPISvcPort(svc *corev1.Service) (int, error) {
// 	if len(svc.Spec.Ports) == 0 {
// 		return 0, errors.New("no port is specified for apiserver service ")
// 	}
// 	if svc.Spec.Ports[0].TargetPort.IntValue() != 0 {
// 		return svc.Spec.Ports[0].TargetPort.IntValue(), nil
// 	}
// 	return int(svc.Spec.Ports[0].Port), nil
// }

// // getVcKubeConfig gets the kubeconfig of the virtual cluster
// func GetVcKubeConfig(cli client.Client, clusterNamespace, srtName string) ([]byte, error) {
// 	// kubeconfig of the tenant cluster is stored in meta cluster as a secret
// 	srt := &corev1.Secret{}
// 	err := cli.Get(context.TODO(),
// 		types.NamespacedName{
// 			Namespace: clusterNamespace,
// 			Name:      srtName,
// 		}, srt)
// 	if err != nil {
// 		return nil, fmt.Errorf("fail to get %s: %s", srtName, err)
// 	}
// 	// get the secret that stores the kubeconfig of the tenant cluster
// 	kcBytes, exist := srt.Data[srtName]
// 	if !exist {
// 		return nil, fmt.Errorf("fail to get secret data %s: %s", srtName, err)
// 	}
// 	return kcBytes, nil
// }

// // genKubeConfig generates the kubeconfig file for accessing the virtual cluster
// func GenVCKubeConfig(cli client.Client, vc *tenancyv1alpha1.VirtualCluster, cv *tenancyv1alpha1.ClusterVersion) ([]byte, error) {
// 	clusterNamespace := conversion.ToClusterKey(vc)
// 	kbCfgBytes, err := GetVcKubeConfig(cli, clusterNamespace, "admin-kubeconfig")
// 	if err != nil {
// 		return nil, err
// 	}

// 	kubecfg, err := clientcmd.NewClientConfigFromBytes(kbCfgBytes)
// 	if err != nil {
// 		return nil, err
// 	}

// 	apiSvcPort, err := getAPISvcPort(cv.Spec.APIServer.Service)
// 	if err != nil {
// 		return nil, err
// 	}

// 	// replace the server address in kubeconfig based on service type
// 	kubecfg, err = ReplaceServerAddr(kubecfg, cli, clusterNamespace, cv.Spec.APIServer.Service.Spec.Type, apiSvcPort)
// 	if err != nil {
// 		return nil, err
// 	}

// 	rawConfig, err := kubecfg.RawConfig()
// 	if err != nil {
// 		return nil, err
// 	}

// 	return clientcmd.Write(rawConfig)
// }

// // replaceServerAddr replace api server IP with the minikube gateway IP, and
// // disable TLS verification by removing the server CA
// func ReplaceServerAddr(kubecfg clientcmd.ClientConfig, cli client.Client, clusterNamespace string, svcType corev1.ServiceType, apiSvcPort int) (clientcmd.ClientConfig, error) {
// 	var newStr string
// 	switch svcType {
// 	case corev1.ServiceTypeNodePort:
// 		nodeIP, err := netutil.GetNodeIP(cli)
// 		if err != nil {
// 			return nil, err
// 		}
// 		svcNodePort, err := netutil.GetSvcNodePort(APIServerSvcName, clusterNamespace, cli)
// 		if err != nil {
// 			return nil, err
// 		}
// 		newStr = fmt.Sprintf("https://%s:%d", nodeIP, svcNodePort)
// 	case corev1.ServiceTypeLoadBalancer:
// 		externalIP, err := netutil.GetLBIP(APIServerSvcName, clusterNamespace, cli)
// 		if err != nil {
// 			return nil, err
// 		}
// 		newStr = fmt.Sprintf("https://%s:%d", externalIP, apiSvcPort)
// 	}

// 	rawConfig, err := kubecfg.RawConfig()
// 	if err != nil {
// 		return nil, err
// 	}
// 	for _, cluster := range rawConfig.Clusters {
// 		cluster.InsecureSkipTLSVerify = true
// 		cluster.CertificateAuthorityData = nil
// 		cluster.Server = newStr
// 	}

// 	return clientcmd.NewDefaultClientConfig(rawConfig, &clientcmd.ConfigOverrides{}), nil
// }
