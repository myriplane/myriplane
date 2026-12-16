// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package etcd

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/myriplane/config"
	loglib "github.com/myriplane/log"
	"github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/utils"
	clientv3 "go.etcd.io/etcd/client/v3"
	concurrencyv3 "go.etcd.io/etcd/client/v3/concurrency"
	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

const (
	// the limit is supposedly 128 but we'll use 100 just to be safe
	MAX_TXN_OPS             = 100
	LOCK_TIMEOUT_SEC        = 5
	CONCURRENCY_SESSION_TTL = 10 // in seconds
	DEFAULT_NAMESPACE       = "myriplane"
	// so if we want to lock the key "foo" then we would lock the key "foo.lock"
	POSTFIX_LOCK_KEY = ".lock"
	// the TTL used when updating a single KV value using MutateObject
	MUTATE_KV_TIMEOUT = 10

	// Indexes in our etcd implementation are stored in a key with the following format:
	// <base>/INDEX_BASE_KEY/<indexname>/<key> where
	// <base> is often the location the entire collection of whatever is being indexed is stored in
	// addition to the index. INDEX_BASE_KEY should never be used
	// for a collection primary index value
	INDEX_BASE_KEY = ".index"
	// the key used to store the reverse index of an index
	// format is <base>/REVERSE_INDEX_KEY/<object-uuid>/<indexname>/<index-key>
	REVERSE_INDEX_KEY = ".rev"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("ETCDRV", "Etcd Storage Driver")
}

// An implmentation of the Storage interface using etcd
type EtcdStore struct {
	client             *clientv3.Client
	clientLock         *sync.Mutex
	clientValid        bool
	informerFactory    *EtcdInformerFactory
	opts               EtcdDriverOpts
	config             *config.EtcdConfig
	namespace          string
	maintenanceService *utils.PeriodicService
}

// Options for the etcd driver
type EtcdDriverOpts struct {
	transactionTimeout        time.Duration
	lockTimeout               time.Duration
	concurrencySessionTimeout time.Duration
	dialTimeout               time.Duration
	maintenanceInterval       time.Duration
	// how long the grpc connection (to etcd) will be kept alive once established
	// i.e. this is the time between pings
	grpcKeepAliveTime time.Duration
	// this is how long the grpc connection will wait for a ping reply from etcd
	grpcKeepAliveTimeout time.Duration
	dialRetries          int
	// InsecureSkipVerify bool
	Debuglevel int
}

func OptionMaintenanceInterval(interval time.Duration) (opts EtcdDriverOpts) {
	opts.maintenanceInterval = interval
	return
}

func OptionTransactionTimeout(timeout time.Duration) (opts EtcdDriverOpts) {
	opts.transactionTimeout = timeout
	return
}

func OptionLockTimeout(timeout time.Duration) (opts EtcdDriverOpts) {
	opts.lockTimeout = timeout
	return
}

func OptionConcurrencySessionTimeout(timeout time.Duration) (opts EtcdDriverOpts) {
	opts.concurrencySessionTimeout = timeout
	return
}

func OptionDebuglevel(debuglevel int) (opts EtcdDriverOpts) {
	opts.Debuglevel = debuglevel
	return
}

func OptionDialTimeout(timeout time.Duration) (opts EtcdDriverOpts) {
	opts.dialTimeout = timeout
	return
}

func OptionDialRetries(retries int) (opts EtcdDriverOpts) {
	opts.dialRetries = retries
	return
}

func OptionGrpcKeepAliveTime(time time.Duration) (opts EtcdDriverOpts) {
	opts.grpcKeepAliveTime = time
	return
}

func OptionGrpcKeepAliveTimeout(time time.Duration) (opts EtcdDriverOpts) {
	opts.grpcKeepAliveTimeout = time
	return
}

func MergeIntoOpts(orig EtcdDriverOpts, opts ...EtcdDriverOpts) (ret EtcdDriverOpts) {
	ret = orig
	for _, o := range opts {
		if o.transactionTimeout > 0 {
			ret.transactionTimeout = o.transactionTimeout
		}
		if o.lockTimeout > 0 {
			ret.lockTimeout = o.lockTimeout
		}
		if o.concurrencySessionTimeout > 0 {
			ret.concurrencySessionTimeout = o.concurrencySessionTimeout
		}
		if o.dialTimeout > 0 {
			ret.dialTimeout = o.dialTimeout
		}
		if o.dialRetries > 0 {
			ret.dialRetries = o.dialRetries
		}
		if o.Debuglevel > 0 {
			ret.Debuglevel = o.Debuglevel
		}
		if o.grpcKeepAliveTime > 0 {
			ret.grpcKeepAliveTime = o.grpcKeepAliveTime
		}
		if o.grpcKeepAliveTimeout > 0 {
			ret.grpcKeepAliveTimeout = o.grpcKeepAliveTimeout
		}
		if o.maintenanceInterval > 0 {
			ret.maintenanceInterval = o.maintenanceInterval
		}
	}
	return
}

func DefaultOpts() (ret EtcdDriverOpts) {
	ret.lockTimeout = LOCK_TIMEOUT_SEC * time.Second
	ret.transactionTimeout = 5 * time.Second
	ret.concurrencySessionTimeout = CONCURRENCY_SESSION_TTL * time.Second
	ret.dialTimeout = 5 * time.Second
	ret.dialRetries = 5
	ret.grpcKeepAliveTime = 15 * time.Second
	ret.grpcKeepAliveTimeout = 5 * time.Second
	ret.maintenanceInterval = 6 * time.Hour
	return
}

// func InitDriver(conf interface{}) (common.Storage, error) {
// 	etcdconf, ok := conf.(*config.EtcdConfig)
// 	if !ok {
// 		return nil, fmt.Errorf("invalid etcd config")
// 	}
// 	return NewEtcdStore(etcdconf, 5)
// }

func NewEtcdStore(conf *config.EtcdConfig, opts ...EtcdDriverOpts) (ret *EtcdStore, err error) {
	var etcdconfig *clientv3.Config

	ret = &EtcdStore{
		opts:       MergeIntoOpts(DefaultOpts(), opts...),
		config:     conf,
		namespace:  conf.Namespace,
		clientLock: &sync.Mutex{},
	}

	if len(ret.namespace) < 1 {
		ret.namespace = DEFAULT_NAMESPACE
	}

	if !strings.HasSuffix(ret.namespace, "/") {
		ret.namespace = ret.namespace + "/"
	}

	if conf.TLSCert == "" || conf.TLSKey == "" || conf.TLSCA == "" {
		err = fmt.Errorf("missing TLS configuration for etcd")
		return
	}

	caCert, err := os.ReadFile(conf.TLSCA)
	if err != nil {
		log.Fatalf("failed to read CA certificate: %v", err)
		err = fmt.Errorf("failed to read CA certificate: %v", err)
		return
	}
	caCertPool := x509.NewCertPool()
	caCertPool.AppendCertsFromPEM(caCert)

	cert, err := tls.LoadX509KeyPair(conf.TLSCert, conf.TLSKey)
	if err != nil {
		log.Fatalf("failed to load client certificate: %v", err)
		err = fmt.Errorf("failed to load client certificate: %v", err)
		return
	}

	// Setup TLS configuration
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      caCertPool,
	}

	etcdconfig = &clientv3.Config{
		Endpoints:   conf.Endpoints,
		DialTimeout: ret.opts.dialTimeout,
		TLS:         tlsConfig,
	}

	// ret.client, err = clientv3.New(*etcdconfig)
	// if err != nil {
	// 	return nil, err
	// }

	// Create a custom dialer with a timeout
	dialer := &net.Dialer{
		Timeout: ret.opts.dialTimeout,
	}

	ret.client, err = clientv3.New(clientv3.Config{
		Endpoints:   conf.Endpoints,
		DialTimeout: ret.opts.dialTimeout,
		TLS:         tlsConfig,
		DialOptions: []grpc.DialOption{
			grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp", addr)
			}),
			grpc.WithKeepaliveParams(keepalive.ClientParameters{
				Time:                ret.opts.grpcKeepAliveTime,
				Timeout:             ret.opts.grpcKeepAliveTimeout,
				PermitWithoutStream: true,
			}),
		},
	})

	if err != nil {
		log.Errorf("Error creating etcd client: %v", err)
		if ret.client == nil {
			ret.client = &clientv3.Client{}
		}
		return nil, err
	}

	ret.clientValid = true

	ret.informerFactory, err = newEtcdInformerFactory(etcdconfig, ret.opts.dialTimeout, ret.namespace)
	if err != nil {
		return nil, err
	}
	return
}

func (es *EtcdStore) Reset() error {
	es.clientLock.Lock()
	es.client = &clientv3.Client{}
	es.clientValid = false
	es.clientLock.Unlock()
	return nil
}

func (es *EtcdStore) getClient() *clientv3.Client {
	es.clientLock.Lock()
	defer es.clientLock.Unlock()
	if !es.clientValid {
		log.Errorf("EtcdStore.getClient() called on invalid client: here %s", log.Loc(log.StackLevel(2)))
	}
	return es.client
}

// func (es *EtcdStore) isValid() bool {
// 	es.clientLock.Lock()
// 	defer es.clientLock.Unlock()
// 	return es.clientValid
// }

// OpList is a list of operations
// we do this help manage when we have over MAX_TXN_OPS
type OpList struct {
	Lists       []*innerOpList
	currentList *innerOpList
	// the number of ops in the list
	Len int
}

type innerOpList struct {
	Ops []clientv3.Op
	// the number of ops in the list
	Len int
}

func NewOpList() *OpList {
	return &OpList{
		Lists: make([]*innerOpList, 0, 2),
	}
}

