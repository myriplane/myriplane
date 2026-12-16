// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/myriplane/config/conftools"
	"github.com/myriplane/log"
	"github.com/myriplane/pkg/utils"
	"go.izuma.io/conftagz"
	"gopkg.in/yaml.v3"
)

const (
	VC_CLUSTER_VERSION_NAME_DEFAULT = "myrivc-v1alpha"
)

// These are tunable parameters for myriplane APIs.
// They are API version specific
type Tunables struct {
	TokenRefreshInterval string `yaml:"token_refresh_interval" default:"12h" env:"MYRIPLANE_TOKEN_REFRESH_INTERVAL" test:"$(validtimeduration)"`
	HeartbeatInterval    string `yaml:"heartbeat_interval" env:"MYRIPLANE_HEARTBEAT_INTERVAL" default:"5s" test:"$(validtimeduration)"`
	// sets the amounf of time we wait if there is a failure upon checking DB connectivity with an actual DB operation
	InitialDBConnectRetryInterval string `yaml:"initial_db_connect_test_timeout" default:"5s" test:"$(validtimeduration)"`
	// sets the retry count for the initial DB connect test
	InitialDBConnectRetryCount int `yaml:"initial_db_connect_test_count" default:"5"`
	// ignore initial DB connect failures - use only for testing
	InitialDBIgnoreFailures bool `yaml:"initial_db_ignore_failures"`
	// sets the context timeout for a typical DB operation
	DBTransactionTimeout         string `yaml:"db_transaction_timeout" default:"5s" test:"$(validtimeduration)"`
	DBKeepAliveTime              string `yaml:"db_keep_alive_time" default:"15s" test:"$(validtimeduration)"`
	DBKeepAliveTimeout           string `yaml:"db_keep_alive_timeout" default:"5s" test:"$(validtimeduration)"`
	DBMaintenanceInterval        string `yaml:"db_maintenance_interval" default:"10m" test:"$(validtimeduration)"`
	KeyDuration                  string `yaml:"key_duration" default:"8h" test:"$(validtimeduration)"`
	NumberOfTokenKeys            int    `yaml:"number_of_token_keys" default:"10"`
	VcClusterVersion             string `yaml:"vc_cluster_version" env:"MYRIPLANE_VC_CLUSTER_VERSION" usage:"Cluster version name for virtual cluster"`
	DefaultClusterNamespaceForVC string `yaml:"default_cluster_namespace_for_vc" default:"default" env:"MYRIPLANE_DEFAULT_CLUSTER_NAMESPACE_FOR_VC" usage:"Default cluster namespace for virtual cluster"`
	DefaultDomainForVC           string `yaml:"default_domain_for_vc" default:"cluster.local" env:"MYRIPLANE_DEFAULT_DOMAIN_FOR_VC" usage:"Default domain for virtual cluster"`
	DefaultPKIInDaysForVC        int64  `yaml:"default_pki_in_days_for_vc" default:"365" env:"MYRIPLANE_DEFAULT_PKI_IN_DAYS_FOR_VC" usage:"Default pki in days for virtual cluster"`
	VcAPIServerSvcName           string `yaml:"api_server_svc_name" default:"apiserver-svc" env:"MYRIPLANE_API_SERVER_SVC_NAME" usage:"Name of the vc apiserver service"`
	PollStsPeriodSec             int64  `yaml:"poll_sts_period_sec" default:"2" usage:"Poll sts period in seconds"`
	PollStsTimeoutSec            int64  `yaml:"poll_sts_timeout_sec" default:"120" usage:"Poll sts timeout in seconds"`
	ClusterControllerWorkers     int    `yaml:"cluster_controller_workers" default:"2" usage:"Number of workers for the cluster controller"`
	ClusterControllerQueueSize   int    `yaml:"cluster_controller_queue_size" default:"100" usage:"Size of the cluster controller queue"`
	APIRequestQueueSize          int    `yaml:"api_request_queue_size" default:"1000" usage:"Size of the API request queue"`
	InformerWatchBufferSize      int    `yaml:"informer_watch_buffer_size" default:"100" env:"MYRIPLANE_INFORMER_WATCH_BUFFER_SIZE" usage:"Buffer size for informer watch update channels"`
	//	VirtualClusterControllerWorkers int    `yaml:"virtual_cluster_controller_workers" default:"2" usage:"Number of workers for the virtual cluster controller"`
	// not used yet
	DeployControllerWorkers int `yaml:"deploy_controller_workers" default:"2" usage:"Number of workers for the deploy controller"`
	// not used yet
	TenantControllerWorkers   int    `yaml:"tenant_controller_workers" default:"2" usage:"Number of workers for the tenant controller"`
	TenantVCCreationTimeout   string `yaml:"tenant_vc_creation_timeout" default:"10m" usage:"Timeout for tenant virtual cluster creation" test:"$(validtimeduration)"`
	VCControllerWorkers       int    `yaml:"vc_controller_workers" default:"2" usage:"Number of workers for the virtual cluster controller"`
	WorkflowControllerWorkers int    `yaml:"workflow_controller_workers" default:"4" usage:"Number of workers for the workflow controller"`
	// the amount of time between last contacts to a VC before we market it as missing. Missing VCs are considered to have workload which are no longer working
	VCTimeoutUntilMissing string `yaml:"vc_timeout_until_missing" default:"10m" usage:"Timeout for virtual cluster creation" test:"$(validtimeduration)"`
	// a timeout used to determine when to actually remove the VC entry entirely from the DB - it is sometime after the VCTimeoutUntilMissing or - if the VC was
	// deleted through the API - it is a time after the VC is marked as "deleting"
	VCTimeoutUntilDBPurge string `yaml:"vc_timeout_until_db_purge"  default:"8h" usage:"Timeout for virtual cluster deletion" test:"$(validtimeduration)"`
	// a timeout used aftr the TenantVCCreationTimeout has passed - which is used to check if the hooks (post-vc-creation) have been run and did not hang
	VCTimeoutUntilReady             string `yaml:"vc_timeout_until_ready" default:"5m" usage:"Timeout for virtual cluster ready" test:"$(validtimeduration)"`
	ClusterControllerReconcileTimer string `yaml:"cluster_controller_reconcile_timer" default:"2m" usage:"Time between reconciliations of clusters" test:"$(validtimeduration)"`
	// max amount of historical failure events to store for a cluster
	VCDeletionTimeout       string `yaml:"vc_deletion_timeout" default:"10s" usage:"Timeout for virtual cluster deletion" test:"$(validtimeduration)"`
	MaxContactFailureEvents int    `yaml:"max_contact_failure_events" default:"10" usage:"Max amount of contact failure events to store for a cluster"`
	// max amount of historicalevents to store for a cluster
	MaxEventHistory                int    `yaml:"max_event_history" default:"10" usage:"Max amount of events to store for a cluster"`
	MyriVCClusterVersionSpec       string `yaml:"cluster_version_spec" env:"MYRIPLANE_VC_CLUSTER_VERSION_SPEC" usage:"Cluster version spec for virtual cluster"`
	Crd1MultitenancyProvider       string `yaml:"crd1_multitenancy_provider"`
	Crd2MultitenancyProvider       string `yaml:"crd2_multitenancy_provider"`
	MultitenancyProviderDeployment string `yaml:"multitenancy_provider_deployment"`
	UseDebugMultitenancyProvider   bool   `yaml:"use_debug_multitenancy_provider"`
	// these items are related to where to store stuff in the database
	MyriGlobalDBPrefix         string `yaml:"myri_global_db_prefix" default:"myriplane" usage:"Myriplane prefix for any key in the DB"`
	HostsIndexBaseKey          string `yaml:"hosts_index_base_key" default:"hostsindex" usage:"Base key for the hosts index"`
	VcIndexBaseKey             string `yaml:"vc_index_base_key" default:"virtclusters" usage:"Base key for the virtual cluster index"`
	MetaDeploymentBaseIndexKey string `yaml:"meta_deployment_index_base_key" default:"metadeploys" usage:"Base key for the meta deployment index"`
	TenantBaseIndexKey         string `yaml:"tenant_index_base_key" default:"tenants" usage:"Base key for the tenant index"`
	UserBaseIndexKey           string `yaml:"user_index_base_key" default:"users" usage:"Base key for the user index"`
	TrackedK8SObjBaseIndexKey  string `yaml:"tracked_k8s_obj_index_base_key" default:"trk8sobjs" usage:"Base key for the tracked k8s object index"`
	RootUserKey                string `yaml:"root_user_key" default:"rootuser" usage:"Root user key"`
	MyriLastStartKey           string `yaml:"myri_last_start_key" default:"laststart" usage:"Myri last start key"`
	MyriLeaderElectionKey      string `yaml:"myri_leader_election_key" default:"leader" usage:"Myri leader election key"`
	ApiReqBaseIndexKey         string `yaml:"api_req_index_base_key" default:"apireqkeys" usage:"Base key for the API request index"`
	TokenJWTBaseKey            string `yaml:"token_jwt_base_key" default:"tokenkeys" usage:"Base key for the token JWT index"`
	RootHashKey                string `yaml:"root_hash_key" default:"roothash" usage:"Root hash key"`
	HookBaseIndexKey           string `yaml:"hook_base_index_key" default:"hooks" usage:"Base key for the hook index"`
	// Base key to store cluster→myriagentId mappings
	ClusterAgentMapBaseKey  string `yaml:"cluster_agent_map_base_key" default:"clusteragentmap" usage:"Base key for cluster to myriagent mapping"`
	DefaultPauseBeforeHooks string `yaml:"default_pause_before_hooks" default:"10s" usage:"Default pause before hooks"`
	DefaultK8sAPITimeout    string `yaml:"default_k8s_api_timeout" default:"30s" usage:"Default timeout for k8s API calls (if not using a more specific timeout)"`
	// if zero use default_k8s_api_timeout
	VCDefaultK8sAPITimeout      string `yaml:"vc_default_k8s_api_timeout" usage:"Default timeout for k8s API calls (if not using a more specific timeout)"`
	ClusterDefaultK8sAPITimeout string `yaml:"cluster_default_k8s_api_timeout" usage:"Default timeout for k8s API calls (if not using a more specific timeout)"`
	TenantNameIsVCNamespace     bool   `yaml:"tenant_name_is_vc_namespace" usage:"NOT IMPLEMENTED YET: If true, the tenant name is the same as the virtual cluster namespace"`
	RoleBaseIndexKey            string `yaml:"role_index_base_key" default:"roles" usage:"Base key for the role index"`
	// this affects the number of queued up VC creation requests which can be held before the Tenant Workflow makes another
	// turn. If this number is increased then the timeout value in tenant_vc_creation_timeout should also be increased.
	QueuedVCCreationsPerCluster int `yaml:"queued_vc_creations_per_cluster" default:"10" usage:"Number of queued VC creations per cluster"`
	// Allowlist of permitted transparent meta prefixes.
	// If empty, platform defaults to k8s.v1.cni.cncf.io only.
	AllowedTransparentMetaPrefixes []string `yaml:"allowed_transparent_meta_prefixes" usage:"Allowlist of permitted transparent meta prefixes (default: k8s.v1.cni.cncf.io only)"`

	// MyriAgent image configuration
	MyriAgentImageRegistry                  string `yaml:"myriagent_image_registry" default:"myrireg.local" env:"MYRIPLANE_MYRIAGENT_IMAGE_REGISTRY" usage:"Registry for MyriAgent image"`
	MyriAgentImageName                      string `yaml:"myriagent_image_name" default:"myriagent" env:"MYRIPLANE_MYRIAGENT_IMAGE_NAME" usage:"Image name for MyriAgent"`
	MyriAgentImageTag                       string `yaml:"myriagent_image_tag" default:"latest" env:"MYRIPLANE_MYRIAGENT_IMAGE_TAG" usage:"Image tag for MyriAgent"`
	MyriAgentImagePullSecret                string `yaml:"myriagent_image_pull_secret" default:"myrireg-pull-secret" env:"MYRIPLANE_MYRIAGENT_IMAGE_PULL_SECRET" usage:"Name of the image pull secret for MyriAgent"`
	MyriAgentImagePullPolicy                string `yaml:"myriagent_image_pull_policy" default:"Always" env:"MYRIPLANE_MYRIAGENT_IMAGE_PULL_POLICY" usage:"Image pull policy for MyriAgent"`
	MyriAgentImagePullSecretRefreshInterval string `yaml:"myriagent_image_pull_secret_refresh_interval" default:"24h" env:"MYRIPLANE_MYRIAGENT_IMAGE_PULL_SECRET_REFRESH_INTERVAL" usage:"Interval to refresh image pull secret" test:"$(validtimeduration)"`

	MyriAgentIncomingWorkersCount  int    `yaml:"myriagent_incoming_workers_count" default:"8" env:"MYRIPLANE_MYRIAGENT_INCOMING_WORKERS_COUNT" usage:"Number of incoming workers for MyriAgent"`
	MyriAgentOutgoingWorkersCount  int    `yaml:"myriagent_outgoing_workers_count" default:"4" env:"MYRIPLANE_MYRIAGENT_OUTGOING_WORKERS_COUNT" usage:"Number of outgoing workers for MyriAgent"`
	MyriAgentQueueSize             int    `yaml:"myriagent_queue_size" default:"256" env:"MYRIPLANE_MYRIAGENT_QUEUE_SIZE" usage:"Size of the queue for MyriAgent"`
	MyriAgentKeepalivePingInterval string `yaml:"myriagent_keepalive_ping_interval" default:"5s" env:"MYRIPLANE_MYRIAGENT_KEEPALIVE_PING_INTERVAL" usage:"Interval for keepalive ping of MyriAgent"`
	MyriAgentMaxRetryAttempts      int    `yaml:"myriagent_max_retry_attempts" default:"6" env:"MYRIPLANE_MYRIAGENT_MAX_RETRY_ATTEMPTS" usage:"Max retry attempts for MyriAgent"`
	MyriAgentQueueOutFilePath      string `yaml:"myriagent_queue_out_file_path" default:"/var/lib/myriagent/queue/out" env:"MYRIPLANE_MYRIAGENT_QUEUE_OUT_FILE_PATH" usage:"Path to the queue out file for MyriAgent"`
	MyriAgentQueueInFilePath       string `yaml:"myriagent_queue_in_file_path" default:"/var/lib/myriagent/queue/in" env:"MYRIPLANE_MYRIAGENT_QUEUE_IN_FILE_PATH" usage:"Path to the queue in file for MyriAgent"`
	MyriagentStatusUpdateInterval  string `yaml:"myriagent_status_update_interval" default:"30s" env:"MYRIPLANE_MYRIAGENT_STATUS_UPDATE_INTERVAL" usage:"Interval for status update of MyriAgent"`
	MyriagentHeartbeatInterval     string `yaml:"myriagent_heartbeat_interval" default:"10s" env:"MYRIPLANE_MYRIAGENT_HEARTBEAT_INTERVAL" usage:"Interval for heartbeat of MyriAgent"`

	// MyriAgent registry credentials (for creating secrets in hooks)
	MyriAgentRegistryUsername string `yaml:"myriagent_registry_username" env:"MYRIPLANE_MYRIAGENT_REGISTRY_USERNAME" usage:"Registry username for MyriAgent image pull secret"`
	MyriAgentRegistryPassword string `yaml:"myriagent_registry_password" env:"MYRIPLANE_MYRIAGENT_REGISTRY_PASSWORD" usage:"Registry password/token for MyriAgent image pull secret"`
	MyriAgentRegistryEmail    string `yaml:"myriagent_registry_email" env:"MYRIPLANE_MYRIAGENT_REGISTRY_EMAIL" usage:"Registry email for MyriAgent image pull secret"`

	MyriAgentNamespace string `yaml:"myriagent_namespace" default:"myrisys" env:"MYRIPLANE_MYRIAGENT_NAMESPACE" usage:"Namespace for MyriAgent deployment and resources"`

	// Default for MyriVcManagerRepoPath is myriplane's internal docker registry
	// {{VC_MANAGER}}
	MyriVcManagerImageName string `yaml:"myrivcmanager_image_name" default:"vc-manager" env:"MYRIPLANE_MYRIVCMANAGER_IMAGE_NAME" usage:"Image name for MyriVCManager"`
	// {{VC_MANAGER_TAG}}
	MyriVcManagerImageTag string `yaml:"myrivcmanager_image_tag" default:"latest" env:"MYRIPLANE_MYRIVCMANAGER_IMAGE_TAG" usage:"Image tag for MyriVCManager"`

	// {{VC_SYNCER}}
	MyriVcSyncerImageName string `yaml:"myrivcsyncer_image_name" default:"vc-syncer" env:"MYRIPLANE_MYRIVCSYNCER_IMAGE_NAME" usage:"Image name for MyriVcSyncer"`
	// {{VC_SYNCER_TAG}}
	MyriVcSyncerImageTag string `yaml:"myrivcsyncer_image_tag" default:"latest" env:"MYRIPLANE_MYRIVCSYNCER_IMAGE_TAG" usage:"Image tag for MyriVcSyncer"`

	// {{VN_AGENT}}
	MyriVnAgentImageName string `yaml:"myrivnagent_image_name" default:"vn-agent" env:"MYRIPLANE_MYRIVNAGENT_IMAGE_NAME" usage:"Image name for MyriVnAgent"`
	// {{VN_AGENT_TAG}}
	MyriVnAgentImageTag string `yaml:"myrivnagent_image_tag" default:"latest" env:"MYRIPLANE_MYRIVNAGENT_IMAGE_TAG" usage:"Image tag for MyriVnAgent"`
}

