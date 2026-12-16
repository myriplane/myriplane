// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package app

// App houses the main logic for Myriplane
// this is started with the 'run' command

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/myriplane/cmd/myriplane/tokens"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	tunables "github.com/myriplane/pkg/apitunables/v1"
	"github.com/myriplane/pkg/concurrency/leader"
	"github.com/myriplane/pkg/store/common"
	etcdv3 "go.etcd.io/etcd/client/v3"
)

type OnLeadingCB func(context.Context)
type OnStoppedLeadingCB func()
type OnNewOtherLeaderCB func(string)

type App struct {
	Version             string
	BuildTime           string
	Config              *config.Config
	storagedrv          common.Storage
	log                 *log.Sublogger
	leaderElector       *leader.LeaderElector
	onLeadingCBs        []OnLeadingCB
	onStoppedLeadingCBs []OnStoppedLeadingCB
	onNewOtherLeaderCBs []OnNewOtherLeaderCB
	cbMutex             *sync.Mutex
	events              chan Event
	eventLoopTicker     *time.Ticker
	tokenRefreshTicker  *time.Ticker
	amILeader           *atomic.Bool
	jwtFactory          *tokens.JWTFactory
}

const (
	LEADER_CHANGE_EVENT = 1
	NOT_LEADING_EVENT   = 2
	I_AM_LEADER_EVENT   = 3
	SHUTDOWN_EVENT      = 0xFFFF

	HEARTBEAT_INTERVAL_DEFAULT = 5 * time.Second

	TOKEN_REFRESH_INTERVAL_DEFAULT = 12 * time.Hour
)

type Event struct {
	Code int
}

var app *App

var _version string
var _buildTime string

func SetVersion(version string) {
	_version = version
}

func SetBuildTime(buildTime string) {
	_buildTime = buildTime
}

func InitBuildInfo(version, buildTime string) {
	app = &App{
		Version:   version,
		BuildTime: buildTime,
	}
}

func InitApp(config *config.Config) *App {
	app = &App{
		Version:             _version,
		BuildTime:           _buildTime,
		Config:              config,
		cbMutex:             &sync.Mutex{},
		onLeadingCBs:        make([]OnLeadingCB, 0),
		onStoppedLeadingCBs: make([]OnStoppedLeadingCB, 0),
		onNewOtherLeaderCBs: make([]OnNewOtherLeaderCB, 0),
		events:              make(chan Event, 5),
		amILeader:           &atomic.Bool{},
	}
	app.log = log.GetSubLogger("app")
	return app
}

func GetApp() *App {
	return app
}

func (a *App) SetJwtFactory(f *tokens.JWTFactory) {
	a.jwtFactory = f
}

func (a *App) GetJwtFactory() *tokens.JWTFactory {
	return a.jwtFactory
}

func (a *App) UpdateStorage(storage common.Storage) {
	a.storagedrv = storage
}

func (a *App) UpdateLastStartKeyOrFail(retries int, sleeptime time.Duration) (err error) {
	for i := 0; i < retries; i++ {
		if i > 0 {
			log.Infof("Retrying to update last start key (wait %s)", sleeptime)
			time.Sleep(sleeptime)
			log.Infof("Retrying to update last start key...")
		}
		err2 := a.storagedrv.MutateObject(a.GetMyriLastStartKey(), func(key string, obj *common.Unwrappable) (err error, dodel bool) {
			var laststart *apiobjects.LastStart
			var ok bool
			err = obj.Unwrap()
			if err != nil {
				log.Warnf("Error unwrapping last start key: %v", err)
				return
			}
			laststart, ok = obj.Obj().(*apiobjects.LastStart)
			if !ok {
				log.Warnf("Error casting last start key: %v", err)
				//				return
			}
			if laststart == nil {
				laststart = &apiobjects.LastStart{}
				// never started
				log.Infof("Myriplane first run (or new DB)")
			} else {
				laststarttime := time.Unix(0, laststart.Last)
				log.Infof("Myriplane last start was %s ago", time.Since(laststarttime))
			}
			now := time.Now().UnixNano()
			laststart.Last = now
			if err := obj.Rewrap(apiobjects.SerWrapLastStart(laststart)); err != nil {
				log.Warnf("Error rewrapping last start object: %v", err)
			}
			return
		}, common.OptionOrCreate())
		if err2 != nil {
			log.Warnf("Error updating last start key: %v", err)
			err = fmt.Errorf("error updating last start key: %v", err)
		} else {
			break
		}
	}
	if err != nil {
		log.Errorf("Error updating last start key: %v", err)
	}
	return
}

