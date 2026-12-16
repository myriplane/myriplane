// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package config

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/cbroglie/mustache"
	"github.com/myriplane/config/conftools"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/plugin"
	baseprovider "github.com/myriplane/pkg/server/authware/provider/base"
	"github.com/myriplane/pkg/utils"
	"go.izuma.io/conftagz"
	"gopkg.in/yaml.v3"
)

// Version can be set via build flags, etc.
var Version string

type EtcdConfig struct {
	// Endpoints is a list of URLs for the etcd endpoints.
	Endpoints   []string `yaml:"endpoints"`
	TLSCert     string   `yaml:"tls_cert"`
	TLSKey      string   `yaml:"tls_key"`
	TLSCA       string   `yaml:"tls_ca"`
	Namespace   string   `yaml:"namespace" default:"myriplane" env:"MYRIPLANE_ETCD_NAMESPACE"`
	DialTimeout int      `yaml:"dial_timeout" default:"5" env:"MYRIPLANE_ETCD_DIAL_TIMEOUT" cflag:"etcd-dial-timeout" usage:"Dial timeout for etcd" cobra:"root,persistent"`
	// IPv6 configuration for etcd
	IPv6Endpoints []string `yaml:"ipv6_endpoints" env:"MYRIPLANE_ETCD_IPV6_ENDPOINTS" usage:"List of IPv6 URLs for etcd endpoints"`
	PreferIPv6    bool     `yaml:"prefer_ipv6" env:"MYRIPLANE_ETCD_PREFER_IPV6" cflag:"etcd-prefer-ipv6" usage:"Prefer IPv6 endpoints over IPv4 for etcd" cobra:"root,persistent"`
}

type ConfigFiles struct {
	ConfPath string `env:"MYRIPLANE_CONF_PATH" cflag:"conf,c" default:"/etc/myriplane/config.yaml" usage:"Path to the configuration file." cobra:"root,persistent"`
}

type GrpcConfig struct {
	Timeout int    `env:"MYRIPLANE_GRPC_TIMEOUT" cflag:"grpc-timeout" default:"10" usage:"Timeout for gRPC requests in seconds" cobra:"root,persistent"`
	TLSCert string `yaml:"tls_cert"`
	TLSKey  string `yaml:"tls_key"`
	CA      string `yaml:"tls_ca"`
	// Internal API mTLS configuration
	InternalCA    string `yaml:"internal_ca" env:"MYRIPLANE_GRPC_INTERNAL_CA" cflag:"grpc-internal-ca" usage:"CA certificate file for validating internal service client certificates" cobra:"root,persistent"`
	InternalCAKey string `yaml:"internal_ca_key" env:"MYRIPLANE_GRPC_INTERNAL_CA_KEY" cflag:"grpc-internal-ca-key" usage:"Private key for the internal CA certificate" cobra:"root,persistent"`
}

type AgentDefaults struct {
	MyriplaneEndpoint string `yaml:"myriplane_endpoint" default:"" cflag:"agent-myriplane-endpoint" usage:"Endpoint for the myriplane server (agent)" cobra:"root,persistent"`
	LogLevel          string `yaml:"log_level" default:"info" cflag:"agent-log-level" usage:"Log level for myriagent or numeric verbosity (1,2)" cobra:"root,persistent"`
	StatusInterval    int    `yaml:"status_interval" default:"60" cflag:"agent-status-interval" usage:"Status interval for myriagent in seconds" cobra:"root,persistent"`
}

// FederationConfig configures the federation subsystem for multi-instance deployments.
type FederationConfig struct {
	// Enabled turns on federation support
	Enabled bool `yaml:"enabled" env:"MYRIPLANE_FEDERATION_ENABLED" cflag:"federation-enabled" usage:"Enable federation support for multi-instance deployments" cobra:"root,persistent"`

	// FederationID is a unique identifier for this federation cluster
	FederationID string `yaml:"federation_id" env:"MYRIPLANE_FEDERATION_ID" cflag:"federation-id" usage:"Unique identifier for this federation" cobra:"root,persistent"`

	// MemberName is a human-readable name for this member
	MemberName string `yaml:"member_name" env:"MYRIPLANE_FEDERATION_MEMBER_NAME" cflag:"federation-member-name" usage:"Human-readable name for this federation member" cobra:"root,persistent"`

	// Region is the geographic region of this member
	Region string `yaml:"region" env:"MYRIPLANE_FEDERATION_REGION" cflag:"federation-region" usage:"Geographic region of this federation member" cobra:"root,persistent"`

	// BootstrapEndpoints are HTTPS endpoints of existing federation members to join
	// Note: []string types cannot have cflag - use YAML config or env var (comma-separated)
	BootstrapEndpoints []string `yaml:"bootstrap_endpoints" env:"MYRIPLANE_FEDERATION_BOOTSTRAP" usage:"HTTPS endpoints of existing federation members to join"`

	// GossipIntervalMs is how often to run gossip synchronization (default: 1000ms)
	GossipIntervalMs int64 `yaml:"gossip_interval_ms" env:"MYRIPLANE_FEDERATION_GOSSIP_INTERVAL" default:"1000" usage:"Gossip synchronization interval in milliseconds"`

	// MaxGossipPeers is the maximum number of peers to contact per gossip round (default: 3)
	MaxGossipPeers int `yaml:"max_gossip_peers" env:"MYRIPLANE_FEDERATION_MAX_GOSSIP_PEERS" default:"3" usage:"Maximum peers to contact per gossip round"`

	// AntiEntropyIntervalMs is how often to run full anti-entropy sync (default: 3600000 = 1 hour)
	AntiEntropyIntervalMs int64 `yaml:"anti_entropy_interval_ms" env:"MYRIPLANE_FEDERATION_ANTI_ENTROPY_INTERVAL" default:"3600000" usage:"Anti-entropy full sync interval in milliseconds"`

	// RaftDataDir is the directory for Raft log and snapshot storage
	RaftDataDir string `yaml:"raft_data_dir" env:"MYRIPLANE_FEDERATION_RAFT_DIR" cflag:"federation-raft-dir" default:"{{this}}/raft-data" usage:"Directory for Raft log and snapshot storage" cobra:"root,persistent"`

	// TombstoneRetentionHours is how long to keep tombstones for deleted objects (default: 168 = 7 days)
	TombstoneRetentionHours int64 `yaml:"tombstone_retention_hours" env:"MYRIPLANE_FEDERATION_TOMBSTONE_RETENTION" default:"168" usage:"Hours to retain tombstones for deleted objects"`
	// Note: []string types cannot have cobra flags - use YAML config or env var (comma-separated)
	GRPCEndpoints []string `yaml:"grpc_endpoints" env:"MYRIPLANE_FEDERATION_GRPC_ENDPOINTS" usage:"gRPC API endpoints this member exposes"`
	// Note: []string types cannot have cobra flags - use YAML config or env var (comma-separated)
	GossipEndpoints []string `yaml:"gossip_endpoints" env:"MYRIPLANE_FEDERATION_GOSSIP_ENDPOINTS" usage:"HTTPS gossip endpoints this member exposes"`
}

