package imap

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

// TestAcquireExhaustedErrorNamesUserAndAttempts pins the diagnosability of the
// retry bound: when every attempt finds the user's pool closed, the error must
// still satisfy errors.Is against ErrPoolClosed and must name whose acquire
// failed and how many attempts were spent, because that error is all a log line
// built from it will ever say.
//
// The pool is closed in place, with its entry left in the registry, which is
// exactly what a concurrent rebuild does to the pool an in-flight attempt has
// already picked. That makes exhaustion deterministic instead of a race.
func TestAcquireExhaustedErrorNamesUserAndAttempts(t *testing.T) {
	r, err := NewRegistry(Config{Host: "imap.invalid"}, RegistryOptions{IdleTimeout: -1})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Logf("registry close: %v", err)
		}
	})

	e, err := r.getOrCreate("alice", "s3cret")
	if err != nil {
		t.Fatalf("getOrCreate: %v", err)
	}
	r.release(e)
	if err := e.pool.Close(); err != nil {
		t.Fatalf("closing the pool in place: %v", err)
	}

	_, err = r.Acquire(t.Context(), "alice", "s3cret")
	if !errors.Is(err, ErrPoolClosed) {
		t.Fatalf("Acquire error = %v, want it to wrap ErrPoolClosed", err)
	}
	for _, want := range []string{"alice", strconv.Itoa(maxAcquireAttempts) + " attempts"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("exhausted Acquire error = %q, want it to name %q", err, want)
		}
	}
}
