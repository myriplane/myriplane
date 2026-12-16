// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package hooks

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strings"

	"github.com/alphadose/haxmap"
	"github.com/myriplane/config"
	"github.com/myriplane/config/conftools"
	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	ctltools "github.com/myriplane/pkg/controller/tools"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("HOOKMG", "Hooks Manager")
}

type HookCache struct {
	byIdMap *haxmap.Map[string, *apiobjects.Hook]
}

func NewHookCache() *HookCache {
	return &HookCache{
		byIdMap: haxmap.New[string, *apiobjects.Hook](),
	}
}

type AddonMeta struct {
	ClusterLabelRequired string
	TransparentPrefixes  []string
}

// The Hooks manager is a singleton which does not require any configuration.
// It is used to manage hooks and provide access in a thread-safe manner.
type Mgr struct {
	// take in static objects - a list of hooks
	// merege them with any hook in the db - take static hooks as winner

	cacheByFuncType           *haxmap.Map[string, *HookCache]
	addonMetadata             map[string]*AddonMeta
	globalTransparentPrefixes []string
}

var singleton *Mgr

func Ctl() *Mgr {
	if singleton == nil {
		singleton = &Mgr{
			cacheByFuncType:           haxmap.New[string, *HookCache](),
			addonMetadata:             make(map[string]*AddonMeta),
			globalTransparentPrefixes: make([]string, 0),
		}
	}

	return singleton
}

func mergeHookWithStored(inhook *apiobjects.Hook, storedhook *apiobjects.Hook) (outhook *apiobjects.Hook, err error) {

	if inhook == nil {
		if storedhook == nil {

			return nil, fmt.Errorf("can't merge nil hook with nil stored hook")
		}
		return storedhook, nil
	}
	if storedhook == nil {
		return inhook, nil
	}

	outhook = storedhook

	if inhook.Id != storedhook.Id {
		err = fmt.Errorf("can't merge hooks with different ids")
		return
	}

	if inhook.Ftype != storedhook.Ftype {
		err = fmt.Errorf("can't merge hooks with different types")
		return
	}

	acttype := inhook.GetAction()
	storedtype := storedhook.GetAction()

	switch acttype.(type) {
	case *apiobjects.Hook_HelmAction:
		inhelm := acttype.(*apiobjects.Hook_HelmAction)
		storedhelm := storedtype.(*apiobjects.Hook_HelmAction)
		storedhelm.HelmAction.Chart = inhelm.HelmAction.Chart

	case *apiobjects.Hook_K8SAction:
		ink8s := acttype.(*apiobjects.Hook_K8SAction)
		storedk8s := storedtype.(*apiobjects.Hook_K8SAction)
		storedk8s.K8SAction.YamlDoc = ink8s.K8SAction.YamlDoc
		storedk8s.K8SAction.File = ink8s.K8SAction.File

	case *apiobjects.Hook_ScriptAction:
		inscript := acttype.(*apiobjects.Hook_ScriptAction)
		storedscript := storedtype.(*apiobjects.Hook_ScriptAction)
		storedscript.ScriptAction.Script = inscript.ScriptAction.Script
		storedscript.ScriptAction.UndoScript = inscript.ScriptAction.UndoScript

	case *apiobjects.Hook_ShellAction:
		inshell := acttype.(*apiobjects.Hook_ShellAction)
		storedshell := storedtype.(*apiobjects.Hook_ShellAction)
		storedshell.ShellAction.Command = inshell.ShellAction.Command
		storedshell.ShellAction.UndoCommand = inshell.ShellAction.UndoCommand

	default:
		fmt.Println("Unknown hook action")
		return nil, fmt.Errorf("unknown hook action")
	}

	return
}

