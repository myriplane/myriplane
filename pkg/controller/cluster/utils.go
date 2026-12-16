// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package cluster

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/myriplane/config"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	apispec "github.com/myriplane/pkg/apispec/v1/cluster"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	ctltools "github.com/myriplane/pkg/controller/tools"
	vctools "github.com/myriplane/pkg/controller/vc"
	"github.com/myriplane/pkg/server/registry"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/k8stools"
	timestamppb "google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	apiextensionsclient "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	// when placing TrackedK8SObjs in storage that are not part of a VC
	// but used to track internal multitenancy deployment we use this tag
	TRACK8S_MULTITENANCY_TAG = "multitenancy-internal"
)

func ImportKubeConfig(kubeconfigPath string, clustername string, importMultiple bool) (*apispec.ImportClusterRequest, error) {
	// Read kubeconfig file
	kubeconfig, err := os.ReadFile(kubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read kubeconfig: %v", err)
	}

	// Load the kubeconfig from file
	config, err := clientcmd.Load(kubeconfig)
	if err != nil {
		return nil, fmt.Errorf("failed to load kubeconfig: %v", err)
	}

	// Extract the current context
	contextName := config.CurrentContext
	currentContext, exists := config.Contexts[contextName]
	if !exists {
		return nil, fmt.Errorf("context %s not found in kubeconfig", contextName)
	}

	// Extract the cluster and user information
	mainCluster, exists := config.Clusters[currentContext.Cluster]
	if !exists {
		return nil, fmt.Errorf("cluster %s not found in kubeconfig", currentContext.Cluster)
	}

	authInfo, exists := config.AuthInfos[currentContext.AuthInfo]
	if !exists {
		return nil, fmt.Errorf("user %s not found in kubeconfig", currentContext.AuthInfo)
	}

	if clustername == "" {
		clustername = mainCluster.TLSServerName
	}
	if clustername == "" {
		u, err := url.Parse(mainCluster.Server)
		if err != nil {
			log.Errorf("error parsing server url: %v", err)
			clustername = mainCluster.Server
		} else {
			clustername = u.Hostname()
		}
	}

	// Initialize ConfigData with primary cluster info
	configData := &apispec.ImportClusterRequest{
		Urls:                  []string{mainCluster.Server},
		ClusterName:           clustername,
		CaData:                mainCluster.CertificateAuthorityData,
		CertData:              authInfo.ClientCertificateData,
		KeyData:               authInfo.ClientKeyData,
		BearerToken:           authInfo.Token,
		InsecureSkipTlsVerify: mainCluster.InsecureSkipTLSVerify,
	}

	//	log.Debugf("Importing cluster %+v", configData)

	// If importMultiple is enabled, check for additional servers with the same CAData
	if importMultiple {
		for _, cluster := range config.Clusters {
			if cluster.Server != mainCluster.Server &&
				cluster.CertificateAuthorityData != nil &&
				string(cluster.CertificateAuthorityData) == string(mainCluster.CertificateAuthorityData) {
				configData.Urls = append(configData.Urls, cluster.Server)
			}
		}
	}

	return configData, nil
}

func ImportRequestToCluster(req *apispec.ImportClusterRequest) *apiobjects.Cluster {
	if req == nil {
		return nil
	}
	cluster := &apiobjects.Cluster{}
	for _, url := range req.GetUrls() {
		cluster.Addr = append(cluster.Addr, &apiobjects.ClusterAddr{Ver: apiobjects.APIOBJECTS_VER, Url: url})
		break
	}
	cluster.CaData = req.GetCaData()
	cluster.KeyData = req.GetKeyData()
	cluster.Name = req.GetClusterName()
	cluster.CertData = req.GetCertData()
	cluster.BearerToken = req.GetBearerToken()
	cluster.InsecureSkipTlsVerify = req.GetInsecureSkipTlsVerify()
	return cluster
}

type K8sConnectStats struct {
	apiobjects.ClusterStats
}