var tokenRefreshInterval time.Duration
var heartbeatInterval time.Duration
var keyDuration time.Duration
var clusterControllerReconcileTimer time.Duration
var initialDBConnectRetryInterval time.Duration
var dbTransactionTimeout time.Duration
var dbKeepAliveTime time.Duration
var dbKeepAliveTimeout time.Duration
var tenantVCCreationTimeout time.Duration
var vcTimeoutUntilMissing time.Duration
var vcTimeoutUntilDBPurge time.Duration
var vcTimeoutUntilReady time.Duration
var hookPauseBeforeHooks time.Duration
var defaultK8sAPITimeout time.Duration
var clusterDefaultK8sAPITimeout time.Duration
var vcDefaultK8sAPITimeout time.Duration
var dbMaintenanceInterval time.Duration
var vcDeletionTimeout time.Duration

var globalTunables Tunables

//var setupOk bool (unused) // used to track setup completion (see commented Tune() function)

//	func SetupTunables(node yaml.Node) (err error) {
//		globalTunables =
//		err = node.Decode(&globalTunables)
//		if err != nil {
//			return fmt.Errorf("error decoding tunables: %w", err)
//		}
//		err = conftagz.Process(nil, &globalTunables)
//		if err != nil {
//			return fmt.Errorf("error processing tunables: %w", err)
//		}
//		log.Debugf("Tunables: %+v", globalTunables)
//		setupOk = true
//		return
//	}
func SetupTunables(node yaml.Node) (err error) {
	err = node.Decode(&globalTunables)
	if err != nil {
		return fmt.Errorf("error decoding tunables: %w", err)
	}
	err = conftagz.Process(nil, &globalTunables)
	if err != nil {
		return fmt.Errorf("error processing tunables: %w", err)
	}
	log.Debugf("Tunables: %+v", globalTunables)
	ret, err := time.ParseDuration(globalTunables.TokenRefreshInterval)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	tokenRefreshInterval = ret
	ret, err = time.ParseDuration(globalTunables.HeartbeatInterval)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	heartbeatInterval = ret
	ret, err = time.ParseDuration(globalTunables.KeyDuration)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	keyDuration = ret
	ret, err = time.ParseDuration(globalTunables.ClusterControllerReconcileTimer)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	clusterControllerReconcileTimer = ret
	ret, err = time.ParseDuration(globalTunables.InitialDBConnectRetryInterval)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	initialDBConnectRetryInterval = ret
	ret, err = time.ParseDuration(globalTunables.DBTransactionTimeout)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	dbTransactionTimeout = ret
	ret, err = time.ParseDuration(globalTunables.DBKeepAliveTime)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	dbKeepAliveTime = ret
	ret, err = time.ParseDuration(globalTunables.DBKeepAliveTimeout)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	dbKeepAliveTimeout = ret
	tenantVCCreationTimeout, err = time.ParseDuration(globalTunables.TenantVCCreationTimeout)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	dbMaintenanceInterval, err = time.ParseDuration(globalTunables.DBMaintenanceInterval)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	vcTimeoutUntilMissing, err = time.ParseDuration(globalTunables.VCTimeoutUntilMissing)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	vcTimeoutUntilDBPurge, err = time.ParseDuration(globalTunables.VCTimeoutUntilDBPurge)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	vcTimeoutUntilReady, err = time.ParseDuration(globalTunables.VCTimeoutUntilReady)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	hookPauseBeforeHooks, err = time.ParseDuration(globalTunables.DefaultPauseBeforeHooks)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	defaultK8sAPITimeout, err = time.ParseDuration(globalTunables.DefaultK8sAPITimeout)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	if globalTunables.VCDefaultK8sAPITimeout != "" {
		defaultK8sAPITimeout, err = time.ParseDuration(globalTunables.VCDefaultK8sAPITimeout)
		if err != nil {
			panic(err)
		}
	}
	if globalTunables.ClusterDefaultK8sAPITimeout != "" {
		clusterDefaultK8sAPITimeout, err = time.ParseDuration(globalTunables.ClusterDefaultK8sAPITimeout)
		if err != nil {
			panic(err)
		}
	} else {
		clusterDefaultK8sAPITimeout = defaultK8sAPITimeout
	}
	if globalTunables.VCDefaultK8sAPITimeout != "" {
		defaultK8sAPITimeout, err = time.ParseDuration(globalTunables.VCDefaultK8sAPITimeout)
		if err != nil {
			panic(err)
		}
	} else {
		vcDefaultK8sAPITimeout = defaultK8sAPITimeout
	}
	vcDeletionTimeout, err = time.ParseDuration(globalTunables.VCDeletionTimeout)
	if err != nil {
		// shoul never happen
		panic(err)
	}
	// setupOk = true (ci-lint error as its not being used currently)
	return
}