// StaticHostConfig configures static file serving for a single hostname
type StaticHostConfig struct {
	Server            string              `yaml:"server"`               // Hostname to match
	Root              string              `yaml:"root"`                 // Filesystem path to serve
	SPA               bool                `yaml:"spa"`                  // Serve index.html for missing paths
	TLSCert           string              `yaml:"tls_cert"`             // Optional per-host certificate
	TLSKey            string              `yaml:"tls_key"`              // Optional per-host key
	LogAccess         bool                `yaml:"log_access"`           // Log access to static files
	LogAccessLogLevel string              `yaml:"log_access_log_level"` // Log level: debug, trace, log, info
	MimeOverrides     []map[string]string `yaml:"mime_overrides"`       // Custom MIME type overrides
}

type Config struct {
	// the hash used to encrypt the password for the root user
	RootUserHash string     `yaml:"root_user_hash" cflag:"root-user-hash" test:"~.{6,}" usage:"Root user hash for the system." cobra:"init"`
	RedirectURI  string     `yaml:"redirect_uri" env:"MYRIPLANE_REDIRECT_URI" cflag:"redirect-uri" default:"http://127.0.0.1:5555/callback" usage:"Callback URL for OAuth2 responses." cobra:"root,persistent"`
	ClientID     string     `yaml:"client_id" env:"MYRIPLANE_CLIENT_ID" cflag:"client-id" default:"example-app" usage:"OAuth2 client ID of this application." cobra:"root,persistent"`
	ClientSecret string     `yaml:"client_secret" env:"MYRIPLANE_CLIENT_SECRET" cflag:"client-secret" default:"ZXhhbXBsZS1hcHAtc2VjcmV0" usage:"OAuth2 client secret of this application." cobra:"root,persistent"`
	IssuerURL    string     `yaml:"issuer_url" env:"MYRIPLANE_ISSUER_URL" cflag:"issuer" default:"http://127.0.0.1:5556/dex" usage:"URL of the OpenID Connect issuer." cobra:"root,persistent"`
	ListenAddr   string     `yaml:"listen" env:"MYRIPLANE_LISTEN" cflag:"listen,l" usage:"HTTP(S) address to listen at." cobra:"root,persistent"`
	TLSCert      string     `yaml:"tls_cert" env:"MYRIPLANE_TLS_CERT" cflag:"tls-cert" default:"" usage:"X509 cert file to present when serving HTTPS." cobra:"root,persistent"`
	TLSKey       string     `yaml:"tls_key" env:"MYRIPLANE_TLS_KEY" cflag:"tls-key" default:"" usage:"Private key for the HTTPS cert." cobra:"root,persistent"`
	IssuerRootCA string     `yaml:"issuer_root_ca" env:"MYRIPLANE_ISSUER_ROOT_CA" cflag:"issuer-root-ca" default:"" usage:"Root certificate authorities for the issuer (commas separated if multiple). Defaults to host certs." cobra:"root,persistent"`
	Debug        bool       `yaml:"debug" env:"MYRIPLANE_DEBUG" cflag:"debug,d" usage:"Print debug output. Noisy. Will also set log output to debug automatically." cobra:"root,persistent"`
	Verbose      int        `yaml:"verbose" env:"MYRIPLANE_VERBOSE1" cflag:"verbose,v" usage:"Print all request and responses from the OpenID Connect issuer." cobra:"root,persistent"`
	LogLevel     string     `yaml:"log_level" env:"MYRIPLANE_LOG_LEVEL" cflag:"log-level" default:"info" usage:"Log level" cobra:"root,persistent"`
	LogTags      string     `yaml:"log_tags" env:"MYRIPLANE_LOG_TAGS" cflag:"log-tags" default:"" usage:"Comma separated list of tags to enable for logging. Setting tags wil disable all other logs. See show-log-tags for available tags." cobra:"root,persistent"`
	NoLogTags    string     `yaml:"no_log_tags" env:"MYRIPLANE_NO_LOG_TAGS" cflag:"no-log-tags" default:"" usage:"Comma separated list of tags to disable for logging. See show-log-tags for available tags." cobra:"root,persistent"`
	Hostname     string     `yaml:"hostname" env:"MYRIPLANE_HOSTNAME" cflag:"hostname" usage:"Allows for overriding the hostname of the server. Defaults to the hostname of the machine." cobra:"root,persistent"`
	MyriID       string     `yaml:"myri_id"` // an id used to identify the myriplane instance (and common across a ReplicaSet of myriplane). Should match the internal CN used for the internal CA certificate for internal gRPC mTLS APIs, amongst other things. Typically generated during `myriplane init`. Can be retrieved from the internal CA with `openssl x509 -in internal-ca.crt -noout -subject`
	Etcd         EtcdConfig `yaml:"etcd"`
	Grpc         GrpcConfig `yaml:"grpc"`
	Timeout      int        `env:"MYRIPLANE_TIMEOUT" cflag:"timeout,t" default:"10" usage:"Timeout for outbound requests in seconds" cobra:"root,persistent"`
	// tunable parameters for the server. See pkg/apitunables
	Tune yaml.Node `yaml:"tune" conf:"skip"`
	// IPv6 configuration options
	IPv6Enabled     bool   `yaml:"ipv6_enabled" env:"MYRIPLANE_IPV6_ENABLED" cflag:"ipv6-enabled" usage:"Enable IPv6 support alongside IPv4." cobra:"root,persistent"`
	PreferIPv6      bool   `yaml:"prefer_ipv6" env:"MYRIPLANE_PREFER_IPV6" cflag:"prefer-ipv6" usage:"Prefer IPv6 over IPv4 in dual-stack environments." cobra:"root,persistent"`
	IPv6RedirectURI string `yaml:"ipv6_redirect_uri" env:"MYRIPLANE_IPV6_REDIRECT_URI" cflag:"ipv6-redirect-uri" default:"http://[::1]:5555/callback" usage:"IPv6 callback URL for OAuth2 responses." cobra:"root,persistent"`
	IPv6IssuerURL   string `yaml:"ipv6_issuer_url" env:"MYRIPLANE_IPV6_ISSUER_URL" cflag:"ipv6-issuer" default:"http://[::1]:5556/dex" usage:"IPv6 URL of the OpenID Connect issuer." cobra:"root,persistent"`
	// hooks can be placed in the main config or in a separate file
	// if in separate file the layout is {config_dir}/hooks/{hook_type}/{any name}.yaml
	Hooks *HookConfig `yaml:"hooks"`
	// changes the default location where we look for the hook config files
	HooksPath     string `yaml:"hooks_path" env:"MYRIPLANE_HOOKS_PATH" cflag:"hooks-path" default:"{{this}}/hooks" usage:"Path to the hooks directory." cobra:"root,persistent"`
	UserHooksPath string `yaml:"user_hooks_path" env:"MYRIPLANE_USER_HOOKS_PATH" cflag:"user-hooks-path" default:"{{this}}/user_hooks" usage:"Path to the user hooks directory." cobra:"root,persistent"`
	// if true, then built-in default hooks will not be run on new clusters
	// to setup multitenancy (virtual clusters)
	NoDefaultMultitenancyHooksOnNewCluster bool `yaml:"no_default_multitenancy_hooks_on_new_cluster"`
	// this is a path to a YAML file, and 'all in one' mulitpart YAML document file, which would
	// override the built in multitenancy / virtualcluster deployment YAML
	// NOT USED
	// MultitenancyYAMLOverridePath string `yaml:"multitenancy_yaml_override_path"`
	// If true, the debug version of the multitenancy / virtualcluster deployment YAML will be used
	// UNLESS the override path is set
	UseDebugMultitenancy bool `yaml:"use_debug_multitenancy"`
	// a list of authentication providers
	// need conftagz to skip this section or conftagz will hang
	AuthProviders []*baseprovider.AuthProviderConfig `yaml:"auth_providers" conf:"skip"`
	Agent         AgentDefaults                      `yaml:"agent"`
	// Federation configuration for multi-instance deployments
	Federation FederationConfig `yaml:"federation"`
	// THe folder where container images / blobs are stored
	RegistryData string `yaml:"registry_data" env:"MYRIPLANE_REGISTRY_DATA" cflag:"registry-data" default:"{{this}}/registry-data" usage:"Path to the container registry data directory." cobra:"root,persistent"`
	// The hostname(s) used to access the container registry. Multiple hostnames can be specified separated by commas.
	RegistryHostname    string                     `yaml:"registry_hostname" env:"MYRIPLANE_REGISTRY_HOSTNAME" cflag:"registry-hostname" default:"myrireg.local" usage:"Hostname of the container registry." cobra:"root,persistent"`
	RegistryAdvertiseIP string                     `yaml:"registry_advertise_ip" env:"MYRIPLANE_REGISTRY_ADVERTISE_IP" cflag:"registry-advertise-ip" default:"" usage:"IP address nodes should use to reach the registry. If empty, derived from Hostname/ListenAddr." cobra:"root,persistent"`
	RegistryCA          string                     `yaml:"registry_ca" env:"MYRIPLANE_REGISTRY_CA" cflag:"registry-ca" default:"" usage:"Path to CA certificate PEM file for the registry TLS cert. If empty, extracted from tls_cert chain or mkcert root CA." cobra:"root,persistent"`
	Plugins             *plugin.GlobalPluginConfig `yaml:"plugins"`
	// Static file serving configuration
	Static []*StaticHostConfig `yaml:"static" conf:"skip"`
}

