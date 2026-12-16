// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package vc

import (
	"context"
	"fmt"
	"strings"
	"time"

	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/utils"
	"github.com/pkg/errors"
	tenancyv1alpha1 "github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/apis/tenancy/v1alpha1"
	vcclient "github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/client/clientset/versioned"
	kubeutil "github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/controller/util/kube"
	netutil "github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/controller/util/net"
	"github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/syncer/conversion"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

const (
	DEFAULT_CLUSTER_NAMESPACE_FOR_VC = "default"
	DEFAULT_DOMAIN_FOR_VC            = "cluster.local"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("VCCTRL", "VirtualCluster Controller")
	err := tenancyv1alpha1.AddToScheme(scheme.Scheme)
	if err != nil {
		panic(fmt.Sprintf("fail to initialize tenancyv1alpha1 scheme: %s", err.Error()))
		// err = log.WrapAndLogError("failed to add tenancy CRD types to scheme: %w", err)
		// return nil, err
	}

}

// getAPISvcPort gets the apiserver service port if not specified
func getAPISvcPort(svc *corev1.Service) (int, error) {
	if len(svc.Spec.Ports) == 0 {
		return 0, errors.New("no port is specified for apiserver service ")
	}
	if svc.Spec.Ports[0].TargetPort.IntValue() != 0 {
		return svc.Spec.Ports[0].TargetPort.IntValue(), nil
	}
	return int(svc.Spec.Ports[0].Port), nil
}

// retryIfNotFound retries to call `f` `retry` times if the returned error
// of `f` is `metav1.StatusReasonNotFound`
func retryIfNotFound(retry, retryPeriod int, f func() error) error {
	for retry >= 0 {
		if err := f(); err != nil {
			if apierrors.IsNotFound(err) && retry > 0 {
				retry--
				<-time.After(time.Duration(retryPeriod) * time.Second)
				continue
			}
			// if other err or having retried too many times
			return err
		}
		// success
		break
	}
	return nil
}

// retryWebhookValidation retries webhook calls with exponential backoff
// Handles connection refused and other webhook-related errors
func retryWebhookValidation(maxRetries int, baseDelay int, f func() error) error {
	for attempt := 0; attempt <= maxRetries; attempt++ {
		err := f()
		if err == nil {
			return nil
		}

		// Check if error is webhook-related
		if strings.Contains(err.Error(), "webhook") &&
			(strings.Contains(err.Error(), "connection refused") ||
				strings.Contains(err.Error(), "dial tcp") ||
				strings.Contains(err.Error(), "timeout")) {

			if attempt < maxRetries {
				delay := time.Duration(baseDelay<<attempt) * time.Second
				log.Warnf("Webhook validation failed (attempt %d/%d): %v, retrying in %v",
					attempt+1, maxRetries+1, err, delay)
				time.Sleep(delay)
				continue
			}
		}

		return err
	}
	return nil
}

func DeleteVirtualCluster(ctx context.Context, cli dynamic.Interface, vcName string) (err error) {
	gvr := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io",
		Version:  "v1alpha1",
		Resource: "virtualclusters",
	}

	// Name of the VirtualCluster you want to delete
	// VirtualClusters are often cluster-scoped, so no namespace. If namespace-scoped, specify it here.
	err = cli.Resource(gvr).Namespace("default").Delete(ctx, vcName, metav1.DeleteOptions{})
	if err != nil {
		log.Errorf("Error deleting VirtualCluster %s: %v", vcName, err)
		err = fmt.Errorf("error deleting VirtualCluster %s: %v", vcName, err)
	} else {
		log.Infof("Successfully deleted VirtualCluster %s\n", vcName)
	}
	return
}

func CreateVirtualCluster(cli client.Client, vccli vcclient.Interface, vc *tenancyv1alpha1.VirtualCluster, tra apiobjects.TranscriptPrinter) ([]byte, error) {
	cv, err := vccli.TenancyV1alpha1().ClusterVersions().Get(vc.Spec.ClusterVersionName, metav1.GetOptions{})
	if err != nil {
		tra.Errorf("required cluster version not found")
		return nil, errors.Wrapf(err, "required cluster version not found")
	}

	// fail early, if service type is not supported
	svcType := cv.Spec.APIServer.Service.Spec.Type
	if svcType != corev1.ServiceTypeNodePort &&
		svcType != corev1.ServiceTypeLoadBalancer &&
		svcType != corev1.ServiceTypeClusterIP {
		tra.Errorf("unsupported apiserver service type: %s", svcType)
		return nil, fmt.Errorf("unsupported apiserver service type: %s", svcType)
	}
	log.VDebugf(1, "TenancyV1alpha1().VirtualClusters(vc.Namespace).Create(%s)", vc.Name)

	err = retryWebhookValidation(3, 2, func() error {
		var createErr error
		vc, createErr = vccli.TenancyV1alpha1().VirtualClusters(vc.Namespace).Create(vc)
		return createErr
	})

	if err != nil {
		tra.Errorf("create virtual cluster: %+v", err)
		return nil, errors.Wrapf(err, "create virtual cluster")
	}
	ns := conversion.ToClusterKey(vc)
	log.VDebugf(1, "ToClusterKey(%s) == %s", vc.Name, ns)
	if err := retryIfNotFound(5, 2, func() error {
		tra.Printf("Waiting for etcd to be ready")
		return kubeutil.WaitStatefulSetReady(cli, ns, "etcd", tunables.PollStsTimeoutSec(), tunables.PollStsPeriodSec()) //tunables.pollStsTimeoutSec, pollStsPeriodSec)
	}); err != nil {
		tra.Errorf("cannot find sts/etcd in ns %s: %s", ns, err)
		return nil, fmt.Errorf("cannot find sts/etcd in ns %s: %s", ns, err)
	}
	tra.Printf("VC: etcd is ready")
	log.Debugf("VC: etcd is ready")

	if err := retryIfNotFound(5, 2, func() error {
		tra.Printf("Waiting for apiserver sts to be ready")
		return kubeutil.WaitStatefulSetReady(cli, ns, "apiserver", tunables.PollStsTimeoutSec(), tunables.PollStsPeriodSec())
	}); err != nil {
		tra.Errorf("cannot find sts/apiserver in ns %s: %s", ns, err)
		return nil, fmt.Errorf("cannot find sts/apiserver in ns %s: %s", ns, err)
	}
	tra.Printf("VC: apiserver is ready")
	log.Debugf("VC: apiserver is ready")

	if err := retryIfNotFound(5, 2, func() error {
		tra.Printf("Waiting for controller-manager sts to be ready")
		return kubeutil.WaitStatefulSetReady(cli, ns, "controller-manager", tunables.PollStsTimeoutSec(), tunables.PollStsPeriodSec())
	}); err != nil {
		tra.Errorf("cannot find sts/controller-manager in ns %s: %s", ns, err)
		return nil, fmt.Errorf("cannot find sts/controller-manager in ns %s: %s", ns, err)
	}
	tra.Printf("controller-manager is ready")
	log.Debugf("controller-manager is ready")
	log.Infof("Virtual cluster %s is ready", vc.Name)
	return GenKubeConfig(cli, vc, cv, tra)
}