func (o *OpList) Add(op clientv3.Op) {
	if o.currentList == nil {
		o.currentList = &innerOpList{
			Ops: make([]clientv3.Op, 0, MAX_TXN_OPS),
		}
		o.Lists = append(o.Lists, o.currentList)
	}
	if o.currentList.Len == MAX_TXN_OPS {
		o.currentList = &innerOpList{
			Ops: make([]clientv3.Op, 0, MAX_TXN_OPS),
		}
		o.Lists = append(o.Lists, o.currentList)
	}
	o.currentList.Ops = append(o.currentList.Ops, op)
	o.Len++
	o.currentList.Len++
}

func (o *OpList) Length() int {
	return o.Len
}

type OpListCallback func(ops []clientv3.Op) (stop bool)

func (o *OpList) Iterate(cb OpListCallback) {
	for _, l := range o.Lists {
		stop := cb(l.Ops)
		if stop {
			break
		}
	}
}

func (es *EtcdStore) getLockKey(keyname string) string {
	return fmt.Sprintf("%s/%s.%s", es.namespace, POSTFIX_LOCK_KEY, keyname)
}

func (es *EtcdStore) debugf(level int, format string, args ...interface{}) {
	if level <= es.opts.Debuglevel {
		log.Debugf("etcdstore: "+format, args...)
	}
}

func (es *EtcdStore) txndebugf(format string, opts *common.StoreOpts, args ...interface{}) {
	if opts.DebugLevel > 0 {
		log.Debugf("etcdstore: "+format, args...)
	}
}

func (es *EtcdStore) StartMaintenance() (err error) {
	if es.maintenanceService != nil {
		return fmt.Errorf("maintenance service already started")
	}
	es.maintenanceService, err = StartMaintenance(es.client, es.config.Endpoints, es.opts.maintenanceInterval)
	return
}

func (es *EtcdStore) StopMaintenance() (err error) {
	if es.maintenanceService != nil {
		err = StopMaintenance(es.maintenanceService)
	}
	return
}

// Get a single key from the store
func (es *EtcdStore) Get(key string, opts ...func(*common.StoreOpts)) ([]byte, error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.RemovePrefix {
		return nil, fmt.Errorf("remove prefix is invalid for this operation")
	}
	if allopts.IfCondition != nil {
		return nil, fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	ctx, cancel := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel()
	es.txndebugf("Get: %s", allopts, es.prefix(key))
	resp, err := es.getClient().Get(ctx, es.prefix(key))
	if err != nil {
		return nil, err
	}
	if len(resp.Kvs) > 0 {
		if len(resp.Kvs) > 1 {
			log.Warnf("Multiple keys found for %s", key)
		}
		return resp.Kvs[0].Value, nil
	}
	return nil, nil
}

func (es *EtcdStore) GetAll(pre string, opts ...func(*common.StoreOpts)) (map[string][]byte, error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.RemovePrefix {
		return nil, fmt.Errorf("remove prefix is invalid for this operation")
	}
	if allopts.IfCondition != nil {
		return nil, fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}

	ctx, cancel := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel()
	es.debugf(1, "GetAll: %s", es.prefix(pre))
	resp, err := es.getClient().Get(ctx, es.prefix(pre), clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}
	ret := make(map[string][]byte)
	for _, kv := range resp.Kvs {
		ret[es.unprefix(string(kv.Key))] = kv.Value
	}
	return ret, nil
}

func (es *EtcdStore) GetNamespace() string {
	return es.namespace
}

func (es *EtcdStore) GetClient() *clientv3.Client {
	return es.getClient()
}

func (es *EtcdStore) prefix(prefixes ...string) string {
	pre := es.namespace
	for _, p := range prefixes {
		pre = path.Join(pre, p)
		//		pre += p + "/"
	}
	return pre
}

func (es *EtcdStore) join(prefixes ...string) string {
	pre := ""
	for _, p := range prefixes {
		pre = path.Join(pre, p)
		//		pre += p + "/"
	}
	return pre
}

func (es *EtcdStore) unprefix(key string, moreprefixes ...string) string {
	removelen := len(es.namespace)
	for _, p := range moreprefixes {
		removelen += len(p)
	}
	if len(key) < removelen {
		log.Warnf("key does not have namespace?: %s", key)
		return key
	}
	return key[removelen:]
}

func (es *EtcdStore) Join(parts ...string) string {
	return path.Join(parts...)
}

func (es *EtcdStore) Put(key string, value []byte, opts ...func(*common.StoreOpts)) error {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional put not supported yet")
		// TODO - just fix it below
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	es.debugf(1, "Put: %s", es.prefix(key))
	_, err := es.getClient().Put(ctx, es.prefix(key), string(value))
	return err
}

func (es *EtcdStore) PutAll(prefix string, values map[string][]byte, opts ...func(*common.StoreOpts)) error {
	if !strings.HasSuffix(prefix, "/") {
		prefix = prefix + "/"
	}

	allopts := common.NewStoreOpts(opts...)
	// if allopts.IfCondition != nil {
	// 	return fmt.Errorf("conditional get not supported yet")
	// 	// TODO - just fix it below
	// }

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start a new transaction
	txn := es.getClient().Txn(ctx)

	puts := make([]clientv3.Op, 0, len(values))
	// Add put operations to the transaction
	if allopts.RemovePrefix {
		// Delete all keys with the prefix
		puts = append(puts, clientv3.OpDelete(es.prefix(prefix), clientv3.WithPrefix()))
	}
	for key, value := range values {
		puts = append(puts, clientv3.OpPut(es.prefix(prefix+key), string(value)))
	}
	if allopts.IfCondition != nil {
		txn = txn.If(clientv3.Compare(clientv3.Value(allopts.IfCondition.Key), allopts.IfCondition.Operation, allopts.IfCondition.Val))
	}
	txn = txn.Then(puts...)
	// Commit the transaction
	txnResp, err := txn.Commit()
	if err != nil {
		fmt.Println("Error committing transaction:", err)
		err = fmt.Errorf("error committing transaction: %v", err)
		return err
	}

	// Check if the transaction was successful
	if !txnResp.Succeeded {
		return fmt.Errorf("transaction failed")
	}
	return nil
}

// func (es *EtcdStore) GetAll(prefix string) (map[string][]byte, error) {
// 	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
// 	defer cancel()
// 	resp, err := es.client.Get(ctx, es.prefix(prefix), clientv3.WithPrefix())
// 	if err != nil {
// 		return nil, err
// 	}
// 	ret := make(map[string][]byte)
// 	for _, kv := range resp.Kvs {
// 		ret[es.unprefix(string(kv.Key))] = kv.Value
// 	}
// 	return ret, nil
// }

func (es *EtcdStore) PutObjects(prefix string, objs map[string]common.SerialAdapter, opts ...func(*common.StoreOpts)) error {
	if !strings.HasSuffix(prefix, "/") {
		prefix = prefix + "/"
	}
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	if allopts.DebugLevel > 0 {
		es.txndebugf("PutObjects(%s)", allopts, prefix)
	}

	ctx, cancel := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel()

	var haveLock bool
	var lock *concurrencyv3.Mutex
	var lockkey string

	if allopts.RemovePrefix {
		// create a sessions to acquire a lock
		s, err := concurrencyv3.NewSession(es.getClient(), concurrencyv3.WithTTL(int(es.opts.concurrencySessionTimeout.Seconds())))
		if err != nil {
			return fmt.Errorf("error creating concurrency session: %v", err)
		}
		defer func() { _ = s.Close() }()
		lockkey = es.getLockKey(prefix)
		lock = concurrencyv3.NewMutex(s, lockkey)
		// timeout := 5 * time.Second
		ctx, cancel := context.WithTimeout(context.Background(), es.opts.lockTimeout)
		defer cancel()
		// acquire lock (or wait to have it)
		if err := lock.Lock(ctx); err != nil {
			log.Errorf("error acquiring etcd key (%s) lock:", err)
			return err
		}
		haveLock = true
		es.txndebugf("PutObjects(%s) acquired lock: %s", allopts, prefix, lockkey)
		// Delete all keys with the prefix
		txn := es.getClient().Txn(ctx)
		if allopts.IfCondition != nil {
			txn = txn.If(clientv3.Compare(clientv3.Value(allopts.IfCondition.Key), allopts.IfCondition.Operation, allopts.IfCondition.Val))
		}
		txn = txn.Then(clientv3.OpDelete(es.prefix(prefix), clientv3.WithPrefix()))
		_, err = txn.Commit()
		if err != nil {
			log.Errorf("Error deleting keys with prefix: %v", err)
			_ = lock.Unlock(context.Background())
			es.debugf(1, "PutObjects(%s) released lock: %s", prefix, lockkey)
			return err
		}
		es.txndebugf("PutObjects(%s) deleted old keys with prefix: %s", allopts, prefix)
	}

	// Start a new transaction
	//	puts := make([]clientv3.Op, 0, len(objs))
	ops := NewOpList()
	// Add put operations to the transaction
	for key, obj := range objs {
		err := obj.Finalize()
		if err != nil {
			return fmt.Errorf("error finalizing object: %v", err)
		}
		data, err := obj.GetSerialData()
		if err != nil {
			if haveLock {
				_ = lock.Unlock(context.Background())
				es.debugf(1, "PutObjects(%s) released lock: %s", prefix, lockkey)
			}
			return fmt.Errorf("error marshalling protobuf: %v", err)
		}
		//puts = append(puts, clientv3.OpPut(es.prefix(prefix, key), string(data)))
		ops.Add(clientv3.OpPut(es.prefix(prefix, key), string(data)))
	}

	firsttxn := true
	var txnerror error
	ops.Iterate(func(puts []clientv3.Op) (stop bool) {
		var txn clientv3.Txn
		txn = es.getClient().Txn(ctx)

		if firsttxn {
			if !haveLock && allopts.IfCondition != nil {
				txn = txn.If(clientv3.Compare(clientv3.Value(allopts.IfCondition.Key), allopts.IfCondition.Operation, allopts.IfCondition.Val))
			}
			firsttxn = false
		}
		txn = txn.Then(puts...)

		// Commit the transaction
		txnResp, err := txn.Commit()
		if err != nil {
			fmt.Println("Error committing transaction:", err)
			txnerror = fmt.Errorf("error committing transaction: %v", err)
			return true
		}
		if !txnResp.Succeeded {
			txnerror = fmt.Errorf("transaction failed")
			return true
		}
		return
	})
	if haveLock {
		_ = lock.Unlock(context.Background())
		es.debugf(1, "PutObjects(%s) released lock: %s", prefix, lockkey)
	}

	// Check if the transaction was successful
	return txnerror
}

func (es *EtcdStore) MutateCollection(prefix string, mutator common.MutateCollectionFunc, opts ...func(*common.StoreOpts)) error {
	// prefix should end with a '/'
	if !strings.HasSuffix(prefix, "/") {
		prefix = prefix + "/"
	}
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	es.txndebugf("MutateCollection(%s)", allopts, prefix)

	var haveLock bool
	var lock *concurrencyv3.Mutex
	var lockkey string

	// create a sessions to acquire a lock
	s, err := concurrencyv3.NewSession(es.getClient(), concurrencyv3.WithTTL(int(es.opts.concurrencySessionTimeout.Seconds())))
	if err != nil {
		return fmt.Errorf("error creating concurrency session: %v", err)
	}
	defer func() { _ = s.Close() }()
	lockkey = es.getLockKey(prefix)
	lock = concurrencyv3.NewMutex(s, lockkey)
	// timeout := 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), es.opts.lockTimeout)
	defer cancel()
	// acquire lock (or wait to have it)
	if err := lock.Lock(ctx); err != nil {
		log.Errorf("error acquiring etcd key (%s) lock:", err)
		return fmt.Errorf("error acquiring etcd key (%s) lock: %v", lockkey, err)
	}
	haveLock = true
	es.txndebugf("MutateCollection(%s) acquired lock: %s", allopts, prefix, lockkey)

	ctx2, cancel2 := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel2()

	// Get all existing keys with the prefix
	resp, err := es.getClient().Get(ctx2, es.prefix(prefix), clientv3.WithPrefix())
	if err != nil {
		log.Errorf("MutateCollection: Error getting keys with prefix: %v", err)
		return fmt.Errorf("error getting keys with prefix: %v", err)
	}
	// Create a map of existing keys
	origkeys := make(map[string]int)
	ret := make(map[string]*common.Unwrappable)
	prefixIndexes := prefix + INDEX_BASE_KEY
	for _, kv := range resp.Kvs {
		// ignore indexes
		if strings.Contains(string(kv.Key), prefixIndexes) {
			continue
		}
		es.txndebugf("MutateCollection(%s) unprefix: %s -> %s", allopts, prefix, string(kv.Key), es.unprefix(string(kv.Key), prefix))
		origkeys[es.unprefix(string(kv.Key), prefix)] = 0
		ret[es.unprefix(string(kv.Key), prefix)] = common.NewUnwrappable(kv.Value)
	}
	// Call the mutator function
	err = mutator(ret)
	if err != nil {
		log.Errorf("Error in mutator func: %v", err)
		_ = lock.Unlock(context.Background())
		es.debugf(1, "MutateObjects(%s) released lock: %s", prefix, lockkey)
		return fmt.Errorf("error in mutator func: %v", err)
	}
	// Create a list of operations
	ops := NewOpList()

	// Add put operations to the transaction
	for key, obj := range ret {
		log.Debugf("see key: %s", key)
		origkeys[key] = 1
		var err error
		var data []byte
		err = obj.Finalize()
		if err != nil {
			return fmt.Errorf("error finalizing object: %v", err)
		} else {
			data, err = obj.GetSerialData()
		}
		if err != nil {
			if haveLock {
				_ = lock.Unlock(context.Background())
				es.debugf(1, "MutateObjects(%s) released lock: %s", prefix, lockkey)
			}
			return fmt.Errorf("error marshalling protobuf: %v", err)
		}
		es.debugf(1, "MutateCollection(%s) putting key: %s", prefix, es.prefix(prefix, key))
		ops.Add(clientv3.OpPut(es.prefix(prefix, key), string(data)))
		// any indexes to update?
		doindexes := true
		var pointer string
		collectionbase := prefix
		var p string
		p, pointer = path.Split(key)
		es.debugf(2, "MutateCollection(%s) inferred ptr: %s", key, pointer)
		if len(collectionbase) == 0 {
			// attempt to infer the base of the colection from the key path
			if len(p) < 1 {
				doindexes = false
				if len(obj.GetIndexes()) > 0 {
					log.Errorf("MutateObject(%s) asked for index update, had no index base, and looks like a root level key - skipping index update - here %s", key, log.Loc(log.StackLevel(2)))
				}
			} else {
				collectionbase = p
			}
		}
		if doindexes {
			for indexname, index := range obj.GetIndexes() {
				relative := false
				if index.Base == "" {
					relative = true
					index.Base = collectionbase
				}
				for indexk, indexptr := range index.Ptrs {
					if indexptr == "" {
						indexptr = pointer
						if !relative {
							indexptr = es.join(collectionbase, indexptr)
						}
					}
					es.debugf(2, "MutateObject updating index: %s -> %s", es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk), indexptr)
					ops.Add(clientv3.OpPut(es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk), indexptr))
				}
			}
		}
	}
	// remove any keys that were not taken out of the passed in map by the mutator
	for key, v := range origkeys {
		if v == 0 {
			es.debugf(1, "MutateObjects(%s) deleting key: %s (%s)", prefix, es.prefix(prefix, key), key)
			//			puts = append(puts, clientv3.OpDelete(es.prefix(prefix, key)))
			ops.Add(clientv3.OpDelete(es.prefix(prefix, key)))
		}
	}

	firsttxn := true
	var txnerror error
	ops.Iterate(func(puts []clientv3.Op) (stop bool) {
		var txn clientv3.Txn

		ctx, cancel3 := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
		defer cancel3()

		txn = es.getClient().Txn(ctx)

		if firsttxn {
			if allopts.IfCondition != nil {
				txn = txn.If(clientv3.Compare(clientv3.Value(allopts.IfCondition.Key), allopts.IfCondition.Operation, allopts.IfCondition.Val))
			}
			firsttxn = false
		}
		txn = txn.Then(puts...)

		// Commit the transaction
		txnResp, err := txn.Commit()
		if err != nil {
			log.Errorf("Error committing transaction: %v", err)
			txnerror = fmt.Errorf("error committing transaction: %v", err)
			return true
		}
		// if len(txnResp.Responses) > 0 {
		// 	log.Debugf("MutateObjects(%s) responses: %+v", prefix, txnResp.Responses)
		// }
		if !txnResp.Succeeded {
			txnerror = fmt.Errorf("transaction failed")
			return true
		}
		return false
	})

	if haveLock {
		_ = lock.Unlock(context.Background())
		es.debugf(1, "MutateObjects(%s) released lock: %s", prefix, lockkey)
	}

	// Check if the transaction was successful
	return txnerror
}

