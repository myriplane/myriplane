// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package hooks

import "github.com/alphadose/haxmap"

// ResetMgrForTesting wipes the singleton's in-memory caches so that each
// test starts from a known-empty state.  Typical usage:
//
//	hookctl.ResetMgrForTesting()
//	t.Cleanup(hookctl.ResetMgrForTesting)
func ResetMgrForTesting() {
	m := Ctl()
	m.cacheByFuncType = haxmap.New[string, *HookCache]()
	m.addonMetadata = make(map[string]*AddonMeta)
}

// SetAddonMetadataForTesting replaces the addon metadata map directly,
// bypassing storage.  Use this when you need to control GetLoadedAddons /
// GetClusterLabelForAddon without registering real hooks (e.g. in packages
// that don't have apiobjects storage initialized).
func SetAddonMetadataForTesting(md map[string]*AddonMeta) {
	Ctl().addonMetadata = md
}
