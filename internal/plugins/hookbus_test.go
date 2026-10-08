package plugins

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
)

// testArgs is the typed argument struct the bus tests dispatch with. Handlers
// record their call order and may sum into Value, which proves mutation through
// the pointer is visible to the caller.
type testArgs struct {
	Calls []string
	Value int
}

// mustRegister registers h and fails the test on error.
func mustRegister[T any](t *testing.T, b *Bus, name string, h Handler[T]) {
	t.Helper()
	if _, err := Register(b, name, h); err != nil {
		t.Fatalf("Register(%q): %v", name, err)
	}
}

func TestDispatchRunsHandlersInRegistrationOrder(t *testing.T) {
	b := NewBus()
	for _, name := range []string{"first", "second", "third"} {
		mustRegister(t, b, "test.order", func(_ context.Context, args *testArgs) Outcome {
			args.Calls = append(args.Calls, name)
			args.Value++
			return Outcome{}
		})
	}

	args := testArgs{}
	out := Dispatch(b, t.Context(), "test.order", &args)

	if out != (Outcome{}) {
		t.Fatalf("Dispatch outcome = %+v, want zero", out)
	}
	want := []string{"first", "second", "third"}
	if !slices.Equal(args.Calls, want) {
		t.Fatalf("handler order = %v, want %v", args.Calls, want)
	}
	if args.Value != 3 {
		t.Fatalf("mutated Value = %d, want 3 (mutation must be visible to the caller)", args.Value)
	}
}

func TestUnregisterStopsDispatch(t *testing.T) {
	b := NewBus()
	var calls atomic.Int64

	remove, err := Register(b, "test.remove", func(_ context.Context, _ *testArgs) Outcome {
		calls.Add(1)
		return Outcome{}
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	_ = Dispatch(b, t.Context(), "test.remove", new(testArgs))
	remove()
	_ = Dispatch(b, t.Context(), "test.remove", new(testArgs))

	if got := calls.Load(); got != 1 {
		t.Fatalf("handler calls = %d, want 1 (unregister must remove it)", got)
	}
}

func TestBreakStopsRemainingHandlers(t *testing.T) {
	b := NewBus()
	var secondCalled atomic.Bool
	mustRegister(t, b, "test.break", func(_ context.Context, args *testArgs) Outcome {
		args.Value = 1
		return Outcome{Break: true}
	})
	mustRegister(t, b, "test.break", func(_ context.Context, _ *testArgs) Outcome {
		secondCalled.Store(true)
		return Outcome{}
	})

	args := testArgs{}
	out := Dispatch(b, t.Context(), "test.break", &args)

	if !out.Break || out.Abort {
		t.Fatalf("Dispatch outcome = %+v, want Break only", out)
	}
	if secondCalled.Load() {
		t.Fatal("handler after Break ran, want dispatch stopped")
	}
	if args.Value != 1 {
		t.Fatalf("Value = %d, want 1 (mutation before Break must be kept)", args.Value)
	}
}

func TestAbortStopsRemainingHandlersAndReportsAbort(t *testing.T) {
	b := NewBus()
	var secondCalled atomic.Bool
	mustRegister(t, b, "test.abort", func(_ context.Context, _ *testArgs) Outcome {
		return Outcome{Abort: true}
	})
	mustRegister(t, b, "test.abort", func(_ context.Context, _ *testArgs) Outcome {
		secondCalled.Store(true)
		return Outcome{}
	})

	out := Dispatch(b, t.Context(), "test.abort", new(testArgs))

	if !out.Abort {
		t.Fatalf("Dispatch outcome = %+v, want Abort", out)
	}
	if secondCalled.Load() {
		t.Fatal("handler after Abort ran, want dispatch stopped")
	}
}

func TestAbortWinsOverBreak(t *testing.T) {
	b := NewBus()
	mustRegister(t, b, "test.both", func(_ context.Context, _ *testArgs) Outcome {
		return Outcome{Break: true, Abort: true}
	})

	out := Dispatch(b, t.Context(), "test.both", new(testArgs))

	if !out.Abort {
		t.Fatalf("Dispatch outcome = %+v, want Abort when both are set", out)
	}
}

func TestRegisterRejectsMismatchedArgumentType(t *testing.T) {
	b := NewBus()
	mustRegister(t, b, "test.typed", func(_ context.Context, _ *testArgs) Outcome { return Outcome{} })

	_, err := Register(b, "test.typed", func(_ context.Context, _ *int) Outcome { return Outcome{} })
	if err == nil {
		t.Fatal("Register with a different argument type succeeded, want error")
	}
}

func TestRegisterRejectsEmptyNameAndNilHandler(t *testing.T) {
	b := NewBus()
	if _, err := Register(b, "", func(_ context.Context, _ *testArgs) Outcome { return Outcome{} }); err == nil {
		t.Fatal("Register with empty name succeeded, want error")
	}
	if _, err := Register[testArgs](b, "test.nil", nil); err == nil {
		t.Fatal("Register with nil handler succeeded, want error")
	}
}

func TestDispatchUnknownHookIsNoOp(t *testing.T) {
	if out := Dispatch(NewBus(), t.Context(), "test.missing", new(testArgs)); out != (Outcome{}) {
		t.Fatalf("Dispatch unknown hook = %+v, want zero", out)
	}
	if out := Dispatch(nil, t.Context(), "test.missing", new(testArgs)); out != (Outcome{}) {
		t.Fatalf("Dispatch nil bus = %+v, want zero", out)
	}
}

// TestConcurrentRegisterAndDispatch exercises the bus under -race: registrations
// come and go while dispatches read the registry.
func TestConcurrentRegisterAndDispatch(t *testing.T) {
	b := NewBus()
	var dispatched atomic.Int64

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				remove, err := Register(b, "test.race", func(_ context.Context, _ *testArgs) Outcome {
					dispatched.Add(1)
					return Outcome{}
				})
				if err != nil {
					t.Errorf("Register: %v", err)
					return
				}
				remove()
			}
		})
	}
	for range 8 {
		wg.Go(func() {
			for range 100 {
				_ = Dispatch(b, t.Context(), "test.race", new(testArgs))
			}
		})
	}
	wg.Wait()

	if dispatched.Load() == 0 {
		t.Log("no handler observed a dispatch during the race window")
	}
}

