// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/myriplane/pkg/store/common"
	filterlib "github.com/myriplane/pkg/utils/filter"
)

// Store a user object in storage
// Usually CreateOrOverwriteUserByIdentity should be used - as it will prevent collisions
func StoreUser(user *User, storage common.Storage) (err error) {
	user.Updated = time.Now().UnixNano()

	userobj := SerWrapUser(user)
	if err != nil {
		return fmt.Errorf("error wrapping user: %v", err)
	}

	serialdata, err := userobj.GetSerialData()

	if err != nil {
		return fmt.Errorf("error getting serial data: %v", err)
	}

	err = storage.Put(uconfig.Storage.Join(uconfig.UsersIndexBaseKey, user.Uuid), serialdata, common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		return fmt.Errorf("error storing user: %v", err)
	}

	return nil
}

type UserMutator func(user *User, isnew bool) (err error, dodel bool)

// convenience function to update a user through MutateObject. It will call mutatorfunc with either a new user or an existing one
// allowing the caller to make whatever changes desired. If the func returns a dodel == true, then the user will be deleted
// and the function will return nil.
func CreateOrOverwriteUserByIdentity(identity string, provider string, mutatorfunc UserMutator) (err error) {
	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			err = fmt.Errorf("error unwrapping user: %v", err)
			return
		}

		if obj.Obj() == nil {
			user := &User{}
			user.Identity = identity
			user.Updated = time.Now().UnixNano()
			user.Created = time.Now().UnixNano()
			user.Uuid = uuid.New().String()
			err, dodel = mutatorfunc(user, true)
			if err != nil {
				err = fmt.Errorf("error mutating user - mutatorfunc: %v", err)
				return
			}
			if dodel {
				return
			}
			wrapper := SerWrapUser(user)
			wrapper.SetCollectionBase(uconfig.UsersIndexBaseKey)
			wrapper.SetCollectionKey(user.Uuid)
			wrapper.Indexes(common.UpdateIndex(USER_BY_IDENTITY_INDEX, ProviderIdentityString(user.Identity, user.AuthProvider)))
			if user.Email != "" {
				wrapper.Indexes(common.UpdateIndex(USER_BY_EMAIL_INDEX, user.Email))
			}
			err = obj.Rewrap(wrapper)
			if err != nil {
				err = fmt.Errorf("error rewrapping user: %v", err)
				return
			}
		} else {
			// update the user
			user := obj.Obj().(*User)
			user.Updated = time.Now().UnixNano()
			err, dodel = mutatorfunc(user, false)
			if err != nil {
				err = fmt.Errorf("error mutating user - mutatorfunc: %v", err)
				return
			}
			wrapper := SerWrapUser(user)
			wrapper.SetCollectionBase(uconfig.UsersIndexBaseKey)
			wrapper.SetCollectionKey(user.Uuid)
			wrapper.Indexes(common.UpdateIndex(USER_BY_IDENTITY_INDEX, ProviderIdentityString(user.Identity, user.AuthProvider)))
			if user.Email != "" {
				wrapper.Indexes(common.UpdateIndex(USER_BY_EMAIL_INDEX, user.Email))
			}
			err = obj.Rewrap(wrapper)
			if err != nil {
				err = fmt.Errorf("error rewrapping user: %v", err)
				return
			}
		}
		return
	}

	err = uconfig.Storage.MutateObjectFromIndex(uconfig.UsersIndexBaseKey, ProviderIdentityString(identity, provider),
		USER_BY_IDENTITY_INDEX, mutator, common.OptionDebuglevel(uconfig.DebugLevel), common.OptionOrCreate())
	if err != nil {
		err = fmt.Errorf("error mutating object: %v", err)
	}
	return err
}

func CreateOrFailIfExistsByIdentity(identity string, provider string, mutatorfunc UserMutator) (exists bool, err error) {
	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			err = fmt.Errorf("error unwrapping user: %v", err)
			return
		}
		if obj.Obj() == nil {
			user := &User{}
			user.Identity = identity
			user.Updated = time.Now().UnixNano()
			user.Created = time.Now().UnixNano()
			user.Uuid = uuid.New().String()
			err, dodel = mutatorfunc(user, true)
			if err != nil {
				err = fmt.Errorf("error mutating user - mutatorfunc: %v", err)
				return
			}
			if dodel {
				return
			}
			wrapper := SerWrapUser(user)
			wrapper.SetCollectionBase(uconfig.UsersIndexBaseKey)
			wrapper.SetCollectionKey(user.Uuid)
			wrapper.Indexes(common.UpdateIndex(USER_BY_IDENTITY_INDEX, ProviderIdentityString(user.Identity, user.AuthProvider)))
			if user.Email != "" {
				wrapper.Indexes(common.UpdateIndex(USER_BY_EMAIL_INDEX, user.Email))
			}
			err = obj.Rewrap(wrapper)
			if err != nil {
				err = fmt.Errorf("error rewrapping user: %v", err)
				return
			}
		} else {
			exists = true
		}
		return
	}

	err = uconfig.Storage.MutateObjectFromIndex(uconfig.UsersIndexBaseKey, ProviderIdentityString(identity, provider),
		USER_BY_IDENTITY_INDEX, mutator, common.OptionDebuglevel(uconfig.DebugLevel), common.OptionOrCreate())
	if err != nil {
		err = fmt.Errorf("error mutating object: %v", err)
	}
	return exists, err
}