// VerifyK8sConnectivity verifies the connectivity to a Kubernetes cluster using the provided authentication data
func VerifyK8sConnectivity(auth *apiobjects.Cluster) (stat *K8sConnectStats, err error) {
	// Check if at least one host is provided
	if len(auth.Addr) == 0 {
		//return nil, nil, fmt.Errorf("no hosts provided for connectivity verification")
		return nil, fmt.Errorf("no hosts provided for connectivity verification")
	}

	if auth.Stats == nil {
		auth.Stats = &apiobjects.ClusterStats{}
	}
	now := time.Now()
	nowns := now.UnixNano()

	clientsetif, err := k8stools.GetFactoryCache().GetKubernetesClient(auth)

	// Attempt to create the Kubernetes clientset
	// clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		// Detect specific errors related to DNS or connectivity
		if dnsErr, ok := ctltools.IsDNSError(err); ok {
			auth.Stats.CurrentStatus = "DNS resolution failure"
			auth.Stats.LastFailure = uint64(nowns)
			auth.Stats.ContactFailureCountTotal++
			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "x509: certificate signed by unknown authority, check CA data: %v", err))
			// prune old events
			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
			}
			return nil, fmt.Errorf("DNS resolution failure: %v", dnsErr)
		} else if ctltools.IsConnectivityError(err) {
			auth.Stats.CurrentStatus = "connectivity issue"
			auth.Stats.LastFailure = uint64(nowns)
			auth.Stats.ContactFailureCountTotal++
			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "connectivity issue: unable to reach the cluster, check your network connection", err))
			// prune old events
			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
			}
			return nil, fmt.Errorf("connectivity issue: unable to reach the cluster, check your network connection")
		}
		return nil, fmt.Errorf("failed to create Kubernetes clientset: %v", err)
	} else {
		defer k8stools.GetFactoryCache().ReleaseKubernetesClient(auth, clientsetif)
	}

	clientset, ok := clientsetif.(*kubernetes.Clientset)
	if !ok {
		return nil, fmt.Errorf("error casting clientset")
	}

	// Verify connectivity by listing pods in the default namespace
	_, err = clientset.CoreV1().Pods("default").List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		// Additional error checks for common connectivity issues
		if strings.Contains(err.Error(), "x509: certificate signed by unknown authority") {
			auth.Stats.CurrentStatus = "certificate signed by unknown authority"
			auth.Stats.LastFailure = uint64(nowns)
			auth.Stats.ContactFailureCountTotal++
			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "x509: certificate signed by unknown authority, check CA data: %v", err))
			// prune old events
			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
			}
			return nil, fmt.Errorf("failed to verify connectivity: certificate signed by unknown authority, check CA data")
		}
		if strings.Contains(err.Error(), "Unauthorized") {
			auth.Stats.CurrentStatus = "unauthorized access"
			auth.Stats.LastFailure = uint64(nowns)
			auth.Stats.ContactFailureCountTotal++
			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "Unauthorized: %v", err))
			// prune old events
			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
			}
			return nil, fmt.Errorf("failed to verify connectivity: unauthorized access, check your bearer token or client certificate")
		}
		auth.Stats.CurrentStatus = "communication error"
		auth.Stats.LastFailure = uint64(nowns)
		auth.Stats.ContactFailureCountTotal++
		auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "failed to verify connectivity to the cluster: %v", err))
		// prune old events
		if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
			auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
		}
		return nil, fmt.Errorf("failed to verify connectivity to the cluster: %v", err)
	}
	auth.Stats.CurrentStatus = "OK"
	elapsed := time.Now().UnixNano() - now.UnixNano()
	auth.Stats.LastContact = uint64(nowns)
	auth.Stats.LatencyFromControlplane = uint64(elapsed)
	auth.Stats.TotalContactsEternity++
	stat = &K8sConnectStats{
		ClusterStats: apiobjects.ClusterStats{
			LatencyFromControlplane: uint64(elapsed),
			// TODO compute the other fields
		},
	}
	log.Debugf("Successfully connected to the Kubernetes cluster.")
	return stat, nil
}

func printNodeInfo(tra apiobjects.TranscriptPrinter, node corev1.Node) {
	tra.Printf("Name: %s", node.Name)
	for _, addr := range node.Status.Addresses {
		if addr.Type == corev1.NodeInternalIP || addr.Type == corev1.NodeExternalIP {
			tra.Printf("  %s: %s", addr.Type, addr.Address)
		}
	}
}

