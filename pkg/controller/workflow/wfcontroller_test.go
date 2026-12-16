// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package workflow

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/store/common"
	"github.com/myriplane/pkg/store/etcd"
	"github.com/stretchr/testify/assert"
)

// Mocked types for apiobjects and common packages, since we are focusing on testing the logic.

type WorkflowRunStatus int

// func (s WorkflowRunStatus) String() string {
// 	return [...]string{"STARTING", "WAITING", "RUNNING", "COMPLETED", "FAILED"}[s]
// }

// InMemoryStorage simulates a storage layer that always works.

type InMemoryStorage struct {
	data sync.Map
}

func (s *InMemoryStorage) PutObject(key string, obj interface{}) error {
	s.data.Store(key, obj)
	return nil
}

func (s *InMemoryStorage) GetObject(key string) (interface{}, error) {
	if val, ok := s.data.Load(key); ok {
		return val, nil
	}
	return nil, fmt.Errorf("key not found: %s", key)
}

func (s *InMemoryStorage) GetObjects(prefix string) (map[string]interface{}, error) {
	result := make(map[string]interface{})
	s.data.Range(func(key, value interface{}) bool {
		k := key.(string)
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			result[k] = value
		}
		return true
	})
	return result, nil
}

func setupTestStorage(t *testing.T) common.Storage {
	storage, err := etcd.MakeTestEtcdSessionStore(etcd.OptionTestEtcdConfigFolder("../../../" + etcd.ETCD_DEV_ETC_TEST))
	if err != nil {
		t.Errorf("Error creating etcd store: %v", err)
	}
	return storage
}

// Now, we will write the test cases.

func TestSetupController(t *testing.T) {
	storage := setupTestStorage(t)

	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}
	if globalController == nil {
		t.Fatalf("globalController is nil after SetupController")
	}
}

func TestRegisterWorkflow(t *testing.T) {
	storage := setupTestStorage(t)

	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()

	// Register a new workflow
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		data.Step++
		return nil, false
	}, nil)
	if err != nil {
		t.Errorf("RegisterWorkflow failed: %v", err)
	}

	// Try to register the same workflow again
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		return nil, false
	}, nil)
	if err == nil {
		t.Errorf("Expected error when registering duplicate workflow, got nil")
	}
}

func TestAddNewWorkflowRun(t *testing.T) {
	storage := setupTestStorage(t)

	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()

	// First, register a workflow
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		data.Step++
		return nil, false
	}, nil)
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	// Now, add a new workflow run
	wfr := &apiobjects.WorkflowRun{
		Uuid:     "uuid-1",
		Workflow: "test_workflow",
		StepperDat: &apiobjects.StepperData{
			Step:      0,
			FinalStep: 5,
		},
	}

	err = c.AddNewWorkflowRun(wfr)
	if err != nil {
		t.Errorf("AddNewWorkflowRun failed: %v", err)
	}

	// Verify that the workflow run is stored with status STARTING
	storedObj, err := storage.GetObject("workflow_runs/uuid-1")
	if err != nil {
		t.Errorf("Failed to get stored workflow run: %v", err)
	}

	storedWfr, ok := storedObj.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object is not of type *WorkflowRun")
	}

	if storedWfr.Status != apiobjects.WorkflowRunStatus_STARTING {
		t.Errorf("Expected status STARTING, got %v", storedWfr.Status)
	}
}

func TestReconcileAndWalkWFRun_Success(t *testing.T) {
	storage := setupTestStorage(t)

	// Delete any previous test data
	_ = storage.DeleteAll("workflow_runs")

	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()

	gotcalled := false

	// Register a workflow
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		assert.Equal(t, int32(0), data.Step)
		data.Step++
		gotcalled = true
		return nil, false
	}, nil)
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	// Add a new workflow run
	wfr := &apiobjects.WorkflowRun{
		Uuid:     "uuid-1",
		Workflow: "test_workflow",
		Status:   apiobjects.WorkflowRunStatus_STARTING,
		StepperDat: &apiobjects.StepperData{
			Step:      0,
			FinalStep: 3,
		},
	}

	wfrwrap := apiobjects.SerWrapWFR(wfr)

	_ = storage.PutObject("workflow_runs/uuid-1", wfrwrap)

	// Simulate the controller worker processing the request
	err = c.reconcileAndWalkWFRun(1, &CtlRequest{
		Type:    RECONCILE_RUN,
		RunUuid: "uuid-1",
	})
	if err != nil {
		t.Errorf("reconcileAndWalkWFRun failed: %v", err)
	}

	// Verify that the workflow run has advanced
	storedObj, err := storage.GetObject("workflow_runs/uuid-1")
	if err != nil {
		t.Errorf("Failed to get stored workflow run: %v", err)
	}

	storedWfr, ok := storedObj.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object is not of type *WorkflowRun")
	}

	assert.True(t, gotcalled)
	assert.Equal(t, storedWfr.Status, apiobjects.WorkflowRunStatus_WAITING)

	assert.Equal(t, int32(1), storedWfr.StepperDat.Step)
}

