package graph

import "time"

// SetBatchWait lets a test make the loaders gather for long enough that a loaded machine cannot split a batch.
func SetBatchWait(d time.Duration) (restore func()) {
	old := batchWait
	batchWait = d
	return func() { batchWait = old }
}
