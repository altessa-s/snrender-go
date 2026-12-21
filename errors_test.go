// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snrender_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/altessa-s/snrender-go"
)

// writerFunc is an io.Writer made from a function.
type writerFunc func([]byte) (int, error)

// Write calls f with p.
func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// TestLimitsAndOptions pins that each lowered limit or bad option makes the call fail with the
// matching sentinel.
func TestLimitsAndOptions(t *testing.T) {
	n := open(t, fixture)
	ctx := context.Background()

	tests := []struct {
		name   string
		change func(*snrender.Limits)
		want   error
	}{
		{"pixels", func(l *snrender.Limits) { l.MaximumPixels = 1 }, snrender.ErrLimit},
		{"decoded", func(l *snrender.Limits) { l.MaximumDecodedPixels = 1 }, snrender.ErrLimit},
		{"pages", func(l *snrender.Limits) { l.MaximumPages = 1 }, snrender.ErrLimit},
		{"work", func(l *snrender.Limits) { l.MaximumWork = 1 }, snrender.ErrLimit},
		{"document work", func(l *snrender.Limits) { l.MaximumDocumentWork = 1 }, snrender.ErrLimit},
		{"output", func(l *snrender.Limits) { l.MaximumOutputBytes = 1 }, snrender.ErrLimit},
		{"minimum scale", func(l *snrender.Limits) { l.MinimumScale = 2 }, snrender.ErrLimit},
		{"maximum scale", func(l *snrender.Limits) { l.MaximumScale = 0.5 }, snrender.ErrLimit},
		{"negative", func(l *snrender.Limits) { l.MaximumPixels = -1 }, snrender.ErrInvalidArgument},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l := snrender.DefaultLimits()
			tc.change(&l)

			_, e := n.PDF(ctx, 0, snrender.AllPages, &snrender.Options{Limits: l})
			if !errors.Is(e, tc.want) {
				t.Fatalf("%v, want %v", e, tc.want)
			}
		})
	}

	for _, o := range []*snrender.Options{{Scale: -1}, {Scale: math.NaN()}, {Scale: math.Inf(1)}, {Title: "a\x00b"}, {Background: &snrender.Color{Alpha: 2}}} {
		if _, e := n.PNG(ctx, 0, o); !errors.Is(e, snrender.ErrInvalidArgument) {
			t.Fatal(e)
		}
	}

	o := snrender.DefaultOptions()
	if o.Limits != snrender.DefaultLimits() {
		t.Fatal("default limits differ")
	}

	a, e := n.PNG(ctx, 0, nil)
	if e != nil {
		t.Fatal(e)
	}

	b, e := n.PNG(ctx, 0, &o)
	if e != nil || string(a) != string(b) {
		t.Fatal("defaults differ", e)
	}
}

// TestErrorsAndLifetime pins that the notebook does not retain the input it was opened from, and
// the errors the calls return after Close.
func TestErrorsAndLifetime(t *testing.T) {
	data := read(t, fixture)

	n, e := snrender.Open(data)
	if e != nil {
		t.Fatal(e)
	}

	clear(data)

	ctx := context.Background()
	if _, e = n.PNG(ctx, 0, &snrender.Options{Scale: .125}); e != nil {
		t.Fatal("input retained", e)
	}

	for _, page := range []int{-1, 99} {
		if _, e = n.PNG(ctx, page, nil); !errors.Is(e, snrender.ErrInvalidArgument) {
			t.Fatal(e)
		}
	}

	if _, e = n.PNG(nil, 0, nil); !errors.Is(e, snrender.ErrInvalidArgument) { //nolint:staticcheck // Exercise invalid context validation.
		t.Fatal(e)
	}

	if e = n.WritePNG(ctx, nil, 0, nil); !errors.Is(e, snrender.ErrInvalidArgument) {
		t.Fatal(e)
	}

	for _, count := range []int{0, -2, 99} {
		if _, e = n.PDF(ctx, 0, count, nil); !errors.Is(e, snrender.ErrInvalidArgument) {
			t.Fatal(e)
		}
	}

	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	if _, e = n.PNG(cancelled, 0, nil); !errors.Is(e, context.Canceled) || !errors.Is(e, snrender.ErrCancelled) {
		t.Fatal(e)
	}

	if e = n.Close(); e != nil {
		t.Fatal(e)
	}

	if e = n.Close(); e != nil {
		t.Fatal(e)
	}

	if _, e = n.PNG(ctx, 0, nil); !errors.Is(e, snrender.ErrClosed) {
		t.Fatal(e)
	}

	if _, e = n.PageCount(); !errors.Is(e, snrender.ErrClosed) {
		t.Fatal(e)
	}

	if _, e = n.PageGeometry(0); !errors.Is(e, snrender.ErrClosed) {
		t.Fatal(e)
	}

	var zero snrender.Notebook
	if _, e = zero.PNG(ctx, 0, nil); !errors.Is(e, snrender.ErrClosed) {
		t.Fatal(e)
	}
}

