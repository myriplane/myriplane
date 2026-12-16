// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"crypto/sha256"
	"fmt"

	"github.com/myriplane/pkg/utils"
	"gopkg.in/yaml.v3"
)

const (
	// These are the possible values for Hook.Ftype.
	// generally these will matchup to the YAML fields in config/hookloader.go
	HookFunctionOnNewVc      = "on_new_vc"
	HookFunctionOnNewTenant  = "on_new_tenant"
	HookFunctionOnNewCluster = "on_new_cluster"
	HookFunctionPreImport    = "pre_import_cluster"
)

func IsValidHookFunction(s string) bool {
	switch s {
	case HookFunctionOnNewVc, HookFunctionOnNewTenant, HookFunctionOnNewCluster, HookFunctionPreImport:
		return true
	}
	return false
}

type HookFile struct {
	VcAddon                 string   `yaml:"vcAddon,omitempty"`
	ClusterLabelRequired    string   `yaml:"clusterLabelRequired,omitempty"`
	TransparentMetaPrefixes []string `yaml:"transparentMetaPrefixes,omitempty"`
	Hooks                   []*Hook  `yaml:"hooks"`
	YamlRawHook
}

// rawHook is an internal struct used only for YAML unmarshalling.
//
// It has fields that match your Hook's JSON/YAML tags, including the oneof's
// possible sub-fields (k8s_action, shell_action, etc.). Notice how the field
// names and tags line up with the YAML you expect.
type YamlRawHook struct {
	//	Id             string     `yaml:"id,omitempty" json:"id,omitempty"`
	Name        *string `yaml:"name,omitempty" json:"name,omitempty"`
	Description *string `yaml:"description,omitempty" json:"description,omitempty"`
	// SourceLocation *string `yaml:"sourceLocation,omitempty" json:"sourceLocation,omitempty"`
	//	Stats          *HookStats `yaml:"stats,omitempty" json:"stats,omitempty"`

	// Each possible oneof sub-field. In your YAML example:
	//   action:
	//     k8s_action:
	//        yaml_doc: ...
	//
	// you'd expect to see `k8s_action`, so we include that here.
	K8sAction    *K8SAction    `yaml:"k8s_action,omitempty" json:"k8s_action,omitempty"`
	ShellAction  *ShellAction  `yaml:"shell_action,omitempty" json:"shell_action,omitempty"`
	HelmAction   *HelmAction   `yaml:"helm_action,omitempty" json:"helm_action,omitempty"`
	ScriptAction *ScriptAction `yaml:"script_action,omitempty" json:"script_action,omitempty"`
}

func UnmarshalYamlHookFile(data []byte) (hookFile *HookFile, err error) {
	hookFile = &HookFile{}
	if err := yaml.Unmarshal(data, hookFile); err != nil {
		return nil, fmt.Errorf("failed to unmarshal yaml: %w", err)
	}
	// now parse the hook if it was not in a "hooks:" list
	var h Hook
	var ok bool
	err, ok = rawHookToHook(&hookFile.YamlRawHook, &h)
	if err != nil {
		return nil, fmt.Errorf("failed to parse hook (raw->hook): %w", err)
	}

	if ok {
		// while we are at it, we'll also make an Id - in a somewhat idempotent way
		// based on the content of the "action"
		switch {
		case hookFile.K8sAction != nil:
			if h.Id == "" {
				sum := sha256.Sum256([]byte(hookFile.K8sAction.YamlDoc))
				raw := sum[:]
				b58 := utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
				h.Id = fmt.Sprintf("k8s_action:%s", string(b58))
			}

		case hookFile.ShellAction != nil:
			if h.Id == "" {
				sum := sha256.Sum256([]byte(hookFile.ShellAction.Command))
				raw := sum[:]
				b58 := utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
				h.Id = fmt.Sprintf("shell_action:%s", string(b58))
			}

		case hookFile.HelmAction != nil:
			// TODO: load the chart from file if the filename is provided
			if h.Id == "" {
				sum := sha256.Sum256([]byte(hookFile.HelmAction.Chart))
				raw := sum[:]
				b58 := utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
				h.Id = fmt.Sprintf("helm_action:%s", string(b58))
			}

		case hookFile.ScriptAction != nil:
			if h.Id == "" {
				sum := sha256.Sum256([]byte(hookFile.ScriptAction.Script))
				raw := sum[:]
				b58 := utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
				h.Id = fmt.Sprintf("script_action:%s", string(b58))
			}
		}
		hookFile.Hooks = append(hookFile.Hooks, &h)
	} else {
		log.Debugf("Skipping main hook in file")
	}

	return hookFile, nil
}

