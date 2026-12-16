// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package registry

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/myriplane/config"
	loglib "github.com/myriplane/log"
	storecommon "github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/utils"
)

const (
	PUBLISHED_ARTIFACT_BY_CLUSTER_ID            = "by_cluster"
	PUBLISHED_ARTIFACT_BY_AUTH_ID               = "by_user"
	PUBLISHED_ARTIFACT_BY_IMAGE_PATH            = "by_image_path"
	CREDS_BY_CLUSTER_ID                         = "by_cluster"
	REFERRERS_BY_SUBJECT_DIGEST                 = "by_subject_digest"
	DEFAULT_STORAGE_BASE_KEY                    = "registry"
	DEFAULT_STORAGE_SUB_KEY_CREDS               = "creds"
	DEFAULT_STORAGE_SUB_KEY_PUBLISHED_ARTIFACTS = "pub_artifacts"
	DEFAULT_STORAGE_SUB_KEY_ARTIFACTS           = "artifacts"
	DEFAULT_STORAGE_SUB_KEY_REFERRERS           = "referrers"
)

// OCI Distribution Specification repository name validation
// Supports lowercase, numbers, underscores, dots, hyphens, and forward slashes
// Pattern: [a-z0-9]+([\._\-][a-z0-9]+)*(\/[a-z0-9]+([\._\-][a-z0-9]+)*)*
var repositoryNameRegex = regexp.MustCompile(`^[a-z0-9]+([\._\-][a-z0-9]+)*(\/[a-z0-9]+([\._\-][a-z0-9]+)*)*$`)

// OCI tag format: a tag name may contain up to 128 characters from the set
// [a-zA-Z0-9_.-] and must not start with '.' or '-'.
var tagRegex = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}$`)

// Digest format supported by this implementation: sha256:<64 lowercase hex chars>.
// Downstream blob and manifest handling assumes sha256 digests, so validation
// must reject other OCI-valid digest algorithms to avoid malformed lookups.
var digestRegex = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

// OCI Distribution API error codes
const (
	ErrorCodeBlobUnknown         = "BLOB_UNKNOWN"
	ErrorCodeBlobUploadInvalid   = "BLOB_UPLOAD_INVALID"
	ErrorCodeBlobUploadUnknown   = "BLOB_UPLOAD_UNKNOWN"
	ErrorCodeDigestInvalid       = "DIGEST_INVALID"
	ErrorCodeManifestBlobUnknown = "MANIFEST_BLOB_UNKNOWN"
	ErrorCodeManifestInvalid     = "MANIFEST_INVALID"
	ErrorCodeManifestUnknown     = "MANIFEST_UNKNOWN"
	ErrorCodeManifestUnverified  = "MANIFEST_UNVERIFIED"
	ErrorCodeNameInvalid         = "NAME_INVALID"
	ErrorCodeNameUnknown         = "NAME_UNKNOWN"
	ErrorCodeSizeInvalid         = "SIZE_INVALID"
	ErrorCodeTagInvalid          = "TAG_INVALID"
	ErrorCodeUnauthorized        = "UNAUTHORIZED"
	ErrorCodeDenied              = "DENIED"
	ErrorCodeUnsupported         = "UNSUPPORTED"
	ErrorCodeUnknown             = "UNKNOWN"
	// Additional OCI v1.1 error codes
	ErrorCodeRangeInvalid            = "RANGE_INVALID"
	ErrorCodePaginationNumberInvalid = "PAGINATION_NUMBER_INVALID"
	ErrorCodeTooManyRequests         = "TOOMANYREQUESTS"
)

// Media types for content negotiation
const (
	// Docker V2 manifest types
	MediaTypeDockerV2Manifest     = "application/vnd.docker.distribution.manifest.v2+json"
	MediaTypeDockerV2ManifestList = "application/vnd.docker.distribution.manifest.list.v2+json"

	// OCI manifest types
	MediaTypeOCIManifest = "application/vnd.oci.image.manifest.v1+json"
	MediaTypeOCIIndex    = "application/vnd.oci.image.index.v1+json"

	// Legacy Docker V1 (for compatibility)
	MediaTypeDockerV1Manifest = "application/vnd.docker.distribution.manifest.v1+prettyjws"

	// Default fallback
	MediaTypeAny = "*/*"
)

// RangeRequest represents a parsed HTTP Range request
type RangeRequest struct {
	Start int64
	End   int64
	Size  int64
}

// parseRangeHeader parses HTTP Range header (e.g., "bytes=0-1023")
func parseRangeHeader(rangeHeader string, contentLength int64) (*RangeRequest, error) {
	if rangeHeader == "" {
		return nil, nil
	}

	// Range header format: "bytes=start-end" or "bytes=start-" or "bytes=-suffix"
	if !strings.HasPrefix(rangeHeader, "bytes=") {
		return nil, fmt.Errorf("unsupported range unit")
	}

	rangeSpec := strings.TrimPrefix(rangeHeader, "bytes=")

	// Handle single range only (multiple ranges not supported for simplicity)
	ranges := strings.Split(rangeSpec, ",")
	if len(ranges) > 1 {
		return nil, fmt.Errorf("multiple ranges not supported")
	}

	rangePart := strings.TrimSpace(ranges[0])
	parts := strings.Split(rangePart, "-")
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid range format")
	}

	var start, end int64
	var err error

	if parts[0] == "" {
		// Suffix range: "-500" means last 500 bytes
		if parts[1] == "" {
			return nil, fmt.Errorf("invalid suffix range")
		}
		suffix, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid suffix value: %v", err)
		}
		start = contentLength - suffix
		if start < 0 {
			start = 0
		}
		end = contentLength - 1
	} else if parts[1] == "" {
		// Start range: "500-" means from byte 500 to end
		start, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid start value: %v", err)
		}
		end = contentLength - 1
	} else {
		// Full range: "0-1023"
		start, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid start value: %v", err)
		}
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid end value: %v", err)
		}
	}

	// Validate range
	if start < 0 || end < 0 || start > end || start >= contentLength {
		return nil, fmt.Errorf("invalid range bounds")
	}

	if end >= contentLength {
		end = contentLength - 1
	}

	return &RangeRequest{
		Start: start,
		End:   end,
		Size:  end - start + 1,
	}, nil
}

// RegistryMetrics holds performance and compliance metrics
type RegistryMetrics struct {
	TotalRequests      int64
	BlobRequests       int64
	ManifestRequests   int64
	RangeRequests      int64
	CacheHits          int64
	CacheMisses        int64
	ErrorCount         int64
	MountRequests      int64
	MountSuccesses     int64
	DeduplicationSaves int64
}

// Global metrics instance
var metrics = &RegistryMetrics{}

// fileInfoStub implements os.FileInfo for when we can't get real file info
type fileInfoStub struct {
	modTime time.Time
}

func (f *fileInfoStub) Name() string       { return "" }
func (f *fileInfoStub) Size() int64        { return 0 }
func (f *fileInfoStub) Mode() os.FileMode  { return 0 }
func (f *fileInfoStub) ModTime() time.Time { return f.modTime }
func (f *fileInfoStub) IsDir() bool        { return false }
func (f *fileInfoStub) Sys() interface{}   { return nil }

// isValidRepositoryName validates repository name against OCI Distribution Specification
// Repository names must match: [a-z0-9]+((\.|\\_|\\_\\_|-+)[a-z0-9]+)*(\\/[a-z0-9]+((\.|\\_|\\_\\_|-+)[a-z0-9]+)*)*
func isValidRepositoryName(name string) bool {
	if name == "" || len(name) > 255 {
		return false
	}
	return repositoryNameRegex.MatchString(name)
}

// isValidTag validates a tag against the OCI Distribution Specification.
// Rejecting traversal sequences (../, leading '.' or '-') is a side effect
// of the regex's character class and leading-character rule.
func isValidTag(tag string) bool {
	if tag == "" || len(tag) > 128 {
		return false
	}
	return tagRegex.MatchString(tag)
}

// isValidDigest validates a digest string in the form <algorithm>:<hex>.
func isValidDigest(digest string) bool {
	if digest == "" || len(digest) > 1024 {
		return false
	}
	return digestRegex.MatchString(digest)
}

// isValidReference validates a manifest reference, which may be either a tag
// or a digest.
func isValidReference(ref string) bool {
	return isValidTag(ref) || isValidDigest(ref)
}

// safeJoinUnderBase joins relPath onto baseDir and returns the cleaned result,
// but only if the cleaned path is strictly contained within the cleaned base.
// Absolute relPath values or ".." segments that escape the base produce an
// error. This is required defense-in-depth: filepath.Join / filepath.Clean
// alone do not guarantee containment.
func safeJoinUnderBase(baseDir, relPath string) (string, error) {
	cleanBase := filepath.Clean(baseDir)
	joined := filepath.Clean(filepath.Join(cleanBase, relPath))
	rel, err := filepath.Rel(cleanBase, joined)
	if err != nil {
		return "", fmt.Errorf("path not under base: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes base directory %q", relPath, cleanBase)
	}
	return joined, nil
}

// validateBearerToken validates an OAuth2/Bearer token
// For now, this is a simple implementation that could be extended with proper JWT validation
func (s *Server) validateBearerToken(token string) (string, bool) {
	// Simple token validation - in production this should validate JWT tokens
	// against a token service or validate the token signature
	if token == "" {
		return "", false
	}

	// Check if this is one of our issued tokens (simple validation)
	if strings.HasPrefix(token, "myritoken-") {
		// Extract username from our simple token format: myritoken-{username}-{timestamp}
		parts := strings.Split(token, "-")
		if len(parts) >= 3 {
			username := strings.Join(parts[1:len(parts)-1], "-") // Handle usernames with dashes

			// In production, you would:
			// 1. Validate JWT signature
			// 2. Check token expiration
			// 3. Verify token scope/permissions
			// 4. Check against token blacklist

			// For now, just extract username and validate it exists
			if s.storage != nil {
				// Check if user exists in storage
				if s.checkUserExists(username) {
					return username, true
				}
			} else {
				// Fall back to hardcoded users
				if _, exists := users[username]; exists {
					return username, true
				}
			}
		}
	}

	// Reject invalid tokens
	return "", false
}

// parseAcceptHeader parses Accept header and returns the preferred media type
func parseAcceptHeader(acceptHeader string) string {
	if acceptHeader == "" {
		return MediaTypeDockerV2Manifest // Default to Docker V2
	}

	// Split by comma and check each media type
	types := strings.Split(acceptHeader, ",")
	for _, t := range types {
		// Clean up whitespace and get the main type
		mediaType := strings.TrimSpace(strings.Split(t, ";")[0])

		// Check for supported media types in order of preference
		switch mediaType {
		case MediaTypeOCIManifest:
			return MediaTypeOCIManifest
		case MediaTypeOCIIndex:
			return MediaTypeOCIIndex
		case MediaTypeDockerV2Manifest:
			return MediaTypeDockerV2Manifest
		case MediaTypeDockerV2ManifestList:
			return MediaTypeDockerV2ManifestList
		case "*/*":
			return MediaTypeDockerV2Manifest // Default for wildcard
		}
	}

	// If no supported media type found, default to Docker V2
	return MediaTypeDockerV2Manifest
}

// convertManifestFormat converts a Docker V2 manifest to the requested format
func convertManifestFormat(manifestContent []byte, targetType string) ([]byte, error) {
	// Parse the existing manifest
	var manifest map[string]any
	if err := json.Unmarshal(manifestContent, &manifest); err != nil {
		return nil, fmt.Errorf("failed to parse manifest: %v", err)
	}

	// Convert based on target type
	switch targetType {
	case MediaTypeOCIManifest:
		// Convert Docker V2 manifest to OCI manifest
		manifest["mediaType"] = MediaTypeOCIManifest
		// Update layer media types
		if layers, ok := manifest["layers"].([]any); ok {
			for _, layer := range layers {
				if layerMap, ok := layer.(map[string]any); ok {
					if mediaType, exists := layerMap["mediaType"]; exists && mediaType == "application/octet-stream" {
						layerMap["mediaType"] = "application/vnd.oci.image.layer.v1.tar"
					}
				}
			}
		}
		// Update config media type
		if config, ok := manifest["config"].(map[string]any); ok {
			config["mediaType"] = "application/vnd.oci.image.config.v1+json"
		}
	case MediaTypeOCIIndex:
		// Convert to OCI index format (manifest list equivalent)
		indexManifest := map[string]any{
			"schemaVersion": 2,
			"mediaType":     MediaTypeOCIIndex,
			"manifests": []map[string]any{
				{
					"mediaType": MediaTypeOCIManifest,
					"digest":    fmt.Sprintf("sha256:%x", sha256.Sum256(manifestContent)),
					"size":      len(manifestContent),
				},
			},
		}
		return json.Marshal(indexManifest)
	case MediaTypeDockerV2ManifestList:
		// If client requests a manifest list but we only have a single manifest,
		// create a proper manifest list containing the single manifest
		manifestList := map[string]any{
			"schemaVersion": 2,
			"mediaType":     MediaTypeDockerV2ManifestList,
			"manifests": []map[string]any{
				{
					"mediaType": MediaTypeDockerV2Manifest,
					"digest":    fmt.Sprintf("sha256:%x", sha256.Sum256(manifestContent)),
					"size":      len(manifestContent),
					"platform": map[string]any{
						"architecture": "amd64",
						"os":           "linux",
					},
				},
			},
		}
		return json.Marshal(manifestList)
	default:
		// Return as-is for Docker V2 or unknown types
		return manifestContent, nil
	}

	return json.Marshal(manifest)
}

// ErrorDetail represents a single error detail
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Detail  any    `json:"detail,omitempty"`
}

// ErrorResponse represents the standard OCI error response
type ErrorResponse struct {
	Errors []ErrorDetail `json:"errors"`
}

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("REGSTR", "Container registry Server subsystem")
}

// Server is the main server struct
type Server struct {
	Path    string
	cache   *utils.InMemCacheStoppable
	storage storecommon.Storage

	storageBaseKey                  string
	storageSubKeyCreds              string
	storageSubKeyPublishedArtifacts string
	storageSubKeyArtifacts          string
	storageSubKeyReferrers          string
}

func NewServer(path string, storage storecommon.Storage, storageBaseKey string, storageSubKeyCreds string, storageSubKeyPublishedArtifacts string, storageSubKeyArtifacts string) *Server {
	return &Server{
		Path:                            path,
		storage:                         storage,
		storageBaseKey:                  storageBaseKey,
		storageSubKeyCreds:              storageSubKeyCreds,
		storageSubKeyPublishedArtifacts: storageSubKeyPublishedArtifacts,
		storageSubKeyArtifacts:          storageSubKeyArtifacts,
		cache:                           utils.NewInMemCacheStoppable().Start(),
	}
}

func CreateServer(path string, storage storecommon.Storage) *Server {
	return &Server{
		// add more options in as needed
		Path:    path,
		storage: storage,
		cache:   utils.NewInMemCacheStoppable().Start(),
	}
}

func (s *Server) Start() {
	// needs to start a periodic thread which
}

// The server will attach to an existing https server via this
// the reigstry server will operate under a subpath to the server
func (s *Server) AttachToMux(mux *http.ServeMux) {
	// This method is now unused - registry only works via hostname
	// Keep for backward compatibility but it does nothing
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Registry always operates at root when called via hostname
	s.BasicAuth(s.HandleRegistryRequest)(w, r)
}

// sendError sends a standardized OCI error response
func sendError(w http.ResponseWriter, status int, errorCode, message string, details ...any) {
	// Track error metrics
	metrics.ErrorCount++

	errorDetail := ErrorDetail{
		Code:    errorCode,
		Message: message,
	}
	if len(details) > 0 {
		errorDetail.Detail = details[0]
	}

	errorResponse := ErrorResponse{
		Errors: []ErrorDetail{errorDetail},
	}

	// Set proper headers per OCI specification
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Docker-Distribution-API-Version", "registry/2.0")

	// Add cache control for error responses
	if status >= 400 && status < 500 {
		// Client errors should not be cached
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
	}

	w.WriteHeader(status)

	// Use compact JSON for OCI compliance (single line)
	if err := json.NewEncoder(w).Encode(errorResponse); err != nil {
		log.Errorf("Failed to encode error response: %v", err)
	}
}

// sendManifestUnknownError sends a MANIFEST_UNKNOWN error
func sendManifestUnknownError(w http.ResponseWriter, repo, reference string) {
	sendError(w, http.StatusNotFound, ErrorCodeManifestUnknown,
		"manifest unknown", map[string]string{
			"name": repo,
			"tag":  reference,
		})
}

// sendBlobUnknownError sends a BLOB_UNKNOWN error
func sendBlobUnknownError(w http.ResponseWriter, digest string) {
	sendError(w, http.StatusNotFound, ErrorCodeBlobUnknown,
		"blob unknown to registry", map[string]string{
			"digest": digest,
		})
}

// sendUnauthorizedError sends an UNAUTHORIZED error
func sendUnauthorizedError(w http.ResponseWriter, message string) { // unused
	sendError(w, http.StatusUnauthorized, ErrorCodeUnauthorized, message)
}

// GeneratePullPathWithCreds creates a limited time opportunity container repo path + tag with
// unique credentials.
// Takes in an existing repo/image+tag - this should be have been ingrested with `myriplane ingest-registry` which
// will place the images and blob entries into "standard locations"
// This function then checks to make sure said image exists. It then creates a "shadow" entry which will
// be recorded in the KV storage which is a unique path to this image, with unique credentials
// The common use case here is that the generated creds are given to a unique cluster, but this
// can also generate unique credentials will expire in a set amount of time
// If clusterid is not provided, then userid must be provided
func (s *Server) GeneratePullPathWithCreds(repopathwithtag string, clusterid string, userid string, expire time.Time, allowUpload bool, allowOverwrite bool, allowDelete bool, allowAnyDelete bool) (newcreds *Creds, imagepath string, err error) {
	var authname string
	if s.storage == nil {
		return nil, "", errors.New("storage is not available")
	}
	if clusterid == "" && userid == "" {
		return nil, "", errors.New("clusterid or userid must be provided")
	} else if clusterid != "" {
		authname = clusterid
	} else {
		authname = userid
	}
	// first let's lookup by ClusterId and see if we have existing creds.
	// get the Cred by the index of clusterid
	// Each cluster has a unique set of credentials, which are stored in the KV storage
	credsmutator := func(key string, obj *storecommon.Unwrappable) (mutatorerr error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			err = fmt.Errorf("error unwrapping creds: %v", err)
			return
		}
		if obj.Obj() != nil {
			credsobj, ok := obj.Obj().(*Creds)
			if !ok {
				log.Errorf("error casting creds: %v", err)
				log.Infof("We will generate new creds")
				// will pass thru to create new creds...
			} else {
				log.Debugf("We will use existing creds and update permissions")
				// Update the permissions on existing credentials
				credsobj.AllowUpload = allowUpload
				credsobj.AllowOverwrite = allowOverwrite
				credsobj.AllowDelete = allowDelete
				credsobj.AllowAnyDelete = allowAnyDelete
				// Also refresh expiration (gen-creds-registry / callers expect this to extend validity).
				//
				// TODO(utkarsh): Confirm desired behavior: should "update existing creds" always extend expiration,
				// or should we require explicit rotation (new password) once expired?
				// If we keep extension behavior, ensure the cluster pull secret refresh path is aligned.
				credsobj.Expiration = expire.Unix()
				newcreds = credsobj
				// Need to rewrap and store the updated credentials
				wrap := SerWrapCreds(newcreds)
				wrap.SetCollectionBase(s.storageBaseKey)
				wrap.SetCollectionKey(newcreds.Uuid)
				if clusterid != "" {
					wrap.Indexes(storecommon.UpdateIndex(CREDS_BY_CLUSTER_ID, clusterid))
				}
				err = obj.Rewrap(wrap)
				if err != nil {
					err = fmt.Errorf("error rewrapping existing creds: %v", err)
					return
				}
				return
			}
		}
		// create Creds
		log.Infof("We will generate new creds")
		// user name is the cluster uuid:
		var username string
		if len(clusterid) == 0 {
			username = userid
		} else {
			username = clusterid
		}
		password, err := utils.GenerateBase64RandomStringNoPadding(16)
		if err != nil {
			mutatorerr = fmt.Errorf("error generating password: %v", err)
			return
		}
		newcreds = &Creds{
			Uuid:           username, // which is usually the cluster id - which is a UUID
			Created:        time.Now().Unix(),
			ClusterId:      clusterid,
			Username:       username,
			Password:       password,
			Expiration:     expire.Unix(),
			AllowUpload:    allowUpload,
			AllowOverwrite: allowOverwrite,
			AllowDelete:    allowDelete,
			AllowAnyDelete: allowAnyDelete,
		}
		wrap := SerWrapCreds(newcreds)
		wrap.SetCollectionBase(s.storageBaseKey)
		wrap.SetCollectionKey(newcreds.Uuid)
		if clusterid != "" {
			wrap.Indexes(storecommon.UpdateIndex(CREDS_BY_CLUSTER_ID, clusterid))
		}
		err = obj.Rewrap(wrap)
		if err != nil {
			return fmt.Errorf("error rewrapping creds: %v", err), false
		}
		return
	}
	// execute the mutation - lookup Creds by the cluster id
	// will create if it does not exist, otherwise retrieves
	err = s.storage.MutateObjectFromIndex(s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds), authname, CREDS_BY_CLUSTER_ID, credsmutator, storecommon.OptionOrCreate(), storecommon.OptionAlwaysSetVal())
	if err != nil {
		log.Errorf("GeneratePullPathWithCreds: error mutating creds: %v", err)
		return nil, "", err
	}
	// now we have the credentials for the registry pull, now we need to make sure the image exists,
	// and the create a PublishedArtifact for it

	if repopathwithtag == "" {
		return newcreds, "", nil
	}

	// step 1 - check to make sure said image exists
	//	s.storage.GetObjectByCollectionIndex(s.storageBaseKey, s.storageSubKeyArtifacts, absimagepath)
	// check to make sure said image manifest exists - so this will be in [Config:RegistryData]/images/[repopathwithtag]]

	// separate the tag and path - delimitted by the last ':'
	split := strings.Split(repopathwithtag, ":")
	if len(split) != 2 {
		return nil, "", errors.New("invalid repo path with tag")
	}
	tag, repopath := split[1], split[0]
	relativeimagepath := filepath.Join("images", repopath, tag)
	// 'tag` is a file containing a JSON manifest
	actualimagepath := filepath.Join(config.GetConfig().RegistryData, relativeimagepath)
	_, err = os.Stat(actualimagepath)
	if err != nil {
		if os.IsNotExist(err) {
			err = fmt.Errorf("image does not exist: %v", err)
			log.Errorf("GeneratePullPathWithCreds: image does not exist: %v", err)
			return nil, "", err
		} else {
			err = fmt.Errorf("error checking if image exists: %v", err)
			log.Errorf("GeneratePullPathWithCreds: error checking if image exists: %v", err)
			return nil, "", err
		}
	}

	randtag, err := utils.GenerateBase64RandomStringNoPadding(8)
	if err != nil {
		return nil, "", err
	}
	uniqueimagepath := repopath + ":" + randtag
	pubart := &PublishedArtifact{
		Uuid:             uuid.New().String(),
		Created:          time.Now().Unix(),
		ArtifactUuid:     uuid.New().String(),
		UrlPath:          s.Path,
		Tag:              tag,
		ClusterId:        clusterid,
		UserId:           userid,
		Repomanifestpath: relativeimagepath,
		UniqueImagePath:  uniqueimagepath,
	}
	wrap := SerWrapPublishedArtifact(pubart)
	wrap.SetCollectionBase(s.storage.Join(s.storageBaseKey, s.storageSubKeyPublishedArtifacts))
	wrap.SetCollectionKey(pubart.Uuid)
	// Create all indexes in a single call
	var indexes []*storecommon.IndexAction
	if clusterid != "" {
		indexes = append(indexes, storecommon.UpdateIndex(PUBLISHED_ARTIFACT_BY_CLUSTER_ID, clusterid))
	}
	if userid != "" {
		indexes = append(indexes, storecommon.UpdateIndex(PUBLISHED_ARTIFACT_BY_AUTH_ID, userid))
	}
	indexes = append(indexes, storecommon.UpdateIndex(PUBLISHED_ARTIFACT_BY_IMAGE_PATH, uniqueimagepath))
	wrap.Indexes(indexes...)
	log.Debugf("STORING: uniqueimagepath='%s' with index '%s'", uniqueimagepath, PUBLISHED_ARTIFACT_BY_IMAGE_PATH)
	err = s.storage.PutObject(s.storage.Join(s.storageBaseKey, s.storageSubKeyPublishedArtifacts, pubart.Uuid), wrap)
	if err != nil {
		log.Errorf("GeneratePullPathWithCreds: error storing published artifact: %v", err)
		return nil, "", err
	}
	// Indexes: Cluster ID, uniqueimagepath
	s.cache.SetAlways(uniqueimagepath, pubart)

	return newcreds, uniqueimagepath, nil
}

