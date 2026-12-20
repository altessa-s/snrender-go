// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

//go:build cgo && (darwin || linux || windows)

package snrender

import "unsafe"

// borrowedBytes is valid only while the C allocation is live.
func borrowedBytes(p unsafe.Pointer, n uint64) ([]byte, error) {
	if n > uint64(^uint(0)>>1) {
		return nil, &Error{Status: StatusOutOfMemory, Message: "result exceeds Go slice capacity"}
	}

	return unsafe.Slice((*byte)(p), int(n)), nil
}

// copyBytes copies n bytes at p into a new Go slice.
func copyBytes(p unsafe.Pointer, n uint64) ([]byte, error) {
	data, err := borrowedBytes(p, n)
	return append([]byte(nil), data...), err
}

// callbackRunner reuses one goroutine for a call's cancellation, progress and output callbacks.
// Waiting for each answer keeps caller code synchronous without allowing it
// to unwind a C frame. An abnormal answer ends the worker as well.
type callbackRunner struct {
	jobs    chan func()
	answers chan callbackResult
	stopped chan struct{}
}

// callbackResult is how one callback ended: whether it returned, whether it panicked, and the
// value it panicked with.
type callbackResult struct {
	returned, panicked bool
	panicValue         any
}

// run runs fn on the runner's goroutine, starting it on first use, and returns how fn ended.
func (r *callbackRunner) run(fn func()) callbackResult {
	if r.jobs == nil {
		r.jobs = make(chan func())
		r.answers = make(chan callbackResult)

		r.stopped = make(chan struct{})
		go func() {
			defer close(r.stopped)

			var failure callbackResult

			finished := false
			defer func() {
				if !finished {
					r.answers <- failure
				}
			}()

			func() {
				defer func() { failure.panicValue = recover() }()

				for fn := range r.jobs {
					fn()
					fn = nil //nolint:ineffassign // Release borrowed captures before answering.

					r.answers <- callbackResult{returned: true}
				}

				finished = true
			}()
			// Recovery resumes here even for panic(nil). Goexit skips this line.
			failure.panicked = !finished
		}()
	}

	r.jobs <- fn

	return <-r.answers
}

// stop ends the runner's goroutine and waits for it to finish.
func (r *callbackRunner) stop() {
	if r.jobs != nil {
		close(r.jobs)
		<-r.stopped
	}
}
