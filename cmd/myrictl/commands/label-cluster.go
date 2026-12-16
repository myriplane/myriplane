// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

var LabelClusterCmd = &cobra.Command{
	Use:   "cluster <cluster-name|uuid> [key=value ...] [key- ...]",
	Short: "Set or remove labels on a cluster",
	Long:  `Set or remove Kubernetes-style labels on a cluster.`,
	Args:  cobra.MinimumNArgs(2), // cluster-name + at least one label spec
	RunE:  cmdLabelCluster,
}

func parseLabelArgs(specs []string) (labelsToSet, labelsToRemove map[string]string, err error) {
	labelsToSet = make(map[string]string)
	labelsToRemove = make(map[string]string)

	for _, spec := range specs {
		if spec == "" {
			return nil, nil, fmt.Errorf("empty label spec")
		}
		eqIdx := strings.Index(spec, "=")
		switch {
		case eqIdx > 0:
			labelsToSet[spec[:eqIdx]] = spec[eqIdx+1:]
		case strings.HasSuffix(spec, "-") && eqIdx < 0:
			key := strings.TrimSuffix(spec, "-")
			if key == "" {
				return nil, nil, fmt.Errorf("invalid label spec %q: key cannot be empty before the trailing dash", spec)
			}
			labelsToRemove[key] = ""
		default:
			return nil, nil, fmt.Errorf(
				"invalid label spec %q: use key=value to set or key- (trailing dash) to remove", spec)
		}
	}
	return labelsToSet, labelsToRemove, nil
}

func cmdLabelCluster(cmd *cobra.Command, args []string) error {
	SetLogLevel()
	logcmd := log.GetSubLogger("label-cluster")
	config.ReportAndExitOnInvalidConfig()

	clusterIdentifier := args[0]
	labelSpecs := args[1:]

	labelsToSet, labelsToRemove, err := parseLabelArgs(labelSpecs)
	if err != nil {
		return err
	}

	// Merge into a single wire map.  Empty value = server-side delete sentinel.
	mergedLabels := make(map[string]string, len(labelsToSet)+len(labelsToRemove))
	for labelKey, labelValue := range labelsToSet {
		logcmd.Debugf("will set label: %s=%s", labelKey, labelValue)
		mergedLabels[labelKey] = labelValue
	}
	for labelKey := range labelsToRemove {
		logcmd.Debugf("will remove label: %s", labelKey)
		mergedLabels[labelKey] = "" // empty string → server-side delete sentinel
	}

	reqFactory, err := GetReqFactoryForConfig()
	if err != nil {
		return fmt.Errorf("could not create request factory: %v", err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second,
	)
	defer cancel()

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		return labelClusterGRPC(ctx, logcmd, reqFactory, clusterIdentifier, mergedLabels, labelsToSet, labelsToRemove)
	}
	return labelClusterREST(ctx, logcmd, reqFactory, clusterIdentifier, mergedLabels, labelsToSet, labelsToRemove)
}

func labelClusterGRPC(
	ctx context.Context,
	logcmd *log.Sublogger,
	reqFactory *request.ReqFactory,
	clusterIdentifier string,
	mergedLabels, labelsToSet, labelsToRemove map[string]string,
) error {
	grpcAddr := config.CtlBaseURL()
	logcmd.Debugf("Connecting to gRPC @ %s", grpcAddr)

	grpcConn, err := reqFactory.GetGRPCConn(grpcAddr)
	if err != nil {
		return fmt.Errorf("error creating gRPC connection: %v", err)
	}
	defer func() { _ = grpcConn.Close() }()

	clusterSvc := clusterspec.NewClusterServiceClient(grpcConn)
	cluster, err := resolveCluster(ctx, clusterSvc, clusterIdentifier)
	if err != nil {
		return err
	}

	for labelKey := range labelsToRemove {
		if _, exists := cluster.Labels[labelKey]; !exists {
			return fmt.Errorf("label %q is not set on cluster %q — nothing to remove", labelKey, cluster.Name)
		}
	}

	modifyResp, err := clusterSvc.ModifyCluster(ctx, &clusterspec.ModifyClusterRequest{
		ClusterId: cluster.Uuid,
		Cluster: &apiobjects.Cluster{
			Labels: mergedLabels,
		},
	})
	if err != nil {
		return fmt.Errorf("error modifying cluster: %v", err)
	}

	printLabelResult(modifyResp.ClusterId, modifyResp.Status, labelsToSet, labelsToRemove)
	return nil
}