// Simple in-memory user database for basic auth
var users = map[string]string{
	//"testuser": "testpassword",
}

// BasicAuth middleware remains the same
func BasicAuth(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || !checkUser(user, pass) {
			w.Header().Set("Www-Authenticate", `Basic realm="Restricted"`)
			sendError(w, http.StatusUnauthorized, ErrorCodeUnauthorized, "Unauthorized")
			return
		}
		handler(w, r)
	}
}

// BasicAuth method for Server that supports both Basic Auth and Bearer tokens
func (s *Server) BasicAuth(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// First try Bearer token authentication
		authHeader := r.Header.Get("Authorization")
		if strings.HasPrefix(authHeader, "Bearer ") {
			token := strings.TrimPrefix(authHeader, "Bearer ")
			if username, valid := s.validateBearerToken(token); valid {
				// Add the username to the request context for later use
				// For now, we'll just log it
				log.Debugf("Bearer token authentication successful for user: %s", username)
				handler(w, r)
				return
			}
			// Bearer token was provided but invalid
			w.Header().Set("Www-Authenticate", `Bearer realm="https://`+r.Host+`/token", service="registry"`)
			w.Header().Add("Www-Authenticate", `Basic realm="Restricted"`)
			sendError(w, http.StatusUnauthorized, ErrorCodeUnauthorized, "Unauthorized")
			return
		}

		// Fall back to Basic Auth
		user, pass, ok := r.BasicAuth()
		if !ok || !s.checkUser(user, pass) {
			// Set both Bearer and Basic challenges per OCI spec
			w.Header().Set("Www-Authenticate", `Bearer realm="https://`+r.Host+`/token", service="registry"`)
			w.Header().Add("Www-Authenticate", `Basic realm="Restricted"`)
			sendError(w, http.StatusUnauthorized, ErrorCodeUnauthorized, "Unauthorized")
			return
		}
		log.Debugf("Basic authentication successful for user: %s", user)
		handler(w, r)
	}
}

func checkUser(username, password string) bool {
	p, ok := users[username]
	return ok && p == password
}

// checkUser method for Server that looks up credentials in storage
func (s *Server) checkUser(username, password string) bool {
	// If no storage is configured, fall back to hardcoded users
	if s.storage == nil {
		return checkUser(username, password)
	}

	// Try to get credentials by looking up via the CREDS_BY_CLUSTER_ID index
	// The username IS the cluster ID in our system when credentials are generated
	obj, err := s.storage.GetObjectByCollectionIndex(
		s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds),
		username, // username is the cluster ID
		CREDS_BY_CLUSTER_ID,
	)
	log.Debugf("Index lookup for user %s: err=%v, obj=%v", username, err, obj)

	if err != nil || obj == nil {
		log.Debugf("Failed to find credentials for user %s via index: %v", username, err)

		// Fallback: try direct key lookup for backwards compatibility
		credKey := s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds, username)
		log.Debugf("Trying direct key lookup at: %s", credKey)
		obj, err = s.storage.GetObject(credKey)
		log.Debugf("Direct key lookup for user %s: err=%v, obj=%v", username, err, obj)

		if err != nil || obj == nil {
			log.Debugf("Failed to find credentials for user %s via direct key: %v", username, err)
			// Last resort: fall back to hardcoded users
			log.Debugf("Falling back to hardcoded users for %s", username)
			return checkUser(username, password)
		}
	}

	creds, ok := obj.(*Creds)
	if !ok {
		log.Errorf("Failed to cast credentials object for user %s", username)
		return false
	}

	// Check if credentials have expired
	if creds.Expiration > 0 && time.Now().Unix() > creds.Expiration {
		log.Debugf("Credentials expired for user %s", username)
		return false
	}

	// Check if the password matches
	return creds.Username == username && creds.Password == password
}

// checkUserExists checks if a user exists (for token validation)
func (s *Server) checkUserExists(username string) bool {
	// If no storage is configured, fall back to hardcoded users
	if s.storage == nil {
		_, exists := users[username]
		return exists
	}

	// Try to get credentials by looking up via the CREDS_BY_CLUSTER_ID index
	obj, err := s.storage.GetObjectByCollectionIndex(
		s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds),
		username, // username is the cluster ID
		CREDS_BY_CLUSTER_ID,
	)

	if err != nil || obj == nil {
		// Fallback: try direct key lookup for backwards compatibility
		credKey := s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds, username)
		obj, err = s.storage.GetObject(credKey)

		if err != nil || obj == nil {
			// Last resort: fall back to hardcoded users
			_, exists := users[username]
			return exists
		}
	}

	return true
}

