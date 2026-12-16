// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package tools

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/utils/k8stools"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apiextensionsclient "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	yamlserializer "k8s.io/apimachinery/pkg/runtime/serializer/yaml"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/discovery/cached/memory"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/restmapper"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/yaml"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("TRKOBJ", "K8s object tracking tools")
}

// // createOrUpdateObj attempts to GET the resource; if found, updates it, otherwise creates it.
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
// 	if IsNamespaced(gvr) {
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

// Deprecated: use k8stools.DeleteObj(dynClient, mapper, obj) (RESTMapper-based).
// This legacy helper uses hardcoded GVK->GVR and scope detection, so it can fail for CRDs/CRs and other resources.
func DeleteObj(dynClient dynamic.Interface, obj *unstructured.Unstructured) {
	gvr, _, err := GvkToGVR(obj.GroupVersionKind())
	if err != nil {
		log.Printf("Skipping doc due to unsupported GVK %v: %v\n", obj.GroupVersionKind(), err)
		return
	}

	var resourceIface dynamic.ResourceInterface
	// Only use Namespace(...) if the resource is namespaced
	if IsNamespaced(gvr) {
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

// func GvkToGVR(gvk schema.GroupVersionKind) (sch schema.GroupVersionResource, stringedKind string, err error) {
// 	switch gvk.Group {
// 	case "":
// 		if gvk.Version == "v1" {
// 			switch gvk.Kind {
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
// 			}
// 		}
// 	}
// 	return schema.GroupVersionResource{}, gvk.Kind, fmt.Errorf("unsupported GVK: %s", gvk)
// }

// // isNamespaced returns true if the resource is typically namespaced, false otherwise.
// func IsNamespaced(gvr schema.GroupVersionResource) bool {
// 	// Manually define which resources are cluster-scoped vs. namespaced.
// 	switch gvr.Resource {
// 	case "clusterroles", "clusterrolebindings":
// 		return false // cluster-scoped
// 	default:
// 		// Everything else in this example is namespaced
// 		return true
// 	}
// }

// If you already have a *rest.Config, you can use this helper directly
// True is returned only if we are sure CRD is installed
func EnsureCRDInstalled(extClient apiextensionsclient.Interface, crdYAML string) (error, bool) {
	// 3. Parse the YAML into a CRD struct
	var crdSpec apiextensionsv1.CustomResourceDefinition
	if err := yaml.Unmarshal([]byte(crdYAML), &crdSpec); err != nil {
		return fmt.Errorf("failed to parse CRD YAML: %w", err), false
	}
	// log.Debugf("crdYAML: %s", crdYAML)
	// log.Debugf("spec: %+v", crdSpec)

	// 4. We expect the CRD's metadata.name to be set
	name := crdSpec.Name
	if name == "" {
		return fmt.Errorf("CRD has no metadata.name in YAML"), false
	}

	// 5. Check if that CRD is already installed
	_, getErr := extClient.ApiextensionsV1().CustomResourceDefinitions().
		Get(context.TODO(), name, metav1.GetOptions{})
	if errors.IsNotFound(getErr) {
		log.Infof("CRD %q is not found in the cluster", name)
		return nil, false
	} else if getErr != nil {
		return fmt.Errorf("error getting CRD %q: %w", name, getErr), false
	}

	// If we got here, the CRD is present
	return nil, true
}

func ApplyCRD(extClient apiextensionsclient.Interface, crdYAML string) (err error) {
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.Unmarshal([]byte(crdYAML), &crd); err != nil {
		return fmt.Errorf("failed to parse CRD YAML: %w", err)
	}

	// 4. Get the CRD's name. We expect it to be set in metadata.name.
	crdName := crd.Name
	if crdName == "" {
		return fmt.Errorf("CRD YAML does not contain a metadata.name")
	}

	// 5. Attempt to retrieve the CRD to check if it already exists.
	// _, getErr := extClient.ApiextensionsV1().CustomResourceDefinitions().
	// 	Get(context.TODO(), crdName, metav1.GetOptions{})
	// if getErr == nil {
	// 	// The CRD exists, so return without doing anything. Alternatively you could update it.
	// 	fmt.Printf("CRD %q already exists in the cluster.\n", crdName)
	// 	return nil
	// } else if !errors.IsNotFound(getErr) {
	// 	return fmt.Errorf("error checking for CRD %q: %w", crdName, getErr)
	// }

	// 6. CRD not found, so create (install) it.
	_, err = extClient.ApiextensionsV1().CustomResourceDefinitions().
		Create(context.TODO(), &crd, metav1.CreateOptions{})
	if err != nil {
		if errors.IsAlreadyExists(err) {
			log.Infof("CRD %q already exists (created by another process), continuing to wait for establishment", crdName)
		} else {
			return fmt.Errorf("failed to create CRD %q: %w", crdName, err)
		}
	} else {
		log.Infof("CRD %q created, waiting for it to be established...", crdName)
	}

	// Wait for CRD to be established (up to 30 seconds)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for CRD %q to be established", crdName)
		case <-ticker.C:
			crdObj, getErr := extClient.ApiextensionsV1().CustomResourceDefinitions().
				Get(context.TODO(), crdName, metav1.GetOptions{})
			if getErr != nil {
				log.Warnf("Error checking CRD %q status: %v", crdName, getErr)
				continue
			}

			// Check if CRD is established
			for _, cond := range crdObj.Status.Conditions {
				if cond.Type == apiextensionsv1.Established && cond.Status == apiextensionsv1.ConditionTrue {
					log.Infof("CRD %q is now established and ready to use", crdName)
					return nil
				}
			}
			log.Debugf("CRD %q not yet established, waiting...", crdName)
		}
	}
}