func (m *Mgr) registerHook(hooktype string, inhook *apiobjects.Hook, replace bool) (err error) {
	var cache *HookCache
	var loaded bool
	cache, loaded = m.cacheByFuncType.GetOrCompute(hooktype, func() *HookCache {
		cache = NewHookCache()
		return cache
	})
	if !loaded {
		log.Debugf("created Hook cache for %s", hooktype)
	}

	if inhook == nil {
		return fmt.Errorf("can't register nil hook")
	}
	if inhook.Id == "" {
		return fmt.Errorf("can't register hook with empty id")
	}
	// load hook from storage
	//func(key string, hookobj *Hook) (hookout *Hook, err error, dodelete bool)
	err = apiobjects.UpdateOrCreateHook(inhook, func(key string, hookobj *apiobjects.Hook) (hookout *apiobjects.Hook, err error, dodelete bool) {
		if hookobj == nil {
			// if no old hook, then just take our new one
			return inhook, nil, false
		} else {
			hookout, err = mergeHookWithStored(inhook, hookobj)
			if err != nil {
				log.Errorf("error merging hook %s: %s", inhook.Id, err)
			}
			return hookout, err, false
		}
	})

	if err != nil {
		log.Errorf("error updating hook [%s] in DB: %v", inhook.Id, err)
	}

	_, loaded = cache.byIdMap.GetOrSet(inhook.Id, inhook)
	if !loaded {
		log.Debugf("added Hook [%s]", inhook.Id)
	} else {
		if replace {
			cache.byIdMap.Set(inhook.Id, inhook)
		} else {
			return fmt.Errorf("hook [%s] already exists", inhook.Id)
		}
	}
	return
}

// func (m *Mgr) RegisterHook(hooktype string, config *apiobjects.Hook) (err error) {
// 	err = m.registerHook(hooktype, config, false)
// 	if err != nil {
// 		return err
// 	}

// 	return nil
// }

// func (m *Mgr) ReplaceHook(hooktype string, config *apiobjects.Hook) (err error) {
// 	err = m.registerHook(hooktype, config, true)
// 	if err != nil {
// 		return err
// 	}

// 	return nil
// }

func (m *Mgr) RegisterStaticHooks(hooktype string, config []*apiobjects.Hook) (err error) {
	if config == nil {
		return nil
	}
	if len(config) == 0 {
		return nil
	}

	if !apiobjects.IsValidHookFunction(hooktype) {
		return fmt.Errorf("invalid hook type: %s", hooktype)
	}
	for _, hook := range config {
		err = m.registerHook(hooktype, hook, false)
		if err != nil {
			return err
		} else {
			log.Infof("registered hook [%s] of type [%s]", hook.Id, hooktype)
		}

		if hook.VcAddon != nil && *hook.VcAddon != "" {
			if _, alreadyRegistered := m.addonMetadata[*hook.VcAddon]; !alreadyRegistered {
				addonMeta := &AddonMeta{}
				if hook.ClusterLabelRequired != nil {
					addonMeta.ClusterLabelRequired = *hook.ClusterLabelRequired
				}
				m.addonMetadata[*hook.VcAddon] = addonMeta
				log.Infof("registered addon metadata [%s] (clusterLabel=%s)", *hook.VcAddon, addonMeta.ClusterLabelRequired)
			}
		}
	}
	return
}

func (m *Mgr) RegisterDynamicHook(hooktype string, config *apiobjects.Hook) (err error) {
	return fmt.Errorf("unimplemented")
}

// RegisterTransparentMetaPrefixes stores transparent-prefix declarations loaded from hook files.
func (m *Mgr) RegisterTransparentMetaPrefixes(addonPrefixes map[string][]string, globalPrefixes []string) {
	m.globalTransparentPrefixes = dedupeSortedStrings(globalPrefixes)
	for addonName, prefixes := range addonPrefixes {
		meta, ok := m.addonMetadata[addonName]
		if !ok {
			meta = &AddonMeta{}
			m.addonMetadata[addonName] = meta
		}
		meta.TransparentPrefixes = dedupeSortedStrings(prefixes)
		log.Infof("registered transparent prefixes for addon [%s]: %v", addonName, meta.TransparentPrefixes)
	}
	if len(m.globalTransparentPrefixes) > 0 {
		log.Infof("registered global transparent prefixes: %v", m.globalTransparentPrefixes)
	}
}

