// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package app

import (
	tunables "github.com/myriplane/pkg/apitunables/v1"
)

const (
// // prefix used for every key stored in the storage system
// MYRI_PREFIX = "myriplane"
// // where we store the hash of the root user
// // there can only be one root user - and it stored differently than normal users
// // the root user hash is pulled form the config YAML and is checked / rewritten on every
// // server start
// ROOTHASH_KEY = "roothash"
// // where we store the rotating keys used to encrypt the JWT tokens
// TOKEN_JWTKEYS_KEY        = "tokenkeys"
// APIREQ_KEYS              = "apireqkeys"
// MYRI_LEADER_ELECTION_KEY = "leader"
// MYRI_LAST_START_KEY      = "laststart"
// // where we store hosts (cluster names) indexes and values
// HOSTS_INDEX_BASE_KEY          = "hostsindex"
// VC_INDEX_BASE_KEY             = "virtclusters"
// METADEPLOYMENT_BASE_INDEX_KEY = "metadeploys"
// TENANT_BASE_INDEX_KEY         = "tenants"

// ROOT_USER_KEY = "rootuser"
)

func (app *App) GetRootUserHashKey() string {
	return tunables.GetRootHashKey()
}

func (app *App) GetRootUserKey() string {
	return tunables.GetRootUserKey()
}

func (app *App) GetTokenJWTBaseKey() string {
	return tunables.GetTokenJWTBaseKey()
}

func (app *App) GetAPIReqBaseKey() string {
	return tunables.GetApiReqBaseIndexKey()
}

func (app *App) GetLeaderElectionKey() string {
	return tunables.GetMyriLeaderElectionKey()
}

func (app *App) GetMyriLastStartKey() string {
	return tunables.GetMyriLastStartKey()
}

func (app *App) GetHostsIndexBaseKey() string {
	return tunables.GetHostsIndexBaseKey()
}

func (app *App) GetVcIndexBaseKey() string {
	return tunables.GetVcIndexBaseKey()
}

func (app *App) GetMetaDeploymentBaseIndexKey() string {
	return tunables.GetMetaDeploymentBaseIndexKey()
}

func (app *App) GetTenantBaseIndexKey() string {
	return tunables.GetTenantBaseIndexKey()
}

func (app *App) GetUserBaseIndexKey() string {
	return tunables.GetUserBaseIndexKey()
}

func (app *App) GetRoleBaseIndexKey() string {
	return tunables.GetRoleBaseIndexKey()
}

func (app *App) GetRegistryBaseKey() string {
	return "registry"
}

func (app *App) GetRegistryCredsSubKey() string {
	return "creds"
}

func (app *App) GetRegistryPublishedArtifactsSubKey() string {
	return "published"
}

func (app *App) GetRegistryArtifactsSubKey() string {
	return "artifacts"
}
