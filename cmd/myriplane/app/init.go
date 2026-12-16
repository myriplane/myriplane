// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package app

import (
	"fmt"

	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/store/common"
)

// Puts or checks for existence of initial objects in the database needed
// by myriplane for coe functionality
func InitCoreObjects(str common.Storage) (err error) {
	log.Debugf("Checking for core objects in storage.")
	// check if the root user object exists
	var ROOT_USER_KEY = tunables.GetRootUserKey()
	_, err = str.GetObject(ROOT_USER_KEY)
	if err != nil {
		log.Warnf("root user key '%s' missing or damaged. err %s", ROOT_USER_KEY, err.Error())
		// make the root user object
		root := apiobjects.InitRootUser()
		obj := apiobjects.SerWrapRootUser(root)
		// make the root user object
		err = str.PutObject(ROOT_USER_KEY, obj)
		if err != nil {
			return fmt.Errorf("error putting root user object: %v", err)
		} else {
			log.Debugf("root user key '%s' updated", ROOT_USER_KEY)
		}
	}

	return
}
