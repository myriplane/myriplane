// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package workflow

import (
	"context"
	"fmt"
	"time"

	"github.com/alphadose/haxmap"
	"github.com/google/uuid"
	loglib "github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	"github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/store/common"
)

var log *loglib.TaggedLogger

func init() {
	log = loglib.GetTaggedLogger("WRKCTL", "Workflow Controller")
}

// A workflow must have a Stepper function - this is the only way the workflow run controller
// interacts with the workflow.
type WorkflowRunStepperFunc func(*apiobjects.StepperData, *apireq.ApiResponse) (err error, retry bool)

// this function is called when a workflow run is completed or failed
// if error is nil, then the workflow run was successful - otherwise it failed with the error
type WorkflowRunFinalFunc func(*apiobjects.StepperData, *apireq.ApiResponse, error)

type Workflow struct {
	name      string
	stepper   WorkflowRunStepperFunc
	finalizer WorkflowRunFinalFunc
	// some stats
	runs             int
	failures         int
	elapsedTimeTotal int64
	// avgElapsedRun    int64 // unused
}

type Controller struct {
	// the storage driver
	storage common.Storage
	// where we store ongoing workflow runs
	workflowRunBaseKey string
	// // the base key for the cluster index
	// hostsIndexBaseKey string
	// // tenat base key for the tenant index
	// tenantsIndexBaseKey string
	// // base key for the virtual cluster index
	// vcIndexBaseKey string
	// the debug level
	debugLevel int

	queue    chan *CtlRequest
	stopCh   chan struct{}
	registry *haxmap.Map[string, *Workflow]
}

const (
	MAX_QUEUE_SIZE     = 20
	RECONCILE_RUN      = 0
	RECONCILE_ALL_RUNS = 1
	// regardless of what the Stepper function does, this is the max number of times we will retry a step
	GLOBAL_MAX_RETRY_STEP = 20
	// prevent runaway workflows
	GLOBAL_MAX_STEPS_PER_RUN = 50
)

// this is core request object to the controller
// tells the controller to look at a cluster in the storage system
// then reconcile the cluster to the given state
type CtlRequest struct {
	Type    int
	RunUuid string
}

var globalController *Controller

func Ctl() *Controller {
	return globalController
}

type SerializeDataFunc func() (ret []byte, err error)

func SetupController(storage common.Storage, wfrunbasekey string, debugLevel int) error {
	if storage == nil {
		return fmt.Errorf("storage is nil")
	}
	if wfrunbasekey == "" {
		return fmt.Errorf("wfrunbasekey is empty")
	}
	globalController = &Controller{
		storage:            storage,
		debugLevel:         debugLevel,
		workflowRunBaseKey: wfrunbasekey,
		queue:              make(chan *CtlRequest, 20),
		stopCh:             make(chan struct{}),
		registry:           haxmap.New[string, *Workflow](),
	}

	return nil
}

// Submit a new workflow run for running to the controller. Use stepperdatserializer to provide a fuction which will be called to load the StepperDat.Data
// field (optional)
func (c *Controller) SubmitForRun(workflowname string, steps int32, apiresp *apireq.ApiResponse, stepperdatserializer SerializeDataFunc) (newuuid string, err error) {
	var serialized []byte
	if stepperdatserializer != nil {
		serialized, _ = stepperdatserializer()
	}
	run := &apiobjects.WorkflowRun{
		Uuid:     uuid.New().String(),
		Workflow: workflowname,
		StepperDat: &apiobjects.StepperData{
			Data:      serialized,
			FinalStep: steps,
		},
	}

	if apiresp != nil {
		run.DeferredRequestId = apiresp.GetUuid()
	}

	err = c.AddNewWorkflowRun(run)

	if err != nil {
		err = fmt.Errorf("error serializing workflow: %v", err)
		return
	}
	log.Debugf(" submitting for run: %s (%s)  (from %s)", run.Uuid, run.Workflow, log.Loc(loglib.StackLevel(3)))
	c.queue <- &CtlRequest{
		RunUuid: run.Uuid,
	}
	newuuid = run.Uuid
	return
}

func (c *Controller) RegisterWorkflow(name string, stepper WorkflowRunStepperFunc, finalfunc WorkflowRunFinalFunc) (err error) {
	entry := &Workflow{
		name:      name,
		stepper:   stepper,
		finalizer: finalfunc,
	}
	_, ok := c.registry.GetOrSet(name, entry)
	if ok {
		return fmt.Errorf("workflow %s already registered", name)
	}
	return nil
}

