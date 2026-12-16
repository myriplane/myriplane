// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package controller

type CtlCallbackOnCompletion func(interface{}, error)

// Controller is an interface that abstracts the concept of a controller in Kubernetes,
// similar to Kubernetes controller patterns with a work queue and a reconcile loop.
type Controller interface {
	// Run starts the controller's worker threads.
	// Run(ctx context.Context, workers int) error

	// Enqueue adds a new item to the work queue for processing.
	Enqueue(obj interface{})

	// Reconcile is the core logic to bring the resource to the desired state.
	// Reconcile(ctx context.Context, key string) error

	Shutdown()
}