type ServerRunOpts struct {
	HashFromStdin bool `cflag:"hash-from-stdin,i" usage:"Read the root user hash from stdin" cobra:"init"`
	Overwrite     bool `cflag:"overwrite" usage:"Overwrite existing config files & certs" cobra:"init"`
	DeleteJWTKeys bool `cflag:"delete-jwt-keys" usage:"Delete all JWT keys from the storage system" cobra:"run"`
}

func ValidTimeDuration(val any, fieldname string) bool {
	_, err := time.ParseDuration(val.(string))
	return err == nil
}

func init() {
	conftagz.RegisterTestFunc("validtimeduration", ValidTimeDuration)
	conftools.SetVersion(Version)
}

// const templateConfigMyriplane = `
// redirect_uri: http://loginmyriplane:5555/callback
// #client_id:
// #client_secret:
// issuer_url:  http://dex:5556
// #listen: :8080
// tls_cert: "{{this}}/myri-dev-etc/loginmyriplane+1.pem"
// tls_key: "{{this}}/myri-dev-etc/loginmyriplane+1-key.pem"
// issuer_root_ca:
// log_level: debug
// client_id: myriplane-dex
// client_secret: ZXhhbXBsZS1hcHAtc2VjcmV0
// etcd:
//
//	endpoints:
//	  - https://etcd0:2379
//	  - https://etcd1:2379
//	  - https://etcd2:2379
//	tls_cert: "{{this}}/etcd-dev-etc/client.crt"
//	tls_key: "{{this}}/etcd-dev-etc/client.key"
//	tls_ca: "{{this}}/etcd-dev-etc/ca.crt"
//	namespace: myriplane/
//
// `
const templateConfigMyriplane = `
redirect_uri: http://loginmyriplane:5555/callback
issuer_url:  http://dex:5556
root_user_hash: {{root_user_hash}}
#listen: :8080
#tls_cert: "path/to/tls-cert.pem"
#tls_key: "path/to/tls-key.pem"
issuer_root_ca:
log_level: debug
client_id: myriplane-dex
client_secret: {{client_secret_dex}}
myri_id: {{myri_id}}
etcd:
  endpoints:
    - https://etcd0:2379
    - https://etcd1:2379
    - https://etcd2:2379
  tls_cert: "{{this}}/etcd-dev-etc/client.crt"
  tls_key: "{{this}}/etcd-dev-etc/client.key"
  tls_ca: "{{this}}/etcd-dev-etc/ca.crt"
  namespace: myriplane/
grpc:
  internal_ca: "{{this}}/internal-ca.crt"
  internal_ca_key: "{{this}}/internal-ca.key"
auth_providers:
  - name: myriplane
    provider: myriplane
    config: {}
`

func GenerateMyriplaneInitConfig(hash string, configPath string, overwrite bool) (ret string, err error) {
	_, err = mustache.ParseStringRaw(templateConfigMyriplane, true)
	if err != nil {
		logconfig.Errorf("Error parsing template: %v", err)
	}
	dexsecret, err := utils.GenerateBase64RandomStringNoPadding(32)
	if err != nil {
		logconfig.Errorf("Error generating random secret for dex: %v", err)
	}
	//Myriplane unique id
	myriplaneUniqueId, err := utils.GenerateBase64RandomStringNoPadding(32)
	if err != nil {
		logconfig.Errorf("Error generating random secret for dex: %v", err)
	}
	// Generate Internal CA certificate
	err = generateInternalCA(configPath, GenerateInternalMyrplaneCN(myriplaneUniqueId), overwrite)
	if err != nil {
		logconfig.Errorf("Error generating internal CA certificate: %v", err)
		return
	}

	ret, err = mustache.Render(templateConfigMyriplane, map[string]string{
		"root_user_hash":    hash,
		"this":              "{{this}}",
		"client_secret_dex": dexsecret,
		"myri_id":           myriplaneUniqueId,
	})

	if err != nil {
		logconfig.Errorf("Error generating example config: %v", err)
	}
	return
}

