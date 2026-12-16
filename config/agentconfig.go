// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package config

import (
	"fmt"

	"github.com/cbroglie/mustache"
	"go.izuma.io/conftagz"

	// loglib "github.com/myriplane/log"
	"github.com/myriplane/config/conftools"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/utils"
)

// func init() {
// 	if logconfig == nil {
// 		log := loglib.GetTaggedLogger("CONFIG", "Configuration subsystem")
// 		logconfig = log
// 	}
// }

// type ConfigFiles struct {
// 	ConfPath string `env:"MYRIPLANE_CONF_PATH" cflag:"conf,c" default:"/etc/myriplane/config.yaml" usage:"Path to the configuration file." cobra:"root,persistent"`
// }

type ConfigFilesAgent struct {
	ConfPath string `env:"MYRIAGENT_CONF_PATH" cflag:"conf,c" default:"/etc/myriagent/config.yaml" usage:"Path to the configuration file." cobra:"root,persistent"`
}

type AgentConfig struct {
	// Connection to myriplane server
	MyriplaneEndpoint string `yaml:"myriplane_endpoint" env:"MYRIAGENT_MYRIPLANE_ENDPOINT" cflag:"myriplane-endpoint" default:"loginmyriplane:50051" usage:"gRPC endpoint of the myriplane server" cobra:"root,persistent"`
	MyriplaneServerID string `yaml:"myriplane_server_id" env:"MYRIAGENT_MYRIPLANE_SERVER_ID" cflag:"myriplane-server-id" usage:"Expected myri_id of the myriplane server for certificate validation" cobra:"root,persistent"`
	MyriID            string `yaml:"myri_id" env:"MYRIAGENT_MYRI_ID" cflag:"myri-id" usage:"Unique identifier for this myriagent instance" cobra:"root,persistent"`
	InstanceID        string `yaml:"instance_id" env:"MYRIAGENT_INSTANCE_ID" cflag:"instance-id" usage:"Instance identifier for this specific myriagent process" cobra:"root,persistent"`
	MyriAgentID       string `yaml:"myriagent_id" env:"MYRIAGENT_MYRIAGENT_ID" cflag:"myriagent-id" usage:"Unique identifier for this myriagent instance" cobra:"root,persistent"`
	// mTLS certificates for secure communication with myriplane
	CA   string `yaml:"ca" env:"MYRIAGENT_CA" cflag:"ca" default:"" usage:"Root certificate as a PEM encoded string" cobra:"root,persistent"`
	Cert string `yaml:"cert" env:"MYRIAGENT_CERT" cflag:"cert" test:"~.+" default:"" usage:"certificate as a PEM encoded string" cobra:"root,persistent"`
	Key  string `yaml:"key" env:"MYRIAGENT_KEY" cflag:"key" test:"~.+" default:"" usage:"private key as a PEM encoded string" cobra:"root,persistent"`

	// Logging and debugging
	Debug    bool   `yaml:"debug" env:"MYRIAGENT_DEBUG" cflag:"debug,d" usage:"Print debug output. Noisy. Will also set log output to debug automatically." cobra:"root,persistent"`
	Verbose1 bool   `yaml:"verbose1" env:"MYRIAGENT_VERBOSE1" cflag:"verbose,v" usage:"Print all request and responses." cobra:"root,persistent"`
	Verbose2 bool   `yaml:"verbose2" env:"MYRIAGENT_VERBOSE2" cflag:"verbose2" usage:"Print significant output for debugging" cobra:"root,persistent"`
	LogLevel string `yaml:"log_level" env:"MYRIAGENT_LOG_LEVEL" cflag:"log-level" default:"info" usage:"Log level" cobra:"root,persistent"`

	// Status reporting configuration
	StatusInterval int `yaml:"status_interval" env:"MYRIAGENT_STATUS_INTERVAL" cflag:"status-interval" default:"30" usage:"Interval in seconds for sending status updates to myriplane" cobra:"root,persistent"`

	// for local development
	Kubeconfig string `yaml:"kubeconfig" env:"MYRIAGENT_KUBECONFIG" cflag:"kubeconfig" default:"" usage:"Path to the kubeconfig file" cobra:"root,persistent"`
}

const templateConfigMyriagent = `
# Myriagent configuration file
# Connection to myriplane server
myriplane_endpoint: "{{myriplane_endpoint}}"

# Expected myri_id of the myriplane server for certificate validation
myriplane_server_id: "{{myriplane_server_id}}"

# Unique identifier for this myriagent instance (should match the CN in the client certificate)
myriagent_id: "{{myriagent_id}}"

# Instance identifier for this specific myriagent process
instance_id: "{{instance_id}}"

# mTLS certificates for secure communication with myriplane (PEM encoded strings)
ca: |
  -----BEGIN CERTIFICATE-----
  # Replace with your CA certificate (PEM format)
  -----END CERTIFICATE-----
cert: |
  -----BEGIN CERTIFICATE-----
  # Replace with your client certificate (PEM format)
  -----END CERTIFICATE-----
key: |
  # Replace with your private key (PEM format)
  # Example: -----BEGIN PRIVATE KEY-----
  # Example: <base64 encoded key data>
  # Example: -----END PRIVATE KEY-----

# Logging configuration
log_level: "info"
debug: false

# Status reporting interval (seconds)
status_interval: 30
`

