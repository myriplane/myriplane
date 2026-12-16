// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package etcd

import (
	"context"
	"path"
	"sync"
	"time"

	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/store/common"
	clientv3 "go.etcd.io/etcd/client/v3"
)

type EtcdInformer struct {
	client  *clientv3.Client
	updates chan *common.Update
	errors  chan error
	prefix  string
	ctx     context.Context
	cancel  context.CancelFunc
	stopCh  chan struct{}
	started bool
	mu      sync.Mutex
}

type EtcdInformerFactory struct {
	client    *clientv3.Client
	stopCh    chan struct{}
	informers map[string]*EtcdInformer
	namespace string
}

func newEtcdInformer(client *clientv3.Client, prefix string) *EtcdInformer {
	return &EtcdInformer{client: client, prefix: prefix}
}

func (ei *EtcdInformer) Watch(prefix string) (chan *common.Update, chan error) {
	ei.mu.Lock()
	defer ei.mu.Unlock()

	if ei.started {
		return ei.updates, ei.errors
	}

	// Note: prefix parameter is ignored - the actual prefix (including namespace)
	// was set when the informer was created via MakeInformer
	bufSize := tunables.GetInformerWatchBufferSize()
	ei.updates = make(chan *common.Update, bufSize)
	ei.errors = make(chan error, 10)
	ei.stopCh = make(chan struct{})
	ei.ctx, ei.cancel = context.WithCancel(context.Background())
	ei.started = true

	go ei.run()

	return ei.updates, ei.errors
}

func (ei *EtcdInformer) run() {
	defer close(ei.updates)
	defer close(ei.errors)

	watchChan := ei.client.Watch(ei.ctx, ei.prefix, clientv3.WithPrefix())

	for {
		select {
		case <-ei.stopCh:
			return
		case <-ei.ctx.Done():
			return
		case resp, ok := <-watchChan:
			if !ok {
				// Watch channel closed, exit
				return
			}
			if resp.Err() != nil {
				select {
				case ei.errors <- resp.Err():
				case <-ei.stopCh:
					return
				}
				continue
			}
			for _, ev := range resp.Events {
				update := &common.Update{
					Version: ev.Kv.ModRevision,
					Key:     string(ev.Kv.Key),
					Value:   ev.Kv.Value,
				}
				if ev.Type == clientv3.EventTypeDelete {
					update.Type = common.EventDelete
				} else {
					update.Type = common.EventPut
				}
				select {
				case ei.updates <- update:
				case <-ei.stopCh:
					return
				}
			}
		}
	}
}

func (ei *EtcdInformer) Stop() {
	ei.mu.Lock()
	defer ei.mu.Unlock()

	if !ei.started {
		return
	}

	close(ei.stopCh)
	ei.cancel()
	ei.started = false
}

func newEtcdInformerFactory(etcdconfig *clientv3.Config, dialTimeout time.Duration, namespace string) (*EtcdInformerFactory, error) {
	cli, err := clientv3.New(*etcdconfig)
	if err != nil {
		return nil, err
	}
	return &EtcdInformerFactory{
		client:    cli,
		stopCh:    make(chan struct{}),
		namespace: namespace,
	}, nil
}

func (factory *EtcdInformerFactory) MakeInformer(prefix string) (ret common.Informer) {
	if factory.informers == nil {
		factory.informers = make(map[string]*EtcdInformer)
	}
	if ret, ok := factory.informers[prefix]; ok {
		return ret
	}
	// Prefix with namespace to match how the store prefixes keys
	fullPrefix := path.Join(factory.namespace, prefix)
	i := newEtcdInformer(factory.client, fullPrefix)
	factory.informers[prefix] = i
	return i
}

func (eif *EtcdInformerFactory) Start() error {
	log.Debugf("EtcdInformerFactory started")
	return nil
}

func (eif *EtcdInformerFactory) Stop() error {
	close(eif.stopCh)

	// Stop all informers
	for _, informer := range eif.informers {
		informer.Stop()
	}

	if err := eif.client.Close(); err != nil {
		return err
	}
	log.Debugf("EtcdInformerFactory stopped")
	return nil
}