func ProviderIdentityString(identity string, provider string) string {
	if provider == "" {
		provider = "myriplane"
	}
	return fmt.Sprintf("%s:%s", provider, identity)
}

func ListUsers(filter string) (users []*User, err error) {
	if filter == "" {
		// Implementation of the empty filter case
		userMap, err := uconfig.Storage.GetObjectsByIndex(uconfig.UsersIndexBaseKey, USER_BY_IDENTITY_INDEX, "")
		if err != nil {
			return nil, fmt.Errorf("error listing users: %v", err)
		}
		users = make([]*User, 0)
		for _, userObj := range userMap {
			if user, ok := userObj.(*User); ok {
				users = append(users, user)
			}
		}
		return users, nil
	} else {
		var filterit *filterlib.Filter
		filterit, err = filterlib.NewFilter(filter)
		if err != nil {
			return nil, fmt.Errorf("error creating filter: %v", err)
		}
		userMap, err := uconfig.Storage.GetObjectsByIndex(uconfig.UsersIndexBaseKey, USER_BY_IDENTITY_INDEX, "")
		if err != nil {
			return nil, fmt.Errorf("error listing users: %v", err)
		}
		users = make([]*User, 0)
		for _, userObj := range userMap {
			if user, ok := userObj.(*User); ok {
				if filterit.Match(user.Identity) {
					users = append(users, user)
				}
			}
		}
		return users, nil
	}
}

// return nil, nil

func FindUserByIdentity(identity string, provider string) (user *User, err error) {
	objuser, err := uconfig.Storage.GetObjectByCollectionIndex(uconfig.UsersIndexBaseKey, USER_BY_IDENTITY_INDEX, ProviderIdentityString(identity, provider))
	if err != nil {
		return nil, fmt.Errorf("error getting user by identity: %v", err)
	}
	if objuser == nil {
		return nil, fmt.Errorf("user not found")
	}
	user, ok := objuser.(*User)
	if !ok {
		return nil, fmt.Errorf("error casting user: %v", err)
	}
	return
}

func FindUserByEmail(email string) (user *User, err error) {
	objuser, err := uconfig.Storage.GetObjectByCollectionIndex(uconfig.UsersIndexBaseKey, USER_BY_EMAIL_INDEX, email)
	if err != nil {
		return nil, fmt.Errorf("error getting user by email: %v", err)
	}
	user, ok := objuser.(*User)
	if !ok {
		return nil, fmt.Errorf("error casting user: %v", err)
	}
	return
}

func DeleteUserByIdentity(identity string, provider string) (err error) {
	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			err = fmt.Errorf("error unwrapping user: %v", err)
			return
		}
		if obj.Obj() == nil {
			return fmt.Errorf("not found"), false
		}
		dodel = true
		return
	}

	err = uconfig.Storage.MutateObjectFromIndex(uconfig.UsersIndexBaseKey, ProviderIdentityString(identity, provider),
		USER_BY_IDENTITY_INDEX, mutator, common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		err = fmt.Errorf("error mutating object: %v", err)
	}
	return
}

func DeleteUserByEmail(email string) (err error) {
	mutator := func(key string, obj *common.Unwrappable) (err error, dodel bool) {
		err = obj.Unwrap()
		if err != nil {
			err = fmt.Errorf("error unwrapping user: %v", err)
			return
		}
		if obj.Obj() == nil {
			return fmt.Errorf("not found"), false
		}
		dodel = true
		return
	}

	err = uconfig.Storage.MutateObjectFromIndex(uconfig.UsersIndexBaseKey, email,
		USER_BY_EMAIL_INDEX, mutator, common.OptionDebuglevel(uconfig.DebugLevel))
	if err != nil {
		err = fmt.Errorf("error mutating object: %v", err)
	}
	return
}

func (u *User) AddRole(r *Role) {
	if r.Tenant == "" {
		if _, ok := u.Roles[r.Role]; !ok {
			u.Roles[r.Role] = u.GoodTokenVersion
		}
	} else {
		if _, ok := u.TenantRoles[r.Tenant]; !ok {
			u.TenantRoles[r.Tenant] = &RoleMap{
				Values: make(map[string]int64),
			}
		}
		u.TenantRoles[r.Tenant].Values[r.Role] = u.GoodTokenVersion
	}
}

func (u *User) RemoveRole(r *Role) {
	if r.Tenant == "" {
		delete(u.Roles, r.Role)
	} else {
		if _, ok := u.TenantRoles[r.Tenant]; !ok {
			return
		}
		delete(u.TenantRoles[r.Tenant].Values, r.Role)
	}
}
