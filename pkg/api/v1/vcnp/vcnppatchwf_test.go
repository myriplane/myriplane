// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package vcnp

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"
	"time"

	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	agentctl "github.com/myriplane/pkg/internalapi/v1/agentctl"
	spec "github.com/myriplane/pkg/internalapispec/v1/agentctl"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Minimal mock stream implementing AgentControlService_TaskChannelServer
type mockTaskChannelStream struct {
	spec.AgentControlService_TaskChannelServer
	recvMessages []*spec.StreamMessage
	sentMessages []*spec.StreamMessage
	recvIndex    int
	sendErr      error
	recvErr      error
	ctx          context.Context
}

func newMockStream(ctx context.Context, recvMessages []*spec.StreamMessage) *mockTaskChannelStream {
	if ctx == nil {
		ctx = context.Background()
	}
	return &mockTaskChannelStream{ctx: ctx, recvMessages: recvMessages}
}

func (m *mockTaskChannelStream) Send(msg *spec.StreamMessage) error {
	if m.sendErr != nil {
		return m.sendErr
	}
	m.sentMessages = append(m.sentMessages, msg)
	return nil
}

func (m *mockTaskChannelStream) Recv() (*spec.StreamMessage, error) {
	if m.recvErr != nil {
		return nil, m.recvErr
	}
	if m.recvIndex >= len(m.recvMessages) {
		return nil, io.EOF
	}
	msg := m.recvMessages[m.recvIndex]
	m.recvIndex++
	return msg, nil
}

func (m *mockTaskChannelStream) Context() context.Context { return m.ctx }

func TestWorkflow_New_ToFromData(t *testing.T) {
	req := &spec.ModifyVCNPRequest{VcId: "cluster.vc1", NewPolicy: "kind: X"}
	wf := NewVCNPWorkflow("uuid-1", req)
	data, err := wf.ToWfData()
	require.NoError(t, err)

	var wf2 VCNPWorkflow
	require.NoError(t, wf2.FromWfData(data))
	assert.Equal(t, "uuid-1", wf2.ApiReqUuid)
	assert.Equal(t, "cluster.vc1", wf2.UpdateRequest.VcId)
}

func TestStepper_DecodeError(t *testing.T) {
	bad := []byte("not-gob")
	step := &apiobjects.StepperData{Step: STEP_VALIDATE, Data: bad}
	err, retry := Stepper(step, nil)
	require.Error(t, err)
	assert.False(t, retry)
}

func TestStepper_Validate_Errors_And_Success(t *testing.T) {
	// nil request triggers invalid argument
	wf := &VCNPWorkflow{}
	data, _ := wf.ToWfData()
	step := &apiobjects.StepperData{Step: STEP_VALIDATE, Data: data}
	err, retry := Stepper(step, nil)
	assert.Error(t, err)
	assert.False(t, retry)

	// empty VcId
	wf = &VCNPWorkflow{UpdateRequest: &spec.ModifyVCNPRequest{VcId: ""}}
	data, _ = wf.ToWfData()
	step = &apiobjects.StepperData{Step: STEP_VALIDATE, Data: data}
	err, retry = Stepper(step, nil)
	assert.Error(t, err)
	assert.False(t, retry)

	// success path advances step
	wf = &VCNPWorkflow{UpdateRequest: &spec.ModifyVCNPRequest{VcId: "cluster.vc"}}
	data, _ = wf.ToWfData()
	step = &apiobjects.StepperData{Step: STEP_VALIDATE, Data: data}
	err, retry = Stepper(step, nil)
	assert.NoError(t, err)
	assert.False(t, retry)
	assert.EqualValues(t, STEP_DISPATCH, step.Step)
}

func TestStepper_Dispatch_RetryTimeout(t *testing.T) {
	t.Setenv("MYRI_VCNP_DISPATCH_WAIT_SECS", "1")
	wf := &VCNPWorkflow{UpdateRequest: &spec.ModifyVCNPRequest{VcId: "cluster.vc"}}
	data, _ := wf.ToWfData()
	step := &apiobjects.StepperData{Step: STEP_DISPATCH, Data: data}
	started := time.Now()
	err, retry := Stepper(step, nil)
	elapsed := time.Since(started)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "dispatch timed out")
	assert.False(t, retry)
	assert.GreaterOrEqual(t, elapsed, 900*time.Millisecond)
}

func TestWaitAck_NoAck_Requeue(t *testing.T) {
	wf := &VCNPWorkflow{UpdateRequest: &spec.ModifyVCNPRequest{VcId: "cluster.vc"}, TaskId: "task-noack"}
	data, _ := wf.ToWfData()
	step := &apiobjects.StepperData{Step: STEP_WAIT_ACK, Data: data}
	err, retry := Stepper(step, nil)
	assert.NoError(t, err)
	assert.True(t, retry)
}

