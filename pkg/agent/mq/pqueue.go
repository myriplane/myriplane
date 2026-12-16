// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package mq

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	agentctl "github.com/myriplane/pkg/internalapispec/v1/agentctl"
)

// StoredMessage represents a persisted stream message with its file path.
type StoredMessage struct {
	Path string
	Msg  *agentctl.StreamMessage
}

// PersistentQueue persists messages under a directory and exposes a channel for workers.
type PersistentQueue struct {
	dir   string
	mu    sync.Mutex
	queue chan *StoredMessage
}

func NewPersistentQueue(dir string, capacity int) (*PersistentQueue, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create queue dir: %w", err)
	}
	q := &PersistentQueue{dir: dir, queue: make(chan *StoredMessage, capacity)}
	if err := q.loadExisting(); err != nil {
		return nil, err
	}
	return q, nil
}

// Chan returns the receive-only channel of stored messages.
func (q *PersistentQueue) Chan() <-chan *StoredMessage { return q.queue }

// EnqueueNew persists a new message and enqueues it for processing.
func (q *PersistentQueue) EnqueueNew(msg *agentctl.StreamMessage) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	name := q.newFileName()
	path := filepath.Join(q.dir, name)
	data, err := proto.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	q.queue <- &StoredMessage{Path: path, Msg: msg}
	return nil
}

// Requeue pushes an existing stored message back to the in-memory channel without duplicating the file.
func (q *PersistentQueue) Requeue(sm *StoredMessage) { q.queue <- sm }

// Ack removes the persisted file for a message once processing is complete.
func (q *PersistentQueue) Ack(sm *StoredMessage) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if sm == nil || sm.Path == "" {
		return nil
	}
	_ = os.Remove(sm.Path)
	return nil
}

// loadExisting scans the directory and enqueues any stored messages at startup.
func (q *PersistentQueue) loadExisting() error {
	return filepath.WalkDir(q.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".pb") {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		msg := &agentctl.StreamMessage{}
		if uerr := proto.Unmarshal(data, msg); uerr != nil {
			return uerr
		}
		q.queue <- &StoredMessage{Path: path, Msg: msg}
		return nil
	})
}

func (q *PersistentQueue) newFileName() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("%d-%s.pb", time.Now().UnixNano(), hex.EncodeToString(buf))
}
