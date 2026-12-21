// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snrender

/*
#include "bridge.h"
*/
import "C"

// Status is a renderer result code. Reader failures retain their own code in ParseError.
type Status uint32

// Renderer statuses mirror the C ABI.
const (
	StatusOK Status = iota
	StatusInvalidArgument
	StatusOutOfMemory
	StatusLimit
	StatusUnsupported
	StatusBackend
	StatusCancelled
)

// String uses the linked library's diagnostics, including its unknown-code fallback.
func (s Status) String() string { return C.GoString(C.snr_status_string(C.snr_status(s))) }

// Error retains the library diagnostic and zero-based page index.
type Error struct {
	Status  Status
	Index   uint64
	Message string
	Cause   error

	// closed marks ErrClosed, so that only ErrClosed itself matches it as a
	// target, while ErrClosed still matches ErrInvalidArgument.
	closed bool
}

// Error returns the text of the error, with its message when there is one
// that does not just repeat the status phrase. A nil *Error reads
// "snrender: <nil>".
func (e *Error) Error() string {
	if e == nil {
		return "snrender: <nil>"
	}

	status := e.Status.String()
	if e.Message == "" || e.Message == status {
		return "snrender: " + status
	}

	return "snrender: " + status + ": " + e.Message
}

// Unwrap preserves context and output errors for errors.Is. A nil *Error
// wraps nothing.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}

	return e.Cause
}

// Is compares renderer statuses without depending on diagnostic wording.
// ErrClosed matches only a closed-notebook error, which also matches
// ErrInvalidArgument. A nil *Error, on either side, matches nothing.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok || t == nil || e == nil {
		return false
	}

	return t.Status == e.Status && (!t.closed || e.closed)
}

// Sentinels distinguish the renderer's failure classes.
var (
	ErrInvalidArgument = &Error{Status: StatusInvalidArgument}
	ErrOutOfMemory     = &Error{Status: StatusOutOfMemory}
	ErrLimit           = &Error{Status: StatusLimit}
	ErrUnsupported     = &Error{Status: StatusUnsupported}
	ErrBackend         = &Error{Status: StatusBackend}
	ErrCancelled       = &Error{Status: StatusCancelled}
	// ErrClosed is what a closed or nil Notebook answers with. It has the
	// invalid-argument status, so it also matches ErrInvalidArgument, as a
	// closed handle does in the rm* bindings.
	ErrClosed = &Error{Status: StatusInvalidArgument, Message: "notebook is closed", closed: true}
)

// invalid returns an invalid-argument Error with message.
func invalid(message string) error { return &Error{Status: StatusInvalidArgument, Message: message} }

// invalidPage returns an invalid-argument Error with message that names page, clamped at 0.
func invalidPage(page int, message string) error {
	return &Error{Status: StatusInvalidArgument, Index: uint64(max(page, 0)), Message: message}
}

// cError converts a C status and error record to an Error.
func cError(status C.snr_status, e *C.snr_error) *Error {
	return &Error{Status: Status(status), Index: uint64(e.index), Message: C.GoString(&e.message[0])}
}

// ParseStatus is a status from the embedded reader, kept separate from Status.
type ParseStatus int

// Reader statuses retain their independent C ABI values.
const (
	ParseOK ParseStatus = iota
	ParseInvalidArgument
	ParseOutOfMemory
	ParseUnsupportedFormat
	ParseUnexpectedEOF
	ParseMalformed
	ParseImageEncoding
	ParseUnsupportedEncoding
	ParseLimit
)

// ParseError reports a reader failure and its format offset or count.
type ParseError struct {
	Status  ParseStatus
	Value   uint64
	Message string
}

// String uses the reader's diagnostic names, including unknown statuses.
func (s ParseStatus) String() string {
	status := C.sn_status(s)
	if ParseStatus(status) != s {
		return "unknown status"
	}
	return C.GoString(C.sn_status_string(status))
}

// Error returns the text of the error, with its message when there is one
// that does not just repeat the status phrase. A nil *ParseError reads
// "snrender: parse: <nil>".
func (e *ParseError) Error() string {
	if e == nil {
		return "snrender: parse: <nil>"
	}

	status := e.Status.String()
	if e.Message == "" || e.Message == status {
		return "snrender: parse: " + status
	}

	return "snrender: parse: " + status + ": " + e.Message
}

// Is matches a reader status, and common renderer failure classes where applicable.
// A nil *ParseError matches nothing.
func (e *ParseError) Is(target error) bool {
	if e == nil {
		return false
	}

	if t, ok := target.(*ParseError); ok {
		return t != nil && e.Status == t.Status
	}

	switch e.Status {
	case ParseInvalidArgument:
		return target == ErrInvalidArgument
	case ParseOutOfMemory:
		return target == ErrOutOfMemory
	case ParseLimit:
		return target == ErrLimit
	case ParseUnsupportedFormat, ParseUnsupportedEncoding, ParseImageEncoding:
		return target == ErrUnsupported
	}
	return false
}

// Reader sentinels preserve each distinct parse failure.
var (
	ErrParseInvalidArgument = &ParseError{Status: ParseInvalidArgument}
	ErrParseOutOfMemory     = &ParseError{Status: ParseOutOfMemory}
	ErrUnsupportedFormat    = &ParseError{Status: ParseUnsupportedFormat}
	ErrUnexpectedEOF        = &ParseError{Status: ParseUnexpectedEOF}
	ErrMalformed            = &ParseError{Status: ParseMalformed}
	ErrImageEncoding        = &ParseError{Status: ParseImageEncoding}
	ErrUnsupportedEncoding  = &ParseError{Status: ParseUnsupportedEncoding}
	ErrParseLimit           = &ParseError{Status: ParseLimit}
)

// errTooLarge answers a count or a length C states and a Go int cannot hold.
// No Go value of that size can be allocated, so it is reported the way a
// failed allocation is.
func errTooLarge(what string) error {
	return &Error{Status: StatusOutOfMemory, Message: what + " too large for a Go int"}
}
