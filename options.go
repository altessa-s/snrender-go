// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snrender

/*
#include "bridge.h"
*/
import "C"

import (
	"math"
	"strings"
)

// Color is straight sRGB and coverage, with finite channels in [0,1].
type Color struct{ Red, Green, Blue, Alpha float64 }

// Limits bounds one rendering call. Zero fields select library defaults.
// Counts and per-page work use int, matching size_t without narrowing on supported
// platforms. Cumulative document work uses uint64, matching the C uint64_t.
type Limits struct {
	MaximumPixels, MaximumDecodedPixels, MaximumPages, MaximumWork, MaximumOutputBytes int
	MaximumDocumentWork                                                                uint64
	MinimumScale, MaximumScale                                                         float64
}

// DefaultLimits reads the defaults from the linked C library.
func DefaultLimits() Limits { return goLimits(C.snr_limits_default()) }

// goLimits converts C limits to a Limits value.
func goLimits(l C.snr_limits) Limits {
	return Limits{
		MaximumPixels: int(l.maximum_pixels), MaximumDecodedPixels: int(l.maximum_decoded_pixels), MaximumPages: int(l.maximum_pages),
		MaximumWork: int(l.maximum_work), MaximumOutputBytes: int(l.maximum_output_bytes), MaximumDocumentWork: uint64(l.maximum_document_work),
		MinimumScale: float64(l.minimum_scale), MaximumScale: float64(l.maximum_scale),
	}
}

// Options controls composition. Nil and the zero value select C defaults.
// Limits and Background are copied for the call; callers must not mutate them during it.
type Options struct {
	Scale              float64 // Zero selects the library default.
	HideBackground     bool    // Hides the stored template, not the canvas color.
	DisableRecognition bool    // Disables existing recognition; no OCR is performed.
	// StrictImages aborts on damaged image layers instead of skipping them.
	StrictImages bool
	Background   *Color // Nil selects white for notebooks, transparent for marks.
	Limits       Limits
	Title        string                     // Empty selects the library's PDF title.
	Progress     func(completed, total int) // Runs synchronously on the callback worker.
}

// DefaultOptions reads defaults without sharing mutable limit storage.
func DefaultOptions() Options {
	return goOptions(C.snr_options_default())
}

// goOptions converts C options to an Options value.
func goOptions(c C.snr_options) Options {
	l := goLimits(c.limits)
	o := Options{Scale: float64(c.scale), HideBackground: !bool(c.include_background), DisableRecognition: !bool(c.recognition),
		StrictImages: bool(c.strict_images), Limits: l}
	if c.has_background {
		o.Background = &Color{float64(c.background.red), float64(c.background.green), float64(c.background.blue), float64(c.background.alpha)}
	}
	return o
}

// request converts the options to their C layout, refusing a title with a NUL byte and values that
// are negative or do not fit.
func (o *Options) request() (C.snr_options, error) {
	c := C.snr_options_default()
	if o == nil {
		return c, nil
	}
	if strings.ContainsRune(o.Title, 0) {
		return c, invalid("title contains NUL")
	}
	if o.Scale != 0 {
		c.scale = C.double(o.Scale)
	}
	if o.HideBackground {
		c.include_background = false
	}
	if o.DisableRecognition {
		c.recognition = false
	}
	c.strict_images = C.bool(o.StrictImages)
	if b := o.Background; b != nil {
		c.has_background = true
		c.background = C.snr_color{red: C.double(b.Red), green: C.double(b.Green), blue: C.double(b.Blue), alpha: C.double(b.Alpha)}
	}
	l := o.Limits
	for _, field := range []struct {
		value  int
		target *C.size_t
		name   string
	}{
		{l.MaximumPixels, &c.limits.maximum_pixels, "Limits.MaximumPixels"},
		{l.MaximumDecodedPixels, &c.limits.maximum_decoded_pixels, "Limits.MaximumDecodedPixels"},
		{l.MaximumPages, &c.limits.maximum_pages, "Limits.MaximumPages"},
		{l.MaximumWork, &c.limits.maximum_work, "Limits.MaximumWork"},
		{l.MaximumOutputBytes, &c.limits.maximum_output_bytes, "Limits.MaximumOutputBytes"},
	} {
		value, err := sizeLimit(field.value, *field.target, field.name)
		if err != nil {
			return c, err
		}
		*field.target = value
	}
	if l.MaximumDocumentWork != 0 {
		c.limits.maximum_document_work = C.uint64_t(l.MaximumDocumentWork)
	}

	if err := scaleLimit(l.MinimumScale, &c.limits.minimum_scale, "Limits.MinimumScale"); err != nil {
		return c, err
	}

	if err := scaleLimit(l.MaximumScale, &c.limits.maximum_scale, "Limits.MaximumScale"); err != nil {
		return c, err
	}

	return c, nil
}

// scaleLimit stores a scale limit in target, keeping target's default when
// value is 0, and refuses a NaN, infinite or negative value under name.
func scaleLimit(value float64, target *C.double, name string) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return invalid(name + " must be finite and nonnegative")
	}

	if value != 0 {
		*target = C.double(value)
	}

	return nil
}

// sizeLimit converts a limit to a C size, using fallback when value is 0 and refusing a negative
// or oversize value under name.
func sizeLimit(value int, fallback C.size_t, name string) (C.size_t, error) {
	if value < 0 {
		return 0, invalid(name + " must not be negative")
	}
	if uint64(value) > uint64(^C.size_t(0)) {
		return 0, invalid(name + " does not fit size_t")
	}
	if value == 0 {
		return fallback, nil
	}
	return C.size_t(value), nil
}
