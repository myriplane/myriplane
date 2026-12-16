// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
)

// Represents the structure of the manifest.json file inside a 'docker save' tarball.
type DockerSaveManifest struct {
	Config   string   `json:"Config"`
	RepoTags []string `json:"RepoTags"`
	Layers   []string `json:"Layers"`
}

func main() {
	// --- 1. Parse Command-Line Arguments ---
	tarfile := flag.String("tar", "", "Path to the docker save .tar file")
	repo := flag.String("repo", "", "Repository name for the image (e.g., my-app)")
	tag := flag.String("tag", "", "The unique tag to assign to this image")
	baseDir := flag.String("base-dir", "./registry_data", "Path to the base directory for the registry data")
	flag.Parse()

	if *tarfile == "" || *repo == "" || *tag == "" {
		fmt.Println("Usage: go run ingest.go --tar <file.tar> --repo <name> --tag <tag>")
		flag.Usage()
		os.Exit(1)
	}

	// Define the paths where registry data is stored.
	blobsDir := filepath.Join(*baseDir, "blobs")
	imagesDir := filepath.Join(*baseDir, "images", *repo)

	// Ensure these directories exist.
	if err := os.MkdirAll(blobsDir, 0755); err != nil {
		log.Fatalf("Failed to create blobs directory: %v", err)
	}
	if err := os.MkdirAll(imagesDir, 0755); err != nil {
		log.Fatalf("Failed to create images directory: %v", err)
	}

	// Create a temporary directory to unpack the tarball.
	tmpDir, err := os.MkdirTemp("", "ingest-*")
	if err != nil {
		log.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }() // Clean up temp directory when done.

	// --- 2. Unpack the .tar file ---
	log.Printf("Unpacking %s to temporary directory...", *tarfile)
	file, err := os.Open(*tarfile)
	if err != nil {
		log.Fatalf("Failed to open tar file: %v", err)
	}
	defer func() { _ = file.Close() }()

	tr := tar.NewReader(file)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		} // End of archive
		if err != nil {
			log.Fatalf("Tar reading error: %v", err)
		}

		targetPath := filepath.Join(tmpDir, hdr.Name)
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				log.Fatalf("Failed to create directory: %v", err)
			}
			continue
		}

		// Create the file and copy the contents.
		f, err := os.Create(targetPath)
		if err != nil {
			log.Fatalf("Failed to create file in temp dir: %v", err)
		}
		if _, err := io.Copy(f, tr); err != nil {
			log.Fatalf("Failed to copy file content: %v", err)
		}
		_ = f.Close()
	}

	// --- 3. Process Blobs and Generate a V2 Manifest ---
	log.Println("Processing image components...")

	// Read the original manifest from the tarball to know which files are which.
	manifestData, err := os.ReadFile(filepath.Join(tmpDir, "manifest.json"))
	if err != nil {
		log.Fatalf("Could not find manifest.json in tar archive: %v", err)
	}

	var saveManifests []DockerSaveManifest
	if err := json.Unmarshal(manifestData, &saveManifests); err != nil {
		log.Fatalf("Failed to unmarshal manifest: %v", err)
	}
	if len(saveManifests) == 0 {
		log.Fatal("No manifests found in tar archive")
	}
	saveManifest := saveManifests[0]

	// Process the Config Blob
	configPath := filepath.Join(tmpDir, saveManifest.Config)
	configDigest, configSize, err := processBlob(configPath, blobsDir)
	if err != nil {
		log.Fatalf("Failed to process config blob: %v", err)
	}
	log.Printf("  - Processed config: %s", configDigest)

	// Process each Layer Blob
	var layerDescriptors []map[string]interface{}
	for _, layerFile := range saveManifest.Layers {
		layerPath := filepath.Join(tmpDir, layerFile)
		layerDigest, layerSize, err := processBlob(layerPath, blobsDir)
		if err != nil {
			log.Fatalf("Failed to process layer blob %s: %v", layerFile, err)
		}
		log.Printf("  - Processed layer: %s", layerDigest)

		layerDescriptors = append(layerDescriptors, map[string]interface{}{
			"mediaType": "application/vnd.docker.image.rootfs.diff.tar.gzip",
			"size":      layerSize,
			"digest":    layerDigest,
		})
	}

	// --- 4. Write the New, API-Compliant Manifest ---
	log.Println("Generating V2 API manifest...")
	v2manifest := map[string]interface{}{
		"schemaVersion": 2,
		"mediaType":     "application/vnd.docker.distribution.manifest.v2+json",
		"config": map[string]interface{}{
			"mediaType": "application/vnd.docker.container.image.v1+json",
			"size":      configSize,
			"digest":    configDigest,
		},
		"layers": layerDescriptors,
	}

	manifestBytes, _ := json.MarshalIndent(v2manifest, "", "  ")
	// The manifest is saved to a file named after the tag.
	finalManifestPath := filepath.Join(imagesDir, *tag)
	if err := os.WriteFile(finalManifestPath, manifestBytes, 0644); err != nil {
		log.Fatalf("Failed to write manifest file: %v", err)
	}

	fmt.Printf("\nSuccess! Ingested image and saved manifest to:\n%s\n", finalManifestPath)
	fmt.Printf("Registry is now ready to serve '%s:%s'.\n", *repo, *tag)
}

// processBlob moves a file to the content-addressable blob store.
// It calculates the file's SHA256 hash and size, then copies the file to its hash location.
func processBlob(path string, blobsDir string) (digest string, size int64, err error) {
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

	log.Printf("  - Copied blob to: %s", newPath)

	// Clean up the empty parent directory left behind (e.g., the hash-named dir for layer.tar).
	parentDir := filepath.Dir(path)
	if files, err := os.ReadDir(parentDir); len(files) == 0 {
		if err!=nil{
			return digest,size, fmt.Errorf("error reading parentDir:%s, err:%v",parentDir,err)
		}
		
		err = os.Remove(parentDir)
		if err !=nil {
			return digest,size,fmt.Errorf("error removing parentDir:%s err:%v",parentDir,err)
		}
	}

	return
}