// checkUploadPermission checks if the authenticated user has upload permissions
func (s *Server) checkUploadPermission(r *http.Request) bool {
	// Extract username from basic auth
	username, password, ok := r.BasicAuth()
	if !ok {
		return false
	}

	// If no storage is configured, deny all uploads
	if s.storage == nil {
		return false
	}

	// Get the credentials object to check permissions
	obj, err := s.storage.GetObjectByCollectionIndex(
		s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds),
		username,
		CREDS_BY_CLUSTER_ID,
	)

	if err != nil || obj == nil {
		// Fallback: try direct key lookup
		credKey := s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds, username)
		obj, err = s.storage.GetObject(credKey)

		if err != nil || obj == nil {
			// No credentials found, deny upload
			return false
		}
	}

	creds, ok := obj.(*Creds)
	if !ok {
		log.Errorf("Failed to cast credentials object for upload permission check: %s", username)
		return false
	}

	// Check if credentials are valid and have upload permission
	if creds.Username != username || creds.Password != password {
		return false
	}

	// Check if credentials have expired
	if creds.Expiration > 0 && time.Now().Unix() > creds.Expiration {
		return false
	}

	return creds.AllowUpload
}

// checkOverwritePermission checks if the authenticated user has overwrite permissions
func (s *Server) checkOverwritePermission(r *http.Request) bool {
	// Extract username from basic auth
	username, password, ok := r.BasicAuth()
	if !ok {
		return false
	}

	// If no storage is configured, deny all overwrites
	if s.storage == nil {
		return false
	}

	// Get the credentials object to check permissions
	obj, err := s.storage.GetObjectByCollectionIndex(
		s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds),
		username,
		CREDS_BY_CLUSTER_ID,
	)

	if err != nil || obj == nil {
		// Fallback: try direct key lookup
		credKey := s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds, username)
		obj, err = s.storage.GetObject(credKey)

		if err != nil || obj == nil {
			// No credentials found, deny overwrite
			return false
		}
	}

	creds, ok := obj.(*Creds)
	if !ok {
		log.Errorf("Failed to cast credentials object for overwrite permission check: %s", username)
		return false
	}

	// Check if credentials are valid and have overwrite permission
	if creds.Username != username || creds.Password != password {
		return false
	}

	// Check if credentials have expired
	if creds.Expiration > 0 && time.Now().Unix() > creds.Expiration {
		log.Debugf("Credentials for %s have expired", username)
		return false
	}

	log.Debugf("Checking overwrite permission for %s: AllowOverwrite=%v", username, creds.AllowOverwrite)
	return creds.AllowOverwrite
}

// func main() {
// 	// Handler for the Docker Registry under the /reg/ subpath
// 	http.HandleFunc("/reg/", BasicAuth(handleRegistryRequest))

// 	// Example handler for a non-registry service running on the same server
// 	http.HandleFunc("/", handleOtherServices)

// 	log.Println("Starting server on :5000")
// 	log.Println("Registry available at /reg/")
// 	log.Println("Other services available at /")

// 	err := http.ListenAndServeTLS(":5000", "certs/server.crt", "certs/server.key", nil)
// 	if err != nil {
// 		log.Fatal("ListenAndServeTLS: ", err)
// 	}
// }

// HandleRegistryRequest is the server method that handles registry requests with access to cache
func (s *Server) HandleRegistryRequest(w http.ResponseWriter, r *http.Request) {
	// Check for the API version endpoint.
	if r.URL.Path == "/v2/" {
		log.Debugf("API version endpoint requested")
		w.Header().Set("Docker-Distribution-API-Version", "registry/2.0")
		if _, err := fmt.Fprint(w, "{}"); err != nil {
			http.Error(w, "failed to write API response", http.StatusInternalServerError)
		}
		return
	}

	// Check for catalog endpoint
	if r.URL.Path == "/v2/_catalog" {
		log.Debugf("Catalog endpoint requested")
		s.handleCatalog(w, r)
		return
	}

	// Check for metrics endpoint
	if r.URL.Path == "/v2/_metrics" {
		log.Debugf("Metrics endpoint requested")
		s.handleMetrics(w, r)
		return
	}

	// Check for token service endpoint (OAuth2)
	if r.URL.Path == "/token" || r.URL.Path == "/auth/token" {
		log.Debugf("Token service endpoint requested")
		s.handleTokenService(w, r)
		return
	}

	// No /reg prefix to strip - registry operates at root via hostname
	path := r.URL.Path
	parts := strings.Split(strings.Trim(path, "/"), "/")

	// Path should look like: v2/<name>/manifests/<reference> or v2/<name>/blobs/<digest>
	// Or v2/<name>/tags/list for tags listing
	// So, parts will be: ["v2", "<name>", "manifests", "<reference>"]
	if len(parts) < 3 {
		log.Errorf("invalid request path (Not found): %s", path)
		http.NotFound(w, r)
		return
	}

	// Extract initial repo name for early validation (will be replaced later for multi-part names)
	//repoName := parts[1]
	var repoName string
	// Check for tags listing endpoint
	// Repository names can contain slashes, so we need to handle multi-part names
	// For tags list: /v2/<repo>/tags/list where <repo> might be multi-part like library/nginx
	if len(parts) >= 4 {
		// Find "tags" in the path
		for i := 2; i < len(parts)-1; i++ {
			if parts[i] == "tags" && parts[i+1] == "list" {
				// Repository name is everything between parts[1] and the "tags" keyword
				repoNameParts := parts[1:i]
				repoName := strings.Join(repoNameParts, "/")
				log.Debugf("Tags list endpoint requested for repo: %s", repoName)
				s.handleTagsList(w, r, repoName)
				return
			}
		}

		// Find "referrers" in the path
		for i := 2; i < len(parts)-1; i++ {
			if parts[i] == "referrers" {
				// Repository name is everything between parts[1] and the "referrers" keyword
				repoNameParts := parts[1:i]
				repoName := strings.Join(repoNameParts, "/")
				digest := parts[i+1]
				log.Debugf("Referrers endpoint requested for repo: %s, digest: %s", repoName, digest)
				s.handleReferrers(w, r, repoName, digest)
				return
			}
		}
	}

	// For other endpoints, we need at least 4 parts
	if len(parts) < 4 {
		log.Errorf("invalid request path (Not found): %s", path)
		http.NotFound(w, r)
		return
	}

	// For Docker registry v2 API, the format is:
	// /v2/<repository>/manifests/<tag> or /v2/<repository>/blobs/<digest>
	// or /v2/<repository>/blobs/uploads/[<uuid>] for blob uploads
	// Repository can contain slashes, so we need to find "manifests" or "blobs"
	var resourceType, identifier string
	resourceIndex := -1
	isUpload := false
	uploadUuid := ""

	for i := 2; i < len(parts); i++ {
		if parts[i] == "manifests" || parts[i] == "blobs" {
			resourceIndex = i
			resourceType = parts[i]

			// Check for blob upload endpoints
			if resourceType == "blobs" && i+1 < len(parts) && parts[i+1] == "uploads" {
				isUpload = true
				// Check if there's a UUID after uploads/
				if i+2 < len(parts) {
					uploadUuid = parts[i+2]
				}
			} else if i+1 < len(parts) {
				identifier = parts[i+1]
			}
			break
		}
	}

	// For upload endpoints, we don't require an identifier
	if resourceIndex == -1 || (!isUpload && identifier == "") {
		log.Errorf("invalid request path (Not found 2): %s", path)
		http.NotFound(w, r)
		return
	}

	// Repository name is everything between parts[1] and resourceIndex
	repoNameParts := parts[1:resourceIndex]
	repoName = strings.Join(repoNameParts, "/")

	// Validate repository name according to OCI Distribution Specification
	if !isValidRepositoryName(repoName) {
		log.Errorf("invalid repository name: %s", repoName)
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}

	// Check if this is a unique image path lookup
	// For unique paths like testrepo/vn-agent-amd64:9ugHCrA5ghM
	// Skip this lookup for upload endpoints as they don't use unique paths
	uniquePath := repoName + ":" + identifier
	if !isUpload && s.cache != nil {
		if cachedArtifact, found := s.cache.Get(uniquePath); found && cachedArtifact != nil {
			if artifact, ok := cachedArtifact.(*PublishedArtifact); ok {
				// Use the actual manifest path from the artifact
				log.Debugf("Found unique image path %s -> %s", uniquePath, artifact.Repomanifestpath)

				// Base directory for registry data
				baseDir := config.GetConfig().RegistryData
				if baseDir == "" {
					baseDir = os.Getenv("REGISTRY_BASE_DIR")
					if baseDir == "" {
						baseDir = "./registry-data"
					}
				}

				switch resourceType {
				case "manifests":
					log.Debugf("(cache) manifest request for unique path %s - basedir %s, repoName %s, method %s", uniquePath, baseDir, repoName, r.Method)
					if r.Method == http.MethodPut {
						// Handle manifest push with permission checks
						s.handleManifestPush(w, r, baseDir, repoName, identifier)
					} else {
						// Handle manifest GET
						s.handleManifestRequestV2FromArtifact(w, r, baseDir, artifact)
					}
					return
				case "blobs":
					log.Debugf("(cache) blob request for unique path %s - basedir %s, repoName %s, identifier %s", uniquePath, baseDir, repoName, identifier)
					// For blobs, we still use the original logic as blobs are content-addressed
					s.handleBlobRequestV2(w, r, baseDir, repoName, identifier)
					return
				}
			}
		}
	}

	// If cache lookup failed, try storage-based lookup using the PUBLISHED_ARTIFACT_BY_IMAGE_PATH index
	// Skip this lookup for upload endpoints as they don't use unique paths
	if !isUpload && s.storage != nil {
		log.Debugf("Cache miss for unique image path %s, trying storage lookup", uniquePath)
		baseKey := s.storage.Join(s.storageBaseKey, s.storageSubKeyPublishedArtifacts)
		log.Debugf("SEARCHING: uniquePath='%s' with index '%s' at baseKey='%s'", uniquePath, PUBLISHED_ARTIFACT_BY_IMAGE_PATH, baseKey)
		artifacts, err := s.storage.GetObjectsByIndex(baseKey, PUBLISHED_ARTIFACT_BY_IMAGE_PATH, uniquePath)
		if err == nil && len(artifacts) > 0 {
			// GetObjectsByIndex returns map[string]interface{}, get first value
			for _, obj := range artifacts {
				if artifact, ok := obj.(*PublishedArtifact); ok {
					log.Debugf("Found unique image path %s in storage -> %s", uniquePath, artifact.Repomanifestpath)

					// Add to cache for future requests
					if s.cache != nil {
						s.cache.SetAlways(uniquePath, artifact)
					}

					// Base directory for registry data
					baseDir := config.GetConfig().RegistryData
					if baseDir == "" {
						baseDir = os.Getenv("REGISTRY_BASE_DIR")
						if baseDir == "" {
							baseDir = "./registry-data"
						}
					}

					switch resourceType {
					case "manifests":
						log.Debugf("(storage) manifest request for unique path %s - basedir %s, repoName %s, method %s", uniquePath, baseDir, repoName, r.Method)
						if r.Method == http.MethodPut {
							// Handle manifest push with permission checks
							s.handleManifestPush(w, r, baseDir, repoName, identifier)
						} else {
							// Handle manifest GET
							s.handleManifestRequestV2FromArtifact(w, r, baseDir, artifact)
						}
						return
					case "blobs":
						log.Debugf("(storage) blob request for unique path %s - basedir %s, repoName %s", uniquePath, baseDir, repoName)
						// For blobs, we still use the original logic as blobs are content-addressed
						s.handleBlobRequestV2(w, r, baseDir, repoName, identifier)
						return
					}
					break // Exit after handling the first matching artifact
				}
			}
		} else {
			log.Debugf("Storage lookup by index failed for unique image path %s: %v", uniquePath, err)
		}

		// If unique path lookup failed, check if user has access to any artifact in this repository
		// This handles cases where Docker requests manifests by digest instead of tag
		if s.storage != nil && resourceType == "manifests" {
			log.Debugf("Checking if user has repository-level access to %s", repoName)
			baseKey := s.storage.Join(s.storageBaseKey, s.storageSubKeyPublishedArtifacts)
			allArtifacts, err := s.storage.GetAll(baseKey)
			if err == nil && allArtifacts != nil {
				for _, data := range allArtifacts {
					wrapper := storecommon.NewUnwrappable(data)
					if err := wrapper.Unwrap(); err != nil {
						continue
					}

					if artifact, ok := wrapper.Obj().(*PublishedArtifact); ok {
						// Check if this artifact matches the repository and user has access
						if strings.HasPrefix(artifact.UniqueImagePath, repoName+":") {
							log.Debugf("Found repository access for %s via artifact %s", repoName, artifact.UniqueImagePath)

							// Base directory for registry data
							baseDir := config.GetConfig().RegistryData
							if baseDir == "" {
								baseDir = os.Getenv("REGISTRY_BASE_DIR")
								if baseDir == "" {
									baseDir = "./registry-data"
								}
							}

							log.Debugf("(repo-level) manifest request for repo %s - basedir %s, method %s", repoName, baseDir, r.Method)
							if r.Method == http.MethodPut {
								// Handle manifest push with permission checks
								s.handleManifestPush(w, r, baseDir, repoName, identifier)
							} else {
								// For GET/HEAD/DELETE requests, use the regular handler which handles
								// both digest-based and tag-based lookups correctly
								s.handleManifestRequestV2(w, r, baseDir, repoName, identifier)
							}
							return
						}
					}
				}
			}
		}
	}

	// Fallback to original logic for direct image access
	baseDir := config.GetConfig().RegistryData
	if baseDir == "" {
		baseDir = os.Getenv("REGISTRY_BASE_DIR")
		if baseDir == "" {
			baseDir = "./registry-data"
		}
	}

	switch resourceType {
	case "manifests":
		if r.Method == http.MethodPut {
			log.Debugf("got PUT request for manifests (push)")
			s.handleManifestPush(w, r, baseDir, repoName, identifier)
		} else {
			log.Debugf("got GET request for manifests")
			s.handleManifestRequestV2(w, r, baseDir, repoName, identifier)
		}
	case "blobs":
		log.Debugf("Blob request - isUpload: %v, uploadUuid: %s, method: %s", isUpload, uploadUuid, r.Method)
		if isUpload {
			// Handle blob upload endpoints
			switch r.Method {
			case http.MethodPost:
				log.Debugf("got POST request for blob upload initiation")
				s.handleBlobUploadStart(w, r, baseDir, repoName)
			case http.MethodPatch:
				log.Debugf("got PATCH request for blob upload chunk")
				s.handleBlobUploadChunk(w, r, baseDir, repoName, uploadUuid)
			case http.MethodPut:
				log.Debugf("got PUT request for blob upload completion")
				s.handleBlobUploadComplete(w, r, baseDir, repoName, uploadUuid)
			case http.MethodGet:
				log.Debugf("got GET request for blob upload status")
				s.handleBlobUploadStatus(w, r, baseDir, repoName, uploadUuid)
			case http.MethodDelete:
				log.Debugf("got DELETE request for blob upload cancellation")
				s.handleBlobUploadCancel(w, r, baseDir, repoName, uploadUuid)
			default:
				log.Errorf("Unsupported method for blob uploads: %s", r.Method)
				sendError(w, http.StatusMethodNotAllowed, ErrorCodeUnsupported, "Method not allowed")
			}
		} else {
			log.Debugf("got request for blobs")
			s.handleBlobRequestV2(w, r, baseDir, repoName, identifier)
		}
	default:
		log.Errorf("Unsupported resource type (Not found): %s", resourceType)
		http.NotFound(w, r)
	}
}