func (c *Controller) Start(numworkers int) {
	for n := 0; n < numworkers; n++ {
		go c.worker(n)
	}
}

func (c *Controller) Stop() {
	close(c.stopCh)
}

func (c *Controller) worker(id int) {
	for {
		log.Debugf("worker (%d): top of loop", id)
		select {
		case <-c.stopCh:
			log.Debugf(" worker %d: closing", id)
			return
		case req := <-c.queue:
			log.Debugf(" worker %d: got request: %+v", id, req)
			// do the work
			if req.Type == RECONCILE_RUN {
				log.Debugf("worker (%d): reconciling WF run: %s", id, req.RunUuid)
				err := c.reconcileAndWalkWFRun(id, req)
				if err != nil {
					log.Errorf(" worker %d: error reconciling WF run: %v", id, err)
				}
			}
			if req.Type == RECONCILE_ALL_RUNS {
				log.Debugf(" worker %d: reconciling all WF runs", id)
				err := c.reconcileAllRuns(id, req)
				if err != nil {
					log.Errorf(" worker %d: error reconciling all runs: %v", id, err)
				}
			}
		}
	}
}

// adds a new workflow run to the controller
// The workflow run is set to STARTING (i.e. its has not started running yet)
func (c *Controller) AddNewWorkflowRun(wfr *apiobjects.WorkflowRun) (err error) {
	if wfr.Uuid == "" {
		log.Errorf(" AddNewWorkflowRun: no uuid provided")
		err = fmt.Errorf("no uuid provided")
		return
	}
	if wfr.StepperDat == nil {
		log.Warnf(" AddNewWorkflowRun: no Stepper data provided - likely a bug.")
	}
	wfr.Status = apiobjects.WorkflowRunStatus_STARTING
	wfrwrap := apiobjects.SerWrapWFR(wfr)
	err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
	if err != nil {
		log.Errorf("error storing workflowrun: %v", err)
		return
	}
	return
}

func (c *Controller) reconcileAllRuns(workerid int, req *CtlRequest) (err error) {
	//	var wfrs []*apiobjects.WorkflowRun
	var wfrsi map[string]interface{}
	var ok bool
	var wfr *apiobjects.WorkflowRun
	log.Debugf(" reconcileAllRuns")
	wfrsi, err = c.storage.GetObjects(c.workflowRunBaseKey)
	if err != nil {
		log.Errorf(" worker %d: error getting workflowruns: %v", workerid, err)
		return fmt.Errorf("error getting workflowruns: %v", err)
	}
	for _, wfrwrap := range wfrsi {
		wfr, ok = wfrwrap.(*apiobjects.WorkflowRun)
		if !ok {
			log.Errorf(" worker %d: error casting workflowrun: %v", workerid, err)
			return fmt.Errorf("error casting workflowrun: %v", err)
		}
		if wfr.Status == apiobjects.WorkflowRunStatus_WAITING || wfr.Status == apiobjects.WorkflowRunStatus_STARTING {
			log.Debugf(" worker %d: found workflow waiting / starting: %s (%s)", workerid, wfr.Uuid, wfr.Workflow)
			req := &CtlRequest{
				Type:    RECONCILE_RUN,
				RunUuid: wfr.Uuid,
			}
			c.queue <- req
		}
	}
	return nil
}

