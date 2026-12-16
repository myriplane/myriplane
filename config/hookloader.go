// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package config

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"gopkg.in/yaml.v2"
)

const (
	defaultAllowedTransparentPrefix = "k8s.v1.cni.cncf.io"

	// hookFolderOnNewVC and hookFolderOnNewVCAddons match HookConfig yaml tags and hook directory names under the hooks root.
	hookFolderOnNewVC       = "on_new_vc"
	hookFolderOnNewVCAddons = "on_new_vc_addons"
)

// this structure is used in main config file
type HookConfig struct {
	OnNewVC                   []*apiobjects.Hook `yaml:"on_new_vc"`
	OnNewVCAddons             []*apiobjects.Hook `yaml:"on_new_vc_addons"`
	OnNewTenant               []*apiobjects.Hook `yaml:"on_new_tenant"`
	OnNewCluster              []*apiobjects.Hook `yaml:"on_new_cluster"`
	PreImportCluster          []*apiobjects.Hook `yaml:"pre_import_cluster"`
	AddonTransparentPrefixes  map[string][]string
	GlobalTransparentPrefixes []string
}

// LoadHooksFromFolderLayout loads YAML-based Hook configs from a folder structure
// (rootPath/<yaml-tag>/...files...) and populates an existing HookConfig `in` (if not nil)
// or a new one (if `in` is nil). It returns the updated/created *HookConfig or an error.
func LoadHooksFromFolderLayout(rootPath string, in *HookConfig) (*HookConfig, error) {
	// If the caller passed in a non-nil config, use that; otherwise create a new one.
	cfg := in
	if cfg == nil {
		cfg = &HookConfig{}
	}
	if cfg.AddonTransparentPrefixes == nil {
		cfg.AddonTransparentPrefixes = make(map[string][]string)
	}

	// Build a map from YAML struct-tag -> pointer to the slice in cfg.
	folderMap, err := buildFolderMap(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to build folder map: %w", err)
	}

	// Read top-level entries in rootPath.
	entries, err := os.ReadDir(rootPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read directory %s: %w", rootPath, err)
	}

	// For each subdirectory, check if its name matches one of the YAML tags discovered via reflection.
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		folderName := entry.Name()

		targetSlice, ok := folderMap[folderName]
		if !ok {
			// Not a recognized YAML tag in HookConfig => skip
			continue
		}

		subFolderPath := filepath.Join(rootPath, folderName)
		files, err := os.ReadDir(subFolderPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read subdirectory %s: %w", subFolderPath, err)
		}
		log.Debugf("Found valid hook folder %s", subFolderPath)
		// Process each file in this subfolder as potential YAML for Hooks.
		for _, dirEntry := range files {
			if dirEntry.IsDir() {
				// skip sub-subdirectories
				continue
			}
			filePath := filepath.Join(subFolderPath, dirEntry.Name())
			hooks, addonName, transparentPrefixes, skip, parseErr := tryParseHookFile(folderName, filePath)
			if parseErr != nil {
				return nil, fmt.Errorf("error parsing file %s as Hook: %w", filePath, parseErr)
			}
			if skip {
				continue
			}
			if len(transparentPrefixes) > 0 {
				switch folderName {
				case hookFolderOnNewVCAddons:
					for _, prefix := range transparentPrefixes {
						if sliceContains(cfg.AddonTransparentPrefixes[addonName], prefix) {
							log.Infof("prefix %q already declared by addon %s from another file", prefix, addonName)
						}
					}
					cfg.AddonTransparentPrefixes[addonName] = dedupeSort(append(cfg.AddonTransparentPrefixes[addonName], transparentPrefixes...))
				case hookFolderOnNewVC:
					cfg.GlobalTransparentPrefixes = dedupeSort(append(cfg.GlobalTransparentPrefixes, transparentPrefixes...))
				}
			}
			// Append the parsed Hook to the appropriate slice in cfg
			*targetSlice = append(*targetSlice, hooks...)
		}
	}
	return cfg, nil
}