func GenerateInternalMyrplaneCN(id string) string {
	return fmt.Sprintf("myriplane-%s", id)
}

// generateInternalCA creates a CA certificate for internal gRPC mTLS authentication
func generateInternalCA(configPath string, cn string, overwrite bool) error {
	configDir := path.Dir(configPath)
	caPath := path.Join(configDir, "internal-ca.crt")
	keyPath := path.Join(configDir, "internal-ca.key")

	// check if the CA certificate already exists
	if _, err := os.Stat(caPath); err == nil && !overwrite {
		logconfig.Errorf("CA certificate already exists at %s", caPath)
		return fmt.Errorf("CA certificate already exists at %s", caPath)
	}

	// check if the CA private key already exists
	if _, err := os.Stat(keyPath); err == nil && !overwrite {
		logconfig.Errorf("CA private key already exists at %s", keyPath)
		return fmt.Errorf("CA private key already exists at %s", keyPath)
	}

	// Ensure the directory exists
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	// Generate CA private key
	caKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return fmt.Errorf("failed to generate CA private key: %w", err)
	}

	// Create CA certificate template
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			Organization:  []string{"Myriplane"},
			Country:       []string{"US"},
			Province:      []string{""},
			Locality:      []string{""},
			StreetAddress: []string{""},
			PostalCode:    []string{""},
			CommonName:    cn,
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour), // 10 years
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	// Create the CA certificate
	caCertDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return fmt.Errorf("failed to create CA certificate: %w", err)
	}

	// Save the CA certificate
	certOut, err := os.Create(caPath)
	if err != nil {
		return fmt.Errorf("failed to create CA certificate file: %w", err)
	}
	defer func() { _ = certOut.Close() }()

	if err := pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: caCertDER}); err != nil {
		return fmt.Errorf("failed to encode CA certificate: %w", err)
	}

	// Save the CA private key
	keyOut, err := os.Create(keyPath)
	if err != nil {
		return fmt.Errorf("failed to create CA private key file: %w", err)
	}
	defer func() { _ = keyOut.Close() }()

	keyBytes := x509.MarshalPKCS1PrivateKey(caKey)
	if err := pem.Encode(keyOut, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: keyBytes}); err != nil {
		return fmt.Errorf("failed to encode CA private key: %w", err)
	}

	// Set appropriate file permissions
	if err := os.Chmod(caPath, 0644); err != nil {
		return fmt.Errorf("failed to set CA certificate permissions: %w", err)
	}
	if err := os.Chmod(keyPath, 0600); err != nil {
		return fmt.Errorf("failed to set CA private key permissions: %w", err)
	}

	return nil
}

// GenerateInternalServerCert creates a server certificate with myri_id as CN, signed by internal CA
func GenerateInternalServerCert(myriID, internalCAPath, internalCAKeyPath string) (certPEM, keyPEM string, err error) {
	// Load internal CA certificate and key
	caCertPEM, err := os.ReadFile(internalCAPath)
	if err != nil {
		err = fmt.Errorf("failed to read internal CA certificate: %w", err)
		return
	}

	caCertBlock, _ := pem.Decode(caCertPEM)
	if caCertBlock == nil {
		err = fmt.Errorf("failed to decode internal CA certificate")
		return
	}

	caCert, err := x509.ParseCertificate(caCertBlock.Bytes)
	if err != nil {
		err = fmt.Errorf("failed to parse internal CA certificate: %w", err)
		return
	}

	caKeyPEM, err := os.ReadFile(internalCAKeyPath)
	if err != nil {
		err = fmt.Errorf("failed to read internal CA key: %w", err)
		return
	}

	caKeyBlock, _ := pem.Decode(caKeyPEM)
	if caKeyBlock == nil {
		err = fmt.Errorf("failed to decode internal CA key")
		return
	}

	caKey, err := x509.ParsePKCS1PrivateKey(caKeyBlock.Bytes)
	if err != nil {
		err = fmt.Errorf("failed to parse internal CA key: %w", err)
		return
	}

	// Generate server private key
	serverKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		err = fmt.Errorf("failed to generate server private key: %w", err)
		return
	}

	// Create server certificate template with myri_id as CN and SAN
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().Unix()),
		Subject: pkix.Name{
			Organization: []string{"Myriplane"},
			Country:      []string{"US"},
			CommonName:   myriID, // Use myri_id as the CN for internal mTLS
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour), // 1 year
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		// Add myri_id to Subject Alternative Names as well
		DNSNames: []string{myriID},
	}

	// Create the certificate signed by internal CA
	serverCertDER, err := x509.CreateCertificate(rand.Reader, template, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		err = fmt.Errorf("failed to create server certificate: %w", err)
		return
	}

	// Encode certificate to PEM
	certPEMBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverCertDER})
	if certPEMBytes == nil {
		err = fmt.Errorf("failed to encode certificate to PEM")
		return
	}
	certPEM = string(certPEMBytes)

	// Encode private key to PEM
	serverKeyBytes := x509.MarshalPKCS1PrivateKey(serverKey)
	keyPEMBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: serverKeyBytes})
	if keyPEMBytes == nil {
		err = fmt.Errorf("failed to encode private key to PEM")
		return
	}
	keyPEM = string(keyPEMBytes)

	return
}

func readYAMLAndSubst(fpath string, cfg interface{}, submap map[string]string, strict bool) error {
	// Read the YAML file using os.ReadFile which is the recommended way since ioutil.ReadFile is deprecated
	data, err := os.ReadFile(fpath)
	if err != nil {
		return err
	}

	if submap == nil {
		submap = map[string]string{}
	}

	submap["this"] = path.Dir(fpath)

	err = conftools.ParseYAMLAndSubstByNode([]byte(data), cfg, submap, strict)

	// substed, err := SubstConfVars(string(data), map[string]string{
	// 	"this": path.Dir(fpath),
	// })

	if err != nil {
		return fmt.Errorf("error parsing or substituing YAML: %w", err)
	}

	// decoder := yaml.NewDecoder(bytes.NewReader([]byte(substed)))

	// // Unmarshal the YAML into the config struct
	// if strict {
	// 	decoder.KnownFields(true) // Enable strict field checking
	// 	//		err = yaml.UnmarshalStrict([]byte(substed), cfg)
	// }
	// //  else {
	// // 	err = yaml.Unmarshal([]byte(substed), cfg)
	// // }
	// err = decoder.Decode(cfg)
	// if err != nil {
	// 	return err // Return error if unmarshaling fails
	// }

	return nil
}