func labelClusterREST(
	ctx context.Context,
	logcmd *log.Sublogger,
	reqFactory *request.ReqFactory,
	clusterIdentifier string,
	mergedLabels, labelsToSet, labelsToRemove map[string]string,
) error {
	listURL := config.CtlAPIPath("api", "v1", "clusters", "list")
	logcmd.Debugf("Resolving cluster %q via REST %s", clusterIdentifier, listURL)

	listResp, err := reqFactory.Send(ctx, http.MethodPost, listURL, &clusterspec.ListClustersRequest{})
	if err != nil {
		return fmt.Errorf("error listing clusters: %v", err)
	}

	bodyBytes, err := utils.ReadCloserToBytes(listResp.Body)
	if err != nil {
		return fmt.Errorf("error reading list clusters response: %v", err)
	}

	var listResult clusterspec.ListClustersResponse
	if err := protojson.Unmarshal(bodyBytes, &listResult); err != nil {
		return fmt.Errorf("error decoding list clusters response: %v", err)
	}

	var clusterUUID, clusterName string
	var clusterLabels map[string]string
	for _, candidate := range listResult.Clusters {
		if candidate.Name == clusterIdentifier || candidate.Uuid == clusterIdentifier {
			clusterUUID = candidate.Uuid
			clusterName = candidate.Name
			clusterLabels = candidate.Labels
			break
		}
	}
	if clusterUUID == "" {
		return fmt.Errorf("cluster %q not found", clusterIdentifier)
	}

	// Client-side existence check for removes.
	for labelKey := range labelsToRemove {
		if _, exists := clusterLabels[labelKey]; !exists {
			return fmt.Errorf("label %q is not set on cluster %q — nothing to remove", labelKey, clusterName)
		}
	}
	modifyURL := config.CtlAPIPath("api", "v1", "clusters", "modify")
	logcmd.Debugf("Sending ModifyCluster to %s (clusterId=%s)", modifyURL, clusterUUID)

	modifyResp, err := reqFactory.Send(ctx, http.MethodPost, modifyURL, &clusterspec.ModifyClusterRequest{
		ClusterId: clusterUUID,
		Cluster: &apiobjects.Cluster{
			Labels: mergedLabels,
		},
	})
	if err != nil {
		return fmt.Errorf("error modifying cluster: %v", err)
	}

	modifyBodyBytes, err := utils.ReadCloserToBytes(modifyResp.Body)
	if err != nil {
		return fmt.Errorf("error reading modify cluster response: %v", err)
	}

	var modifyResult clusterspec.ModifyClusterResponse
	if err := protojson.Unmarshal(modifyBodyBytes, &modifyResult); err != nil {
		return fmt.Errorf("error decoding modify cluster response: %v", err)
	}

	printLabelResult(modifyResult.ClusterId, modifyResult.Status, labelsToSet, labelsToRemove)
	return nil
}

func printLabelResult(clusterID, status string, labelsToSet, labelsToRemove map[string]string) {
	fmt.Printf("Labels updated on cluster %s (status: %s)\n", clusterID, status)
	for labelKey, labelValue := range labelsToSet {
		fmt.Printf("  set: %s=%s\n", labelKey, labelValue)
	}
	for labelKey := range labelsToRemove {
		fmt.Printf("  removed: %s\n", labelKey)
	}
}

func resolveCluster(ctx context.Context, clusterSvc clusterspec.ClusterServiceClient, clusterIdentifier string) (*apiobjects.Cluster, error) {
	listResp, err := clusterSvc.ListClusters(ctx, &clusterspec.ListClustersRequest{})
	if err != nil {
		return nil, fmt.Errorf("error listing clusters: %v", err)
	}
	for _, candidate := range listResp.Clusters {
		if candidate.Name == clusterIdentifier || candidate.Uuid == clusterIdentifier {
			return candidate, nil
		}
	}
	return nil, fmt.Errorf("cluster %q not found", clusterIdentifier)
}