func (es *EtcdStore) GetObjects(prefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return nil, fmt.Errorf("conditional get objects supported yet")
		// TODO - just fix it below
	}
	// prefix should end with a '/'
	if !strings.HasSuffix(prefix, "/") && !allopts.NoTrailingSlash {
		prefix = prefix + "/"
	}
	es.debugf(1, "GetObjects(%s)", prefix)
	ctx, cancel := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel()
	resp, err := es.getClient().Get(ctx, es.prefix(prefix), clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}
	ret := make(map[string]interface{})
	for _, kv := range resp.Kvs {
		currkey := string(kv.Key)
		if strings.Contains(currkey, prefix+INDEX_BASE_KEY) {
			// ignore indexes
			continue
		}
		anyobj := &anypb.Any{}
		es.debugf(1, "GetObjects(%s) found KV %s len(%d)", prefix, currkey, len(kv.Value))
		if len(kv.Value) == 0 {
			es.debugf(1, "GetObjects(%s) found KV %s but value is empty", prefix, string(kv.Key))
			ret[es.unprefix(string(kv.Key), prefix)] = nil
			continue
		}
		err = proto.Unmarshal(kv.Value, anyobj)
		if err != nil {
			return nil, fmt.Errorf("error unmarshalling protobuf from store: %v - here: %s", err, log.Loc(log.StackLevel(2)))
		}
		obj, err := anyobj.UnmarshalNew()
		if err != nil {
			return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v - here: %s", err, log.Loc(log.StackLevel(2)))
		}
		ret[es.unprefix(string(kv.Key), prefix)] = obj
	}
	return ret, nil
}