func DeployMultipartYamlOnCluster(auth *apiobjects.Cluster, deployYAMLData string, dodelete bool, trans apiobjects.TranscriptPrinter) (newobjects map[string]*apiobjects.TrackedK8SObj, deletedobjects map[string]struct{}, errs []error) {
	// TOOO cache clients

	now := time.Now()
	nowns := now.UnixNano()

	dynClient, err := k8stools.GetFactoryCache().GetDynamicClient(auth)
	if err != nil {
		// Detect specific errors related to DNS or connectivity
		if dnsErr, ok := IsDNSError(err); ok {
			auth.Stats.CurrentStatus = "DNS resolution failure"
			auth.Stats.LastFailure = uint64(nowns)
			auth.Stats.ContactFailureCountTotal++
			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "x509: certificate signed by unknown authority, check CA data: %v", err))
			// prune old events
			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
			}
			errs = append(errs, fmt.Errorf("DNS resolution failure: %v", dnsErr))
			if trans != nil {
				trans.Printf("DNS resolution failure: %v", dnsErr)
			}
			return
		} else if IsConnectivityError(err) {
			auth.Stats.CurrentStatus = "connectivity issue"
			auth.Stats.LastFailure = uint64(nowns)
			auth.Stats.ContactFailureCountTotal++
			auth.Stats.ContactFailureEvents = append(auth.Stats.ContactFailureEvents, apiobjects.FmtClusterEvent(now, "connectivity issue: unable to reach the cluster, check your network connection", err))
			// prune old events
			if len(auth.Stats.ContactFailureEvents) > tunables.GetMaxContactFailureEvents() {
				auth.Stats.ContactFailureEvents = auth.Stats.ContactFailureEvents[1:]
			}
			errs = append(errs, fmt.Errorf("connectivity issue: unable to reach the cluster, check your network connection"))
			if trans != nil {
				trans.Printf("connectivity issue: unable to reach the cluster, check your network connection")
			}
			return
		}
		errs = append(errs, fmt.Errorf("failed to create Kubernetes dynamic client: %v", err))
		if trans != nil {
			trans.Printf("ailed to create Kubernetes dynamic client: %v", err)
		}
		return
	}
	defer k8stools.GetFactoryCache().ReleaseDynamicClient(auth, dynClient)

	restcfg, err := k8stools.GetFactoryCache().GetRestClient(auth)
	if err != nil {
		errs = append(errs, fmt.Errorf("failed to create Kubernetes rest config: %v", err))
		if trans != nil {
			trans.Printf("failed to create Kubernetes rest config: %v", err)
		}
		return
	}
	defer k8stools.GetFactoryCache().ReleaseRestClient(auth, restcfg)

	// Mapper is built from discovery so we can correctly determine scope and map GVK->GVR for any served resource.
	var mapper meta.RESTMapper
	{
		dc, derr := discovery.NewDiscoveryClientForConfig(restcfg)
		if derr != nil {
			errs = append(errs, fmt.Errorf("failed to create discovery client: %v", derr))
			if trans != nil {
				trans.Printf("failed to create discovery client: %v", derr)
			}
			return
		}
		cached := memory.NewMemCacheClient(dc)
		mapper = restmapper.NewDeferredDiscoveryRESTMapper(cached)
	}
	// Build rest config from kubeconfig bytes
	// kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
	// if err != nil {
	// 	log.Errorf("Failed to create rest config: %v", err)
	// 	return nil, nil, []error{fmt.Errorf("error creating rest config for virtual cluster: %v", err)}
	// }

	// Create Kubernetes client
	// clientset, err := kubernetes.NewForConfig(kubeconfig)
	// if err != nil {x
	// 	log.Fatalf("Failed to create Kubernetes client: %v", err)
	// 	return fmt.Errorf("error creating Kubernetes client for virtual cluster: %v", err)
	// }

	// Create Dynamic client for applying YAML

	// -----------------------------------------------------
	// Strip lines beginning with '#' to remove comments
	// -----------------------------------------------------
	docs, err2 := SeparateYamlDocs(deployYAMLData)
	if err2 != nil {
		log.Errorf("DeployMultipartYamlOnCluster: Failed to separate YAML docs: %v", err2)
		return nil, nil, []error{fmt.Errorf("error separating YAML docs: %v", err2)}
	}

	decUnstructured := yamlserializer.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)

	// We'll store all decoded objects in a slice so that we can:
	// - create/update in the original order
	// - if deleting, delete in *reverse* order
	var objects []*unstructured.Unstructured
	//	errs = make([]error, 0) // gitlab: #27

	for _, doc := range docs {
		doc = strings.TrimSpace(doc)
		if doc == "" {
			continue
		}

		obj := &unstructured.Unstructured{}
		_, gvk, decodeErr := decUnstructured.Decode([]byte(doc), nil, obj)
		if decodeErr != nil {
			log.Errorf("Skipping invalid doc: %v\n", decodeErr)
			errs = append(errs, fmt.Errorf("skipping invalid doc: %v", decodeErr))
			if trans != nil {
				trans.Printf("Skipping invalid doc: %v\n", decodeErr)
			}
			continue
		}

		obj.SetGroupVersionKind(*gvk)
		objects = append(objects, obj)
		if trans != nil {
			trans.Printf("successfully decoded YAML doc (%d bytes)", len(doc))
		}
	}

	if dodelete {
		// DELETE in reverse order
		for i := len(objects) - 1; i >= 0; i-- {
			err = k8stools.DeleteObj(dynClient, mapper, objects[i])
			if err != nil {
				log.Errorf("error while deleting k8sObj %v", err)
				errs = append(errs, fmt.Errorf("error while deleting k8sObj %v", err))
			}
		}
	} else {
		newobjects = make(map[string]*apiobjects.TrackedK8SObj)
		// CREATE/UPDATE in the exact user-provided order.
		// Special case: after applying a CRD, wait for it to become Established and refresh discovery,
		// so subsequent CustomResources in the same YAML stream can be mapped (GVK->GVR) correctly.
		for _, obj := range objects {
			newo, trackname, err := CreateOrUpdateObj(dynClient, mapper, obj, trans)
			if err != nil {
				log.Errorf("Failed to create or update object %s: %v", trackname, err)
				errs = append(errs, fmt.Errorf("failed to create or update object %s: %v", trackname, err))
				if trans != nil {
					trans.Printf("failed to create/update object: %s -> error: %v", trackname, err)
				}
				continue
			} else {
				newobjects[trackname] = newo
			}

			if isCRD(obj) {
				if werr := waitForCRDsEstablished(restcfg, []*unstructured.Unstructured{obj}, trans); werr != nil {
					errs = append(errs, werr)
					return
				}
				if rm, ok := mapper.(meta.ResettableRESTMapper); ok {
					rm.Reset()
				}
			}
		}
	}
	return
}

func SeparateYamlDocs(deployYAMLData string) (docs []string, err error) {
	// Split the input string into lines
	lines := strings.Split(deployYAMLData, "\n")

	// Initialize variables to collect documents
	var currentDocLines []string // Temporary slice for lines of the current document
	inDocument := false          // Flag to track if we're currently building a document

	// Process each line
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		// Check if the line is a separator (starts with "---" after trimming whitespace)
		if trimmed == "---" {
			// If we were building a document, finalize it and add to docs
			if inDocument {
				docs = append(docs, strings.Join(currentDocLines, "\n"))
				currentDocLines = []string{} // Reset for the next documentlog.Errorf("error while executing deleting VC k8s deployment err=%v",err)
				inDocument = false           // No longer in a document
			}
			// If not in a document, ignore the separator (handles leading or consecutive separators)
		} else {
			// Non-separator line: add to the current document
			currentDocLines = append(currentDocLines, line)
			inDocument = true // Now building a document
		}
	}

	// If we were building a document at the end, add it to docs
	if inDocument {
		docs = append(docs, strings.Join(currentDocLines, "\n"))
	}

	// Return the documents with no error (pure string manipulation)
	return docs, nil
}

// used to validate the meta deployment before it is applied
// this is not a perfect validation, but it will provide an immediate error
// if the YAML is not valid or basic k8s fields are missing
func ValidateMD(md *apiobjects.MetaDeployment) error {
	if md == nil {
		return fmt.Errorf("meta deployment is nil")
	}

	if len(md.Deployments) == 0 {
		return fmt.Errorf("meta deployment has no deployments")
	}

	for name, deployment := range md.Deployments {
		if deployment == nil {
			return fmt.Errorf("deployment %s is nil", name)
		}

		if deployment.DeploymentTxt == "" {
			return fmt.Errorf("deployment %s has empty YAML", name)
		}

		// Use the SeparateYamlDocs function to separate YAML documents
		docs, err := SeparateYamlDocs(deployment.DeploymentTxt)
		if err != nil {
			return fmt.Errorf("error parsing YAML in deployment %s: %v", name, err)
		}

		for i, doc := range docs {
			doc = strings.TrimSpace(doc)
			if doc == "" {
				continue
			}

			// Try to unmarshal the YAML to verify it's valid
			var obj map[string]interface{}
			err := yaml.Unmarshal([]byte(doc), &obj)
			if err != nil {
				return fmt.Errorf("invalid YAML in deployment %s, document %d: %v", name, i+1, err)
			}

			// Check for required Kubernetes resource fields
			if obj["apiVersion"] == nil {
				return fmt.Errorf("deployment %s, document %d is missing apiVersion", name, i+1)
			}
			if obj["kind"] == nil {
				return fmt.Errorf("deployment %s, document %d is missing kind", name, i+1)
			}
			if obj["metadata"] == nil {
				return fmt.Errorf("deployment %s, document %d is missing metadata", name, i+1)
			}
		}
	}
	return nil
}

