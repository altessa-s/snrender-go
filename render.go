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
	"image"
	"io"
	"strconv"
	"unicode/utf8"
	"unsafe"
)

// AllPages selects every page from the inclusive starting index in PDF calls.
const AllPages = -1

// outputKind is what a render, overlay or drawing call produces.
type outputKind int

// The output kinds. The bridge's render entry point takes them as they are;
// overlayCode and drawingCode give the numbers its other entry points use.
const (
	// outputBitmap is premultiplied RGBA pixels.
	outputBitmap outputKind = iota
	// outputRaster is separate straight gray and alpha planes.
	outputRaster
	// outputPNG is one page encoded as PNG.
	outputPNG
	// outputSVG is one page as a standalone SVG.
	outputSVG
	// outputPDF is one page as a PDF.
	outputPDF
	// outputPDFRange is a range of pages as one PDF.
	outputPDFRange
)

// encoded reports whether the kind is a stream of bytes, which a writer can
// take as it is produced, rather than pixels.
func (k outputKind) encoded() bool { return k >= outputPNG }

// isPDF reports whether the kind is a PDF, which can carry a title.
func (k outputKind) isPDF() bool { return k == outputPDF || k == outputPDFRange }

// overlayCode is the number snrgo_overlay takes for the kind: 0 for a bitmap,
// 1 for PNG and 2 for a PDF of a page range.
func (k outputKind) overlayCode() C.int {
	switch k {
	case outputBitmap:
		return 0
	case outputPNG:
		return 1
	case outputPDFRange:
		return 2
	default:
		panic("snrender: no overlay output of kind " + strconv.Itoa(int(k)))
	}
}

// drawingCode is the number snrgo_drawing takes for the kind: 0 for a bitmap,
// 1 for PNG, 2 for PDF and 3 for SVG.
func (k outputKind) drawingCode() C.int {
	switch k {
	case outputBitmap:
		return 0
	case outputPNG:
		return 1
	case outputPDF:
		return 2
	case outputSVG:
		return 3
	default:
		panic("snrender: no drawing output of kind " + strconv.Itoa(int(k)))
	}
}

// renderResult holds what one render produced: the encoded bytes, a bitmap or a raster, depending
// on the output kind.
type renderResult struct {
	bytes  []byte
	bitmap *image.RGBA
	raster *Raster
}

// cOutput is the C memory one call fills in: an encoded buffer, a bitmap or
// a raster, of which a call uses at most one. The others stay zero.
type cOutput struct {
	// buffer holds encoded bytes: PNG, SVG or PDF, unless they were streamed.
	buffer C.snr_buffer
	// bitmap holds premultiplied RGBA pixels.
	bitmap C.snr_bitmap
	// raster holds separate gray and alpha planes.
	raster C.snr_raster
}

// free releases whatever C memory the call left in o. Freeing a zero member
// does nothing.
func (o *cOutput) free() {
	C.snr_buffer_free(&o.buffer)
	C.snr_bitmap_free(&o.bitmap)
	C.snr_raster_free(&o.raster)
}

// copyResult copies the output of kind into Go memory. A streamed call has
// already handed its bytes to the writer, so it keeps none.
func (o *cOutput) copyResult(kind outputKind, streamed bool) (*renderResult, error) {
	result := &renderResult{}

	var err error

	switch {
	case kind == outputBitmap:
		result.bitmap, err = copyBitmap(&o.bitmap)
	case kind == outputRaster:
		result.raster, err = copyRaster(&o.raster)
	case !streamed:
		result.bytes, err = copyBytes(unsafe.Pointer(o.buffer.bytes), uint64(o.buffer.size))
	}

	if err != nil {
		return nil, err
	}

	return result, nil
}

// start refuses a nil context, then marks the notebook as in use and returns
// its C handle. The caller releases the notebook once start succeeds.
func (n *Notebook) start(ctx context.Context) (*C.sn_notebook, error) {
	if ctx == nil {
		return nil, invalid("nil context")
	}

	return n.acquire()
}

// checkPages refuses a page outside the notebook and, for a PDF of a range,
// a count that is neither AllPages nor a positive number of pages from page
// on.
func checkPages(p *C.sn_notebook, page, count int, kind outputKind) error {
	argument := "page"
	if kind == outputPDFRange {
		argument = "first"
	}

	if page < 0 || uint64(page) >= uint64(p.page_count) {
		return invalidPage(page, argument+" out of range")
	}

	if kind == outputPDFRange && count != AllPages && (count <= 0 || uint64(count) > uint64(p.page_count)-uint64(page)) {
		return invalidPage(page, "count out of range")
	}

	return nil
}

// render renders count pages from page as the given output kind. It writes to w instead of keeping
// the bytes when w is not nil.
func (n *Notebook) render(ctx context.Context, page, count int, kind outputKind, o *Options, w io.Writer) (*renderResult, error) {
	p, err := n.start(ctx)
	if err != nil {
		return nil, err
	}

	defer n.release()

	if err := checkPages(p, page, count, kind); err != nil {
		return nil, err
	}

	request, err := o.request()
	if err != nil {
		return nil, err
	}

	var progress func(int, int)
	if o != nil {
		progress = o.Progress
	}

	c := newCall(ctx, w, progress)
	defer c.finish()

	if kind.isPDF() && o != nil && o.Title != "" {
		if !utf8.ValidString(o.Title) {
			return nil, invalid("title contains invalid UTF-8")
		}

		request.title = C.CString(o.Title)
		defer C.free(unsafe.Pointer(request.title))
	}

	var out cOutput
	// This defer runs before finish can propagate a callback panic or Goexit.
	defer out.free()

	var e C.snr_error

	status := C.snrgo_render(p, C.size_t(page), C.size_t(count), C.int(kind), &request, C.uintptr_t(c.handle), C.bool(w != nil && kind.encoded()),
		&out.buffer, &out.bitmap, &out.raster, &e)
	if err := c.resultError(status, &e); err != nil {
		return nil, err
	}

	return out.copyResult(kind, w != nil)
}