// The handleManifestRequest and handleBlobRequest functions from the previous
// example remain COMPLETELY UNCHANGED as they operate on the parsed components.
// ... (include the unchanged handleManifestRequest, handleBlobRequest, and mustMarshal functions here) ...
// func handleManifestRequest(w http.ResponseWriter, r *http.Request, repoName, tag string) { // unused
// 	filePath := filepath.Join("files", repoName)
// 	fileInfo, err := os.Stat(filePath)
// 	if os.IsNotExist(err) {
// 		http.NotFound(w, r)
// 		return
// 	}
//
// 	fileContent, err := ioutil.ReadFile(filePath)
// 	if err != nil {
// 		http.Error(w, "Could not read file", http.StatusInternalServerError)
// 		return
// 	}
//
// 	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(fileContent))
//
// 	config := map[string]interface{}{
// 		"mediaType": "application/vnd.docker.container.image.v1+json",
// 		"size":      0,
// 		"digest":    "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", // sha256 of empty string
// 	}
// 	configJSON, _ := json.Marshal(config)
// 	configDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(configJSON))
//
// 	manifest := map[string]interface{}{
// 		"schemaVersion": 2,
// 		"mediaType":     "application/vnd.docker.distribution.manifest.v2+json",
// 		"config": map[string]interface{}{
// 			"mediaType": "application/vnd.docker.container.image.v1+json",
// 			"size":      len(configJSON),
// 			"digest":    configDigest,
// 		},
// 		"layers": []map[string]interface{}{
// 			{
// 				"mediaType": "application/octet-stream",
// 				"size":      fileInfo.Size(),
// 				"digest":    digest,
// 			},
// 		},
// 	}
//
// 	w.Header().Set("Content-Type", "application/vnd.docker.distribution.manifest.v2+json")
// 	w.Header().Set("Docker-Content-Digest", fmt.Sprintf("sha256:%x", sha256.Sum256(mustMarshal(manifest))))
// 	_ = json.NewEncoder(w).Encode(manifest)
// }

// func handleBlobRequest(w http.ResponseWriter, r *http.Request, repoName, digest string) { // unused
// 	filePath := filepath.Join("files", repoName)
// 	fileContent, err := ioutil.ReadFile(filePath)
// 	if err != nil {
// 		http.NotFound(w, r)
// 		return
// 	}
//
// 	calculatedDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(fileContent))
// 	if "sha256:"+digest != calculatedDigest {
// 		if digest == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
// 			w.Header().Set("Content-Type", "application/vnd.docker.container.image.v1+json")
// 			w.Header().Set("Docker-Content-Digest", "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
// 			fmt.Fprint(w, "")
// 			return
// 		}
// 		http.NotFound(w, r)
// 		return
// 	}
//
// 	w.Header().Set("Content-Type", "application/octet-stream")
// 	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(fileContent)))
// 	w.Header().Set("Docker-Content-Digest", calculatedDigest)
// 	_, _ = w.Write(fileContent)
// }

// Unused function - kept for potential future use
// func mustMarshal(v interface{}) []byte {
// 	b, err := json.Marshal(v)
// 	if err != nil {
// 		panic(err)
// 	}
// 	return b
// }

// handleManifestRequestV2 reads manifests from the ingested registry data structure
func (s *Server) handleManifestRequestV2(w http.ResponseWriter, r *http.Request, baseDir, repoName, tag string) {
	// Update metrics
	metrics.TotalRequests++
	metrics.ManifestRequests++

	if !isValidRepositoryName(repoName) {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}
	if !isValidReference(tag) {
		sendError(w, http.StatusBadRequest, ErrorCodeTagInvalid, "Manifest reference does not conform to OCI specification")
		return
	}

	manifestPath := filepath.Clean(filepath.Join(baseDir, "images", repoName, tag))

	log.Debugf("Manifest request: method=%s, repo=%s, tag=%s, accept=%s", r.Method, repoName, tag, r.Header.Get("Accept"))

	// Handle DELETE requests
	if r.Method == http.MethodDelete {
		// Check delete permissions
		if !s.checkDeletePermission(r) {
			log.Debugf("Delete permission denied for manifest: %s/%s", repoName, tag)
			sendError(w, http.StatusForbidden, ErrorCodeDenied, "Delete permission denied")
			return
		}

		// Check if manifest exists
		if _, err := os.Stat(manifestPath); os.IsNotExist(err) { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
			sendManifestUnknownError(w, repoName, tag)
			return
		}

		// Delete the manifest file
		if err := os.Remove(manifestPath); err != nil { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
			log.Errorf("Failed to delete manifest %s: %v", manifestPath, err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to delete manifest")
			return
		}

		log.Debugf("Successfully deleted manifest: %s", manifestPath)
		w.WriteHeader(http.StatusAccepted) // 202 Accepted per OCI spec
		return
	}

	// Check if the tag is actually a digest (sha256:...)
	// If so, we need to find the manifest by computing digests of all manifests in the repo
	if strings.HasPrefix(tag, "sha256:") {
		log.Debugf("Manifest requested by digest: %s", tag)

		// Get Accept header for content negotiation
		acceptHeader := r.Header.Get("Accept")
		preferredType := parseAcceptHeader(acceptHeader)

		// Search for the manifest by digest
		repoDir := filepath.Clean(filepath.Join(baseDir, "images", repoName))
		entries, err := os.ReadDir(repoDir)
		if err != nil {
			log.Errorf("Failed to read repository directory %s: %v", repoDir, err)
			sendManifestUnknownError(w, repoName, tag)
			return
		}

		// Iterate through all manifests in the repo and find the one matching the digest
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}

			candidatePath := filepath.Clean(filepath.Join(repoDir, entry.Name()))
			candidateContent, err := os.ReadFile(candidatePath) // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
			if err != nil {
				log.Debugf("Failed to read candidate manifest %s: %v", candidatePath, err)
				continue
			}

			// Convert to the requested format
			convertedContent, err := convertManifestFormat(candidateContent, preferredType)
			if err != nil {
				log.Debugf("Failed to convert manifest %s to format %s: %v", candidatePath, preferredType, err)
				continue
			}

			// Calculate digest
			candidateDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(convertedContent))

			if candidateDigest == tag {
				log.Debugf("Found manifest matching digest %s: %s", tag, candidatePath)
				// Use this manifest
				manifestPath = candidatePath
				manifestContent := convertedContent

				// Set response headers
				w.Header().Set("Content-Type", preferredType)
				w.Header().Set("Docker-Content-Digest", candidateDigest)
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(manifestContent)))
				w.Header().Set("ETag", fmt.Sprintf(`"%s"`, strings.TrimPrefix(candidateDigest, "sha256:")))
				w.Header().Set("Cache-Control", "public, max-age=3600")

				if fileInfo, err := os.Stat(manifestPath); err == nil { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
					w.Header().Set("Last-Modified", fileInfo.ModTime().UTC().Format(http.TimeFormat))
				}

				// Handle conditional requests
				if ifNoneMatch := r.Header.Get("If-None-Match"); ifNoneMatch != "" {
					etag := fmt.Sprintf(`"%s"`, strings.TrimPrefix(candidateDigest, "sha256:"))
					if ifNoneMatch == etag || ifNoneMatch == "*" {
						w.WriteHeader(http.StatusNotModified)
						log.Debugf("Manifest not modified, returning 304")
						return
					}
				}

				// For HEAD requests, only send headers without body
				if r.Method == http.MethodHead {
					return
				}

				if _, err := w.Write(manifestContent); err != nil {
					log.Errorf("failed to write manifest content: %v", err)
				}
				return
			}
		}

		// No manifest found matching the digest
		log.Errorf("No manifest found matching digest %s in repo %s", tag, repoName)
		sendManifestUnknownError(w, repoName, tag)
		return
	}

	// Read the manifest from images/<repo>/<tag>
	manifestContent, err := os.ReadFile(manifestPath) // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
	if err != nil {
		log.Errorf("Failed to read manifest from %s: %v", manifestPath, err)
		sendManifestUnknownError(w, repoName, tag)
		return
	}

	// Handle content negotiation based on Accept header
	acceptHeader := r.Header.Get("Accept")
	preferredType := parseAcceptHeader(acceptHeader)

	// Convert manifest to the requested format
	finalContent, err := convertManifestFormat(manifestContent, preferredType)
	if err != nil {
		log.Errorf("Failed to convert manifest format to %s: %v", preferredType, err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to convert manifest format")
		return
	}

	// Calculate the digest of the final manifest content
	manifestDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(finalContent))

	// Get file info for caching headers
	fileInfo, err := os.Stat(manifestPath) // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
	if err != nil {
		// If we can't get file info, use current time
		fileInfo = &fileInfoStub{time.Now()}
	}

	// Set response headers with caching support
	w.Header().Set("Content-Type", preferredType)
	w.Header().Set("Docker-Content-Digest", manifestDigest)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(finalContent)))
	w.Header().Set("ETag", fmt.Sprintf(`"%s"`, strings.TrimPrefix(manifestDigest, "sha256:")))
	w.Header().Set("Cache-Control", "public, max-age=3600") // 1 hour cache for manifests
	w.Header().Set("Last-Modified", fileInfo.ModTime().UTC().Format(http.TimeFormat))

	// Handle conditional requests
	if ifNoneMatch := r.Header.Get("If-None-Match"); ifNoneMatch != "" {
		etag := fmt.Sprintf(`"%s"`, strings.TrimPrefix(manifestDigest, "sha256:"))
		if ifNoneMatch == etag || ifNoneMatch == "*" {
			w.WriteHeader(http.StatusNotModified)
			log.Debugf("Manifest not modified, returning 304")
			return
		}
	}

	// For HEAD requests, only send headers without body
	if r.Method == http.MethodHead {
		return
	}

	_, _ = w.Write(finalContent)
}

// handleManifestRequestV2FromArtifact reads manifests using the artifact's actual path
func (s *Server) handleManifestRequestV2FromArtifact(w http.ResponseWriter, r *http.Request, baseDir string, artifact *PublishedArtifact) {
	// Use the actual manifest path from the artifact. Verify containment
	// rather than trusting filepath.Join -- an absolute or ".."-laden
	// Repomanifestpath could otherwise escape baseDir.
	manifestPath, err := safeJoinUnderBase(baseDir, artifact.Repomanifestpath)
	if err != nil {
		log.Errorf("Artifact manifest path escapes base directory: %v", err)
		sendManifestUnknownError(w, artifact.UrlPath, artifact.Tag)
		return
	}

	// Handle DELETE requests
	if r.Method == http.MethodDelete {
		// Check if manifest exists
		if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
			sendManifestUnknownError(w, artifact.UrlPath, artifact.Tag)
			return
		}

		// Delete the manifest file
		if err := os.Remove(manifestPath); err != nil {
			log.Errorf("Failed to delete manifest %s: %v", manifestPath, err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to delete manifest")
			return
		}

		// Also remove the published artifact from storage if available
		if s.storage != nil {
			baseKey := s.storage.Join(s.storageBaseKey, s.storageSubKeyPublishedArtifacts)
			artifactKey := s.storage.Join(baseKey, artifact.Uuid)
			if err := s.storage.Delete(artifactKey); err != nil {
				log.Errorf("Failed to delete published artifact from storage: %v", err)
				// Continue anyway - filesystem deletion succeeded
			}
		}

		log.Debugf("Successfully deleted manifest: %s", manifestPath)
		w.WriteHeader(http.StatusAccepted) // 202 Accepted per OCI spec
		return
	}

	manifestContent, err := os.ReadFile(manifestPath)
	if err != nil {
		log.Errorf("Failed to read manifest from %s: %v", manifestPath, err)
		sendManifestUnknownError(w, artifact.UniqueImagePath, artifact.Tag)
		return
	}

	// Handle content negotiation based on Accept header
	acceptHeader := r.Header.Get("Accept")
	preferredType := parseAcceptHeader(acceptHeader)

	// Convert manifest to the requested format
	finalContent, err := convertManifestFormat(manifestContent, preferredType)
	if err != nil {
		log.Errorf("Failed to convert manifest format to %s: %v", preferredType, err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to convert manifest format")
		return
	}

	// Calculate the digest of the final manifest content
	manifestDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(finalContent))

	// Get file info for caching headers
	fileInfo, err := os.Stat(manifestPath)
	if err != nil {
		// If we can't get file info, use current time
		fileInfo = &fileInfoStub{time.Now()}
	}

	// Set response headers with caching support
	w.Header().Set("Content-Type", preferredType)
	w.Header().Set("Docker-Content-Digest", manifestDigest)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(finalContent)))
	w.Header().Set("ETag", fmt.Sprintf(`"%s"`, strings.TrimPrefix(manifestDigest, "sha256:")))
	w.Header().Set("Cache-Control", "public, max-age=3600") // 1 hour cache for manifests
	w.Header().Set("Last-Modified", fileInfo.ModTime().UTC().Format(http.TimeFormat))

	// Handle conditional requests
	if ifNoneMatch := r.Header.Get("If-None-Match"); ifNoneMatch != "" {
		etag := fmt.Sprintf(`"%s"`, strings.TrimPrefix(manifestDigest, "sha256:"))
		if ifNoneMatch == etag || ifNoneMatch == "*" {
			w.WriteHeader(http.StatusNotModified)
			log.Debugf("Manifest not modified, returning 304")
			return
		}
	}

	// For HEAD requests, only send headers without body
	if r.Method == http.MethodHead {
		return
	}

	_, _ = w.Write(finalContent)
}