// func Tune() *Tunables {
// 	if !setupOk {
// 		log.Errorf("tunables not setup")
// 	}
// 	return globalTunables
// }

// DumpTunables returns the tunables as a yaml string
func DumpTunables() (ret string) {
	var err error
	buf, err := yaml.Marshal(&globalTunables)
	if err != nil {
		return fmt.Sprintf("error marshalling tunables: %v", err)
	}
	ret = string(buf)
	return ret
}

func TokenRefreshInterval() time.Duration {
	return tokenRefreshInterval
}

func HeartbeatInterval() time.Duration {
	return heartbeatInterval
}

func KeyDuration() time.Duration {
	return keyDuration
}

func NumberOfTokenKeys() int {
	return globalTunables.NumberOfTokenKeys
}

func VcClusterVersion() string {
	if len(globalTunables.VcClusterVersion) > 0 {
		return globalTunables.VcClusterVersion
	} else {
		return VC_CLUSTER_VERSION_NAME_DEFAULT
	}
}

func Crd1MultitenancyProvider() string {
	if len(globalTunables.Crd1MultitenancyProvider) > 0 {
		return globalTunables.Crd1MultitenancyProvider
	} else {
		return CRD_MULTITENANCY_CLUSTERVERSION
	}
}

func Crd2MultitenancyProvider() string {
	if len(globalTunables.Crd2MultitenancyProvider) > 0 {
		return globalTunables.Crd2MultitenancyProvider
	} else {
		return CRD_MULTITENANCY_VIRTUALCLUSTER
	}
}