func TestWaitAck_AckOk_Advance_And_Finalize(t *testing.T) {
	// place an ack via TaskChannel
	service := agentctl.AgentControlServiceImpl{}
	register := &spec.StreamMessage{MyriId: "agent-1", Msg: &spec.StreamMessage_Register{Register: &spec.RegisterInfo{InstanceId: "i1"}}}
	ack := &spec.StreamMessage{MyriId: "agent-1", Msg: &spec.StreamMessage_TaskAck{TaskAck: &spec.TaskAck{TaskId: "task-abc", Status: "ok", Details: "done"}}}
	stream := newMockStream(context.Background(), []*spec.StreamMessage{register, ack})
	go func() {
		time.Sleep(50 * time.Millisecond)
		stream.recvErr = io.EOF
	}()
	require.NoError(t, service.TaskChannel(stream))

	wf := &VCNPWorkflow{UpdateRequest: &spec.ModifyVCNPRequest{VcId: "cluster.vc"}, TaskId: "task-abc"}
	data, _ := wf.ToWfData()
	step := &apiobjects.StepperData{Step: STEP_WAIT_ACK, Data: data}
	err, retry := Stepper(step, nil)
	assert.NoError(t, err)
	assert.False(t, retry)
	assert.EqualValues(t, STEP_FINALIZE, step.Step)

	// finalize prints message and returns
	var _ bytes.Buffer
	// direct finalize coverage (resp is nil)
	step.Step = STEP_FINALIZE
	err, retry = Stepper(step, nil)
	assert.NoError(t, err)
	assert.False(t, retry)
}

func TestWaitAck_AckError(t *testing.T) {
	service := agentctl.AgentControlServiceImpl{}
	register := &spec.StreamMessage{MyriId: "agent-2", Msg: &spec.StreamMessage_Register{Register: &spec.RegisterInfo{InstanceId: "i2"}}}
	ack := &spec.StreamMessage{MyriId: "agent-2", Msg: &spec.StreamMessage_TaskAck{TaskAck: &spec.TaskAck{TaskId: "task-err", Status: "error", Details: "boom"}}}
	s := newMockStream(context.Background(), []*spec.StreamMessage{register, ack})
	go func() { time.Sleep(20 * time.Millisecond); s.recvErr = io.EOF }()
	require.NoError(t, service.TaskChannel(s))

	wf := &VCNPWorkflow{UpdateRequest: &spec.ModifyVCNPRequest{VcId: "cluster.vc"}, TaskId: "task-err"}
	data, _ := wf.ToWfData()
	step := &apiobjects.StepperData{Step: STEP_WAIT_ACK, Data: data}
	err, retry := Stepper(step, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "agent reported failure")
	assert.False(t, retry)
}

func TestFinalize_NoRequest(t *testing.T) {
	wf := &VCNPWorkflow{}
	data, _ := wf.ToWfData()
	step := &apiobjects.StepperData{Step: STEP_FINALIZE, Data: data}
	err, retry := Stepper(step, nil)
	assert.NoError(t, err)
	assert.False(t, retry)
}

func TestStepper_UnknownStep(t *testing.T) {
	wf := &VCNPWorkflow{}
	data, _ := wf.ToWfData()
	step := &apiobjects.StepperData{Step: 999, Data: data}
	err, retry := Stepper(step, nil)
	require.Error(t, err)
	assert.False(t, retry)
}

func TestIsTransientDispatchError(t *testing.T) {
	assert.False(t, isTransientDispatchError(nil))
	assert.True(t, isTransientDispatchError(status.Error(codes.Unavailable, "x")))
	assert.True(t, isTransientDispatchError(status.Error(codes.DeadlineExceeded, "x")))
	assert.True(t, isTransientDispatchError(status.Error(codes.ResourceExhausted, "x")))
	assert.True(t, isTransientDispatchError(status.Error(codes.Internal, "no agent stream found")))
	assert.False(t, isTransientDispatchError(status.Error(codes.Internal, "other error")))
}

func TestIsNotReadyMessage(t *testing.T) {
	assert.False(t, isNotReadyMessage(""))
	assert.True(t, isNotReadyMessage("No Agent Stream Found"))
	assert.True(t, isNotReadyMessage("not ready"))
	assert.False(t, isNotReadyMessage("some other error"))
}

func TestBackoffDurationAndRand(t *testing.T) {
	// attempt <1 coerced to 1; bounded by max
	d1 := backoffDuration(0, 200*time.Millisecond, 400*time.Millisecond)
	require.GreaterOrEqual(t, d1, 200*time.Millisecond)
	d2 := backoffDuration(10, 200*time.Millisecond, 400*time.Millisecond)
	require.Greater(t, d2, 0*time.Millisecond)
	_ = randFloat()
}

func TestDispatchWaitBudgetEnvParsing(t *testing.T) {
	// default when unset
	_ = os.Unsetenv("MYRI_VCNP_DISPATCH_WAIT_SECS")
	def := dispatchWaitBudget()
	require.Equal(t, 120*time.Second, def)

	// numeric
	t.Setenv("MYRI_VCNP_DISPATCH_WAIT_SECS", "2")
	require.Equal(t, 2*time.Second, dispatchWaitBudget())

	// non-numeric -> default
	t.Setenv("MYRI_VCNP_DISPATCH_WAIT_SECS", "abc")
	require.Equal(t, 120*time.Second, dispatchWaitBudget())

	// zero -> default
	t.Setenv("MYRI_VCNP_DISPATCH_WAIT_SECS", "0")
	require.Equal(t, 120*time.Second, dispatchWaitBudget())

	// large -> clamped by function logic (24h)
	t.Setenv("MYRI_VCNP_DISPATCH_WAIT_SECS", "900000")
	require.Equal(t, 24*time.Hour, dispatchWaitBudget())
}
