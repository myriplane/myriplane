// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package mq

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	agentctl "github.com/myriplane/pkg/internalapispec/v1/agentctl"
)

func recvWithTimeout[T any](t *testing.T, ch <-chan T) (T, bool) {
	t.Helper()
	var zero T
	select {
	case v := <-ch:
		return v, true
	case <-time.After(2 * time.Second):
		return zero, false
	}
}

func TestNewPersistentQueue_LoadsExisting(t *testing.T) {
	dir := t.TempDir()

	// include a subdirectory to exercise IsDir path in walk
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}

	// valid message file
	valid := &agentctl.StreamMessage{
		MyriId: "abc",
		Msg:    &agentctl.StreamMessage_Ping{Ping: &agentctl.Ping{Ts: time.Now().UnixNano()}},
	}
	data, err := proto.Marshal(valid)
	if err != nil {
		t.Fatalf("marshal valid: %v", err)
	}
	validPath := filepath.Join(dir, "existing.pb")
	if err := os.WriteFile(validPath, data, 0o644); err != nil {
		t.Fatalf("write valid: %v", err)
	}

	// a non-.pb file should be ignored
	if err := os.WriteFile(filepath.Join(dir, "ignore.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write ignore: %v", err)
	}

	q, err := NewPersistentQueue(dir, 10)
	if err != nil {
		t.Fatalf("NewPersistentQueue: %v", err)
	}

	sm, ok := recvWithTimeout(t, q.Chan())
	if !ok {
		t.Fatalf("did not receive loaded message")
	}
	if sm.Path != validPath {
		t.Fatalf("unexpected path: got %q want %q", sm.Path, validPath)
	}
	if sm.Msg.GetPing() == nil || sm.Msg.GetPing().GetTs() == 0 {
		t.Fatalf("loaded message not as expected: %+v", sm.Msg)
	}
}

func TestNewPersistentQueue_BadExistingReturnsError(t *testing.T) {
	dir := t.TempDir()
	// create a .pb file with invalid contents
	badPath := filepath.Join(dir, "bad.pb")
	if err := os.WriteFile(badPath, []byte("not a proto"), 0o644); err != nil {
		t.Fatalf("write bad: %v", err)
	}
	if _, err := NewPersistentQueue(dir, 1); err == nil {
		t.Fatalf("expected error due to bad existing .pb, got nil")
	}
}

func TestNewPersistentQueue_MkdirAllError(t *testing.T) {
	dir := t.TempDir()
	// Create a regular file where a directory is expected
	filePath := filepath.Join(dir, "notadir")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, err := NewPersistentQueue(filePath, 1); err == nil {
		t.Fatalf("expected error when dir path is a regular file")
	}
}

func TestEnqueueNew_WritesFileAndDelivers(t *testing.T) {
	dir := t.TempDir()
	q, err := NewPersistentQueue(dir, 10)
	if err != nil {
		t.Fatalf("NewPersistentQueue: %v", err)
	}

	msg := &agentctl.StreamMessage{
		MyriId: "id-1",
		Msg:    &agentctl.StreamMessage_Pong{Pong: &agentctl.Pong{Ts: time.Now().UnixNano()}},
	}

	if err := q.EnqueueNew(msg); err != nil {
		t.Fatalf("EnqueueNew: %v", err)
	}

	sm, ok := recvWithTimeout(t, q.Chan())
	if !ok {
		t.Fatalf("did not receive enqueued message")
	}
	if sm.Msg.GetPong() == nil || sm.Msg.GetPong().GetTs() == 0 {
		t.Fatalf("received message not as expected: %+v", sm.Msg)
	}
	if sm.Path == "" {
		t.Fatalf("expected file path to be set")
	}
	// verify the file exists and contents round-trip
	raw, err := os.ReadFile(sm.Path)
	if err != nil {
		t.Fatalf("read stored file: %v", err)
	}
	round := &agentctl.StreamMessage{}
	if err := proto.Unmarshal(raw, round); err != nil {
		t.Fatalf("unmarshal stored file: %v", err)
	}
	if round.GetMyriId() != msg.GetMyriId() || round.GetPong() == nil {
		t.Fatalf("stored content mismatch: %+v", round)
	}
}

func TestEnqueueNew_WriteError(t *testing.T) {
	dir := t.TempDir()
	q, err := NewPersistentQueue(dir, 1)
	if err != nil {
		t.Fatalf("NewPersistentQueue: %v", err)
	}
	// Make directory non-writable to force os.WriteFile error
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer func() {
		_ = os.Chmod(dir, 0o755)
	}()
	msg := &agentctl.StreamMessage{MyriId: "z"}
	if err := q.EnqueueNew(msg); err == nil {
		t.Fatalf("expected error when writing into non-writable directory")
	}
}

