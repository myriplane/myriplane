// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"context"

	"github.com/myriplane/config"
	loglib "github.com/myriplane/log"
	versionspec "github.com/myriplane/pkg/apispec/v1/version"
)

var versionLogger = loglib.GetTaggedLogger("VER", "Version service")

// VersionService implements the VersionService gRPC interface
type VersionService struct {
	versionspec.UnimplementedVersionServiceServer
	logger     *loglib.TaggedLogger
	appVersion string
	buildTime  string
}

// NewVersionService creates a new version service instance
func NewVersionService(appVersion, buildTime string) *VersionService {
	return &VersionService{
		logger:     versionLogger,
		appVersion: appVersion,
		buildTime:  buildTime,
	}
}

// Get implements the version endpoint
func (v *VersionService) Get(ctx context.Context, req *versionspec.VersionRequest) (*versionspec.VersionResponse, error) {
	v.logger.Debugf("Version information requested")

	response := &versionspec.VersionResponse{
		Version:    v.appVersion,
		BuildTime:  v.buildTime,
		LibVersion: config.Version,
	}

	v.logger.Debugf("Version response: version=%s, build_time=%s, lib_version=%s",
		response.Version, response.BuildTime, response.LibVersion)

	return response, nil
}