func (a *App) eventLoop() {
	// start the leader election
	a.AddCBNewLeader(func(identity string) {
		a.events <- Event{Code: LEADER_CHANGE_EVENT}
	})
	a.AddCBStoppedLeading(func() {
		a.amILeader.Store(false)
		a.events <- Event{Code: NOT_LEADING_EVENT}
	})
	a.AddCBStartedLeading(func(ctx context.Context) {
		a.amILeader.Store(true)
		a.events <- Event{Code: I_AM_LEADER_EVENT}
		if err := InitCoreObjects(a.storagedrv); err != nil {
			a.log.Errorf("Error initializing core objects: %v", err)
		}
		a.jwtFactory.RotateKeys()
	})

	var count int

	for {
		select {
		case <-a.eventLoopTicker.C:
			count++
			leader := a.amILeader.Load()
			a.log.Debugf("heartbeat %d (leader %t)", count, leader)
			if count%10 == 0 {
				if a.amILeader.Load() {
					a.jwtFactory.RotateKeys()
				} else {
					if err := a.jwtFactory.LoadAllKeys(); err != nil {
						a.log.Errorf("Error loading all keys: %v", err)
					}
				}
			}
		case <-a.tokenRefreshTicker.C:
			a.log.Debugf("token refresh")

		case event := <-a.events:
			switch event.Code {
			case LEADER_CHANGE_EVENT:
				a.log.Debugf("leader change event")
			case SHUTDOWN_EVENT:
				a.log.Debugf("shutdown event")
				return
			}
		}
	}
}

func (a *App) Run() error {
	heartbeatinterval := tunables.HeartbeatInterval() //time.ParseDuration(a.Config.Tune.HeartbeatInterval)
	if heartbeatinterval < time.Second {
		heartbeatinterval = HEARTBEAT_INTERVAL_DEFAULT
	}
	tokenrefreshinterval := tunables.TokenRefreshInterval() //time.ParseDuration(a.Config.Tune.TokenRefreshInterval)
	if tokenrefreshinterval < time.Second {
		tokenrefreshinterval = TOKEN_REFRESH_INTERVAL_DEFAULT
	}
	if a.jwtFactory == nil {
		panic("app: token factory not started")
	}
	if err := a.jwtFactory.LoadAllKeys(); err != nil {
		a.log.Errorf("Error loading all keys: %v", err)
	}
	a.eventLoopTicker = time.NewTicker(heartbeatinterval)
	a.tokenRefreshTicker = time.NewTicker(tokenrefreshinterval)
	go a.eventLoop()
	// start time for heartbeat
	err := a.DetermineLeader()
	if err != nil {
		a.log.Errorf("Error determining leader: %v", err)
	}

	return nil
}

func (a *App) Stop() error {
	a.leaderElector.ResignAndStop()
	return nil
}

func (a *App) Reload() error {
	a.leaderElector.Resign()
	return nil
}