func CreateOrUpdateClusterVersion(ctx context.Context, dynClient dynamic.Interface, clusterversionyaml string, pr apiobjects.TranscriptPrinter) error {
	// Parse YAML into an unstructured object
	obj := &unstructured.Unstructured{}
	if err := yaml.Unmarshal([]byte(clusterversionyaml), obj); err != nil {
		return fmt.Errorf("failed to unmarshal YAML: %w", err)
	}

	// Determine GVR
	// According to the YAML: group = tenancy.x-k8s.io, version = v1alpha1, kind = ClusterVersion
	// The plural typically follows a lowercase, pluralized form of the kind, e.g. clusterversions.
	gvr := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io",
		Version:  "v1alpha1",
		Resource: "clusterversions",
	}

	// ClusterVersion is likely cluster-scoped, so no namespace
	resourceClient := dynClient.Resource(gvr)

	name := obj.GetName()

	// Check if it exists
	current, err := resourceClient.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			// Create if not found
			_, createErr := resourceClient.Create(ctx, obj, metav1.CreateOptions{})
			if createErr != nil {
				if strings.HasSuffix(createErr.Error(), "already exists") {
					pr.Printf("Resource already exists: %s ..ok", name)
					log.Debugf("Resource already exists: %s", name)
					return nil
				}
				log.Errorf("Setting ClusterVersion object. Failed to create resource: %v", createErr)
				return fmt.Errorf("failed to create resource: %w", createErr)
			}
			log.Debugf("Created ClusterVersion/%s\n", name)
			return nil
		}
		log.Errorf("Failed to get resource: %v", err)
		return fmt.Errorf("failed to get resource: %w", err)
	} else {
		log.Debugf("ClusterVersion %s already exists", name)
		// If found, update it
		// Preserve the resourceVersion for optimistic concurrency
		obj.SetResourceVersion(current.GetResourceVersion())
		_, updateErr := resourceClient.Update(ctx, obj, metav1.UpdateOptions{})
		if updateErr != nil {
			if strings.Contains(updateErr.Error(), "modified") {
				// FIXME: temp workaround for issue #47 - Failed to update resource: Operation
				// cannot be fulfilled on clusterversions.tenancy.x-k8s.io "myrivc-sb1": the object has
				// been modified; please apply your changes to the latest version and try again"
				// correct solution is to get the object, do a comparison, and then uopdate the merged
				log.Warnf("Failed to update ClusterVersion %s: %v", name, updateErr)
				pr.Errorf("Failed to update ClusterVersion %s: %v", name, updateErr)
			} else {
				log.Errorf("Failed to update ClusterVersion %s: %v", name, updateErr)
				return fmt.Errorf("failed to update ClusterVersion %s: %w", name, updateErr)
			}
		} else {
			pr.Printf("Checked or Updated ClusterVersion/%s\n", name)
			log.Infof("Checked or Updated ClusterVersion/%s\n", name)
		}
	}

	return nil
}

// func TranformVCKubeConfig(cli client.Client, vc *tenancyv1alpha1.VirtualCluster, cv *tenancyv1alpha1.ClusterVersion) ([]byte, error) {
// 	kubecfg, err := clientcmd.NewClientConfigFromBytes(kbCfgBytes)
// 	if err != nil {
// 		return nil, err
// 	}

// 	apiSvcPort, err := getAPISvcPort(cv.Spec.APIServer.Service)
// 	if err != nil {
// 		return nil, err
// 	}

// 	// replace the server address in kubeconfig based on service type
// 	kubecfg, err = replaceServerAddr(kubecfg, cli, clusterNamespace, cv.Spec.APIServer.Service.Spec.Type, apiSvcPort)
// 	if err != nil {
// 		return nil, err
// 	}

// 	rawConfig, err := kubecfg.RawConfig()
// 	if err != nil {
// 		return nil, err
// 	}

// 	return clientcmd.Write(rawConfig)

// }

func GetVirtualClusterObj(dynClient dynamic.Interface, clusterNamespace string, vcName string) (ret *tenancyv1alpha1.VirtualCluster, err error) {
	// // Add tenancy CRD types to the scheme
	// err = tenancyv1alpha1.AddToScheme(scheme.Scheme)
	// if err != nil {
	// 	err = log.WrapAndLogError("failed to add tenancy CRD types to scheme: %w", err)
	// 	return nil, err
	// }

	// Define GroupVersionResources for 'VirtualCluster' and 'ClusterVersion'.
	virtualClusterGVR := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io", // Replace with the actual group
		Version:  "v1alpha1",         // Replace with the actual version
		Resource: "virtualclusters",  // Replace with the actual resource name
	}

	// List VirtualCluster resources.
	vcList, err := dynClient.Resource(virtualClusterGVR).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		err = log.WrapAndLogError("error listing VirtualCluster resources: %w", err)
		// fmt.Printf("Error listing VirtualCluster resources: %v\n", err)
		// os.Exit(1)
		return nil, err
	}

	// Cast VirtualCluster items.
	for _, item := range vcList.Items {
		vc, err := castToVirtualCluster(&item)
		if err != nil {
			err = log.WrapAndLogError("error casting to VirtualCluster: %w", err)
			return nil, err
		} else {
			log.Debugf("Found VirtualCluster: %s\n", vc.Name)
		}
		if vc.Namespace == clusterNamespace && vc.Name == vcName {
			return vc, nil
		}
	}
	return nil, fmt.Errorf("VirtualClusterObj %s not found in %s", vcName, clusterNamespace)
}

func GetClusterVersionObj(dynClient dynamic.Interface, clusterversionname string) (ret *tenancyv1alpha1.ClusterVersion, err error) {
	clusterVersionGVR := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io", // Replace with the actual group
		Version:  "v1alpha1",         // Replace with the actual version
		Resource: "clusterversions",  // Replace with the actual resource name
	}

	// List ClusterVersion resources.
	cvList, err := dynClient.Resource(clusterVersionGVR).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		err = log.WrapAndLogError("error listing ClusterVersion resources: %w", err)
		return nil, err
		// fmt.Printf("Error listing ClusterVersion resources: %v\n", err)
		// os.Exit(1)
	}
	var cv *tenancyv1alpha1.ClusterVersion
	// Cast ClusterVersion items.
	for _, item := range cvList.Items {
		cv, err = castToClusterVersion(&item)
		if err != nil {
			_ = log.WrapAndLogError("Error casting to ClusterVersion: %v\n", err)
			continue
		} else {
			fmt.Printf("Found ClusterVersion: %s\n", cv.Name)
		}
		if cv.Name == clusterversionname {
			return cv, nil
		}
	}
	return nil, fmt.Errorf("ClusterVersion %s not found", clusterversionname)
}