// CheckClusterStatus queries the cluster status, listing control plane and worker nodes with their IP addresses
func CheckClusterStatus(updatecluster *apiobjects.Cluster, tra apiobjects.TranscriptPrinter) error {
	// Measure the start time
	start := time.Now()
	clientsetif, err := k8stools.GetFactoryCache().GetKubernetesClient(updatecluster)
	if err != nil {
		return fmt.Errorf("failed to create Kubernetes clientset: %v", err)
	}
	defer k8stools.GetFactoryCache().ReleaseKubernetesClient(updatecluster, clientsetif)
	clientset, ok := clientsetif.(*kubernetes.Clientset)
	if !ok {
		return fmt.Errorf("error casting clientset")
	}

	// List all nodes in the cluster
	updatecluster.NodeWide = nil
	nodes, err := clientset.CoreV1().Nodes().List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return fmt.Errorf("failed to list nodes: %w", err)
	}

	if updatecluster.Addr == nil {
		return fmt.Errorf("no address provided")
	}

	// Measure the latency
	latency := time.Since(start)

	// Separate control plane (master) nodes and worker nodes
	var controlPlaneNodes []corev1.Node
	var workerNodes []corev1.Node

	if updatecluster.NodeWide == nil {
		updatecluster.NodeWide = make(map[string]*apiobjects.NodeStatusWide)
	}

	for _, node := range nodes.Items {
		// Check if the node is a control plane node
		_, controlPlaneLabel := node.Labels["node-role.kubernetes.io/control-plane"]
		_, masterLabel := node.Labels["node-role.kubernetes.io/master"]

		if controlPlaneLabel || masterLabel {
			controlPlaneNodes = append(controlPlaneNodes, node)
		} else {
			workerNodes = append(workerNodes, node)
		}

		nodeStatus, ok := updatecluster.NodeWide[string(node.UID)]
		if !ok {
			nodeStatus = &apiobjects.NodeStatusWide{}
		}

		// var (
		// 	nodeReady  bool
		// 	nodeReason string
		// )
		for _, cond := range node.Status.Conditions {
			if cond.Type == corev1.NodeReady {
				if cond.Status == corev1.ConditionTrue {
					nodeStatus.Ready = true
				}
				nodeStatus.Reason = cond.Reason
			}
		}

		// Find the node’s InternalIP
		for _, addr := range node.Status.Addresses {
			if addr.Type == corev1.NodeInternalIP {
				nodeStatus.InternalIp = addr.Address
				break
			}
		}

		for _, taint := range node.Spec.Taints {
			t := &apiobjects.Taint{
				Key:    taint.Key,
				Value:  taint.Value,
				Effect: string(taint.Effect),
			}
			if taint.TimeAdded != nil {
				t.TimeAdded = timestamppb.New(taint.TimeAdded.Time)
			}
			nodeStatus.Taints = append(nodeStatus.Taints, t)
		}
		var rl *apiobjects.ResourceList
		if nodeStatus.Capacity == nil {
			rl = &apiobjects.ResourceList{}
			rl.Resources = make(map[string]string)
		} else {
			rl = nodeStatus.Capacity
			rl.Previous = rl.Resources
			rl.Resources = make(map[string]string)
		}
		for rname, cap := range node.Status.Capacity {
			rl.Resources[rname.String()] = cap.String()
		}
		nodeStatus.Capacity = rl

		// no do Allocatable - will also be a ResourceList
		if nodeStatus.Allocatable == nil {
			rl = &apiobjects.ResourceList{}
			rl.Resources = make(map[string]string)
		} else {
			rl = nodeStatus.Allocatable
			rl.Previous = rl.Resources
			rl.Resources = make(map[string]string)
		}
		for rname, cap := range node.Status.Allocatable {
			rl.Resources[rname.String()] = cap.String()
		}
		nodeStatus.Allocatable = rl
		nodeStatus.Uid = string(node.UID)
		nodeStatus.Name = node.Name
		nodeStatus.Labels = node.Labels
		// nodeStatus.Capacity = node.Status.Capacity
		// nodeStatus.Allocatable = node.Status.Allocatable
		nodeStatus.KernelVersion = node.Status.NodeInfo.KernelVersion
		nodeStatus.OsImage = node.Status.NodeInfo.OSImage
		nodeStatus.ContainerRuntimeVersion = node.Status.NodeInfo.ContainerRuntimeVersion
		nodeStatus.KubeletVersion = node.Status.NodeInfo.KubeletVersion
		nodeStatus.Architecture = node.Status.NodeInfo.Architecture
		nodeStatus.OperatingSystem = node.Status.NodeInfo.OperatingSystem
		nodeStatus.ProviderId = node.Spec.ProviderID
		nodeStatus.CreationTimestamp = timestamppb.New(node.CreationTimestamp.Time)
		updatecluster.NodeWide[nodeStatus.Uid] = nodeStatus
	}

	// Print control plane nodes information
	// fmt.Printf("\nControl Plane Nodes (%d):\n", len(controlPlaneNodes))
	tra.Printf("Control Plane Nodes (%d):", len(controlPlaneNodes))
	for _, node := range controlPlaneNodes {
		printNodeInfo(tra, node)
	}

	// Print worker nodes information
	//fmt.Printf("\nWorker Nodes (%d):\n", len(workerNodes))
	tra.Printf("Worker Nodes (%d):", len(workerNodes))
	for _, node := range workerNodes {
		printNodeInfo(tra, node)
	}
	// Print the measured latency
	//	fmt.Printf("\nAPI Server Response Latency: %v\n", latency)
	tra.Printf("API Server Response Latency: %v", latency)
	updatecluster.Addr[0].Latency = uint64(latency.Nanoseconds())

	// update the stats
	updatecluster.Stats.LatencyFromControlplane = uint64(latency.Nanoseconds())
	updatecluster.Stats.LastContact = uint64(time.Now().UnixNano())

	// dump all the stats and events to the builder
	tra.Printf("Cluster Stats:")
	tra.Printf("  Latency from control plane: %s", utils.FormatDuration(time.Duration(updatecluster.Stats.LatencyFromControlplane)))
	t := time.Unix(0, int64(updatecluster.Stats.LastContact))
	tra.Printf("  Last contact: %s", t.Format(time.RFC3339))
	t = time.Unix(0, int64(updatecluster.Stats.LastFailure))
	tra.Printf("  Last failure: %s", t.Format(time.RFC3339))
	tra.Printf("  Contact failure count total: %d", updatecluster.Stats.ContactFailureCountTotal)
	tra.Printf("  Contact failure count last hour: %d", updatecluster.Stats.ContactFailureCountLastHour)
	tra.Printf("  Contact failure count last day: %d", updatecluster.Stats.ContactFailureCountLastDay)
	tra.Printf("  Contact failure count last week: %d", updatecluster.Stats.ContactFailureCountLastWeek)
	tra.Printf("  Contact failure count last month: %d", updatecluster.Stats.ContactFailureCountLastMonth)
	tra.Printf("  Contact failure events:")
	for _, event := range updatecluster.Stats.ContactFailureEvents {
		ago := time.Since(time.Unix(0, int64(event.Timestamp)))
		tra.Errorf("    [!] %s - %s", utils.FormatDuration(ago), event.Type)
	}
	tra.Printf("  Event history:")
	for _, event := range updatecluster.Stats.Events {
		tra.Printf("    [i] %s - %s\n", utils.FormatDuration(time.Since(time.Unix(0, int64(event.Timestamp)))), event.Type)
	}
	tra.Printf("  All time contacts: %d\n", updatecluster.Stats.TotalContactsEternity)

	return nil
}