// TestHandlerMutatesRegistryDuringDispatch pins the documented re-entrancy
// guarantee: a handler running inside a dispatch may register a new handler on
// the same bus and unregister itself, without deadlocking. Handlers run outside
// the bus lock, so the mutation takes effect for the *next* dispatch while the
// dispatch in progress keeps the snapshot it started with.
func TestHandlerMutatesRegistryDuringDispatch(t *testing.T) {
	b := NewBus()

	var removeFirst func()
	removeFirst, err := Register(b, "test.reentrant", func(_ context.Context, args *testArgs) Outcome {
		args.Calls = append(args.Calls, "first")
		if _, err := Register(b, "test.reentrant", func(_ context.Context, args *testArgs) Outcome {
			args.Calls = append(args.Calls, "second")
			return Outcome{}
		}); err != nil {
			t.Errorf("Register during dispatch: %v", err)
		}
		removeFirst()
		return Outcome{}
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	first := testArgs{}
	Dispatch(b, t.Context(), "test.reentrant", &first)
	if want := []string{"first"}; !slices.Equal(first.Calls, want) {
		t.Errorf("first dispatch calls = %v, want %v (snapshot taken at start)", first.Calls, want)
	}

	second := testArgs{}
	Dispatch(b, t.Context(), "test.reentrant", &second)
	if want := []string{"second"}; !slices.Equal(second.Calls, want) {
		t.Errorf("second dispatch calls = %v, want %v (mid-dispatch registration must persist)", second.Calls, want)
	}
}
