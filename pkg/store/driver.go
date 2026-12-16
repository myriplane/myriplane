// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package store

import (
	"fmt"

	myriconf "github.com/myriplane/config"
	"github.com/myriplane/pkg/store/common"
	etcddriver "github.com/myriplane/pkg/store/etcd"
)

type storageDriverStart func(interface{}) (common.Storage, error)

var storageDrivers map[string]storageDriverStart

func init() {
	storageDrivers = make(map[string]storageDriverStart)
	RegisterStorageDriver("etcd", func(config interface{}) (common.Storage, error) {
		return etcddriver.NewEtcdStore(config.(*myriconf.EtcdConfig))
	})
}

func RegisterStorageDriver(name string, driver storageDriverStart) {
	storageDrivers[name] = driver
}

func NewStorage(driver string, config interface{}) (common.Storage, error) {
	starter, ok := storageDrivers[driver]
	if !ok {
		return nil, fmt.Errorf("unsupported storage driver: %s", driver)
	}
	return starter(config)
}