// TestWriterFailure pins that each streaming method returns the writer's own error, unwrapped,
// after one failed write.
func TestWriterFailure(t *testing.T) {
	n := open(t, fixture)
	ctx := context.Background()
	refused := errors.New("refused")

	for _, method := range []func(context.Context, io.Writer, int, *snrender.Options) error{n.WritePNG, n.WriteSVG, n.WritePagePDF} {
		calls := 0

		e := method(ctx, writerFunc(func([]byte) (int, error) { calls++; return 0, refused }), 0, &snrender.Options{Scale: .125})
		if e != refused || calls != 1 { //nolint:errorlint // The contract preserves error identity, not only errors.Is.
			t.Fatalf("%v, calls %d", e, calls)
		}

		e = method(ctx, writerFunc(func(p []byte) (int, error) { return len(p) - 1, nil }), 0, &snrender.Options{Scale: .125})
		if !errors.Is(e, io.ErrShortWrite) {
			t.Fatal(e)
		}
	}
	// A preflight limit is earlier than any refusal during PDF finalization.
	l := snrender.DefaultLimits()
	l.MaximumWork = 1

	e := n.WritePDF(ctx, writerFunc(func([]byte) (int, error) { return 0, refused }), 0, 1, &snrender.Options{Limits: l})
	if !errors.Is(e, snrender.ErrLimit) {
		t.Fatal(e)
	}
}

// TestCancellationPrecedesClosingRefusal cancels from the progress callback while the writer
// refuses its closing write, and pins that the cancellation is the error reported.
func TestCancellationPrecedesClosingRefusal(t *testing.T) {
	n := open(t, fixture)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	refused := errors.New("closing writer refusal")
	o := &snrender.Options{Scale: .125, Progress: func(completed, _ int) {
		if completed == 1 {
			cancel()
		}
	}}

	err := n.WritePDF(ctx, writerFunc(func(p []byte) (int, error) {
		if ctx.Err() != nil {
			return 0, refused
		}

		return len(p), nil
	}), 0, snrender.AllPages, o)
	if !errors.Is(err, context.Canceled) || errors.Is(err, refused) {
		t.Fatalf("first cancellation was lost: %v", err)
	}
}

// vendoredVersions answers the tag and commit of each library internal/clib/VERSION records, keyed
// by repository name.
func vendoredVersions(t *testing.T) map[string][2]string {
	t.Helper()

	data, err := os.ReadFile("internal/clib/VERSION")
	if err != nil {
		t.Fatal(err)
	}

	versions := map[string][2]string{}

	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			t.Fatalf("VERSION line %q", line)
		}

		versions[fields[0]] = [2]string{fields[1], fields[2]}
	}

	return versions
}