// buildFolderMap uses reflection to discover all fields in cfg that are
// slices of `*apiobjects.Hook` and have a non-empty `yaml:"some_tag"` value.
// Returns a map: folderName -> pointer to slice in cfg
func buildFolderMap(cfg *HookConfig) (map[string]*[]*apiobjects.Hook, error) {
	folderMap := make(map[string]*[]*apiobjects.Hook)

	// We want the type and the value of the *struct* inside *HookConfig.
	// reflect.TypeOf(*cfg) => the struct type (HookConfig)
	// reflect.ValueOf(cfg).Elem() => the actual struct value that cfg points to
	typ := reflect.TypeOf(*cfg)
	val := reflect.ValueOf(cfg).Elem()

	for fieldIndex := 0; fieldIndex < typ.NumField(); fieldIndex++ {
		fieldType := typ.Field(fieldIndex)
		yamlTag := fieldType.Tag.Get("yaml")
		if yamlTag == "" {
			// no yaml tag => skip
			continue
		}
		fieldValue := val.Field(fieldIndex)
		// Only interested in fields that are slices of *apiobjects.Hook
		if fieldValue.Kind() == reflect.Slice {
			elemType := fieldValue.Type().Elem()
			if elemType.Kind() == reflect.Ptr &&
				elemType.Elem() == reflect.TypeOf(apiobjects.Hook{}) {
				// If this field is truly []*apiobjects.Hook
				slicePtr, ok := fieldValue.Addr().Interface().(*[]*apiobjects.Hook)
				if ok {
					folderMap[yamlTag] = slicePtr
				}
			}
		}
	}
	return folderMap, nil
}

func safeName(input string) string {
	input = strings.ReplaceAll(input, `\`, "_")
	input = strings.ReplaceAll(input, "/", "_")
	input = strings.ReplaceAll(input, ".", "_")
	return input
}

func stringifyIdsOfHooks(hooks []*apiobjects.Hook) string {
	var str string
	for hookIndex, hook := range hooks {
		if hookIndex == 0 {
			str = hook.Id
		} else {
			str = fmt.Sprintf("%s,%s", str, hook.Id)
		}
	}
	return str
}

// tryParseHookFile loads the file at filePath as YAML, returning:
//
//	(hook, skip, parseErr)
//	- If the file is not valid YAML or empty, skip=true, parseErr=nil.
//	- If the file is valid YAML but cannot unmarshal into Hook, skip=false, parseErr!=nil.
//	- Otherwise, skip=false, parseErr=nil, returning the parsed Hook.
func tryParseHookFile(ftype string, filePath string) ([]*apiobjects.Hook, string, []string, bool, error) {
	log.Debugf("Parsing file %s", filePath)
	data, err := os.ReadFile(filePath)
	if err != nil {
		// Could not read => skip
		return nil, "", nil, true, nil
	}
	if len(data) == 0 {
		// Empty file => skip
		return nil, "", nil, true, nil
	}

	// Check if it's valid YAML by unmarshaling into a generic structure first
	var generic map[string]interface{}
	if err := yaml.Unmarshal(data, &generic); err != nil {
		log.Debugf("Skipping file")
		// Not valid YAML => skip
		return nil, "", nil, true, nil
	}

	hookFile, err := apiobjects.UnmarshalYamlHookFile(data)

	if err != nil {
		return nil, "", nil, false, err
	}

	if ftype == hookFolderOnNewVCAddons && hookFile.VcAddon == "" {
		return nil, "", nil, false, fmt.Errorf("file %s is in %s/ but missing vcAddon field", filePath, hookFolderOnNewVCAddons)
	}

	for _, prefix := range hookFile.TransparentMetaPrefixes {
		if strings.TrimSpace(prefix) == "" {
			return nil, "", nil, false, fmt.Errorf("file %s declares an empty transparent meta prefix", filePath)
		}
	}
	allowlist := tunables.GetAllowedTransparentMetaPrefixes()
	if len(allowlist) == 0 {
		allowlist = []string{defaultAllowedTransparentPrefix}
	}
	allowed := make(map[string]bool, len(allowlist))
	for _, allowedPrefix := range allowlist {
		allowed[allowedPrefix] = true
	}
	for _, prefix := range hookFile.TransparentMetaPrefixes {
		if !allowed[prefix] {
			return nil, "", nil, false, fmt.Errorf("file %s declares prefix %q not in allowed_transparent_meta_prefixes", filePath, prefix)
		}
	}

	for _, hook := range hookFile.Hooks {

		hook.Id = fmt.Sprintf("%s:%s:%s", ftype, hook.Id, safeName(path.Base(filePath)))

		src := fmt.Sprintf("file:%s", filePath)
		if hook.SourceLocation == nil {
			hook.SourceLocation = &src
		} else {
			src2 := fmt.Sprintf("%s,%s", src, *hook.SourceLocation)
			hook.SourceLocation = &src2
		}

		// Stamp file-level addon metadata onto each hook
		if hookFile.VcAddon != "" {
			addonName := hookFile.VcAddon
			hook.VcAddon = &addonName
		}
		if hookFile.ClusterLabelRequired != "" {
			requiredLabel := hookFile.ClusterLabelRequired
			hook.ClusterLabelRequired = &requiredLabel
		}
	}

	return hookFile.Hooks, hookFile.VcAddon, dedupeSort(hookFile.TransparentMetaPrefixes), false, nil
}

func dedupeSort(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	sort.Strings(out)
	return out
}

func sliceContains(in []string, value string) bool {
	for _, item := range in {
		if item == value {
			return true
		}
	}
	return false
}