func TestWorkflowRun_Completion(t *testing.T) {
	storage := setupTestStorage(t)

	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()

	finalfunccalled := false

	// Register a workflow that completes after a certain number of steps
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		data.Step++
		return nil, false
	}, func(data *apiobjects.StepperData, resp *apireq.ApiResponse, err error) {
		finalfunccalled = true
	})
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	// Add a new workflow run
	wfr := &apiobjects.WorkflowRun{
		Uuid:     "uuid-1",
		Workflow: "test_workflow",
		Status:   apiobjects.WorkflowRunStatus_STARTING,
		StepperDat: &apiobjects.StepperData{
			Step:      0,
			FinalStep: 3,
		},
	}
	wfrwrap := apiobjects.SerWrapWFR(wfr)
	_ = storage.PutObject("workflow_runs/uuid-1", wfrwrap)

	// Simulate the controller worker processing the request multiple times to complete the workflow
	for i := 0; i < 4; i++ {
		err = c.reconcileAndWalkWFRun(1, &CtlRequest{
			Type:    RECONCILE_RUN,
			RunUuid: "uuid-1",
		})
		if err != nil {
			t.Errorf("reconcileAndWalkWFRun failed at iteration %d: %v", i, err)
			break
		}
	}

	// Verify that the workflow run is completed
	storedObj, err := storage.GetObject("workflow_runs/uuid-1")
	if err != nil {
		t.Errorf("Failed to get stored workflow run: %v", err)
	}

	storedWfr, ok := storedObj.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object is not of type *WorkflowRun")
	}

	if storedWfr.Status != apiobjects.WorkflowRunStatus_COMPLETED {
		t.Errorf("Expected status COMPLETED, got %v", storedWfr.Status)
	}

	if storedWfr.StepperDat.Step != storedWfr.StepperDat.FinalStep {
		t.Errorf("Expected step to be %d, got %d", storedWfr.StepperDat.FinalStep, storedWfr.StepperDat.Step)
	}

	assert.True(t, finalfunccalled)
}

func TestWorkflowRun_CompletionViaCtlReq(t *testing.T) {
	loglib.SetLevel(loglib.DebugLevel)
	storage := setupTestStorage(t)
	// Initialize the API queue required by SubmitForRun (ignore if already initialized)
	func() {
		defer func() { _ = recover() }()
		apireq.InitAPIQueue("/testapireqqueue", 10, storage)
	}()
	_ = storage.DeleteAll("workflow_runs/")

	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()
	c.Start(1)
	finalfunccalled := false

	var wg sync.WaitGroup
	specialsauce := "itsasecret"
	tokenid := "token123"

	wg.Add(1)
	// Register a workflow that completes after a certain number of steps
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		data.Step = 3
		return nil, false
	}, func(data *apiobjects.StepperData, resp *apireq.ApiResponse, err error) {
		finalfunccalled = true
		wg.Done()
	})
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}
	Q := apireq.GetAPIQueue()
	resp, _ := Q.NewApiRequest(func(uuid string) (string, error) {
		return specialsauce + uuid, nil
	}, tokenid)
	uuid := resp.GetUuid()
	id, err := c.SubmitForRun("test_workflow", 3, resp, nil)
	if err != nil {
		t.Fatalf("SubmitForRun failed: %v", err)
		return
	}

	wg.Wait()

	// Verify that the workflow run is completed
	storedObj, err := storage.GetObject("workflow_runs/" + id)
	if err != nil {
		t.Errorf("Failed to get stored workflow run: %v", err)
	}

	storedWfr, ok := storedObj.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object is not of type *WorkflowRun")
	}

	if storedWfr.Status != apiobjects.WorkflowRunStatus_COMPLETED {
		t.Errorf("Expected status COMPLETED, got %v", storedWfr.Status)
	}

	if storedWfr.StepperDat.Step != storedWfr.StepperDat.FinalStep {
		t.Errorf("Expected step to be %d, got %d", storedWfr.StepperDat.FinalStep, storedWfr.StepperDat.Step)
	}

	assert.True(t, finalfunccalled)

	resp, err = Q.GetResponse(uuid)
	if err != nil {
		t.Errorf("Failed to get response: %v", err)
	}
	assert.Equal(t, resp.GetStatus().Data, specialsauce+uuid)
}