// func CheckForVirtualClusters(cluster *apiobjects.Cluster, clientset *kubernetes.Clientset, builder *strings.Builder) error {

// 	return nil
// }

func CheckOrDeployMultitenancyProvider(auth *apiobjects.Cluster, tra apiobjects.TranscriptPrinter, registryServer *registry.Server) error {

	now := time.Now()
	nowns := now.UnixNano()

	restconf, err := k8stools.GetFactoryCache().GetRestClientNoBlock(auth)
	if err != nil {
		// Detect specific errors related to DNS or connectivity
		if dnsErr, ok := ctltools.IsDNSError(err); ok {
			auth.Stats.CurrentStatus = "DNS resolution failure"
			auth.Stats.LastFailure = uint64(nowns)
			auth.Stats.ContactFailureCountTotal++
			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "x509: certificate signed by unknown authority, check CA data: %v", err))
			// prune old events
			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
			}
			tra.Errorf("DNS resolution failure: %v", dnsErr)
			return fmt.Errorf("DNS resolution failure: %v", dnsErr)
		} else if ctltools.IsConnectivityError(err) {
			auth.Stats.CurrentStatus = "connectivity issue"
			auth.Stats.LastFailure = uint64(nowns)
			auth.Stats.ContactFailureCountTotal++
			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "connectivity issue: unable to reach the cluster, check your network connection", err))
			// prune old events
			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
			}
			tra.Errorf("connectivity issue: unable to reach the cluster, check your network connection")
			return fmt.Errorf("connectivity issue: unable to reach the cluster, check your network connection")
		}
		tra.Errorf("failed to create Kubernetes clientset: %v", err)
		return fmt.Errorf("failed to create Kubernetes clientset: %v", err)
	} else {
		defer k8stools.GetFactoryCache().ReleaseRestClient(auth, restconf)
	}

	// 3. Create the apiextensions client
	extClient, err := apiextensionsclient.NewForConfig(restconf)
	if err != nil {
		tra.Errorf("failed to create client for CRD installation: %w", err)
		log.Errorf("failed to create client for CRD installation: %w", err)
		return fmt.Errorf("failed to create client: %w", err)
	}
	var ok bool
	err, ok = ctltools.EnsureCRDInstalled(extClient, tunables.Crd1MultitenancyProvider())
	if err != nil {
		tra.Errorf("failed to ensure CRD(1) is installed: %w", err)
		log.Errorf("failed to ensure CRD(1) is installed: %w", err)
		return fmt.Errorf("failed to ensure CRD(1) is installed: %w", err)
	}
	if !ok {
		tra.Printf("CRD(1) not ok, applying it")
		log.Warnf("CRD(1) not ok, applying it")
		err = ctltools.ApplyCRD(extClient, tunables.Crd1MultitenancyProvider())
		if err != nil {
			tra.Errorf("failed to apply CRD(1): %w", err)
			log.Errorf("failed to apply CRD(1): %w", err)
			return fmt.Errorf("failed to apply CRD(1): %w", err)
		}
	}
	err, ok = ctltools.EnsureCRDInstalled(extClient, tunables.Crd2MultitenancyProvider())
	if err != nil {
		tra.Errorf("failed to ensure CRD(2) is installed: %w", err)
		log.Errorf("failed to ensure CRD(2) is installed: %w", err)
		return fmt.Errorf("failed to ensure CRD(2) is installed: %w", err)
	}
	if !ok {
		tra.Printf("CRD(2) not ok, applying it")
		log.Warnf("CRD(2) not ok, applying it")
		err = ctltools.ApplyCRD(extClient, tunables.Crd2MultitenancyProvider())
		if err != nil {
			tra.Errorf("failed to apply CRD(2): %w", err)
			log.Errorf("failed to apply CRD(2): %w", err)
			return fmt.Errorf("failed to apply CRD(2): %w", err)
		}
	}

	if auth.MultitenancyStatusTranscript == nil {
		auth.MultitenancyStatusTranscript = &apiobjects.Transcript{}
	}
	tranadapter := apiobjects.TranscriptAttach(auth.MultitenancyStatusTranscript)
	tee := apiobjects.NewTranscriptPrinterTee(tra, tranadapter)

	// Generate or retrieve cached registry credentials for cluster
	registryCreds, err := GetOrGenerateRegistryCredsForCluster(auth.Uuid, registryServer)
	if err != nil {
		tra.Errorf("failed to generate registry credentials for cluster: %v", err)
		log.Errorf("failed to generate registry credentials for cluster: %v", err)
		return fmt.Errorf("failed to generate registry credentials: %v", err)
	}

	// Use the base64 encoded Docker config JSON
	regcred := registryCreds.DockerConfigJSON

	deployyaml, err := tunables.MultitenancyProviderDeployment(config.GetConfig().RegistryHostname, regcred)

	if err != nil {
		tra.Errorf("failed to get deployment YAML for multitenancy provider: %w", err)
		log.Errorf("failed to get deployment YAML for multitenancy provider: %w", err)
		return fmt.Errorf("failed to get deployment YAML for multitenancy provider: %w", err)
	}

	newobjs, _, errs := ctltools.DeployMultipartYamlOnCluster(auth, deployyaml, false, tee)

	// update cluster (updates to stats, tracking and transcript)
	err2 := auth.Update()
	if err2 != nil {
		tra.Errorf("failed to update cluster: %v", err2)
		log.Errorf("failed to update cluster: %v", err2)
	}

	for _, err := range errs {
		log.Errorf("Failed to deploy YAML for multitenancy provider: %v", err)
	}
	//	return fmt.Errorf("failed to deploy multitenancy provider: %v", errs)

	gotit, versionspecname := tunables.HaveClusterVersionSpec()
	if gotit {
		tra.Printf("Ensuring default ClusterVersion '%s' exists", versionspecname)
		log.Infof("Ensuring default ClusterVersion '%s' exists", versionspecname)

		dynclient_cv, err_cv := k8stools.GetFactoryCache().GetDynamicClientNoBlock(auth)
		if err_cv != nil {
			tra.Errorf("failed to get dynamic client for ClusterVersion check: %v", err_cv)
			log.Errorf("failed to get dynamic client for ClusterVersion check: %v", err_cv)
		} else {
			ctx_cv, cancel_cv := context.WithTimeout(context.Background(), time.Second*10)
			defer cancel_cv()

			err_cv = vctools.CreateOrUpdateClusterVersion(ctx_cv, dynclient_cv, tunables.GetMyriVCClusterVersionSpec(), tee)
			k8stools.GetFactoryCache().ReleaseDynamicClient(auth, dynclient_cv)

			if err_cv != nil {
				tra.Errorf("FAILED to create or update default ClusterVersion '%s': %v", versionspecname, err_cv)
				log.Errorf("FAILED to create or update default ClusterVersion '%s': %v", versionspecname, err_cv)

			} else {
				tra.Printf("Default ClusterVersion '%s' is ready", versionspecname)
				log.Infof("Default ClusterVersion '%s' is ready", versionspecname)
			}
		}
	}

	if auth.Tracking == nil {
		auth.Tracking = make(map[string]string)
	}
	for name, obj := range newobjs {
		if obj.Namespace == "" {
			obj.Namespace = "NONE"
		}
		if obj.Kind == "" {
			obj.Kind = "NONE"
		}
		globalname, err := apiobjects.EncodeTrackK8sGlobalIndexName(auth.Uuid, TRACK8S_MULTITENANCY_TAG, obj.Namespace, obj.Kind, obj.Name)
		if err != nil {
			tra.Errorf("failed to encode global name for tracking: %w", err)
			log.Errorf("failed to encode global name for tracking: %w", err)
		} else {
			auth.Tracking[globalname] = name
		}
		tra.Printf("tracking multitenancy deployment info: %s/%s as %s", obj.Namespace, obj.Name, globalname)
		log.Infof("tracking multitenancy deployment info: %s/%s as %s", obj.Namespace, obj.Name, globalname)
	}

	for _, obj := range newobjs {
		obj.ClusterUuid = auth.Uuid
		obj.VcName = TRACK8S_MULTITENANCY_TAG
		// store the TrackedK8SObjs
		err = apiobjects.MutateOrNewTrackedK8sObj(obj, func(globalid string, existing *apiobjects.TrackedK8SObj) (dodel bool, replace *apiobjects.TrackedK8SObj, err error) {
			apiobjects.UpdateTrackedObj(existing, obj)
			return false, nil, nil
		})
		if err != nil {
			tra.Errorf("failed to store tracked object: %v", err)
			log.Errorf("failed to store tracked object: %v", err)
		}
	}

	return nil
}

