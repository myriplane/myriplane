// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func writeTestHookFile(t *testing.T, rootPath, folderName, fileName, contents string) string {
	t.Helper()

	dirPath := filepath.Join(rootPath, folderName)
	require.NoError(t, os.MkdirAll(dirPath, 0o755))

	filePath := filepath.Join(dirPath, fileName)
	require.NoError(t, os.WriteFile(filePath, []byte(contents), 0o644))
	return filePath
}

func setupHookLoaderTunablesForTest(t *testing.T, tunablesYAML string) {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(tunablesYAML), &root))
	require.NotEmpty(t, root.Content)
	require.NoError(t, tunables.SetupTunables(*root.Content[0]))
}

func TestSafeName(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "replaces slashes dots and backslashes",
			input:    `hooks/on_new_vc\addon.yaml`,
			expected: "hooks_on_new_vc_addon_yaml",
		},
		{
			name:     "leaves safe strings unchanged",
			input:    "example_hook",
			expected: "example_hook",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, safeName(tc.input))
		})
	}
}

func TestTryParseHookFile(t *testing.T) {
	rootPath := t.TempDir()

	testCases := []struct {
		name                 string
		folderName           string
		fileName             string
		contents             string
		expectSkip           bool
		expectErr            string
		expectedHookCount    int
		expectedAddon        string
		expectedClusterLabel string
		expectedIDSuffix     string
		expectedPrefixes     []string
	}{
		{
			name:       "empty file is skipped",
			folderName: "on_new_vc",
			fileName:   "empty.yaml",
			contents:   "",
			expectSkip: true,
		},
		{
			name:       "invalid yaml is skipped",
			folderName: "on_new_vc",
			fileName:   "invalid.yaml",
			contents:   "hooks: [",
			expectSkip: true,
		},
		{
			name:       "valid global hook file parses and stamps id and source",
			folderName: "on_new_vc",
			fileName:   "global.hook.yaml",
			contents: `hooks:
  - name: "global hook"
    k8s_action:
      doc: |
        apiVersion: v1
        kind: Namespace
`,
			expectedHookCount: 1,
			expectedIDSuffix:  ":global_hook_yaml",
		},
		{
			name:       "addon hook file stamps addon metadata onto each hook",
			folderName: "on_new_vc_addons",
			fileName:   "tsn.addon.yaml",
			contents: `vcAddon: "tsn"
clusterLabelRequired: "myriplane/capability-tsn"
hooks:
  - name: "tsn resources"
    k8s_action:
      doc: |
        apiVersion: v1
        kind: ServiceAccount
  - name: "tsn prep"
    shell_action:
      command: "echo tsn"
`,
			expectedHookCount:    2,
			expectedAddon:        "tsn",
			expectedClusterLabel: "myriplane/capability-tsn",
			expectedIDSuffix:     ":tsn_addon_yaml",
		},
		{
			name:       "transparent prefixes are parsed and deduped",
			folderName: "on_new_vc_addons",
			fileName:   "tsn-prefixes.yaml",
			contents: `vcAddon: "tsn"
transparentMetaPrefixes:
  - k8s.v1.cni.cncf.io
  - k8s.v1.cni.cncf.io
hooks:
  - name: "tsn resources"
    k8s_action:
      doc: |
        apiVersion: v1
        kind: ServiceAccount
`,
			expectedHookCount: 1,
			expectedAddon:     "tsn",
			expectedPrefixes:  []string{"k8s.v1.cni.cncf.io"},
			expectedIDSuffix:  ":tsn-prefixes_yaml",
		},
		{
			name:       "empty transparent prefix is rejected",
			folderName: "on_new_vc",
			fileName:   "empty-prefix.yaml",
			contents: `transparentMetaPrefixes:
  - " "
hooks:
  - name: "global hook"
    shell_action:
      command: "echo ok"
`,
			expectErr: "empty transparent meta prefix",
		},
		{
			name:       "transparent prefix outside default allowlist is rejected",
			folderName: "on_new_vc_addons",
			fileName:   "disallowed-prefix.yaml",
			contents: `vcAddon: "tsn"
transparentMetaPrefixes:
  - not.allowed
hooks:
  - name: "tsn resources"
    shell_action:
      command: "echo tsn"
`,
			expectErr: "not in allowed_transparent_meta_prefixes",
		},
		{
			name:       "valid yaml with invalid hook returns parse error",
			folderName: "on_new_vc",
			fileName:   "missing-action.yaml",
			contents: `hooks:
  - name: "broken hook"
`,
			expectErr: "failed to unmarshal yaml",
		},
		{
			name:       "addon hook missing vcAddon returns validation error",
			folderName: "on_new_vc_addons",
			fileName:   "missing-addon.yaml",
			contents: `hooks:
  - name: "tsn resources"
    k8s_action:
      doc: |
        apiVersion: v1
        kind: ServiceAccount
`,
			expectErr: "missing vcAddon field",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			setupHookLoaderTunablesForTest(t, "{}\n")
			filePath := writeTestHookFile(t, rootPath, tc.folderName, tc.fileName, tc.contents)

			hooks, _, prefixes, skip, err := tryParseHookFile(tc.folderName, filePath)

			if tc.expectErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErr)
				assert.False(t, skip)
				assert.Nil(t, hooks)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.expectSkip, skip)

			if tc.expectSkip {
				assert.Nil(t, hooks)
				return
			}

			require.Len(t, hooks, tc.expectedHookCount)
			assert.Equal(t, tc.expectedPrefixes, prefixes)
			for _, hook := range hooks {
				assert.True(t, strings.HasPrefix(hook.Id, tc.folderName+":"), "hook id should include folder prefix")
				assert.True(t, strings.HasSuffix(hook.Id, tc.expectedIDSuffix), "hook id should include sanitized file name suffix")
				require.NotNil(t, hook.SourceLocation)
				assert.Contains(t, *hook.SourceLocation, fmt.Sprintf("file:%s", filePath))
			}

			if tc.expectedAddon == "" {
				for _, hook := range hooks {
					assert.Nil(t, hook.VcAddon)
					assert.Nil(t, hook.ClusterLabelRequired)
				}
				return
			}

			for _, hook := range hooks {
				assert.Equal(t, tc.expectedAddon, hook.GetVcAddon())
				assert.Equal(t, tc.expectedClusterLabel, hook.GetClusterLabelRequired())
			}
		})
	}
}