func (es *EtcdStore) GetObjectsByIndex(collectionPrefix string, indexname, indexprefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return nil, fmt.Errorf("conditional get objects supported yet")
		// TODO - just fix it below
	}
	// prefix should end with a '/'
	if !strings.HasSuffix(collectionPrefix, "/") && !allopts.NoTrailingSlash {
		collectionPrefix = collectionPrefix + "/"
	}
	es.debugf(1, "GetObjectsByIndex(%s)", collectionPrefix)
	ctx, cancel := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel()
	resp, err := es.getClient().Get(ctx, es.prefix(collectionPrefix), clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}
	// instead of doing a separate query for each index, we will just use the query for the entire collection
	// and then filter out the index keys first
	indexFoundCache := make(map[string]struct{})
	var indexquery string
	if len(indexprefix) > 0 {
		indexquery = es.prefix(collectionPrefix, INDEX_BASE_KEY, indexname, indexprefix)
	} else {
		indexquery = es.prefix(collectionPrefix, INDEX_BASE_KEY, indexname)
	}
	for _, kv := range resp.Kvs {
		currkey := string(kv.Key)
		indexkey, found := strings.CutPrefix(currkey, indexquery)
		if found {
			es.debugf(1, "GetObjectsByIndex(%s) found index key %s -> %s", collectionPrefix, indexkey, kv.Value)
			indexFoundCache[string(kv.Value)] = struct{}{}
		}
	}
	ret := make(map[string]interface{})
	for _, kv := range resp.Kvs {
		currkey := string(kv.Key)
		if strings.Contains(currkey, collectionPrefix+INDEX_BASE_KEY) {
			// ignore indexes
			continue
		}
		collkey := path.Base(currkey)
		_, ok := indexFoundCache[collkey]
		if ok {
			anyobj := &anypb.Any{}
			es.debugf(1, "GetObjectsByIndex(%s) found KV %s len(%d)", collectionPrefix, currkey, len(kv.Value))
			if len(kv.Value) == 0 {
				es.debugf(1, "GetObjectsByIndex(%s) found KV %s but value is empty", collectionPrefix, string(kv.Key))
				ret[collkey] = nil
				continue
			}
			err = proto.Unmarshal(kv.Value, anyobj)
			if err != nil {
				return nil, fmt.Errorf("error unmarshalling protobuf from store: %v - here: %s", err, log.Loc(log.StackLevel(2)))
			}
			obj, err := anyobj.UnmarshalNew()
			if err != nil {
				return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v - here: %s", err, log.Loc(log.StackLevel(2)))
			}
			ret[collkey] = obj
		}
	}
	return ret, nil
}

func (es *EtcdStore) GetObjectsByOtherIndex(indexFullPath string, indexName string, indexprefix string, opts ...func(*common.StoreOpts)) (map[string]interface{}, error) {
	// prefix should end with a '/'
	// if !strings.HasSuffix(collectionPrefix, "/") {
	// 	collectionPrefix = collectionPrefix + "/"
	// }
	es.debugf(1, "GetObjectsByOtherIndex(%s,%s,%s)", indexFullPath, indexName, indexprefix)
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return nil, fmt.Errorf("conditional get objects supported yet")
		// TODO - just fix it below
	}
	ctx, cancel := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel()
	var queryIndex string
	if len(indexprefix) != 0 {
		queryIndex = es.prefix(indexFullPath, INDEX_BASE_KEY, indexName, indexprefix)
	} else {
		queryIndex = es.prefix(indexFullPath, INDEX_BASE_KEY, indexName)
	}
	es.debugf(1, "GetObjectsByOtherIndex(%s,%s,%s) query index: %s", indexFullPath, indexName, indexprefix, queryIndex)
	resp, err := es.getClient().Get(ctx, queryIndex, clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}
	indexFoundCache := make(map[string]struct{})
	// var indexquery string
	// if len(indexprefix) > 0 {
	// 	indexquery = es.prefix(collectionPrefix, INDEX_BASE_KEY, indexname, indexprefix)
	// } else {
	// 	indexquery = es.prefix(collectionPrefix, INDEX_BASE_KEY, indexname)
	// }
	// for _, kv := range resp.Kvs {
	// 	currkey := string(kv.Key)
	// 	indexkey, found := strings.CutPrefix(currkey, indexquery)
	// 	if found {
	// 		es.debugf(1, "GetObjectsByIndex(%s) found index key %s -> %s", collectionPrefix, indexkey, kv.Value)
	// 		indexFoundCache[string(kv.Value)] = struct{}{}
	// 	}
	// }
	if len(resp.Kvs) == 0 {
		es.debugf(1, "GetObjectsByOtherIndex(%s,%s,%s) found no KVs", indexFullPath, indexName, indexprefix)
		return nil, nil
	}
	var collectionPrefix string
	for _, kv := range resp.Kvs {
		indexptr := string(kv.Value)
		keybase, indexkey := path.Split(indexptr)
		if collectionPrefix == "" {
			es.debugf(1, "GetObjectsByOtherIndex(%s,%s,%s) - referencing collection at %s", indexFullPath, indexName, indexprefix, keybase)
			collectionPrefix = keybase
		} else {
			if keybase != collectionPrefix {
				return nil, fmt.Errorf("error getting objects by other index: collection prefix mismatch - here: %s", log.Loc(log.StackLevel(2)))
			}
		}
		indexFoundCache[indexkey] = struct{}{}
	}
	resp, err = es.getClient().Get(ctx, es.prefix(collectionPrefix), clientv3.WithPrefix())
	if err != nil {
		return nil, err
	}
	ret := make(map[string]interface{})
	for _, kv := range resp.Kvs {
		currkey := string(kv.Key)
		if strings.Contains(currkey, collectionPrefix+INDEX_BASE_KEY) {
			// ignore indexes
			continue
		}
		collkey := path.Base(currkey)
		_, ok := indexFoundCache[collkey]
		if ok {
			anyobj := &anypb.Any{}
			es.debugf(1, "GetObjectsByOtherIndex(%s) found KV %s len(%d)", collectionPrefix, currkey, len(kv.Value))
			if len(kv.Value) == 0 {
				es.debugf(1, "GetObjectsByOtherIndex(%s) found KV %s but value is empty", collectionPrefix, string(kv.Key))
				ret[collkey] = nil
				continue
			}
			err = proto.Unmarshal(kv.Value, anyobj)
			if err != nil {
				return nil, fmt.Errorf("error unmarshalling protobuf from store: %v - here: %s", err, log.Loc(log.StackLevel(2)))
			}
			obj, err := anyobj.UnmarshalNew()
			if err != nil {
				return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v - here: %s", err, log.Loc(log.StackLevel(2)))
			}
			ret[collkey] = obj
		}
	}
	return ret, nil
}

func (es *EtcdStore) GetKeys(prefix string, opts ...func(*common.StoreOpts)) ([]string, error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return nil, fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}

	if !strings.HasSuffix(prefix, "/") && !allopts.NoTrailingSlash {
		prefix = prefix + "/"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := es.getClient().Get(ctx, es.prefix(prefix), clientv3.WithPrefix())
	if err != nil {
		return nil, fmt.Errorf("GetKeys: error getting keys with prefix: %v", err)
	}
	ret := make([]string, len(resp.Kvs))
	for _, kv := range resp.Kvs {
		keyunprefixed := es.unprefix(string(kv.Key), prefix)
		// ignore index keys
		if !strings.HasPrefix(keyunprefixed, INDEX_BASE_KEY) {
			ret = append(ret, keyunprefixed)
		}
	}
	return ret, nil
}

func (es *EtcdStore) Delete(key string, opts ...func(*common.StoreOpts)) error {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional delete not supported yet")
		// TODO - just fix it below
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	es.debugf(2, "Delete(%s)", es.prefix(key))
	_, err := es.getClient().Delete(ctx, es.prefix(key))
	return err
}

func (es *EtcdStore) DeleteAll(prefix string, opts ...func(*common.StoreOpts)) error {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional delete not supported yet")
		// TODO - just fix it below
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	es.debugf(2, "DeleteAll(%s)", es.prefix(prefix))
	_, err := es.getClient().Delete(ctx, es.prefix(prefix), clientv3.WithPrefix())
	return err
}

func (es *EtcdStore) GetInformerFactory() common.InformerFactory {
	return es.informerFactory
}

// Helper function to create or delete index entries (both forward and reverse)
func (es *EtcdStore) updateIndexInTxSliceWithAction(ops []clientv3.Op, collectionbase string, keyptr string, indexes map[string]*common.Index, isDelete bool) (opsout []clientv3.Op) {
	for _, index := range indexes {
		for indexk, indexptr := range index.Ptrs {
			if indexptr == "" {
				indexptr = path.Base(keyptr)
			}
			if index.Base == "" {
				index.Base = collectionbase
			}
			if index.Base == "" || indexptr == "" {
				log.Errorf("updateIndexInTxSliceWithAction(%s,%s) no indexbase - skipping index update - here %s", collectionbase, es.prefix(indexk), log.Loc(log.StackLevel(2)))
				continue
			}

			if isDelete {
				es.debugf(2, "updateIndexInTxSliceWithAction deleting index: %s", es.prefix(index.Base, INDEX_BASE_KEY, index.Name, indexk))
				ops = append(ops, clientv3.OpDelete(es.prefix(index.Base, INDEX_BASE_KEY, index.Name, indexk)))
				es.debugf(2, "updateIndexInTxSliceWithAction deleting reverse index: %s", es.prefix(index.Base, REVERSE_INDEX_KEY, indexptr, index.Name, indexk))
				ops = append(ops, clientv3.OpDelete(es.prefix(index.Base, REVERSE_INDEX_KEY, indexptr, index.Name, indexk)))
			} else {
				es.debugf(2, "updateIndexInTxSliceWithAction updating index: %s -> %s", es.prefix(index.Base, INDEX_BASE_KEY, index.Name, indexk), indexptr)
				ops = append(ops, clientv3.OpPut(es.prefix(index.Base, INDEX_BASE_KEY, index.Name, indexk), indexptr))
				es.debugf(2, "updateIndexInTxSliceWithAction updating reverse index: %s", es.prefix(index.Base, REVERSE_INDEX_KEY, indexptr, index.Name, indexk))
				ops = append(ops, clientv3.OpPut(es.prefix(index.Base, REVERSE_INDEX_KEY, indexptr, index.Name, indexk), ""))
			}
		}
	}
	opsout = ops
	return
}

func (es *EtcdStore) updateIndexInTxSlice(ops []clientv3.Op, collectionbase string, keyptr string, obj common.SerialAdapter) (opsout []clientv3.Op) {
	return es.updateIndexInTxSliceWithAction(ops, collectionbase, keyptr, obj.GetIndexes(), false)
}