func GetSubstMapForDeployments(myrireg string, regcred string) map[string]string {
	return map[string]string{
		"MYRIREGISTRY":             myrireg, // config.GetConfig().RegistryHostname,
		"VC_MANAGER":               GetMyriVcManagerImageName(),
		"VC_MANAGER_TAG":           GetMyriVcManagerImageTag(),
		"VC_SYNCER":                GetMyriVcSyncerImageName(),
		"VC_SYNCER_TAG":            GetMyriVcSyncerImageTag(),
		"VN_AGENT":                 GetMyriVnAgentImageName(),
		"VN_AGENT_TAG":             GetMyriVnAgentImageTag(),
		"MYRIAGENT":                GetMyriAgentImageName(),
		"MYRIAGENT_TAG":            GetMyriAgentImageTag(),
		"MYRIREGISTRY_CREDENTIALS": regcred,
	}
}

// MultitenancyProviderDeployment returns the deployment configuration for the multitenancy provider.
// Provide 'myrireg' as the internal registry hostname for myriplane.
func MultitenancyProviderDeployment(myrireg string, regcred string) (ret string, err error) {
	if len(globalTunables.MultitenancyProviderDeployment) > 0 {
		ret = globalTunables.MultitenancyProviderDeployment
	} else {
		if globalTunables.UseDebugMultitenancyProvider {
			ret = MULTITENANCY_COMPONENTS_DEBUG
		} else {
			ret = MULTITENANCY_COMPONENTS
		}
	}
	ret, err = conftools.SubstConfVars(ret, GetSubstMapForDeployments(utils.GetFirstInCommaDelimitedString(myrireg), regcred))
	return
}