func TestWorkflowRun_CompletionViaCtlReqMany(t *testing.T) {
	loglib.SetLevel(loglib.DebugLevel)
	storage := setupTestStorage(t)
	func() {
		defer func() { _ = recover() }()
		apireq.InitAPIQueue("/testapireqqueue", 10, storage)
	}()
	_ = storage.DeleteAll("workflow_runs/")
	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()
	c.Start(10)
	finalfunccalled := false

	var wg sync.WaitGroup
	specialsauce := "itsasecret"
	tokenid := "token123"
	// Register a workflow that completes after a certain number of steps
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		t.Logf("Step: %d", data.Step)
		data.Step++
		return nil, false
	}, func(data *apiobjects.StepperData, resp *apireq.ApiResponse, err error) {
		finalfunccalled = true
		wg.Done()
	})
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	NUM := 100

	var allids []string
	var alldeferredrespids []string
	Q := apireq.GetAPIQueue()

	for i := 0; i < NUM; i++ {
		wg.Add(1)

		resp, _ := Q.NewApiRequest(func(uuid string) (string, error) {
			return specialsauce + uuid, nil
		}, tokenid)
		uuid := resp.GetUuid()
		alldeferredrespids = append(alldeferredrespids, uuid)
		id, err := c.SubmitForRun("test_workflow", 3, resp, nil)
		allids = append(allids, id)
		if err != nil {
			t.Fatalf("SubmitForRun failed: %v", err)
			return
		}
	}
	wg.Wait()

	for n, id := range allids {
		wfr, err := c.GetWorkflowRun(context.TODO(), id)
		if err != nil {
			t.Errorf("GetWorkflowRun failed: %v", err)
		}
		if wfr.Status != apiobjects.WorkflowRunStatus_COMPLETED {
			t.Errorf("Expected status COMPLETED, got %v", wfr.Status)
		}
		if wfr.StepperDat.Step != wfr.StepperDat.FinalStep {
			t.Errorf("Expected step to be %d, got %d", wfr.StepperDat.FinalStep, wfr.StepperDat.Step)
		}
		resp, err := Q.GetResponse(alldeferredrespids[n])
		if err != nil {
			t.Errorf("GetResponse failed: %v", err)
		}
		assert.Equal(t, resp.GetStatus().Data, specialsauce+alldeferredrespids[n])
		assert.Equal(t, resp.GetStatus().Status, apireq.SUCCESS)
	}
	assert.True(t, finalfunccalled)

}

