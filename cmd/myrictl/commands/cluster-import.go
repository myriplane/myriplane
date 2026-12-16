// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	clusterspec "github.com/myriplane/pkg/apispec/v1/cluster"
	commonspec "github.com/myriplane/pkg/apispec/v1/common"
	clusterutil "github.com/myriplane/pkg/controller/cluster"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/anypb"
)

type ClusterImporter struct {
	logger        *log.Sublogger
	config        *config.CtlConfig
	runtimeConfig *config.CtlRunOpts
	reqFactory    *request.ReqFactory
}

func NewClusterImporter(logger *log.Sublogger, conf *config.CtlConfig, runtimeConf *config.CtlRunOpts, reqFactory *request.ReqFactory) *ClusterImporter {
	return &ClusterImporter{
		logger:        logger,
		config:        conf,
		runtimeConfig: runtimeConf,
		reqFactory:    reqFactory,
	}
}

func (ci *ClusterImporter) validateConfig() error {
	if ci.config.APIUrl == "" {
		return fmt.Errorf("API URL is not configured. Please run config first")
	}
	return nil
}

func (ci *ClusterImporter) getOverwriteIdentity() string {
	if ci.runtimeConfig.OverwriteClusterInfo == "" {
		return ""
	}

	someid := ci.runtimeConfig.OverwriteClusterInfo
	someuuid, err := apiobjects.IfFromShortFormClusterUuid(someid)
	if err != nil {
		ci.logger.Debugf("overwriteidentity is not a short form uuid or uuid: %v", err)
		return someid
	}
	return someuuid
}

func (ci *ClusterImporter) importViaGRPC(ctx context.Context, kubeconfigPaths []string) error {
	grpcaddr := config.CtlBaseURL()
	ci.logger.Debugf("Connecting to GRPC @ %s", grpcaddr)

	grpcconn, err := ci.reqFactory.GetGRPCConn(grpcaddr)
	if err != nil {
		return fmt.Errorf("error creating grpc connection: %w", err)
	}
	defer func() { _ = grpcconn.Close() }()

	svc := clusterspec.NewClusterServiceClient(grpcconn)
	overwriteIdentity := ci.getOverwriteIdentity()

	for _, kubeconfigPath := range kubeconfigPaths {
		if err := ci.importSingleClusterGRPC(ctx, svc, kubeconfigPath, overwriteIdentity); err != nil {
			return err
		}
	}
	return nil
}

func (ci *ClusterImporter) importSingleClusterGRPC(ctx context.Context, svc clusterspec.ClusterServiceClient, kubeconfigPath, overwriteIdentity string) error {
	clusterData, err := clusterutil.ImportKubeConfig(kubeconfigPath, ci.runtimeConfig.ClusterName, false)
	if err != nil {
		return fmt.Errorf("failed to import kubeconfig: %w", err)
	}

	clusterData.OverwriteIdentity = overwriteIdentity
	res, err := svc.ClusterImport(ctx, clusterData)
	if err != nil {
		ci.logger.Errorf("Error sending request: %+v", err)
		grpcStatus, ok := status.FromError(err)
		if ok {
			return ci.handleGRPCError(grpcStatus)
		}
		return fmt.Errorf("request failed: %w", err)
	}

	ci.logger.Debugf("Request successful")
	ci.logger.Infof("Details: %+v", res)
	return nil
}

func (ci *ClusterImporter) handleGRPCError(grpcStatus *status.Status) error {
	ci.logger.Errorf("gRPC error: %v, %v", grpcStatus.Code(), grpcStatus.Message())
	for _, errorDetail := range grpcStatus.Details() {
		switch detailType := errorDetail.(type) {
		case *anypb.Any:
			myriError := &commonspec.MyriError{}
			if err := detailType.UnmarshalTo(myriError); err == nil {
				ci.logger.Errorf("Custom error detail: %v", myriError)
			} else {
				ci.logger.Errorf("Failed to unmarshal custom error detail: %v", err)
			}
		default:
			ci.logger.Errorf("Unexpected error detail: %v", detailType)
		}
	}
	return fmt.Errorf("gRPC request failed: %v", grpcStatus.Message())
}

func (ci *ClusterImporter) importViaHTTP(ctx context.Context, kubeconfigPaths []string) error {
	overwriteIdentity := ci.getOverwriteIdentity()

	for _, kubeconfigPath := range kubeconfigPaths {
		if err := ci.importSingleClusterHTTP(ctx, kubeconfigPath, overwriteIdentity); err != nil {
			return err
		}
	}
	return nil
}

func (ci *ClusterImporter) importSingleClusterHTTP(ctx context.Context, kubeconfigPath, overwriteIdentity string) error {
	clusterData, err := clusterutil.ImportKubeConfig(kubeconfigPath, ci.runtimeConfig.ClusterName, false)
	if err != nil {
		return fmt.Errorf("failed to import kubeconfig: %w", err)
	}

	clusterData.OverwriteIdentity = overwriteIdentity
	resp, err := ci.reqFactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "clusters", "import"), clusterData)
	if err != nil {
		return fmt.Errorf("error sending request: %w", err)
	}

	return ci.handleHTTPResponse(resp)
}

func (ci *ClusterImporter) handleHTTPResponse(resp *http.Response) error {
	if resp == nil {
		return fmt.Errorf("received nil response")
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("request failed with status: %s", resp.Status)
	}

	if resp.Body == nil {
		return nil
	}

	var respinfo clusterspec.ImportClusterResponse
	bodyb, err := utils.ReadCloserToBytes(resp.Body)
	if err != nil {
		return fmt.Errorf("error reading response: %w", err)
	}

	if err := protojson.Unmarshal(bodyb, &respinfo); err != nil {
		if ci.config.Debug {
			details := utils.GetJSONErrorContextPretty(err, bodyb)
			ci.logger.Errorf("Error context: %v", details)
		} else {
			details := utils.GetJSONErrorContext(err, bodyb)
			ci.logger.Errorf("Error context: %v", details)
		}
		return fmt.Errorf("error unmarshalling response: %w", err)
	}

	ci.logger.Debugf("Response: %+v", &respinfo)
	return nil
}

func CmdClusterImport(cmd *cobra.Command, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("need one or more kubeconfig files")
	}
	fmt.Println("args", args)

	SetLogLevel()
	conf := config.GetCtlConfig()
	runtimeConf := config.GetCtlRuntimeConfig()
	logger := log.GetSubLogger("status")

	if err := validateConfigFile(logger); err != nil {
		return err
	}

	reqFactory, err := GetReqFactoryForConfig()
	if err != nil {
		return fmt.Errorf("could not create request factory: %w", err)
	}

	importer := NewClusterImporter(logger, conf, runtimeConf, reqFactory)
	if err := importer.validateConfig(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(runtimeConf.Timeout)*time.Second)
	defer cancel()

	if runtimeConf.LoginAdmin {
		logger.Infof("Logging in as admin")
	} else {
		logger.Infof("Logging in as user")
	}

	if runtimeConf.GrpcIfPossible {
		return importer.importViaGRPC(ctx, args)
	}
	return importer.importViaHTTP(ctx, args)
}

func validateConfigFile(logger *log.Sublogger) error {
	readErr, processErr := config.GetCtlConfigStatus()
	if readErr != nil {
		logger.Errorf("Config read error: %v", readErr)
		return fmt.Errorf("config not setup: %w", readErr)
	}
	if processErr != nil {
		return fmt.Errorf("error processing config file: %w", processErr)
	}
	return nil
}
