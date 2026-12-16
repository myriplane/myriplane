// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package metadeployment

import (
	"fmt"
	"regexp"
	"strings"

	spec "github.com/myriplane/pkg/apispec/v1/metadeployment"
)

type MetaDeploymentFilterWrapper struct {
	UseTenantIds   map[string]struct{}
	NoUseTenantIds map[string]struct{}
	// precompile regexes
	UseTenantIdsRegexes   []*regexp.Regexp
	NoUseTenantIdsRegexes []*regexp.Regexp

	UseMetaDeploymentIds          map[string]struct{}
	NoUseMetaDeploymentIds        map[string]struct{}
	UseMetaDeploymentIdsRegexes   []*regexp.Regexp
	NoUseMetaDeploymentIdsRegexes []*regexp.Regexp
}

func NewWrapper() *MetaDeploymentFilterWrapper {
	return &MetaDeploymentFilterWrapper{}
}

func (w *MetaDeploymentFilterWrapper) AddTenantFilter(filter *spec.TenantFilter) (err error) {
	// parse as comma separated list
	names := strings.Split(filter.ByName, ",")
	for _, name := range names {
		// tirm any whitespace
		name = strings.TrimSpace(name)
		// if string starts with !, it's a no use id
		if strings.HasPrefix(name, "!") {
			// ensure string is long enough
			if len(name) > 1 {
				w.NoUseTenantIds[name[1:]] = struct{}{}
			} else {
				return fmt.Errorf("invalid name filter: %s", name)
			}
		} else {
			// ensure string is long enough
			if len(name) > 0 {
				w.UseTenantIds[name] = struct{}{}
			} else {
				return fmt.Errorf("invalid name filter: %s", name)
			}
		}
	}
	ids := strings.Split(filter.ById, ",")
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if strings.HasPrefix(id, "!") {
			// ensure string is long enough
			if len(id) > 1 {
				w.NoUseTenantIds[id[1:]] = struct{}{}
			} else {
				return fmt.Errorf("invalid id filter: %s", id)
			}
		} else {
			// ensure string is long enough
			if len(id) > 0 {
				w.UseTenantIds[id] = struct{}{}
			} else {
				return fmt.Errorf("invalid id filter: %s", id)
			}
		}
	}

	// regexp don't panic, just throw error
	if filter.ByRegexName != "" {
		re, err := regexp.Compile(filter.ByRegexName)
		if err != nil {
			return err
		}
		w.UseTenantIdsRegexes = append(w.UseTenantIdsRegexes, re)
	}
	if filter.ByRegexId != "" {
		re, err := regexp.Compile(filter.ByRegexId)
		if err != nil {
			return err
		}
		w.UseTenantIdsRegexes = append(w.UseTenantIdsRegexes, re)
	}
	return nil
}

func (w *MetaDeploymentFilterWrapper) AddMetaDeploymentFilter(filter *spec.MetaDeploymentFilter) (err error) {
	names := strings.Split(filter.ByName, ",")
	for _, name := range names {
		name = strings.TrimSpace(name)
		if strings.HasPrefix(name, "!") {
			w.NoUseMetaDeploymentIds[name[1:]] = struct{}{}
		} else {
			w.UseMetaDeploymentIds[name] = struct{}{}
		}
	}
	ids := strings.Split(filter.ById, ",")
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if strings.HasPrefix(id, "!") {
			w.NoUseMetaDeploymentIds[id[1:]] = struct{}{}
		} else {
			w.UseMetaDeploymentIds[id] = struct{}{}
		}
	}
	if filter.ByRegexName != "" {
		re, err := regexp.Compile(filter.ByRegexName)
		if err != nil {
			return err
		}
		w.UseMetaDeploymentIdsRegexes = append(w.UseMetaDeploymentIdsRegexes, re)
	}
	if filter.ByRegexId != "" {
		re, err := regexp.Compile(filter.ByRegexId)
		if err != nil {
			return err
		}
		w.UseMetaDeploymentIdsRegexes = append(w.UseMetaDeploymentIdsRegexes, re)
	}
	return nil
}
