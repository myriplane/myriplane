// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package vcnp

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	internal "github.com/myriplane/pkg/internalapi/v1/agentctl"
	agentctlspec "github.com/myriplane/pkg/internalapispec/v1/agentctl"
	apireqqueue "github.com/myriplane/pkg/queue/apireq"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var logger = log.GetSubLogger("vcnp-wf")

type VCNPWorkflow struct {
	ApiReqUuid    string
	UpdateRequest *agentctlspec.ModifyVCNPRequest
	TaskId        string `json:"task_id"`
}

// NewVCNPWorkflow constructs a workflow with the unexported updateRequest set
func NewVCNPWorkflow(apiReqUuid string, req *agentctlspec.ModifyVCNPRequest) *VCNPWorkflow {
	return &VCNPWorkflow{
		ApiReqUuid:    apiReqUuid,
		UpdateRequest: req,
	}
}

const (
	STEP_VALIDATE = 0
	STEP_DISPATCH = 1
	STEP_WAIT_ACK = 2
	STEP_FINALIZE = 3
)

const (
	WORKFLOW_MODIFY_VCNP = "modify-vcnp"
	LAST_STEP            = STEP_FINALIZE
)

func Stepper(data *apiobjects.StepperData, resp *apireqqueue.ApiResponse) (finalerr error, retry bool) {
	wf := &VCNPWorkflow{}
	if err := wf.FromWfData(data.Data); err != nil {
		resp.Errorf("error decoding workflow data: %v", err)
		return fmt.Errorf("error decoding workflow data: %v", err), false
	}

	switch data.Step {
	case STEP_VALIDATE:
		if wf.UpdateRequest == nil || wf.UpdateRequest.VcId == "" {
			finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.InvalidArgument, "vc_id and new_policy required", nil)
			return
		}
		logger.VDebugf(2, "VCNPPatchWfl: Validate: %v", wf.UpdateRequest)
		data.Step++
	case STEP_DISPATCH:
		// Retry dispatch with exponential backoff for transient/not-ready conditions
		var taskID string
		var err error
		maxWait := dispatchWaitBudget()
		logger.Debugf("dispatch wait budget: %s", maxWait)
		start := time.Now()
		attempt := 0
		for {
			taskID, err = internal.SendModifyVcnpToVc(wf.UpdateRequest)
			if err == nil {
				break
			}
			logger.VDebugf(2, "VCNPPatchWfl: Dispatch error encountered: %v", err)
			if !isTransientDispatchError(err) {
				finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "dispatch failed", err)
				return
			}
			logger.Debugf("dispatch retry %d after error: %v", attempt+1, err)
			remaining := maxWait - time.Since(start)
			if remaining <= 0 {
				finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "dispatch timed out waiting for agent stream", err)
				return
			}
			attempt++
			sleep := backoffDuration(attempt, 200*time.Millisecond, 2*time.Second)
			if sleep > remaining {
				sleep = remaining
			}
			time.Sleep(sleep)
		}
		wf.TaskId = taskID
		data.Data, _ = wf.ToWfData()
		data.Step++
	case STEP_WAIT_ACK:
		if ack, ok := internal.GetTaskAck(wf.TaskId); ok && ack != nil {
			if ack.Status == "ok" {
				data.Step++
			} else {
				finalerr = apiobjects.MakeMyriGrpcErrorNoFail(codes.Internal, "agent reported failure", fmt.Errorf("agent failure: %s", ack.Details))
				return
			}
		} else {
			// requeue to wait for ack
			return nil, true
		}
	case STEP_FINALIZE:
		if wf.UpdateRequest != nil {
			resp.Printf("VCNP update completed for %s", wf.UpdateRequest.VcId)
		} else {
			resp.Printf("VCNP update completed")
		}
		return
	default:
		return fmt.Errorf("unknown step: %d", data.Step), false
	}
	return
}

func (t *VCNPWorkflow) ToWfData() ([]byte, error) {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	if err := enc.Encode(t); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (t *VCNPWorkflow) FromWfData(b []byte) error {
	dec := gob.NewDecoder(bytes.NewReader(b))
	return dec.Decode(t)
}

func Finalizer(data *apiobjects.StepperData, resp *apireqqueue.ApiResponse, err error) {
	// Complete the deferred API request
	if resp != nil {
		_ = apireqqueue.GetAPIQueue().CompleteApiRequest(resp.GetUuid(), apireqqueue.SUCCESS, "", "", nil)
	}
}

// isTransientDispatchError returns true if err indicates agent stream is not yet ready
func isTransientDispatchError(err error) bool {
	if err == nil {
		return false
	}
	// unwrap gRPC status if present
	if st, ok := status.FromError(err); ok {
		switch st.Code() {
		case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted:
			return true
		default:
			// fallthrough to message substring checks
		}
		if isNotReadyMessage(st.Message()) {
			return true
		}
	}
	return isNotReadyMessage(err.Error())
}

func isNotReadyMessage(msg string) bool {
	if msg == "" {
		return false
	}
	m := strings.ToLower(msg)
	return strings.Contains(m, "no agent stream found") ||
		strings.Contains(m, "not ready")
}

// backoffDuration computes an exponential backoff with jitter
func backoffDuration(attempt int, base time.Duration, max time.Duration) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := float64(base) * math.Pow(2, float64(attempt-1))
	if d > float64(max) {
		d = float64(max)
	}
	jitter := 0.2
	jd := d * (1 + (jitter * (2*randFloat() - 1)))
	if jd < float64(base) {
		jd = float64(base)
	}
	return time.Duration(jd)
}

// randFloat returns a pseudo-random float64 in [0,1)
func randFloat() float64 {
	n := time.Now().UnixNano()
	n ^= n << 13
	n ^= n >> 7
	n ^= n << 17
	if n < 0 {
		n = -n
	}
	return float64(n%1_000_000) / 1_000_000.0
}

// dispatchWaitBudget returns the max wait duration for dispatch retries.
// Controlled by env MYRI_VCNP_DISPATCH_WAIT_SECS; defaults to 30s.
func dispatchWaitBudget() time.Duration {
	const defaultSeconds = 120
	v := os.Getenv("MYRI_VCNP_DISPATCH_WAIT_SECS")
	if v == "" {
		return defaultSeconds * time.Second
	}
	// parse int seconds; ignore errors and fall back to default
	var secs int
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return defaultSeconds * time.Second
		}
	}
	// simple atoi without importing strconv
	for i := 0; i < len(v); i++ {
		secs = secs*10 + int(v[i]-'0')
		if secs > 24*60*60 { // clamp to 24h
			secs = 24 * 60 * 60
			break
		}
	}
	if secs <= 0 {
		secs = defaultSeconds
	}
	return time.Duration(secs) * time.Second
}