func DefaultK8sAPITimeout() time.Duration {
	return defaultK8sAPITimeout
}

func GetVCDeletionTimeout() time.Duration {
	return vcDeletionTimeout
}

func DefaultK8sAPITimeoutForCluster() time.Duration {
	return clusterDefaultK8sAPITimeout
}

func DefaultK8sAPITimeoutForVC() time.Duration {
	return vcDefaultK8sAPITimeout
}

func HaveClusterVersionSpec() (bool, string) {
	name, err := GetClusterVersionNameFromYaml(GetMyriVCClusterVersionSpec())
	if err != nil {
		log.Errorf("error parsing cluster version spec: %v", err)
		return false, ""
	} else {
		log.Debugf("looking for cluster version spec: %v", name)
		return VcClusterVersion() == name, name
	}
}

func VcAPIServerSvcName() string {
	return globalTunables.VcAPIServerSvcName
}

func PollStsPeriodSec() int64 {
	return globalTunables.PollStsPeriodSec
}

func PollStsTimeoutSec() int64 {
	return globalTunables.PollStsTimeoutSec
}

func ClusterControllerWorkers() int {
	return globalTunables.ClusterControllerWorkers
}

func WorkflowControllerWorkers() int {
	return globalTunables.WorkflowControllerWorkers
}