var globalConfig *Config
var globalServerRunOpts *ServerRunOpts
var serverRunOptsProcessed bool
var globalConfigFiles *ConfigFiles
var serverConfigFilesProcessed bool
var globalConfigReadPath string

// is strict is true then YAML uses UnmarshalStrict
func ReadConfig(fpath string, strict bool) (*Config, error) {
	if globalConfig == nil {
		return nil, fmt.Errorf("was config.PreProcess called?")
	}

	submap := map[string]string{}
	// Read the YAML file into cfg
	err := readYAMLAndSubst(fpath, globalConfig, submap, strict)
	if err != nil {
		return nil, fmt.Errorf("error reading config at %s: %+v", fpath, err) // Return error if reading or unmarshaling fails
	}
	globalConfigReadPath = fpath
	err = conftagz.Process(nil, globalConfig)
	if err != nil {
		return nil, fmt.Errorf("error processing config at %s: %+v", fpath, err) // Return error if reading or unmarshaling fails
	}

	err = conftools.SubstConfVarsForStrings(globalConfig, submap)
	if err != nil {
		return nil, fmt.Errorf("error processing config (substituting strings): %+v", err) // Return error if reat %s: %+v", fpath, err) // Return error if reading or unmarshaling fails
	}

	err = tunables.SetupTunables(globalConfig.Tune)
	if err != nil {
		return nil, fmt.Errorf("error processing tunables: %w", err)
	}

	tunables.SetMyriagentRegistryName(globalConfig.RegistryHostname)

	if globalConfig.Plugins != nil {
		if err := globalConfig.Plugins.ValidateConfigs(); err != nil {
			return nil, fmt.Errorf("error processing plugins: %w", err)
		}
		plugin.InitCoordinator(globalConfig.Plugins)
	}
	if globalConfig.HooksPath != "skip" {
		hookconfig, err := LoadHooksFromFolderLayout(globalConfig.HooksPath, globalConfig.Hooks)
		if err != nil {
			return nil, fmt.Errorf("error loading hooks from folder %s: %w", globalConfig.HooksPath, err)
		} else {
			globalConfig.Hooks = hookconfig
		}
	}
	// Also load from UserHooksPath if it exists and is not "skip"
	if globalConfig.UserHooksPath != "" && globalConfig.UserHooksPath != "skip" {
		if _, err := os.Stat(globalConfig.UserHooksPath); err == nil {
			logconfig.Debugf("Loading user hooks from %s", globalConfig.UserHooksPath)
			hookconfig, err := LoadHooksFromFolderLayout(globalConfig.UserHooksPath, globalConfig.Hooks)
			if err != nil {
				return nil, fmt.Errorf("error loading user hooks from folder %s: %w", globalConfig.UserHooksPath, err)
			} else {
				globalConfig.Hooks = hookconfig
			}
		} else {
			logconfig.Debugf("UserHooksPath %s does not exist, skipping", globalConfig.UserHooksPath)
		}
	}
	// Display hook counts if debug is enabled
	if globalConfig.Debug && globalConfig.Hooks != nil {
		logconfig.Infof("Loaded %d on_new_vc hooks", len(globalConfig.Hooks.OnNewVC))
		logconfig.Debugf("    Ids: %s", stringifyIdsOfHooks(globalConfig.Hooks.OnNewVC))
		logconfig.Infof("Loaded %d on_new_tenant hooks", len(globalConfig.Hooks.OnNewTenant))
		logconfig.Debugf("    Ids: %s", stringifyIdsOfHooks(globalConfig.Hooks.OnNewTenant))
		logconfig.Infof("Loaded %d on_new_cluster hooks", len(globalConfig.Hooks.OnNewCluster))
		logconfig.Debugf("    Ids: %s", stringifyIdsOfHooks(globalConfig.Hooks.OnNewCluster))
		logconfig.Infof("Loaded %d pre_import_cluster hooks", len(globalConfig.Hooks.PreImportCluster))
		logconfig.Debugf("    Ids: %s", stringifyIdsOfHooks(globalConfig.Hooks.PreImportCluster))
	}
	if len(globalConfig.Hostname) == 0 {
		globalConfig.Hostname, err = os.Hostname()
		if err != nil {
			logconfig.Errorf("Error getting hostname: %v -> Using 'myriplane' as fallback.", err)
			globalConfig.Hostname = "myriplane"
		}
	}
	return globalConfig, nil // Return the config struct and nil error if successful
}

func GetReadConfigPath() string {
	return globalConfigReadPath
}

// normally ReadConfig is called - call this only if you don't have a config file to read
func ProcessConfig() (err error) {
	err = conftagz.Process(nil, globalConfig)
	return
}

func GetConfig() *Config {
	return globalConfig // Return the global config struct
}

// should be called before parsing flags
func PreProcess() (err error) {
	globalConfig = &Config{} // Initialize the config struct
	err = conftagz.PreProcessCobraFlags(globalConfig, nil)
	return
}