func TestLoadHooksFromFolderLayout(t *testing.T) {
	testCases := []struct {
		name                     string
		seedConfig               *HookConfig
		setupFiles               func(t *testing.T, rootPath string)
		expectErr                string
		expectedOnNewVCCount     int
		expectedAddonHookCount   int
		expectedOnNewTenantCount int
		expectedAddonPrefixes    map[string][]string
		expectedGlobalPrefixes   []string
		expectedClusterLabel     string
	}{
		{
			name: "loads recognized folders and ignores unknown folders",
			setupFiles: func(t *testing.T, rootPath string) {
				writeTestHookFile(t, rootPath, "on_new_vc", "global.yaml", `hooks:
  - name: "global"
    k8s_action:
      doc: |
        apiVersion: v1
        kind: Namespace
`)
				writeTestHookFile(t, rootPath, "on_new_vc_addons", "tsn.yaml", `vcAddon: "tsn"
clusterLabelRequired: "myriplane/capability-tsn"
hooks:
  - name: "tsn"
    shell_action:
      command: "echo tsn"
`)
				writeTestHookFile(t, rootPath, "on_new_tenant", "tenant.yaml", `hooks:
  - name: "tenant setup"
    script_action:
      script: "echo tenant"
`)
				writeTestHookFile(t, rootPath, "ignored_folder", "ignored.yaml", `hooks:
  - name: "ignored"
    shell_action:
      command: "echo ignored"
`)
				require.NoError(t, os.MkdirAll(filepath.Join(rootPath, "on_new_vc", "nested"), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(rootPath, "on_new_vc", "nested", "ignored.yaml"), []byte("hooks: []"), 0o644))
			},
			expectedOnNewVCCount:     1,
			expectedAddonHookCount:   1,
			expectedOnNewTenantCount: 1,
			expectedClusterLabel:     "myriplane/capability-tsn",
		},
		{
			name: "aggregates transparent prefixes for global and addon hooks",
			setupFiles: func(t *testing.T, rootPath string) {
				writeTestHookFile(t, rootPath, "on_new_vc_addons", "tsn-prefix-a.yaml", `vcAddon: "tsn"
transparentMetaPrefixes:
  - k8s.v1.cni.cncf.io
hooks:
  - name: "tsn one"
    shell_action:
      command: "echo tsn"
`)
				writeTestHookFile(t, rootPath, "on_new_vc_addons", "tsn-prefix-b.yaml", `vcAddon: "tsn"
transparentMetaPrefixes:
  - k8s.v1.cni.cncf.io
`)
				writeTestHookFile(t, rootPath, "on_new_vc", "global-prefixes.yaml", `transparentMetaPrefixes:
  - k8s.v1.cni.cncf.io
`)
			},
			expectedAddonHookCount: 1,
			expectedAddonPrefixes: map[string][]string{
				"tsn": []string{"k8s.v1.cni.cncf.io"},
			},
			expectedGlobalPrefixes: []string{"k8s.v1.cni.cncf.io"},
		},
		{
			name: "appends hooks to existing config",
			seedConfig: &HookConfig{
				OnNewVC: []*apiobjects.Hook{
					{
						Id:    "seed-hook",
						Ftype: apiobjects.HookFunctionOnNewVc,
						Action: &apiobjects.Hook_ShellAction{
							ShellAction: &apiobjects.ShellAction{Command: "echo seed"},
						},
					},
				},
			},
			setupFiles: func(t *testing.T, rootPath string) {
				writeTestHookFile(t, rootPath, "on_new_vc", "extra.yaml", `hooks:
  - name: "extra"
    shell_action:
      command: "echo extra"
`)
			},
			expectedOnNewVCCount: 1 + 1,
		},
		{
			name:      "missing addon metadata bubbles up as loader error",
			expectErr: "missing vcAddon field",
			setupFiles: func(t *testing.T, rootPath string) {
				writeTestHookFile(t, rootPath, "on_new_vc_addons", "broken.yaml", `hooks:
  - name: "broken addon hook"
    shell_action:
      command: "echo broken"
`)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rootPath := t.TempDir()
			tc.setupFiles(t, rootPath)

			cfg, err := LoadHooksFromFolderLayout(rootPath, tc.seedConfig)

			if tc.expectErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErr)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, cfg)
			assert.Len(t, cfg.OnNewVC, tc.expectedOnNewVCCount)
			assert.Len(t, cfg.OnNewVCAddons, tc.expectedAddonHookCount)
			assert.Len(t, cfg.OnNewTenant, tc.expectedOnNewTenantCount)
			if tc.expectedAddonPrefixes == nil {
				assert.Empty(t, cfg.AddonTransparentPrefixes)
			} else {
				assert.Equal(t, tc.expectedAddonPrefixes, cfg.AddonTransparentPrefixes)
			}
			assert.Equal(t, tc.expectedGlobalPrefixes, cfg.GlobalTransparentPrefixes)

			if tc.expectedAddonHookCount > 0 {
				assert.Equal(t, "tsn", cfg.OnNewVCAddons[0].GetVcAddon())
				assert.Equal(t, tc.expectedClusterLabel, cfg.OnNewVCAddons[0].GetClusterLabelRequired())
			}
			if tc.seedConfig != nil {
				assert.Equal(t, "seed-hook", cfg.OnNewVC[0].Id)
			}
		})
	}

	t.Run("missing root path returns error", func(t *testing.T) {
		_, err := LoadHooksFromFolderLayout(filepath.Join(t.TempDir(), "does-not-exist"), nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to read directory")
	})
}
