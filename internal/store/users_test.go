package store

import (
	"sync"
	"testing"
)

// TestEnsureUserConcurrentLoginsShareOneRow proves the upsert is safe under the
// race a burst of logins for one account creates: every caller gets the same id
// and the table holds exactly one row.
func TestEnsureUserConcurrentLoginsShareOneRow(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	const callers = 8
	ids := make([]int64, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() { ids[i], errs[i] = st.EnsureUser(ctx, "alice@example.org") })
	}
	wg.Wait()

	var want int64
	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("EnsureUser caller %d: %v", i, errs[i])
		}
		if ids[i] == 0 {
			t.Fatalf("EnsureUser caller %d returned id 0", i)
		}
		if i == 0 {
			want = ids[i]
			continue
		}
		if ids[i] != want {
			t.Errorf("EnsureUser caller %d id = %d, want %d (stable)", i, ids[i], want)
		}
	}

	var rows int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE username = $1`, "alice@example.org").Scan(&rows); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if rows != 1 {
		t.Errorf("users rows = %d, want 1", rows)
	}
}

// TestEnsureUserIsIdempotent pins that a second login for an existing account
// reuses the row rather than failing on the UNIQUE constraint.
func TestEnsureUserIsIdempotent(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	first, err := st.EnsureUser(ctx, "bob@example.org")
	if err != nil {
		t.Fatalf("first EnsureUser: %v", err)
	}
	second, err := st.EnsureUser(ctx, "bob@example.org")
	if err != nil {
		t.Fatalf("second EnsureUser: %v", err)
	}
	if first != second {
		t.Errorf("id = %d then %d, want the same id", first, second)
	}

	u, err := st.GetUser(ctx, first)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if u.Username != "bob@example.org" {
		t.Errorf("Username = %q, want %q", u.Username, "bob@example.org")
	}
}