// TestVersionAndProgress checks the binding, library and commit versions the package reports
// against internal/clib/VERSION and that progress runs once per page.
func TestVersionAndProgress(t *testing.T) {
	v := snrender.Version()
	vendored := vendoredVersions(t)
	renderer := vendored["snrender-lib"]

	if v.Binding != "1.0.2" || v.Library != strings.TrimPrefix(renderer[0], "v") || v.RendererCommit != renderer[1] ||
		v.ReaderCommit != vendored["snnote-lib"][1] || v.DrawingReaderCommit != vendored["snspd-lib"][1] ||
		snrender.LibraryVersion != renderer[0] {
		t.Fatalf("version %+v, vendored %v", v, vendored)
	}

	n := open(t, fixture)
	completed := 0

	o := &snrender.Options{Scale: .125, Progress: func(done, total int) {
		if done != completed || total != 2 {
			t.Errorf("progress %d/%d, expected %d/2", done, total, completed)
		}

		completed++
	}}
	if _, e := n.PDF(context.Background(), 0, snrender.AllPages, o); e != nil {
		t.Fatal(e)
	}

	if completed != 3 {
		t.Fatalf("progress calls %d", completed)
	}
}

// TestErrorStatuses pins that each Status matches its sentinel with errors.Is and only that one.
func TestErrorStatuses(t *testing.T) {
	for status, sentinel := range map[snrender.Status]error{
		snrender.StatusInvalidArgument: snrender.ErrInvalidArgument,
		snrender.StatusOutOfMemory:     snrender.ErrOutOfMemory,
		snrender.StatusLimit:           snrender.ErrLimit,
		snrender.StatusUnsupported:     snrender.ErrUnsupported,
		snrender.StatusBackend:         snrender.ErrBackend,
		snrender.StatusCancelled:       snrender.ErrCancelled,
	} {
		e := &snrender.Error{Status: status, Index: 3, Message: "diagnostic"}
		if !errors.Is(e, sentinel) || status.String() == "unknown status" || e.Error() == "" {
			t.Fatal(e)
		}
	}

	for status, sentinel := range map[snrender.ParseStatus]error{
		snrender.ParseInvalidArgument:     snrender.ErrParseInvalidArgument,
		snrender.ParseOutOfMemory:         snrender.ErrParseOutOfMemory,
		snrender.ParseUnsupportedFormat:   snrender.ErrUnsupportedFormat,
		snrender.ParseUnexpectedEOF:       snrender.ErrUnexpectedEOF,
		snrender.ParseMalformed:           snrender.ErrMalformed,
		snrender.ParseImageEncoding:       snrender.ErrImageEncoding,
		snrender.ParseUnsupportedEncoding: snrender.ErrUnsupportedEncoding,
		snrender.ParseLimit:               snrender.ErrParseLimit,
	} {
		if !errors.Is(&snrender.ParseError{Status: status}, sentinel) {
			t.Fatal(status)
		}
	}

	if snrender.Status(^uint32(0)).String() != "unknown status" {
		t.Fatal("unknown status truncated")
	}
}

// TestDeadlineExceeded pins that a call under an expired deadline returns an error matching both
// context.DeadlineExceeded and ErrCancelled.
func TestDeadlineExceeded(t *testing.T) {
	n := open(t, fixture)

	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer cancel()

	if _, e := n.PNG(ctx, 0, nil); !errors.Is(e, context.DeadlineExceeded) || !errors.Is(e, snrender.ErrCancelled) {
		t.Fatal(e)
	}
}

// TestPDFInvalidUTF8Title pins that a PDF title that is not valid UTF-8 is refused with
// ErrInvalidArgument.
func TestPDFInvalidUTF8Title(t *testing.T) {
	n := open(t, fixture)

	_, err := n.PagePDF(context.Background(), 0, &snrender.Options{Title: "a\xff", Scale: .125})
	if !errors.Is(err, snrender.ErrInvalidArgument) {
		t.Fatalf("invalid UTF-8 title: got %v, want ErrInvalidArgument", err)
	}
}