func TestWorkflowRun_CompletionViaCtlReqWithRetry(t *testing.T) {
	loglib.SetLevel(loglib.DebugLevel)
	storage := setupTestStorage(t)
	_ = storage.DeleteAll("workflow_runs/")
	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()
	c.Start(10)
	finalfunccalled := false

	var wg sync.WaitGroup

	// Register a workflow that completes after a certain number of steps
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		t.Logf("Step: %d", data.Step)
		data.Step++
		if data.Step == 3 {
			return fmt.Errorf("Test error"), true
		}
		return nil, false
	}, func(data *apiobjects.StepperData, resp *apireq.ApiResponse, err error) {
		finalfunccalled = true
		wg.Done()
	})
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	NUM := 1

	var allids []string

	for i := 0; i < NUM; i++ {
		wg.Add(1)
		id, err := c.SubmitForRun("test_workflow", 3, nil, nil)
		allids = append(allids, id)
		if err != nil {
			t.Fatalf("SubmitForRun failed: %v", err)
			return
		}
	}
	wg.Wait()

	for _, id := range allids {
		wfr, err := c.GetWorkflowRun(context.TODO(), id)
		if err != nil {
			t.Errorf("GetWorkflowRun failed: %v", err)
		}
		if wfr.Status != apiobjects.WorkflowRunStatus_COMPLETED {
			t.Errorf("Expected status COMPLETED, got %v", wfr.Status)
		}
		if wfr.StepperDat.Step != wfr.StepperDat.FinalStep {
			t.Errorf("Expected step to be %d, got %d", wfr.StepperDat.FinalStep, wfr.StepperDat.Step)
		}
	}
	assert.True(t, finalfunccalled)

}
func TestWorkflowRun_FailureViaCtlReq(t *testing.T) {
	loglib.SetLevel(loglib.DebugLevel)
	storage := setupTestStorage(t)
	// Initialize the API queue required by SubmitForRun (ignore if already initialized)
	func() {
		defer func() { _ = recover() }()
		apireq.InitAPIQueue("/testapireqqueue", 10, storage)
	}()
	_ = storage.DeleteAll("workflow_runs/")

	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()
	c.Start(10)
	finalfunccalled := false
	var finalfuncerr error

	var wg sync.WaitGroup

	// Register a workflow that fails at step 2 with retry=false (should fail immediately)
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		t.Logf("Step: %d", data.Step)
		data.Step++
		if data.Step == 2 {
			return fmt.Errorf("Test error - no retry"), false
		}
		return nil, false
	}, func(data *apiobjects.StepperData, resp *apireq.ApiResponse, err error) {
		finalfunccalled = true
		finalfuncerr = err
		wg.Done()
	})
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	wg.Add(1)
	id, err := c.SubmitForRun("test_workflow", 3, nil, nil)
	if err != nil {
		t.Fatalf("SubmitForRun failed: %v", err)
		return
	}

	wg.Wait()

	// Verify that the workflow run is marked as FAILED
	wfr, err := c.GetWorkflowRun(context.TODO(), id)
	if err != nil {
		t.Errorf("GetWorkflowRun failed: %v", err)
	}

	if wfr.Status != apiobjects.WorkflowRunStatus_FAILED {
		t.Errorf("Expected status FAILED, got %v", wfr.Status)
	}

	assert.True(t, finalfunccalled)
	assert.NotNil(t, finalfuncerr)
}

func TestWorkflowRun_Failure(t *testing.T) {
	storage := setupTestStorage(t)
	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()

	var finalfunccalled bool
	var finalfuncerr error
	// Register a workflow that fails at a certain step
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		if data.Step == 1 {
			return errors.New("simulated error"), false
		}
		data.Step++
		return nil, false
	}, func(data *apiobjects.StepperData, resp *apireq.ApiResponse, err error) {
		finalfunccalled = true
		finalfuncerr = err
	})
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	// Add a new workflow run
	wfr := &apiobjects.WorkflowRun{
		Uuid:     "uuid-1",
		Workflow: "test_workflow",
		Status:   apiobjects.WorkflowRunStatus_STARTING,
		StepperDat: &apiobjects.StepperData{
			Step:      0,
			FinalStep: 3,
		},
	}
	wfrwrap := apiobjects.SerWrapWFR(wfr)
	_ = storage.PutObject("workflow_runs/uuid-1", wfrwrap)

	// Simulate the controller worker processing the request
	err = c.reconcileAndWalkWFRun(1, &CtlRequest{
		Type:    RECONCILE_RUN,
		RunUuid: "uuid-1",
	})
	if err != nil {
		t.Errorf("reconcileAndWalkWFRun failed: %v", err)
	}

	// Process again to reach the failing step
	err = c.reconcileAndWalkWFRun(1, &CtlRequest{
		Type:    RECONCILE_RUN,
		RunUuid: "uuid-1",
	})
	if err == nil {
		t.Errorf("Expected error at failing step, got nil")
	}

	// Verify that the workflow run is marked as FAILED
	storedObj, err := storage.GetObject("workflow_runs/uuid-1")
	if err != nil {
		t.Errorf("Failed to get stored workflow run: %v", err)
	}

	storedWfr, ok := storedObj.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object is not of type *WorkflowRun")
	}

	if storedWfr.Status != apiobjects.WorkflowRunStatus_FAILED {
		t.Errorf("Expected status FAILED, got %v", storedWfr.Status)
	}
	assert.True(t, finalfunccalled)
	assert.NotNil(t, finalfuncerr)

}