// // If you already have a *rest.Config, you can use this helper directly
// // True is returned only if we are sure CRD is installed
// func ensureCRDInstalled(extClient apiextensionsclient.Interface, crdYAML string) (error, bool) {
// 	// 3. Parse the YAML into a CRD struct
// 	var crdSpec apiextensionsv1.CustomResourceDefinition
// 	if err := yaml.Unmarshal([]byte(crdYAML), &crdSpec); err != nil {
// 		return fmt.Errorf("failed to parse CRD YAML: %w", err), false
// 	}

// 	// 4. We expect the CRD's metadata.name to be set
// 	name := crdSpec.Name
// 	if name == "" {
// 		// Some older CRD YAML might put the name under metadata.name
// 		name = crdSpec.ObjectMeta.Name
// 	}
// 	if name == "" {
// 		return fmt.Errorf("CRD has no metadata.name in YAML"), false
// 	}

// 	// 5. Check if that CRD is already installed
// 	_, getErr := extClient.ApiextensionsV1().CustomResourceDefinitions().
// 		Get(context.TODO(), name, metav1.GetOptions{})
// 	if errors.IsNotFound(getErr) {
// 		log.Infof("CRD %q is not found in the cluster", name)
// 		return nil, false
// 	} else if getErr != nil {
// 		return fmt.Errorf("error getting CRD %q: %w", name, getErr), false
// 	}

