// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package leader

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	loglib "github.com/myriplane/log"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/client/v3/concurrency"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("LEADER", "Myriplace Leader Election")
}

// LeaderElectionConfig holds the configuration for leader election
type LeaderElectionConfig struct {
	Client      *clientv3.Client
	ElectionKey string
	//PodName          string
	// most example implementations use the pod name as the identity
	// we will just use a random string for simplicity
	OnStartedLeading func(ctx context.Context)
	OnStoppedLeading func()
	OnNewLeader      func(identity string)
}

// LeaderElector handles the leader election process
type LeaderElector struct {
	config   LeaderElectionConfig
	session  *concurrency.Session
	election *concurrency.Election
	// randomStr is used to identify this instance in the election
	identity   string
	cancelFunc context.CancelFunc
	stopNow    *atomic.Bool
}

const (
	LEASE_TTL = 10
)

// NewLeaderElector creates a new LeaderElector
func NewLeaderElector(config LeaderElectionConfig) (*LeaderElector, error) {
	// Create a lease with a TTL of 10 seconds
	lease, err := config.Client.Grant(context.TODO(), LEASE_TTL)
	if err != nil {
		log.Errorf("Error creating lease: %v", err)
		return nil, fmt.Errorf("error creating etcd lease: %v", err)
	}

	session, err := concurrency.NewSession(config.Client, concurrency.WithTTL(30), concurrency.WithLease(lease.ID))
	if err != nil {
		return nil, fmt.Errorf("error creating etcd session: %v", err)
	}

	election := concurrency.NewElection(session, config.ElectionKey)

	return &LeaderElector{
		config:   config,
		session:  session,
		election: election,
		identity: uuid.NewString(),
		stopNow:  &atomic.Bool{},
	}, nil
}

// Run starts the leader election process
func (le *LeaderElector) Run() {
	var ctx context.Context
	ctx, le.cancelFunc = context.WithCancel(context.Background())
	go le.watchLeader(ctx)

	for {
		if le.stopNow.Load() {
			return
		}
		// Campaign to become the leader
		// should block
		log.Debugf("Campaigning for leadership.")
		if err := le.election.Campaign(ctx, le.identity); err != nil {
			log.Errorf("Error campaigning for leadership: %v", err)
			time.Sleep(1 * time.Second) // Retry after a short delay
			continue
		}
		log.Debugf("Campaign successful.")

		// We are now the leader
		le.config.OnStartedLeading(ctx)

		// Wait until the session is closed or context is canceled
		select {
		case <-le.session.Done():
			log.Debugf("Session Done()")
			le.config.OnStoppedLeading()
			// Attempt to re-establish the session and rejoin the election
			session, err := concurrency.NewSession(le.config.Client)
			if err != nil {
				log.Errorf("Error re-establishing etcd session: %v", err)
				// TODO back off
				continue
			}
			le.session = session
			le.election = concurrency.NewElection(session, le.config.ElectionKey)
		case <-ctx.Done():
			log.Debugf("Context Done(): %v", ctx.Err())
			le.config.OnStoppedLeading()
			return
		}
	}
}

func (le *LeaderElector) Stop() {
	le.stopNow.Store(true)
	le.cancelFunc()
}

func (le *LeaderElector) Resign() {
	_ = le.election.Resign(context.Background())
}

func (le *LeaderElector) ResignAndStop() {
	le.Stop()
	le.Resign()
}

// watchLeader watches for changes in leadership
func (le *LeaderElector) watchLeader(ctx context.Context) {
	for {
		log.Debugf("top of election loop.")
		resp, err := le.election.Leader(ctx)
		if err != nil {
			if ctx.Err() != nil {
				log.Errorf("Context canceled: %v", ctx.Err())
				return // Context canceled, exit the goroutine
			}
			log.Warnf("Error getting leader: %v", err)
			time.Sleep(1 * time.Second)
			continue
		}

		leader := string(resp.Kvs[0].Value)
		if leader != le.identity {
			le.config.OnNewLeader(leader)
		}

		// Wait for changes in leadership
		// this seems to just run continuously:
		// case <-le.election.Observe(ctx):
		// 	log.Debugf("Observed election change.")
		<-ctx.Done()
		log.Debugf("Context Done(): %v", ctx.Err())
		return // Context canceled, exit the goroutinelog
	}
}

// package main

// import (
// 	"context"
// 	"fmt"
// 	"log"
// 	"os"
// 	"time"

// 	clientv3 "go.etcd.io/etcd/client/v3"
// 	"go.etcd.io/etcd/client/v3/concurrency"
// )

// func main() {
// 	// Create an etcd client
// 	cli, err := clientv3.New(clientv3.Config{
// 		Endpoints:   []string{"localhost:2379"},
// 		DialTimeout: 5 * time.Second,
// 	})
// 	if err != nil {
// 		log.Fatalf("Error creating etcd client: %v", err)
// 	}
// 	defer cli.Close()

// 	// Create a new session for leader election with the lease
// 	session, err := concurrency.NewSession(cli, concurrency.WithLease(lease.ID))
// 	if err != nil {
// 		log.Fatalf("Error creating etcd session: %v", err)
// 	}
// 	defer session.Close()

// 	// Create a new election instance
// 	election := concurrency.NewElection(session, "/example-election")

// 	// Campaign to become the leader
// 	ctx := context.TODO()
// 	if err := election.Campaign(ctx, os.Getenv("POD_NAME")); err != nil {
// 		log.Fatalf("Error campaigning for leadership: %v", err)
// 	}

// 	// We are now the leader
// 	fmt.Println("I am the leader")

// 	// Keep the leadership until the context is canceled or the lease expires
// 	select {
// 	case <-session.Done():
// 		fmt.Println("Leadership lost")
// 		return
// 	case <-time.After(9 * time.Second): // Simulate some work for 9 seconds
// 		fmt.Println("Renewing lease")
// 		if _, err := cli.KeepAliveOnce(context.TODO(), lease.ID); err != nil {
// 			log.Fatalf("Error renewing lease: %v", err)
// 		}
// 		fmt.Println("Lease renewed")
// 	}

// 	// Continue to hold leadership
// 	select {
// 	case <-session.Done():
// 		fmt.Println("Leadership lost")
// 		return
// 	}
// }