// TestTypedNilErrorTargets pins that errors.Is never matches a typed nil Error, ParseError or
// DrawingParseError target.
func TestTypedNilErrorTargets(t *testing.T) {
	for _, tc := range []struct{ err, target error }{
		{snrender.ErrBackend, (*snrender.Error)(nil)},
		{snrender.ErrMalformed, (*snrender.ParseError)(nil)},
		{&snrender.DrawingParseError{Status: snrender.ParseMalformed}, (*snrender.DrawingParseError)(nil)},
	} {
		t.Run(fmt.Sprintf("%T", tc.err), func(t *testing.T) {
			if errors.Is(tc.err, tc.target) {
				t.Errorf("%v matched nil %T", tc.err, tc.target)
			}
		})
	}
}

// TestWideParseStatus pins that a ParseStatus too wide for a C int is named as unknown.
func TestWideParseStatus(t *testing.T) {
	for _, value := range []int64{1 << 32, -(1 << 32)} {
		s := snrender.ParseStatus(value)
		if int64(s) == value && s.String() != "unknown status" {
			t.Errorf("ParseStatus(%d) = %q", value, s.String())
		}
	}
}

// TestNilErrorReceivers pins that a nil *Error, *ParseError or *DrawingParseError spells a
// placeholder instead of panicking and matches no sentinel.
func TestNilErrorReceivers(t *testing.T) {
	var (
		renderErr  *snrender.Error
		parseErr   *snrender.ParseError
		drawingErr *snrender.DrawingParseError
	)

	for _, tc := range []struct {
		err  interface{ Is(error) bool }
		text string
		want string
	}{
		{renderErr, renderErr.Error(), "snrender: <nil>"},
		{parseErr, parseErr.Error(), "snrender: parse: <nil>"},
		{drawingErr, drawingErr.Error(), "snrender: drawing parse: <nil>"},
	} {
		if tc.text != tc.want {
			t.Errorf("Error() = %q, want %q", tc.text, tc.want)
		}

		for _, sentinel := range []error{snrender.ErrInvalidArgument, snrender.ErrClosed, snrender.ErrMalformed} {
			if tc.err.Is(sentinel) {
				t.Errorf("nil %T matched %v", tc.err, sentinel)
			}
		}
	}

	if renderErr.Unwrap() != nil {
		t.Error("a nil *Error unwraps to a cause")
	}
}

// TestErrorTextNamesTheStatusOnce pins that a message equal to the status phrase is not
// printed a second time, while a different message still follows the status.
func TestErrorTextNamesTheStatusOnce(t *testing.T) {
	status := snrender.StatusBackend.String()

	if got, want := (&snrender.Error{Status: snrender.StatusBackend, Message: status}).Error(), "snrender: "+status; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}

	if got, want := (&snrender.Error{Status: snrender.StatusBackend, Message: "draw"}).Error(), "snrender: "+status+": draw"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}

	parse := snrender.ParseMalformed.String()
	if got, want := (&snrender.ParseError{Status: snrender.ParseMalformed, Message: parse}).Error(), "snrender: parse: "+parse; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// TestClosedMatchesInvalidArgument pins that a call on a closed notebook matches both ErrClosed
// and ErrInvalidArgument, while another invalid-argument failure does not match ErrClosed.
func TestClosedMatchesInvalidArgument(t *testing.T) {
	n := open(t, fixture)
	ctx := context.Background()

	if _, err := n.PNG(ctx, -1, nil); !errors.Is(err, snrender.ErrInvalidArgument) || errors.Is(err, snrender.ErrClosed) {
		t.Fatalf("bad page: %v", err)
	}

	if err := n.Close(); err != nil {
		t.Fatal(err)
	}

	_, err := n.PNG(ctx, 0, nil)
	if !errors.Is(err, snrender.ErrClosed) || !errors.Is(err, snrender.ErrInvalidArgument) {
		t.Fatalf("closed notebook: %v", err)
	}

	var rendered *snrender.Error
	if !errors.As(err, &rendered) || rendered.Status != snrender.StatusInvalidArgument {
		t.Fatalf("closed notebook: %#v", err)
	}

	if errors.Is(err, snrender.ErrLimit) {
		t.Fatalf("closed notebook matches ErrLimit: %v", err)
	}
}
