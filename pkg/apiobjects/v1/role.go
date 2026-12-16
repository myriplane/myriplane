// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"strings"

	"github.com/myriplane/pkg/store/common"
)

// Role does not have a protobuf definition, b/c it can be stored as a simple string

// roles are stored:
//  -  inside each User object in storage
//  - in a cross index

// TENANT.ROLE
type Role struct {
	Tenant string `json:"tenant"`
	Role   string `json:"role"`
}

func (r *Role) ToString() string {
	return fmt.Sprintf("tenant:%s.%s", r.Tenant, r.Role)
}

func (r *Role) FromString(s string) (err error) {
	parts := strings.Split(s, ".")
	if len(parts) != 2 {
		return fmt.Errorf("invalid Role string: %s", s)
	}
	var ok bool
	r.Tenant, ok = strings.CutPrefix(parts[0], "tenant:")
	if !ok {
		return fmt.Errorf("invalid Role string: %s", s)
	}
	r.Role = parts[1]
	return
}

// TENANT.ROLE.USER
type UserRole struct {
	UserUuid string `json:"user_uuid"`
	Role
}

func (r *UserRole) GetRole() (ret *Role) {
	ret = &r.Role
	return
}

func (r *UserRole) ToString() string {
	return fmt.Sprintf("%s.%s", r.Role.ToString(), r.UserUuid)
}

func (r *UserRole) FromString(s string) (err error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return fmt.Errorf("invalid UserRole string: %s", s)
	}
	var ok bool
	r.UserUuid = parts[2]
	r.Tenant, ok = strings.CutPrefix(parts[0], "tenant:")
	if !ok {
		return fmt.Errorf("invalid UserRole string: %s", s)
	}
	r.Role.Role = parts[1]
	return
}

func (r *UserRole) AddToStorageCrossIndex() error {
	err := uconfig.Storage.Put(uconfig.Storage.Join(uconfig.RolesIndexBaseKey, r.Role.ToString()), []byte(r.UserUuid), common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		return fmt.Errorf("failed to add role to storage: %w", err)
	}
	return nil
}

func (r *UserRole) RemoveFromStorageCrossIndex() error {
	err := uconfig.Storage.Delete(uconfig.Storage.Join(uconfig.RolesIndexBaseKey, r.Role.ToString()), common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		return fmt.Errorf("failed to remove role from storage: %w", err)
	}
	return nil
}

func GetAllUsersForTenantRole(tenant string, role string) (ret []*UserRole, err error) {
	users, err := uconfig.Storage.GetAll(uconfig.Storage.Join(uconfig.RolesIndexBaseKey, fmt.Sprintf("tenant:%s.%s.", tenant, role)), common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		return nil, fmt.Errorf("error getting users for role (%s): %v", role, err)
	}
	for k := range users {
		userrole := UserRole{
			UserUuid: string(users[k]),
			Role:     Role{Tenant: tenant, Role: role},
		}
		ret = append(ret, &userrole)
	}
	return
}

func GetAllUserRolesForTenant(tenant string) (ret []*UserRole, err error) {
	users, err := uconfig.Storage.GetAll(uconfig.Storage.Join(uconfig.RolesIndexBaseKey, fmt.Sprintf("tenant:%s.", tenant)), common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		return nil, fmt.Errorf("error getting users for tenant (%s): %v", tenant, err)
	}
	for k := range users {
		parts := strings.Split(k, ".")
		if len(parts) != 2 {
			log.Errorf("found invalid user role string: %s", k)
			continue
		}
		userrole := UserRole{
			UserUuid: string(parts[1]),
			Role:     Role{Tenant: tenant, Role: parts[0]},
		}
		ret = append(ret, &userrole)
	}
	return
}
