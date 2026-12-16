// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/alphadose/haxmap"
	"github.com/myriplane/log"
)

type Shutdownable interface {
	ShutdownNow()
	Shutdown()
}

// TODO - need a way to track all Shutdownable objects and call their ShutdownNow() method
// on app shutdown

type RunOnceFunc func() error

type RunOnceMaxInterval struct {
	mutex     *sync.Mutex
	nextmutex *sync.Mutex
	Interval  time.Duration
	LastRun   time.Time
	runf      RunOnceFunc
	runnext   RunOnceFunc
}

func NewRunOnceMaxInterval(interval time.Duration) (r *RunOnceMaxInterval) {
	r = &RunOnceMaxInterval{
		mutex:     &sync.Mutex{},
		nextmutex: &sync.Mutex{},
		Interval:  interval,
	}
	return
}

func (r *RunOnceMaxInterval) runit() {
	defer r.mutex.Unlock()
	// if r.LastRun.IsZero() || time.Since(r.LastRun) > r.Interval {
	r.LastRun = time.Now()
	err := r.runf()
	if err != nil {
		log.Errorf("RunOnceMaxInterval: error running function: %s", err.Error())
	}
	// }
}

// Always returns immediately.
// It attempts to run the function in a new go routine, but if it is already running, it skips it
// or if it has been run within the interval, it skips it. If it skips running it, it will run the
// function once (and only once) after the interval has passed.
func (r *RunOnceMaxInterval) Run(f func() error) (err error) {
	ok := r.mutex.TryLock()
	if !ok {
		//		log.Debugf("skipping run (mutex)")
		r.nextmutex.Lock()
		if r.runnext == nil {
			//			log.Debugf("flagging for future run")
			r.runnext = f
		}
		r.nextmutex.Unlock()
		// flag for a run
		// clearly we are still running the func
		return
	}

	if r.LastRun.IsZero() || time.Since(r.LastRun) > r.Interval {
		//		log.Debugf("starting go run now")
		r.runf = f
		go r.runit()
	} else {
		//		log.Debugf("skipping run (interval)")
		r.mutex.Unlock()
		r.nextmutex.Lock()
		defer r.nextmutex.Unlock()
		if r.runnext == nil {
			//			log.Debugf("flagging for future run")
			r.runnext = f
			go func() {
				time.Sleep(r.Interval + 5)
				r.nextmutex.Lock()
				r.runf = r.runnext
				r.runnext = nil
				r.nextmutex.Unlock()
				r.mutex.Lock()
				//				log.Debugf("starting go run next")
				go r.runit()
			}()
		}
	}
	return
}

const (
	shutdownDeferredRunnerNow    = 1
	shutdownDeferredRunnerAtZero = 0
)

// type runslot struct {
// 	f    RunOnceFunc
// 	cancelFunc context.CancelFunc
// 	onCancel func()
// }

type RunOnceFuncWithId func(id string) error
type RunOnceFuncOnComplete func(id string, err error)

type DeferedOp struct {
	id      string
	f       RunOnceFuncWithId
	onerror RunOnceFuncOnComplete
}

type DeferredRunner struct {
	name        string
	queue       chan *DeferedOp
	shutdown    chan int
	onExit      func()
	shutdownNow *atomic.Bool
	// nextmutex *sync.Mutex
	// Interval  time.Duration
	// LastRun   time.Time
	// runf      RunOnceFunc
	// runnext   RunOnceFunc
}

func NewDeferredRunner(name string, queuesize int) (r *DeferredRunner) {
	r = &DeferredRunner{
		queue:       make(chan *DeferedOp, queuesize),
		shutdown:    make(chan int, 1),
		name:        name,
		shutdownNow: &atomic.Bool{},
	}
	return
}

// Always returns immediately.
// It queues the function to be run in a separate go routine.
func (r *DeferredRunner) Run(id string, f RunOnceFuncWithId, onerror RunOnceFuncOnComplete) {
	r.queue <- &DeferedOp{
		id:      id,
		f:       f,
		onerror: onerror,
	}
}

func (r *DeferredRunner) runner() {
	defer func() {
		if r.onExit != nil {
			r.onExit()
		}
	}()
	var requestShutdown bool
	for {
		log.Tracef("DeferredRunner %s: top of runner loop\n", r.name)
		if len(r.queue) < 1 && requestShutdown {
			return
		}
		select {
		case shutdown := <-r.shutdown:
			log.Tracef("DeferredRunner %s: shutdown signal received\n", r.name)
			if shutdown == shutdownDeferredRunnerNow {
				return
			} else {
				requestShutdown = true
			}
		case f := <-r.queue:
			// why is this shutdownNow thing needed?
			// despite many examples showing that channels will work for this type use case
			// it seems that the channel implementation does not always _devlier_ the message
			// to the channel immediately. This makes the 'shutdown' channel seem "slow"
			// The atomic bool set is immediate.
			done := r.shutdownNow.Load()
			if done {
				return
			}
			log.Tracef("DeferredRunner %s: running function\n", r.name)
			err := f.f(f.id)
			if err != nil {
				log.Errorf("DeferredRunner %s: error running function: %s", r.name, err.Error())
				f.onerror(f.id, err)
			} else {
				f.onerror(f.id, nil)
			}
		}
	}
}

func (r *DeferredRunner) Start() {
	go r.runner()
}

func (r *DeferredRunner) ShutdownNow(onexit func()) {
	r.onExit = onexit
	r.shutdownNow.Store(true)
	r.shutdown <- shutdownDeferredRunnerNow
}

func (r *DeferredRunner) Shutdown(onexit func()) {
	r.onExit = onexit
	r.shutdown <- shutdownDeferredRunnerAtZero
}

// RunOnceSingleton is a singleton that runs a function once and only once for any "unique" identifier
// passed to it.
// A way to do something that might be in a func init() but after more startup
// has occurred.
type RunOnceSingleton struct {
	Run        func(p any) error
	uniqueRuns *haxmap.Map[string, struct{}]
}

func (r *RunOnceSingleton) Verify(unique string, param any, errmsg string) (err error) {
	if r.uniqueRuns == nil {
		r.uniqueRuns = haxmap.New[string, struct{}]()
	}
	_, ok := r.uniqueRuns.Get(unique)
	if !ok && r.Run != nil {
		err = r.Run(param)
		if err != nil {
			log.Errorf("RunOnceSingleton: %s: %s", errmsg, err.Error())
		}
		r.uniqueRuns.Set(unique, struct{}{})
	}
	return
}