func (es *EtcdStore) PutObject(key string, obj common.SerialAdapter, opts ...func(*common.StoreOpts)) error {
	allopts := common.NewStoreOpts(opts...)

	err := obj.Finalize()
	if err != nil {
		return fmt.Errorf("error finalizing object: %v", err)
	}
	data, err := obj.GetSerialData()

	if err != nil {
		return fmt.Errorf("error getting serial data: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel()
	es.debugf(1, "PutObject: %s", es.prefix(key))

	anyindexes := obj.GetIndexes()
	puts := make([]clientv3.Op, 0, len(anyindexes)+1)
	puts = es.updateIndexInTxSlice(puts, obj.GetCollectionBase(), key, obj)
	puts = append(puts, clientv3.OpPut(es.prefix(key), string(data)))
	// if !allopts.AlwaysSetVal {
	// 	// Use a transaction to update the key only if it hasn't been modified
	// 	txnResp, err = es.client.Txn(context.TODO()).
	// 		If(clientv3.Compare(clientv3.Value(es.prefix(key)), "!=", stringed)).
	// 		Then(puts...).
	// 		//			Then(clientv3.OpPut(es.prefix(key), stringed)). //, clientv3.WithLease(lease.ID)
	// 		Commit()
	// 	if err != nil {
	// 		return fmt.Errorf("error committing transaction: %v", err)
	// 	}
	// } else {
	// skip the If() check
	var txnResp *clientv3.TxnResponse
	txnResp, err = es.getClient().Txn(ctx).
		//			Then(clientv3.OpPut(es.prefix(key), stringed)). //, clientv3.WithLease(lease.ID)
		Then(puts...).
		Commit()
	if err != nil {
		return fmt.Errorf("error committing transaction: %v", err)
	} else {
		es.debugf(1, "PutObject(%s) txn succeeded (%d ops)", key, len(puts))
	}
	// }

	if txnResp.Succeeded {
		if allopts.DebugLevel > 1 {
			log.Debugf("Key '%s' was updated", key)
		}
	} else {
		if allopts.DebugLevel > 1 {
			log.Warnf("Key '%s' was modified by another process? Txn failed", key)
			for _, resp := range txnResp.Responses {
				if resp.GetResponseRange() != nil {
					for _, kv := range resp.GetResponseRange().Kvs {
						log.Debugf("Response: %s, Value: %s\n", kv.Key, kv.Value)
					}
				}
			}
		}
		return fmt.Errorf("txn failed - key '%s'", key)
	}

	// _, err = es.client.Put(ctx, es.prefix(key), string(data))
	if err != nil {
		return fmt.Errorf("err PutObject: %v", err)
	}
	return nil
}

func (es *EtcdStore) GetObject(key string, opts ...func(*common.StoreOpts)) (ret interface{}, err error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.DebugLevel > 0 {
		es.txndebugf("GetObject(%s)", allopts, key)
	}
	var data []byte
	es.debugf(1, "GetObject: %s", es.prefix(key))
	data, err = es.Get(key, opts...)
	if err != nil {
		return nil, fmt.Errorf("error getting value: %v", err)
	} else {
		if allopts.DebugLevel > 1 {
			log.Debugf("GetObject(%s) got data len %d", key, len(data))
		}
	}
	if len(data) == 0 {
		return nil, nil
	}
	anyobj := &anypb.Any{}
	err = proto.Unmarshal(data, anyobj)
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from store: %v", err)
	}
	ret, err = anyobj.UnmarshalNew()
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v", err)
	}
	return
}

// GetObjectBytes gets an object from the store, returning the raw bytes - its does nnot unmarshall the object
// the []byte is the raw bytes - this is encoded using "google.golang.org/protobuf/types/known/anypb"
// which allows any type and its type information le to be stored in the object.
// This function is useful for when we simply want to send the object on the wire immediately
// and don't want to unmarshall it.
func (es *EtcdStore) GetObjectBytes(key string, opts ...func(*common.StoreOpts)) (data []byte, err error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.DebugLevel > 0 {
		es.txndebugf("GetObjectBytes(%s)", allopts, key)
	}
	es.debugf(1, "GetObjectBytes: %s", es.prefix(key))
	data, err = es.Get(key, opts...)
	if err != nil {
		return nil, fmt.Errorf("error getting value: %v", err)
	} else {
		if allopts.DebugLevel > 1 {
			log.Debugf("GetObjectBytes(%s) got data len %d", key, len(data))
		}
	}
	if len(data) == 0 {
		return nil, nil
	}
	// anyobj := &anypb.Any{}
	// err = proto.Unmarshal(data, anyobj)
	// if err != nil {
	// 	return nil, fmt.Errorf("error unmarshalling protobuf from store: %v", err)
	// }
	// ret, err = anyobj.UnmarshalNew()
	// if err != nil {
	// 	return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v", err)
	// }
	return
}

// gets any object from the store, returning the objects as a JSON string
// using protojson
func (es *EtcdStore) GetObjectJson(key string, opts ...func(*common.StoreOpts)) (outjson []byte, err error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.DebugLevel > 0 {
		es.txndebugf("GetObjectBytes(%s)", allopts, key)
	}
	es.debugf(1, "GetObjectBytes: %s", es.prefix(key))
	var data []byte
	data, err = es.Get(key, opts...)
	if err != nil {
		return nil, fmt.Errorf("error getting value: %v", err)
	} else {
		if allopts.DebugLevel > 1 {
			log.Debugf("GetObjectBytes(%s) got data len %d", key, len(data))
		}
	}
	if len(data) == 0 {
		return nil, nil
	}
	anyobj := &anypb.Any{}
	err = proto.Unmarshal(data, anyobj)
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from store: %v", err)
	}

	// Convert Any to JSON
	outjson, err = protojson.MarshalOptions{
		Multiline: true, // Pretty print
		Indent:    "  ", // Set to "" for compact output
	}.Marshal(anyobj)

	if err != nil {
		return nil, fmt.Errorf("failed to marshal Any to JSON: %w", err)
	}
	return
}

func (es *EtcdStore) GetObjectByCollectionIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (ret interface{}, err error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return nil, fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	es.debugf(1, "GetObjectByCollectionIndex(%s,%s,%s)", basecollectionkey, indexname, indexkey)
	if len(basecollectionkey) == 0 {
		return nil, fmt.Errorf("no basecollectionkey provided")
	}
	if len(indexname) == 0 {
		return nil, fmt.Errorf("no indexname provided")
	}
	if len(indexkey) == 0 {
		return nil, fmt.Errorf("no index key provided")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := es.getClient().Get(ctx, es.prefix(basecollectionkey, INDEX_BASE_KEY, indexname, indexkey))
	if err != nil {
		return nil, fmt.Errorf("error getting object: %v", err)
	}
	if len(resp.Kvs) == 0 {
		return nil, nil
	}

	var data []byte
	lookkey := resp.Kvs[0].Value
	es.debugf(1, "GetObjectByCollectionIndex() found index key (%s) %s", string(lookkey), es.prefix(basecollectionkey, string(lookkey)))
	data, err = es.Get(es.join(basecollectionkey, string(lookkey)), opts...)
	if err != nil {
		return nil, fmt.Errorf("error getting value: %v", err)
	} else {
		if allopts.DebugLevel > 1 {
			log.Debugf("GetObject(%s) got data len %d", indexkey, len(data))
		}
	}
	if len(data) == 0 {
		es.debugf(1, "GetObjectByCollectionIndex(%s,%s,%s) found index key (%s) but actual val not found", basecollectionkey, indexname, indexkey, lookkey)
		return nil, nil
	}
	anyobj := &anypb.Any{}
	err = proto.Unmarshal(data, anyobj)
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from store: %v", err)
	}
	ret, err = anyobj.UnmarshalNew()
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v", err)
	}
	return
}

func (es *EtcdStore) GetObjectByOtherIndex(basecollectionkey string, indexname string, indexkey string, opts ...func(*common.StoreOpts)) (ret interface{}, err error) {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return nil, fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	es.debugf(1, "GetObjectByOtherIndex(%s,%s,%s)", basecollectionkey, indexname, indexkey)
	if len(basecollectionkey) == 0 {
		return nil, fmt.Errorf("no basecollectionkey provided")
	}
	if len(indexname) == 0 {
		return nil, fmt.Errorf("no indexname provided")
	}
	if len(indexkey) == 0 {
		return nil, fmt.Errorf("no index key provided")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := es.getClient().Get(ctx, es.prefix(basecollectionkey, INDEX_BASE_KEY, indexname, indexkey))
	if err != nil {
		return nil, fmt.Errorf("error getting object: %v", err)
	}
	if len(resp.Kvs) == 0 {
		return nil, nil
	}

	var data []byte
	lookkey := resp.Kvs[0].Value
	es.debugf(1, "GetObjectByOtherIndex() found index key (%s) %s", string(lookkey), es.prefix(string(lookkey)))
	//	data, err = es.Get(es.join(basecollectionkey, string(lookkey)), opts...)
	data, err = es.Get(string(lookkey), opts...)
	if err != nil {
		return nil, fmt.Errorf("error getting value: %v", err)
	} else {
		if allopts.DebugLevel > 1 {
			log.Debugf("GetObject(%s) got data len %d", indexkey, len(data))
		}
	}
	if len(data) == 0 {
		es.debugf(1, "GetObjectByOtherIndex(%s,%s,%s) found index key (%s) but actual val not found", basecollectionkey, indexname, indexkey, lookkey)
		return nil, nil
	}
	anyobj := &anypb.Any{}
	err = proto.Unmarshal(data, anyobj)
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from store: %v", err)
	}
	ret, err = anyobj.UnmarshalNew()
	if err != nil {
		return nil, fmt.Errorf("error unmarshalling protobuf from 'any': %v", err)
	}
	return
}