func ClusterControllerQueueSize() int {
	return globalTunables.ClusterControllerQueueSize
}

// func VirtualClusterControllerWorkers() int {
// 	return globalTunables.VirtualClusterControllerWorkers
// }

func DeployControllerWorkers() int {
	return globalTunables.DeployControllerWorkers
}

func TenantControllerWorkers() int {
	return globalTunables.TenantControllerWorkers
}

func VCControllerWorkers() int {
	return globalTunables.VCControllerWorkers
}

func GetClusterControllerReconcileTimer() time.Duration {
	return clusterControllerReconcileTimer
}

func GetInitialDBConnectRetryInterval() time.Duration {
	return initialDBConnectRetryInterval
}

func GetInitialDBConnectRetryCount() int {
	return globalTunables.InitialDBConnectRetryCount
}

func GetInitialDBIgnoreFailures() bool {
	return globalTunables.InitialDBIgnoreFailures
}

func GetDBTransactionTimeout() time.Duration {
	return dbTransactionTimeout
}

func GetDBKeepAliveTime() time.Duration {
	return dbKeepAliveTime
}

func GetDBKeepAliveTimeout() time.Duration {
	return dbKeepAliveTimeout
}

func GetDBMaintenanceInterval() time.Duration {
	return dbMaintenanceInterval
}

func GetMaxContactFailureEvents() int {
	return globalTunables.MaxContactFailureEvents
}

func GetMaxEventHistory() int {
	return globalTunables.MaxEventHistory
}

