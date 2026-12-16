// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

/*
Copyright 2020 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// NOTE: This file was originally pulled from https://github.com/kubernetes-sigs/cluster-api/blob/main/cmd/clusterctl/client.go
// Some modifications were made to make it work with myriplane

package k8stools

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	tenancyv1alpha1 "github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/apis/tenancy/v1alpha1"
	vcclient "github.com/myriplane/cluster-api-provider-nested/virtualcluster/pkg/client/clientset/versioned"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	runtime "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	controllerlogs "sigs.k8s.io/controller-runtime/pkg/log"
)

// Generic client pool that works with any type
type ClientPool[T any] struct {
	clients   []T
	available []bool
	mutex     sync.Mutex
}

// NewClientPool creates a new generic client pool
func NewClientPool[T any](capacity int) *ClientPool[T] {
	return &ClientPool[T]{
		clients:   make([]T, 0, capacity),
		available: make([]bool, 0, capacity),
		mutex:     sync.Mutex{},
	}
}

// Generic methods for ClientPool
func (p *ClientPool[T]) getAvailableClient() (T, int, error) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	for i, available := range p.available {
		if available {
			p.available[i] = false
			return p.clients[i], i, nil
		}
	}
	var zero T
	return zero, -1, fmt.Errorf("no available clients in pool")
}

func (p *ClientPool[T]) releaseClient(index int) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	if index >= 0 && index < len(p.available) {
		p.available[index] = true
	}
}

func (p *ClientPool[T]) addClient(client T) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	p.clients = append(p.clients, client)
	p.available = append(p.available, true)
}

func (p *ClientPool[T]) size() int {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	return len(p.clients)
}

// waitForAvailableClient waits for an available client with timeout
func (p *ClientPool[T]) waitForAvailableClient(timeout time.Duration) (T, int, error) {
	startTime := time.Now()
	for {
		if client, index, err := p.getAvailableClient(); err == nil {
			return client, index, nil
		}

		// Check if timeout exceeded
		if time.Since(startTime) >= timeout {
			var zero T
			return zero, -1, fmt.Errorf("timeout waiting for available client after %v", timeout)
		}

		time.Sleep(10 * time.Millisecond) // Small wait before retry
	}
}

type entry struct {
	clientPool      *ClientPool[client.Client]
	clientsetPool   *ClientPool[kubernetes.Interface]
	vcclientsetPool *ClientPool[vcclient.Interface]
	dynclientPool   *ClientPool[dynamic.Interface]
	inclusterPool   *ClientPool[client.Client]
	restconfigPool  *ClientPool[*rest.Config]
	factory         ClientFactory
	poolSize        int
	mutexFactory    sync.RWMutex // Changed to RWMutex for better performance
	// Track client indices for release - use single map with stronger synchronization
	clientIndices      map[interface{}]int
	clientIndicesMutex sync.RWMutex // Changed to RWMutex and stronger synchronization
}

type ClientCache struct {
	cache    *utils.InMemCacheStoppable
	poolSize int
}

var globalFactoryCache *ClientCache

var debugLevel int
var clientAcquisitionTimeout = 180 * time.Second // Default timeout for acquiring clients

func init() {
	err := tenancyv1alpha1.AddToScheme(scheme.Scheme)
	if err != nil {
		panic(fmt.Sprintf("failed to register tenancy v1alpha1 schemes in k8stools: %s", err.Error()))
	}
}

func SetFactoryCacheDebugLevel(level int) {
	debugLevel = level
}

func SetClientAcquisitionTimeout(timeout time.Duration) {
	if timeout <= 0 {
		timeout = 30 * time.Second // Default to 30 seconds if invalid
	}
	clientAcquisitionTimeout = timeout
}

func GetFactoryCache() *ClientCache {
	if globalFactoryCache == nil {
		globalFactoryCache = &ClientCache{
			cache:    utils.NewInMemCacheStoppable().Start(),
			poolSize: tunables.ClusterControllerWorkers() + tunables.DeployControllerWorkers(),
		}
	}
	return globalFactoryCache
}

func newEntry(poolSize int) *entry {
	return &entry{
		clientPool:         NewClientPool[client.Client](poolSize),
		clientsetPool:      NewClientPool[kubernetes.Interface](poolSize),
		vcclientsetPool:    NewClientPool[vcclient.Interface](poolSize),
		dynclientPool:      NewClientPool[dynamic.Interface](poolSize),
		inclusterPool:      NewClientPool[client.Client](poolSize),
		restconfigPool:     NewClientPool[*rest.Config](poolSize),
		poolSize:           poolSize,
		mutexFactory:       sync.RWMutex{},
		clientIndices:      make(map[interface{}]int),
		clientIndicesMutex: sync.RWMutex{},
	}
}

// Entry helper functions for tracking client usage with improved synchronization
func (e *entry) trackClient(client interface{}, index int) {
	e.clientIndicesMutex.Lock()
	defer e.clientIndicesMutex.Unlock()
	e.clientIndices[client] = index
}

func (e *entry) untrackClient(client interface{}) int {
	e.clientIndicesMutex.Lock()
	defer e.clientIndicesMutex.Unlock()
	index, exists := e.clientIndices[client]
	if exists {
		delete(e.clientIndices, client)
		return index
	}
	return -1
}

func (f *ClientCache) GetGenericClient(auth *apiobjects.Cluster) (client.Client, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetGenericClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetGenericClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool
			if client, index, err := entry.clientPool.getAvailableClient(); err == nil {
				entry.trackClient(client, index)
				f.cache.Set(auth.Uuid, entry)
				return client, nil
			}

			// If no client available and pool not full, create a new one
			if entry.clientPool.size() < entry.poolSize {
				if entry.factory != nil {
					client, err := entry.factory.GenericClient()
					if err != nil {
						return nil, err
					}
					//
					entry.clientPool.addClient(client)
					index := entry.clientPool.size() - 1
					entry.clientPool.mutex.Lock()
					entry.clientPool.available[index] = false // Mark as used
					entry.clientPool.mutex.Unlock()
					entry.trackClient(client, index)
					f.cache.Set(auth.Uuid, entry)
					return client, nil
				}
			}

			// Pool is full, wait for an available client (blocking with timeout)
			if client, index, err := entry.clientPool.waitForAvailableClient(clientAcquisitionTimeout); err == nil {
				entry.trackClient(client, index)
				f.cache.Set(auth.Uuid, entry)
				return client, nil
			} else {
				return nil, fmt.Errorf("failed to acquire client from pool: %w", err)
			}
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	client, err := fac.GenericClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create generic client: %w", err)
	}
	entry.clientPool.addClient(client)
	entry.clientPool.mutex.Lock()
	entry.clientPool.available[0] = false // Mark as used
	entry.clientPool.mutex.Unlock()
	entry.trackClient(client, 0)
	f.cache.Set(auth.Uuid, entry)
	return client, nil
}

func (f *ClientCache) GetGenericClientNoBlock(auth *apiobjects.Cluster) (client.Client, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetGenericClientNoBlock from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetGenericClientNoBlock")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool (non-blocking)
			if client, index, err := entry.clientPool.getAvailableClient(); err == nil {
				entry.trackClient(client, index)
				f.cache.Set(auth.Uuid, entry)
				return client, nil
			}

			// If no client available and pool not full, create a new one
			if entry.clientPool.size() < entry.poolSize {
				if entry.factory != nil {
					client, err := entry.factory.GenericClient()
					if err != nil {
						return nil, err
					}

					entry.clientPool.addClient(client)
					index := entry.clientPool.size() - 1
					entry.clientPool.mutex.Lock()
					entry.clientPool.available[index] = false // Mark as used
					entry.clientPool.mutex.Unlock()
					entry.trackClient(client, index)
					f.cache.Set(auth.Uuid, entry)
					return client, nil
				}
			}

			// Pool is full and no clients available, return error (non-blocking)
			return nil, fmt.Errorf("nolock")
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	client, err := fac.GenericClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create generic client: %w", err)
	}
	entry.clientPool.addClient(client)
	entry.clientPool.mutex.Lock()
	entry.clientPool.available[0] = false // Mark as used
	entry.clientPool.mutex.Unlock()
	entry.trackClient(client, 0)
	f.cache.Set(auth.Uuid, entry)
	return client, nil
}

func (f *ClientCache) ReleaseGenericClient(auth *apiobjects.Cluster, clientToRelease client.Client) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("ReleaseGenericClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("ReleaseGenericClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			index := entry.untrackClient(clientToRelease)
			if index >= 0 {
				entry.clientPool.releaseClient(index)
			} else {
				log.Errorf("failed to release generic client: client not tracked")
			}
		} else {
			log.Errorf("failed to release generic client: cast error")
		}
	} else {
		log.Errorf("failed to release generic client: missing entry")
	}
}

func (f *ClientCache) GetKubernetesClient(auth *apiobjects.Cluster) (kubernetes.Interface, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetKubernetesClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetKubernetesClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool
			if clientset, index, err := entry.clientsetPool.getAvailableClient(); err == nil {
				entry.trackClient(clientset, index)
				f.cache.Set(auth.Uuid, entry)
				return clientset, nil
			}

			// If no client available and pool not full, create a new one
			if entry.clientsetPool.size() < entry.poolSize {
				if entry.factory != nil {
					clientset, err := entry.factory.KubernetesClientSet()
					if err != nil {
						return nil, err
					}
					entry.clientsetPool.addClient(clientset)
					index := entry.clientsetPool.size() - 1
					entry.clientsetPool.mutex.Lock()
					entry.clientsetPool.available[index] = false // Mark as used
					entry.clientsetPool.mutex.Unlock()
					entry.trackClient(clientset, index)
					f.cache.Set(auth.Uuid, entry)
					return clientset, nil
				}
			}

			// Pool is full, wait for an available client (blocking with timeout)
			if clientset, index, err := entry.clientsetPool.waitForAvailableClient(clientAcquisitionTimeout); err == nil {
				entry.trackClient(clientset, index)
				f.cache.Set(auth.Uuid, entry)
				return clientset, nil
			} else {
				return nil, fmt.Errorf("failed to acquire clientset from pool: %w", err)
			}
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	clientset, err := fac.KubernetesClientSet()
	if err != nil {
		return nil, fmt.Errorf("failed to create kubernetes client: %w", err)
	}
	entry.clientsetPool.addClient(clientset)
	entry.clientsetPool.mutex.Lock()
	entry.clientsetPool.available[0] = false // Mark as used
	entry.clientsetPool.mutex.Unlock()
	entry.trackClient(clientset, 0)
	f.cache.Set(auth.Uuid, entry)
	return clientset, nil
}

func (f *ClientCache) GetKubernetesClientNoBlock(auth *apiobjects.Cluster) (kubernetes.Interface, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetKubernetesClientNoBlock from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetKubernetesClientNoBlock")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool (non-blocking)
			if clientset, index, err := entry.clientsetPool.getAvailableClient(); err == nil {
				entry.trackClient(clientset, index)
				f.cache.Set(auth.Uuid, entry)
				return clientset, nil
			}

			// If no client available and pool not full, create a new one
			if entry.clientsetPool.size() < entry.poolSize {
				if entry.factory != nil {
					clientset, err := entry.factory.KubernetesClientSet()
					if err != nil {
						return nil, err
					}
					entry.clientsetPool.addClient(clientset)
					index := entry.clientsetPool.size() - 1
					entry.clientsetPool.mutex.Lock()
					entry.clientsetPool.available[index] = false // Mark as used
					entry.clientsetPool.mutex.Unlock()
					entry.trackClient(clientset, index)
					f.cache.Set(auth.Uuid, entry)
					return clientset, nil
				}
			}

			// Pool is full and no clients available, return error (non-blocking)
			return nil, fmt.Errorf("nolock")
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	clientset, err := fac.KubernetesClientSet()
	if err != nil {
		return nil, fmt.Errorf("failed to create kubernetes client: %w", err)
	}
	entry.clientsetPool.addClient(clientset)
	entry.clientsetPool.mutex.Lock()
	entry.clientsetPool.available[0] = false // Mark as used
	entry.clientsetPool.mutex.Unlock()
	entry.trackClient(clientset, 0)
	f.cache.Set(auth.Uuid, entry)
	return clientset, nil
}

func (f *ClientCache) ReleaseKubernetesClient(auth *apiobjects.Cluster, clientToRelease kubernetes.Interface) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("ReleaseKubernetesClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("ReleaseKubernetesClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			index := entry.untrackClient(clientToRelease)
			if index >= 0 {
				entry.clientsetPool.releaseClient(index)
			} else {
				log.Errorf("failed to release kubernetes client: client not tracked")
			}
		} else {
			log.Errorf("failed to release kubernetes client: cast error")
		}
	} else {
		log.Errorf("failed to release kubernetes client: missing entry")
	}
}

func (f *ClientCache) GetVirtualClusterClient(auth *apiobjects.Cluster) (vcclient.Interface, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetVirtualClusterClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetVirtualClusterClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool
			if vcclientset, index, err := entry.vcclientsetPool.getAvailableClient(); err == nil {
				entry.trackClient(vcclientset, index)
				f.cache.Set(auth.Uuid, entry)
				return vcclientset, nil
			}

			// If no client available and pool not full, create a new one
			if entry.vcclientsetPool.size() < entry.poolSize {
				if entry.factory != nil {
					vcclientset, err := entry.factory.VirtualClusterClientSet()
					if err != nil {
						return nil, err
					}
					entry.vcclientsetPool.addClient(vcclientset)
					index := entry.vcclientsetPool.size() - 1
					entry.vcclientsetPool.mutex.Lock()
					entry.vcclientsetPool.available[index] = false // Mark as used
					entry.vcclientsetPool.mutex.Unlock()
					entry.trackClient(vcclientset, index)
					f.cache.Set(auth.Uuid, entry)
					return vcclientset, nil
				}
			}

			// Pool is full, wait for an available client (blocking with timeout)
			if vcclientset, index, err := entry.vcclientsetPool.waitForAvailableClient(clientAcquisitionTimeout); err == nil {
				entry.trackClient(vcclientset, index)
				f.cache.Set(auth.Uuid, entry)
				return vcclientset, nil
			} else {
				return nil, fmt.Errorf("failed to acquire virtual cluster client from pool: %w", err)
			}
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	vcclientset, err := fac.VirtualClusterClientSet()
	if err != nil {
		return nil, fmt.Errorf("failed to create virtual cluster client: %w", err)
	}
	entry.vcclientsetPool.addClient(vcclientset)
	entry.vcclientsetPool.mutex.Lock()
	entry.vcclientsetPool.available[0] = false
	entry.vcclientsetPool.mutex.Unlock()
	// Mark as used
	entry.trackClient(vcclientset, 0)
	f.cache.Set(auth.Uuid, entry)
	return vcclientset, nil
}

func (f *ClientCache) GetVirtualClusterClientNoBlock(auth *apiobjects.Cluster) (vcclient.Interface, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetVirtualClusterClientNoBlock from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetVirtualClusterClientNoBlock")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool (non-blocking)
			if vcclientset, index, err := entry.vcclientsetPool.getAvailableClient(); err == nil {
				entry.trackClient(vcclientset, index)
				f.cache.Set(auth.Uuid, entry)
				return vcclientset, nil
			}

			// If no client available and pool not full, create a new one
			if entry.vcclientsetPool.size() < entry.poolSize {
				if entry.factory != nil {
					vcclientset, err := entry.factory.VirtualClusterClientSet()
					if err != nil {
						return nil, err
					}
					entry.vcclientsetPool.addClient(vcclientset)
					index := entry.vcclientsetPool.size() - 1
					entry.vcclientsetPool.mutex.Lock()
					entry.vcclientsetPool.available[index] = false // Mark as used
					entry.vcclientsetPool.mutex.Unlock()
					entry.trackClient(vcclientset, index)
					f.cache.Set(auth.Uuid, entry)
					return vcclientset, nil
				}
			}

			// Pool is full and no clients available, return error (non-blocking)
			return nil, fmt.Errorf("nolock")
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	vcclientset, err := fac.VirtualClusterClientSet()
	if err != nil {
		return nil, fmt.Errorf("failed to create virtual cluster client: %w", err)
	}
	entry.vcclientsetPool.addClient(vcclientset)
	entry.vcclientsetPool.mutex.Lock()
	entry.vcclientsetPool.available[0] = false // Mark as used
	entry.vcclientsetPool.mutex.Unlock()
	entry.trackClient(vcclientset, 0)
	f.cache.Set(auth.Uuid, entry)
	return vcclientset, nil
}

func (f *ClientCache) ReleaseVirtualClusterClient(auth *apiobjects.Cluster, clientToRelease vcclient.Interface) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("ReleaseVirtualClusterClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("ReleaseVirtualClusterClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			index := entry.untrackClient(clientToRelease)
			if index >= 0 {
				entry.vcclientsetPool.releaseClient(index)
			} else {
				log.Errorf("failed to release virtual cluster client: client not tracked")
			}
		} else {
			log.Errorf("failed to release virtual cluster client: cast error")
		}
	} else {
		log.Errorf("failed to release virtual cluster client: missing entry")
	}
}

func (f *ClientCache) GetRestClient(auth *apiobjects.Cluster) (*rest.Config, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetRestClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetRestClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available config from the pool
			if restconfig, index, err := entry.restconfigPool.getAvailableClient(); err == nil {
				entry.trackClient(restconfig, index)
				f.cache.Set(auth.Uuid, entry)
				return restconfig, nil
			}

			// If no config available and pool not full, create a new one
			if entry.restconfigPool.size() < entry.poolSize {
				if entry.factory != nil {
					restconfig := entry.factory.RestConfig()
					entry.restconfigPool.addClient(restconfig)
					index := entry.restconfigPool.size() - 1
					entry.restconfigPool.mutex.Lock()
					entry.restconfigPool.available[index] = false // Mark as used
					entry.restconfigPool.mutex.Unlock()
					entry.trackClient(restconfig, index)
					f.cache.Set(auth.Uuid, entry)
					return restconfig, nil
				}
			}

			// Pool is full, wait for an available config (blocking with timeout)
			if restconfig, index, err := entry.restconfigPool.waitForAvailableClient(clientAcquisitionTimeout); err == nil {
				entry.trackClient(restconfig, index)
				f.cache.Set(auth.Uuid, entry)
				return restconfig, nil
			} else {
				return nil, fmt.Errorf("failed to acquire rest config from pool: %w", err)
			}
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first config for the pool
	restconfig := fac.RestConfig()
	entry.restconfigPool.addClient(restconfig)
	entry.restconfigPool.mutex.Lock()
	entry.restconfigPool.available[0] = false // Mark as used
	entry.restconfigPool.mutex.Unlock()
	entry.trackClient(restconfig, 0)
	f.cache.Set(auth.Uuid, entry)
	return restconfig, nil
}

func (f *ClientCache) GetRestClientNoBlock(auth *apiobjects.Cluster) (*rest.Config, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetRestClientNoBlock from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetRestClientNoBlock")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available config from the pool (non-blocking)
			if restconfig, index, err := entry.restconfigPool.getAvailableClient(); err == nil {
				entry.trackClient(restconfig, index)
				f.cache.Set(auth.Uuid, entry)
				return restconfig, nil
			}

			// If no config available and pool not full, create a new one
			if entry.restconfigPool.size() < entry.poolSize {
				if entry.factory != nil {
					restconfig := entry.factory.RestConfig()
					entry.restconfigPool.addClient(restconfig)
					index := entry.restconfigPool.size() - 1
					entry.restconfigPool.mutex.Lock()
					entry.restconfigPool.available[index] = false // Mark as used
					entry.restconfigPool.mutex.Unlock()
					entry.trackClient(restconfig, index)
					f.cache.Set(auth.Uuid, entry)
					return restconfig, nil
				}
			}

			// Pool is full and no configs available, return error (non-blocking)
			return nil, fmt.Errorf("nolock")
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first config for the pool
	restconfig := fac.RestConfig()
	entry.restconfigPool.addClient(restconfig)
	entry.restconfigPool.mutex.Lock()
	entry.restconfigPool.available[0] = false // Mark as used
	entry.restconfigPool.mutex.Unlock()
	entry.trackClient(restconfig, 0)
	f.cache.Set(auth.Uuid, entry)
	return restconfig, nil
}

func (f *ClientCache) ReleaseRestClient(auth *apiobjects.Cluster, configToRelease *rest.Config) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("ReleaseRestClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("ReleaseRestClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			index := entry.untrackClient(configToRelease)
			if index >= 0 {
				entry.restconfigPool.releaseClient(index)
			} else {
				log.Errorf("failed to release rest client: config not tracked")
			}
		} else {
			log.Errorf("failed to release rest client: cast error")
		}
	} else {
		log.Errorf("failed to release rest client: missing entry")
	}
}

func (f *ClientCache) GetDynamicClient(auth *apiobjects.Cluster) (dynamic.Interface, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetDynamicClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetDynamicClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool
			if dynclient, index, err := entry.dynclientPool.getAvailableClient(); err == nil {
				entry.trackClient(dynclient, index)
				f.cache.Set(auth.Uuid, entry)
				return dynclient, nil
			}

			// If no client available and pool not full, create a new one
			if entry.dynclientPool.size() < entry.poolSize {
				if entry.factory != nil {
					dynclient, err := entry.factory.DynamicClient()
					if err != nil {
						return nil, err
					}
					entry.dynclientPool.addClient(dynclient)
					index := entry.dynclientPool.size() - 1
					entry.dynclientPool.mutex.Lock()
					entry.dynclientPool.available[index] = false // Mark as used
					entry.dynclientPool.mutex.Unlock()
					entry.trackClient(dynclient, index)
					f.cache.Set(auth.Uuid, entry)
					return dynclient, nil
				}
			}

			// Pool is full, wait for an available client (blocking with timeout)
			if dynclient, index, err := entry.dynclientPool.waitForAvailableClient(clientAcquisitionTimeout); err == nil {
				entry.trackClient(dynclient, index)
				f.cache.Set(auth.Uuid, entry)
				return dynclient, nil
			} else {
				return nil, fmt.Errorf("failed to acquire dynamic client from pool: %w", err)
			}
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	dynclient, err := fac.DynamicClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create dynamic client: %w", err)
	}
	entry.dynclientPool.addClient(dynclient)
	entry.dynclientPool.mutex.Lock()
	entry.dynclientPool.available[0] = false // Mark as used
	entry.dynclientPool.mutex.Unlock()
	entry.trackClient(dynclient, 0)
	f.cache.Set(auth.Uuid, entry)
	return dynclient, nil
}

func (f *ClientCache) GetDynamicClientNoBlock(auth *apiobjects.Cluster) (dynamic.Interface, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetDynamicClientNoBlock from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetDynamicClientNoBlock")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool (non-blocking)
			if dynclient, index, err := entry.dynclientPool.getAvailableClient(); err == nil {
				entry.trackClient(dynclient, index)
				f.cache.Set(auth.Uuid, entry)
				return dynclient, nil
			}

			// If no client available and pool not full, create a new one
			if entry.dynclientPool.size() < entry.poolSize {
				if entry.factory != nil {
					dynclient, err := entry.factory.DynamicClient()
					if err != nil {
						return nil, err
					}
					entry.dynclientPool.addClient(dynclient)
					index := entry.dynclientPool.size() - 1
					entry.dynclientPool.mutex.Lock()
					entry.dynclientPool.available[index] = false // Mark as used
					entry.dynclientPool.mutex.Unlock()
					entry.trackClient(dynclient, index)
					f.cache.Set(auth.Uuid, entry)
					return dynclient, nil
				}
			}

			// Pool is full and no clients available, return error (non-blocking)
			return nil, fmt.Errorf("nolock")
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	dynclient, err := fac.DynamicClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create dynamic client: %w", err)
	}
	entry.dynclientPool.addClient(dynclient)
	entry.dynclientPool.mutex.Lock()
	entry.dynclientPool.available[0] = false // Mark as used
	entry.dynclientPool.mutex.Unlock()
	entry.trackClient(dynclient, 0)
	f.cache.Set(auth.Uuid, entry)
	return dynclient, nil
}

func (f *ClientCache) ReleaseDynamicClient(auth *apiobjects.Cluster, clientToRelease dynamic.Interface) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("ReleaseDynamicClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("ReleaseDynamicClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			index := entry.untrackClient(clientToRelease)
			if index >= 0 {
				entry.dynclientPool.releaseClient(index)
			} else {
				log.Errorf("failed to release dynamic client: client not tracked")
			}
		} else {
			log.Errorf("failed to release dynamic client: cast error")
		}
	} else {
		log.Errorf("failed to release dynamic client: missing entry")
	}
}

// NewInClusterClient creates a client that has virtualcluster and clusterversion schemes registered
func (f *ClientCache) GetInClusterClient(auth *apiobjects.Cluster) (client.Client, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetInClusterClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetInClusterClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool
			if incluster, index, err := entry.inclusterPool.getAvailableClient(); err == nil {
				entry.trackClient(incluster, index)
				f.cache.Set(auth.Uuid, entry)
				return incluster, nil
			}

			// If no client available and pool not full, create a new one
			if entry.inclusterPool.size() < entry.poolSize {
				if entry.factory != nil {
					incluster, err := entry.factory.InClusterClient()
					if err != nil {
						return nil, err
					}
					entry.inclusterPool.addClient(incluster)
					index := entry.inclusterPool.size() - 1
					entry.inclusterPool.mutex.Lock()
					entry.inclusterPool.available[index] = false // Mark as used
					entry.inclusterPool.mutex.Unlock()
					entry.trackClient(incluster, index)
					f.cache.Set(auth.Uuid, entry)
					return incluster, nil
				}
			}

			// Pool is full, wait for an available client (blocking with timeout)
			if incluster, index, err := entry.inclusterPool.waitForAvailableClient(clientAcquisitionTimeout); err == nil {
				entry.trackClient(incluster, index)
				f.cache.Set(auth.Uuid, entry)
				return incluster, nil
			} else {
				return nil, fmt.Errorf("failed to acquire in cluster client from pool: %w", err)
			}
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	incluster, err := fac.InClusterClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create in cluster client: %w", err)
	}
	entry.inclusterPool.addClient(incluster)
	entry.inclusterPool.mutex.Lock()
	entry.inclusterPool.available[0] = false // Mark as used
	entry.inclusterPool.mutex.Unlock()
	entry.trackClient(incluster, 0)
	f.cache.Set(auth.Uuid, entry)
	return incluster, nil
}

func (f *ClientCache) GetInClusterClientNoBlock(auth *apiobjects.Cluster) (client.Client, error) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("GetInClusterClientNoBlock from %s", log.CodeCallString(2))
		} else {
			log.Debugf("GetInClusterClientNoBlock")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			// Try to get an available client from the pool (non-blocking)
			if incluster, index, err := entry.inclusterPool.getAvailableClient(); err == nil {
				entry.trackClient(incluster, index)
				f.cache.Set(auth.Uuid, entry)
				return incluster, nil
			}

			// If no client available and pool not full, create a new one
			if entry.inclusterPool.size() < entry.poolSize {
				if entry.factory != nil {
					incluster, err := entry.factory.InClusterClient()
					if err != nil {
						return nil, err
					}
					entry.inclusterPool.addClient(incluster)
					index := entry.inclusterPool.size() - 1
					entry.inclusterPool.mutex.Lock()
					entry.inclusterPool.available[index] = false // Mark as used
					entry.inclusterPool.mutex.Unlock()
					entry.trackClient(incluster, index)
					f.cache.Set(auth.Uuid, entry)
					return incluster, nil
				}
			}

			// Pool is full and no clients available, return error (non-blocking)
			return nil, fmt.Errorf("nolock")
		} else {
			return nil, fmt.Errorf("error casting entry")
		}
	}

	// Create new entry with pool
	fac, err := NewClientFactoryFromClusterObject(auth)
	if err != nil {
		return nil, fmt.Errorf("failed to create client factory: %w", err)
	}
	entry := newEntry(f.poolSize)
	entry.factory = fac

	// Create the first client for the pool
	incluster, err := fac.InClusterClient()
	if err != nil {
		return nil, fmt.Errorf("failed to create in cluster client: %w", err)
	}
	entry.inclusterPool.addClient(incluster)
	entry.inclusterPool.mutex.Lock()
	entry.inclusterPool.available[0] = false // Mark as used
	entry.inclusterPool.mutex.Unlock()
	entry.trackClient(incluster, 0)
	f.cache.Set(auth.Uuid, entry)
	return incluster, nil
}

func (f *ClientCache) ReleaseInClusterClient(auth *apiobjects.Cluster, clientToRelease client.Client) {
	if debugLevel > 0 {
		if debugLevel > 1 {
			// printout the function which called this
			log.Debugf("ReleaseInClusterClient from %s", log.CodeCallString(2))
		} else {
			log.Debugf("ReleaseInClusterClient")
		}
	}
	v, ok := f.cache.Get(auth.Uuid)
	if ok {
		entry, ok := v.(*entry)
		if ok {
			index := entry.untrackClient(clientToRelease)
			if index >= 0 {
				entry.inclusterPool.releaseClient(index)
			} else {
				log.Errorf("failed to release in cluster client: client not tracked")
			}
		} else {
			log.Errorf("failed to release in cluster client: cast error")
		}
	} else {
		log.Errorf("failed to release in cluster client: missing entry")
	}
}

// ClientFactory provides abstractions that allow the Kubectl command to be extended across multiple types
// of resources and different API sets.
type ClientFactory interface {
	// GenericClient from controller runtime
	GenericClient() (client.Client, error)

	// KubernetesClientSet gives you back an external clientset
	KubernetesClientSet() (kubernetes.Interface, error)

	// VirtualClusterClientSet is the virtualcluster clientset
	VirtualClusterClientSet() (vcclient.Interface, error)

	// Get a dynamic client
	DynamicClient() (dynamic.Interface, error)

	// InClusterClient is a client that has virtualcluster and clusterversion schemes registered
	InClusterClient() (client.Client, error)

	RestConfig() *rest.Config
}

type factoryImpl struct {
	config *rest.Config
}

// creates a new client factory from a cluster object
func NewClientFactoryFromClusterObject(auth *apiobjects.Cluster) (ClientFactory, error) {
	// Check if at least one host is provided
	if len(auth.Addr) == 0 {
		return nil, fmt.Errorf("no hosts provided for connectivity verification")
	}

	// Create the rest.Config using the provided authentication data
	config := &rest.Config{
		Host: auth.Addr[0].Url, // Use the first host as the primary connection point
		TLSClientConfig: rest.TLSClientConfig{
			Insecure: auth.InsecureSkipTlsVerify,
			//			ServerName: auth.Addr[0].Url,
			ServerName: "",
		},
		Timeout: 10 * time.Second, // Set a timeout for the request
	}

	// Load CA data if provided, preferring CAData over CAFile
	if len(auth.CaData) > 0 {
		// caCertPool := x509.NewCertPool()
		// if !caCertPool.AppendCertsFromPEM(auth.TLSConfig.CAData) {
		// 	return nil, fmt.Errorf("failed to append CA certificate: invalid CA data provided")
		// }
		// config.TLSClientConfig.RootCAs = caCertPool
		config.CAData = auth.CaData
	} else if !auth.InsecureSkipTlsVerify {
		return nil, fmt.Errorf("CA data or CA file is required unless InsecureSkipTlsVerify is set to true")
	}

	// Load client certificate and key, preferring CertData/KeyData over CertFile/KeyFile
	if len(auth.CertData) > 0 && len(auth.KeyData) > 0 {
		config.CertData = auth.CertData
		config.KeyData = auth.KeyData
	} else if auth.BearerToken == "" {
		return nil, fmt.Errorf("either bearer token or both client key and cert data/files must be provided for authentication")
	}

	// Set authentication method: Bearer token
	if auth.BearerToken != "" {
		config.BearerToken = auth.BearerToken
	}

	//	log.Debugf("Bearer token: %s", config.BearerToken)

	return &factoryImpl{config: config}, nil
}

// this uses a kubeconfig file to create a client factory (or any other default means supported by the kubernetes client)
func NewClientFactory() (ClientFactory, error) {
	controllerlogs.SetLogger(log.GetSubLoggerAsLogr("k8s-controller-logs"))
	runtime.SetLogger(log.GetSubLoggerAsLogr("k8s-controller-runtime"))
	kubecfgFlags := genericclioptions.NewConfigFlags(true)
	// ok, instead of toRestConfig, we could configure the REST config directly
	// from values in etcd
	// ToRestConfig ends up calling code in NewDefaultClientConfigLoadingRules() which
	// finally gets it from the kubeconfig file (with either a switch or env var)
	config, err := kubecfgFlags.ToRESTConfig()
	if err != nil {
		return nil, err
	}
	return &factoryImpl{config: config}, nil
}

func (f *factoryImpl) GenericClient() (client.Client, error) {
	return client.New(f.config, client.Options{Scheme: scheme.Scheme})
}

func (f *factoryImpl) KubernetesClientSet() (kubernetes.Interface, error) {
	return kubernetes.NewForConfig(f.config)
}

func (f *factoryImpl) VirtualClusterClientSet() (vcclient.Interface, error) {
	return vcclient.NewForConfig(f.config)
}

func (f *factoryImpl) DynamicClient() (dynamic.Interface, error) {
	return dynamic.NewForConfig(f.config)
}

func (f *factoryImpl) RestConfig() *rest.Config {
	return f.config
}

// NewInClusterClient creates a client that has virtualcluster and clusterversion schemes registered
// Note: Schemes are now pre-registered during startup in cmd/myriplane/commands/run.go
func (f *factoryImpl) InClusterClient() (client.Client, error) {
	cliScheme := scheme.Scheme
	// create a new client to talk to apiserver directly
	return client.New(f.config, client.Options{Scheme: cliScheme})
}

func UsageErrorf(cmd *cobra.Command, format string, args ...interface{}) error {
	msg := fmt.Sprintf(format, args...)
	return fmt.Errorf("%s\nSee '%s -h' for help and examples", msg, cmd.CommandPath())
}

func CheckErr(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

// readFromFileOrURL reads the content from the file path or url.
func ReadFromFileOrURL(path string) ([]byte, error) {
	if isURL(path) {
		// read from an URL
		resp, err := http.Get(path) // #nosec G107 we are trusting an operator input
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()

		yamlContent, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		return yamlContent, nil
	}
	// read from a file
	content, err := os.ReadFile(filepath.Clean(path))
	return content, err
}

// isURL checks if `path` is an URL
func isURL(path string) bool {
	return strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://")
}

// this get the custom resource for each CV (Cluster Version - a tenancy.x-k8s.io CRD for a a version of a virtual cluster)
func CheckForCVs(dynClient dynamic.Interface) (*unstructured.UnstructuredList, error) {
	gvr := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io", // Replace with the actual group of your CRD
		Version:  "v1alpha1",         // Replace with the actual version of your CRD
		Resource: "clusterversions",
	}

	uList, err := dynClient.Resource(gvr).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("error listing clusterversions: %w", err)
	}
	return uList, nil
}

// This gets the custom resource for each VC
func CheckForVCs(dynClient dynamic.Interface) (*unstructured.UnstructuredList, error) {
	// Create a dynamic client.

	// Define the GroupVersionResource for 'virtualclusters'.
	gvr := schema.GroupVersionResource{
		Group:    "tenancy.x-k8s.io", // Replace with the actual group of your CRD
		Version:  "v1alpha1",         // Replace with the actual version of your CRD
		Resource: "virtualclusters",
	}

	// List the 'virtualclusters' resources.
	uList, err := dynClient.Resource(gvr).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("error listing virtualclusters: %w", err)
	}
	return uList, nil
}

// findResources traverses the nested fields in an UnstructuredList to find the specified path.
func FindInUnstructuredList(uList *unstructured.UnstructuredList, keys ...string) []interface{} {
	var results []interface{}

	// Iterate through each item in the UnstructuredList.
	for _, item := range uList.Items {
		// Start searching from the root of the item's Object.
		value := FindNestedField(item.Object, keys...)
		if value != nil {
			results = append(results, value)
		}
	}

	// Return all matching results found.
	return results
}

// findNestedField recursively navigates through nested maps and slices to find the specified path.
func FindNestedField(data map[string]interface{}, keys ...string) interface{} {
	// Start at the root of the data structure.
	current := data

	// Traverse the keys to find the specified path.
	for _, key := range keys {
		// If the current level is a map, navigate to the next key.
		if next, exists := current[key]; exists {
			switch nextTyped := next.(type) {
			case map[string]interface{}:
				// Continue traversing the map.
				current = nextTyped
			default:
				// Reached the desired key, return the value.
				if len(keys) == 1 {
					return nextTyped
				}
				current = map[string]interface{}{key: nextTyped}
			}
		} else {
			// Key not found, return nil.
			return nil
		}
	}
	return current
}

func DecodeSecret(data map[string]interface{}) (decoded map[string][]byte, err error) {
	decoded = make(map[string][]byte)
	// need the 'data' field
	if data["data"] != nil {
		// data should be a map
		if data["data"].(map[string]interface{}) != nil {
			// now go through the map and decode the data eack key / value pair use base64 decode
			for k, v := range data["data"].(map[string]interface{}) {
				// decode the data
				decoded[k], err = base64.StdEncoding.DecodeString(v.(string))
				if err != nil {
					return nil, fmt.Errorf("failed to decode secret: %w", err)
				}
			}
		}
	}
	return decoded, nil
}

// findSecret retrieves a secret from the Kubernetes cluster using the dynamic client.
func FindSecret(dynClient dynamic.Interface, namespace, secretName string) (map[string]interface{}, error) {
	// Define the GroupVersionResource for secrets.
	secretGVR := schema.GroupVersionResource{
		Group:    "",        // Secrets are in the core API group
		Version:  "v1",      // API version
		Resource: "secrets", // Resource type
	}

	// Get the secret using the dynamic client.
	secret, err := dynClient.Resource(secretGVR).Namespace(namespace).Get(context.TODO(), secretName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to get secret: %w", err)
	}

	// Return the secret's data.
	return secret.Object, nil
}
