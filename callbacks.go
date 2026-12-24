// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snrender

/*
#include "bridge.h"
*/
import "C"

import (
	"context"
	"io"
	"runtime"
	"runtime/cgo"
	"sync/atomic"
	"unsafe"
)

// call carries only an integer handle through C. Caller code runs away from
// C frames; abnormal completion is raised only after owned results are freed.
type call struct {
	ctx                   context.Context
	done                  <-chan struct{}
	cancelled             bool
	writer                io.Writer
	writeBuffer           []byte
	progress              func(int, int)
	worker                callbackRunner
	handle                cgo.Handle
	writerErr, contextErr error
	panicked, exited      bool
	panicValue            any
}

// liveHandles counts the callback handles that have been created and not yet deleted. Tests use it
// to check for leaks.
var liveHandles atomic.Int64

// newCall returns a call for ctx, w and progress. It registers a C handle only when some callback
// can be needed, that is when the context can end or there is a writer or a progress function.
func newCall(ctx context.Context, w io.Writer, progress func(int, int)) *call {
	c := &call{ctx: ctx, done: ctx.Done(), writer: w, progress: progress}
	// A nil Done channel cannot close. C can omit callbacks entirely when
	// there is also no writer or progress function to run.
	if c.done == nil && w == nil && progress == nil {
		return c
	}

	c.handle = cgo.NewHandle(c)
	liveHandles.Add(1)
	return c
}

// invoke runs fn on the callback worker and records how it ended. It returns false, without
// running fn, once an earlier callback has panicked or exited.
func (c *call) invoke(fn func()) bool {
	if c.panicked || c.exited {
		return false
	}
	result := c.worker.run(fn)
	c.panicked = result.panicked
	c.panicValue = result.panicValue
	c.exited = !result.returned && !result.panicked
	return result.returned
}

// finish deletes the call's handle and stops its worker, then raises any abnormal exit of a
// callback in the caller's goroutine.
func (c *call) finish() {
	if c.handle == 0 {
		return
	}

	c.handle.Delete()
	c.worker.stop()
	liveHandles.Add(-1)
	if c.panicked {
		panic(c.panicValue)
	}
	if c.exited {
		runtime.Goexit()
	}
}

// snrgoCancel is the callback the C library polls to ask whether the call was cancelled. It
// reports true once the context is done or a callback has failed.
//
//export snrgoCancel
func snrgoCancel(handle C.uintptr_t) C.bool {
	c := cgo.Handle(handle).Value().(*call)
	if c.cancelled || c.panicked || c.exited {
		return true
	}
	select {
	case <-c.done:
		c.cancelled = true
		c.invoke(func() { c.contextErr = c.ctx.Err() })
	default:
		return false
	}
	return C.bool(c.cancelled || c.panicked || c.exited)
}

// snrgoProgress is the callback the C library calls after each page. It passes the counts to the
// caller's progress function.
//
//export snrgoProgress
func snrgoProgress(handle C.uintptr_t, completed, total C.size_t) {
	c := cgo.Handle(handle).Value().(*call)
	if c.progress != nil {
		c.invoke(func() { c.progress(int(completed), int(total)) })
	}
}

// write passes p to the caller's writer through the worker, in pieces of at most 64 KiB. The
// writer gets a Go-owned copy that is reused once Write returns, and it must not keep the slice.
// It returns false after a writer error or an abnormal callback exit.
// The bridge supplies at most 64 KiB per callback. The writer receives a
// Go-owned copy, reused only after Write returns.
// As required by io.Writer, the writer must not retain the slice.
func (c *call) write(p []byte) bool {
	if c.writerErr != nil || c.panicked || c.exited {
		return false
	}
	if len(p) == 0 {
		return true
	}
	c.writeBuffer = append(c.writeBuffer[:0], p...)
	piece := c.writeBuffer
	if !c.invoke(func() {
		written, err := c.writer.Write(piece)
		if err != nil {
			c.writerErr = err
		} else if written != len(piece) {
			c.writerErr = io.ErrShortWrite
		}
	}) || c.writerErr != nil {
		return false
	}
	return true
}

// snrgoWrite is the callback the C library calls with output bytes. It gives the writer a Go-owned
// copy of at most 64 KiB and refuses further output after a writer error.
//
//export snrgoWrite
func snrgoWrite(handle C.uintptr_t, p *C.uint8_t, n C.size_t) C.snr_status {
	c := cgo.Handle(handle).Value().(*call)
	if uint64(n) > uint64(^uint(0)>>1) {
		c.writerErr = ErrOutOfMemory
		return C.SNRGO_REFUSED
	}
	if !c.write(unsafe.Slice((*byte)(unsafe.Pointer(p)), int(n))) {
		return C.SNRGO_REFUSED
	}
	return C.SNR_OK
}

// resultError returns the error for a finished call: the writer's own error when it refused
// output, the context error when cancelled, and otherwise the C error.
func (c *call) resultError(status C.snr_status, e *C.snr_error) error {
	if status == C.SNRGO_REFUSED && c.writerErr != nil {
		return c.writerErr
	}
	if status != C.SNR_OK {
		result := cError(status, e)
		if status == C.SNR_ERR_CANCELLED {
			result.Cause = c.contextErr
		}
		return result
	}
	if c.panicked || c.exited {
		return ErrCancelled
	}
	return nil
}

// callbackRunner reuses one goroutine for a call's cancellation, progress and output callbacks.
// Waiting for each answer keeps caller code synchronous without allowing it
// to unwind a C frame. An abnormal answer ends the worker as well.
type callbackRunner struct {
	// jobs carries each callback to the runner's goroutine; closing it ends
	// the goroutine.
	jobs chan func()
	// answers carries back how each callback ended.
	answers chan callbackResult
	// stopped is closed once the runner's goroutine has finished.
	stopped chan struct{}
}

// callbackResult is how one callback ended: whether it returned, whether it panicked, and the
// value it panicked with.
type callbackResult struct {
	// returned is true when the callback returned normally.
	returned bool
	// panicked is true when it panicked, even with a nil value under
	// GODEBUG=panicnil=1. Neither flag set means runtime.Goexit.
	panicked bool
	// panicValue is what it panicked with.
	panicValue any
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
