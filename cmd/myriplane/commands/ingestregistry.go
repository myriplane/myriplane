// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/spf13/cobra"
)

// Represents the structure of the manifest.json file inside a 'docker save' tarball.
type DockerSaveManifest struct {
	Config   string   `json:"Config"`
	RepoTags []string `json:"RepoTags"`
	Layers   []string `json:"Layers"`
}

func IngestRegistryCmd(cmd *cobra.Command, args []string) error {
	logcmd := log.GetSubLogger("ingest-registry")
	logcmd.Debugf("Ingest registry command called")

	// Parse command-line flags
	tarfile, _ := cmd.Flags().GetString("tar")
	repo, _ := cmd.Flags().GetString("repo")
	tag, _ := cmd.Flags().GetString("tag")
	dataFolder, _ := cmd.Flags().GetString("data-folder")

	if tarfile == "" || repo == "" || tag == "" {
		return fmt.Errorf("flags required: --tar, --repo, --tag")
	}

	// Determine the registry data directory
	var baseDir string
	if dataFolder != "" {
		// Use the provided data-folder flag, no need to load config
		baseDir = dataFolder
		logcmd.Infof("Using registry data directory from --data-folder: %s", baseDir)
	} else {
		// Load config to get the registry data directory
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

		// Use the registry data path from config
		baseDir = cfg.RegistryData
		if baseDir == "" {
			baseDir = "./registry-data" // fallback default
		}
		logcmd.Infof("Using registry data directory from config: %s", baseDir)
	}

	// Define the paths where registry data is stored.
	blobsDir := filepath.Join(baseDir, "blobs")
	imagesDir := filepath.Join(baseDir, "images", repo)

	// Ensure these directories exist.
	err := os.MkdirAll(blobsDir, 0755)
	if err != nil {
		return fmt.Errorf("failed to create blobs directory: %v", err)
	}
	err = os.MkdirAll(imagesDir, 0755)
	if err != nil {
		return fmt.Errorf("failed to create images directory: %v", err)
	}

	// Create a temporary directory to unpack the tarball.
	tmpDir, err := os.MkdirTemp("", "ingest-*")
	if err != nil {
		return fmt.Errorf("failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }() // Clean up temp directory when done.

	// --- 2. Unpack the .tar file ---
	logcmd.Infof("Unpacking %s to temporary directory...", tarfile)
	file, err := os.Open(tarfile)
	if err != nil {
		return fmt.Errorf("failed to open tar file: %v", err)
	}
	defer func() { _ = file.Close() }()

	tr := tar.NewReader(file)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		} // End of archive
		if err != nil {
			return fmt.Errorf("tar reading error: %v", err)
		}

		targetPath := filepath.Join(tmpDir, hdr.Name)
		if hdr.Typeflag == tar.TypeDir {
			_ = os.MkdirAll(targetPath, 0755)
			continue
		}

		// Create the file and copy the contents.
		f, err := os.Create(targetPath)
		if err != nil {
			return fmt.Errorf("failed to create file in temp dir: %v", err)
		}
		if _, err := io.Copy(f, tr); err != nil {
			return fmt.Errorf("failed to copy file content: %v", err)
		}
		_ = f.Close()
	}

	// --- 3. Process Blobs and Generate a V2 Manifest ---
	logcmd.Infof("Processing image components...")

	// Read the original manifest from the tarball to know which files are which.
	manifestData, err := os.ReadFile(filepath.Join(tmpDir, "manifest.json"))
	if err != nil {
		return fmt.Errorf("could not find manifest.json in tar archive: %v", err)
	}

	var saveManifests []DockerSaveManifest
	err = json.Unmarshal(manifestData, &saveManifests)
	if err != nil {
		return fmt.Errorf("failed to unmarshal manifest: %v", err)
	}
	if len(saveManifests) == 0 {
		return fmt.Errorf("no manifests found in tar archive")
	}
	saveManifest := saveManifests[0]

	// Process the Config Blob
	configPath := filepath.Join(tmpDir, saveManifest.Config)
	configDigest, configSize, err := processBlob(configPath, blobsDir, logcmd)
	if err != nil {
		return fmt.Errorf("failed to process config blob: %v", err)
	}
	logcmd.Infof("  - Processed config: %s", configDigest)

	// Process each Layer Blob
	var layerDescriptors []map[string]interface{}
	for _, layerFile := range saveManifest.Layers {
		layerPath := filepath.Join(tmpDir, layerFile)
		layerDigest, layerSize, err := processBlob(layerPath, blobsDir, logcmd)
		if err != nil {
			return fmt.Errorf("failed to process layer blob %s: %v", layerFile, err)
		}
		logcmd.Infof("  - Processed layer: %s", layerDigest)

		layerDescriptors = append(layerDescriptors, map[string]interface{}{
			"mediaType": "application/vnd.docker.image.rootfs.diff.tar.gzip",
			"size":      layerSize,
			"digest":    layerDigest,
		})
	}

	// --- 4. Write the New, API-Compliant Manifest ---
	logcmd.Infof("Generating V2 API manifest...")

	// Create manifest using a struct to ensure consistent field ordering
	type ConfigDescriptor struct {
		MediaType string `json:"mediaType"`
		Size      int64  `json:"size"`
		Digest    string `json:"digest"`
	}

	type LayerDescriptor struct {
		MediaType string `json:"mediaType"`
		Size      int64  `json:"size"`
		Digest    string `json:"digest"`
	}

	type V2Manifest struct {
		SchemaVersion int               `json:"schemaVersion"`
		MediaType     string            `json:"mediaType"`
		Config        ConfigDescriptor  `json:"config"`
		Layers        []LayerDescriptor `json:"layers"`
	}

	// Build layer descriptors
	var manifestLayers []LayerDescriptor
	for _, layer := range layerDescriptors {
		manifestLayers = append(manifestLayers, LayerDescriptor{
			MediaType: layer["mediaType"].(string),
			Size:      layer["size"].(int64),
			Digest:    layer["digest"].(string),
		})
	}

	v2manifest := V2Manifest{
		SchemaVersion: 2,
		MediaType:     "application/vnd.docker.distribution.manifest.v2+json",
		Config: ConfigDescriptor{
			MediaType: "application/vnd.docker.container.image.v1+json",
			Size:      configSize,
			Digest:    configDigest,
		},
		Layers: manifestLayers,
	}

	// Marshal manifest in canonical form (compact, no indentation) for proper digest calculation
	manifestBytes, _ := json.Marshal(v2manifest)
	// The manifest is saved to a file named after the tag.
	finalManifestPath := filepath.Join(imagesDir, tag)
	err = os.WriteFile(finalManifestPath, manifestBytes, 0644)
	if err != nil {
		return fmt.Errorf("failed to write manifest: %v", err)
	}

	fmt.Printf("\nSuccess! Ingested image and saved manifest to:\n%s\n", finalManifestPath)
	fmt.Printf("Registry is now ready to serve '%s:%s'.\n", repo, tag)

	return nil
}