// 	// If we got here, the CRD is present
// 	return nil, true
// }

// func applyCRD(extClient apiextensionsclient.Interface, crdYAML string) (err error) {
// 	var crd apiextensionsv1.CustomResourceDefinition
// 	if err := yaml.Unmarshal([]byte(crdYAML), &crd); err != nil {
// 		return fmt.Errorf("failed to parse CRD YAML: %w", err)
// 	}

// 	// 4. Get the CRD's name. We expect it to be set in metadata.name.
// 	crdName := crd.Name
// 	if crdName == "" {
// 		crdName = crd.ObjectMeta.Name
// 	}
// 	if crdName == "" {
// 		return fmt.Errorf("CRD YAML does not contain a metadata.name")
// 	}

// 	// 5. Attempt to retrieve the CRD to check if it already exists.
// 	// _, getErr := extClient.ApiextensionsV1().CustomResourceDefinitions().
// 	// 	Get(context.TODO(), crdName, metav1.GetOptions{})
// 	// if getErr == nil {
// 	// 	// The CRD exists, so return without doing anything. Alternatively you could update it.
// 	// 	fmt.Printf("CRD %q already exists in the cluster.\n", crdName)
// 	// 	return nil
// 	// } else if !errors.IsNotFound(getErr) {
// 	// 	return fmt.Errorf("error checking for CRD %q: %w", crdName, getErr)
// 	// }

// 	// 6. CRD not found, so create (install) it.
// 	_, err = extClient.ApiextensionsV1().CustomResourceDefinitions().
// 		Create(context.TODO(), &crd, metav1.CreateOptions{})
// 	if err != nil {
// 		return fmt.Errorf("failed to create CRD %q: %w", crdName, err)
// 	}

// 	log.Infof("CRD %q installed successfully.", crdName)
// 	return nil
// }

// func DeployMultipartYamlOnCluster(auth *apiobjects.Cluster, deployYAMLData string, dodelete bool) (newobjects map[string]*apiobjects.TrackedK8SObj, deletedobjects map[string]struct{}, errs []error) {
// 	// TOOO cache clients

// 	now := time.Now()
// 	nowns := now.UnixNano()

// 	dynClient, err := k8stools.GetFactoryCache().GetDynamicClient(auth)
// 	if err != nil {
// 		// Detect specific errors related to DNS or connectivity
// 		if dnsErr, ok := isDNSError(err); ok {
// 			auth.Stats.CurrentStatus = "DNS resolution failure"
// 			auth.Stats.LastFailure = uint64(nowns)
// 			auth.Stats.ContactFailureCountTotal++
// 			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "x509: certificate signed by unknown authority, check CA data: %v", err))
// 			// prune old events
// 			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
// 				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
// 			}
// 			errs = append(errs, fmt.Errorf("DNS resolution failure: %v", dnsErr))
// 			return
// 		} else if isConnectivityError(err) {
// 			auth.Stats.CurrentStatus = "connectivity issue"
// 			auth.Stats.LastFailure = uint64(nowns)
// 			auth.Stats.ContactFailureCountTotal++
// 			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "connectivity issue: unable to reach the cluster, check your network connection", err))
// 			// prune old events
// 			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
// 				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
// 			}
// 			errs = append(errs, fmt.Errorf("connectivity issue: unable to reach the cluster, check your network connection"))
// 			return
// 		}
// 		errs = append(errs, fmt.Errorf("failed to create Kubernetes dynamic client: %v", err))
// 		return
// 	}
// 	// Build rest config from kubeconfig bytes
// 	// kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
// 	// if err != nil {
// 	// 	log.Errorf("Failed to create rest config: %v", err)
// 	// 	return nil, nil, []error{fmt.Errorf("error creating rest config for virtual cluster: %v", err)}
// 	// }

// 	// Create Kubernetes client
// 	// clientset, err := kubernetes.NewForConfig(kubeconfig)
// 	// if err != nil {x
// 	// 	log.Fatalf("Failed to create Kubernetes client: %v", err)
// 	// 	return fmt.Errorf("error creating Kubernetes client for virtual cluster: %v", err)
// 	// }

// 	// Create Dynamic client for applying YAML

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
// 			newo, trackname, err := CreateOrUpdateObj(dynClient, obj)
// 			if err != nil {
// 				log.Errorf("Failed to create or update object %s: %v", trackname, err)
// 				errs = append(errs, fmt.Errorf("Failed to create or update object %s: %v", trackname, err))
// 				continue
// 			} else {
// 				if newo == nil {
// 					panic("newo is nil")
// 				}
// 				newobjects[trackname] = newo
// 			}
// 		}
// 	}
// 	return
// }