// GetRegistryHookVars returns registry bootstrap variables for hooks that need to
// configure node-level access to the embedded registry.
//
// - regName: first hostname from RegistryHostname (e.g. "myrireg.local")
// - regIP:   RegistryAdvertiseIP if set; otherwise derived from Hostname/ListenAddr
// - caCertPEM: PEM string for the CA that should be trusted for the registry TLS cert
//
// CA resolution order:
// 1) If RegistryCA is set, read that file.
// 2) Else, try to extract a CA cert from the TLSCert PEM chain (last cert if multiple).
// 3) Else, attempt to read mkcert's default CAROOT at ~/.local/share/mkcert/rootCA.pem.
func GetRegistryHookVars() (regName, regIP, caCertPEM string, err error) {
	conf := GetConfig()
	if conf == nil {
		err = fmt.Errorf("config not loaded")
		return
	}

	// REG_NAME: first hostname from RegistryHostname
	regName = utils.GetFirstInCommaDelimitedString(conf.RegistryHostname)

	// REG_IP: explicit override, or first non-loopback IP from network interfaces.
	// Must be a routable numeric IP — it goes into /etc/hosts on remote nodes.
	if conf.RegistryAdvertiseIP != "" {
		regIP = conf.RegistryAdvertiseIP
	} else {
		// If ListenAddr binds to a specific IP (not just ":port"), use that.
		endpoint := conf.ListenAddr
		if endpoint != "" && !strings.HasPrefix(endpoint, ":") {
			if idx := strings.Index(endpoint, ":"); idx != -1 {
				candidate := endpoint[:idx]
				if net.ParseIP(candidate) != nil && !net.ParseIP(candidate).IsLoopback() {
					regIP = candidate
				}
			}
		}
		// Otherwise, pick the first non-loopback unicast IP from interfaces.
		if regIP == "" {
			ifAddrs, ifErr := net.InterfaceAddrs()
			if ifErr == nil {
				for _, a := range ifAddrs {
					var ip net.IP
					switch v := a.(type) {
					case *net.IPNet:
						ip = v.IP
					case *net.IPAddr:
						ip = v.IP
					}
					if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
						continue
					}
					if ip4 := ip.To4(); ip4 != nil {
						regIP = ip4.String()
						break
					}
				}
			}
			if regIP == "" {
				log.Warnf("REG_IP: could not determine a routable IP; set registry_advertise_ip in config")
			}
		}
	}

	// CA_CERT resolution order:
	// 1) Explicit RegistryCA config path
	// 2) TLSCert chain — only if it contains >1 cert (last cert = CA)
	// 3) mkcert CAROOT — check $CAROOT env, then ~user~/.local/share/mkcert/
	if conf.RegistryCA != "" {
		data, readErr := os.ReadFile(conf.RegistryCA)
		if readErr != nil {
			err = fmt.Errorf("failed to read registry CA from %s: %w", conf.RegistryCA, readErr)
			return
		}
		caCertPEM = string(data)
		return
	}

	if conf.TLSCert != "" {
		data, readErr := os.ReadFile(conf.TLSCert)
		if readErr == nil {
			var blocks []*pem.Block
			rest := data
			for {
				var block *pem.Block
				block, rest = pem.Decode(rest)
				if block == nil {
					break
				}
				if block.Type == "CERTIFICATE" {
					blocks = append(blocks, block)
				}
			}
			// Only use the last cert if the file is a chain (leaf + CA).
			// A single-cert file is just the leaf — not the CA.
			if len(blocks) > 1 {
				caCertPEM = string(pem.EncodeToMemory(blocks[len(blocks)-1]))
				return
			}
		}
	}

	// mkcert: honour $CAROOT env if set (works regardless of which user runs the process)
	if caroot := os.Getenv("CAROOT"); caroot != "" {
		mkcertPath := filepath.Clean(path.Join(caroot, "rootCA.pem"))
		if data, readErr := os.ReadFile(mkcertPath); readErr == nil { // #nosec G703 -- path comes from operator-provided configuration
			caCertPEM = string(data)
			return
		}
	}
	// mkcert default path under the running user's home
	homeDir, homeErr := os.UserHomeDir()
	if homeErr == nil {
		mkcertPath := filepath.Clean(path.Join(homeDir, ".local", "share", "mkcert", "rootCA.pem"))
		if data, readErr := os.ReadFile(mkcertPath); readErr == nil {
			caCertPEM = string(data)
			return
		}
	}

	log.Warnf("CA_CERT: could not resolve a CA certificate; set registry_ca in config")
	return
}

func GetServerRunOpts() (*ServerRunOpts, error) {
	if !serverRunOptsProcessed {
		err := conftagz.Process(nil, globalServerRunOpts)
		if err != nil {
			return nil, fmt.Errorf("error processing server run options: %+v", err) // Return error if reading or unmarshaling fails
		}
		serverRunOptsProcessed = true
	}
	return globalServerRunOpts, nil
}

// should be called before parsing flags
func PreProcessServerRunOpts() (err error) {
	globalServerRunOpts = &ServerRunOpts{} // Initialize the config struct
	err = conftagz.PreProcessCobraFlags(globalServerRunOpts, nil)
	return
}

func PreProcessConfigFiles() (err error) {
	globalConfigFiles = &ConfigFiles{} // Initialize the config struct
	err = conftagz.PreProcessCobraFlags(globalConfigFiles, nil)
	return
}

func GetConfigFiles() (*ConfigFiles, error) {
	if !serverConfigFilesProcessed {
		err := conftagz.Process(nil, globalConfigFiles)
		if err != nil {
			return nil, fmt.Errorf("error processing server run options: %+v", err) // Return error if reading or unmarshaling fails
		}
		serverConfigFilesProcessed = true
	}
	return globalConfigFiles, nil
}

func (e *EtcdConfig) GetEndpoints() []string {
	// If IPv6 is preferred and IPv6 endpoints are available, use those first
	if e.PreferIPv6 && len(e.IPv6Endpoints) > 0 {
		// Return IPv6 endpoints first, then IPv4 endpoints
		endpoints := make([]string, 0, len(e.IPv6Endpoints)+len(e.Endpoints))
		endpoints = append(endpoints, e.IPv6Endpoints...)
		endpoints = append(endpoints, e.Endpoints...)
		return endpoints
	}

	// Default: return IPv4 endpoints first, then IPv6 endpoints
	endpoints := make([]string, 0, len(e.Endpoints)+len(e.IPv6Endpoints))
	endpoints = append(endpoints, e.Endpoints...)
	endpoints = append(endpoints, e.IPv6Endpoints...)
	return endpoints
}

// GetIPv4Endpoints returns only IPv4 endpoints
func (e *EtcdConfig) GetIPv4Endpoints() []string {
	return e.Endpoints
}

// GetIPv6Endpoints returns only IPv6 endpoints
func (e *EtcdConfig) GetIPv6Endpoints() []string {
	return e.IPv6Endpoints
}

// GetDualStackEndpoints returns both IPv4 and IPv6 endpoints
func (e *EtcdConfig) GetDualStackEndpoints() []string {
	return e.GetEndpoints()
}

// SetDualStackEndpoints sets both IPv4 and IPv6 endpoints from localhost
func (e *EtcdConfig) SetDualStackEndpoints(protocol string, port string) {
	ipv6Utils := utils.NewIPv6Utils()

	// Generate dual stack endpoints for localhost
	dualStackEndpoints := ipv6Utils.CreateDualStackEndpoint(protocol, "localhost", port)

	// Separate IPv4 and IPv6 endpoints
	var ipv4Endpoints []string
	var ipv6Endpoints []string

	for _, endpoint := range dualStackEndpoints {
		if strings.Contains(endpoint, "[") && strings.Contains(endpoint, "]") {
			// IPv6 endpoint (contains brackets)
			ipv6Endpoints = append(ipv6Endpoints, endpoint)
		} else {
			// IPv4 endpoint
			ipv4Endpoints = append(ipv4Endpoints, endpoint)
		}
	}

	e.Endpoints = ipv4Endpoints
	e.IPv6Endpoints = ipv6Endpoints
}

func (c *Config) GetEtcdConfig() *EtcdConfig {
	return &c.Etcd
}

