// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package config

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/cbroglie/mustache"
	"github.com/myriplane/config/conftools"
	loglib "github.com/myriplane/log"
	"go.izuma.io/conftagz"
)

const templateConfigMyritctl = `api_url: "{{api_url}}"
log_level: "{{log_level}}"
`

func GenerateMyrictlInitConfig() (ret string, err error) {
	_, err = mustache.ParseStringRaw(templateConfigMyritctl, true)
	if err != nil {
		logconfig.Errorf("Error parsing template: %v", err)
		return
	}

	ret, err = mustache.Render(templateConfigMyritctl, map[string]string{
		"api_url":   globalCtlConfig.APIUrl,
		"log_level": "info",
	})
	if err != nil {
		logconfig.Errorf("Error generating example config: %v", err)
	}
	return
}

// type ConfigFiles struct {
// 	ConfPath string `env:"MYRIPLANE_CONF_PATH" cflag:"conf,c" default:"/etc/myriplane/config.yaml" usage:"Path to the configuration file." cobra:"root,persistent"`
// }

type ConfigFilesCtl struct {
	ConfPath string `env:"MYRIAGENT_CONF_PATH" cflag:"conf,c" default:"{{env:HOME}}/.myri/myrictl.yaml" usage:"Path to the configuration file." cobra:"root,persistent"`
}

type CtlConfig struct {
	ServerCertPath     string          `yaml:"apiserver_cert" env:"MYRIPLANE_APISERVER_CERT" cflag:"api-cert" usage:"Path to the server certificate (if required)" cobra:"root,persistent"`
	APIUrl             string          `yaml:"api_url" env:"MYRIPLANE_API_URL" test:"~.+" cflag:"api-url" usage:"URL of the myriplane API" cobra:"root,persistent"`
	Debug              bool            `yaml:"debug" env:"MYRIPLANE_DEBUG" cflag:"debug,d" usage:"Print debug output. Noisy. Will also set log output to debug automatically." cobra:"root,persistent"`
	DebugLevel         int             `yaml:"debug_level" env:"MYRIPLANE_DEBUG_LEVEL" cflag:"debuglevel,D" usage:"Debug level, 1 or higher." cobra:"root,persistent"`
	Verbose            int             `yaml:"verbose1" env:"MYRIPLANE_VERBOSE1" cflag:"verbose,v" usage:"Print additional output." cobra:"root,persistent"`
	Color              bool            `yaml:"color" env:"MYRIPLANE_COLOR" cflag:"color" usage:"Enable colorized output" cobra:"root,persistent"`
	LogLevel           string          `yaml:"log_level" env:"MYRIPLANE_LOG_LEVEL" cflag:"log-level" default:"info" usage:"Log level" cobra:"root,persistent"`
	InsecureSkipVerify bool            `yaml:"insecure_skip_verify" env:"MYRICTL_INSECURE_SKIP_VERIFY" cflag:"insecure" usage:"Skip SSL verification on communication with myriplane" cobra:"root,persistent"`
	Token              string          `yaml:"token" env:"MYRICTL_TOKEN"`
	TokenAdmin         string          `yaml:"token_admin" env:"MYRICTL_ADMIN_TOKEN"`
	SetShell           string          `yaml:"set_shell" env:"MYRICTL_SET_SHELL" usage:"Set the shell path to use when starting a sub-shell. Should be an absolute path." cflag:"shell" cobra:"root,persistent"`
	Auths              []ProviderLogin `yaml:"auths"`
}

