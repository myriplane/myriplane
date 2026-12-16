// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Log interface {
	Debugf(format string, args ...interface{})
	Infof(format string, args ...interface{})
	Errorf(format string, args ...interface{})
}

// PeriodicService represents a service that runs a task periodically
type PeriodicService struct {
	// interval between task executions
	interval time.Duration
	// the task to execute
	task func() error
	// channel to signal stop
	stopCh chan struct{}
	// channel to trigger manual execution
	triggerCh chan struct{}
	// wait group for graceful shutdown
	wg sync.WaitGroup
	// service state
	running bool
	// mutex to protect state changes
	mu sync.Mutex
	// name of the service for logging
	name string
	// indicates if task is currently executing
	executing bool
	// mutex to protect executing state
	executingMu sync.Mutex
	// indicates if a trigger is pending
	triggerPending bool
	// log
	log Log
}

// NewPeriodicService creates a new periodic service
func NewPeriodicService(name string, interval time.Duration, log Log, task func() error) *PeriodicService {
	return &PeriodicService{
		name:      name,
		interval:  interval,
		task:      task,
		stopCh:    make(chan struct{}),
		triggerCh: make(chan struct{}, 1), // Buffer of 1 to prevent blocking
		log:       log,
	}
}

// executeTask runs the task if it's not already running
func (s *PeriodicService) executeTask() error {
	s.executingMu.Lock()
	if s.executing {
		s.executingMu.Unlock()
		return nil // Skip if already executing
	}
	s.executing = true
	s.triggerPending = false
	s.executingMu.Unlock()

	defer func() {
		s.executingMu.Lock()
		s.executing = false
		s.executingMu.Unlock()
	}()

	return s.task()
}

// Start begins the periodic service
func (s *PeriodicService) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return fmt.Errorf("service %s is already running", s.name)
	}
	s.running = true
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.log.Debugf("Periodic service interval %s: %s", s.name, s.interval)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()

		// Run the task immediately on start
		s.log.Debugf("Immediate task execution for service %s", s.name)
		if err := s.executeTask(); err != nil {
			s.log.Errorf("Error executing task for service %s: %v\n", s.name, err)
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-s.stopCh:
				return
			case <-s.triggerCh:
				if err := s.executeTask(); err != nil {
					s.log.Errorf("Error executing triggered task for service %s: %v\n", s.name, err)
				}
			case <-ticker.C:
				if err := s.executeTask(); err != nil {
					s.log.Errorf("Error executing periodic task for service %s: %v\n", s.name, err)
				}
			}
		}
	}()

	return nil
}

// Stop gracefully stops the periodic service
func (s *PeriodicService) Stop() error {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return fmt.Errorf("service %s is not running", s.name)
	}
	s.running = false
	s.mu.Unlock()

	close(s.stopCh)
	s.wg.Wait()
	return nil
}

// IsRunning returns whether the service is currently running
func (s *PeriodicService) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// IsExecuting returns whether the task is currently executing
func (s *PeriodicService) IsExecuting() bool {
	s.executingMu.Lock()
	defer s.executingMu.Unlock()
	return s.executing
}

// Trigger manually triggers the task to run
// Returns error if service is not running
// If task is already executing or a trigger is pending, returns an error
func (s *PeriodicService) Trigger() error {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return fmt.Errorf("service %s is not running", s.name)
	}
	s.mu.Unlock()

	s.executingMu.Lock()
	if s.executing || s.triggerPending {
		s.executingMu.Unlock()
		return fmt.Errorf("service %s task is already executing or pending", s.name)
	}
	s.triggerPending = true
	s.executingMu.Unlock()

	select {
	case s.triggerCh <- struct{}{}:
		return nil
	default:
		s.executingMu.Lock()
		s.triggerPending = false
		s.executingMu.Unlock()
		return fmt.Errorf("service %s trigger channel is full", s.name)
	}
}
