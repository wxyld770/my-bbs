package handler

import (
	"context"
	"testing"
	"time"
)

func TestRecoveryDispatcherBoundedAndStops(t *testing.T) {
	started := make(chan struct{}, recoveryWorkers)
	d := newRecoveryDispatcher(func(ctx context.Context, _, _, _, _ string) error {
		started <- struct{}{}
		<-ctx.Done()
		return nil
	})
	h := &UserHandler{recovery: d}
	t.Cleanup(h.CloseRecovery)

	for range recoveryWorkers {
		if !d.enqueue(recoveryJob{}) {
			t.Fatal("initial request rejected")
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("worker did not start")
		}
	}
	for range recoveryQueueSize {
		if !d.enqueue(recoveryJob{}) {
			t.Fatal("queue rejected job before reaching capacity")
		}
	}
	if d.enqueue(recoveryJob{}) {
		t.Fatal("queue admitted job beyond capacity")
	}
	h.CloseRecovery()
	if d.enqueue(recoveryJob{}) {
		t.Fatal("shutdown queue admitted a job")
	}
	if len(started) != 0 {
		t.Fatal("pending work ran after cancellation")
	}
}