func DeployMultipartYamlOnVc(vc *apiobjects.VC, deployYAMLData string, dodelete bool, pr apiobjects.TranscriptPrinter) (newobjects map[string]*apiobjects.TrackedK8SObj, deletedobjects map[string]struct{}, errs []error) {
	if pr == nil {
		// an empty tee printer is a no-op printer
		pr = apiobjects.NewTranscriptPrinterTee()
	}
	// TOOO cache clients
	log.VDebugf(1, "DeployMultipartYamlOnVc(deployYAMLData=len(%d))", len(deployYAMLData))
	now := time.Now()
	nowns := now.UnixNano()

	// Build rest config from kubeconfig bytes
	kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
	if err != nil {
		log.Errorf("DeployMultipartYamlOnVc: Failed to create rest config: %v", err)
		return nil, nil, []error{fmt.Errorf("error creating rest config for virtual cluster: %v", err)}
	}

	// Create Dynamic client for applying YAML
	dynClient, err := dynamic.NewForConfig(kubeconfig)
	if err != nil {
		log.Errorf("DeployMultipartYamlOnVc: Failed to create dynamic client for hook yaml deploy: %v", err)
		// Detect specific errors related to DNS or connectivity
		if dnsErr, ok := IsDNSError(err); ok {
			vc.Status = fmt.Sprintf("DNS resolution failure: %v", dnsErr)
			//Stats.CurrentStatus =
			vc.LastStatusChange = uint64(nowns)
			// prune old events
			pr.Errorf("DNS resolution failure: %v", dnsErr.Error())
			log.Errorf("DeployMultipartYamlOnVc: DNS resolution failure: %v", dnsErr)
			errs = append(errs, fmt.Errorf("DNS resolution failure: %v", dnsErr))
			return
		} else if IsConnectivityError(err) {
			vc.Status = "Connectivity issue: unreachable"
			//Stats.CurrentStatus =
			vc.LastStatusChange = uint64(nowns)

			pr.Printf("connectivity issue: unable to reach the cluster, check your network connection")
			errs = append(errs, fmt.Errorf("connectivity issue: unable to reach the cluster, check your network connection"))
			log.Errorf("DeployMultipartYamlOnVc: connectivity issue: unable to reach the cluster, check your network connection")
			return
		}
		errs = append(errs, fmt.Errorf("failed to create Kubernetes dynamic client: %v", err))
		pr.Printf("Failed to create Kubernetes dynamic client: %v", err)
		return
	}

	// Mapper is built from discovery so we can correctly determine scope and map GVK->GVR for any served resource.
	var mapper meta.RESTMapper
	{
		dc, derr := discovery.NewDiscoveryClientForConfig(kubeconfig)
		if derr != nil {
			log.Errorf("DeployMultipartYamlOnVc: Failed to create discovery client: %v", derr)
			return nil, nil, []error{fmt.Errorf("failed to create discovery client: %v", derr)}
		}
		cached := memory.NewMemCacheClient(dc)
		mapper = restmapper.NewDeferredDiscoveryRESTMapper(cached)
	}

	// -----------------------------------------------------
	// Strip lines beginning with '#' to remove comments
	// -----------------------------------------------------
	docs, err2 := SeparateYamlDocs(deployYAMLData)
	if err2 != nil {
		log.Errorf("DeployMultipartYamlOnVc: Failed to separate YAML docs: %v", err2)
		return nil, nil, []error{fmt.Errorf("error separating YAML docs: %v", err2)}
	}

	decUnstructured := yamlserializer.NewDecodingSerializer(unstructured.UnstructuredJSONScheme)

	// We'll store all decoded objects in a slice so that we can:
	// - create/update in the original order
	// - if deleting, delete in *reverse* order
	var objects []*unstructured.Unstructured
	//	errs = make([]error, 0) // gitlab #27
	okdocs := 0
	for n, doc := range docs {
		log.VDebugf(1, "DeployMultipartYamlOnVc: see doc # %d", n)
		doc = strings.TrimSpace(doc)
		if doc == "" {
			log.VDebugf(1, "DeployMultipartYamlOnVc: Skipping empty yaml doc")
			pr.Printf("Skipping empty doc")
			continue
		}
		log.VDebugf(1, "DeployMultipartYamlOnVc: Decoding yaml doc")
		obj := &unstructured.Unstructured{}

		_, gvk, decodeErr := decUnstructured.Decode([]byte(doc), nil, obj)
		if decodeErr != nil {
			log.Errorf("DeployMultipartYamlOnVc: Skipping invalid yaml doc: %v\n", decodeErr)
			errs = append(errs, fmt.Errorf("skipping invalid doc: %v", decodeErr))
			pr.Printf("Skipping invalid doc: %v\n", decodeErr)
			continue
		}
		log.VDebugf(1, "DeployMultipartYamlOnVc (1): successfully decoded YAML doc (%d bytes)", len(doc))
		okdocs++
		obj.SetGroupVersionKind(*gvk)
		objects = append(objects, obj)
		pr.Printf("successfully decoded YAML doc (%d bytes)", len(doc))
	}

	log.Debugf("DeployMultipartYamlOnCluster: found %d valid docs", okdocs)

	if dodelete {
		// DELETE in reverse order
		for i := len(objects) - 1; i >= 0; i-- {
			pr.Printf("deleting object %s", objects[i].GetName())
			err = k8stools.DeleteObj(dynClient, mapper, objects[i])
			if err != nil {
				if errors.IsNotFound(err) {
					log.Debugf("Object %s already deleted (not found), treating as success", objects[i].GetName())
					pr.Printf("Object %s already deleted", objects[i].GetName())
					if deletedobjects == nil {
						deletedobjects = make(map[string]struct{})
					}
					deletedobjects[objects[i].GetName()] = struct{}{}
				} else {
					log.Errorf("Failed to delete object %s: %v", objects[i].GetName(), err)
					pr.Errorf("Failed to delete object %s: %v", objects[i].GetName(), err)
				}
			} else {
				if deletedobjects == nil {
					deletedobjects = make(map[string]struct{})
				}
				deletedobjects[objects[i].GetName()] = struct{}{}
			}
		}
	} else {
		newobjects = make(map[string]*apiobjects.TrackedK8SObj)
		// CREATE/UPDATE in the exact user-provided order.
		// Special case: after applying a CRD, wait for it to become Established and refresh discovery,
		// so subsequent CustomResources in the same YAML stream can be mapped (GVK->GVR) correctly.
		for n, obj := range objects {
			log.VDebugf(1, "DeployMultipartYamlOnVc: create/update object %s (doc # %d)", obj.GetName(), n)
			// trans := &apiobjects.Transcript{}
			// transa := apiobjects.TranscriptAttach(trans)
			newo, trackname, err := CreateOrUpdateObj(dynClient, mapper, obj, pr)
			if err != nil {
				log.Errorf("Failed to create or update object %s: %v", trackname, err)
				errs = append(errs, fmt.Errorf("failed to create or update object %s: %v", trackname, err))
				pr.Errorf("Failed to create or update object %s: %v", trackname, err)
				continue
			} else {
				//				newo.
				// if newo == nil {
				// 	panic("newo is nil")
				// }
				newobjects[trackname] = newo
			}

			if isCRD(obj) {
				if werr := waitForCRDsEstablished(kubeconfig, []*unstructured.Unstructured{obj}, pr); werr != nil {
					errs = append(errs, werr)
					return
				}
				if rm, ok := mapper.(meta.ResettableRESTMapper); ok {
					rm.Reset()
				}
			}
		}
	}
	return
}

// isDNSError checks if an error is related to DNS resolution failure
func IsDNSError(err error) (*net.DNSError, bool) {
	if urlErr, ok := err.(*url.Error); ok {
		if dnsErr, ok := urlErr.Err.(*net.DNSError); ok {
			return dnsErr, true
		}
	}
	return nil, false
}

// isConnectivityError checks if an error is related to general connectivity issues (e.g., timeouts)
func IsConnectivityError(err error) bool {
	if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		return true
	}
	return false
}