func TestAck_RemovesFileAndNoopCases(t *testing.T) {
	dir := t.TempDir()
	q, err := NewPersistentQueue(dir, 10)
	if err != nil {
		t.Fatalf("NewPersistentQueue: %v", err)
	}
	// Ack on nil and empty path should be no-ops
	if err := q.Ack(nil); err != nil {
		t.Fatalf("Ack nil: %v", err)
	}
	if err := q.Ack(&StoredMessage{}); err != nil {
		t.Fatalf("Ack empty path: %v", err)
	}

	// Enqueue, receive, then Ack should remove file
	msg := &agentctl.StreamMessage{MyriId: "x", Msg: &agentctl.StreamMessage_Register{Register: &agentctl.RegisterInfo{InstanceId: "inst"}}}
	if err := q.EnqueueNew(msg); err != nil {
		t.Fatalf("EnqueueNew: %v", err)
	}
	sm, ok := recvWithTimeout(t, q.Chan())
	if !ok {
		t.Fatalf("did not receive message for ack")
	}
	if _, err := os.Stat(sm.Path); err != nil {
		t.Fatalf("expected file to exist before ack: %v", err)
	}
	if err := q.Ack(sm); err != nil {
		t.Fatalf("Ack: %v", err)
	}
	if _, err := os.Stat(sm.Path); !os.IsNotExist(err) {
		t.Fatalf("expected file removed, got err=%v", err)
	}
}

func TestRequeue_PushesBackSameMessage(t *testing.T) {
	dir := t.TempDir()
	q, err := NewPersistentQueue(dir, 10)
	if err != nil {
		t.Fatalf("NewPersistentQueue: %v", err)
	}

	msg := &agentctl.StreamMessage{MyriId: "y", Msg: &agentctl.StreamMessage_TaskAck{TaskAck: &agentctl.TaskAck{TaskId: "t1"}}}
	if err := q.EnqueueNew(msg); err != nil {
		t.Fatalf("EnqueueNew: %v", err)
	}
	first, ok := recvWithTimeout(t, q.Chan())
	if !ok {
		t.Fatalf("did not receive first message")
	}
	// Requeue the same stored message; should be able to receive it again
	q.Requeue(first)
	second, ok := recvWithTimeout(t, q.Chan())
	if !ok {
		t.Fatalf("did not receive requeued message")
	}
	if first.Path != second.Path {
		t.Fatalf("requeued message path mismatch: %q vs %q", first.Path, second.Path)
	}
}

func TestChanAndNewFileNameBehavior(t *testing.T) {
	dir := t.TempDir()
	q, err := NewPersistentQueue(dir, 10)
	if err != nil {
		t.Fatalf("NewPersistentQueue: %v", err)
	}
	// Just ensure Chan returns a channel we can range on in a non-blocking way via select
	select {
	case <-time.After(10 * time.Millisecond):
	case <-q.Chan():
		t.Fatalf("channel should be empty at this point")
	}

	// Validate file name format and uniqueness
	a := q.newFileName()
	b := q.newFileName()
	if a == b {
		t.Fatalf("expected newFileName to be unique")
	}
	if filepath.Ext(a) != ".pb" || filepath.Ext(b) != ".pb" {
		t.Fatalf("expected .pb suffix, got %q and %q", a, b)
	}
}

func TestLoadExisting_ReadFileError(t *testing.T) {
	dir := t.TempDir()
	// Create a .pb file that cannot be read
	badPerm := filepath.Join(dir, "permdeny.pb")
	if err := os.WriteFile(badPerm, []byte("irrelevant"), 0o000); err != nil {
		t.Fatalf("create bad perm file: %v", err)
	}
	// Ensure we restore perms so TempDir cleanup can remove it
	defer func() {
		_ = os.Chmod(badPerm, 0o644)
	}()
	if _, err := NewPersistentQueue(dir, 1); err == nil {
		t.Fatalf("expected error due to read failure in loadExisting")
	}
}

func TestLoadExisting_WalkDirError(t *testing.T) {
	dir := t.TempDir()
	// Create a subdirectory with no permissions to trigger WalkDir error
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatalf("mkdir locked: %v", err)
	}
	// Ensure cleanup can proceed
	defer func() {
		_ = os.Chmod(locked, 0o755)
	}()
	if _, err := NewPersistentQueue(dir, 1); err == nil {
		t.Fatalf("expected error due to WalkDir encountering an unreadable directory")
	}
}