// Given a list of know VirtualCluster names, this return a map of VirtualCluster objects
// of the type tenancyv1alpha1.VirtualCluster
func GetVCObjs(dynClient dynamic.Interface, vcName []string) (ret map[string]*tenancyv1alpha1.VirtualCluster, err error) {
	ret = make(map[string]*tenancyv1alpha1.VirtualCluster)

	//	err = tenancyv1alpha1.AddToScheme(scheme.Scheme)
	// if err != nil {
	// 	err = log.WrapAndLogError("failed to add tenancy CRD types to scheme: %w", err)
	// 	return nil, err
	// }

	// Define GroupVersionResources for 'VirtualCluster' and 'ClusterVersion'.
	virtualClusterGVR := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io", // Replace with the actual group
		Version:  "v1alpha1",         // Replace with the actual version
		Resource: "virtualclusters",  // Replace with the actual resource name
	}

	// List VirtualCluster resources.
	vcList, err := dynClient.Resource(virtualClusterGVR).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		err = fmt.Errorf("error listing VirtualCluster resources: %w", err)
		// fmt.Printf("Error listing VirtualCluster resources: %v\n", err)
		// os.Exit(1)
	}

	if vcList != nil {
		for _, item := range vcList.Items {
			vc, err := castToVirtualCluster(&item)
			if err != nil {
				_ = log.WrapAndLogError("Error casting to ClusterVersion: %v\n", err)
				continue
			} else {
				log.Debugf("Found ClusterVersion: %s\n", vc.Name)
			}
			for _, vcname := range vcName {
				if vc.Name == vcname {
					ret[vcname] = vc
				}
			}
		}
	} else {
		log.Warnf("GetVCObjs: No virtual clusters found")
	}
	return
}

func GetClusterVersionObjs(dynclient dynamic.Interface, cvName []string) (ret map[string]*tenancyv1alpha1.ClusterVersion, err error) {
	ret = make(map[string]*tenancyv1alpha1.ClusterVersion)

	// err = tenancyv1alpha1.AddToScheme(scheme.Scheme)
	// if err != nil {
	// 	err = log.WrapAndLogError("failed to add tenancy CRD types to scheme: %w", err)
	// 	return nil, err
	// }

	// Define GroupVersionResources for 'VirtualCluster' and 'ClusterVersion'.
	virtualClusterGVR := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io", // Replace with the actual group
		Version:  "v1alpha1",         // Replace with the actual version
		Resource: "clusterversions",  // Replace with the actual resource name
	}

	// List VirtualCluster resources.
	cvList, err := dynclient.Resource(virtualClusterGVR).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		err = log.WrapAndLogError("error listing ClusterVersion resources: %w", err)
		return nil, err
	}

	if cvList != nil {
		for _, item := range cvList.Items {
			cv, err := castToClusterVersion(&item)
			if err != nil {
				log.Errorf("Error casting to ClusterVersion: %v\n", err)
			} else {
				log.Debugf("Found ClusterVersion: %s\n", cv.Name)
			}
			for _, cvname := range cvName {
				if cv.Name == cvname {
					ret[cvname] = cv
				}
			}
		}
		return ret, nil
	} else {
		log.Debugf("No ClusterVersion list")
	}
	// We end up here if cvList is nil
	return nil, nil
}

// castToVirtualCluster attempts to cast an unstructured object into a VirtualCluster.
func castToVirtualCluster(obj *unstructured.Unstructured) (*tenancyv1alpha1.VirtualCluster, error) {
	vc := &tenancyv1alpha1.VirtualCluster{}
	err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, vc)
	if err != nil {
		return nil, fmt.Errorf("failed to cast to VirtualCluster: %w", err)
	}
	return vc, nil
}

// castToClusterVersion attempts to cast an unstructured object into a ClusterVersion.
func castToClusterVersion(obj *unstructured.Unstructured) (*tenancyv1alpha1.ClusterVersion, error) {
	cv := &tenancyv1alpha1.ClusterVersion{}
	err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, cv)
	if err != nil {
		return nil, fmt.Errorf("failed to cast to ClusterVersion: %w", err)
	}
	return cv, nil
}

// func GenVCKubeConfig(cli client.Client, vc *tenancyv1alpha1.VirtualCluster, cv *tenancyv1alpha1.ClusterVersion) ([]byte, error) {
// 	return genKubeConfig(cli, vc, cv)
// }

// Just like GenJetKubeConfig, but only generates the kubeconfig if the checksum is different
// than the existingchecksum. If they are the same, it return 'same' as true and *nothing* else
func GenKubeConfigIfNew(cli client.Client, existingchecksum uint64, vc *tenancyv1alpha1.VirtualCluster, cv *tenancyv1alpha1.ClusterVersion) (same bool, ret []byte, err error) {
	clusterNamespace := conversion.ToClusterKey(vc)
	kbCfgBytes, err := GetVcKubeConfig(cli, clusterNamespace, "admin-kubeconfig")
	if err != nil {
		return false, nil, err
	}

	kubecfg, err := clientcmd.NewClientConfigFromBytes(kbCfgBytes)
	if err != nil {
		return false, nil, err
	}
	check := utils.FastHash(kbCfgBytes)
	if check == existingchecksum {
		return true, nil, nil
	}
	apiSvcPort, err := getAPISvcPort(cv.Spec.APIServer.Service)
	if err != nil {
		return false, nil, err
	}

	// replace the server address in kubeconfig based on service type
	kubecfg, err = replaceServerAddr(kubecfg, cli, clusterNamespace, cv.Spec.APIServer.Service.Spec.Type, apiSvcPort)
	if err != nil {
		return false, nil, err
	}

	rawConfig, err := kubecfg.RawConfig()
	if err != nil {
		return false, nil, err
	}

	ret, err = clientcmd.Write(rawConfig)
	return
}