const templateConfigMapMyriagent = `---
apiVersion: v1
kind: ConfigMap
metadata:
  name: myriagent-config
  namespace: {{myriagent_namespace}}
data:
  MYRIAGENT_MYRIPLANE_ENDPOINT: "{{myriplane_endpoint}}"
  MYRIAGENT_MYRIPLANE_SERVER_ID: "{{myriplane_server_id}}"
  MYRIAGENT_MYRI_ID: "{{myri_id}}"
  MYRIAGENT_INSTANCE_ID: "{{instance_id}}"
  MYRIAGENT_DEBUG: "false"
  MYRIAGENT_VERBOSE1: "false"
  MYRIAGENT_VERBOSE2: "false"
  MYRIAGENT_LOG_LEVEL: "info"
  MYRIAGENT_STATUS_INTERVAL: "30"
  MYRIAGENT_MYRIAGENT_ID: "{{myriagent_id}}"
  # Replace the certificate values below with your actual PEM encoded certificates
  MYRIAGENT_CA: |
    -----BEGIN CERTIFICATE-----
    # Replace with your CA certificate (PEM format)
    -----END CERTIFICATE-----
  MYRIAGENT_CERT: |
    -----BEGIN CERTIFICATE-----
    # Replace with your client certificate (PEM format)
    -----END CERTIFICATE-----
  MYRIAGENT_KEY: |
    # Replace with your private key (PEM format)
    # Example: -----BEGIN PRIVATE KEY-----
    # Example: <base64 encoded key data>
    # Example: -----END PRIVATE KEY-----
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: myriagent
  namespace: {{myriagent_namespace}}
  labels:
    app: myriagent
spec:
  replicas: 1
  selector:
    matchLabels:
      app: myriagent
  template:
    metadata:
      labels:
        app: myriagent
    spec:
      containers:
      - name: myriagent
        image: myriagent:latest
        command: ["./myriagent"]
        args: ["run"]
        envFrom:
        - configMapRef:
            name: myriagent-config
        resources:
          requests:
            memory: "64Mi"
            cpu: "250m"
          limits:
            memory: "128Mi"
            cpu: "500m"
`

var globalAgentConfig *AgentConfig
var globalAgentConfigFiles ConfigFilesAgent
var agentConfigFilesProcessed bool

func GenerateMyriagentInitConfig(configPath string) (ret string, err error) {
	_, err = mustache.ParseStringRaw(templateConfigMyriagent, true)
	if err != nil {
		logconfig.Errorf("Error parsing template: %v", err)
		return
	}

	// Generate unique identifiers
	myriAgentID, err := utils.GenerateKubernetesCompliantString(32)
	if err != nil {
		logconfig.Errorf("Error generating myri_id: %v", err)
		return
	}

	instanceID, err := utils.GenerateBase64RandomStringNoPadding(16)
	if err != nil {
		logconfig.Errorf("Error generating instance_id: %v", err)
		return
	}

	ret, err = mustache.Render(templateConfigMyriagent, map[string]string{
		"myriplane_endpoint":  "loginmyriplane:50051",
		"myriplane_server_id": "REPLACE_WITH_MYRIPLANE_SERVER_ID",
		"myriagent_id":        myriAgentID,
		"instance_id":         instanceID,
	})

	if err != nil {
		logconfig.Errorf("Error generating example config: %v", err)
	}
	return
}

func GenerateMyriagentInitConfigMap() (ret string, err error) {
	_, err = mustache.ParseStringRaw(templateConfigMapMyriagent, true)
	if err != nil {
		logconfig.Errorf("Error parsing ConfigMap template: %v", err)
		return
	}

	// Generate unique identifiers
	myriID, err := utils.GenerateKubernetesCompliantString(32)
	if err != nil {
		logconfig.Errorf("Error generating myri_id: %v", err)
		return
	}

	instanceID, err := utils.GenerateBase64RandomStringNoPadding(16)
	if err != nil {
		logconfig.Errorf("Error generating instance_id: %v", err)
		return
	}

	ret, err = mustache.Render(templateConfigMapMyriagent, map[string]string{
		"myriplane_endpoint":  "loginmyriplane:50051",
		"myriplane_server_id": "REPLACE_WITH_MYRIPLANE_SERVER_ID",
		"myri_id":             myriID,
		"instance_id":         instanceID,
	})

	if err != nil {
		logconfig.Errorf("Error generating ConfigMap YAML: %v", err)
	}
	return
}