type CtlRunOpts struct {
	LoginAdmin              bool   `cflag:"admin" usage:"Use admin user context" cobra:"root,persistent"`
	WithClientId            string `cflag:"with-client-id" usage:"Use a specific client ID for the login" cobra:"login"`
	AsTenant                string `cflag:"astenant" env:"MYRICTL_ASTENANT" usage:"Run command for / as a specific tenant(s) - must be admin or have admin permissions" cobra:"root,persistent"`
	AsUser                  string `cflag:"asuser" env:"MYRICTL_ASUSER" usage:"Run as a specific user, previously logged in. Cannot be used with --admin" cobra:"root,persistent"`
	LoginProvider           string `cflag:"provider" usage:"Use a specific provider for the login - this is the unique name of the provider" cobra:"login"`
	LoginType               string `cflag:"logintype" default:"password" usage:"Use a specific type of login. 'password' or 'redirectcode'" cobra:"login"`
	Timeout                 int    `env:"MYRICTL_TIMEOUT" cflag:"timeout,t" default:"10" usage:"Timeout for the request in seconds" cobra:"login"`
	UseSubnet               bool   `yaml:"use_subnet" env:"MYRICTL_USE_SUBNET" cflag:"subnet" usage:"Use a specific subnet for the cluster" cobra:"new-cluster-template"`
	GrpcIfPossible          bool   `yaml:"grpc_if_possible" env:"MYRICTL_GRPC_IF_POSSIBLE" cflag:"grpc,g" usage:"Use gRPC if possible" cobra:"root,persistent"`
	HashFromStdin           bool   `cflag:"hash-from-stdin,i" usage:"Read the root user hash from stdin" cobra:"login"`
	EnableGrpcServiceConfig bool   `env:"MYRICTL_ENABLE_GRPC_SVC_CONFIG" cflag:"grpc-service-config" usage:"Enable gRPC service config" cobra:"root,persistent"`
	OverwriteClusterInfo    string `cflag:"overwrite" usage:"Overwrite cluster info" cobra:"import-cluster"`
	MultipleHostSupport     bool   `cflag:"multiple-hosts" usage:"Support multiple API servers on import" cobra:"import-cluster"`
	DontVerifyOnImport      bool   `cflag:"dont-verify-import" usage:"Don't verify the cluster by checking API connectivity on import" cobra:"import-cluster"`
	ClusterName             string `cflag:"cluster-name" usage:"Override the cluster name during import" cobra:"import-cluster"`
	KubeconfigExportOut     string `cflag:"cluster-name" usage:"Where to write out exported kubeconfig files" cobra:"export-tenant-kubeconfig"`
	Force                   bool   `cflag:"force" usage:"Force the command - bypasses usual requirements but can break things" cobra:"delete-tenant,delete-cluster,delete,apply"`
	Wide                    bool   `cflag:"wide" usage:"Wide output" cobra:"root,persistent"`
	OrphanVc                bool   `cflag:"orphanvcs" usage:"Allow orphaned virtual clusters (where no owning tenant exists)" cobra:"delete-tenant,delete,apply"`
	OutputDir               string `cflag:"outdir,o" usage:"Output directory" cobra:"export-tenant-kubeconfig"`
	AsJson                  bool   `cflag:"json" usage:"Output as JSON" cobra:"list-md"`
	Pretend                 bool   `cflag:"pretend" usage:"Don't actually do anything, just pretend to (i.e. don't send command)" cobra:"root,persistent"`
	Reconcile               bool   `cflag:"reconcile" usage:"Reconcile tenant VC associations (detaches VCs omitted from manifest)" cobra:"apply"`
	Prune                   bool   `cflag:"prune" usage:"Delete sole-owned detached VCs (requires --reconcile)" cobra:"apply"`
	Tenant                  string `cflag:"tenant" usage:"Run command for / as a specific tenant(s). Comman separated list of tenant names or IDs" cobra:"root,persistent"`
	Filter                  string `cflag:"filter" usage:"Some commands support a filter. Examples: vc=myvc1,md=myapp1 or vc=vca1*,md=db*" cobra:"root,persistent"`
	UserEmail               string `cflag:"email" usage:"User email" cobra:"create-user,delete-user"`
	UserIdentity            string `cflag:"identity" usage:"User identity" cobra:"create-user,delete-user"`
	UserDisplayName         string `cflag:"displayname" usage:"User display name" cobra:"create-user"`
	UserRoles               string `cflag:"roles" usage:"User roles" cobra:"create-user"`
	UserTenantRoles         string `cflag:"tenant-roles" usage:"User tenant roles" cobra:"create-user"`
	UserHash                string `env:"MYRICTL_USER_HASH_ARG" cflag:"user-hash" usage:"User hash" cobra:"create-user"`
	// if used will make the hash for you using Argon2 hash
	UserPassword string `env:"MYRICTL_USER_PASSWORD_ARG" cflag:"user-password" usage:"User password" cobra:"create-user"`
}

// user to store one or more user tokens in the config file
type ProviderLogin struct {
	Provider  string `yaml:"provider"`  // the provider name
	Token     string `yaml:"token"`     // the token for the provider
	UserName  string `yaml:"username"`  // the username for the provider
	Alias     string `yaml:"alias"`     // an alias for the username, if for instance the username is difficult to type on the CLI
	LoginType string `yaml:"logintype"` // the type of login to use - 'password' or 'redirectcode' - optional. If not set default is pass
}

var globalCtlConfig *CtlConfig
var globalCtlConfigFiles ConfigFilesCtl
var globalCtlRunOpts CtlRunOpts

// if any errors ocourred during reading or processing the config
var globalCtlConfigReadErr error
var globalCtlConfigProcessErr error

func postProcessString(defaultval string) string {
	ret, err := conftools.SubstConfVars(defaultval, nil)
	if err != nil {
		logconfig.Errorf("Error in postProcessString: %v", err)
		os.Exit(2)
	}
	return ret
}