// GetTransparentMetaPrefixesForAddons returns deduped transparent prefixes from
// global declarations plus the requested addon set.
func (m *Mgr) GetTransparentMetaPrefixesForAddons(resolvedAddons []string) []string {
	seen := make(map[string]bool)
	for _, prefix := range m.globalTransparentPrefixes {
		seen[prefix] = true
	}
	for _, addonName := range resolvedAddons {
		meta, ok := m.addonMetadata[addonName]
		if !ok {
			continue
		}
		for _, prefix := range meta.TransparentPrefixes {
			seen[prefix] = true
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for prefix := range seen {
		out = append(out, prefix)
	}
	sort.Strings(out)
	return out
}

// returns a list of hooks of a given functional type.
// The list shoul be considered immutable.
func (m *Mgr) GetHooks(ftype string) (hooks []*apiobjects.Hook, err error) {
	cache, ok := m.cacheByFuncType.Get(ftype)
	if !ok {
		return nil, fmt.Errorf("no hook cache for hook type: %s", ftype)
	}
	hooks = make([]*apiobjects.Hook, 0)
	cache.byIdMap.ForEach(func(key string, hook *apiobjects.Hook) bool {
		// provide a deep copy of the hook (?)
		// wha if a hook changes in the meantime? We don't want a corrupted config for the hook
		hooks = append(hooks, hook)
		return true
	})
	return
}

func (m *Mgr) GetHooksForVC(ftype string, requestedAddons []string) ([]*apiobjects.Hook, error) {
	allHooks, err := m.GetHooks(ftype)
	if err != nil {
		return nil, err
	}

	requiredAddonSet := make(map[string]bool, len(requestedAddons))
	for _, addonName := range requestedAddons {
		requiredAddonSet[addonName] = true
	}

	filteredHooks := make([]*apiobjects.Hook, 0, len(allHooks))
	for _, hook := range allHooks {
		if hook.VcAddon == nil || *hook.VcAddon == "" {
			// Global hook — always include
			filteredHooks = append(filteredHooks, hook)
		} else if requiredAddonSet[*hook.VcAddon] {
			// Addon hook — include only if VC requested this addon
			filteredHooks = append(filteredHooks, hook)
		} else {
			log.Debugf("skipping hook [%s] (addon=%s, not requested by VC)", hook.Id, *hook.VcAddon)
		}
	}
	return filteredHooks, nil
}

func (m *Mgr) GetLoadedAddons() map[string]bool {
	loadedAddonNames := make(map[string]bool, len(m.addonMetadata))
	for addonName := range m.addonMetadata {
		loadedAddonNames[addonName] = true
	}
	return loadedAddonNames
}

func (m *Mgr) GetClusterLabelForAddon(addonName string) string {
	if meta, ok := m.addonMetadata[addonName]; ok {
		return meta.ClusterLabelRequired
	}
	return ""
}

func dedupeSortedStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

type Provider interface {
	// GetK8sDynClient() (dynClient *dynamic.DynamicClient)
	// add other's as we add all the different hook action types
	GetVc() (vc *apiobjects.VC)
	GetCluster() (cluster *apiobjects.Cluster)
	GetRegistryCredentials() (string, error)
}

type BasicProvider struct {
	Vc                  *apiobjects.VC
	Cluster             *apiobjects.Cluster
	RegistryCredentials string
	// DynClient *dynamic.DynamicClient
}

func (p *BasicProvider) GetVc() *apiobjects.VC {
	return p.Vc
}

func (p *BasicProvider) GetCluster() *apiobjects.Cluster {
	return p.Cluster
}

func (p *BasicProvider) GetRegistryCredentials() (string, error) {
	return p.RegistryCredentials, nil
}

// func (p *BasicProvider) GetK8sDynClient() (dynClient *dynamic.DynamicClient) {
// 	return p.DynClient
// }

// executes all hooks of a given type. Returns a map of hook ids to errors. If no error
// the the hook ID is not in the map.
func (m *Mgr) ExecuteHooks(hooktype string, provider Provider, ignoreIds map[string]struct{}, printer apiobjects.TranscriptPrinter) (transcripts map[string]*apiobjects.TranscriptAdapter, errmap map[string]error) {
	if printer != nil {
		printer.Printf("ExecuteHooks(of type [%s])", hooktype)
	}
	log.VDebugf(1, "ExecuteHooks(of type [%s])", hooktype)
	hooks, err := m.GetHooks(hooktype)
	if err != nil {
		if printer != nil {
			printer.Errorf("error getting hooks: %v", err)
		}
		log.Errorf("error getting hooks: %v", err)
		errmap = make(map[string]error)
		errmap["error"] = err
		return
	}
	if len(hooks) == 0 {
		if printer != nil {
			printer.Errorf("no hooks of type [%s] found", hooktype)
		}
		log.Debugf("no hooks of type [%s] found", hooktype)
		errmap = make(map[string]error)
		errmap["error"] = err
		return
	}
	return m.ExecuteHookList(hooks, provider, ignoreIds, printer)
}

func (m *Mgr) ExecuteHookList(hooks []*apiobjects.Hook, provider Provider, ignoreIds map[string]struct{}, printer apiobjects.TranscriptPrinter) (transcripts map[string]*apiobjects.TranscriptAdapter, errmap map[string]error) {
	if printer != nil {
		printer.Printf("ExecuteHookList(%d hooks)", len(hooks))
	}
	log.VDebugf(1, "ExecuteHookList(%d hooks)", len(hooks))
	if len(hooks) == 0 {
		log.Debugf("ExecuteHookList: no hooks to execute")
		transcripts = make(map[string]*apiobjects.TranscriptAdapter)
		errmap = make(map[string]error)
		return
	}
	transcripts = make(map[string]*apiobjects.TranscriptAdapter)
	errmap = make(map[string]error)
	for _, hook := range hooks {
		if _, ok := ignoreIds[hook.Id]; ok {
			log.Debugf("skipping hook [%s]", hook.Id)
			continue
		}
		transcripts[hook.Id] = apiobjects.NewTranscript()
		pr := apiobjects.NewTranscriptPrinterTee(transcripts[hook.Id])
		if printer != nil {
			pr.AttachPrinter(printer)
		}
		err := m.ExecuteHook(hook, provider, pr)
		if err != nil {
			errmap[hook.Id] = err
		}
	}
	return
}

// substituteHookVars builds a single substitution map for all known hook
// placeholders and applies them in one pass via mustache. A single pass is
// required because mustache replaces unknown variables with empty strings.
func substituteHookVars(yamlDoc string, provider Provider, pr apiobjects.TranscriptPrinter) (string, error) {
	substMap := make(map[string]string)

	clstr := provider.GetCluster()

	if clstr != nil && strings.Contains(yamlDoc, "{{MYRIREG_CLUSTER_PULL_SECRET}}") {
		regCreds, err := provider.GetRegistryCredentials()
		if err != nil {
			log.Warnf("error getting registry credentials: %v", err)
			regCreds = ""
		}
		if regCreds == "" {
			regCreds = tunables.GetMyriAgentDockerConfigJSON()
		}
		substMap["MYRIREG_CLUSTER_PULL_SECRET"] = regCreds
		if regCreds != "" {
			pr.Printf("resolved registry credential for substitution")
		} else {
			pr.Printf("registry credentials empty for cluster %s", clstr.Uuid)
			log.Warnf("registry credentials were empty for cluster %s", clstr.Uuid)
		}
	}

	if strings.Contains(yamlDoc, "{{REG_") || strings.Contains(yamlDoc, "{{CA_CERT") {
		regName, regIP, caCertPEM, err := config.GetRegistryHookVars()
		if err != nil {
			log.Warnf("error resolving registry hook variables: %v", err)
		}
		substMap["REG_NAME"] = regName
		substMap["REG_IP"] = regIP
		substMap["CA_CERT_B64"] = base64.StdEncoding.EncodeToString([]byte(caCertPEM))
		pr.Printf("resolved registry hook variables (REG_NAME=%s, REG_IP=%s, CA_CERT_present=%t)", regName, regIP, caCertPEM != "")
	}

	if len(substMap) == 0 {
		return yamlDoc, nil
	}

	out, err := conftools.SubstConfVars(yamlDoc, substMap)
	if err != nil {
		pr.Errorf("error substituting hook variables: %v", err)
		log.Errorf("error substituting hook variables: %v", err)
		return yamlDoc, err
	}
	pr.Printf("applied hook variable substitution (%d variables)", len(substMap))
	return out, nil
}

func (m *Mgr) ExecuteHook(hook *apiobjects.Hook, provider Provider, pr apiobjects.TranscriptPrinter) (err error) {
	log.Debugf("executing hook [%s]", hook.Id)
	log.Infof("executing hook [%s]", hook.Id)
	acttype := hook.GetAction()

	switch acttype := acttype.(type) {
	case *apiobjects.Hook_HelmAction:
		//acthelm := acttype
		return fmt.Errorf("unimplemented")
	case *apiobjects.Hook_K8SAction:
		pr.Printf("hook [%s] is a K8SAction", hook.Id)
		log.Debugf("hook [%s] is a K8SAction", hook.Id)
		yamlDoc := acttype.K8SAction.YamlDoc

		vc := provider.GetVc()
		clstr := provider.GetCluster()
		if vc == nil && clstr == nil {
			pr.Errorf("no VC or Cluster from hook provider")
			log.Errorf("no VC or Cluster from hook provider")
			return fmt.Errorf("no VC or Cluster from hook provider")
		}

		yamlDoc, err = substituteHookVars(yamlDoc, provider, pr)
		if err != nil {
			return err
		}

		var errs []error
		if vc != nil {
			_, _, errs = ctltools.DeployMultipartYamlOnVc(vc, yamlDoc, false, pr)
		}
		if clstr != nil {
			if hook.Name != nil && *hook.Name == "deploy-myriagent" {
				registryCred, _ := provider.GetRegistryCredentials()
				rendered, myriagentId, err := config.GetMyriAgentDeploymentYaml(yamlDoc, registryCred)
				log.Debugf("rendered MyriAgent deployment YAML: %s", rendered)
				if err != nil {
					pr.Errorf("error processing MyriAgent deployment YAML: %v", err)
					log.Errorf("error processing MyriAgent deployment YAML: %v", err)
					return err
				}
				yamlDoc = rendered
				log.VDebugf(2, "ExecuteHook: rendered MyriAgent deployment YAML for cluster %s with agent ID %s", clstr.Uuid, myriagentId)
				if err = apiobjects.StoreClusterToAgentMapping(clstr.Uuid, myriagentId); err != nil {
					pr.Errorf("failed to store cluster→myriagent mapping: %v", err)
					log.Errorf("failed to store cluster→myriagent mapping: %v", err)
					return err
				} else {
					log.VDebugf(2, "ExecuteHook: stored cluster→myriagent mapping for cluster %s -> %s", clstr.Uuid, myriagentId)
				}
				pr.Printf("applied template substitution for MyriAgent deployment")
			}
			_, _, errs = ctltools.DeployMultipartYamlOnCluster(clstr, yamlDoc, false, pr)
		}
		for _, err := range errs {
			pr.Errorf("error deploying k8s yaml (DeployMultipartYamlOnVc): %v", err)
			log.Errorf("error deploying k8s yaml (DeployMultipartYamlOnVc): %v", err)
		}
		if errs != nil {
			return fmt.Errorf("error deploying k8s yaml (DeployMultipartYamlOnVc) Details: %v", errs)
		}
	case *apiobjects.Hook_ScriptAction:
		// actscript := acttype.(*apiobjects.Hook_ScriptAction)
		return fmt.Errorf("unimplemented")
	case *apiobjects.Hook_ShellAction:
		// actshell := acttype.(*apiobjects.Hook_ShellAction)
		return fmt.Errorf("unimplemented")
	default:
		fmt.Println("Unknown hook action")
		return fmt.Errorf("unknown hook action")
	}

	return
}

// func (m *Mgr) ExecuteHelmHook(hook *apiobjects.Hook, provider Provider) error {
// 	return fmt.Errorf("unimplemented")
// }

// func (m *Mgr) ExecuteK8SHook(hook *apiobjects.Hook, provider Provider) error {
// 	return fmt.Errorf("unimplemented")
// }

// func (m *Mgr)