func TestWorkflowRun_MaxRetries(t *testing.T) {
	storage := setupTestStorage(t)

	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()

	var finalfunccalled bool
	var finalfuncerr error
	// Register a workflow that always fails with retry
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		return errors.New("simulated error"), true
	}, func(data *apiobjects.StepperData, resp *apireq.ApiResponse, err error) {
		finalfunccalled = true
		finalfuncerr = err
	})
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	// Add a new workflow run
	wfr := &apiobjects.WorkflowRun{
		Uuid:     "uuid-1",
		Workflow: "test_workflow",
		Status:   apiobjects.WorkflowRunStatus_STARTING,
		StepperDat: &apiobjects.StepperData{
			Step:      0,
			FinalStep: 3,
		},
	}
	wfrwrap := apiobjects.SerWrapWFR(wfr)
	_ = storage.PutObject("workflow_runs/uuid-1", wfrwrap)

	// Simulate the controller worker processing the request multiple times
	for i := 0; i <= GLOBAL_MAX_RETRY_STEP+1; i++ {
		err = c.reconcileAndWalkWFRun(1, &CtlRequest{
			Type:    RECONCILE_RUN,
			RunUuid: "uuid-1",
		})
		if err == nil {
			// Expected error after retries
			continue
		}
	}

	// Verify that the workflow run is marked as FAILED after exceeding max retries
	storedObj, err := storage.GetObject("workflow_runs/uuid-1")
	if err != nil {
		t.Errorf("Failed to get stored workflow run: %v", err)
	}

	storedWfr, ok := storedObj.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object is not of type *WorkflowRun")
	}

	if storedWfr.Status != apiobjects.WorkflowRunStatus_FAILED {
		t.Errorf("Expected status FAILED after max retries, got %v", storedWfr.Status)
	}

	if storedWfr.StepRetryCount != GLOBAL_MAX_RETRY_STEP+1 {
		t.Errorf("Expected StepRetryCount to be %d, got %d", GLOBAL_MAX_RETRY_STEP+1, storedWfr.StepRetryCount)
	}

	assert.True(t, finalfunccalled)
	assert.NotNil(t, finalfuncerr)
}

func TestControllerWorker(t *testing.T) {
	storage := setupTestStorage(t)
	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()

	// Register a workflow
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		data.Step++
		return nil, false
	}, nil)
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	// Add a new workflow run
	wfr := &apiobjects.WorkflowRun{
		Uuid:     "uuid-1",
		Workflow: "test_workflow",
		StepperDat: &apiobjects.StepperData{
			Step:      0,
			FinalStep: 2,
		},
	}
	err = c.AddNewWorkflowRun(wfr)
	if err != nil {
		t.Errorf("AddNewWorkflowRun failed: %v", err)
	}

	// Start the controller worker in a separate goroutine
	done := make(chan bool)
	go func() {
		c.worker(1)
		done <- true
	}()

	// Enqueue a request to process the workflow run
	c.queue <- &CtlRequest{
		Type:    RECONCILE_RUN,
		RunUuid: "uuid-1",
	}

	// Allow some time for the worker to process
	time.Sleep(100 * time.Millisecond)

	// Stop the worker
	close(c.stopCh)
	<-done // Wait for the worker to finish

	// Verify that the workflow run is processed
	storedObj, err := storage.GetObject("workflow_runs/uuid-1")
	if err != nil {
		t.Errorf("Failed to get stored workflow run: %v", err)
	}

	storedWfr, ok := storedObj.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object is not of type *WorkflowRun")
	}

	if storedWfr.Status != apiobjects.WorkflowRunStatus_RUNNING && storedWfr.Status != apiobjects.WorkflowRunStatus_COMPLETED {
		t.Errorf("Expected status RUNNING or COMPLETED, got %v", storedWfr.Status)
	}
}

