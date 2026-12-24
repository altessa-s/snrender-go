// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snrender

/*
#include "bridge.h"

void snrgo_log_install(void);
*/
import "C"

import (
	"strconv"
	"sync"
	"sync/atomic"
)

// LogLevel is how much a diagnostic line matters: a piece of the page was
// lost, or an unknown format detail was skipped.
type LogLevel int

// The log levels.
const (
	LogDebug LogLevel = iota
	LogError
	LogWarning
)

// String names the level and retains unknown numbers in its fallback.
func (l LogLevel) String() string {
	if l == LogError {
		return "error"
	}
	if l == LogDebug {
		return "debug"
	}
	if l == LogWarning {
		return "warning"
	}
	return "log_level(" + strconv.Itoa(int(l)) + ")"
}

// logHandler is what the C sink calls through. Read on whichever thread is
// rendering and swapped by SetLogger, hence atomic; nil drops every line.
var logHandler atomic.Pointer[func(LogLevel, string)]

// logInstall installs the C sinks of the three embedded libraries once per
// process. Each C library retains every distinct sink/context pair it is given for the life of the process;
// one install is all that is needed, so the sink stays installed and the Go
// handler decides whether a line is delivered. If the first installation
// fails to allocate, logging stays disabled for the process: the C API
// reports no installation result and sync.Once does not retry.
var logInstall sync.Once

// SetLogger receives diagnostics from all embedded libraries for the whole
// process; nil goes back to silence, which is the default. It may be called
// at any time, from any goroutine.
//
// Each line is handed to the handler on a separate goroutine while the call
// that produced it waits inside C, and the call goes on once the handler
// returns. Concurrent calls may call the handler concurrently, so it must
// synchronize shared state. A handler that panics or exits with
// runtime.Goexit loses only that line; the call continues normally. The
// call waits for the handler to return, so a handler must not wait for that
// call. A line goes to the handler that was set when C produced it, so a
// line already in flight may still be delivered after SetLogger, SetLogger(nil)
// included, returns.
//
// Once a logger has been set, the C sink stays installed even while the
// handler is nil: the C library still formats its lines, a few dozen bytes
// each, built only where something was lost or unknown, and the Go side
// drops them.
//
// Nothing in a message is a secret: every value is a count, a block type or a
// raw style number, never the page's writing, text or file names.
func SetLogger(handler func(level LogLevel, message string)) {
	if handler == nil {
		logHandler.Store(nil)
		return
	}
	logHandler.Store(&handler)
	logInstall.Do(func() {
		C.snrgo_log_install()
	})
}

// snrgoLog is the callback the C library calls for each log line. It passes the line to the
// installed logger.
//
//export snrgoLog
func snrgoLog(level C.int, message *C.char) {
	handler := logHandler.Load()
	if handler == nil {
		return
	}
	line := C.GoString(message)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = recover() }()
		(*handler)(LogLevel(level), line)
	}()
	<-done
}