// This will update the root password if the hash is different
// // than what is currently stored
// func (a *App) UpdateRootHashIfChange(hash string) (err error) {
// 	val, err := a.storagedrv.Get(ROOTHASH_KEY)
// 	if err != nil {
// 		// if the key doesn't exist, we'll just set it
// 		// check if key is just not there
// 		log.Errorf("Error accessing storage to check / update root key: %v", err)
// 		err = fmt.Errorf("error accessing storage to check / update root key: %v", err)
// 		return
// 	}
// 	if val != nil {
// 		if string(val) == hash {
// 			return
// 		}
// 	}
// 	err = a.storagedrv.Put(ROOTHASH_KEY, []byte(hash))
// 	if err != nil {
// 		log.Errorf("Error updating root key: %v", err)
// 		err = fmt.Errorf("error updating root key: %v", err)
// 	} else {
// 		log.Infof("Updated root user hash.")
// 	}
// 	return
// }

func (a *App) DetermineLeader() (err error) {
	// leader election
	// if we're the leader, we'll start the token factory
	// if we're not the leader, we'll stop the token factory

	tlsconfig, err2 := a.Config.GetEtcdConfig().GetTLSConfig()
	if err2 != nil {
		log.Errorf("Error getting TLS config: %v", err)
		err = fmt.Errorf("error getting TLS config: %v", err)
		return
	}

	// Connect to etcd
	cli, err := etcdv3.New(etcdv3.Config{
		Endpoints:   a.Config.GetEtcdConfig().GetEndpoints(),
		DialTimeout: 5 * time.Second,
		TLS:         tlsconfig,
	})
	if err != nil {
		log.Errorf("failed to connect to etcd: %v", err)
		err = fmt.Errorf("failed to connect to etcd: %v", err)
		return
	}
	defer func() {
		if closeErr := cli.Close(); closeErr != nil {
			log.Errorf("failed to close etcd client: %v", closeErr)
		}
	}()

	// Define the leader election configuration
	config := leader.LeaderElectionConfig{
		Client:      cli,
		ElectionKey: a.GetLeaderElectionKey(),
		//		PodName:     os.Getenv("POD_NAME"),
		OnStartedLeading: func(ctx context.Context) {
			a.log.Debugf("I am the leader")
			a.cbMutex.Lock()
			for _, cb := range a.onLeadingCBs {
				go cb(ctx)
			}
			a.cbMutex.Unlock()
		},
		OnStoppedLeading: func() {
			a.log.Debugf("I am no longer the leader")
			a.cbMutex.Lock()
			for _, cb := range a.onStoppedLeadingCBs {
				go cb()
			}
			a.cbMutex.Unlock()
		},
		OnNewLeader: func(identity string) {
			a.log.Debugf("New leader elected: %s\n", identity)
			a.cbMutex.Lock()
			for _, cb := range a.onNewOtherLeaderCBs {
				go cb(identity)
			}
			a.cbMutex.Unlock()
		},
	}

	// Create a new leader elector
	a.leaderElector, err = leader.NewLeaderElector(config)
	if err != nil {
		a.log.Errorf("Error creating leader elector: %v", err)
		err = fmt.Errorf("error creating leader elector: %v", err)
		return
	}

	// Run the leader election process
	a.leaderElector.Run()
	return nil
}

// Add a callback for when this instance of the app is now the leader
func (a *App) AddCBStartedLeading(cb func(context.Context)) {
	a.cbMutex.Lock()
	a.onLeadingCBs = append(a.onLeadingCBs, cb)
	a.cbMutex.Unlock()
}

// Add a callback for when this instance of the app is no longer the leader
func (a *App) AddCBStoppedLeading(cb func()) {
	a.cbMutex.Lock()
	a.onStoppedLeadingCBs = append(a.onStoppedLeadingCBs, cb)
	a.cbMutex.Unlock()
}

// Add a callback for when a new leader is elected
// the leader is not necessarily this instance of the app
func (a *App) AddCBNewLeader(cb func(string)) {
	a.cbMutex.Lock()
	a.onNewOtherLeaderCBs = append(a.onNewOtherLeaderCBs, cb)
	a.cbMutex.Unlock()
}