func CreateOrUpdateObj(dynClient dynamic.Interface, mapper meta.RESTMapper, obj *unstructured.Unstructured, trans apiobjects.TranscriptPrinter) (newob *apiobjects.TrackedK8SObj, trackname string, err error) {
	gvk := obj.GroupVersionKind()
	log.VDebugf(1, "CreateOrUpdateObj(obj.GroupVersionKind=%+v)", gvk)

	mapping, mapErr := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if mapErr != nil {
		// If this is a deferred/cached mapper, allow a single refresh+retry. This helps when CRDs
		// were installed earlier in the same run.
		if rm, ok := mapper.(meta.ResettableRESTMapper); ok {
			rm.Reset()
			mapping, mapErr = mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		}
	}
	if mapErr != nil {
		log.Errorf("Skipping doc due to unmapped GVK %v: %v", gvk, mapErr)
		err = fmt.Errorf("skipping doc due to unmapped GVK %v: %w", gvk, mapErr)
		if trans != nil {
			trans.Printf("Skipping doc due to unmapped GVK %v: %v", gvk, mapErr)
		}
		return
	}

	kind := gvk.Kind
	var ns string
	var resourceIface dynamic.ResourceInterface
	if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
		ns = obj.GetNamespace()
		if ns == "" {
			ns = "default"
		}
		resourceIface = dynClient.Resource(mapping.Resource).Namespace(ns)
	} else {
		resourceIface = dynClient.Resource(mapping.Resource)
	}

	name := obj.GetName()
	if name == "" {
		log.Errorf("Skipping doc because it has no metadata.name")
		err = fmt.Errorf("skipping doc because it has no metadata.name")
		if trans != nil {
			trans.Printf("Skipping doc because it has no metadata.name")
		}
		return
	}
	trans.Printf("Tracking object %s/%s (%s)\n", ns, name, kind)
	trackname, err = apiobjects.EncodeTrackedObjectName(ns, kind, name)
	if err != nil {
		log.Errorf("Skipping doc because we could not encode name (%s,%s,%s)", ns, kind, name)
		err = fmt.Errorf("skipping doc because we could not encode name (%s,%s,%s)", ns, kind, name)
		if trans != nil {
			trans.Printf("Skipping doc because we could not encode name (%s,%s,%s)", ns, kind, name)
		}
		return
	}

	existing, getErr := resourceIface.Get(context.TODO(), name, metav1.GetOptions{})
	if getErr == nil && existing != nil {
		log.Debugf("CreateOrUpdateObj: update %s/%s", obj.GetNamespace(), name)
		if trans != nil {
			trans.Printf("Updating %s/%s", obj.GetNamespace(), name)
		}
		// Update
		obj.SetResourceVersion(existing.GetResourceVersion())
		updated, updateErr := resourceIface.Update(context.TODO(), obj, metav1.UpdateOptions{})
		if updateErr != nil {
			log.Errorf("Failed to update (%s) %s/%s: %v", trackname, obj.GetNamespace(), name, updateErr)
			err = fmt.Errorf("failed to update (%s) %s/%s: %v", trackname, obj.GetNamespace(), name, updateErr)
			if trans != nil {
				trans.Printf("Failed to update %s/%s: %v", obj.GetNamespace(), name, updateErr)
			}
			return
		} else {
			log.Infof("Updated %s (%s): %s/%s", obj.GetKind(), trackname, obj.GetNamespace(), updated.GetName())
			if trans != nil {
				trans.Printf("Updated %s/%s", obj.GetNamespace(), name)
			}
		}
	} else {
		log.Debugf("CreateOrUpdateObj: create %s/%s", obj.GetNamespace(), name)
		if trans != nil {
			trans.Printf("Creating %s/%s", obj.GetNamespace(), name)
		}
		// Create
		created, createErr := resourceIface.Create(context.TODO(), obj, metav1.CreateOptions{})
		if createErr != nil {
			log.Errorf("Failed to create (%s) %s/%s: %v", trackname, obj.GetNamespace(), name, createErr)
			err = fmt.Errorf("failed to create (%s) %s/%s: %v", trackname, obj.GetNamespace(), name, createErr)
			if trans != nil {
				trans.Printf("Failed to create %s/%s: %v", obj.GetNamespace(), name, createErr)
			}
			return
		} else {
			log.Infof("Created %s (%s): %s/%s", obj.GetKind(), trackname, obj.GetNamespace(), created.GetName())
			if trans != nil {
				trans.Printf("Created %s/%s", obj.GetNamespace(), name)
			}
		}
	}
	// if err != nil {
	newob = &apiobjects.TrackedK8SObj{
		Name:             name,
		Kind:             kind,
		K8Sversion:       mapping.Resource.Version,
		Group:            mapping.Resource.Group,
		Namespace:        ns,
		DeploymentStatus: apiobjects.TRACK8S_PENDING,
	}
	log.Debugf("CreateOrUpdateObj: newob: <%+v>", newob)
	if trans != nil {
		trans.Printf("Tracking object %s/%s\n", ns, name)
	}
	// }
	return
}

func isCRD(obj *unstructured.Unstructured) bool {
	gvk := obj.GroupVersionKind()
	return gvk.Group == "apiextensions.k8s.io" && gvk.Kind == "CustomResourceDefinition"
}

func waitForCRDsEstablished(restcfg *rest.Config, crdObjs []*unstructured.Unstructured, trans apiobjects.TranscriptPrinter) error {
	if len(crdObjs) == 0 {
		return nil
	}
	extClient, err := apiextensionsclient.NewForConfig(restcfg)
	if err != nil {
		return fmt.Errorf("failed to create apiextensions client: %w", err)
	}

	for _, obj := range crdObjs {
		crdName := obj.GetName()
		if crdName == "" {
			return fmt.Errorf("CRD object missing metadata.name")
		}
		if trans != nil {
			trans.Printf("Waiting for CRD %s to be Established", crdName)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		err = wait.PollUntilContextTimeout(ctx, 500*time.Millisecond, 60*time.Second, true, func(ctx context.Context) (bool, error) {
			res, gerr := extClient.ApiextensionsV1().CustomResourceDefinitions().Get(ctx, crdName, metav1.GetOptions{})
			if gerr != nil {
				return false, gerr
			}
			for _, cond := range res.Status.Conditions {
				if cond.Type == apiextensionsv1.Established && cond.Status == apiextensionsv1.ConditionTrue {
					return true, nil
				}
				if cond.Type == apiextensionsv1.NamesAccepted && cond.Status == apiextensionsv1.ConditionFalse {
					return false, fmt.Errorf("CRD name conflict: %s (%s)", cond.Reason, cond.Message)
				}
			}
			return false, nil
		})
		cancel()
		if err != nil {
			return fmt.Errorf("CRD %s not established: %w", crdName, err)
		}
	}
	return nil
}

// Deprecated use RESTMAPPER
func GvkToGVR(gvk schema.GroupVersionKind) (sch schema.GroupVersionResource, stringedKind string, err error) {
	switch gvk.Group {
	case "":
		if gvk.Version == "v1" {
			switch gvk.Kind {
			case "Namespace":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "namespaces"}, gvk.Kind, nil
			case "ServiceAccount":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "serviceaccounts"}, gvk.Kind, nil
			case "ConfigMap":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}, gvk.Kind, nil
			case "Service":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}, gvk.Kind, nil
			case "Secret":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}, gvk.Kind, nil
			case "Pod":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}, gvk.Kind, nil
			case "PersistentVolumeClaim":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "persistentvolumeclaims"}, gvk.Kind, nil
			case "PersistentVolume":
				return schema.GroupVersionResource{Group: "", Version: "v1", Resource: "persistentvolumes"}, gvk.Kind, nil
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
				}, gvk.Kind, nil
			case "ClusterRoleBinding":
				return schema.GroupVersionResource{
					Group:    "rbac.authorization.k8s.io",
					Version:  "v1",
					Resource: "clusterrolebindings",
				}, gvk.Kind, nil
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
				}, gvk.Kind, nil
			case "StatefulSet":
				return schema.GroupVersionResource{
					Group:    "apps",
					Version:  "v1",
					Resource: "statefulsets",
				}, gvk.Kind, nil
			case "DaemonSet":
				return schema.GroupVersionResource{
					Group:    "apps",
					Version:  "v1",
					Resource: "daemonsets",
				}, gvk.Kind, nil
			}
		}
	case "apiextensions.k8s.io":
		if gvk.Version == "v1" {
			switch gvk.Kind {
			case "CustomResourceDefinition":
				return schema.GroupVersionResource{
					Group:    "apiextensions.k8s.io",
					Version:  "v1",
					Resource: "customresourcedefinitions",
				}, gvk.Kind, nil
			}
		}
	}
	return schema.GroupVersionResource{}, gvk.Kind, fmt.Errorf("unsupported GVK: <%+v>", gvk)
}

// isNamespaced returns true if the resource is typically namespaced, false otherwise.
func IsNamespaced(gvr schema.GroupVersionResource) bool {
	// Manually define which resources are cluster-scoped vs. namespaced.
	switch gvr.Resource {
	case "clusterroles", "clusterrolebindings", "namespaces", "customresourcedefinitions":
		return false // Namespaces and RBAC cluster objects are cluster-scoped.
	default:
		// Everything else is considered namespaced.
		return true
	}
}

// this connects to a VC and checks the status of one or more TrackedK8sObjs
// The checkthis map is a map of localname to globalname, which is typically the .Tracking field
// of apiobjects.VC. The function will check each objects in the list, and then update the
// TrackedK8sOb status - saving it to the database.
// If the all objects are ok, then the overallstatus is TRAKCK8S_OK, if one is pending then its
// TRACK8S_PENDING, and if one is failed then its TRACK8S_FAILED, and so forth.
// if 'checkthis' is nil, then all objects in the VC are checked
// func CheckTrackedK8sStatusForVc(vc *apiobjects.VC, checkthis map[string]string) (overallstatus string, results map[string]*apiobjects.TrackedStatus, errs []error) {
// 	log.Debugf("CheckTrackedK8sStatusForVc: checkthis: %v", checkthis)
// 	// get the kubeconfig for the virtual clus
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
// 	checklist := make(map[string]struct{})
// 	for globalname := range checkthis {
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
// 	}

