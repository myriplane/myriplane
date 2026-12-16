// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// TestLogger is a simple logger implementation for testing
type TestLogger struct{}

func (l *TestLogger) Debugf(format string, args ...interface{}) {
	fmt.Printf("DEBUG: "+format, args...)
}
func (l *TestLogger) Infof(format string, args ...interface{}) {
	fmt.Printf("INFO: "+format, args...)
}
func (l *TestLogger) Errorf(format string, args ...interface{}) {
	fmt.Printf("ERROR: "+format, args...)
}

func TestPeriodicService(t *testing.T) {
	// Counter to track number of executions
	var counter int32

	// Create a task that increments the counter
	task := func() error {
		atomic.AddInt32(&counter, 1)
		return nil
	}

	// Create a new service that runs every 100ms
	service := NewPeriodicService("test-service", 100*time.Millisecond, &TestLogger{}, task)

	// Create a context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 550*time.Millisecond)
	defer cancel()

	// Start the service
	if err := service.Start(ctx); err != nil {
		t.Fatalf("Failed to start service: %v", err)
	}

	// Wait for context to timeout
	<-ctx.Done()

	// Stop the service
	if err := service.Stop(); err != nil {
		t.Fatalf("Failed to stop service: %v", err)
	}

	// Check that the task ran approximately 5-6 times (initial run + 5 ticks)
	// We use a range because timing can be slightly imprecise
	count := atomic.LoadInt32(&counter)
	if count < 5 || count > 7 {
		t.Errorf("Expected 5-7 executions, got %d", count)
	}
}

func TestPeriodicServiceDoubleStart(t *testing.T) {
	service := NewPeriodicService("test-service", time.Second, &TestLogger{}, func() error { return nil })

	ctx := context.Background()

	// First start should succeed
	if err := service.Start(ctx); err != nil {
		t.Fatalf("First start failed: %v", err)
	}

	// Second start should fail
	if err := service.Start(ctx); err == nil {
		t.Error("Expected error on second start, got nil")
	}

	// Cleanup
	if err := service.Stop(); err != nil {
		t.Fatalf("Failed to stop service: %v", err)
	}
}

func TestPeriodicServiceDoubleStop(t *testing.T) {
	service := NewPeriodicService("test-service", time.Second, &TestLogger{}, func() error { return nil })

	ctx := context.Background()

	// Start the service
	if err := service.Start(ctx); err != nil {
		t.Fatalf("Failed to start service: %v", err)
	}

	// First stop should succeed
	if err := service.Stop(); err != nil {
		t.Fatalf("First stop failed: %v", err)
	}

	// Second stop should fail
	if err := service.Stop(); err == nil {
		t.Error("Expected error on second stop, got nil")
	}
}

func TestPeriodicServiceTrigger(t *testing.T) {
	var counter int32
	executionTime := 100 * time.Millisecond

	// Create a task that takes some time to complete
	task := func() error {
		atomic.AddInt32(&counter, 1)
		time.Sleep(executionTime)
		return nil
	}

	// Create a service with a long interval to ensure triggers control execution
	service := NewPeriodicService("test-service", 1*time.Hour, &TestLogger{}, task)

	ctx := context.Background()
	if err := service.Start(ctx); err != nil {
		t.Fatalf("Failed to start service: %v", err)
	}

	// Wait for initial execution to complete
	time.Sleep(executionTime * 2)

	// Try to trigger while not executing
	if err := service.Trigger(); err != nil {
		t.Errorf("Failed to trigger service: %v", err)
	}

	// Try to trigger immediately again (should be rejected as task is pending)
	if err := service.Trigger(); err == nil {
		t.Error("Expected error when triggering while task is pending")
	}

	// Wait for second execution to complete
	time.Sleep(executionTime * 2)

	// Check execution count (should be 2: initial + 1 successful trigger)
	count := atomic.LoadInt32(&counter)
	if count != 2 {
		t.Errorf("Expected 2 executions, got %d", count)
	}

	// Cleanup
	if err := service.Stop(); err != nil {
		t.Fatalf("Failed to stop service: %v", err)
	}
}

func TestPeriodicServiceTriggerNotRunning(t *testing.T) {
	service := NewPeriodicService("test-service", time.Second, &TestLogger{}, func() error { return nil })

	// Try to trigger before starting
	if err := service.Trigger(); err == nil {
		t.Error("Expected error when triggering non-running service")
	}
}

func TestPeriodicServiceIsExecuting(t *testing.T) {
	executionStarted := make(chan struct{})
	executionDone := make(chan struct{})

	// Create a task that signals when it starts and finishes
	task := func() error {
		close(executionStarted)
		time.Sleep(100 * time.Millisecond)
		close(executionDone)
		return nil
	}

	service := NewPeriodicService("test-service", time.Hour, &TestLogger{}, task)

	ctx := context.Background()
	if err := service.Start(ctx); err != nil {
		t.Fatalf("Failed to start service: %v", err)
	}

	// Wait for execution to start
	<-executionStarted

	// Check executing status during task execution
	if !service.IsExecuting() {
		t.Error("Expected IsExecuting to return true during task execution")
	}

	// Wait for execution to complete
	<-executionDone

	// Give a small buffer for state to update
	time.Sleep(10 * time.Millisecond)

	// Check executing status after task completion
	if service.IsExecuting() {
		t.Error("Expected IsExecuting to return false after task completion")
	}

	// Cleanup
	if err := service.Stop(); err != nil {
		t.Fatalf("Failed to stop service: %v", err)
	}
}