// genKubeConfig generates the kubeconfig file for accessing the virtual cluster
func GenKubeConfig(cli client.Client, vc *tenancyv1alpha1.VirtualCluster, cv *tenancyv1alpha1.ClusterVersion, tra apiobjects.TranscriptPrinter) ([]byte, error) {
	tra.Printf("generating kubeconfig")
	clusterNamespace := conversion.ToClusterKey(vc)
	kbCfgBytes, err := GetVcKubeConfig(cli, clusterNamespace, "admin-kubeconfig")
	if err != nil {
		tra.Errorf("failed to get kubeconfig: %+v", err)
		return nil, err
	}

	kubecfg, err := clientcmd.NewClientConfigFromBytes(kbCfgBytes)
	if err != nil {
		tra.Errorf("failed to create client config from bytes: %+v", err)
		return nil, err
	}

	apiSvcPort, err := getAPISvcPort(cv.Spec.APIServer.Service)
	if err != nil {
		tra.Errorf("failed to get api service port: %+v", err)
		return nil, err
	}

	// replace the server address in kubeconfig based on service type
	kubecfg, err = replaceServerAddr(kubecfg, cli, clusterNamespace, cv.Spec.APIServer.Service.Spec.Type, apiSvcPort)
	if err != nil {
		// Treat missing apiserver service as transient: log as info in transcript
		if apierrors.IsNotFound(err) || strings.Contains(err.Error(), tunables.VcAPIServerSvcName()) {
			tra.Printf("waiting for %s service: %v", tunables.VcAPIServerSvcName(), err)
		} else {
			tra.Errorf("failed to replace server address: %+v", err)
		}
		return nil, err
	}

	rawConfig, err := kubecfg.RawConfig()
	if err != nil {
		tra.Errorf("failed to get raw config: %+v", err)
		return nil, err
	}

	return clientcmd.Write(rawConfig)
}

// getVcKubeConfig gets the kubeconfig of the virtual cluster
func GetVcKubeConfig(cli client.Client, clusterNamespace, srtName string) ([]byte, error) {
	// kubeconfig of the tenant cluster is stored in meta cluster as a secret
	srt := &corev1.Secret{}
	err := cli.Get(context.TODO(),
		types.NamespacedName{
			Namespace: clusterNamespace,
			Name:      srtName,
		}, srt)
	if err != nil {
		return nil, fmt.Errorf("fail to get %s: %s", srtName, err)
	}
	// get the secret that stores the kubeconfig of the tenant cluster
	kcBytes, exist := srt.Data[srtName]
	if !exist {
		return nil, fmt.Errorf("fail to get secret data %s: %s", srtName, err)
	}
	return kcBytes, nil
}

// replaceServerAddr replace api server IP with the minikube gateway IP, and
// disable TLS verification by removing the server CA
func replaceServerAddr(kubecfg clientcmd.OverridingClientConfig, cli client.Client, clusterNamespace string, svcType corev1.ServiceType, apiSvcPort int) (clientcmd.OverridingClientConfig, error) {
	var newStr string
	switch svcType {
	case corev1.ServiceTypeNodePort:
		nodeIP, err := netutil.GetNodeIP(cli)
		if err != nil {
			return nil, err
		}
		svcNodePort, err := netutil.GetSvcNodePort(tunables.VcAPIServerSvcName(), clusterNamespace, cli)
		if err != nil {
			return nil, err
		}
		newStr = fmt.Sprintf("https://%s:%d", nodeIP, svcNodePort)
	case corev1.ServiceTypeLoadBalancer:
		externalIP, err := netutil.GetLBIP(tunables.VcAPIServerSvcName(), clusterNamespace, cli)
		if err != nil {
			return nil, err
		}
		newStr = fmt.Sprintf("https://%s:%d", externalIP, apiSvcPort)
	}

	rawConfig, err := kubecfg.RawConfig()
	if err != nil {
		return nil, err
	}
	for _, cluster := range rawConfig.Clusters {
		cluster.InsecureSkipTLSVerify = true
		cluster.CertificateAuthorityData = nil
		cluster.Server = newStr
	}

	return clientcmd.NewDefaultClientConfig(rawConfig, &clientcmd.ConfigOverrides{}), nil
}

// TODO cache clients
func DeployK8sYAMLOnVC(vc *apiobjects.VC, deployYAMLData []byte) (err error) {
	// get the kubeconfig for the virtual cluster
	if len(vc.Kubeconfig) == 0 {
		return fmt.Errorf("no kubeconfig for virtual cluster")
	}

	// Decode YAML to an Unstructured object
	deploymentObj := &unstructured.Unstructured{}
	err = yaml.Unmarshal(deployYAMLData, deploymentObj)
	if err != nil {
		return fmt.Errorf("error unmarshalling yaml deployment data: %v", err)
	}

	// Extract the namespace from the deployment YAML, default to "default" if not set
	namespace := deploymentObj.GetNamespace()
	if namespace == "" {
		namespace = "default"
	}

	deploymentName := deploymentObj.GetName()
	if deploymentName == "" {
		log.Fatalf("Deployment name not found in the K8s deployment YAML")
		return fmt.Errorf("deployment name not found in the deployment K8s YAML")
	}

	// Build rest config from kubeconfig bytes
	kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
	if err != nil {
		log.Fatalf("Failed to create rest config: %v", err)
		return fmt.Errorf("error creating rest config for virtual cluster: %v", err)
	}

	// Create Kubernetes client
	clientset, err := kubernetes.NewForConfig(kubeconfig)
	if err != nil {
		log.Fatalf("Failed to create Kubernetes client: %v", err)
		return fmt.Errorf("error creating Kubernetes client for virtual cluster: %v", err)
	}

	// Create Dynamic client for applying YAML
	dynamicClient, err := dynamic.NewForConfig(kubeconfig)
	if err != nil {
		log.Fatalf("Failed to create dynamic client: %v", err)
		return fmt.Errorf("error creating dynamic client for virtual cluster: %v", err)
	}

	// Get the GVR (GroupVersionResource) for Deployment
	gvr := appsv1.SchemeGroupVersion.WithResource("deployments")
	_, err = dynamicClient.Resource(gvr).Namespace(namespace).Create(context.TODO(), deploymentObj, metav1.CreateOptions{})
	if err != nil {
		log.Fatalf("Failed to apply deployment: %v", err)
		return fmt.Errorf("error applying deployment to VC %s: %v", vc.Name, err)
	}
	log.Infof("Deployment applied successfully to VC %s", vc.Name)

	if isK8sDeploymentRunning(clientset, namespace, deploymentName) {
		log.Infof("Deployment %s for VC %s in namespace %s is running properly.\n", vc.Name, deploymentName, namespace)
	} else {
		fmt.Printf("Deployment %s for VC %s in namespace %s is not running properly.\n", vc.Name, deploymentName, namespace)
	}

	return nil
}

