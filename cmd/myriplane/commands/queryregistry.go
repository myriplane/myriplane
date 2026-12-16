// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"
	"time"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/server/registry"
	"github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/store/etcd"
	"github.com/spf13/cobra"
)

func QueryRegistryCmd(cmd *cobra.Command, args []string) error {
	logcmd := log.GetSubLogger("query-registry")
	logcmd.Debugf("Query registry command called")

	// Parse command-line flags
	authuser, _ := cmd.Flags().GetString("authuser")
	clusterid, _ := cmd.Flags().GetString("clusterid")

	// Validate flags
	if authuser == "" && clusterid == "" {
		return fmt.Errorf("either --authuser or --clusterid is required")
	}
	if authuser != "" && clusterid != "" {
		return fmt.Errorf("only one of --authuser or --clusterid should be provided")
	}

	// Load config
	conffiles, err := config.GetConfigFiles()
	if err != nil {
		logcmd.Errorf("Error getting config files: %v", err)
		return err
	}

	cfg, err := config.ReadConfig(conffiles.ConfPath, true)
	if err != nil {
		logcmd.Errorf("Error reading config: %v", err)
		return err
	}

	// Create etcd storage connection
	etcdConfig := &config.EtcdConfig{
		Endpoints: cfg.Etcd.GetEndpoints(),
		TLSCert:   cfg.Etcd.TLSCert,
		TLSKey:    cfg.Etcd.TLSKey,
		TLSCA:     cfg.Etcd.TLSCA,
		Namespace: cfg.Etcd.Namespace,
	}

	storage, err := etcd.NewEtcdStore(etcdConfig)
	if err != nil {
		logcmd.Errorf("Error creating etcd store: %v", err)
		return fmt.Errorf("failed to connect to storage: %v", err)
	}

	// Determine which ID to use for query
	var queryId string
	var queryType string
	if clusterid != "" {
		queryId = clusterid
		queryType = "Cluster"
	} else {
		queryId = authuser
		queryType = "User"
	}

	fmt.Printf("Querying registry artifacts for %s ID: %s\n\n", queryType, queryId)

	// Query credentials
	fmt.Println("=== Credentials ===")
	credKey := storage.Join(registry.DEFAULT_STORAGE_BASE_KEY, registry.DEFAULT_STORAGE_SUB_KEY_CREDS, queryId)
	credObj, err := storage.GetObject(credKey)
	if err != nil || credObj == nil {
		fmt.Println("No credentials found")
	} else {
		creds, ok := credObj.(*registry.Creds)
		if ok {
			fmt.Printf("  Username: %s\n", creds.Username)
			fmt.Printf("  Password: %s\n", creds.Password)
			fmt.Printf("  Created: %s\n", time.Unix(creds.Created, 0).Format(time.RFC3339))
			if creds.Expiration > 0 {
				fmt.Printf("  Expires: %s\n", time.Unix(creds.Expiration, 0).Format(time.RFC3339))
			}
			fmt.Printf("  Allow Upload: %t\n", creds.AllowUpload)
			fmt.Printf("  Allow Overwrite: %t\n", creds.AllowOverwrite)
			fmt.Printf("  Cluster ID: %s\n", creds.ClusterId)
		}
	}

	// Query published artifacts by cluster/user ID
	fmt.Println("\n=== Published Artifacts ===")

	// Get all objects with the cluster/user ID index
	baseKey := storage.Join(registry.DEFAULT_STORAGE_BASE_KEY, registry.DEFAULT_STORAGE_SUB_KEY_PUBLISHED_ARTIFACTS)

	// We need to get objects by index - using GetObjectsByIndex
	// First, let's list all published artifacts and filter by cluster ID
	allArtifacts, err := storage.GetAll(baseKey)
	if err != nil {
		logcmd.Debugf("Error getting all artifacts: %v", err)
	}

	artifactCount := 0
	for _, data := range allArtifacts {
		// Try to deserialize each artifact
		wrapper := common.NewUnwrappable(data)
		if err := wrapper.Unwrap(); err != nil {
			continue
		}

		artifact, ok := wrapper.Obj().(*registry.PublishedArtifact)
		if !ok {
			continue
		}

		// Check if this artifact belongs to the requested cluster/user
		if (clusterid != "" && artifact.ClusterId == queryId) || (authuser != "" && artifact.UserId == queryId) {
			artifactCount++
			fmt.Printf("\n  Artifact #%d:\n", artifactCount)
			fmt.Printf("    UUID: %s\n", artifact.Uuid)
			fmt.Printf("    Created: %s\n", time.Unix(artifact.Created, 0).Format(time.RFC3339))
			fmt.Printf("    Registry Path: %s\n", artifact.Repomanifestpath)
			fmt.Printf("    Tag: %s\n", artifact.Tag)
			fmt.Printf("    URL Path: %s\n", artifact.UrlPath)
			if artifact.ClusterId != "" {
				fmt.Printf("    Cluster ID: %s\n", artifact.ClusterId)
			}
			if artifact.UserId != "" {
				fmt.Printf("    User ID: %s\n", artifact.UserId)
			}

			// Show the unique image path for docker pull
			if artifact.UniqueImagePath != "" {
				fmt.Printf("    Unique Image Path: %s\n", artifact.UniqueImagePath)
				fmt.Printf("    Pull Command: docker pull myrireg/%s\n", artifact.UniqueImagePath)
			}
		}
	}

	if artifactCount == 0 {
		fmt.Println("No published artifacts found")
	} else {
		fmt.Printf("\nTotal artifacts found: %d\n", artifactCount)
	}

	return nil
}