func GetAPIRequestQueueSize() int {
	return globalTunables.APIRequestQueueSize
}

func GetInformerWatchBufferSize() int {
	if globalTunables.InformerWatchBufferSize <= 0 {
		return 100 // default
	}
	return globalTunables.InformerWatchBufferSize
}

func GetMyriVCClusterVersionSpec() string {
	if len(globalTunables.MyriVCClusterVersionSpec) > 0 {
		return globalTunables.MyriVCClusterVersionSpec
	} else {
		return DEFAULT_MYRIVC_CLUSTER_VERSION_SPEC
	}
}

func GetDefaultClusterNamespaceForVC() string {
	return globalTunables.DefaultClusterNamespaceForVC
}

func GetDefaultDomainForVC() string {
	return globalTunables.DefaultDomainForVC
}

func GetDefaultPKIInDaysForVC() int64 {
	return globalTunables.DefaultPKIInDaysForVC
}

func GetQueuedVCCreationsPerCluster() int {
	return globalTunables.QueuedVCCreationsPerCluster
}

func GetAllowedTransparentMetaPrefixes() []string {
	return globalTunables.AllowedTransparentMetaPrefixes
}

func GetTenantVCCreationTimeout() time.Duration {
	return tenantVCCreationTimeout
}

func GetVCTimeoutUntilMissing() time.Duration {
	return vcTimeoutUntilMissing
}

func GetVCTimeoutUntilDBPurge() time.Duration {
	return vcTimeoutUntilDBPurge
}
func GetVCTimeoutUntilReady() time.Duration {
	return vcTimeoutUntilReady
}
func GetMyriGlobalDBPrefix() string {
	return globalTunables.MyriGlobalDBPrefix
}
func GetHostsIndexBaseKey() string {
	return globalTunables.HostsIndexBaseKey
}
func GetVcIndexBaseKey() string {
	return globalTunables.VcIndexBaseKey
}
func GetMetaDeploymentBaseIndexKey() string {
	return globalTunables.MetaDeploymentBaseIndexKey
}
func GetTenantBaseIndexKey() string {
	return globalTunables.TenantBaseIndexKey
}
func GetUserBaseIndexKey() string {
	return globalTunables.UserBaseIndexKey
}
func GetTrackedK8SObjBaseIndexKey() string {
	return globalTunables.TrackedK8SObjBaseIndexKey
}
func GetRootUserKey() string {
	return globalTunables.RootUserKey
}
func GetMyriLastStartKey() string {
	return globalTunables.MyriLastStartKey
}
func GetMyriLeaderElectionKey() string {
	return globalTunables.MyriLeaderElectionKey
}
func GetApiReqBaseIndexKey() string {
	return globalTunables.ApiReqBaseIndexKey
}
func GetTokenJWTBaseKey() string {
	return globalTunables.TokenJWTBaseKey
}
func GetRootHashKey() string {
	return globalTunables.RootHashKey
}
func GetHookBaseIndexKey() string {
	return globalTunables.HookBaseIndexKey
}

func GetClusterAgentMapBaseKey() string {
	return globalTunables.ClusterAgentMapBaseKey
}
func GetPauseBeforeHooks() time.Duration {
	return hookPauseBeforeHooks
}

func GetRoleBaseIndexKey() string {
	return globalTunables.RoleBaseIndexKey
}
func GetMyriAgentFullImage() string {
	return globalTunables.MyriAgentImageRegistry + "/" + globalTunables.MyriAgentImageName + ":" + globalTunables.MyriAgentImageTag
}
func GetMyriAgentImagePullSecret() string {
	return globalTunables.MyriAgentImagePullSecret
}

func GetMyriAgentImageRegistry() string {
	return globalTunables.MyriAgentImageRegistry
}

// GetMyriAgentRegistryUsername returns the registry username
func GetMyriAgentRegistryUsername() string {
	return globalTunables.MyriAgentRegistryUsername
}

// GetMyriAgentRegistryPassword returns the registry password/token
func GetMyriAgentRegistryPassword() string {
	return globalTunables.MyriAgentRegistryPassword
}

// GetMyriAgentRegistryEmail returns the registry email
func GetMyriAgentRegistryEmail() string {
	return globalTunables.MyriAgentRegistryEmail
}

// GetMyriAgentIncomingWorkersCount returns the number of incoming workers for MyriAgent
func GetMyriAgentIncomingWorkersCount() int {
	return globalTunables.MyriAgentIncomingWorkersCount
}

// GetMyriAgentOutgoingWorkersCount returns the number of outgoing workers for MyriAgent
func GetMyriAgentOutgoingWorkersCount() int {
	return globalTunables.MyriAgentOutgoingWorkersCount
}

// GetMyriAgentQueueSize returns the size of the queue for MyriAgent
func GetMyriAgentQueueSize() int {
	return globalTunables.MyriAgentQueueSize
}

