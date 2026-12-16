// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package etcd

import (
	"path"

	"github.com/myriplane/config"
)

var testetcdconfig config.EtcdConfig

const (
	ETCD_DEV_ETC_TEST = "etcd-dev-etc" // the folder where the test etcd certs are stored for test cases
)

func init() {
	testetcdconfig = config.EtcdConfig{
		Endpoints: []string{"https://etcd0:2379"},
		TLSCert:   "../../../" + ETCD_DEV_ETC_TEST + "/client.crt",
		TLSKey:    "../../../" + ETCD_DEV_ETC_TEST + "/client.key",
		TLSCA:     "../../../" + ETCD_DEV_ETC_TEST + "/ca.crt",
		Namespace: "myriplane-test",
	}
}

type OptFunc func() func(*config.EtcdConfig)

func OptionTestEtcdConfigFolder(usefolder string) OptFunc {
	return func() func(*config.EtcdConfig) {
		return func(c *config.EtcdConfig) {
			c.TLSCert = path.Join(usefolder, "client.crt")
			c.TLSKey = path.Join(usefolder, "client.key")
			c.TLSCA = path.Join(usefolder, "ca.crt")
		}
	}
}
func OptionTestUseNamespace(ns string) OptFunc {
	return func() func(*config.EtcdConfig) {
		return func(c *config.EtcdConfig) {
			c.Namespace = ns
		}
	}
}

func OptionSubNamespace(ns string) OptFunc {
	return func() func(*config.EtcdConfig) {
		return func(c *config.EtcdConfig) {
			c.Namespace = path.Join(c.Namespace, ns)
		}
	}
}

func MakeTestEtcdSessionStore(opts ...OptFunc) (*EtcdStore, error) {
	var conf config.EtcdConfig
	conf.Endpoints = make([]string, len(testetcdconfig.Endpoints))
	copy(conf.Endpoints, testetcdconfig.Endpoints)
	conf.TLSCert = testetcdconfig.TLSCert
	conf.TLSKey = testetcdconfig.TLSKey
	conf.TLSCA = testetcdconfig.TLSCA
	conf.Namespace = testetcdconfig.Namespace
	for _, opt := range opts {
		opt()(&conf)
	}
	return NewEtcdStore(&conf, OptionDebuglevel(2))
}