// func DeployMultipartYamlOnVc(vc *apiobjects.VC, deployYAMLData string, dodelete bool) (newobjects map[string]*apiobjects.TrackedK8SObj, deletedobjects map[string]struct{}, errs []error) {
// 	// TOOO cache clients

// 	// Build rest config from kubeconfig bytes
// 	kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
// 	if err != nil {
// 		log.Errorf("Failed to create rest config: %v", err)
// 		return nil, nil, []error{fmt.Errorf("error creating rest config for virtual cluster: %v", err)}
// 	}

// 	// Create Kubernetes client
// 	// clientset, err := kubernetes.NewForConfig(kubeconfig)
// 	// if err != nil {
// 	// 	log.Fatalf("Failed to create Kubernetes client: %v", err)
// 	// 	return fmt.Errorf("error creating Kubernetes client for virtual cluster: %v", err)
// 	// }

// 	// Create Dynamic client for applying YAML
// 	dynClient, err := dynamic.NewForConfig(kubeconfig)
// 	if err != nil {
// 		log.Errorf("Failed to create dynamic client: %v", err)
// 		return nil, nil, []error{fmt.Errorf("error creating dynamic client for virtual cluster: %v", err)}
// 	}

// 	// -----------------------------------------------------
// 	// Strip lines beginning with '#' to remove comments
// 	// -----------------------------------------------------
// 	cleanedYAML := utils.StripCommentLinesOfYaml(deployYAMLData)

// 	// 3) Split the YAML on '---' to handle multiple documents
// 	docs := strings.Split(cleanedYAML, "---")
// 	decUnstructured := yamlserializer.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)

// 	// We'll store all decoded objects in a slice so that we can:
// 	// - create/update in the original order
// 	// - if deleting, delete in *reverse* order
// 	var objects []*unstructured.Unstructured
// 	errs = make([]error, 0)

// 	for _, doc := range docs {
// 		doc = strings.TrimSpace(doc)
// 		if doc == "" {
// 			continue
// 		}

// 		obj := &unstructured.Unstructured{}
// 		_, gvk, decodeErr := decUnstructured.Decode([]byte(doc), nil, obj)
// 		if decodeErr != nil {
// 			log.Errorf("Skipping invalid doc: %v\n", decodeErr)
// 			errs = append(errs, fmt.Errorf("Skipping invalid doc: %v\n", decodeErr))
// 			continue
// 		}

// 		obj.SetGroupVersionKind(*gvk)
// 		objects = append(objects, obj)
// 	}

// 	if dodelete {
// 		// DELETE in reverse order
// 		for i := len(objects) - 1; i >= 0; i-- {
// 			k8stools.DeleteObj(dynClient, objects[i])
// 		}
// 	} else {
// 		newobjects = make(map[string]*apiobjects.TrackedK8SObj)
// 		// CREATE/UPDATE in forward order
// 		for _, obj := range objects {
// 			trans := &apiobjects.Transcript{}
// 			transa := apiobjects.TranscriptAttach(trans)
// 			newo, trackname, err := ctltools.CreateOrUpdateObj(dynClient, obj, transa)
// 			if err != nil {
// 				log.Errorf("Failed to create or update object %s: %v", trackname, err)
// 				errs = append(errs, fmt.Errorf("Failed to create or update object %s: %v", trackname, err))
// 				continue
// 			} else {
// 				//				newo.
// 				// if newo == nil {
// 				// 	panic("newo is nil")
// 				// }
// 				newobjects[trackname] = newo
// 			}
// 		}
// 	}
// 	return
// }

// TODO cache clients
func DeleteK8sDeploymentOnVC(vc *apiobjects.VC, deployYAMLData []byte) (err error) {
	// Get the kubeconfig for the virtual cluster
	if len(vc.Kubeconfig) == 0 {
		return fmt.Errorf("no kubeconfig for virtual cluster")
	}

	// Decode YAML to an Unstructured object
	deploymentObj := &unstructured.Unstructured{}
	err = yaml.Unmarshal(deployYAMLData, deploymentObj)
	if err != nil {
		return fmt.Errorf("error unmarshalling YAML deployment data: %v", err)
	}

	// Extract the namespace from the deployment YAML, default to "default" if not set
	namespace := deploymentObj.GetNamespace()
	if namespace == "" {
		namespace = "default"
	}

	deploymentName := deploymentObj.GetName()
	if deploymentName == "" {
		return fmt.Errorf("deployment name not found in the deployment YAML")
	}

	// Build REST config from kubeconfig bytes
	kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
	if err != nil {
		return fmt.Errorf("error creating REST config for virtual cluster: %v", err)
	}

	// Create Dynamic client for deleting the deployment
	dynamicClient, err := dynamic.NewForConfig(kubeconfig)
	if err != nil {
		return fmt.Errorf("error creating dynamic client for virtual cluster: %v", err)
	}

	// Get the GVR (GroupVersionResource) for Deployment
	gvr := appsv1.SchemeGroupVersion.WithResource("deployments")

	// Delete the Deployment
	err = dynamicClient.Resource(gvr).Namespace(namespace).Delete(context.TODO(), deploymentName, metav1.DeleteOptions{})
	if err != nil {
		return fmt.Errorf("error deleting deployment from VC %s: %v", vc.Name, err)
	}
	log.Infof("Deployment %s deleted successfully from VC %s", deploymentName, vc.Name)

	return nil
}

// Check if deployment is running
func isK8sDeploymentRunning(clientset *kubernetes.Clientset, namespace, deploymentName string) bool {
	var deployment *appsv1.Deployment
	err := retry.OnError(retry.DefaultRetry, func(err error) bool {
		return true
	}, func() error {
		deploy, err := clientset.AppsV1().Deployments(namespace).Get(context.TODO(), deploymentName, metav1.GetOptions{})
		deployment = deploy
		return err
	})
	if err != nil {
		log.Fatalf("Failed to get deployment: %v", err)
	}

	desiredReplicas := *deployment.Spec.Replicas
	availableReplicas := deployment.Status.AvailableReplicas

	return desiredReplicas == availableReplicas
}

// func GetKubeConfigForVC(vc *tenancyv1alpha1.VirtualCluster) (kubeconfig []byte, err error) {
// 	cv, err := GetVCVersionObj(vc.Spec.ClusterVersionName)
// 	if err != nil {
// 		return nil, fmt.Errorf("error getting cluster version: %v", err)
// 	}
// 	cluster, err := GetClusterObj(vc.Spec.Cluster)
// 	if err != nil {
// 		return nil, fmt.Errorf("error getting cluster: %v", err)
// 	}
// 	return GetKubeConfigForCluster(cluster, cv)
// }