// 	return CheckTrackK8sStatusWithRestClient(dynClient, checklist)
// }

func CheckTrackedK8sStatusForClusterInternal(cluster *apiobjects.Cluster, checkthis map[string]string) (overallstatus string, results map[string]*apiobjects.TrackedStatus, errs []error) {
	log.Debugf("CheckTrackedK8sStatusForClusterInternal: checkthis: %v", checkthis)
	// get the kubeconfig for the cluster
	//	cluster.
	restconf, err := k8stools.GetFactoryCache().GetRestClient(cluster)
	if err != nil {
		log.Errorf("failed to get rest client: %v", err)
		return "", nil, []error{fmt.Errorf("error getting dynamic client for cluster: %v", err)}
	}
	defer k8stools.GetFactoryCache().ReleaseRestClient(cluster, restconf)
	dynClient, err := dynamic.NewForConfig(restconf)
	if err != nil {
		log.Errorf("Failed to create dynamic client: %v", err)
		return "", nil, []error{fmt.Errorf("error creating dynamic client for cluster: %v", err)}
	}
	if checkthis == nil {
		checkthis = cluster.Tracking
	}
	checklist := make(map[string]struct{})
	for globalname := range checkthis {
		checklist[globalname] = struct{}{}
	}

	return CheckTrackK8sStatusWithRestClient(restconf, dynClient, checklist, false)

}

func CheckTrackedK8sDeploymentsStatusForVc(vc *apiobjects.VC) (err error) {
	// get vc

	// Build rest config from kubeconfig bytes
	kubeconfig, err := clientcmd.RESTConfigFromKubeConfig(vc.Kubeconfig)
	if err != nil {
		log.Fatalf("Failed to create rest config: %v", err)
		return fmt.Errorf("error creating rest config for virtual cluster: %v", err)
	}

	// Create Kubernetes client
	// Create Dynamic client for checking objects
	dynamicClient, err := dynamic.NewForConfig(kubeconfig)
	if err != nil {
		log.Fatalf("Failed to create dynamic client: %v", err)
		return fmt.Errorf("error creating dynamic client for virtual cluster: %v", err)
	}

	for _, deployment := range vc.Deployments {
		// loop through each VCDeployment
		log.VDebugf(1, ":CheckTrackedK8sDeploymentsStatusForVc (%s)checking %s", vc.Uuid, deployment.Name)
		checkthis := make(map[string]struct{})
		for _, gid := range deployment.Tracking {
			// loop through each TrackedK8sObj
			checkthis[gid] = struct{}{}
		}
		overallstatus, _, err := CheckTrackK8sStatusWithRestClient(kubeconfig, dynamicClient, checkthis, false)
		if err != nil {
			log.Errorf("Failed to check deployment %s: %v", deployment.Name, err)
			continue
		}
		deployment.Status = overallstatus
	}

	_ = apiobjects.MutateExistingVCObject(vc, func(k string, vcout *apiobjects.VC) error {
		for name := range vcout.Deployments {
			_, ok := vc.Deployments[name]
			if !ok {
				continue
			}
			vcout.Deployments[name].Status = vc.Deployments[name].Status
		}
		return nil
	})
	return nil
}

// The checkthis map is a map of globalname (passed as map to avoid duplicates), which is typically the .Tracking field
// of apiobjects.VC. The function will check each objects in the list, and then update the
// TrackedK8sOb status - saving it to the database.
// If the all objects are ok, then the overallstatus is TRAKCK8S_OK, if one is pending then its
// TRACK8S_PENDING, and if one is failed then its TRACK8S_FAILED, and so forth.
// Note: that all objects are assumed to be reachable with the provide client!
// this means they would typically belong to the same cluster or virtual cluster
// nopods is a flag to skip checking for pods (if applicable)
func CheckTrackK8sStatusWithRestClient(restcfg *rest.Config, dynClient *dynamic.DynamicClient, checkthis map[string]struct{}, nopods bool) (overallstatus string, results map[string]*apiobjects.TrackedStatus, errs []error) {
	// Build a discovery-backed RESTMapper once for this status-check run.
	dc, derr := discovery.NewDiscoveryClientForConfig(restcfg)
	if derr != nil {
		return apiobjects.TRACK8S_UNCLEAR, nil, []error{fmt.Errorf("failed to create discovery client: %w", derr)}
	}
	cached := memory.NewMemCacheClient(dc)
	var mapper meta.RESTMapper = restmapper.NewDeferredDiscoveryRESTMapper(cached)

	overallstatus = apiobjects.TRACK8S_UNCLEAR
	for globalname := range checkthis {

		var tracked *apiobjects.TrackedK8SObj
		// lookup the TrackedK8SObj in the DB - by its global index name
		log.Debugf("CheckTrackedK8sStatusWithRestClient: (%s): looking up tracked object", globalname)
		err2 := apiobjects.MutateOrNewTrackedK8sObjById(globalname, func(k string, obj *apiobjects.TrackedK8SObj) (bool, *apiobjects.TrackedK8SObj, error) {
			if obj != nil {
				tracked = obj
				// mark as checking - so another myriplane instance ignore us
				obj.DeploymentStatus = apiobjects.TRACK8S_CHECKING
				obj.Updated = int64(time.Now().UnixNano())
				return false, nil, nil
			}
			return false, nil, nil
		})
		if err2 != nil {
			log.Errorf(" CheckTrackedK8sStatusWithRestClient(%s): error updating tracked object: %v", globalname, err2)
			continue
		}
		if tracked == nil {
			log.Errorf(" CheckTrackedK8sStatusWithRestClient(%s): error updating tracked object: nil", globalname)
			continue
		}

		if results == nil {
			results = make(map[string]*apiobjects.TrackedStatus)
		}

		// check the object with K8s API
		gvk := schema.GroupVersionKind{
			Group:   tracked.Group,      // You need to ensure TrackedK8SObj has these fields or you have another way to reconstruct the group, version
			Version: tracked.K8Sversion, // from your code, you might need to parse or store them differently
			Kind:    tracked.Kind,
		}
		log.Debugf("CheckTrackedK8sStatusWithRestClient: gvk: <%s,%s,%s>", gvk.Group, gvk.Version, gvk.Kind)

		mapping, mapErr := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		if mapErr != nil {
			// Allow a single refresh+retry for deferred/cached mapper.
			if rm, ok := mapper.(meta.ResettableRESTMapper); ok {
				rm.Reset()
				mapping, mapErr = mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
			}
		}
		if mapErr != nil {
			log.Errorf("Skipping object %s: RESTMapping failed for %v: %v", tracked.Name, gvk, mapErr)
			errs = append(errs, fmt.Errorf("mapping error on %s: %v", tracked.Name, mapErr))
			continue
		}

		// Choose resource interface (namespaced or cluster-scoped) using mapping.Scope.
		var resourceIf dynamic.ResourceInterface
		if mapping.Scope.Name() == meta.RESTScopeNameNamespace {
			if tracked.Namespace == "" {
				// Default to "default" if needed
				tracked.Namespace = "default"
			}
			resourceIf = dynClient.Resource(mapping.Resource).Namespace(tracked.Namespace)
		} else {
			resourceIf = dynClient.Resource(mapping.Resource)
		}

		// create a context with a timeout
		ctx, cancel := context.WithTimeout(context.Background(), tunables.DefaultK8sAPITimeoutForVC())
		defer cancel()

		// Fetch the object
		existing, getErr := resourceIf.Get(ctx, tracked.Name, metav1.GetOptions{})
		if getErr != nil {
			log.Debugf("Could not find %s/%s (%s): %v", tracked.Namespace, tracked.Name, tracked.Kind, getErr)
			// You can refine this logic — for instance, check if the error is a NotFound error.
			// For demonstration, we mark it as error or not found:
			tracked.DeploymentStatus = apiobjects.TRACK8S_MISSING
			continue
		}

		trackedstatus := &apiobjects.TrackedStatus{
			Seen: int64(time.Now().UnixNano()),
		}

		results[globalname] = trackedstatus
		if tracked.Status != nil {
			tracked.PreviousStatus = tracked.Status
		}
		tracked.Status = trackedstatus
		// If we get here, the object exists
		log.VDebugf(1, "Found %s/%s (%s)", tracked.Namespace, tracked.Name, tracked.Kind)

		conds := parseStatusConditions(existing)
		tracked.Status.Conditions = conds

		// parse phase
		phase := parseStatusPhase(existing)
		tracked.Status.Phase = phase

		parseReplicaInfo(existing, tracked.Status)

		if !nopods && isWorkloadKind(strings.ToLower(tracked.Kind)) {
			// For example, if it's "deployment", "statefulset", "replicaset", "daemonset"
			pods, err := fetchPodsForController(ctx, dynClient, existing)
			if err != nil {
				log.Errorf("Error fetching pods for %s/%s: %v", tracked.Kind, tracked.Name, err)
			} else {
				// Store the Pod info in your tracked status, or just log it
				tracked.PodDetail = pods
				for _, p := range pods {
					log.VDebugf(1, "Pod %s/%s is => Found Pod %s on node %s with phase %s", p.Namespace, p.Name, p.NodeName, p.Phase)
				}
			}
		}

		if isTrackedOkStatus(tracked) {
			log.VDebugf(1, "TrackedK8sObj %s (%s,%s,%s) is ok", tracked.Name, tracked.Kind, tracked.Namespace, tracked.Group)
			tracked.DeploymentStatus = apiobjects.TRACK8S_OK
			if overallstatus == apiobjects.TRACK8S_UNCLEAR {
				log.VDebugf(1, "overallstatus of is now ok")
				overallstatus = apiobjects.TRACK8S_OK
			}
		} else if isObjectPending(tracked) {
			log.VDebugf(1, "TrackedK8sObj %s (%s,%s,%s) is pending", tracked.Name, tracked.Kind, tracked.Namespace, tracked.Group)
			tracked.DeploymentStatus = apiobjects.TRACK8S_PENDING
			if overallstatus == apiobjects.TRACK8S_UNCLEAR || overallstatus == apiobjects.TRACK8S_OK {
				log.VDebugf(1, "overallstatus of is now pending")
				overallstatus = apiobjects.TRACK8S_PENDING
			}
		} else if isObjectFailed(tracked) {
			log.VDebugf(1, "TrackedK8sObj %s (%s,%s,%s) is FAILED", tracked.Name, tracked.Kind, tracked.Namespace, tracked.Group)
			tracked.DeploymentStatus = apiobjects.TRACK8S_FAILED
			if overallstatus == apiobjects.TRACK8S_UNCLEAR || overallstatus == apiobjects.TRACK8S_OK || overallstatus == apiobjects.TRACK8S_PENDING {
				log.VDebugf(1, "overallstatus of is now failed")
				overallstatus = apiobjects.TRACK8S_FAILED
			}
		} else {
			log.VDebugf(1, "TrackedK8sObj %s (%s,%s,%s) is UNCLEAR", tracked.Name, tracked.Kind, tracked.Namespace, tracked.Group)
			if tracked.Status != nil {
				log.VDebugf(2, " object conds: %+v", tracked.Status.Conditions)
			}
			tracked.DeploymentStatus = apiobjects.TRACK8S_UNCLEAR
			if overallstatus == apiobjects.TRACK8S_OK {
				log.VDebugf(1, "overallstatus of is now UNCLEAR")
				overallstatus = apiobjects.TRACK8S_UNCLEAR
			}
		}

		_ = apiobjects.MutateOrNewTrackedK8sObjById(globalname, func(k string, obj *apiobjects.TrackedK8SObj) (bool, *apiobjects.TrackedK8SObj, error) {
			// just replace the old object with this new one
			tracked.Updated = int64(time.Now().UnixNano())
			return false, tracked, nil
		})

	}
	return
}