var conftagopts *conftagz.ConfTagOpts

var log *loglib.TaggedLogger
var logconfig *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("CONFIG", "Configuration subsystem")
	logconfig = log
	conftagopts = &conftagz.ConfTagOpts{
		DefaultOpts: &conftagz.DefaultFieldSubstOpts{
			PostProcessDefaultString: postProcessString,
		},
	}
}

var configPath string

func GetReadCtlConfigPath() string {
	return configPath
}

func readCtlConfig(fpath string) (*CtlConfig, error) {
	if globalCtlConfig == nil {
		return nil, fmt.Errorf("was config.PreProcess called?")
	}
	submap := map[string]string{}
	// Read the YAML file into cfg
	err := readYAMLAndSubst(fpath, globalCtlConfig, submap, true)
	if err != nil {
		return nil, fmt.Errorf("error reading config at %s: %+v", fpath, err) // Return error if reading or unmarshaling fails
	}
	configPath = fpath
	return globalCtlConfig, nil // Return the config struct and nil error if successful
}

func GetCtlConfigFiles() *ConfigFilesCtl {
	return &globalCtlConfigFiles // Return the config struct
}

func GetCtlConfig() *CtlConfig {
	return globalCtlConfig // Return the global config struct
}

func PreProcessCtlConfigFiles() (err error) {
	// this just sets up some defaults
	// so our default strings in the sruct tags ('default') will work
	// i.e. where they sub for the env vars in places
	// end

	err = conftagz.PreProcessCobraFlags(&globalCtlConfigFiles, nil)
	return
}

// Should be called before parsing flags.
// This adds all flags from the config struct into cobra
// so that when we parse flags the struct's fields will be populated
func PreProcessCtlConfig() (err error) {
	globalCtlConfig = &CtlConfig{} // Initialize the config struct
	err = conftagz.PreProcessCobraFlags(globalCtlConfig, nil)
	return
}
func PreProcessCtlRunConfig() (err error) {
	err = conftagz.PreProcessCobraFlags(&globalCtlRunOpts, nil)
	return
}

func SetConfigStatusReadErr(readerr error) {
	globalCtlConfigReadErr = readerr
}

func SetConfigStatusProcessErr(processerr error) {
	globalCtlConfigProcessErr = processerr
}

// returns: error reading config, error processing config
func GetCtlConfigStatus() (error, error) {
	return globalCtlConfigReadErr, globalCtlConfigProcessErr
}

func GetCtlRuntimeConfig() *CtlRunOpts {
	return &globalCtlRunOpts
}

func WasCtlConfigReadErr(anerr error) bool {
	return strings.HasPrefix(anerr.Error(), "error reading config")
}

func ProcessCtlConfig() (err error) {
	err = conftagz.Process(conftagopts, &globalCtlConfigFiles)
	if err != nil {
		// this should not happen
		logconfig.Errorf("Conf path error: %v\n", err)
		os.Exit(2)
	}
	_, err = readCtlConfig(globalCtlConfigFiles.ConfPath)
	// config can be accessed with config.GetConfig()
	if err != nil {
		SetConfigStatusReadErr(err)
	} else {
		err = conftagz.Process(conftagopts, GetCtlConfig())
		SetConfigStatusProcessErr(err)
	}
	err = conftagz.Process(conftagopts, &globalCtlRunOpts)
	if err != nil {
		logconfig.Errorf("Error processing runtime config: %v", err)
		os.Exit(2)
	}
	// unify the debug and debug_level flags. you dont have to set both.
	if globalCtlConfig.Debug {
		if globalCtlConfig.DebugLevel < 1 {
			globalCtlConfig.DebugLevel = 1
		}
	}
	if globalCtlConfig.DebugLevel > 0 {
		globalCtlConfig.Debug = true
	}
	return
}

// a convenience function to report and exit if there was an error reading or processing the config
func ReportAndExitOnInvalidConfig() {
	if globalCtlConfigReadErr != nil {
		logconfig.Errorf("Error reading config: %v", globalCtlConfigReadErr)
		os.Exit(2)
	}
	if globalCtlConfigProcessErr != nil {
		logconfig.Errorf("Error processing config: %v", globalCtlConfigProcessErr)
		os.Exit(2)
	}
}

// returns an API path based on the config
func CtlAPIPath(pieces ...string) string {
	return fmt.Sprintf("%s/%s", globalCtlConfig.APIUrl, path.Join(pieces...))
}

func CtlBaseURL() string {
	u, err := url.Parse(globalCtlConfig.APIUrl)
	if err != nil {
		logconfig.Errorf("Error parsing API URL: %v", err)
	}
	return u.Scheme + "://" + u.Host
}