// func GetKubeConfigForCluster(cluster *tenancyv1alpha1.Cluster, cv *tenancyv1alpha1.ClusterVersion) (kubeconfig []byte, err error) {
// 	// get the kubeconfig for the cluster
// 	kubeconfig, err = GetKubeConfigForClusterName

// // this connects to a VC and checks the status of one or more TrackedK8sObjs
// // The checkthis map is a map of localname to globalname, which is typically the .Tracking field
// // of apiobjects.VC. The function will check each objects in the list, and then update the
// // TrackedK8sOb status - saving it to the database.
// // If the all objects are ok, then the overallstatus is TRAKCK8S_OK, if one is pending then its
// // TRACK8S_PENDING, and if one is failed then its TRACK8S_FAILED, and so forth.
// // if 'checkthis' is nil, then all objects in the VC are checked
// func CheckTrackedK8sStatusForVc(vc *apiobjects.VC, checkthis map[string]string) (overallstatus string, results map[string]*apiobjects.TrackedStatus, errs []error) {
// 	// get the kubeconfig for the virtual cluster
// 	if len(vc.Kubeconfig) == 0 {
// 		return "", nil, []error{fmt.Errorf("no kubeconfig for virtual cluster")}
// 	}

// 	kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
// 	if err != nil {
// 		log.Errorf("Failed to create rest config: %v", err)
// 		return "", nil, []error{fmt.Errorf("error creating rest config for virtual cluster: %v", err)}
// 	}

// 	if checkthis == nil {
// 		checkthis = vc.Tracking
// 	}

// 	// Create Dynamic client for applying YAML
// 	dynClient, err := dynamic.NewForConfig(kubeconfig)
// 	if err != nil {
// 		log.Errorf("Failed to create dynamic client: %v", err)
// 		return "", nil, []error{fmt.Errorf("error creating dynamic client for virtual cluster: %v", err)}
// 	}

// 	for _, globalname := range checkthis {
// 		// check that globalname matches VC by pulling out the vc name and cluster uuid
// 		clusteruuid, vcname, _, _, _, err2 := apiobjects.DecodeTrackK8sGlobalIndexName(globalname)
// 		if err2 != nil {
// 			log.Errorf(" CheckTrackedK8sStatusForVc: error decoding globalname: %v", err)
// 			continue
// 		}
// 		if clusteruuid != vc.ClusterUuid {
// 			log.Errorf(" CheckTrackedK8sStatusForVc: error decoding globalname: clusteruuid mismatch ('checkthis' should only be for one VC) %s vs %s", clusteruuid, vc.ClusterUuid)
// 			continue
// 		}
// 		if vcname != vc.Name {
// 			log.Errorf(" CheckTrackedK8sStatusForVc: error decoding globalname: vcname mismatch ('checkthis' should only be for one VC) %s vs %s", vcname, vc.Name)
// 			continue
// 		}
// 		var tracked *apiobjects.TrackedK8SObj
// 		// lookup the TrackedK8SObj in the DB - by its global index name
// 		err2 = apiobjects.MutateOrNewTrackedK8sObjById(globalname, func(k string, obj *apiobjects.TrackedK8SObj) (error, bool, *apiobjects.TrackedK8SObj) {
// 			if obj != nil {
// 				tracked = obj
// 				// mark as checking - so another myriplane instance ignore us
// 				obj.DeploymentStatus = apiobjects.TRACK8S_CHECKING
// 				obj.Updated = int64(time.Now().UnixNano())
// 				return nil, false, nil
// 			}
// 			return nil, false, nil
// 		})
// 		if err2 != nil {
// 			log.Errorf(" CheckTrackedK8sStatusForVc (%s): error updating tracked object: %v", globalname, err)
// 			continue
// 		}
// 		if tracked == nil {
// 			log.Errorf(" CheckTrackedK8sStatusForVc (%s): error updating tracked object: nil", globalname)
// 			continue
// 		}

// 		if results == nil {
// 			results = make(map[string]*apiobjects.TrackedStatus)
// 		}

// 		// check the object with K8s API
// 		gvk := schema.GroupVersionKind{
// 			Group:   tracked.Group,      // You need to ensure TrackedK8SObj has these fields or you have another way to reconstruct the group, version
// 			Version: tracked.K8Sversion, // from your code, you might need to parse or store them differently
// 			Kind:    tracked.Kind,
// 		}

// 		// Convert GVK to GVR
// 		gvr, _, gvrErr := ctltools.GvkToGVR(gvk)
// 		if gvrErr != nil {
// 			log.Errorf("Skipping object %s: GvkToGVR failed: %v", tracked.Name, gvrErr)
// 			errs = append(errs, fmt.Errorf("gvk error on %s: GvkToGVR failed: %v", tracked.Name, gvrErr))
// 			continue
// 		}

// 		// Choose resource interface (namespaced or cluster-scoped)
// 		var resourceIf dynamic.ResourceInterface
// 		if ctltools.IsNamespaced(gvr) {
// 			if tracked.Namespace == "" {
// 				// Default to "default" if needed
// 				tracked.Namespace = "default"
// 			}
// 			resourceIf = dynClient.Resource(gvr).Namespace(tracked.Namespace)
// 		} else {
// 			resourceIf = dynClient.Resource(gvr)
// 		}

// 		// create a context with a timeout
// 		ctx, cancel := context.WithTimeout(context.Background(), tunables.DefaultK8sAPITimeoutForVC())
// 		defer cancel()

// 		// Fetch the object
// 		existing, getErr := resourceIf.Get(ctx, tracked.Name, metav1.GetOptions{})
// 		if getErr != nil {
// 			log.Debugf("Could not find %s/%s (%s): %v", tracked.Namespace, tracked.Name, tracked.Kind, getErr)
// 			// You can refine this logic — for instance, check if the error is a NotFound error.
// 			// For demonstration, we mark it as error or not found:
// 			tracked.DeploymentStatus = apiobjects.TRACK8S_MISSING
// 			continue
// 		}

// 		trackedstatus := &apiobjects.TrackedStatus{
// 			Seen: int64(time.Now().UnixNano()),
// 		}

// 		results[globalname] = trackedstatus
// 		if tracked.Status != nil {
// 			tracked.PreviousStatus = tracked.Status
// 			tracked.Status = trackedstatus
// 		}
// 		// If we get here, the object exists
// 		log.Debugf("Found %s/%s (%s)", tracked.Namespace, tracked.Name, tracked.Kind)

// 		conds := parseStatusConditions(existing)
// 		tracked.Status.Conditions = conds

// 		// parse phase
// 		phase := parseStatusPhase(existing)
// 		tracked.Status.Phase = phase

// 		parseReplicaInfo(existing, tracked.Status)

