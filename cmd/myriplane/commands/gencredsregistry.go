// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"fmt"
	"time"

	"github.com/myriplane/cmd/myriplane/app"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/server/registry"
	"github.com/myriplane/pkg/store/etcd"
	"github.com/spf13/cobra"
)

func GenCredsRegistryCmd(cmd *cobra.Command, args []string) error {
	logcmd := log.GetSubLogger("gen-creds-registry")
	logcmd.Debugf("Gen creds registry command called")

	// Parse command-line flags
	// regpath is optional:
	regpath, _ := cmd.Flags().GetString("regpath")
	authuser, _ := cmd.Flags().GetString("authuser")
	clusterid, _ := cmd.Flags().GetString("clusterid")
	expireDays, _ := cmd.Flags().GetInt("expire-days")
	allowUpload, _ := cmd.Flags().GetBool("allowupload")
	allowOverwrite, _ := cmd.Flags().GetBool("allowoverwrite")
	allowDelete, _ := cmd.Flags().GetBool("allow-delete")
	allowSuperDelete, _ := cmd.Flags().GetBool("allow-super-delete")

	// If super delete is enabled, automatically enable regular delete
	if allowSuperDelete {
		allowDelete = true
	}

	// Validate flags
	// if regpath == "" {
	// 	return fmt.Errorf("--regpath is required")
	// }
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

	// Create registry server instance
	server := registry.NewServer(
		"/reg/",
		storage,
		app.GetApp().GetRegistryBaseKey(),
		app.GetApp().GetRegistryCredsSubKey(),
		app.GetApp().GetRegistryPublishedArtifactsSubKey(),
		app.GetApp().GetRegistryArtifactsSubKey(),
	)

	// Calculate expiration time
	expire := time.Now().Add(time.Duration(expireDays) * 24 * time.Hour)

	// Generate credentials
	if regpath != "" {
		logcmd.Infof("Generating credentials for image: %s", regpath)
	} else {
		logcmd.Infof("Generating credentials without specific image path")
	}
	creds, imagepath, err := server.GeneratePullPathWithCreds(regpath, clusterid, authuser, expire, allowUpload, allowOverwrite, allowDelete, allowSuperDelete)
	if err != nil {
		logcmd.Errorf("Error generating credentials: %v", err)
		return fmt.Errorf("failed to generate credentials: %v", err)
	}

	// Output the results
	fmt.Printf("Successfully generated credentials:\n")
	fmt.Printf("  Username: %s\n", creds.Username)
	fmt.Printf("  Password: %s\n", creds.Password)
	if imagepath != "" {
		fmt.Printf("  Image Path: %s\n", imagepath)
	}
	fmt.Printf("  Expires: %s\n", expire.Format(time.RFC3339))
	fmt.Printf("  Allow Upload: %t\n", creds.AllowUpload)
	fmt.Printf("  Allow Overwrite: %t\n", creds.AllowOverwrite)
	fmt.Printf("  Allow Delete: %t\n", creds.AllowDelete)
	fmt.Printf("  Allow Super Delete: %t\n", creds.AllowAnyDelete)

	if clusterid != "" {
		fmt.Printf("  Cluster ID: %s\n", clusterid)
	} else {
		fmt.Printf("  User ID: %s\n", authuser)
	}

	return nil
}