// IPv6 configuration methods
func (c *Config) IsIPv6Enabled() bool {
	return c.IPv6Enabled
}

func (c *Config) ShouldPreferIPv6() bool {
	return c.PreferIPv6
}

// GetRedirectURI returns the appropriate redirect URI based on IPv6 preference
func (c *Config) GetRedirectURI() string {
	if c.IPv6Enabled && c.PreferIPv6 && c.IPv6RedirectURI != "" {
		return c.IPv6RedirectURI
	}
	return c.RedirectURI
}

// GetIssuerURL returns the appropriate issuer URL based on IPv6 preference
func (c *Config) GetIssuerURL() string {
	if c.IPv6Enabled && c.PreferIPv6 && c.IPv6IssuerURL != "" {
		return c.IPv6IssuerURL
	}
	return c.IssuerURL
}

// GetDualStackRedirectURIs returns both IPv4 and IPv6 redirect URIs if IPv6 is enabled
func (c *Config) GetDualStackRedirectURIs() []string {
	uris := []string{c.RedirectURI}
	if c.IPv6Enabled && c.IPv6RedirectURI != "" {
		uris = append(uris, c.IPv6RedirectURI)
	}
	return uris
}

// GetDualStackIssuerURLs returns both IPv4 and IPv6 issuer URLs if IPv6 is enabled
func (c *Config) GetDualStackIssuerURLs() []string {
	urls := []string{c.IssuerURL}
	if c.IPv6Enabled && c.IPv6IssuerURL != "" {
		urls = append(urls, c.IPv6IssuerURL)
	}
	return urls
}

func (e *EtcdConfig) GetTLSConfig() (ret *tls.Config, err error) {
	caCert, err := os.ReadFile(e.TLSCA)
	if err != nil {
		logconfig.Fatalf("failed to read CA certificate: %v", err)
		err = fmt.Errorf("failed to read CA certificate: %v", err)
		return
	}
	caCertPool := x509.NewCertPool()
	caCertPool.AppendCertsFromPEM(caCert)

	cert, err := tls.LoadX509KeyPair(e.TLSCert, e.TLSKey)
	if err != nil {
		logconfig.Fatalf("failed to load client certificate: %v", err)
		err = fmt.Errorf("failed to load client certificate: %v", err)
		return
	}

	// Setup TLS configuration
	ret = &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      caCertPool,
	}
	return
}

func GetClientCertsForMyriagent(myriagentid string) (cert string, key string, err error) {
	// Get the current config to find the internal CA path
	conf := GetConfig()
	if conf == nil {
		err = fmt.Errorf("config not loaded")
		return
	}

	// Construct CA certificate and key paths
	caPath := conf.Grpc.InternalCA
	if caPath == "" {
		err = fmt.Errorf("internal CA path not configured")
		return
	}

	// Assume the CA key is in the same directory with .key extension
	caKeyPath := conf.Grpc.InternalCAKey

	// Load CA certificate
	caCertPEM, err := os.ReadFile(caPath)
	if err != nil {
		err = fmt.Errorf("failed to read CA certificate from %s: %w", caPath, err)
		return
	}

	// Parse CA certificate
	caCertBlock, _ := pem.Decode(caCertPEM)
	if caCertBlock == nil {
		err = fmt.Errorf("failed to decode CA certificate PEM")
		return
	}

	caCert, err := x509.ParseCertificate(caCertBlock.Bytes)
	if err != nil {
		err = fmt.Errorf("failed to parse CA certificate: %w", err)
		return
	}

	// Load CA private key
	caKeyPEM, err := os.ReadFile(caKeyPath)
	if err != nil {
		err = fmt.Errorf("failed to read CA private key from %s: %w", caKeyPath, err)
		return
	}

	// Parse CA private key
	caKeyBlock, _ := pem.Decode(caKeyPEM)
	if caKeyBlock == nil {
		err = fmt.Errorf("failed to decode CA private key PEM")
		return
	}

	caKey, err := x509.ParsePKCS1PrivateKey(caKeyBlock.Bytes)
	if err != nil {
		err = fmt.Errorf("failed to parse CA private key: %w", err)
		return
	}

	// Generate client private key
	clientKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		err = fmt.Errorf("failed to generate client private key: %w", err)
		return
	}

	// Create client certificate template
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().Unix()),
		Subject: pkix.Name{
			Organization:  []string{"Myriplane"},
			Country:       []string{"US"},
			Province:      []string{""},
			Locality:      []string{""},
			StreetAddress: []string{""},
			PostalCode:    []string{""},
			CommonName:    fmt.Sprintf("myriagent-%s", myriagentid),
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour), // 1 year
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
	}

	// Create the client certificate
	clientCertDER, err := x509.CreateCertificate(rand.Reader, template, caCert, &clientKey.PublicKey, caKey)
	if err != nil {
		err = fmt.Errorf("failed to create client certificate: %w", err)
		return
	}

	// Encode client certificate to PEM
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: clientCertDER})
	if certPEM == nil {
		err = fmt.Errorf("failed to encode client certificate to PEM")
		return
	}

	// Encode client private key to PEM
	clientKeyBytes := x509.MarshalPKCS1PrivateKey(clientKey)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: clientKeyBytes})
	if keyPEM == nil {
		err = fmt.Errorf("failed to encode client private key to PEM")
		return
	}

	cert = string(certPEM)
	key = string(keyPEM)
	return
}