// ok is true if there was a valid Hook
func rawHookToHook(raw *YamlRawHook, hook *Hook) (err error, ok bool) {
	hook.Name = raw.Name
	hook.Description = raw.Description

	// Now figure out which sub-field was set. We'll populate the appropriate
	// oneof type in h.Action.

	switch {
	case raw.K8sAction != nil:
		if raw.K8sAction.YamlDoc == "" {
			return fmt.Errorf("k8s_action.doc is required"), false
		}
		hook.Action = &Hook_K8SAction{K8SAction: raw.K8sAction}
		ok = true
	case raw.ShellAction != nil:
		if raw.ShellAction.Command == "" {
			return fmt.Errorf("shell_action.command is required"), false
		}
		hook.Action = &Hook_ShellAction{ShellAction: raw.ShellAction}
		ok = true
	case raw.HelmAction != nil:
		if raw.HelmAction.Chart == "" {
			return fmt.Errorf("helm_action.chart is required"), false
		}
		hook.Action = &Hook_HelmAction{HelmAction: raw.HelmAction}
		ok = true
	case raw.ScriptAction != nil:
		if raw.ScriptAction.Script == "" {
			return fmt.Errorf("script_action.script is required"), false
		}
		hook.Action = &Hook_ScriptAction{ScriptAction: raw.ScriptAction}
		ok = true
	}

	if !ok {
		if raw.Name != nil || raw.Description != nil {
			return fmt.Errorf("hook missing required fields. is action set?"), false
		}
	}

	return nil, ok
}

// UnmarshalYAML implements yaml.Unmarshaler on your generated Hook struct.
func (h *Hook) UnmarshalYAML(node *yaml.Node) (err error) {
	var raw YamlRawHook
	// if err := unmarshal(&raw); err != nil {
	// 	return err
	// }
	// Unmarshal into rawHook
	if err := node.Decode(&raw); err != nil {
		return err
	}
	var ok bool
	err, ok = rawHookToHook(&raw, h)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("hook missing required fields. is action set?")
	}
	// while we are at it, we'll also make an Id - in a somewhat idempotent way
	// based on the content of the "action"
	switch {
	case raw.K8sAction != nil:
		if h.Id == "" {
			sum := sha256.Sum256([]byte(raw.K8sAction.YamlDoc))
			raw := sum[:]
			b58 := utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
			h.Id = fmt.Sprintf("k8s_action:%s", string(b58))
		}

	case raw.ShellAction != nil:
		if h.Id == "" {
			sum := sha256.Sum256([]byte(raw.ShellAction.Command))
			raw := sum[:]
			b58 := utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
			h.Id = fmt.Sprintf("shell_action:%s", string(b58))
		}

	case raw.HelmAction != nil:
		// TODO: load the chart from file if the filename is provided
		if h.Id == "" {
			sum := sha256.Sum256([]byte(raw.HelmAction.Chart))
			raw := sum[:]
			b58 := utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
			h.Id = fmt.Sprintf("helm_action:%s", string(b58))
		}

	case raw.ScriptAction != nil:
		if h.Id == "" {
			sum := sha256.Sum256([]byte(raw.ScriptAction.Script))
			raw := sum[:]
			b58 := utils.EncodeBytesToAlphabet(raw, utils.Base58Alphabet)
			h.Id = fmt.Sprintf("script_action:%s", string(b58))
		}
	}

	loc := fmt.Sprintf("%d", node.Line)
	h.SourceLocation = &loc

	return nil
}