// MutateValue mutates the value of a key in the store. There is no index support. This is not an Unwrappable and there is
// no dynamic type support. It does provide locking of the key durin mutation.
func (es *EtcdStore) MutateValue(key string, mutator common.MutateKVDataFunc, opts ...func(*common.StoreOpts)) error {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	if allopts.DebugLevel > 0 {
		es.txndebugf("MutateValue(%s)", allopts, es.prefix(key))
	}

	var haveLock bool
	var lock *concurrencyv3.Mutex
	var lockkey string

	ctx, cancel := context.WithTimeout(context.Background(), es.opts.dialTimeout)
	defer cancel()
	// create a sessions to acquire a lock
	es.debugf(2, "creating concurrency session")
	s, err := concurrencyv3.NewSession(es.getClient(), concurrencyv3.WithTTL(int(es.opts.concurrencySessionTimeout.Seconds())), concurrencyv3.WithContext(ctx))
	defer func() {
		if haveLock {
			_ = lock.Unlock(context.Background())
			es.debugf(1, "MutateValue(%s) released lock: %s", key, lockkey)
		}
		if s != nil {
			_ = s.Close()
		}
	}()
	es.debugf(2, "past creating concurrency session")
	if err != nil {
		return fmt.Errorf("error creating concurrency session: %v", err)
	}
	lockkey = es.getLockKey(key)
	lock = concurrencyv3.NewMutex(s, lockkey)

	ctx2, cancel2 := context.WithTimeout(context.Background(), es.opts.lockTimeout)
	defer cancel2()
	// acquire lock (or wait to have it)
	if err := lock.Lock(ctx2); err != nil {
		log.Errorf("error acquiring etcd key (%s) lock:", err)
		return fmt.Errorf("error acquiring etcd key (%s) lock: %v", lockkey, err)
	}
	haveLock = true
	es.txndebugf("MutateValue(%s) acquired lock: %s", allopts, key, lockkey)

	ctx3, cancel3 := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel3()
	// Read the key
	getResp, err := es.getClient().Get(ctx3, es.prefix(key))
	if err != nil {
		return fmt.Errorf("error getting key: %v", err)
	}
	notfound := false
	if len(getResp.Kvs) == 0 {
		notfound = true
		if !allopts.NoErrorKeyNotFound {
			return fmt.Errorf("key not found")
		}
	}
	if len(getResp.Kvs) > 1 {
		log.Warnf("Multiple keys found for '%s'", key)
	}
	// var unwrappable *common.Unwrappable
	// if len(getResp.Kvs) > 0 {
	// 	unwrappable = common.NewUnwrappable(getResp.Kvs[0].Value)
	// } else {
	// 	unwrappable = common.NewUnwrappable(nil)
	// }
	var dodelete bool
	var v []byte
	if len(getResp.Kvs) == 0 {
		v, dodelete, err = mutator(key, nil)
	} else {
		v, dodelete, err = mutator(key, getResp.Kvs[0].Value)
	}
	//	getResp.Kvs[0].Value = v
	if err != nil {
		return fmt.Errorf("error mutating object in callback: %v", err)
	}
	// var stringed string
	// if !dodelete {
	// 	// Serialize the object
	// 	err = unwrappable.Finalize()
	// 	if err != nil {
	// 		return fmt.Errorf("error finalizing object (%s): %v", key, err)
	// 	}
	// 	data, err := unwrappable.GetSerialData()
	// 	if err != nil {
	// 		return fmt.Errorf("error serializing object: %v", err)
	// 	}
	// 	if allopts.DebugLevel > 1 {
	// 		log.Debugf("MutateObject(%s) serialized data len %d", es.prefix(key), len(data))
	// 	}
	// 	stringed = string(data)
	// }

	puts := make([]clientv3.Op, 0, 1)

	// any indexes to update?
	// doindexes := true
	// var pointer string
	// collectionbase := unwrappable.GetCollectionBase()
	// if len(collectionbase) == 0 {
	// 	// attempt to infer the base of the colection from the key path
	// 	var p string
	// 	p, pointer = path.Split(key)
	// 	if len(p) < 1 {
	// 		doindexes = false
	// 		if len(unwrappable.GetIndexes()) > 0 {
	// 			log.Errorf("MutateObject(%s) asked for index update, had no index base, and looks like a root level key - skipping index update - here %s", key, log.Loc(log.StackLevel(2)))
	// 			//			log.Errorf("MutateObject(%s) no indexbase - skipping index update - here %s", es.prefix(key), log.Loc(log.StackLevel(2)))
	// 		}
	// 	} else {
	// 		collectionbase = p
	// 	}
	// }

	// if doindexes {
	// 	for indexname, index := range unwrappable.GetIndexes() {
	// 		relative := false
	// 		if index.Base == "" {
	// 			relative = true
	// 			index.Base = collectionbase
	// 		}
	// 		for indexk, indexptr := range index.Ptrs {
	// 			if indexptr == "" {
	// 				indexptr = pointer
	// 				if !relative {
	// 					indexptr = es.join(collectionbase, indexptr)
	// 				}
	// 			}
	// 			es.debugf(2, "MutateObject updating index: %s %s %s -> %s", index.Base, indexname, indexk, indexptr)
	// 			es.debugf(2, "MutateObject updating index: %s", es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk))
	// 			if dodelete {
	// 				puts = append(puts, clientv3.OpDelete(es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk)))
	// 			} else {
	// 				puts = append(puts, clientv3.OpPut(es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk), indexptr))
	// 			}

	// 		}
	// 	}
	// }
	stringed := string(v)
	var txnResp *clientv3.TxnResponse
	if dodelete {
		puts = append(puts, clientv3.OpDelete(es.prefix(key)))
	} else {
		puts = append(puts, clientv3.OpPut(es.prefix(key), stringed))
	}

	ctx4, cancel4 := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel4()
	if !allopts.AlwaysSetVal && (!allopts.NoErrorKeyNotFound || !notfound) {
		// Use a transaction to update the key only if it hasn't been modified
		txnResp, err = es.getClient().Txn(ctx4).
			If(clientv3.Compare(clientv3.Value(es.prefix(key)), "!=", stringed)).
			Then(puts...).
			//			Then(clientv3.OpPut(es.prefix(key), stringed)). //, clientv3.WithLease(lease.ID)
			Commit()
		if err != nil {
			return fmt.Errorf("error committing transaction: %v", err)
		}
	} else {
		// skip the If() check
		txnResp, err = es.getClient().Txn(ctx4).
			//			Then(clientv3.OpPut(es.prefix(key), stringed)). //, clientv3.WithLease(lease.ID)
			Then(puts...).
			Commit()
		if err != nil {
			return fmt.Errorf("error committing transaction: %v", err)
		}
	}

	if txnResp.Succeeded {
		if allopts.DebugLevel > 1 {
			log.Debugf("Key '%s' was updated", key)
		}
	} else {
		if allopts.DebugLevel > 1 {
			log.Warnf("Key '%s' was modified by another process? Txn failed - details %+v", key, txnResp)
			for _, resp := range txnResp.Responses {
				if resp.GetResponseRange() != nil {
					for _, kv := range resp.GetResponseRange().Kvs {
						log.Debugf("Response: %s, Value: %s\n", kv.Key, kv.Value)
					}
				}
			}
		}
		return fmt.Errorf("txn failed - key '%s'", key)
	}

	return nil
}