func TestReconcileAllRuns(t *testing.T) {
	storage := setupTestStorage(t)
	err := SetupController(storage, "workflow_runs", 0)
	if err != nil {
		t.Fatalf("SetupController failed: %v", err)
	}

	c := Ctl()

	// Register a workflow
	err = c.RegisterWorkflow("test_workflow", func(data *apiobjects.StepperData, resp *apireq.ApiResponse) (error, bool) {
		data.Step++
		return nil, false
	}, nil)
	if err != nil {
		t.Fatalf("RegisterWorkflow failed: %v", err)
	}

	// Add multiple workflow runs with different statuses
	wfr1 := &apiobjects.WorkflowRun{
		Uuid:     "uuid-1",
		Workflow: "test_workflow",
		Status:   apiobjects.WorkflowRunStatus_WAITING,
		StepperDat: &apiobjects.StepperData{
			Step:      0,
			FinalStep: 2,
		},
	}
	wfr2 := &apiobjects.WorkflowRun{
		Uuid:     "uuid-2",
		Workflow: "test_workflow",
		Status:   apiobjects.WorkflowRunStatus_STARTING,
		StepperDat: &apiobjects.StepperData{
			Step:      0,
			FinalStep: 2,
		},
	}
	wfr3 := &apiobjects.WorkflowRun{
		Uuid:     "uuid-3",
		Workflow: "test_workflow",
		Status:   apiobjects.WorkflowRunStatus_COMPLETED,
		StepperDat: &apiobjects.StepperData{
			Step:      2,
			FinalStep: 2,
		},
	}
	wfrwrap1 := apiobjects.SerWrapWFR(wfr1)
	wfrwrap2 := apiobjects.SerWrapWFR(wfr2)
	wfrwrap3 := apiobjects.SerWrapWFR(wfr3)
	_ = storage.PutObject("workflow_runs/uuid-1", wfrwrap1)
	_ = storage.PutObject("workflow_runs/uuid-2", wfrwrap2)
	_ = storage.PutObject("workflow_runs/uuid-3", wfrwrap3)

	// Start the controller worker in a separate goroutine
	done := make(chan bool)
	go func() {
		c.worker(1)
		done <- true
	}()

	// Enqueue a request to reconcile all runs
	c.queue <- &CtlRequest{
		Type: RECONCILE_ALL_RUNS,
	}

	// Allow some time for the worker to process
	time.Sleep(200 * time.Millisecond)

	// Stop the worker
	close(c.stopCh)
	<-done // Wait for the worker to finish

	// Verify that the waiting and starting runs have been processed
	storedObj1, err := storage.GetObject("workflow_runs/uuid-1")
	if err != nil {
		t.Errorf("Failed to get stored workflow run uuid-1: %v", err)
	}
	storedWfr1, ok := storedObj1.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object uuid-1 is not of type *WorkflowRun")
	}

	if storedWfr1.Status != apiobjects.WorkflowRunStatus_RUNNING && storedWfr1.Status != apiobjects.WorkflowRunStatus_COMPLETED {
		t.Errorf("Expected status RUNNING or COMPLETED for uuid-1, got %v", storedWfr1.Status)
	}

	storedObj2, err := storage.GetObject("workflow_runs/uuid-2")
	if err != nil {
		t.Errorf("Failed to get stored workflow run uuid-2: %v", err)
	}
	storedWfr2, ok := storedObj2.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object uuid-2 is not of type *WorkflowRun")
	}

	if storedWfr2.Status != apiobjects.WorkflowRunStatus_RUNNING && storedWfr2.Status != apiobjects.WorkflowRunStatus_COMPLETED {
		t.Errorf("Expected status RUNNING or COMPLETED for uuid-2, got %v", storedWfr2.Status)
	}

	// The completed run should remain completed
	storedObj3, err := storage.GetObject("workflow_runs/uuid-3")
	if err != nil {
		t.Errorf("Failed to get stored workflow run uuid-3: %v", err)
	}
	storedWfr3, ok := storedObj3.(*apiobjects.WorkflowRun)
	if !ok {
		t.Errorf("Stored object uuid-3 is not of type *WorkflowRun")
	}

	if storedWfr3.Status != apiobjects.WorkflowRunStatus_COMPLETED {
		t.Errorf("Expected status COMPLETED for uuid-3, got %v", storedWfr3.Status)
	}
}