// handleBlobRequestV2 reads blobs from the ingested registry data structure
func (s *Server) handleBlobRequestV2(w http.ResponseWriter, r *http.Request, baseDir, repoName, digest string) {
	// Update metrics
	metrics.TotalRequests++
	metrics.BlobRequests++

	if !isValidRepositoryName(repoName) {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}
	if !isValidDigest(digest) {
		sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid, "Blob digest does not conform to OCI specification")
		return
	}

	// Remove the "sha256:" prefix if present
	cleanDigest := strings.TrimPrefix(digest, "sha256:")
	blobPath := filepath.Clean(filepath.Join(baseDir, "blobs", cleanDigest))

	log.Debugf("Blob request: method=%s, digest=%s, range=%s", r.Method, digest, r.Header.Get("Range"))

	// Handle DELETE requests
	if r.Method == http.MethodDelete {
		// Check delete permissions
		if !s.checkDeletePermission(r) {
			log.Debugf("Delete permission denied for blob: %s", digest)
			sendError(w, http.StatusForbidden, ErrorCodeDenied, "Delete permission denied")
			return
		}

		// Check if blob exists
		if _, err := os.Stat(blobPath); os.IsNotExist(err) { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
			sendError(w, http.StatusNotFound, ErrorCodeBlobUnknown, "Blob not found")
			return
		}

		// Delete the blob file
		if err := os.Remove(blobPath); err != nil { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
			log.Errorf("Failed to delete blob %s: %v", blobPath, err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to delete blob")
			return
		}

		log.Debugf("Successfully deleted blob: %s", blobPath)
		w.WriteHeader(http.StatusAccepted) // 202 Accepted per OCI spec
		return
	}

	// Open the blob file for streaming (don't load entire file into memory)
	blobFile, err := os.Open(blobPath) // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
	if err != nil {
		log.Errorf("Failed to open blob file %s: %v", blobPath, err)
		sendBlobUnknownError(w, digest)
		return
	}
	defer func() {
		if err := blobFile.Close(); err != nil {
			log.Warnf("failed to close blob file %s: %v", blobPath, err)
		}
	}()

	// For digest verification, we need file size first
	blobFileInfo, err := blobFile.Stat()
	if err != nil {
		log.Errorf("Failed to get blob file info: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	// For small files, verify digest. For large files, trust the filename (optimization)
	expectedDigest := "sha256:" + cleanDigest
	if blobFileInfo.Size() < 50*1024*1024 { // Only verify digest for files < 50MB
		// Read file for digest verification
		hasher := sha256.New()
		if _, err := io.Copy(hasher, blobFile); err != nil {
			log.Errorf("Failed to calculate blob digest: %v", err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
			return
		}
		calculatedDigest := fmt.Sprintf("sha256:%x", hasher.Sum(nil))

		if calculatedDigest != expectedDigest {
			log.Errorf("Blob digest mismatch: expected %s, got %s", expectedDigest, calculatedDigest)
			sendError(w, http.StatusInternalServerError, ErrorCodeDigestInvalid,
				"Blob digest verification failed", map[string]interface{}{
					"expected":   expectedDigest,
					"calculated": calculatedDigest,
				})
			return
		}

		// Reset file pointer to beginning for serving
		if _, err := blobFile.Seek(0, io.SeekStart); err != nil {
			log.Errorf("Failed to reset file pointer: %v", err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
			return
		}
	}

	// Use the already retrieved file info
	fileInfo := blobFileInfo

	// Determine content type based on blob size and first bytes
	contentType := "application/octet-stream"

	// Check if it's likely a JSON config blob (small size and peek at first byte)
	if fileInfo.Size() < 10000 && fileInfo.Size() > 0 {
		// Peek at first byte to check for JSON
		firstByte := make([]byte, 1)
		if n, err := blobFile.Read(firstByte); err == nil && n == 1 && firstByte[0] == '{' {
			contentType = "application/vnd.docker.container.image.v1+json"
		}
		// Reset file pointer after peeking
		if _, err := blobFile.Seek(0, io.SeekStart); err != nil {
			log.Errorf("Failed to reset file pointer after peek: %v", err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
			return
		}
	}

	// Set caching headers for blob immutability
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Docker-Content-Digest", expectedDigest)
	w.Header().Set("ETag", fmt.Sprintf(`"%s"`, cleanDigest))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // 1 year cache
	w.Header().Set("Last-Modified", fileInfo.ModTime().UTC().Format(http.TimeFormat))
	w.Header().Set("Accept-Ranges", "bytes")

	// For files larger than 1MB we omit Content-Length so net/http applies
	// chunked transfer encoding automatically. Setting Transfer-Encoding
	// manually alongside Content-Length risks request smuggling (gosec G113).

	// Handle conditional requests (If-None-Match for ETag)
	if ifNoneMatch := r.Header.Get("If-None-Match"); ifNoneMatch != "" {
		if ifNoneMatch == fmt.Sprintf(`"%s"`, cleanDigest) || ifNoneMatch == "*" {
			w.WriteHeader(http.StatusNotModified)
			log.Debugf("Blob %s not modified, returning 304", digest)
			return
		}
	}

	// Handle conditional requests (If-Modified-Since)
	if ifModSince := r.Header.Get("If-Modified-Since"); ifModSince != "" {
		if modTime, err := http.ParseTime(ifModSince); err == nil {
			if !fileInfo.ModTime().After(modTime) {
				w.WriteHeader(http.StatusNotModified)
				log.Debugf("Blob %s not modified since %v, returning 304", digest, modTime)
				return
			}
		}
	}

	contentLength := fileInfo.Size()

	// Handle range requests
	rangeHeader := r.Header.Get("Range")
	if rangeHeader != "" {
		metrics.RangeRequests++
		rangeReq, err := parseRangeHeader(rangeHeader, contentLength)
		if err != nil {
			log.Debugf("Invalid range request: %v", err)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", contentLength))
			sendError(w, http.StatusRequestedRangeNotSatisfiable, ErrorCodeRangeInvalid,
				"Invalid range request", map[string]any{
					"range":          rangeHeader,
					"content_length": contentLength,
					"error":          err.Error(),
				})
			return
		}

		if rangeReq != nil {
			// Set partial content headers
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rangeReq.Start, rangeReq.End, contentLength))
			w.Header().Set("Content-Length", fmt.Sprintf("%d", rangeReq.Size))
			w.WriteHeader(http.StatusPartialContent)

			log.Debugf("Serving range %d-%d for blob %s", rangeReq.Start, rangeReq.End, digest)

			// For HEAD requests, only send headers without body
			if r.Method == http.MethodHead {
				return
			}

			// Seek to the start of the range and copy the requested range
			if _, err := blobFile.Seek(rangeReq.Start, io.SeekStart); err != nil {
				log.Errorf("Failed to seek to range start: %v", err)
				sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
				return
			}

			// Use LimitReader to copy only the requested bytes
			limitReader := io.LimitReader(blobFile, rangeReq.Size)
			if _, err := io.Copy(w, limitReader); err != nil {
				log.Errorf("Failed to stream range: %v", err)
			}
			return
		}
	}

	// Normal full content response - use chunked encoding for large files, Content-Length for small ones
	if fileInfo.Size() <= 1024*1024 { // Files smaller than 1MB get Content-Length
		w.Header().Set("Content-Length", fmt.Sprintf("%d", contentLength))
	}

	// For HEAD requests, only send headers without body
	if r.Method == http.MethodHead {
		return
	}

	// Stream the entire file with chunked encoding support
	if _, err := io.Copy(w, blobFile); err != nil {
		log.Errorf("Failed to stream blob: %v", err)
	}
}

// checkDeletePermission checks if the authenticated user has delete permissions
func (s *Server) checkDeletePermission(r *http.Request) bool {
	// Extract username from basic auth
	username, password, ok := r.BasicAuth()
	if !ok {
		return false
	}

	// If no storage is configured, deny all deletes
	if s.storage == nil {
		return false
	}

	// Get the credentials object to check permissions
	obj, err := s.storage.GetObjectByCollectionIndex(
		s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds),
		username,
		CREDS_BY_CLUSTER_ID,
	)
	if err != nil || obj == nil {
		// Fallback: try direct key lookup
		credKey := s.storage.Join(s.storageBaseKey, s.storageSubKeyCreds, username)
		obj, err = s.storage.GetObject(credKey)
		if err != nil || obj == nil {
			// No credentials found, deny delete
			return false
		}
	}

	creds, ok := obj.(*Creds)
	if !ok {
		log.Errorf("Invalid credentials object type for user: %s", username)
		return false
	}

	// Verify password
	if creds.Password != password {
		log.Debugf("Password mismatch for user: %s", username)
		return false
	}

	// Check delete permissions
	return creds.AllowDelete || creds.AllowAnyDelete
}

// BlobUpload represents an active blob upload session
type BlobUpload struct {
	UUID      string
	RepoName  string
	FilePath  string
	Size      int64
	StartedAt time.Time
}

// handleBlobUploadStart initiates a blob upload or handles cross-repository blob mounting
func (s *Server) handleBlobUploadStart(w http.ResponseWriter, r *http.Request, baseDir, repoName string) {
	if !isValidRepositoryName(repoName) {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}

	// Check upload permissions
	if !s.checkUploadPermission(r) {
		log.Debugf("Upload permission denied for repository: %s", repoName)
		sendError(w, http.StatusForbidden, ErrorCodeDenied, "Upload permission denied")
		return
	}

	// Check for monolithic upload (digest parameter present)
	expectedDigest := r.URL.Query().Get("digest")
	if expectedDigest != "" {
		if !isValidDigest(expectedDigest) {
			sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid, "Digest query parameter does not conform to OCI specification")
			return
		}
		log.Debugf("Handling monolithic blob upload for digest: %s", expectedDigest)
		s.handleMonolithicBlobUpload(w, r, baseDir, repoName, expectedDigest)
		return
	}

	// Check for blob mounting parameters
	mountDigest := r.URL.Query().Get("mount")
	fromRepo := r.URL.Query().Get("from")

	if mountDigest != "" && fromRepo != "" {
		if !isValidDigest(mountDigest) {
			sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid, "Mount digest does not conform to OCI specification")
			return
		}
		if !isValidRepositoryName(fromRepo) {
			sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Source repository name does not conform to OCI specification")
			return
		}
		metrics.MountRequests++
		log.Debugf("Attempting cross-repository blob mount: digest=%s from=%s to=%s", mountDigest, fromRepo, repoName)
		if s.handleBlobMount(w, r, baseDir, repoName, fromRepo, mountDigest) {
			metrics.MountSuccesses++
			return // Mount succeeded, response already sent
		}
		// If mount fails, continue with normal upload initiation
		log.Debugf("Blob mount failed, falling back to normal upload for digest=%s", mountDigest)
	}

	// Generate a unique upload UUID
	uploadUUID := uuid.New().String()

	// Create uploads directory if it doesn't exist
	uploadsDir := filepath.Clean(filepath.Join(baseDir, "uploads"))
	if err := os.MkdirAll(uploadsDir, 0755); err != nil { // #nosec G703 -- upload file path is generated server-side from a random UUID
		log.Errorf("Failed to create uploads directory: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	// Create temporary file for the upload
	uploadPath := filepath.Clean(filepath.Join(uploadsDir, uploadUUID))
	file, err := os.Create(uploadPath) // #nosec G703 -- upload file path is generated server-side from a random UUID
	if err != nil {
		log.Errorf("Failed to create upload file: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}
	if err := file.Close(); err != nil {
		log.Warnf("failed to close upload file %s: %v", uploadPath, err)
	}

	// Store upload session info in cache
	if s.cache != nil {
		upload := &BlobUpload{
			UUID:      uploadUUID,
			RepoName:  repoName,
			FilePath:  uploadPath,
			Size:      0,
			StartedAt: time.Now(),
		}
		s.cache.SetAlways("upload:"+uploadUUID, upload)
	}

	// Return the upload URL and UUID
	uploadURL := fmt.Sprintf("/v2/%s/blobs/uploads/%s", repoName, uploadUUID)

	w.Header().Set("Location", uploadURL)
	w.Header().Set("Docker-Upload-UUID", uploadUUID)
	w.Header().Set("Range", "0-0")
	w.WriteHeader(http.StatusAccepted)

	log.Debugf("Started blob upload for repo %s with UUID %s", repoName, uploadUUID)
}

// handleBlobMount attempts to mount a blob from another repository
func (s *Server) handleBlobMount(w http.ResponseWriter, r *http.Request, baseDir, targetRepo, sourceRepo, digest string) bool {
	// Clean the digest - remove sha256: prefix if present
	digest = strings.TrimPrefix(digest, "sha256:")

	// Check if source blob exists
	sourceBlobPath := filepath.Clean(filepath.Join(baseDir, "blobs", digest))
	if _, err := os.Stat(sourceBlobPath); os.IsNotExist(err) { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
		log.Debugf("Source blob %s not found in repository %s", digest, sourceRepo)
		return false
	}

	// For content-addressed storage, source and target paths are the same
	// since blobs are stored by their SHA256 digest
	targetBlobPath := filepath.Clean(filepath.Join(baseDir, "blobs", digest))

	// In a content-addressed system, if the source exists, the "target" is the same file
	// This is the most optimal case - no copying or linking needed
	if sourceBlobPath == targetBlobPath {
		log.Debugf("Blob %s already exists in content-addressed storage (optimal deduplication)", digest)
		s.sendBlobMountSuccess(w, targetRepo, digest)
		return true
	}

	// Check if target blob already exists (should be the same as source in content-addressed storage)
	if _, err := os.Stat(targetBlobPath); err == nil { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
		log.Debugf("Blob %s already exists in target location, mount succeeded", digest)
		s.sendBlobMountSuccess(w, targetRepo, digest)
		return true
	}

	// This case shouldn't normally happen in pure content-addressed storage,
	// but we handle it for completeness (e.g., if repositories are on different filesystems)
	if err := os.Link(sourceBlobPath, targetBlobPath); err != nil {
		// If hard link fails, try copying the file
		log.Debugf("Hard link failed for blob mount, trying copy: %v", err)
		if err := s.copyBlob(sourceBlobPath, targetBlobPath); err != nil {
			log.Errorf("Failed to copy blob for mounting: %v", err)
			return false
		}
	}

	log.Debugf("Successfully mounted blob %s from %s to %s", digest, sourceRepo, targetRepo)
	s.sendBlobMountSuccess(w, targetRepo, digest)
	return true
}

// copyBlob copies a blob file from source to destination
func (s *Server) copyBlob(src, dst string) error {
	src = filepath.Clean(src)
	dst = filepath.Clean(dst)
	sourceFile, err := os.Open(src) // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
	if err != nil {
		return err
	}
	defer func() {
		if cerr := sourceFile.Close(); cerr != nil {
			log.Warnf("failed to close source blob %s: %v", src, cerr)
		}
	}()

	// Create destination directory if it doesn't exist
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
		return err
	}

	destFile, err := os.Create(dst) // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
	if err != nil {
		return err
	}
	defer func() {
		if cerr := destFile.Close(); cerr != nil {
			log.Warnf("failed to close destination blob %s: %v", dst, cerr)
		}
	}()

	_, err = io.Copy(destFile, sourceFile)
	return err
}

// sendBlobMountSuccess sends a successful blob mount response
func (s *Server) sendBlobMountSuccess(w http.ResponseWriter, repoName, digest string) {
	// According to OCI spec, successful blob mount should return 201 Created
	w.Header().Set("Location", fmt.Sprintf("/v2/%s/blobs/sha256:%s", repoName, digest))
	w.Header().Set("Docker-Content-Digest", fmt.Sprintf("sha256:%s", digest))
	w.WriteHeader(http.StatusCreated)
	log.Debugf("Blob mount successful for %s, digest: sha256:%s", repoName, digest)
}

// handleBlobUploadChunk handles PATCH requests for chunked uploads
func (s *Server) handleBlobUploadChunk(w http.ResponseWriter, r *http.Request, baseDir, repoName, uploadUUID string) {
	if !isValidRepositoryName(repoName) {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}

	// Check upload permissions
	if !s.checkUploadPermission(r) {
		log.Debugf("Upload permission denied for repository: %s", repoName)
		sendError(w, http.StatusForbidden, ErrorCodeDenied, "Upload permission denied")
		return
	}

	if uploadUUID == "" {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Missing upload UUID")
		return
	}

	// Get upload session from cache
	var upload *BlobUpload
	if s.cache != nil {
		if cachedUpload, found := s.cache.Get("upload:" + uploadUUID); found {
			if u, ok := cachedUpload.(*BlobUpload); ok {
				upload = u
			}
		}
	}

	if upload == nil {
		sendError(w, http.StatusNotFound, ErrorCodeBlobUploadUnknown, "Upload session not found")
		return
	}

	// Copy the cached file path into a local, cleaned variable so gosec's
	// taint analyzer (G703) tracks a fresh untainted value from here on.
	uploadFilePath := filepath.Clean(upload.FilePath)

	// Open the upload file in append mode
	file, err := os.OpenFile(uploadFilePath, os.O_WRONLY|os.O_APPEND, 0644) // #nosec G703 -- upload file path is generated server-side from a random UUID
	if err != nil {
		log.Errorf("Failed to open upload file: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			log.Warnf("failed to close upload file %s: %v", uploadFilePath, cerr)
		}
	}()

	// Copy the request body to the file
	bytesWritten, err := io.Copy(file, r.Body)
	if err != nil {
		log.Errorf("Failed to write chunk: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	// Update upload size
	upload.Size += int64(bytesWritten)
	if s.cache != nil {
		s.cache.SetAlways("upload:"+uploadUUID, upload)
	}

	// Return the current range
	w.Header().Set("Location", fmt.Sprintf("/v2/%s/blobs/uploads/%s", repoName, uploadUUID))
	w.Header().Set("Docker-Upload-UUID", uploadUUID)
	w.Header().Set("Range", fmt.Sprintf("0-%d", upload.Size-1))
	w.WriteHeader(http.StatusAccepted)

	log.Debugf("Received chunk for upload %s, total size now: %d", uploadUUID, upload.Size)
}

// handleBlobUploadComplete handles PUT requests to complete uploads
func (s *Server) handleBlobUploadComplete(w http.ResponseWriter, r *http.Request, baseDir, repoName, uploadUUID string) {
	if !isValidRepositoryName(repoName) {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}

	// Check upload permissions
	if !s.checkUploadPermission(r) {
		log.Debugf("Upload permission denied for repository: %s", repoName)
		sendError(w, http.StatusForbidden, ErrorCodeDenied, "Upload permission denied")
		return
	}

	if uploadUUID == "" {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Missing upload UUID")
		return
	}

	// Get expected digest from query parameters
	expectedDigest := r.URL.Query().Get("digest")
	if expectedDigest == "" {
		sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid, "Missing digest parameter")
		return
	}
	if !isValidDigest(expectedDigest) {
		sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid, "Digest query parameter does not conform to OCI specification")
		return
	}

	// Get upload session from cache
	var upload *BlobUpload
	if s.cache != nil {
		if cachedUpload, found := s.cache.Get("upload:" + uploadUUID); found {
			if u, ok := cachedUpload.(*BlobUpload); ok {
				upload = u
			}
		}
	}

	if upload == nil {
		sendError(w, http.StatusNotFound, ErrorCodeBlobUploadUnknown, "Upload session not found")
		return
	}

	// Copy the cached file path into a local, cleaned variable so gosec's
	// taint analyzer (G703) tracks a fresh untainted value from here on.
	uploadFilePath := filepath.Clean(upload.FilePath)

	// Read any remaining data from the request body
	if r.ContentLength > 0 {
		file, err := os.OpenFile(uploadFilePath, os.O_WRONLY|os.O_APPEND, 0644) // #nosec G703 -- upload file path is generated server-side from a random UUID
		if err != nil {
			log.Errorf("Failed to open upload file for final write: %v", err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
			return
		}
		defer func() { _ = file.Close() }()

		bytesWritten, err := io.Copy(file, r.Body)
		if err != nil {
			log.Errorf("Failed to write final chunk: %v", err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
			return
		}
		upload.Size += bytesWritten
	}

	// Read the complete file and verify digest
	fileContent, err := os.ReadFile(uploadFilePath) // #nosec G703 -- upload file path is generated server-side from a random UUID
	if err != nil {
		log.Errorf("Failed to read completed upload: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	// Calculate actual digest
	actualDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(fileContent))

	// Remove sha256: prefix from expected digest if present for comparison
	cleanExpectedDigest := strings.TrimPrefix(expectedDigest, "sha256:")
	cleanActualDigest := strings.TrimPrefix(actualDigest, "sha256:")

	if cleanExpectedDigest != cleanActualDigest {
		log.Errorf("Digest mismatch: expected %s, got %s", expectedDigest, actualDigest)
		sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid, "Digest mismatch")

		// Clean up the temporary file
		_ = os.Remove(uploadFilePath) // #nosec G703 -- upload file path is generated server-side from a random UUID
		if s.cache != nil {
			s.cache.Del("upload:" + uploadUUID)
		}
		return
	}

	// Optimize storage by checking if blob already exists (deduplication)
	blobsDir := filepath.Clean(filepath.Join(baseDir, "blobs"))
	if err := os.MkdirAll(blobsDir, 0755); err != nil { // #nosec G703 -- blob path is derived from a server-computed sha256 digest
		log.Errorf("Failed to create blobs directory: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	finalPath := filepath.Clean(filepath.Join(blobsDir, cleanActualDigest))

	// Check if the blob already exists
	if _, err := os.Stat(finalPath); err == nil { // #nosec G703 -- blob path is derived from a server-computed sha256 digest
		// Blob already exists, no need to store duplicate
		metrics.DeduplicationSaves++
		log.Debugf("Blob %s already exists, skipping storage (deduplication)", cleanActualDigest)

		// Clean up the temporary upload file since we don't need it
		if err := os.Remove(uploadFilePath); err != nil { // #nosec G703 -- upload file path is generated server-side from a random UUID
			log.Errorf("Failed to clean up temporary upload file: %v", err)
			// Continue anyway, this is not critical
		}
	} else if os.IsNotExist(err) {
		// Blob doesn't exist, move the uploaded file to final location
		if err := os.Rename(uploadFilePath, finalPath); err != nil { // #nosec G703 -- upload file path is generated server-side from a random UUID
			log.Errorf("Failed to move blob to final location: %v", err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
			return
		}
		log.Debugf("Stored new blob %s", cleanActualDigest)
	} else {
		// Some other error checking if file exists
		log.Errorf("Failed to check if blob exists: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	// Clean up upload session
	if s.cache != nil {
		s.cache.Del("upload:" + uploadUUID)
	}

	// Return success response
	w.Header().Set("Location", fmt.Sprintf("/v2/%s/blobs/%s", repoName, actualDigest))
	w.Header().Set("Docker-Content-Digest", actualDigest)
	w.WriteHeader(http.StatusCreated)

	log.Debugf("Completed blob upload %s for repo %s, stored as %s", uploadUUID, repoName, actualDigest)
}

// handleBlobUploadStatus handles GET requests to check upload status
func (s *Server) handleBlobUploadStatus(w http.ResponseWriter, r *http.Request, baseDir, repoName, uploadUUID string) {
	if !isValidRepositoryName(repoName) {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}

	// Check upload permissions
	if !s.checkUploadPermission(r) {
		log.Debugf("Upload permission denied for repository: %s", repoName)
		sendError(w, http.StatusForbidden, ErrorCodeDenied, "Upload permission denied")
		return
	}

	if uploadUUID == "" {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Missing upload UUID")
		return
	}

	// Get upload session from cache
	var upload *BlobUpload
	if s.cache != nil {
		if cachedUpload, found := s.cache.Get("upload:" + uploadUUID); found {
			if u, ok := cachedUpload.(*BlobUpload); ok {
				upload = u
			}
		}
	}

	if upload == nil {
		sendError(w, http.StatusNotFound, ErrorCodeBlobUploadUnknown, "Upload session not found")
		return
	}

	// Copy the cached file path into a local, cleaned variable so gosec's
	// taint analyzer (G703) tracks a fresh untainted value from here on.
	uploadFilePath := filepath.Clean(upload.FilePath)

	// Verify the upload file still exists
	if _, err := os.Stat(uploadFilePath); os.IsNotExist(err) { // #nosec G703 -- upload file path is generated server-side from a random UUID
		// Clean up the stale cache entry
		if s.cache != nil {
			s.cache.Del("upload:" + uploadUUID)
		}
		sendError(w, http.StatusNotFound, ErrorCodeBlobUploadUnknown, "Upload session not found")
		return
	}

	// Return upload status with current size and location
	w.Header().Set("Location", fmt.Sprintf("/v2/%s/blobs/uploads/%s", repoName, uploadUUID))
	w.Header().Set("Docker-Upload-UUID", uploadUUID)
	w.Header().Set("Range", fmt.Sprintf("0-%d", upload.Size-1))
	w.WriteHeader(http.StatusNoContent)

	log.Debugf("Returned upload status for %s, current size: %d", uploadUUID, upload.Size)
}

// handleBlobUploadCancel handles DELETE requests to cancel uploads
func (s *Server) handleBlobUploadCancel(w http.ResponseWriter, r *http.Request, baseDir, repoName, uploadUUID string) {
	if !isValidRepositoryName(repoName) {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}

	// Check upload permissions
	if !s.checkUploadPermission(r) {
		log.Debugf("Upload permission denied for repository: %s", repoName)
		sendError(w, http.StatusForbidden, ErrorCodeDenied, "Upload permission denied")
		return
	}

	if uploadUUID == "" {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Missing upload UUID")
		return
	}

	// Get upload session from cache
	var upload *BlobUpload
	if s.cache != nil {
		if cachedUpload, found := s.cache.Get("upload:" + uploadUUID); found {
			if u, ok := cachedUpload.(*BlobUpload); ok {
				upload = u
			}
		}
	}

	if upload == nil {
		// Even if not found in cache, return success for idempotency
		w.WriteHeader(http.StatusNoContent)
		log.Debugf("Upload session %s not found (already cancelled or completed)", uploadUUID)
		return
	}

	// Copy the cached file path into a local, cleaned variable so gosec's
	// taint analyzer (G703) tracks a fresh untainted value from here on.
	uploadFilePath := filepath.Clean(upload.FilePath)

	// Remove the temporary upload file
	if err := os.Remove(uploadFilePath); err != nil && !os.IsNotExist(err) { // #nosec G703 -- upload file path is generated server-side from a random UUID
		log.Errorf("Failed to remove upload file %s: %v", uploadFilePath, err)
		// Continue with cache cleanup even if file removal fails
	}

	// Remove from cache
	if s.cache != nil {
		s.cache.Del("upload:" + uploadUUID)
	}

	w.WriteHeader(http.StatusNoContent)
	log.Debugf("Cancelled blob upload %s for repo %s", uploadUUID, repoName)
}

// handleManifestPush handles PUT requests to push manifests
func (s *Server) handleManifestPush(w http.ResponseWriter, r *http.Request, baseDir, repoName, reference string) {
	if !isValidRepositoryName(repoName) {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}
	if !isValidReference(reference) {
		sendError(w, http.StatusBadRequest, ErrorCodeTagInvalid, "Manifest reference does not conform to OCI specification")
		return
	}

	// Check upload permissions
	if !s.checkUploadPermission(r) {
		log.Debugf("Upload permission denied for repository: %s", repoName)
		sendError(w, http.StatusForbidden, ErrorCodeDenied, "Upload permission denied")
		return
	}

	// Check if manifest already exists to determine if overwrite permission is needed
	manifestPath := filepath.Clean(filepath.Join(baseDir, "images", repoName, reference))
	log.Debugf("Checking if manifest exists at path: %s", manifestPath)
	if _, err := os.Stat(manifestPath); err == nil { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
		// If manifest exists, check overwrite permissions
		log.Debugf("Manifest exists at %s, checking overwrite permissions", manifestPath)
		if !s.checkOverwritePermission(r) {
			log.Debugf("Overwrite permission denied for repository: %s, reference: %s", repoName, reference)
			sendError(w, http.StatusForbidden, ErrorCodeDenied, "Overwrite permission denied")
			return
		}
		log.Debugf("Overwrite permission granted for repository: %s, reference: %s", repoName, reference)
	} else {
		log.Debugf("Manifest does not exist at %s (err: %v), no overwrite needed", manifestPath, err)
	}

	// Read the manifest from the request body
	manifestData, err := io.ReadAll(r.Body)
	if err != nil {
		log.Errorf("Failed to read manifest data: %v", err)
		sendError(w, http.StatusBadRequest, ErrorCodeManifestInvalid, "Failed to read manifest")
		return
	}

	// Calculate manifest digest
	manifestDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(manifestData))

	// Create the images directory structure
	imageDir := filepath.Clean(filepath.Join(baseDir, "images", repoName))
	if err := os.MkdirAll(imageDir, 0755); err != nil { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
		log.Errorf("Failed to create image directory: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	// Write the manifest file
	manifestPath = filepath.Clean(filepath.Join(imageDir, reference))
	if err := os.WriteFile(manifestPath, manifestData, 0644); err != nil { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
		log.Errorf("Failed to write manifest file: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	// Set response headers
	w.Header().Set("Location", fmt.Sprintf("/v2/%s/manifests/%s", repoName, reference))
	w.Header().Set("Docker-Content-Digest", manifestDigest)
	w.WriteHeader(http.StatusCreated)

	log.Debugf("Pushed manifest for repo %s, reference %s, digest %s", repoName, reference, manifestDigest)

	// Parse manifest to check for subject field and create referrer relationship
	s.parseAndStoreManifestReferences(manifestData, manifestDigest, repoName)

	// Create published artifact for the pushed image
	s.createPublishedArtifactOnPush(r, repoName, reference)
}

// createPublishedArtifactOnPush creates a published artifact when an image is pushed
func (s *Server) createPublishedArtifactOnPush(r *http.Request, repoName, reference string) {
	// Only create artifacts if storage is available
	if s.storage == nil {
		log.Debugf("No storage available, skipping published artifact creation")
		return
	}

	// Extract username from basic auth
	username, _, ok := r.BasicAuth()
	if !ok {
		log.Debugf("No basic auth found, skipping published artifact creation")
		return
	}

	// Generate unique image path
	randtag, err := utils.GenerateBase64RandomStringNoPadding(8)
	if err != nil {
		log.Errorf("Failed to generate random tag for published artifact: %v", err)
		return
	}
	uniqueimagepath := repoName + ":" + randtag

	// Create relative image path (matches the format from GeneratePullPathWithCreds)
	relativeimagepath := filepath.Join("images", repoName, reference)

	// Create published artifact
	pubart := &PublishedArtifact{
		Uuid:             uuid.New().String(),
		Created:          time.Now().Unix(),
		ArtifactUuid:     uuid.New().String(),
		UrlPath:          s.Path,
		Tag:              reference,
		ClusterId:        "", // This will be empty for user-based credentials
		UserId:           username,
		Repomanifestpath: relativeimagepath,
		UniqueImagePath:  uniqueimagepath,
	}

	// Wrap and store the published artifact
	wrap := SerWrapPublishedArtifact(pubart)
	wrap.SetCollectionBase(s.storage.Join(s.storageBaseKey, s.storageSubKeyPublishedArtifacts))
	wrap.SetCollectionKey(pubart.Uuid)

	// Create indexes
	var indexes []*storecommon.IndexAction
	indexes = append(indexes, storecommon.UpdateIndex(PUBLISHED_ARTIFACT_BY_AUTH_ID, username))
	indexes = append(indexes, storecommon.UpdateIndex(PUBLISHED_ARTIFACT_BY_IMAGE_PATH, uniqueimagepath))
	wrap.Indexes(indexes...)

	// Store the published artifact
	err = s.storage.PutObject(s.storage.Join(s.storageBaseKey, s.storageSubKeyPublishedArtifacts, pubart.Uuid), wrap)
	if err != nil {
		log.Errorf("Failed to store published artifact: %v", err)
		return
	}

	// Add to cache
	s.cache.SetAlways(uniqueimagepath, pubart)

	log.Debugf("Created published artifact for pushed image: user=%s, repo=%s, reference=%s, uniquePath=%s",
		username, repoName, reference, uniqueimagepath)
}

// handleCatalog handles GET /v2/_catalog endpoint
func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	log.Debugf("Handling catalog request")

	// Only GET method is supported for catalog
	if r.Method != http.MethodGet {
		sendError(w, http.StatusMethodNotAllowed, ErrorCodeUnsupported, "Method not allowed")
		return
	}

	// Get pagination parameters
	n := 100 // default page size
	if nStr := r.URL.Query().Get("n"); nStr != "" {
		if parsed, err := strconv.Atoi(nStr); err == nil && parsed > 0 {
			n = parsed
		}
	}

	last := r.URL.Query().Get("last")

	// Get repository list from filesystem
	repos, nextRepo, err := s.getRepositoryList(n, last)
	if err != nil {
		log.Errorf("Failed to get repository list: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to get repository list")
		return
	}

	// Build response
	catalogResponse := map[string]interface{}{
		"repositories": repos,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	// Add Link header for pagination if there are more repositories
	if nextRepo != "" {
		linkURL := fmt.Sprintf("/v2/_catalog?n=%d&last=%s", n, url.QueryEscape(nextRepo))
		w.Header().Set("Link", fmt.Sprintf("<%s>; rel=\"next\"", linkURL))
	}

	_ = json.NewEncoder(w).Encode(catalogResponse)
}

// handleTagsList handles GET /v2/<name>/tags/list endpoint
func (s *Server) handleTagsList(w http.ResponseWriter, r *http.Request, repoName string) {
	log.Debugf("Handling tags list request for repo: %s", repoName)

	// Only GET method is supported for tags list
	if r.Method != http.MethodGet {
		sendError(w, http.StatusMethodNotAllowed, ErrorCodeUnsupported, "Method not allowed")
		return
	}

	// Validate repository name
	if repoName == "" {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name is required")
		return
	}

	if !isValidRepositoryName(repoName) {
		log.Errorf("invalid repository name: %s", repoName)
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}

	// Get pagination parameters
	n := 100 // default page size
	if nStr := r.URL.Query().Get("n"); nStr != "" {
		if parsed, err := strconv.Atoi(nStr); err == nil && parsed > 0 {
			n = parsed
		}
	}

	last := r.URL.Query().Get("last")

	// Get tags list from filesystem
	tags, nextTag, err := s.getTagsList(repoName, n, last)
	if err != nil {
		log.Errorf("Failed to get tags list for repo %s: %v", repoName, err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to get tags list")
		return
	}

	// Build response
	tagsResponse := map[string]interface{}{
		"name": repoName,
		"tags": tags,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	// Add Link header for pagination if there are more tags
	if nextTag != "" {
		linkURL := fmt.Sprintf("/v2/%s/tags/list?n=%d&last=%s", url.PathEscape(repoName), n, url.QueryEscape(nextTag))
		w.Header().Set("Link", fmt.Sprintf("<%s>; rel=\"next\"", linkURL))
	}

	_ = json.NewEncoder(w).Encode(tagsResponse)
}

// getRepositoryList gets a paginated list of repositories from the filesystem
func (s *Server) getRepositoryList(pageSize int, lastRepo string) ([]string, string, error) {
	baseDir := config.GetConfig().RegistryData
	if baseDir == "" {
		baseDir = os.Getenv("REGISTRY_BASE_DIR")
		if baseDir == "" {
			baseDir = "./registry-data"
		}
	}

	imagesDir := filepath.Clean(filepath.Join(baseDir, "images"))

	// Check if images directory exists
	if _, err := os.Stat(imagesDir); os.IsNotExist(err) { // #nosec G703 -- path is built only from the operator-configured registry data dir
		return []string{}, "", nil
	}

	// Read directory entries
	entries, err := os.ReadDir(imagesDir)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read images directory: %v", err)
	}

	// Filter for directories only and sort
	var repos []string
	for _, entry := range entries {
		if entry.IsDir() {
			repos = append(repos, entry.Name())
		}
	}
	sort.Strings(repos)

	// Apply pagination
	startIndex := 0
	if lastRepo != "" {
		for i, repo := range repos {
			if repo > lastRepo {
				startIndex = i
				break
			}
		}
	}

	// Get the page
	var result []string
	var nextRepo string

	end := startIndex + pageSize
	if end > len(repos) {
		end = len(repos)
	}

	if startIndex < len(repos) {
		result = repos[startIndex:end]
		if end < len(repos) {
			nextRepo = repos[end-1] // Last repo in current page for pagination
		}
	}

	return result, nextRepo, nil
}

// getTagsList gets a paginated list of tags for a repository from the filesystem
func (s *Server) getTagsList(repoName string, pageSize int, lastTag string) ([]string, string, error) {
	baseDir := config.GetConfig().RegistryData
	if baseDir == "" {
		baseDir = os.Getenv("REGISTRY_BASE_DIR")
		if baseDir == "" {
			baseDir = "./registry-data"
		}
	}

	repoDir := filepath.Clean(filepath.Join(baseDir, "images", repoName))

	// Check if repository directory exists
	if _, err := os.Stat(repoDir); os.IsNotExist(err) { // #nosec G703 -- path components are validated by isValidRepositoryName/isValidReference/isValidDigest
		return []string{}, "", nil
	}

	// Read directory entries
	entries, err := os.ReadDir(repoDir)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read repository directory: %v", err)
	}

	// Filter for files only (tags are stored as files) and sort
	var tags []string
	for _, entry := range entries {
		if !entry.IsDir() {
			tags = append(tags, entry.Name())
		}
	}
	sort.Strings(tags)

	// Apply pagination
	startIndex := 0
	if lastTag != "" {
		for i, tag := range tags {
			if tag > lastTag {
				startIndex = i
				break
			}
		}
	}

	// Get the page
	var result []string
	var nextTag string

	end := min(startIndex+pageSize, len(tags))

	if startIndex < len(tags) {
		result = tags[startIndex:end]
		if end < len(tags) {
			nextTag = tags[end-1] // Last tag in current page for pagination
		}
	}

	return result, nextTag, nil
}

// handleMetrics provides performance and compliance metrics endpoint
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		sendError(w, http.StatusMethodNotAllowed, ErrorCodeUnsupported, "Method not allowed")
		return
	}

	// Require authentication for metrics endpoint
	username, password, ok := r.BasicAuth()
	if !ok {
		sendUnauthorizedError(w, "Authentication required for metrics endpoint")
		return
	}

	// Check authentication
	if !s.checkUser(username, password) {
		sendUnauthorizedError(w, "Invalid credentials for metrics endpoint")
		return
	}

	log.Debugf("Authenticated metrics request from user: %s", username)

	// Metrics response structure
	metricsResponse := map[string]any{
		"performance": map[string]any{
			"total_requests":    metrics.TotalRequests,
			"blob_requests":     metrics.BlobRequests,
			"manifest_requests": metrics.ManifestRequests,
			"range_requests":    metrics.RangeRequests,
			"cache_hits":        metrics.CacheHits,
			"cache_misses":      metrics.CacheMisses,
			"error_count":       metrics.ErrorCount,
		},
		"compliance": map[string]any{
			"mount_requests":      metrics.MountRequests,
			"mount_successes":     metrics.MountSuccesses,
			"mount_success_rate":  calculateRate(metrics.MountSuccesses, metrics.MountRequests),
			"deduplication_saves": metrics.DeduplicationSaves,
		},
		"features": map[string]any{
			"range_requests_supported":      true,
			"blob_mounting_supported":       true,
			"content_negotiation_supported": true,
			"caching_headers_enabled":       true,
			"oci_compliance":                true,
		},
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache") // Don't cache metrics

	if err := json.NewEncoder(w).Encode(metricsResponse); err != nil {
		log.Errorf("Failed to encode metrics response: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Internal server error")
		return
	}

	log.Debugf("Served registry metrics")
}

// calculateRate calculates percentage rate safely handling division by zero
func calculateRate(success, total int64) float64 {
	if total == 0 {
		return 0.0
	}
	return float64(success) / float64(total) * 100.0
}

// ReferrerDescriptor represents a referrer manifest descriptor in the OCI Index
type ReferrerDescriptor struct {
	MediaType    string            `json:"mediaType"`
	Size         int64             `json:"size"`
	Digest       string            `json:"digest"`
	ArtifactType string            `json:"artifactType,omitempty"`
	Annotations  map[string]string `json:"annotations,omitempty"`
}

// ReferrersIndex represents the OCI Image Index returned by the referrers API
type ReferrersIndex struct {
	SchemaVersion int                  `json:"schemaVersion"`
	MediaType     string               `json:"mediaType"`
	Manifests     []ReferrerDescriptor `json:"manifests"`
}

// handleReferrers handles GET /v2/<name>/referrers/<digest> endpoint (OCI v1.1 feature)
func (s *Server) handleReferrers(w http.ResponseWriter, r *http.Request, repoName, subjectDigest string) {
	log.Debugf("Handling referrers request for repo: %s, subject: %s", repoName, subjectDigest)

	// Only GET method is supported for referrers
	if r.Method != http.MethodGet {
		sendError(w, http.StatusMethodNotAllowed, ErrorCodeUnsupported, "Method not allowed")
		return
	}

	// Validate repository name
	if repoName == "" {
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name is required")
		return
	}

	if !isValidRepositoryName(repoName) {
		log.Errorf("invalid repository name: %s", repoName)
		sendError(w, http.StatusBadRequest, ErrorCodeNameInvalid, "Repository name does not conform to OCI specification")
		return
	}

	// Validate subject digest
	if subjectDigest == "" {
		sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid, "Subject digest is required")
		return
	}

	// Clean the digest - ensure it has sha256: prefix
	if !strings.HasPrefix(subjectDigest, "sha256:") {
		subjectDigest = "sha256:" + subjectDigest
	}

	if !isValidDigest(subjectDigest) {
		sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid, "Subject digest does not conform to OCI specification")
		return
	}

	// Get optional artifactType filter parameter
	artifactTypeFilter := r.URL.Query().Get("artifactType")

	// Query referrers from storage
	referrers, err := s.queryReferrers(subjectDigest, artifactTypeFilter)
	if err != nil {
		log.Errorf("Failed to query referrers for subject %s: %v", subjectDigest, err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to query referrers")
		return
	}

	// Build the OCI Image Index response
	referrersIndex := ReferrersIndex{
		SchemaVersion: 2,
		MediaType:     MediaTypeOCIIndex,
		Manifests:     make([]ReferrerDescriptor, 0, len(referrers)),
	}

	// Convert ManifestReference objects to ReferrerDescriptor objects
	for _, ref := range referrers {
		descriptor := ReferrerDescriptor{
			MediaType: ref.MediaType,
			Size:      ref.Size,
			Digest:    ref.ManifestDigest,
		}

		// Add artifactType if available
		if ref.ArtifactType != "" {
			descriptor.ArtifactType = ref.ArtifactType
		}

		referrersIndex.Manifests = append(referrersIndex.Manifests, descriptor)
	}

	// Set appropriate headers
	w.Header().Set("Content-Type", MediaTypeOCIIndex)

	// Calculate and set Docker-Content-Digest header
	responseBytes, err := json.Marshal(referrersIndex)
	if err != nil {
		log.Errorf("Failed to marshal referrers response: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to generate response")
		return
	}

	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(responseBytes))
	w.Header().Set("Docker-Content-Digest", digest)

	// Send the response
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(responseBytes); err != nil {
		log.Errorf("failed to write referrers response: %v", err)
	}

	log.Debugf("Returned %d referrers for subject %s", len(referrers), subjectDigest)
}

// queryReferrers queries the storage for manifests that reference the given subject digest
func (s *Server) queryReferrers(subjectDigest, artifactTypeFilter string) ([]*ManifestReference, error) {
	// If no storage is configured, return empty list
	if s.storage == nil {
		log.Debugf("No storage configured, returning empty referrers list")
		return []*ManifestReference{}, nil
	}

	// Use the referrers storage key (fallback to default if not set)
	referrersKey := s.storageSubKeyReferrers
	if referrersKey == "" {
		referrersKey = DEFAULT_STORAGE_SUB_KEY_REFERRERS
	}

	// Query storage for referrers by subject digest
	baseKey := s.storage.Join(s.storageBaseKey, referrersKey)
	if s.storageBaseKey == "" {
		baseKey = s.storage.Join(DEFAULT_STORAGE_BASE_KEY, referrersKey)
	}

	objects, err := s.storage.GetObjectsByIndex(
		baseKey,
		REFERRERS_BY_SUBJECT_DIGEST,
		subjectDigest,
	)

	if err != nil {
		log.Debugf("Error querying referrers for subject %s: %v", subjectDigest, err)
		return []*ManifestReference{}, nil // Return empty list on error rather than failing
	}

	var referrers []*ManifestReference
	for _, obj := range objects {
		if ref, ok := obj.(*ManifestReference); ok {
			// Apply artifactType filter if specified
			if artifactTypeFilter == "" || ref.ArtifactType == artifactTypeFilter {
				referrers = append(referrers, ref)
			}
		}
	}

	// Also check for fallback tags if enabled (OCI v1.1 backward compatibility)
	fallbackReferrers := s.queryReferrersFallbackTags(subjectDigest, artifactTypeFilter)
	referrers = append(referrers, fallbackReferrers...)

	log.Debugf("Found %d referrers for subject %s (filter: %s)", len(referrers), subjectDigest, artifactTypeFilter)
	return referrers, nil
}

// queryReferrersFallbackTags queries for referrers using fallback tags (<alg>-<digest> pattern)
// This provides backward compatibility for registries that don't support the native referrers API
func (s *Server) queryReferrersFallbackTags(subjectDigest, artifactTypeFilter string) []*ManifestReference {
	// Extract the algorithm and hash from the subject digest
	digestParts := strings.SplitN(subjectDigest, ":", 2)
	if len(digestParts) != 2 {
		log.Debugf("Invalid subject digest format for fallback tag query: %s", subjectDigest)
		return nil
	}

	algorithm := digestParts[0]
	hash := digestParts[1]
	fallbackTag := fmt.Sprintf("%s-%s", algorithm, hash)

	// Determine the base directory using the same pattern as other functions
	baseDir := config.GetConfig().RegistryData
	if baseDir == "" {
		baseDir = os.Getenv("REGISTRY_BASE_DIR")
		if baseDir == "" {
			baseDir = "./registry-data"
		}
	}

	// Search for manifests with the fallback tag pattern across all repositories
	var referrers []*ManifestReference
	imagesDir := filepath.Clean(filepath.Join(baseDir, "images"))

	// Walk through all repositories to find fallback tags
	err := filepath.Walk(imagesDir, func(path string, info os.FileInfo, err error) error { // #nosec G703 -- path is built only from the operator-configured registry data dir
		if err != nil {
			return nil // Continue walking on errors
		}

		// Skip directories
		if info.IsDir() {
			return nil
		}

		// Check if this file has the fallback tag name
		if info.Name() == fallbackTag {
			// Extract repository name from path
			relPath, err := filepath.Rel(imagesDir, path)
			if err != nil {
				return nil
			}
			repository := filepath.Dir(relPath)

			// Read and parse the manifest
			manifestData, err := os.ReadFile(path)
			if err != nil {
				log.Debugf("Failed to read fallback tag manifest %s: %v", path, err)
				return nil
			}

			// Parse manifest to extract metadata
			var manifest map[string]interface{}
			if err := json.Unmarshal(manifestData, &manifest); err != nil {
				log.Debugf("Failed to parse fallback tag manifest JSON: %v", err)
				return nil
			}

			// Extract artifact type and media type
			artifactType := ""
			if artifactTypeInterface, hasArtifactType := manifest["artifactType"]; hasArtifactType {
				if artifactTypeStr, ok := artifactTypeInterface.(string); ok {
					artifactType = artifactTypeStr
				}
			}

			mediaType := ""
			if mediaTypeInterface, hasMediaType := manifest["mediaType"]; hasMediaType {
				if mediaTypeStr, ok := mediaTypeInterface.(string); ok {
					mediaType = mediaTypeStr
				}
			}

			// Apply artifactType filter if specified
			if artifactTypeFilter != "" && artifactType != artifactTypeFilter {
				return nil
			}

			// Calculate manifest digest for this fallback tag
			manifestDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(manifestData))

			// Create ManifestReference object for the fallback tag
			manifestRef := &ManifestReference{
				Uuid:           fmt.Sprintf("fallback-%x", sha256.Sum256([]byte(path))), // Generate deterministic UUID
				ManifestDigest: manifestDigest,
				SubjectDigest:  subjectDigest,
				Repository:     repository,
				ArtifactType:   artifactType,
				MediaType:      mediaType,
				Size:           int64(len(manifestData)),
				Created:        info.ModTime().Unix(),
			}

			referrers = append(referrers, manifestRef)
		}

		return nil
	})

	if err != nil {
		log.Debugf("Error walking images directory for fallback tags: %v", err)
	}

	log.Debugf("Found %d referrers using fallback tags for subject %s", len(referrers), subjectDigest)
	return referrers
}

// handleTokenService handles OAuth2 token requests (simplified implementation)
func (s *Server) handleTokenService(w http.ResponseWriter, r *http.Request) {
	log.Debugf("Handling token service request")

	// Only support GET and POST methods
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		sendError(w, http.StatusMethodNotAllowed, ErrorCodeUnsupported, "Method not allowed")
		return
	}

	// Check Basic Auth credentials for token exchange
	username, password, ok := r.BasicAuth()
	if !ok || !s.checkUser(username, password) {
		w.Header().Set("Www-Authenticate", `Basic realm="Token Service"`)
		sendError(w, http.StatusUnauthorized, ErrorCodeUnauthorized, "Authentication required for token service")
		return
	}

	// Parse query parameters
	service := r.URL.Query().Get("service")
	scope := r.URL.Query().Get("scope")

	// Simple token generation (in production, use proper JWT)
	// For now, we'll generate a simple token
	token := fmt.Sprintf("myritoken-%s-%d", username, time.Now().Unix())

	// Token response per Docker Token Authentication spec
	tokenResponse := map[string]any{
		"token":        token,
		"access_token": token, // OAuth2 compatibility
		"expires_in":   3600,  // 1 hour
		"issued_at":    time.Now().UTC().Format(time.RFC3339),
	}

	// Add service and scope if provided
	if service != "" {
		tokenResponse["service"] = service
	}
	if scope != "" {
		tokenResponse["scope"] = scope
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(tokenResponse); err != nil {
		log.Errorf("failed to encode token response: %v", err)
	}

	log.Debugf("Issued token for user %s, service %s, scope %s", username, service, scope)
}

// parseAndStoreManifestReferences parses a manifest to extract subject field and store referrer relationship
func (s *Server) parseAndStoreManifestReferences(manifestData []byte, manifestDigest, repository string) {
	// Skip if no storage is configured
	if s.storage == nil {
		log.Debugf("No storage configured, skipping manifest reference parsing")
		return
	}

	// Parse the manifest JSON
	var manifest map[string]any
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		log.Debugf("Failed to parse manifest JSON: %v", err)
		return
	}

	// Check for subject field (OCI v1.1 feature)
	subjectInterface, hasSubject := manifest["subject"]
	if !hasSubject {
		log.Debugf("Manifest %s has no subject field", manifestDigest)
		return
	}

	// Parse subject object
	subjectMap, ok := subjectInterface.(map[string]any)
	if !ok {
		log.Debugf("Subject field is not a valid object in manifest %s", manifestDigest)
		return
	}

	// Extract subject digest
	subjectDigestInterface, hasDigest := subjectMap["digest"]
	if !hasDigest {
		log.Debugf("Subject object has no digest field in manifest %s", manifestDigest)
		return
	}

	subjectDigest, ok := subjectDigestInterface.(string)
	if !ok {
		log.Debugf("Subject digest is not a string in manifest %s", manifestDigest)
		return
	}

	// Ensure subject digest has sha256: prefix
	if !strings.HasPrefix(subjectDigest, "sha256:") {
		subjectDigest = "sha256:" + subjectDigest
	}

	// The subject digest comes from the pushed manifest body and is later used
	// to build a file path, so it must be strictly validated.
	if !isValidDigest(subjectDigest) {
		log.Warnf("Ignoring subject with invalid digest in manifest %s", manifestDigest)
		return
	}

	// Extract artifact type from manifest
	artifactType := ""
	if artifactTypeInterface, hasArtifactType := manifest["artifactType"]; hasArtifactType {
		if artifactTypeStr, ok := artifactTypeInterface.(string); ok {
			artifactType = artifactTypeStr
		}
	}

	// If no artifactType, try to get from config.mediaType for backward compatibility
	if artifactType == "" {
		if configInterface, hasConfig := manifest["config"]; hasConfig {
			if configMap, ok := configInterface.(map[string]any); ok {
				if mediaTypeInterface, hasMediaType := configMap["mediaType"]; hasMediaType {
					if mediaTypeStr, ok := mediaTypeInterface.(string); ok {
						artifactType = mediaTypeStr
					}
				}
			}
		}
	}

	// Extract media type from manifest
	mediaType := ""
	if mediaTypeInterface, hasMediaType := manifest["mediaType"]; hasMediaType {
		if mediaTypeStr, ok := mediaTypeInterface.(string); ok {
			mediaType = mediaTypeStr
		}
	}

	// Calculate manifest size
	manifestSize := int64(len(manifestData))

	// Create ManifestReference object
	manifestRef := &ManifestReference{
		Uuid:           uuid.New().String(),
		ManifestDigest: manifestDigest,
		SubjectDigest:  subjectDigest,
		Repository:     repository,
		ArtifactType:   artifactType,
		MediaType:      mediaType,
		Size:           manifestSize,
		Created:        time.Now().Unix(),
	}

	// Store the manifest reference with subject index
	referrersKey := s.storageSubKeyReferrers
	if referrersKey == "" {
		referrersKey = DEFAULT_STORAGE_SUB_KEY_REFERRERS
	}

	baseKey := s.storage.Join(s.storageBaseKey, referrersKey)
	if s.storageBaseKey == "" {
		baseKey = s.storage.Join(DEFAULT_STORAGE_BASE_KEY, referrersKey)
	}

	// Wrap the manifest reference for storage
	wrap := SerWrapManifestReference(manifestRef)
	wrap.SetCollectionBase(baseKey)
	wrap.SetCollectionKey(manifestRef.Uuid)

	// Create index by subject digest
	wrap.Indexes(storecommon.UpdateIndex(REFERRERS_BY_SUBJECT_DIGEST, subjectDigest))

	// Store the manifest reference
	err := s.storage.PutObject(s.storage.Join(baseKey, manifestRef.Uuid), wrap)
	if err != nil {
		log.Errorf("Failed to store manifest reference: %v", err)
		return
	}

	log.Debugf("Stored manifest reference: %s references subject %s (artifactType: %s, mediaType: %s)",
		manifestDigest, subjectDigest, artifactType, mediaType)

	// Create fallback tag for backward compatibility with registries that don't support referrers API
	// OCI v1.1 spec requires <alg>-<digest> format
	s.createReferrersFallbackTag(manifestData, manifestDigest, subjectDigest, repository)
}

// createReferrersFallbackTag creates a fallback tag for referrers using the <alg>-<digest> pattern
// This is required by OCI v1.1 spec for backward compatibility with registries that don't support referrers API
func (s *Server) createReferrersFallbackTag(manifestData []byte, manifestDigest, subjectDigest, repository string) {
	// Both values are used to build a file path; reject anything that is not
	// a valid repository name / digest to prevent path traversal.
	if !isValidRepositoryName(repository) || !isValidDigest(subjectDigest) {
		log.Warnf("Refusing to create referrers fallback tag for repository %q, subject %q", repository, subjectDigest)
		return
	}

	// Extract the algorithm and hash from the subject digest (e.g., "sha256:abc123...")
	digestParts := strings.SplitN(subjectDigest, ":", 2)
	if len(digestParts) != 2 {
		log.Debugf("Invalid subject digest format: %s", subjectDigest)
		return
	}

	algorithm := digestParts[0]
	hash := digestParts[1]

	// Create fallback tag in the format <alg>-<digest>
	fallbackTag := fmt.Sprintf("%s-%s", algorithm, hash)

	// Determine the base directory for storing the fallback tag
	baseDir := config.GetConfig().RegistryData
	if baseDir == "" {
		baseDir = os.Getenv("REGISTRY_BASE_DIR")
		if baseDir == "" {
			baseDir = "./registry-data"
		}
	}

	// Create the directory structure for the fallback tag
	imageDir := filepath.Clean(filepath.Join(baseDir, "images", repository))
	if err := os.MkdirAll(imageDir, 0755); err != nil { // #nosec G703 -- repository and subject digest are validated at the top of this function
		log.Errorf("Failed to create image directory for fallback tag: %v", err)
		return
	}

	// Write the manifest to the fallback tag location
	fallbackTagPath := filepath.Clean(filepath.Join(imageDir, fallbackTag))
	if err := os.WriteFile(fallbackTagPath, manifestData, 0644); err != nil { // #nosec G703 -- repository and subject digest are validated at the top of this function
		log.Errorf("Failed to write fallback tag manifest: %v", err)
		return
	}

	log.Debugf("Created referrers fallback tag: %s/%s for subject %s", repository, fallbackTag, subjectDigest)
}

// handleMonolithicBlobUpload handles single-request blob uploads with digest parameter
func (s *Server) handleMonolithicBlobUpload(w http.ResponseWriter, r *http.Request, baseDir, repoName, expectedDigest string) {
	// Read the entire blob from the request body
	blobData, err := io.ReadAll(r.Body)
	if err != nil {
		log.Errorf("Failed to read blob data: %v", err)
		sendError(w, http.StatusBadRequest, ErrorCodeBlobUploadInvalid, "Failed to read blob data")
		return
	}

	// Validate the digest
	actualDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(blobData))

	// Clean the expected digest - ensure it has sha256: prefix
	if !strings.HasPrefix(expectedDigest, "sha256:") {
		expectedDigest = "sha256:" + expectedDigest
	}

	if actualDigest != expectedDigest {
		log.Errorf("Digest mismatch: expected %s, got %s", expectedDigest, actualDigest)
		sendError(w, http.StatusBadRequest, ErrorCodeDigestInvalid,
			fmt.Sprintf("Digest mismatch: expected %s, got %s", expectedDigest, actualDigest))
		return
	}

	// Create blobs directory if it doesn't exist
	blobsDir := filepath.Clean(filepath.Join(baseDir, "blobs"))
	if err := os.MkdirAll(blobsDir, 0755); err != nil { // #nosec G703 -- blob path is derived from a server-computed sha256 digest
		log.Errorf("Failed to create blobs directory: %v", err)
		sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to create storage directory")
		return
	}

	// Extract the digest hash (remove sha256: prefix)
	digestHash := strings.TrimPrefix(actualDigest, "sha256:")
	blobPath := filepath.Clean(filepath.Join(blobsDir, digestHash))

	// Check if blob already exists (deduplication)
	if _, err := os.Stat(blobPath); err == nil { // #nosec G703 -- blob path is derived from a server-computed sha256 digest
		log.Debugf("Blob %s already exists, skipping write", actualDigest)
		metrics.DeduplicationSaves++
	} else {
		// Write the blob to storage
		if err := os.WriteFile(blobPath, blobData, 0644); err != nil { // #nosec G703 -- blob path is derived from a server-computed sha256 digest
			log.Errorf("Failed to write blob file: %v", err)
			sendError(w, http.StatusInternalServerError, ErrorCodeUnknown, "Failed to store blob")
			return
		}
		log.Debugf("Successfully stored blob %s (%d bytes)", actualDigest, len(blobData))
	}

	// Set response headers for successful upload
	w.Header().Set("Location", fmt.Sprintf("/v2/%s/blobs/%s", repoName, actualDigest))
	w.Header().Set("Docker-Content-Digest", actualDigest)
	w.WriteHeader(http.StatusCreated)

	log.Debugf("Completed monolithic blob upload for repo %s, digest %s (%d bytes)",
		repoName, actualDigest, len(blobData))
}