// func CreateOrUpdateObj(dynClient dynamic.Interface, obj *unstructured.Unstructured) (newob *apiobjects.TrackedK8SObj, trackname string, err error) {
// 	gvr, kind, err := GvkToGVR(obj.GroupVersionKind())
// 	if err != nil {
// 		log.Errorf("Skipping doc due to unsupported GVK %v: %v\n", obj.GroupVersionKind(), err)
// 		err = fmt.Errorf("Skipping doc due to unsupported GVK %v: %v\n", obj.GroupVersionKind(), err)
// 		return
// 	}
// 	var ns string
// 	var resourceIface dynamic.ResourceInterface
// 	// Only use Namespace(...) if the resource is namespaced
// 	if kind == "Namespace" || kind == "CustomResourceDefinition" {
// 		resourceIface = dynClient.Resource(gvr)
// 	} else if IsNamespaced(gvr) {
// 		ns = obj.GetNamespace()
// 		if ns == "" {
// 			ns = "default"
// 		}
// 		resourceIface = dynClient.Resource(gvr).Namespace(ns)
// 	} else {
// 		resourceIface = dynClient.Resource(gvr)
// 	}

// 	name := obj.GetName()
// 	if name == "" {
// 		log.Errorf("Skipping doc because it has no metadata.name\n")
// 		err = fmt.Errorf("Skipping doc because it has no metadata.name")
// 		return
// 	}

// 	trackname, err = apiobjects.EncodeTrackedObjectName(ns, kind, name)
// 	if err != nil {
// 		log.Errorf("Skipping doc because it has no metadata.name\n")
// 		err = fmt.Errorf("Skipping doc because it has no metadata.name")
// 		return
// 	}

// 	existing, getErr := resourceIface.Get(context.TODO(), name, metav1.GetOptions{})
// 	if getErr == nil && existing != nil {
// 		log.Debugf("CreateOrUpdateObj: update %s/%s", obj.GetNamespace(), name)
// 		// Update
// 		obj.SetResourceVersion(existing.GetResourceVersion())
// 		updated, updateErr := resourceIface.Update(context.TODO(), obj, metav1.UpdateOptions{})
// 		if updateErr != nil {
// 			log.Errorf("Failed to update (%s) %s/%s: %v\n", trackname, obj.GetNamespace(), name, updateErr)
// 			err = fmt.Errorf("failed to update (%s) %s/%s: %v\n", trackname, obj.GetNamespace(), name, updateErr)
// 			return
// 		} else {
// 			fmt.Printf("Updated %s (%s): %s/%s\n", obj.GetKind(), trackname, obj.GetNamespace(), updated.GetName())
// 		}
// 	} else {
// 		log.Debugf("CreateOrUpdateObj: create %s/%s", obj.GetNamespace(), name)
// 		// Create
// 		created, createErr := resourceIface.Create(context.TODO(), obj, metav1.CreateOptions{})
// 		if createErr != nil {
// 			log.Errorf("Failed to create (%s) %s/%s: %v\n", trackname, obj.GetNamespace(), name, createErr)
// 			err = fmt.Errorf("failed to create (%s) %s/%s: %v\n", trackname, obj.GetNamespace(), name, createErr)
// 			return
// 		} else {
// 			fmt.Printf("Created %s (%s): %s/%s\n", obj.GetKind(), trackname, obj.GetNamespace(), created.GetName())
// 		}
// 	}
// 	// if err != nil {
// 	newob = &apiobjects.TrackedK8SObj{
// 		Name:             name,
// 		Kind:             kind,
// 		Namespace:        ns,
// 		DeploymentStatus: apiobjects.TRACK8S_PENDING,
// 	}
// 	// }
// 	return
// }

// func GvkToGVR(gvk schema.GroupVersionKind) (sch schema.GroupVersionResource, stringedKind string, err error) {
// 	switch gvk.Group {
// 	case "":
// 		if gvk.Version == "v1" {
// 			switch gvk.Kind {
// 			case "Namespace":
// 				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "namespaces"}, gvk.Kind, nil
// 			case "ServiceAccount":
// 				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "serviceaccounts"}, gvk.Kind, nil
// 			case "ConfigMap":
// 				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}, gvk.Kind, nil
// 			case "Service":
// 				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}, gvk.Kind, nil
// 			case "Secret":
// 				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}, gvk.Kind, nil
// 			case "Pod":
// 				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}, gvk.Kind, nil
// 			}
// 		}
// 	case "rbac.authorization.k8s.io":
// 		if gvk.Version == "v1" {
// 			switch gvk.Kind {
// 			case "ClusterRole":
// 				return schema.GroupVersionResource{
// 					Group:    "rbac.authorization.k8s.io",
// 					Version:  "v1",
// 					Resource: "clusterroles",
// 				}, gvk.Kind, nil
// 			case "ClusterRoleBinding":
// 				return schema.GroupVersionResource{
// 					Group:    "rbac.authorization.k8s.io",
// 					Version:  "v1",
// 					Resource: "clusterrolebindings",
// 				}, gvk.Kind, nil
// 			}
// 		}
// 	case "apps":
// 		if gvk.Version == "v1" {
// 			switch gvk.Kind {
// 			case "Deployment":
// 				return schema.GroupVersionResource{
// 					Group:    "apps",
// 					Version:  "v1",
// 					Resource: "deployments",
// 				}, gvk.Kind, nil
// 			case "StatefulSet":
// 				return schema.GroupVersionResource{
// 					Group:    "apps",
// 					Version:  "v1",
// 					Resource: "statefulsets",
// 				}, gvk.Kind, nil
// 			case "DaemonSet":
// 				return schema.GroupVersionResource{
// 					Group:    "apps",
// 					Version:  "v1",
// 					Resource: "daemonsets",
// 				}, gvk.Kind, nil
// 			}
// 		}
// 	case "apiextensions.k8s.io":
// 		if gvk.Version == "v1" {
// 			switch gvk.Kind {
// 			case "CustomResourceDefinition":
// 				return schema.GroupVersionResource{
// 					Group:    "apiextensions.k8s.io",
// 					Version:  "v1",
// 					Resource: "customresourcedefinitions",
// 				}, gvk.Kind, nil
// 			}
// 		}
// 	}
// 	return schema.GroupVersionResource{}, gvk.Kind, fmt.Errorf("unsupported GVK: %s", gvk)
// }