// processBlob moves a file to the content-addressable blob store.
// It calculates the file's SHA256 hash and size, then copies the file to its hash location.
func processBlob(path string, blobsDir string, logger *log.Sublogger) (digest string, size int64, err error) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return
	}
	size = info.Size()

	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return
	}
	hash := fmt.Sprintf("%x", h.Sum(nil))
	digest = "sha256:" + hash

	// Copy the file to the blob store, named by its hash.
	newPath := filepath.Join(blobsDir, hash)

	// Reopen the file for copying
	srcFile, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("failed to reopen source file: %v", err)
	}
	defer func() { _ = srcFile.Close() }()

	// Create the destination file
	dstFile, err := os.Create(newPath)
	if err != nil {
		return "", 0, fmt.Errorf("failed to create destination file: %v", err)
	}
	defer func() { _ = dstFile.Close() }()

	// Copy the contents
	if _, err = io.Copy(dstFile, srcFile); err != nil {
		return "", 0, fmt.Errorf("failed to copy blob: %v", err)
	}

	logger.Debugf("  - Copied blob to: %s", newPath)

	// Clean up the empty parent directory left behind (e.g., the hash-named dir for layer.tar).
	parentDir := filepath.Dir(path)
	if files, err := os.ReadDir(parentDir); len(files) == 0 {
		if err != nil {
			return "", 0, fmt.Errorf("failed to read parent directory: %v", err)
		}
		if err := os.Remove(parentDir); err != nil {
			return "", 0, fmt.Errorf("failed to remove parent directory: %v", err)
		}
	}

	return
}