func isWorkloadKind(kind string) bool {
	switch kind {
	case "deployment", "statefulset", "daemonset", "replicaset":
		return true
	default:
		return false
	}
}

func fetchPodsForController(
	ctx context.Context,
	dyn dynamic.Interface,
	controller *unstructured.Unstructured,
) ([]*apiobjects.PodDetails, error) {

	// Extract the GVK, namespace, and label selector (same as before)...
	namespace := controller.GetNamespace()
	gvk := controller.GroupVersionKind()

	selectorMap, found, err := unstructured.NestedStringMap(controller.Object, "spec", "selector", "matchLabels")
	if err != nil {
		return nil, fmt.Errorf("cannot extract matchLabels: %v", err)
	}
	if !found || len(selectorMap) == 0 {
		return nil, nil
	}

	var selectorParts []string
	for k, v := range selectorMap {
		selectorParts = append(selectorParts, fmt.Sprintf("%s=%s", k, v))
	}
	labelSelectorStr := strings.Join(selectorParts, ",")

	// Prepare a dynamic client for Pods
	podGVR := schema.GroupVersionResource{
		Group:    "",
		Version:  "v1",
		Resource: "pods",
	}
	podResIf := dyn.Resource(podGVR).Namespace(namespace)

	// List Pods that match the label selector
	podList, err := podResIf.List(ctx, metav1.ListOptions{
		LabelSelector: labelSelectorStr,
	})
	if err != nil {
		return nil, fmt.Errorf("error listing pods for %s/%s: %v",
			gvk.Kind, controller.GetName(), err)
	}

	var results []*apiobjects.PodDetails
	for _, item := range podList.Items {
		phase, _, _ := unstructured.NestedString(item.Object, "status", "phase")
		nodeName, _, _ := unstructured.NestedString(item.Object, "spec", "nodeName")

		health := getPodHealth(&item) // <-- We'll define getPodHealth below

		detail := &apiobjects.PodDetails{
			Name:      item.GetName(),
			Phase:     phase,
			NodeName:  nodeName,
			Status:    health,
			Namespace: item.GetNamespace(),
			Seen:      int64(time.Now().UnixNano()),
		}
		results = append(results, detail)
	}

	return results, nil
}

func getPodHealth(u *unstructured.Unstructured) string {
	// If Pod phase is not "Running", we can assume it's not fully healthy.
	phase, _, _ := unstructured.NestedString(u.Object, "status", "phase")
	if phase != "Running" {
		return phase // e.g. "Pending", "Succeeded", "Failed", "Unknown"
	}

	// Retrieve Pod conditions
	conditions, found, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	if !found {
		return "NotReady"
	}

	// Check if Ready condition is True
	for _, c := range conditions {
		condMap, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		condType, _, _ := unstructured.NestedString(condMap, "type")
		condStatus, _, _ := unstructured.NestedString(condMap, "status")

		if condType == "Ready" && condStatus == "True" {
			return "Ready"
		}
	}

	return "NotReady"
}

func parseReplicaInfo(u *unstructured.Unstructured, tr *apiobjects.TrackedStatus) {
	kind := strings.ToLower(u.GetKind())

	if kind == "daemonset" {
		desired, desiredFound, _ := unstructured.NestedInt64(u.Object, "status", "desiredNumberScheduled")
		ready, readyFound, _ := unstructured.NestedInt64(u.Object, "status", "numberReady")

		if desiredFound {
			tr.Replicas = &desired
		}
		if readyFound {
			tr.ReadyReplicas = &ready
		}
	} else {
		// Default handling for other resources
		specReplicas, specFound, _ := unstructured.NestedInt64(u.Object, "spec", "replicas")
		readyReplicas, statusFound, _ := unstructured.NestedInt64(u.Object, "status", "readyReplicas")

		if specFound {
			tr.Replicas = &specReplicas
		}

		if statusFound {
			tr.ReadyReplicas = &readyReplicas
		}
	}
}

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

// parseStatusConditions tries to parse .status.conditions from an unstructured Kubernetes object
func parseStatusConditions(u *unstructured.Unstructured) (ret []*apiobjects.K8SCondition) {

	// Attempt to get the slice under "status.conditions"
	conditions, found, err := unstructured.NestedSlice(u.Object, "status", "conditions")
	if !found || err != nil {
		// Not all resource types have conditions
		return nil
	}

	ret = make([]*apiobjects.K8SCondition, 0, 1)

	for _, item := range conditions {
		// Each condition is expected to be a map[string]interface{} with keys like type/status/reason/message
		condMap, ok := item.(map[string]interface{})
		if !ok {
			continue
		}

		c := &apiobjects.K8SCondition{}
		if t, found, _ := unstructured.NestedString(condMap, "type"); found {
			c.Type = t
		}
		if s, found, _ := unstructured.NestedString(condMap, "status"); found {
			c.Status = s
		}
		if r, found, _ := unstructured.NestedString(condMap, "reason"); found {
			c.Reason = r
		}
		if msg, found, _ := unstructured.NestedString(condMap, "message"); found {
			c.Message = msg
		}

		// lastTransitionTime is usually a string in RFC 3339 format
		if ltt, found, _ := unstructured.NestedString(condMap, "lastTransitionTime"); found {
			// Optionally parse to validate it's a timestamp
			// If parse fails, keep the raw string
			if t, err := time.Parse(time.RFC3339, ltt); err == nil {
				c.LastTransitionTime = t.UnixNano()
			} else {
				log.Warnf("Could not parse lastTransitionTime")
				c.LastTransitionTime = 0
			}
		}

		ret = append(ret, c)
	}
	return
}