// reconcile and walk a single workflow run:
// This function will read the database for a sepcific workflow run uuid. It will then attempt to
// walk the workflow to the next step, by looking up the well known workflow name in its registry and
// passing the current state of the workflow run to the workflow stepper function. If the workflow is
// complete, it will mark the workflow run as complete.
// and store the results in the database.
// If the workflow has passed its max number of retries, it will mark the workflow run as failed.
func (c *Controller) reconcileAndWalkWFRun(workerid int, req *CtlRequest) (err error) {
	var retry, ok bool
	var wf *Workflow
	var wfr *apiobjects.WorkflowRun
	var resp *apireq.ApiResponse

	log.Debugf(" worker %d: reconcileAndWalkWFRun", workerid)
	if req.RunUuid == "" {
		return fmt.Errorf("no WF run uuid provided")
	}

	// TODO - lock the workflow run (use MutateObject)
	wfri, err := c.storage.GetObject(c.workflowRunBaseKey + "/" + req.RunUuid)
	if err != nil {
		log.Errorf(" worker %d: error getting workflowrun (%s): %v", workerid, req.RunUuid, err)
		return fmt.Errorf("error getting workflowrun (%s): %v", req.RunUuid, err)
	}
	wfr, ok = wfri.(*apiobjects.WorkflowRun)
	if !ok {
		log.Errorf(" worker %d: error casting workflowrun: %v", workerid, err)
		return fmt.Errorf("error casting workflowrun: %v", err)
	}

	if wfr.DeferredRequestId != "" {
		Q := apireq.GetAPIQueue()
		resp, err = Q.GetResponse(wfr.DeferredRequestId)
		if err != nil {
			log.Warnf(" worker %d: error (non-fatal) getting response for deferred request (%s): %v", workerid, wfr.DeferredRequestId, err)
		}
	}

	switch wfr.Status {
	case apiobjects.WorkflowRunStatus_RUNNING:
		log.Debugf(" worker %d: RUNNING - already running: %s. skip", workerid, wfr.Uuid)
	case apiobjects.WorkflowRunStatus_STARTING:
		log.Debugf(" worker %d: STARTING - starting: %s", workerid, wfr.Uuid)
		// we need to start the workflow
		if wfr.Status == apiobjects.WorkflowRunStatus_STARTING {
			log.Debugf(" worker %d: starting workflow: %s", workerid, wfr.Uuid)
		}
		//		log.Debugf(" starting workflow: %s", wfr.Uuid)

		// lookup the workflow in the registry
		wf, ok = c.registry.Get(wfr.Workflow)
		if !ok {
			log.Errorf(" worker %d: workflow not found in registry: %s", workerid, wfr.Workflow)
			// need to mark the workflow as failed
			wfr.Status = apiobjects.WorkflowRunStatus_FAILED
			wfr.LastError = fmt.Sprintf("workflow not found in registry: %s", wfr.Workflow)
			wfrwrap := apiobjects.SerWrapWFR(wfr)
			err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
			if err != nil {
				log.Errorf(" worker %d: error storing workflowrun: %v", workerid, err)
			}
			return fmt.Errorf("workflow not found in registry: %s", wfr.Workflow)
		}
		fallthrough
	case apiobjects.WorkflowRunStatus_WAITING:
		log.Debugf(" worker %d: WAITING - waiting: %s", workerid, wfr.Uuid)
		if wf == nil {
			wf, ok = c.registry.Get(wfr.Workflow)
			if !ok {
				log.Errorf(" worker %d: workflow not found in registry: %s", workerid, wfr.Workflow)
				// need to mark the workflow as failed
				wfr.Status = apiobjects.WorkflowRunStatus_FAILED
				wfr.LastError = fmt.Sprintf("workflow not found in registry: %s", wfr.Workflow)
				wfrwrap := apiobjects.SerWrapWFR(wfr)
				err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
				if err != nil {
					log.Errorf(" worker %d: error storing workflowrun: %v", workerid, err)
				}
				return fmt.Errorf("workflow not found in registry: %s", wfr.Workflow)
			}
		}
		if wfr.StepperDat == nil {
			wfr.StepperDat = &apiobjects.StepperData{}
		}
		wfr.Status = apiobjects.WorkflowRunStatus_RUNNING
		wf.runs++
		wfrwrap := apiobjects.SerWrapWFR(wfr)
		err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
		if err != nil {
			log.Errorf(" worker %d: error storing workflowrun: %v - we will keep running it", workerid, err)
			// if we can't store RUNNING - this is no good, b/c another thread or
			// myriplane instance may try to do the work at the same time.
			return
		}
		// now we need to walk the workflow
		start := time.Now().UnixNano()
		wfr.TotalSteps++
		if wfr.TotalSteps > GLOBAL_MAX_STEPS_PER_RUN {
			wfr.Status = apiobjects.WorkflowRunStatus_FAILED
			wfr.LastError = fmt.Sprintf("max steps exceeded: %d", GLOBAL_MAX_STEPS_PER_RUN)
			wfrwrap := apiobjects.SerWrapWFR(wfr)
			err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
			if err != nil {
				log.Errorf(" worker %d: error storing workflowrun: %v", workerid, err)
			}
			return fmt.Errorf("max steps exceeded: %d", GLOBAL_MAX_STEPS_PER_RUN)
		}
		currentstep := wfr.StepperDat.Step
		var steperr error
		// RUN THE STEPPER - workflow actual work is here
		steperr, retry = wf.stepper(wfr.StepperDat, resp)
		// Done.
		end := time.Now().UnixNano()
		log.Debugf("run for %s - uuid %s - elapsed time %v", wfr.Workflow, wfr.Uuid, end-start)
		wf.elapsedTimeTotal += end - start
		if steperr != nil {
			log.Errorf(" worker %d: error in stepper for %s - uuid %s: %v", workerid, wfr.Workflow, wfr.Uuid, steperr)
			wf.failures++
			if !retry {
				wfr.Status = apiobjects.WorkflowRunStatus_FAILED
				wfr.LastError = fmt.Sprintf("error walking workflow: %v", steperr)
				wfrwrap := apiobjects.SerWrapWFR(wfr)
				err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
				if err != nil {
					log.Errorf(" worker %d: error storing workflowrun: %v", workerid, err)
				}
				if wf.finalizer != nil {
					wf.finalizer(wfr.StepperDat, resp, steperr)
				}
				return fmt.Errorf("error walking workflowrun: %v", steperr)
			} else {
				// back to waiting - and ready for another step
				wfr.Status = apiobjects.WorkflowRunStatus_WAITING
				wfr.LastError = fmt.Sprintf("error walking workflow (will retry): %v", err)
				wfr.StepRetryCount++
				if wfr.StepRetryCount > GLOBAL_MAX_RETRY_STEP {
					wfr.Status = apiobjects.WorkflowRunStatus_FAILED
					wfr.LastError = fmt.Sprintf("max retries exceeded: %d on step %d", GLOBAL_MAX_RETRY_STEP, wfr.StepperDat.Step)
				}
				wfrwrap := apiobjects.SerWrapWFR(wfr)
				err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
				if err != nil {
					log.Errorf(" worker %d: error storing workflowrun: %v", workerid, err)
				}
			}
		} else {
			// back to waiting - and ready for another step
			wfr.Status = apiobjects.WorkflowRunStatus_WAITING
			wfr.StepRetryCount = 0
			wfrwrap := apiobjects.SerWrapWFR(wfr)
			err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
			if err != nil {
				log.Errorf(" worker %d: error storing workflowrun: %v", workerid, err)
			}
		}
		// if we get here, the step was successful

		if wfr.Status != apiobjects.WorkflowRunStatus_FAILED {
			wfr.LastError = ""
			log.Debugf("running workflow: %s - step complete --> %d", wfr.Uuid, wfr.StepperDat.Step)
			if wfr.StepperDat.Step == currentstep {
				log.Warnf(" worker %d: stepper did not advance step: %d", workerid, currentstep)
			}
			if wfr.StepperDat.Step >= wfr.StepperDat.FinalStep {
				wfr.Status = apiobjects.WorkflowRunStatus_COMPLETED
				log.Infof(" worker %d: workflow run completed: %s for %s", workerid, wfr.Uuid, wfr.Workflow)
				wfrwrap := apiobjects.SerWrapWFR(wfr)
				err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
				if err != nil {
					log.Errorf(" worker %d: error storing workflowrun: %v", workerid, err)
				}
				if wf.finalizer != nil {
					wf.finalizer(wfr.StepperDat, resp, nil)
				}
				return nil
			}
			// otherwise keep going
		} else {
			if wf.finalizer != nil {
				wf.finalizer(wfr.StepperDat, resp, steperr)
			}
		}
		// store it
		wfrwrap = apiobjects.SerWrapWFR(wfr)
		err = c.storage.PutObject(c.workflowRunBaseKey+"/"+wfr.Uuid, wfrwrap)
		if err != nil {
			log.Errorf(" worker %d: error storing workflowrun: %v", workerid, err)
		}
	}
	// return an error from this function if we failed
	if wfr.Status == apiobjects.WorkflowRunStatus_FAILED {
		log.Errorf(" worker %d: workflow run failed: %s for %s (%s)", workerid, wfr.Uuid, wfr.Workflow, wfr.LastError)
		return fmt.Errorf("workflow run failed: %s for %s (%s)", wfr.Uuid, wfr.Workflow, wfr.LastError)
	} else {
		// if we are still running queue up another request for the next step
		c.queue <- &CtlRequest{
			RunUuid: wfr.Uuid,
		}
		return nil
	}
}

func (c *Controller) GetWorkflowRun(ctx context.Context, id string) (wfr *apiobjects.WorkflowRun, err error) {
	wfri, err := c.storage.GetObject(c.workflowRunBaseKey + "/" + id)
	if err != nil {
		log.Errorf(" error getting workflowrun (%s): %v", id, err)
		err = fmt.Errorf("error getting workflowrun (%s): %v", id, err)
		return
	}
	var ok bool
	wfr, ok = wfri.(*apiobjects.WorkflowRun)
	if !ok {
		log.Errorf("error casting workflowrun: %v", err)
		err = fmt.Errorf("error casting workflowrun: %v", err)
	}
	return
}