func (es *EtcdStore) MutateObject(key string, mutator common.MutateKVFunc, opts ...func(*common.StoreOpts)) error {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	if allopts.DebugLevel > 0 {
		es.txndebugf("MutateObject(%s)", allopts, es.prefix(key))
	}

	var haveLock bool
	var lock *concurrencyv3.Mutex
	var lockkey string

	ctx, cancel := context.WithTimeout(context.Background(), es.opts.dialTimeout)
	defer cancel()
	// create a sessions to acquire a lock
	es.debugf(2, "creating concurrency session")
	s, err := concurrencyv3.NewSession(es.getClient(), concurrencyv3.WithTTL(int(es.opts.concurrencySessionTimeout.Seconds())), concurrencyv3.WithContext(ctx))
	defer func() {
		if haveLock {
			_ = lock.Unlock(context.Background())
			es.debugf(1, "MutateObject(%s) released lock: %s", key, lockkey)
		}
		if s != nil {
			_ = s.Close()
		}
	}()
	es.debugf(2, "past creating concurrency session")
	if err != nil {
		return fmt.Errorf("error creating concurrency session: %v", err)
	}
	lockkey = es.getLockKey(key)
	lock = concurrencyv3.NewMutex(s, lockkey)

	ctx2, cancel2 := context.WithTimeout(context.Background(), es.opts.lockTimeout)
	defer cancel2()
	// acquire lock (or wait to have it)
	if err := lock.Lock(ctx2); err != nil {
		log.Errorf("error acquiring etcd key (%s) lock:", err)
		return fmt.Errorf("error acquiring etcd key (%s) lock: %v", lockkey, err)
	}
	haveLock = true
	es.txndebugf("MutateObject(%s) acquired lock: %s", allopts, key, lockkey)

	ctx3, cancel3 := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel3()
	// Read the key
	getResp, err := es.getClient().Get(ctx3, es.prefix(key))
	if err != nil {
		return fmt.Errorf("error getting key: %v", err)
	}
	notfound := false
	if len(getResp.Kvs) == 0 {
		notfound = true
		if !allopts.NoErrorKeyNotFound {
			return fmt.Errorf("key not found")
		}
	}
	if len(getResp.Kvs) > 1 {
		log.Warnf("Multiple keys found for '%s'", key)
	}
	var unwrappable *common.Unwrappable
	if len(getResp.Kvs) > 0 {
		unwrappable = common.NewUnwrappable(getResp.Kvs[0].Value)
	} else {
		unwrappable = common.NewUnwrappable(nil)
	}
	var dodelete bool
	err, dodelete = mutator(key, unwrappable)
	if err != nil {
		return fmt.Errorf("error mutating object in callback: %v", err)
	}
	var stringed string
	if !dodelete {
		// Serialize the object
		err = unwrappable.Finalize()
		if err != nil {
			return fmt.Errorf("error finalizing object (%s): %v", key, err)
		}
		data, err := unwrappable.GetSerialData()
		if err != nil {
			return fmt.Errorf("error serializing object: %v", err)
		}
		if allopts.DebugLevel > 1 {
			log.Debugf("MutateObject(%s) serialized data len %d", es.prefix(key), len(data))
		}
		stringed = string(data)
	}

	puts := make([]clientv3.Op, 0, len(unwrappable.GetIndexes()))

	// any indexes to update?
	doindexes := true
	var pointer string
	collectionbase := unwrappable.GetCollectionBase()
	if len(collectionbase) == 0 {
		// attempt to infer the base of the colection from the key path
		var p string
		p, pointer = path.Split(key)
		if len(p) < 1 {
			doindexes = false
			if len(unwrappable.GetIndexes()) > 0 {
				log.Errorf("MutateObject(%s) asked for index update, had no index base, and looks like a root level key - skipping index update - here %s", key, log.Loc(log.StackLevel(2)))
				//			log.Errorf("MutateObject(%s) no indexbase - skipping index update - here %s", es.prefix(key), log.Loc(log.StackLevel(2)))
			}
		} else {
			collectionbase = p
		}
	}
	if doindexes {
		for indexname, index := range unwrappable.GetIndexes() {
			relative := false
			if index.Base == "" {
				relative = true
				index.Base = collectionbase
			}
			for indexk, indexptr := range index.Ptrs {
				if indexptr == "" {
					indexptr = pointer
					if !relative {
						indexptr = es.join(collectionbase, indexptr)
					}
				}
				es.debugf(2, "MutateObject updating index: %s %s %s -> %s", index.Base, indexname, indexk, indexptr)
				es.debugf(2, "MutateObject updating index: %s", es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk))
				if dodelete {
					puts = append(puts, clientv3.OpDelete(es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk)))
				} else {
					puts = append(puts, clientv3.OpPut(es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk), indexptr))
				}

			}
		}
	}
	var txnResp *clientv3.TxnResponse
	if dodelete {
		puts = append(puts, clientv3.OpDelete(es.prefix(key)))
	} else {
		puts = append(puts, clientv3.OpPut(es.prefix(key), stringed))
	}

	ctx4, cancel4 := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
	defer cancel4()
	if !allopts.AlwaysSetVal && (!allopts.NoErrorKeyNotFound || !notfound) {
		// Use a transaction to update the key only if it hasn't been modified
		txnResp, err = es.getClient().Txn(ctx4).
			If(clientv3.Compare(clientv3.Value(es.prefix(key)), "!=", stringed)).
			Then(puts...).
			//			Then(clientv3.OpPut(es.prefix(key), stringed)). //, clientv3.WithLease(lease.ID)
			Commit()
		if err != nil {
			return fmt.Errorf("error committing transaction: %v", err)
		}
	} else {
		// skip the If() check
		txnResp, err = es.getClient().Txn(ctx4).
			//			Then(clientv3.OpPut(es.prefix(key), stringed)). //, clientv3.WithLease(lease.ID)
			Then(puts...).
			Commit()
		if err != nil {
			return fmt.Errorf("error committing transaction: %v", err)
		}
	}

	if txnResp.Succeeded {
		if allopts.DebugLevel > 1 {
			log.Debugf("Key '%s' was updated", key)
		}
	} else {
		if allopts.DebugLevel > 1 {
			log.Warnf("Key '%s' was modified by another process? Txn failed - details %+v", key, txnResp)
			for _, resp := range txnResp.Responses {
				if resp.GetResponseRange() != nil {
					for _, kv := range resp.GetResponseRange().Kvs {
						log.Debugf("Response: %s, Value: %s\n", kv.Key, kv.Value)
					}
				}
			}
		}
		return fmt.Errorf("txn failed - key '%s'", key)
	}

	return nil
}

func (es *EtcdStore) MutateObjectFromIndex(basecollection string, indexkey string, indexname string, mutator common.MutateKVFunc, opts ...func(*common.StoreOpts)) error {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	if allopts.DebugLevel > 0 {
		es.debugf(2, "MutateObjectFromIndex(%s)", es.prefix(basecollection, INDEX_BASE_KEY, indexname, indexkey))
	}

	var haveLock bool
	var lock *concurrencyv3.Mutex
	var lockkey string

	// get key from index
	getResp, err := es.getClient().Get(context.TODO(), es.prefix(basecollection, INDEX_BASE_KEY, indexname, indexkey))
	if err != nil {
		return fmt.Errorf("error getting key: %v", err)
	}
	newobj := false
	if len(getResp.Kvs) == 0 {
		if !allopts.NoErrorKeyNotFound {
			return fmt.Errorf("key not found")
		} else {
			es.debugf(1, "newobj: MutateObjectFromIndex(%s,%s,%s) key not found", basecollection, indexkey, indexname)
			newobj = true
		}
	}
	if len(getResp.Kvs) > 1 {
		log.Warnf("Multiple keys found for '%s'", indexkey)
	}
	var basekey string
	var key string
	if !newobj {
		basekey = string(getResp.Kvs[0].Value)
		key = es.join(basecollection, string(getResp.Kvs[0].Value))
	}
	//	basekey := string(getResp.Kvs[0].Value)
	//	key := es.join(basecollection, string(getResp.Kvs[0].Value))

	// create a sessions to acquire a lock
	s, err := concurrencyv3.NewSession(es.getClient(), concurrencyv3.WithTTL(int(es.opts.concurrencySessionTimeout.Seconds())))
	if err != nil {
		return fmt.Errorf("error creating concurrency session: %v", err)
	}
	defer func() {
		if haveLock {
			_ = lock.Unlock(context.Background())
			es.debugf(1, "MutateObjectFromIndex(%s,%s) released lock: %s", indexkey, indexname, lockkey)
		}
		if s != nil {
			_ = s.Close()
		}
	}()
	lockkey = es.getLockKey(key)
	lock = concurrencyv3.NewMutex(s, lockkey)

	ctx, cancel := context.WithTimeout(context.Background(), es.opts.lockTimeout)
	defer cancel()
	// acquire lock (or wait to have it)
	if err := lock.Lock(ctx); err != nil {
		log.Errorf("error acquiring etcd key (%s) lock:", err)
		return fmt.Errorf("error acquiring etcd key (%s) lock: %v", lockkey, err)
	}
	haveLock = true
	es.txndebugf("MutateObjectFromIndex(%s) acquired lock: %s", allopts, key, lockkey)

	// Read the key
	getResp, err = es.getClient().Get(context.TODO(), es.prefix(key))
	if err != nil {
		return fmt.Errorf("error getting key: %v", err)
	}
	if len(getResp.Kvs) == 0 && !allopts.NoErrorKeyNotFound {
		return fmt.Errorf("key not found")
	}
	if len(getResp.Kvs) > 1 {
		log.Warnf("Multiple keys found for '%s'", key)
	}
	var unwrappable *common.Unwrappable
	if len(getResp.Kvs) > 0 {
		unwrappable = common.NewUnwrappable(getResp.Kvs[0].Value)
	} else {
		unwrappable = common.NewUnwrappable(nil)
	}
	var dodelete bool
	err, dodelete = mutator(key, unwrappable)
	if err != nil {
		return fmt.Errorf("error mutating object in callback: %v", err)
	}
	var stringed string
	if !dodelete {
		// Serialize the object
		err = unwrappable.Finalize()
		if err != nil {
			return fmt.Errorf("error finalizing object (%s): %v", key, err)
		}
		if len(key) == 0 {
			if len(unwrappable.GetCollectionKey()) == 0 {
				log.Errorf("MutateObjectFromIndex(%s,%s,%s) this was a new object, but no collection key was provided", basecollection, indexkey, indexname)
				return fmt.Errorf("this was a new object, but no collection key was provided")
			}
			key = es.join(basecollection, unwrappable.GetCollectionKey())
		}
		data, err := unwrappable.GetSerialData()
		if err != nil {
			return fmt.Errorf("error serializing object: %v", err)
		}
		if allopts.DebugLevel > 1 {
			log.Debugf("MutateObject(%s) serialized data len %d", es.prefix(key), len(data))
		}
		stringed = string(data)
		if len(stringed) == 0 {
			log.Warnf("MutateObject(%s) serialized data is empty", es.prefix(key))
		} else {
			es.debugf(2, "MutateObject(%s) serialized data len %d", es.prefix(key), len(data))
		}
	}

	puts := make([]clientv3.Op, 0, len(unwrappable.GetIndexes())+1)

	// Handle indexes
	if dodelete && !newobj {
		// When deleting, use reverse index to efficiently find all indexes to delete
		reverseIndexPath := es.prefix(basecollection, REVERSE_INDEX_KEY, basekey)
		ctx2, cancel2 := context.WithTimeout(context.Background(), es.opts.transactionTimeout)
		defer cancel2()

		es.debugf(2, "MutateObjectFromIndex: querying reverse index: %s", reverseIndexPath)
		resp, err := es.getClient().Get(ctx2, reverseIndexPath, clientv3.WithPrefix())
		if err == nil {
			for _, kv := range resp.Kvs {
				reverseKey := string(kv.Key)
				// Extract indexname and indexkey from reverse index path
				// Format: <base>/.rev/<object-uuid>/<indexname>/<index-key>
				suffix := strings.TrimPrefix(reverseKey, reverseIndexPath+"/")
				parts := strings.SplitN(suffix, "/", 2)
				if len(parts) == 2 {
					indexname := parts[0]
					indexkey := parts[1]
					// Delete both forward and reverse index entries
					forwardIndexKey := es.prefix(basecollection, INDEX_BASE_KEY, indexname, indexkey)
					es.debugf(2, "MutateObjectFromIndex deleting forward index: %s", forwardIndexKey)
					puts = append(puts, clientv3.OpDelete(forwardIndexKey))
					es.debugf(2, "MutateObjectFromIndex deleting reverse index: %s", reverseKey)
					puts = append(puts, clientv3.OpDelete(reverseKey))
				}
			}
		}
	} else if !dodelete {
		// When not deleting, use normal index creation logic
		doindexes := true
		var pointer string
		collectionbase := basecollection
		if len(collectionbase) == 0 {
			// attempt to infer the base of the colection from the key path
			var p string
			p, pointer = path.Split(key)
			if len(p) < 1 {
				doindexes = false
				if len(unwrappable.GetIndexes()) > 0 {
					log.Errorf("MutateObject(%s) asked for index update, had no index base, and looks like a root level key - skipping index update - here %s", key, log.Loc(log.StackLevel(2)))
				}
			} else {
				collectionbase = p
			}
		}
		if pointer == "" {
			pointer = basekey
		}
		if doindexes {
			puts = es.updateIndexInTxSliceWithAction(puts, collectionbase, pointer, unwrappable.GetIndexes(), false)
		}
	}

	var txnResp *clientv3.TxnResponse
	// update the data key itself
	if dodelete {
		puts = append(puts, clientv3.OpDelete(es.prefix(key)))
	} else {
		puts = append(puts, clientv3.OpPut(es.prefix(key), stringed))
	}
	//	puts = append(puts, clientv3.OpPut(es.prefix(key), stringed))

	if !allopts.AlwaysSetVal && !newobj && !dodelete {
		// Use a transaction to update the key only if it hasn't been modified
		txnResp, err = es.getClient().Txn(context.TODO()).
			If(clientv3.Compare(clientv3.Value(es.prefix(key)), "!=", stringed)).
			Then(puts...).
			//			Then(clientv3.OpPut(es.prefix(key), stringed)). //, clientv3.WithLease(lease.ID)
			Commit()
		if err != nil {
			return fmt.Errorf("error committing transaction: %v", err)
		}
	} else {
		es.debugf(2, "MutateObjectFromIndex(%s,%s,%s) skipping If() check", basecollection, indexkey, indexname)
		// skip the If() check
		txnResp, err = es.getClient().Txn(context.TODO()).
			//			Then(clientv3.OpPut(es.prefix(key), stringed)). //, clientv3.WithLease(lease.ID)
			Then(puts...).
			Commit()
		if err != nil {
			return fmt.Errorf("error committing transaction: %v", err)
		}
	}

	if txnResp.Succeeded {
		if allopts.DebugLevel > 1 {
			log.Debugf("Key '%s' was updated", key)
		}
		// if new object, then also update the index that we used in making this call
		if newobj {
			// Create forward index
			_, err := es.getClient().Put(context.TODO(), es.prefix(basecollection, INDEX_BASE_KEY, indexname, indexkey), unwrappable.GetCollectionKey())
			es.debugf(2, "MutateObjectFromIndex(%s,%s,%s) updated index %s = key %s", basecollection, indexkey, indexname, es.prefix(basecollection, INDEX_BASE_KEY, indexname, indexkey), unwrappable.GetCollectionKey())
			if err != nil {
				return fmt.Errorf("error updating new object key in collection index (%s): %v", es.prefix(basecollection, INDEX_BASE_KEY, indexname, indexkey), err)
			}

			// Create reverse index for new object
			reverseIndexKey := es.prefix(basecollection, REVERSE_INDEX_KEY, unwrappable.GetCollectionKey(), indexname, indexkey)
			_, err = es.getClient().Put(context.TODO(), reverseIndexKey, "")
			es.debugf(2, "MutateObjectFromIndex(%s,%s,%s) updated reverse index: %s", basecollection, indexkey, indexname, reverseIndexKey)
			if err != nil {
				return fmt.Errorf("error updating reverse index for new object (%s): %v", reverseIndexKey, err)
			}
		}
	} else {
		if allopts.DebugLevel > 1 {
			log.Warnf("Key '%s' was modified by another process? Txn failed", key)
			for _, resp := range txnResp.Responses {
				if resp.GetResponseRange() != nil {
					for _, kv := range resp.GetResponseRange().Kvs {
						log.Debugf("Response: %s, Value: %s\n", kv.Key, kv.Value)
					}
				}
			}
		}
		return fmt.Errorf("txn failed - key '%s'", key)
	}

	return nil
}