// parseStatusPhase is an example helper that tries to read "status.phase".
// This is most often relevant for Pods, but some other resources also use "phase".
func parseStatusPhase(u *unstructured.Unstructured) string {
	phase, found, _ := unstructured.NestedString(u.Object, "status", "phase")
	if found {
		return phase
	}
	return "" // Not all resources have a 'phase'
}

// PVCs have a status.phase field with possible values:
// - Pending: The PVC is not yet bound to a PV
// - Bound: The PVC is bound to a PV (this is the ready state)
// - Lost: The PV backing the PVC was lost
func checkPersistentVolumeClaimReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	return tr.Status.Phase == "Bound"
}

func checkPersistentVolumeClaimPending(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	return tr.Status.Phase == "Pending"
}

func checkPersistentVolumeClaimFailed(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	return tr.Status.Phase == "Lost"
}

// PVs have a status.phase field with possible values:
// - Available: The PV is available for binding (ready to be claimed)
// - Bound: The PV is bound to a PVC (this is the active/ready state)
// - Released: The PVC was deleted but the PV hasn't been reclaimed yet
// - Failed: The PV has failed to be provisioned or reclaimed
func checkPersistentVolumeReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	return tr.Status.Phase == "Available" || tr.Status.Phase == "Bound"
}

func checkPersistentVolumePending(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	return tr.Status.Phase == "Released"
}

func checkPersistentVolumeFailed(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	return tr.Status.Phase == "Failed"
}

func isTrackedOkStatus(tr *apiobjects.TrackedK8SObj) bool {
	switch strings.ToLower(tr.Kind) {
	case "pod":
		return checkPodReady(tr)
	case "deployment":
		return checkDeploymentReady(tr)
	case "statefulset":
		return checkStatefulSetReady(tr)
	case "daemonset":
		return checkDaemonSetReady(tr)
	case "service":
		return checkServiceReady(tr)
	case "serviceaccount":
		return checkServiceAccountReady(tr)
	case "clusterrolebinding":
		return checkClusterRoleBindingReady(tr)
	case "clusterrole":
		return checkClusterRoleReady(tr)
	case "configmap":
		return checkConfigMapReady(tr)
	case "secret":
		return checkSecretReady(tr)
	case "namespace":
		return checkNamespaceReady(tr)
	case "persistentvolumeclaim":
		return checkPersistentVolumeClaimReady(tr)
	case "persistentvolume":
		return checkPersistentVolumeReady(tr)
	case "customresourcedefinition":
		return checkCRDReady(tr)
		// You could add more logic for DaemonSet, CronJob, etc.
	default:
		// If there's no specialized logic, fallback to a generic conditions check:
		return genericConditionsReady(tr)
	}
}

func checkCRDReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	for _, c := range tr.Status.Conditions {
		if c.Type == "Established" && c.Status == "True" {
			return true
		}
	}
	return false
}

func isObjectPending(tr *apiobjects.TrackedK8SObj) bool {
	// Compare in lower case or exact match, depending on how your code handles these strings
	switch strings.ToLower(tr.Kind) {
	case "pod":
		return checkPodPending(tr)
	case "deployment":
		return checkDeploymentPending(tr)
	case "statefulset":
		return checkStatefulSetPending(tr)
	case "daemonset":
		return checkDaemonSetPending(tr)
	case "service":
		return !checkServiceReady(tr)
	case "serviceaccount":
		return !checkServiceAccountReady(tr)
	case "clusterrolebinding":
		return !checkClusterRoleBindingReady(tr)
	case "clusterrole":
		return !checkClusterRoleReady(tr)
	case "configmap":
		return !checkConfigMapReady(tr)
	case "secret":
		return !checkSecretReady(tr)
	case "namespace":
		return !checkNamespaceReady(tr)
	case "persistentvolumeclaim":
		return checkPersistentVolumeClaimPending(tr)
	case "persistentvolume":
		return checkPersistentVolumePending(tr)
	default:
		return genericIsPending(tr)
	}
}

func isObjectFailed(tr *apiobjects.TrackedK8SObj) bool {
	switch strings.ToLower(tr.Kind) {
	case "pod":
		return checkPodFailed(tr)
	case "deployment":
		return checkDeploymentFailed(tr)
	case "statefulset":
		return checkStatefulSetFailed(tr)
	case "daemonset":
		return checkDaemonSetFailed(tr)
	case "persistentvolumeclaim":
		return checkPersistentVolumeClaimFailed(tr)
	case "persistentvolume":
		return checkPersistentVolumeFailed(tr)
	default:
		return genericIsFailed(tr)
	}
}

// checkPodPending returns true if the Pod's Phase is "Pending"
func checkPodPending(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	return tr.Status.Phase == "Pending"
}

// checkPodFailed returns true if the Pod's Phase is "Failed"
func checkPodFailed(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	return tr.Status.Phase == "Failed"
}

func checkDaemonSetFailed(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	// Look for conditions that indicate failure
	for _, c := range tr.Status.Conditions {
		if c.Type == "Failed" && c.Status == "True" {
			return true
		}
		// Alternatively, check for errors in other conditions
		if c.Type == "Progressing" && c.Status == "False" && strings.Contains(strings.ToLower(c.Reason), "error") {
			return true
		}
	}

	return false
}

func checkDaemonSetPending(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil || tr.Status.Replicas == nil || tr.Status.ReadyReplicas == nil {
		return false
	}

	// Consider it pending if not all replicas are ready
	return *tr.Status.ReadyReplicas < *tr.Status.Replicas
}

// isObjectOkStatus inspects an unstructured Kubernetes object plus its conditions
// to decide if it's considered "ready" or "fully deployed."
// func isObjectOkStatus(tr *apiobjects.TrackedK8SObj) bool {
// 	switch strings.ToLower(tr.Kind) {
// 	case "pod":
// 		return checkPodReady(u, conditions)
// 	case "deployment":
// 		return checkDeploymentReady(u, conditions)
// 	case "statefulset":
// 		return checkStatefulSetReady(u, conditions)
// 	// You could add more logic for DaemonSet, CronJob, etc.
// 	default:
// 		// If there's no specialized logic, fallback to a generic conditions check:
// 		return genericConditionsReady(conditions)
// 	}
// }

// checkPodReady returns true if Pod's phase == "Running" and it has a condition Ready==True.
func checkPodReady(tr *apiobjects.TrackedK8SObj) bool {
	// phase, found, _ := unstructured.NestedString(u.Object, "status", "phase")
	// if !found || phase != "Running" {
	//     return false
	// }
	if tr.Status == nil {
		return false
	}

	if tr.Status.Phase != "Running" {
		return false
	}

	conds := tr.Status.Conditions

	// Also ensure there's a condition type=Ready, status=True
	for _, c := range conds {
		if c.Type == "Ready" && c.Status == "True" {
			return true
		}
	}
	return false
}

func checkNamespaceReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	// Check if the Namespace's phase is "Active"
	return tr.Status.Phase == "Active"
}

// checkDeploymentReady returns true if there's a condition type=Available and status=True
// or if spec.replicas == status.readyReplicas, etc.
func checkDeploymentReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	conds := tr.Status.Conditions
	// Option 1: Condition-based approach
	for _, c := range conds {
		if c.Type == "Available" && c.Status == "True" {
			return true
		}
	}

	// Option 2: Replica-based approach
	// spec.replicas vs status.availableReplicas
	// specReplicas, specFound, _ := unstructured.NestedInt64(u.Object, "spec", "replicas")
	// readyReplicas, statusFound, _ := unstructured.NestedInt64(u.Object, "status", "readyReplicas")
	// if specFound && statusFound && specReplicas == readyReplicas && specReplicas > 0 {
	// 	return true
	// }
	if tr.Status == nil || tr.Status.ReadyReplicas == nil || tr.Status.Replicas == nil {
		return false
	}
	if *tr.Status.Replicas > 0 {
		return *tr.Status.ReadyReplicas == *tr.Status.Replicas
	}
	return false
}

func checkStatefulSetReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil || tr.Status.ReadyReplicas == nil || tr.Status.Replicas == nil {
		return false
	}
	if *tr.Status.Replicas > 0 {
		return *tr.Status.ReadyReplicas == *tr.Status.Replicas
	}
	log.Warnf("StatefulSet %s replicas set to 0?", tr.Name)
	return false
}

func checkDaemonSetReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil || tr.Status.Replicas == nil || tr.Status.ReadyReplicas == nil {
		return false
	}
	// All desired replicas must match the ready replicas
	return *tr.Status.Replicas > 0 && *tr.Status.ReadyReplicas == *tr.Status.Replicas
}

// checkStatefulSetReady checks if status.readyReplicas == status.replicas
// func checkStatefulSetReady(u *unstructured.Unstructured, conds []apiobjects.K8SCondition) bool {
// 	replicas, foundReplicas, _ := unstructured.NestedInt64(u.Object, "status", "replicas")
// 	readyReplicas, foundReady, _ := unstructured.NestedInt64(u.Object, "status", "readyReplicas")
// 	if foundReplicas && foundReady && replicas > 0 && (replicas == readyReplicas) {
// 		return true
// 	}
// 	return false
// }

// genericConditionsReady returns true if there's a condition with status=True
// and type in a known "successful" set, e.g. "Ready", "Available".
//
//	func genericConditionsReady(conds []apiobjects.K8SCondition) bool {
//		successTypes := map[string]bool{"Ready": true, "Available": true}
//		for _, c := range conds {
//			if successTypes[c.Type] && c.Status == "True" {
//				return true
//			}
//		}
//		return false
//	}
func genericConditionsReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	// Some resources (especially many CustomResources) may not publish any readiness-style conditions.
	// In that case, treat "exists" as ready so we don't keep them stuck in PENDING forever.
	if len(tr.Status.Conditions) == 0 {
		return true
	}
	for _, c := range tr.Status.Conditions {
		if (c.Type == "Ready" || c.Type == "Available" || c.Type == "Established") && c.Status == "True" {
			return true
		}
	}
	return false
}

// checkDeploymentPending might return true if there's no condition type=Available==True
// or not enough ready replicas vs. requested replicas.
func checkDeploymentPending(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	// 1. Check conditions if "Available" is missing or "False"
	available := false
	for _, c := range tr.Status.Conditions {
		if c.Type == "Available" && c.Status == "True" {
			available = true
			break
		}
	}
	if !available {
		return true
	}

	// 2. Check if readyReplicas < replicas
	if tr.Status.Replicas != nil && tr.Status.ReadyReplicas != nil {
		if *tr.Status.Replicas > *tr.Status.ReadyReplicas {
			return true
		}
	}
	return false
}

func checkServiceAccountReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	// For ServiceAccount, readiness can be checked by ensuring it exists
	// and optionally ensuring that associated secrets are present.
	exists := tr.Status.Phase == "Active" || tr.Status.Phase == "" // Assume Active or empty phase indicates existence
	if !exists {
		return false
	}

	// Optionally, check for linked secrets if available
	if tr.Status.Conditions != nil {
		for _, cond := range tr.Status.Conditions {
			if cond.Type == "SecretsPopulated" && cond.Status == "True" {
				return true
			}
		}
	}

	// If no explicit conditions, treat existence as readiness
	return true
}

func checkClusterRoleBindingReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	// Check if the ClusterRoleBinding exists
	exists := tr.Status.Phase == "Active" || tr.Status.Phase == ""
	if !exists {
		return false
	}

	// Optionally, check if subjects and roles are correctly associated
	if tr.Status.Conditions != nil {
		for _, cond := range tr.Status.Conditions {
			if cond.Type == "BindingValid" && cond.Status == "True" {
				return true
			}
		}
	}

	// Default to true if the resource exists without explicit errors
	return true
}

func checkClusterRoleReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	// Check if the ClusterRole exists
	exists := tr.Status.Phase == "Active" || tr.Status.Phase == ""
	if !exists {
		return false
	}

	// Optionally, check for rules validity if conditions are present
	if tr.Status.Conditions != nil {
		for _, cond := range tr.Status.Conditions {
			if cond.Type == "RulesValid" && cond.Status == "True" {
				return true
			}
		}
	}

	// Default to true if the resource exists without explicit errors
	return true
}

func checkConfigMapReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	// Check if the ConfigMap exists
	exists := tr.Status.Phase == "Active" || tr.Status.Phase == ""
	if !exists {
		return false
	}

	// Optionally check if the ConfigMap contains required data
	if tr.Status.Conditions != nil {
		for _, cond := range tr.Status.Conditions {
			if cond.Type == "DataValid" && cond.Status == "True" {
				return true
			}
		}
	}

	// Default to true if it exists without explicit errors
	return true
}

func checkSecretReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	// Check if the Secret exists
	exists := tr.Status.Phase == "Active" || tr.Status.Phase == ""
	if !exists {
		return false
	}

	// Optionally check if the Secret contains required keys
	if tr.Status.Conditions != nil {
		for _, cond := range tr.Status.Conditions {
			if cond.Type == "KeysValid" && cond.Status == "True" {
				return true
			}
		}
	}

	// Default to true if it exists without explicit errors
	return true
}

func checkServiceReady(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return true
	}

	if tr.Status.Conditions != nil {
		for _, cond := range tr.Status.Conditions {
			if cond.Type == "Failed" && cond.Status == "True" {
				return false
			}
		}
	}

	// Services are generally ready if they exist and aren't explicitly failed
	// Phase is typically empty for Services, so we don't check for specific phases
	return true
}

// checkDeploymentFailed returns true if there's a condition "ReplicaFailure" == True or
// if a "Progressing" condition is "False" with reason "ProgressDeadlineExceeded".
func checkDeploymentFailed(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}

	for _, c := range tr.Status.Conditions {
		// 1. Condition type=ReplicaFailure
		if c.Type == "ReplicaFailure" && c.Status == "True" {
			return true
		}
		// 2. Condition type=Progressing with reason=ProgressDeadlineExceeded and status=False
		if c.Type == "Progressing" && c.Status == "False" && c.Reason == "ProgressDeadlineExceeded" {
			return true
		}
	}
	return false
}

func checkStatefulSetPending(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil || tr.Status.Replicas == nil || tr.Status.ReadyReplicas == nil {
		return false
	}
	// If we haven't met the desired replica count, consider it pending
	if *tr.Status.ReadyReplicas < *tr.Status.Replicas {
		return true
	}
	return false
}

// checkStatefulSetFailed is a bit more subjective, since by default
// StatefulSets don't always have a "Failed" phase. You might define "failed" if
// there's a condition or if we detect a mismatch that hasn't resolved for a while.
func checkStatefulSetFailed(tr *apiobjects.TrackedK8SObj) bool {
	// You might scan tr.Status.Conditions for something like "Failed".
	// For demonstration, let's see if there's a condition with type=Failed
	if tr.Status == nil {
		return false
	}
	for _, c := range tr.Status.Conditions {
		if c.Type == "Failed" && c.Status == "True" {
			return true
		}
	}
	return false
}

func genericIsPending(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	if len(tr.Status.Conditions) == 0 {
		return false
	}
	// If none of the conditions are "Ready" or "Available" == True, consider it pending
	hasAnyReadyCondition := false
	for _, c := range tr.Status.Conditions {
		if (c.Type == "Ready" || c.Type == "Available" || c.Type == "Established") && c.Status == "True" {
			hasAnyReadyCondition = true
			break
		}
	}
	return !hasAnyReadyCondition
}

func genericIsFailed(tr *apiobjects.TrackedK8SObj) bool {
	if tr.Status == nil {
		return false
	}
	// Look for a condition that indicates error or failure
	for _, c := range tr.Status.Conditions {
		if (c.Type == "Failed" && c.Status == "True") ||
			(c.Type == "Ready" && c.Status == "False" && strings.Contains(strings.ToLower(c.Reason), "error")) {
			return true
		}
	}
	return false
}