// GetMyriAgentKeepalivePingInterval returns the interval for keepalive ping of MyriAgent
func GetMyriAgentKeepalivePingInterval() time.Duration {
	interval, err := time.ParseDuration(globalTunables.MyriAgentKeepalivePingInterval)
	if err != nil {
		log.Errorf("error parsing keepalive ping interval: %v", err)
		return 0
	}
	return interval
}

// GetMyriAgentMaxRetryAttempts returns the max retry attempts for MyriAgent
func GetMyriAgentMaxRetryAttempts() int {
	return globalTunables.MyriAgentMaxRetryAttempts
}

// GetMyriAgentQueueOutFilePath returns the path to the queue out file for MyriAgent
func GetMyriAgentQueueOutFilePath() string {
	return globalTunables.MyriAgentQueueOutFilePath
}

// GetMyriAgentQueueInFilePath returns the path to the queue in file for MyriAgent
func GetMyriAgentQueueInFilePath() string {
	return globalTunables.MyriAgentQueueInFilePath
}

// GetMyriAgentStatusUpdateInterval returns the interval for status update of MyriAgent
func GetMyriAgentStatusUpdateInterval() time.Duration {
	interval, err := time.ParseDuration(globalTunables.MyriagentStatusUpdateInterval)
	if err != nil {
		log.Errorf("error parsing status update interval: %v", err)
		return 0
	}
	return interval
}

// GetMyriAgentHeartbeatInterval returns the interval for heartbeat of MyriAgent
func GetMyriAgentHeartbeatInterval() time.Duration {
	interval, err := time.ParseDuration(globalTunables.MyriagentHeartbeatInterval)
	if err != nil {
		log.Errorf("error parsing heartbeat interval: %v", err)
		return 0
	}
	return interval
}

// GetMyriAgentDockerConfigJSON returns the base64 encoded Docker config JSON
// This creates the .dockerconfigjson data for the Kubernetes secret
func GetMyriAgentDockerConfigJSON() string {
	registry := GetMyriAgentImageRegistry()
	username := GetMyriAgentRegistryUsername()
	password := GetMyriAgentRegistryPassword()
	email := GetMyriAgentRegistryEmail()

	if registry == "" || username == "" || password == "" {
		return ""
	}

	// Use only the first registry hostname (in case of comma-separated list)
	registryHost := utils.GetFirstInCommaDelimitedString(registry)

	// Create Docker config JSON structure
	dockerConfig := map[string]any{
		"auths": map[string]any{
			registryHost: map[string]any{
				"username": username,
				"password": password,
			},
		},
	}

	// Add email if provided
	if email != "" {
		if auth, ok := dockerConfig["auths"].(map[string]any); ok {
			if registryAuth, ok := auth[registryHost].(map[string]any); ok {
				registryAuth["email"] = email
			}
		}
	}

	// Convert to JSON and base64 encode
	jsonData, err := json.Marshal(dockerConfig)
	if err != nil {
		log.Errorf("error marshaling docker config JSON: %v", err)
		return ""
	}

	return base64.StdEncoding.EncodeToString(jsonData)
}

func GetMyriAgentNamespace() string {
	return globalTunables.MyriAgentNamespace
}

func GetMyriAgentImageName() string {
	return globalTunables.MyriAgentImageName
}

func GetMyriAgentImageTag() string {
	return globalTunables.MyriAgentImageTag
}

func GetMyriAgentImagePullPolicy() string {
	return globalTunables.MyriAgentImagePullPolicy
}

func GetMyriVcSyncerImageName() string {
	return globalTunables.MyriVcSyncerImageName
}

func GetMyriVcSyncerImageTag() string {
	return globalTunables.MyriVcSyncerImageTag
}

func GetMyriVcManagerImageName() string {
	return globalTunables.MyriVcManagerImageName
}

func GetMyriVcManagerImageTag() string {
	return globalTunables.MyriVcManagerImageTag
}

func GetMyriVnAgentImageName() string {
	return globalTunables.MyriVnAgentImageName
}

func GetMyriVnAgentImageTag() string {
	return globalTunables.MyriVnAgentImageTag
}

// The MyriagentImageRegistry only holds significance , when it is explicitly set to a value other than default
// This function makes sure that the MyriagentImageRegistry follows the value of registry_hostname , if not set
func SetMyriagentRegistryName(registryHostName string) {
	defaultMyriAgentHostRegistry := "myrireg.local"
	if globalTunables.MyriAgentImageRegistry == defaultMyriAgentHostRegistry && registryHostName != defaultMyriAgentHostRegistry {
		log.Debugf("MyriagentImageRegistry not set so overriding it with registry_hostname= %v", registryHostName)
		globalTunables.MyriAgentImageRegistry = registryHostName
	}
}