// // isNamespaced returns true if the resource is typically namespaced, false otherwise.
// func IsNamespaced(gvr schema.GroupVersionResource) bool {
// 	// Manually define which resources are cluster-scoped vs. namespaced.
// 	switch gvr.Resource {
// 	case "clusterroles", "clusterrolebindings", "namespaces", "customresourcedefinitions":
// 		return false // Namespaces and RBAC cluster objects are cluster-scoped.
// 	default:
// 		// Everything else is considered namespaced.
// 		return true
// 	}
// }

// Registry credential cache with 24 hour expiration
var registryCredsCache = utils.NewInMemCache().
	WithExpiration(24 * time.Hour).
	WithCleanInterval(1 * time.Hour).
	Start()

// RegistryCreds holds the generated registry credentials
type RegistryCreds struct {
	Username         string
	Password         string
	DockerConfigJSON string // Base64 encoded docker config JSON
	Expiration       time.Time
}

// GetOrGenerateRegistryCredsForCluster generates registry credentials for a cluster
// and caches them. If cached credentials exist and are not expired, they are returned.
// The registryServer parameter should be the existing registry server instance from the running myriplane server.
func GetOrGenerateRegistryCredsForCluster(clusterID string, registryServer *registry.Server) (*RegistryCreds, error) {
	if clusterID == "" {
		return nil, fmt.Errorf("cluster ID is required")
	}

	if registryServer == nil {
		return nil, fmt.Errorf("registry server is required")
	}

	// Check cache first
	cacheKey := fmt.Sprintf("registry_creds_%s", clusterID)
	if cached, found := registryCredsCache.Get(cacheKey); found {
		if creds, ok := cached.(*RegistryCreds); ok {
			// Check if credentials are still valid
			if time.Now().Before(creds.Expiration) {
				log.Debugf("Using cached registry credentials for cluster %s", clusterID)
				return creds, nil
			}
			log.Debugf("Cached registry credentials expired for cluster %s, generating new ones", clusterID)
		}
	}

	// Generate new credentials
	log.Infof("Generating new registry credentials for cluster %s", clusterID)

	// Calculate expiration time.
	// Registry pull credentials are embedded into Kubernetes secrets and used by nodes to pull images.
	//
	// TODO(utkarsh): Revisit the default expiry duration and rotation strategy.
	// - Short-lived (e.g. 24h) is safer but can cause ImagePullBackOff on routine restarts/rollouts unless secrets are refreshed.
	// - Long-lived (e.g. 365d) reduces ops toil but increases blast radius if credentials leak.
	// Consider making this configurable via tunables/config and adding an automated refresh mechanism for the pull secret.
	expireTime := time.Now().Add(365 * 24 * time.Hour)

	// Generate credentials for cluster using the existing registry server
	creds, _, err := registryServer.GeneratePullPathWithCreds(
		"",        // no specific image path
		clusterID, // cluster-specific
		"",        // no authuser
		expireTime,
		false, // no upload
		false, // no overwrite
		false, // no delete
		false, // no super delete
	)
	if err != nil {
		return nil, fmt.Errorf("failed to generate credentials: %v", err)
	}

	// Get registry hostname from config
	cfg := config.GetConfig()
	registryHost := "myrireg.local" // default
	if cfg != nil && cfg.RegistryHostname != "" {
		// Use only the first hostname if comma-separated list
		registryHost = utils.GetFirstInCommaDelimitedString(cfg.RegistryHostname)
	}

	// Create Docker config JSON structure
	dockerConfig := map[string]any{
		"auths": map[string]any{
			registryHost: map[string]any{
				"username": creds.Username,
				"password": creds.Password,
			},
		},
	}

	// Convert to JSON and base64 encode
	jsonData, err := json.Marshal(dockerConfig)
	if err != nil {
		return nil, fmt.Errorf("error marshaling docker config JSON: %v", err)
	}

	dockerConfigJSON := base64.StdEncoding.EncodeToString(jsonData)

	// Create result struct
	result := &RegistryCreds{
		Username:         creds.Username,
		Password:         creds.Password,
		DockerConfigJSON: dockerConfigJSON,
		Expiration:       expireTime,
	}

	// Cache the credentials
	registryCredsCache.Set(cacheKey, result)

	log.Infof("Successfully generated and cached registry credentials for cluster %s", clusterID)
	return result, nil
}
