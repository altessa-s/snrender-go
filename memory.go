// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

//go:build cgo && (darwin || linux || windows)

package snrender

import (
	"math"
	"unsafe"
)

// borrowedBytes answers a Go slice over n bytes of C memory at p, without
// copying. It is valid only while the C allocation is live.
func borrowedBytes(p unsafe.Pointer, n uint64) ([]byte, error) {
	if n > math.MaxInt {
		return nil, errTooLarge("result")
	}

	return unsafe.Slice((*byte)(p), int(n)), nil
}

// copyBytes copies n bytes at p into a new Go slice. An empty result, n of
// zero, answers a nil slice, and so does a refused size; callers hand the
// result on as it is, so an empty output reaches the user as nil. This
// differs from rmdoc-go's goBytes, which answers an empty non-nil slice, and
// is kept as public behaviour.
func copyBytes(p unsafe.Pointer, n uint64) ([]byte, error) {
	data, err := borrowedBytes(p, n)
	return append([]byte(nil), data...), err
}