func ReadAgentConfig(fpath string) (*AgentConfig, error) {
	if globalAgentConfig == nil {
		return nil, fmt.Errorf("was config.PreProcess called?")
	}

	submap := map[string]string{}
	// Read the YAML file into cfg
	err := readYAMLAndSubst(fpath, globalAgentConfig, submap, true)
	if err != nil {
		return nil, err
	}
	// Process environment variables and command line flags to allow overrides
	err = conftagz.Process(nil, globalAgentConfig)
	if err != nil {
		return nil, fmt.Errorf("error processing config at %s: %w", fpath, err)
	}

	return globalAgentConfig, nil // Return the config struct and nil error if successful
}

// ProcessAgentConfig processes the globalAgentConfig with values from environment variables and flags,
// without reading a file. It should be used when configuration is not file-based.
func ProcessAgentConfig() (*AgentConfig, error) {
	if globalAgentConfig == nil {
		return nil, fmt.Errorf("was config.PreProcessAgentConfig() called?")
	}
	err := conftagz.Process(nil, globalAgentConfig)
	if err != nil {
		return nil, fmt.Errorf("error processing agent config: %w", err)
	}
	return globalAgentConfig, nil
}

func GetAgentConfig() *AgentConfig {
	return globalAgentConfig // Return the global config struct
}

// should be called before parsing flags
func PreProcessAgentConfig() (err error) {
	globalAgentConfig = &AgentConfig{} // Initialize the config struct
	err = conftagz.PreProcessCobraFlags(globalAgentConfig, nil)
	return
}

func PreProcessAgentConfigFiles() (err error) {
	globalAgentConfigFiles = ConfigFilesAgent{} // Initialize the config struct
	err = conftagz.PreProcessCobraFlags(&globalAgentConfigFiles, nil)
	return
}

func GetAgentConfigFiles() (*ConfigFilesAgent, error) {
	if !agentConfigFilesProcessed {
		err := conftagz.Process(nil, &globalAgentConfigFiles)
		if err != nil {
			return nil, fmt.Errorf("error processing agent config files: %+v", err) // Return error if reading or unmarshaling fails
		}
		agentConfigFilesProcessed = true
	}
	return &globalAgentConfigFiles, nil
}

func GetMyriAgentDeploymentYaml(yamlDoc string, regCreds string) (string, string, error) {
	// Get the main config for myriplane_server_id
	conf := GetConfig()
	if conf == nil {
		return "", "", fmt.Errorf("config not loaded")
	}

	myriAgentID, err := utils.GenerateKubernetesCompliantString(32)
	if err != nil {
		return "", "", fmt.Errorf("error generating Kubernetes-compliant ID: %w", err)
	}

	// Get the namespace with fallback to default
	namespace := tunables.GetMyriAgentNamespace()
	if namespace == "" {
		namespace = "myrisys" // fallback to default if not configured
		logconfig.Warnf("MyriAgent namespace not configured, using default: %s", namespace)
	} else {
		logconfig.Infof("Using configured MyriAgent namespace: %s", namespace)
	}
	dockerConfigJSON := tunables.GetMyriAgentDockerConfigJSON()
	if dockerConfigJSON == "" {
		dockerConfigJSON = regCreds
	}
	// Create template values with all the required substitutions
	templateValues := map[string]string{
		"myriagent_image_registry":     tunables.GetMyriAgentImageRegistry(),
		"myriagent_image_name":         tunables.GetMyriAgentImageName(),
		"myriagent_image_tag":          tunables.GetMyriAgentImageTag(),
		"myriagent_image_pull_secret":  tunables.GetMyriAgentImagePullSecret(),
		"myriagent_image_pull_policy":  tunables.GetMyriAgentImagePullPolicy(),
		"myriagent_full_image":         tunables.GetMyriAgentFullImage(),
		"myriagent_docker_config_json": dockerConfigJSON,
		"myriplane_server_id":          conf.MyriID,
		"myriagent_id":                 myriAgentID,
		"myriagent_namespace":          namespace,
	}

	// Generate myriagent certificates and config map using the original ID for cert generation
	// but substitute the k8s-compliant ID in the template
	configMap, err := GetConfigMapForMyriagent(myriAgentID)
	if err != nil {
		return "", "", fmt.Errorf("error getting config map for myriagent: %w", err)
	}
	// Substitute values in the config map
	substitutedConfigMap, err := conftools.SubstConfVars(configMap, templateValues)
	if err != nil {
		return "", "", fmt.Errorf("error substituting values in the config map: %w", err)
	}

	// Add the substituted config map to template values
	templateValues["myriagent_config_map"] = substitutedConfigMap

	// Apply final template substitution to the main YAML document
	substitutedYaml, err := conftools.SubstConfVars(yamlDoc, templateValues)
	if err != nil {
		return "", "", fmt.Errorf("error applying template substitution: %w", err)
	}

	return substitutedYaml, myriAgentID, nil
}