type mutateaction struct {
	key       string
	lock      *concurrencyv3.Mutex
	data      []byte
	indexbase string
	//	indexupdates map[string]map[string]string
	mutator common.MutateKVFunc
}

func (es *EtcdStore) MutateObjects(opts ...func(*common.StoreOpts)) error {
	allopts := common.NewStoreOpts(opts...)
	if allopts.IfCondition != nil {
		return fmt.Errorf("conditional get not supported yet")
		// TODO - just fix it below
	}
	// at least one Mutator must be provided
	if len(allopts.MutatorList) < 1 {
		return fmt.Errorf("no mutators provided")
	}

	var mutateactions []*mutateaction
	// var lockkey string

	// create a sessions to acquire a lock
	s, err := concurrencyv3.NewSession(es.getClient(), concurrencyv3.WithTTL(int(es.opts.concurrencySessionTimeout.Seconds())))
	if err != nil {
		return fmt.Errorf("error creating concurrency session: %v", err)
	}
	defer func() {
		for _, l := range mutateactions {
			_ = l.lock.Unlock(context.Background())
		}
		if s != nil {
			_ = s.Close()
		}
	}()

	// make a lock immediately one every object we plan to modify together
	for _, mutator := range allopts.MutatorList {
		key := es.getLockKey(mutator.Key)
		lock := concurrencyv3.NewMutex(s, key)
		ctx, cancel := context.WithTimeout(context.Background(), es.opts.lockTimeout)
		defer cancel()

		// acquire lock (or wait to have it)
		if err := lock.Lock(ctx); err != nil {
			log.Errorf("error acquiring etcd key (%s) lock: %v", key, err)
			return fmt.Errorf("error acquiring etcd key (%s) lock: %v", key, err)
		}
		mutateactions = append(mutateactions, &mutateaction{key: mutator.Key, lock: lock, mutator: mutator.Mutate})
	}

	// Start a new transaction set
	puts := make([]clientv3.Op, 0, len(mutateactions))

	// read each key and call mutator
	for _, m := range mutateactions {
		// Read the key
		getResp, err := es.getClient().Get(context.TODO(), es.prefix(m.key))
		if err != nil {
			return fmt.Errorf("error getting key: %v", err)
		}
		var unwrappable *common.Unwrappable
		if len(getResp.Kvs) == 0 {
			if !allopts.NoErrorKeyNotFound {
				return fmt.Errorf("key not found")
			} else {
				unwrappable = common.NewUnwrappable(nil)
			}
		}
		if len(getResp.Kvs) > 1 {
			log.Warnf("Multiple keys found for '%s'", m.key)
		}
		if unwrappable == nil {
			unwrappable = common.NewUnwrappable(getResp.Kvs[0].Value)
		}
		var dodelete bool
		err, dodelete = m.mutator(m.key, unwrappable)
		if err != nil {
			return fmt.Errorf("error mutating object in callback: %v", err)
		}
		if !dodelete {
			// Serialize the object
			err = unwrappable.Finalize()
			if err != nil {
				return fmt.Errorf("error finalizing object (%s): %v", m.key, err)
			}
			data, err := unwrappable.GetSerialData()
			if err != nil {
				return fmt.Errorf("error serializing object: %v", err)
			}
			m.data = data

			puts = append(puts, clientv3.OpPut(es.prefix(m.key), string(m.data)))
		} else {
			puts = append(puts, clientv3.OpDelete(es.prefix(m.key)))
		}
		//any indexes to update?
		// m.indexbase = unwrappable.GetCollectionBase()

		doindexes := true
		var pointer string
		m.indexbase = unwrappable.GetCollectionBase()
		if len(m.indexbase) == 0 {
			// attempt to infer the base of the colection from the key path
			var p string
			p, pointer = path.Split(m.key)
			if len(p) < 1 {
				doindexes = false
				if len(unwrappable.GetIndexes()) > 0 {
					log.Errorf("MutateObjects(%s) asked for index update, had no index base, and looks like a root level key - skipping index update - here %s",
						m.key, log.Loc(log.StackLevel(2)))
					//			log.Errorf("MutateObject(%s) no indexbase - skipping index update - here %s", es.prefix(key), log.Loc(log.StackLevel(2)))
				}
			} else {
				m.indexbase = p
			}
		}
		if doindexes {
			for indexname, index := range unwrappable.GetIndexes() {
				relative := false
				if index.Base == "" {
					relative = true
					index.Base = m.indexbase
				}
				for indexk, indexptr := range index.Ptrs {
					es.debugf(2, "MutateObject updating index: %s %s %s -> %s", index.Base, indexname, indexk, m.key)
					es.debugf(2, "MutateObject updating index: %s", es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk))
					if indexptr == "" {
						indexptr = pointer
						if !relative {
							indexptr = es.join(m.indexbase, indexptr)
						}
					}
					if dodelete {
						puts = append(puts, clientv3.OpDelete(es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk)))
					} else {
						puts = append(puts, clientv3.OpPut(es.prefix(index.Base, INDEX_BASE_KEY, indexname, indexk), indexptr))
					}
				}
			}
		}
	}

	// ok, at this point all mutations are done, now we can update the keys
	// we will update the KV pairs in one transaction so its all or nothing on the update

	var txn clientv3.Txn
	txn = es.getClient().Txn(context.TODO())
	if allopts.IfCondition != nil {
		txn = txn.If(clientv3.Compare(clientv3.Value(allopts.IfCondition.Key), allopts.IfCondition.Operation, allopts.IfCondition.Val))
	}
	txn = txn.Then(puts...)

	// Commit the transaction
	txnResp, err := txn.Commit()
	if err != nil {
		log.Errorf("Error committing transaction: %v", err)
		err = fmt.Errorf("error committing transaction: %v", err)
		return err
	}

	// Check if the transaction was successful
	if !txnResp.Succeeded {
		return fmt.Errorf("transaction failed")
	}
	return nil

}