// 		if isTrackedOkStatus(tracked) {
// 			tracked.DeploymentStatus = apiobjects.TRACK8S_OK
// 		} else if isObjectPending(tracked) {
// 			tracked.DeploymentStatus = apiobjects.TRACK8S_PENDING
// 		} else if isObjectFailed(tracked) {
// 			tracked.DeploymentStatus = apiobjects.TRACK8S_FAILED
// 		} else {
// 			tracked.DeploymentStatus = apiobjects.TRACK8S_UNCLEAR
// 		}

// 		err2 = apiobjects.MutateOrNewTrackedK8sObjById(globalname, func(k string, obj *apiobjects.TrackedK8SObj) (error, bool, *apiobjects.TrackedK8SObj) {
// 			// just replace the old object with this new one
// 			tracked.Updated = int64(time.Now().UnixNano())
// 			return nil, false, tracked
// 		})

// 	}
// 	return
// }

// // parse data to see if replica information is available
// func parseReplicaInfo(u *unstructured.Unstructured, tr *apiobjects.TrackedStatus) {
// 	specReplicas, specFound, _ := unstructured.NestedInt64(u.Object, "spec", "replicas")
// 	readyReplicas, statusFound, _ := unstructured.NestedInt64(u.Object, "status", "readyReplicas")

// 	if specFound {
// 		tr.Replicas = &specReplicas
// 	}

// 	if statusFound {
// 		tr.ReadyReplicas = &readyReplicas
// 	}
// }

// // parseStatusConditions tries to parse .status.conditions from an unstructured Kubernetes object
// func parseStatusConditions(u *unstructured.Unstructured) (ret []*apiobjects.K8SCondition) {

// 	// Attempt to get the slice under "status.conditions"
// 	conditions, found, err := unstructured.NestedSlice(u.Object, "status", "conditions")
// 	if !found || err != nil {
// 		// Not all resource types have conditions
// 		return nil
// 	}

// 	ret = make([]*apiobjects.K8SCondition, 0, 1)

// 	for _, item := range conditions {
// 		// Each condition is expected to be a map[string]interface{} with keys like type/status/reason/message
// 		condMap, ok := item.(map[string]interface{})
// 		if !ok {
// 			continue
// 		}

// 		c := &apiobjects.K8SCondition{}
// 		if t, found, _ := unstructured.NestedString(condMap, "type"); found {
// 			c.Type = t
// 		}
// 		if s, found, _ := unstructured.NestedString(condMap, "status"); found {
// 			c.Status = s
// 		}
// 		if r, found, _ := unstructured.NestedString(condMap, "reason"); found {
// 			c.Reason = r
// 		}
// 		if msg, found, _ := unstructured.NestedString(condMap, "message"); found {
// 			c.Message = msg
// 		}

// 		// lastTransitionTime is usually a string in RFC 3339 format
// 		if ltt, found, _ := unstructured.NestedString(condMap, "lastTransitionTime"); found {
// 			// Optionally parse to validate it's a timestamp
// 			// If parse fails, keep the raw string
// 			if t, err := time.Parse(time.RFC3339, ltt); err == nil {
// 				c.LastTransitionTime = t.UnixNano()
// 			} else {
// 				log.Warnf("Could not parse lastTransitionTime")
// 				c.LastTransitionTime = 0
// 			}
// 		}

// 		ret = append(ret, c)
// 	}
// 	return
// }

// // parseStatusPhase is an example helper that tries to read "status.phase".
// // This is most often relevant for Pods, but some other resources also use "phase".
// func parseStatusPhase(u *unstructured.Unstructured) string {
// 	phase, found, _ := unstructured.NestedString(u.Object, "status", "phase")
// 	if found {
// 		return phase
// 	}
// 	return "" // Not all resources have a 'phase'
// }

// func isTrackedOkStatus(tr *apiobjects.TrackedK8SObj) bool {
// 	switch strings.ToLower(tr.Kind) {
// 	case "pod":
// 		return checkPodReady(tr)
// 	case "deployment":
// 		return checkDeploymentReady(tr)
// 	case "statefulset":
// 		return checkStatefulSetReady(tr)
// 	// You could add more logic for DaemonSet, CronJob, etc.
// 	default:
// 		// If there's no specialized logic, fallback to a generic conditions check:
// 		return genericConditionsReady(tr)
// 	}
// }

// func isObjectPending(tr *apiobjects.TrackedK8SObj) bool {
// 	// Compare in lower case or exact match, depending on how your code handles these strings
// 	switch strings.ToLower(tr.Kind) {
// 	case "pod":
// 		return checkPodPending(tr)
// 	case "deployment":
// 		return checkDeploymentPending(tr)
// 	case "statefulset":
// 		return checkStatefulSetPending(tr)
// 	default:
// 		return genericIsPending(tr)
// 	}
// }

// func isObjectFailed(tr *apiobjects.TrackedK8SObj) bool {
// 	switch strings.ToLower(tr.Kind) {
// 	case "pod":
// 		return checkPodFailed(tr)
// 	case "deployment":
// 		return checkDeploymentFailed(tr)
// 	case "statefulset":
// 		return checkStatefulSetFailed(tr)
// 	default:
// 		return genericIsFailed(tr)
// 	}
// }

// // checkPodPending returns true if the Pod’s Phase is "Pending"
// func checkPodPending(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil {
// 		return false
// 	}
// 	return tr.Status.Phase == "Pending"
// }

// // checkPodFailed returns true if the Pod’s Phase is "Failed"
// func checkPodFailed(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil {
// 		return false
// 	}
// 	return tr.Status.Phase == "Failed"
// }

// // isObjectOkStatus inspects an unstructured Kubernetes object plus its conditions
// // to decide if it's considered "ready" or "fully deployed."
// // func isObjectOkStatus(tr *apiobjects.TrackedK8SObj) bool {
// // 	switch strings.ToLower(tr.Kind) {
// // 	case "pod":
// // 		return checkPodReady(u, conditions)
// // 	case "deployment":
// // 		return checkDeploymentReady(u, conditions)
// // 	case "statefulset":
// // 		return checkStatefulSetReady(u, conditions)
// // 	// You could add more logic for DaemonSet, CronJob, etc.
// // 	default:
// // 		// If there's no specialized logic, fallback to a generic conditions check:
// // 		return genericConditionsReady(conditions)
// // 	}
// // }

// // checkPodReady returns true if Pod's phase == "Running" and it has a condition Ready==True.
// func checkPodReady(tr *apiobjects.TrackedK8SObj) bool {
// 	// phase, found, _ := unstructured.NestedString(u.Object, "status", "phase")
// 	// if !found || phase != "Running" {
// 	//     return false
// 	// }
// 	if tr.Status == nil {
// 		return false
// 	}

