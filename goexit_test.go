// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package snrender_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"testing"

	"github.com/altessa-s/snrender-go"
)

// callbackContext is a context that is already done and runs fn each time its Err is read, so that
// a test can act inside a cancellation poll.
type callbackContext struct {
	context.Context
	fn func()
}

// Done returns a closed channel.
func (c callbackContext) Done() <-chan struct{} { ch := make(chan struct{}); close(ch); return ch }

// Err runs fn and returns nil.
func (c callbackContext) Err() error { c.fn(); return nil }

// TestAbnormalCallbacks makes the writer, cancel or progress callback panic or exit on 20
// goroutines at once and pins that each call ends as expected and no handle leaks.
func TestAbnormalCallbacks(t *testing.T) {
	n := open(t, fixture)
	before := snrender.LiveHandles()

	for _, kind := range []string{"writer", "cancel", "progress"} {
		for _, panics := range []bool{false, true} {
			t.Run(kind+map[bool]string{false: "Exit", true: "Panic"}[panics], func(t *testing.T) {
				var wg sync.WaitGroup
				for range 20 {
					wg.Add(1)
					go func() {
						defer wg.Done()
						defer func() {
							p := recover()
							if panics && p != "stop" {
								t.Errorf("panic = %v", p)
							}

							if !panics && p != nil {
								t.Errorf("unexpected panic %v", p)
							}
						}()

						fn := func() {
							if panics {
								panic("stop")
							}

							runtime.Goexit()
						}
						o := &snrender.Options{Scale: .125}

						switch kind {
						case "writer":
							_ = n.WritePNG(context.Background(), writerFunc(func(p []byte) (int, error) { fn(); return len(p), nil }), 0, o)
						case "cancel":
							_, _ = n.PNG(callbackContext{context.Background(), fn}, 0, o)
						case "progress":
							o.Progress = func(int, int) { fn() }
							_, _ = n.PDF(context.Background(), 0, 1, o)
						}

						t.Error("abnormal callback returned")
					}()
				}

				wg.Wait()

				if got := snrender.LiveHandles(); got != before {
					t.Fatalf("handles %d, want %d", got, before)
				}
				// Abnormal callbacks must not leave the notebook locked or unusable.
				if _, e := n.PNG(context.Background(), 0, &snrender.Options{Scale: .125}); e != nil {
					t.Fatal(e)
				}
			})
		}
	}
}

// TestSecondWriterExit makes the writer exit on its second call and pins that the render stops and
// no handle leaks.
func TestSecondWriterExit(t *testing.T) {
	n := streamingNotebook(t)
	before := snrender.LiveHandles()
	calls := 0

	done := make(chan struct{})
	go func() {
		defer close(done)

		_ = n.WriteSVG(context.Background(), writerFunc(func(p []byte) (int, error) {
			calls++
			if calls == 2 {
				runtime.Goexit()
			}

			return len(p), nil
		}), 0, &snrender.Options{Scale: .5})

		t.Error("returned after exit")
	}()

	<-done

	if calls != 2 || snrender.LiveHandles() != before {
		t.Fatalf("calls %d, handles %d", calls, snrender.LiveHandles())
	}
}

// A child process lets Fatal fail a subtest while the outer test checks cleanup.
func TestCallbackFatal(t *testing.T) {
	if os.Getenv("SNRENDER_CALLBACK_FATAL") == "1" {
		n := open(t, fixture)
		before := snrender.LiveHandles()
		deferred := false

		ok := t.Run("callback", func(t *testing.T) {
			defer func() { deferred = true }()

			_ = n.WritePNG(context.Background(), writerFunc(func(p []byte) (int, error) { t.Fatal("callback fatal"); return len(p), nil }), 0,
				&snrender.Options{Scale: .125})
		})
		if !ok && deferred && snrender.LiveHandles() == before {
			fmt.Println("fatal cleaned up")
		}

		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestCallbackFatal$")

	cmd.Env = append(os.Environ(), "SNRENDER_CALLBACK_FATAL=1")

	out, e := cmd.CombinedOutput()
	if e == nil || !bytes.Contains(out, []byte("fatal cleaned up")) {
		t.Fatalf("child %v: %s", e, out)
	}
}

// TestCallbackNilPanic pins that a callback that panics with nil, with panicnil enabled, is raised
// again in the caller.
func TestCallbackNilPanic(t *testing.T) {
	t.Setenv("GODEBUG", "panicnil=1")
	n := open(t, fixture)
	before := snrender.LiveHandles()
	done := make(chan struct{})
	recovered := false

	go func() {
		defer close(done)

		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("panic = %v, want nil", p)
				}
			}()

			err := n.WritePNG(context.Background(), writerFunc(func([]byte) (int, error) {
				panic(nil)
			}), 0, &snrender.Options{Scale: .125})
			t.Errorf("writer panic returned %v", err)
		}()
		// Recover resumes the caller here. Goexit only runs the outer defer.
		recovered = true
	}()

	<-done

	if !recovered || snrender.LiveHandles() != before {
		t.Fatalf("caller resumed = %v, live handles = %d, want %d", recovered, snrender.LiveHandles(), before)
	}
}