func GetConfigMapForMyriagent(id string) (ret string, err error) {
	// Generate client certificates for this myriagent instance
	clientCert, clientKey, err := GetClientCertsForMyriagent(id)
	if err != nil {
		err = fmt.Errorf("failed to generate client certificates: %w", err)
		return
	}

	// Get CA certificate for inclusion in the ConfigMap
	conf := GetConfig()
	if conf == nil {
		err = fmt.Errorf("config not loaded")
		return
	}

	caCertPEM, err := os.ReadFile(conf.Grpc.InternalCA)
	if err != nil {
		err = fmt.Errorf("failed to read CA certificate: %w", err)
		return
	}

	// Generate a unique instance ID for this deployment
	instanceID, err := utils.GenerateBase64RandomStringNoPadding(16)
	if err != nil {
		err = fmt.Errorf("failed to generate instance ID: %w", err)
		return
	}

	// Determine templated values; endpoint is computed later via getEffectiveEndpoint

	// Template for production ConfigMap
	configMapTemplate := `---
apiVersion: v1
kind: ConfigMap
metadata:
  name: myriagent-{{myriagent_id}}
  namespace: {{myriagent_namespace}}
  labels:
    app: myriagent
    myriagent-id: "{{myriagent_id}}"
data:
  MYRIAGENT_MYRIAGENT_ID: "{{myriagent_id}}"
  MYRIAGENT_MYRIPLANE_ENDPOINT: "{{myriplane_endpoint}}"
  MYRIAGENT_MYRI_ID: "{{myriplane_server_id}}"
  MYRIAGENT_INSTANCE_ID: "{{instance_id}}"
  MYRIAGENT_DEBUG: "{{myriagent_debug}}"
  MYRIAGENT_VERBOSE1: "{{myriagent_verbose1}}"
  MYRIAGENT_VERBOSE2: "{{myriagent_verbose2}}"
  MYRIAGENT_LOG_LEVEL: "{{log_level}}"
  MYRIAGENT_STATUS_INTERVAL: "{{status_interval}}"
  MYRIAGENT_MYRIPLANE_SERVER_ID: {{myriplane_server_id}}
  MYRIAGENT_CA: |
{{ca_cert}}
  MYRIAGENT_CERT: |
{{client_cert}}
  MYRIAGENT_KEY: |
{{client_key}}
`

	// Indent the certificate strings properly for YAML
	indentedCACert := indentString(string(caCertPEM), "    ")
	indentedClientCert := indentString(clientCert, "    ")
	indentedClientKey := indentString(clientKey, "    ")

	// Parse and render the template
	_, err = mustache.ParseStringRaw(configMapTemplate, true)
	if err != nil {
		err = fmt.Errorf("failed to parse ConfigMap template: %w", err)
		return
	}

	namespace := tunables.GetMyriAgentNamespace()
	if namespace == "" {
		namespace = "myrisys"
	}

	// Determine effective log level and derive debug/verbose flags
	effectiveLogLevel := conf.Agent.LogLevel
	myriagentDebug := "false"
	myriagentVerbose1 := "false"
	myriagentVerbose2 := "false"
	switch effectiveLogLevel {
	case "2", "verbose2":
		myriagentVerbose2 = "true"
		myriagentVerbose1 = "true"
		myriagentDebug = "true"
	case "1", "verbose1":
		myriagentVerbose1 = "true"
		myriagentDebug = "true"
	}

	// Build template values with global defaults
	templateValues := map[string]string{
		"myriplane_endpoint":  getEffectiveEndpoint(conf),
		"log_level":           effectiveLogLevel,
		"status_interval":     fmt.Sprintf("%d", conf.Agent.StatusInterval),
		"myriagent_id":        id,
		"myriagent_namespace": namespace,
		"myriplane_server_id": conf.MyriID,
		"instance_id":         instanceID,
		"ca_cert":             indentedCACert,
		"client_cert":         indentedClientCert,
		"client_key":          indentedClientKey,
		"myriagent_debug":     myriagentDebug,
		"myriagent_verbose1":  myriagentVerbose1,
		"myriagent_verbose2":  myriagentVerbose2,
	}

	// Basic validation
	if templateValues["myriplane_endpoint"] == "" {
		return "", fmt.Errorf("myriplane_endpoint cannot be empty")
	}

	// Render template
	ret, err = mustache.Render(configMapTemplate, templateValues)

	if err != nil {
		err = fmt.Errorf("failed to render ConfigMap template: %w", err)
		return
	}

	return
}

func getEffectiveEndpoint(conf *Config) string {
	if conf.Agent.MyriplaneEndpoint != "" {
		return conf.Agent.MyriplaneEndpoint
	}
	endpoint := conf.ListenAddr
	if endpoint == "" {
		endpoint = ":443"
	}
	if endpoint[0] == ':' {
		endpoint = conf.Hostname + endpoint
	}
	return endpoint
}

// indentString adds the specified indentation to each line of the input string
func indentString(s, indent string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = indent + line
		}
	}
	return strings.Join(lines, "\n")
}

func GetConfigForMyriagent(id string) (ret string, err error) {
	// Generate client certificates for this myriagent instance
	clientCert, clientKey, err := GetClientCertsForMyriagent(id)
	if err != nil {
		err = fmt.Errorf("failed to generate client certificates: %w", err)
		return
	}

	// Get CA certificate for inclusion in the config
	conf := GetConfig()
	if conf == nil {
		err = fmt.Errorf("config not loaded")
		return
	}

	caCertPEM, err := os.ReadFile(conf.Grpc.InternalCA)
	if err != nil {
		err = fmt.Errorf("failed to read CA certificate: %w", err)
		return
	}

	// Generate a unique instance ID for this deployment
	instanceID, err := utils.GenerateBase64RandomStringNoPadding(16)
	if err != nil {
		err = fmt.Errorf("failed to generate instance ID: %w", err)
		return
	}

	// Determine the myriplane endpoint (use the gRPC listen address from config)
	myriplaneEndpoint := conf.ListenAddr
	if myriplaneEndpoint == "" {
		myriplaneEndpoint = ":443" // Default gRPC listen address
	}
	// If it starts with ":", prepend the hostname
	if myriplaneEndpoint[0] == ':' {
		myriplaneEndpoint = conf.Hostname + myriplaneEndpoint
	}

	// Template for production myriagent config
	configTemplate := `# Myriagent configuration file
# Connection to myriplane server
myriplane_endpoint: "{{myriplane_endpoint}}"

# Expected myri_id of the myriplane server for certificate validation
myriplane_server_id: "{{myriplane_server_id}}"

# Unique identifier for this myriagent instance (should match the CN in the client certificate)
myri_id: "{{myri_id}}"

# Instance identifier for this specific myriagent process
instance_id: "{{instance_id}}"

# mTLS certificates for secure communication with myriplane (PEM encoded strings)
ca: |
{{ca_cert}}
cert: |
{{client_cert}}
key: |
{{client_key}}

# Logging configuration
log_level: "info"
debug: false

# Status reporting interval (seconds)
status_interval: 30
`

	// Indent the certificate strings properly for YAML
	indentedCACert := indentString(string(caCertPEM), "  ")
	indentedClientCert := indentString(clientCert, "  ")
	indentedClientKey := indentString(clientKey, "  ")

	// Parse and render the template
	_, err = mustache.ParseStringRaw(configTemplate, true)
	if err != nil {
		err = fmt.Errorf("failed to parse config template: %w", err)
		return
	}

	ret, err = mustache.Render(configTemplate, map[string]string{
		"myriplane_endpoint":  myriplaneEndpoint,
		"myriplane_server_id": conf.MyriID, // Use myriplane's own myri_id for server validation
		"myri_id":             id,          // Use the same ID for both myriagent ID and myri_id
		"instance_id":         instanceID,
		"ca_cert":             indentedCACert,
		"client_cert":         indentedClientCert,
		"client_key":          indentedClientKey,
	})

	if err != nil {
		err = fmt.Errorf("failed to render config template: %w", err)
		return
	}

	return
}