// 	if tr.Status.Phase != "Running" {
// 		return false
// 	}

// 	conds := tr.Status.Conditions

// 	// Also ensure there's a condition type=Ready, status=True
// 	for _, c := range conds {
// 		if c.Type == "Ready" && c.Status == "True" {
// 			return true
// 		}
// 	}
// 	return false
// }

// // checkDeploymentReady returns true if there's a condition type=Available and status=True
// // or if spec.replicas == status.readyReplicas, etc.
// func checkDeploymentReady(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil {
// 		return false
// 	}
// 	conds := tr.Status.Conditions
// 	// Option 1: Condition-based approach
// 	for _, c := range conds {
// 		if c.Type == "Available" && c.Status == "True" {
// 			return true
// 		}
// 	}

// 	// Option 2: Replica-based approach
// 	// spec.replicas vs status.availableReplicas
// 	// specReplicas, specFound, _ := unstructured.NestedInt64(u.Object, "spec", "replicas")
// 	// readyReplicas, statusFound, _ := unstructured.NestedInt64(u.Object, "status", "readyReplicas")
// 	// if specFound && statusFound && specReplicas == readyReplicas && specReplicas > 0 {
// 	// 	return true
// 	// }
// 	if tr.Status == nil || tr.Status.ReadyReplicas == nil || tr.Status.Replicas == nil {
// 		return false
// 	}
// 	if *tr.Status.Replicas > 0 {
// 		return *tr.Status.ReadyReplicas == *tr.Status.Replicas
// 	}
// 	return false
// }

// func checkStatefulSetReady(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil || tr.Status.ReadyReplicas == nil || tr.Status.Replicas == nil {
// 		return false
// 	}
// 	if *tr.Status.Replicas > 0 {
// 		return *tr.Status.ReadyReplicas == *tr.Status.Replicas
// 	}
// 	log.Warnf("StatefulSet %s replicas set to 0?", tr.Name)
// 	return false
// }

// // checkStatefulSetReady checks if status.readyReplicas == status.replicas
// // func checkStatefulSetReady(u *unstructured.Unstructured, conds []apiobjects.K8SCondition) bool {
// // 	replicas, foundReplicas, _ := unstructured.NestedInt64(u.Object, "status", "replicas")
// // 	readyReplicas, foundReady, _ := unstructured.NestedInt64(u.Object, "status", "readyReplicas")
// // 	if foundReplicas && foundReady && replicas > 0 && (replicas == readyReplicas) {
// // 		return true
// // 	}
// // 	return false
// // }

// // genericConditionsReady returns true if there's a condition with status=True
// // and type in a known "successful" set, e.g. "Ready", "Available".
// //
// //	func genericConditionsReady(conds []apiobjects.K8SCondition) bool {
// //		successTypes := map[string]bool{"Ready": true, "Available": true}
// //		for _, c := range conds {
// //			if successTypes[c.Type] && c.Status == "True" {
// //				return true
// //			}
// //		}
// //		return false
// //	}
// func genericConditionsReady(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil {
// 		return false
// 	}
// 	for _, c := range tr.Status.Conditions {
// 		if (c.Type == "Ready" || c.Type == "Available") && c.Status == "True" {
// 			return true
// 		}
// 	}
// 	return false
// }

// // checkDeploymentPending might return true if there's no condition type=Available==True
// // or not enough ready replicas vs. requested replicas.
// func checkDeploymentPending(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil {
// 		return false
// 	}

// 	// 1. Check conditions if "Available" is missing or "False"
// 	available := false
// 	for _, c := range tr.Status.Conditions {
// 		if c.Type == "Available" && c.Status == "True" {
// 			available = true
// 			break
// 		}
// 	}
// 	if !available {
// 		return true
// 	}

// 	// 2. Check if readyReplicas < replicas
// 	if tr.Status.Replicas != nil && tr.Status.ReadyReplicas != nil {
// 		if *tr.Status.Replicas > *tr.Status.ReadyReplicas {
// 			return true
// 		}
// 	}
// 	return false
// }

// // checkDeploymentFailed returns true if there's a condition "ReplicaFailure" == True or
// // if a "Progressing" condition is "False" with reason "ProgressDeadlineExceeded".
// func checkDeploymentFailed(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil {
// 		return false
// 	}

// 	for _, c := range tr.Status.Conditions {
// 		// 1. Condition type=ReplicaFailure
// 		if c.Type == "ReplicaFailure" && c.Status == "True" {
// 			return true
// 		}
// 		// 2. Condition type=Progressing with reason=ProgressDeadlineExceeded and status=False
// 		if c.Type == "Progressing" && c.Status == "False" && c.Reason == "ProgressDeadlineExceeded" {
// 			return true
// 		}
// 	}
// 	return false
// }

// func checkStatefulSetPending(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil || tr.Status.Replicas == nil || tr.Status.ReadyReplicas == nil {
// 		return false
// 	}
// 	// If we haven't met the desired replica count, consider it pending
// 	if *tr.Status.ReadyReplicas < *tr.Status.Replicas {
// 		return true
// 	}
// 	return false
// }

// // checkStatefulSetFailed is a bit more subjective, since by default
// // StatefulSets don't always have a "Failed" phase. You might define "failed" if
// // there's a condition or if we detect a mismatch that hasn't resolved for a while.
// func checkStatefulSetFailed(tr *apiobjects.TrackedK8SObj) bool {
// 	// You might scan tr.Status.Conditions for something like "Failed".
// 	// For demonstration, let's see if there's a condition with type=Failed
// 	if tr.Status == nil {
// 		return false
// 	}
// 	for _, c := range tr.Status.Conditions {
// 		if c.Type == "Failed" && c.Status == "True" {
// 			return true
// 		}
// 	}
// 	return false
// }

// func genericIsPending(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil {
// 		return false
// 	}
// 	// If none of the conditions are "Ready" or "Available" == True, consider it pending
// 	hasAnyReadyCondition := false
// 	for _, c := range tr.Status.Conditions {
// 		if (c.Type == "Ready" || c.Type == "Available") && c.Status == "True" {
// 			hasAnyReadyCondition = true
// 			break
// 		}
// 	}
// 	return !hasAnyReadyCondition
// }

// func genericIsFailed(tr *apiobjects.TrackedK8SObj) bool {
// 	if tr.Status == nil {
// 		return false
// 	}
// 	// Look for a condition that indicates error or failure
// 	for _, c := range tr.Status.Conditions {
// 		if (c.Type == "Failed" && c.Status == "True") ||
// 			(c.Type == "Ready" && c.Status == "False" && strings.Contains(strings.ToLower(c.Reason), "error")) {
// 			return true
// 		}
// 	}
// 	return false
// }