// copyRaster copies a C raster's gray and alpha planes into a Go Raster.
func copyRaster(r *C.snr_raster) (*Raster, error) {
	gray, err := copyBytes(unsafe.Pointer(r.gray), uint64(r.width)*uint64(r.height))
	if err != nil {
		return nil, err
	}

	alpha, err := copyBytes(unsafe.Pointer(r.alpha), uint64(r.width)*uint64(r.height))
	if err != nil {
		return nil, err
	}

	return &Raster{Rect: image.Rect(0, 0, int(r.width), int(r.height)), Gray: gray, Alpha: alpha}, nil
}

// copyBitmap copies a C bitmap into a Go RGBA image.
func copyBitmap(b *C.snr_bitmap) (*image.RGBA, error) {
	data, err := copyBytes(unsafe.Pointer(b.pixels), uint64(b.stride)*uint64(b.height))
	if err != nil {
		return nil, err
	}
	return &image.RGBA{Pix: data, Stride: int(b.stride), Rect: image.Rect(0, 0, int(b.width), int(b.height))}, nil
}

// Bitmap returns Go-owned premultiplied RGBA pixels, top row first.
func (n *Notebook) Bitmap(ctx context.Context, page int, o *Options) (*image.RGBA, error) {
	r, err := n.render(ctx, page, 1, outputBitmap, o, nil)
	if err != nil {
		return nil, err
	}
	return r.bitmap, nil
}

// Raster owns separate straight gray and alpha planes. Transparent gray is 255.
type Raster struct {
	Rect        image.Rectangle
	Gray, Alpha []uint8
}

// GrayImage shares the gray plane, so edits are visible in both values.
func (r *Raster) GrayImage() *image.Gray {
	return &image.Gray{Pix: r.Gray, Stride: r.Rect.Dx(), Rect: r.Rect}
}

// AlphaImage shares the alpha plane, so edits are visible in both values.
func (r *Raster) AlphaImage() *image.Alpha {
	return &image.Alpha{Pix: r.Alpha, Stride: r.Rect.Dx(), Rect: r.Rect}
}

// Raster returns Go-owned straight gray and alpha planes.
func (n *Notebook) Raster(ctx context.Context, page int, o *Options) (*Raster, error) {
	r, err := n.render(ctx, page, 1, outputRaster, o, nil)
	if err != nil {
		return nil, err
	}
	return r.raster, nil
}

// encoded renders pages as the given output kind and returns the encoded bytes.
func (n *Notebook) encoded(ctx context.Context, page, count int, kind outputKind, o *Options) ([]byte, error) {
	r, err := n.render(ctx, page, count, kind, o, nil)
	if err != nil {
		return nil, err
	}
	return r.bytes, nil
}

// PNG encodes a page as RGBA PNG.
func (n *Notebook) PNG(ctx context.Context, page int, o *Options) ([]byte, error) {
	return n.encoded(ctx, page, 1, outputPNG, o)
}

// WritePNG writes the bytes of PNG to w. Discard partial output on error.
// The writer runs on a helper goroutine and may start independent calls.
// Panic and Goexit propagate on the caller after C resources are released.
func (n *Notebook) WritePNG(ctx context.Context, w io.Writer, page int, o *Options) error {
	if w == nil {
		return invalid("nil writer")
	}
	_, err := n.render(ctx, page, 1, outputPNG, o, w)
	return err
}

// SVG embeds a lossless page image in a standalone SVG.
func (n *Notebook) SVG(ctx context.Context, page int, o *Options) ([]byte, error) {
	return n.encoded(ctx, page, 1, outputSVG, o)
}

// WriteSVG writes the bytes of SVG to w. Discard partial output on error.
// The writer runs on a helper goroutine and may start independent calls.
// Panic and Goexit propagate on the caller after C resources are released.
func (n *Notebook) WriteSVG(ctx context.Context, w io.Writer, page int, o *Options) error {
	if w == nil {
		return invalid("nil writer")
	}
	_, err := n.render(ctx, page, 1, outputSVG, o, w)
	return err
}

// PagePDF exports one page with links and optional invisible recognition.
func (n *Notebook) PagePDF(ctx context.Context, page int, o *Options) ([]byte, error) {
	return n.encoded(ctx, page, 1, outputPDF, o)
}

// WritePagePDF writes the bytes of PagePDF to w. Discard partial output on error.
// The writer runs on a helper goroutine and may start independent calls.
// Panic and Goexit propagate on the caller after C resources are released.
func (n *Notebook) WritePagePDF(ctx context.Context, w io.Writer, page int, o *Options) error {
	if w == nil {
		return invalid("nil writer")
	}
	_, err := n.render(ctx, page, 1, outputPDF, o, w)
	return err
}

// PDF exports a range; first is inclusive, count is positive or AllPages.
func (n *Notebook) PDF(ctx context.Context, first, count int, o *Options) ([]byte, error) {
	return n.encoded(ctx, first, count, outputPDFRange, o)
}

// WritePDF writes the bytes of PDF to w. Discard partial output on error.
// The writer runs on a helper goroutine and may start independent calls.
// Panic and Goexit propagate on the caller after C resources are released.
func (n *Notebook) WritePDF(ctx context.Context, w io.Writer, first, count int, o *Options) error {
	if w == nil {
		return invalid("nil writer")
	}
	_, err := n.render(ctx, first, count, outputPDFRange, o, w)
	return err
}
