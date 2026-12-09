// Package conformance is the cross-driver behaviour contract for the storage
// seam: one table of cases, run against every backend, so the Postgres and
// SQLite implementations cannot silently diverge. It is the centrepiece of the
// dual-backend decision (docs/research/sqlite-backend-study.md, Option C).
//
// The suite is driven through the seam interfaces (storage.UserStore,
// storage.SessionStore, cache.EnvelopeStore, …) rather than a
// *storage.Backend, so a Postgres invocation can point the repositories at a
// private schema through CREATE SCHEMA + search_path exactly as
// tests/integration does, while the SQLite invocation runs hermetically against
// a temp file in CI.
//
// A case returns the first divergence it observes as an error rather than
// calling testing.T directly, so the same case function can be run against a
// deliberately broken store to prove the suite can fail (see the invocation
// tests). Run is the only testing-aware entry point.
package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/session"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// Backend names a Store's driver. Every case asserts one answer for both
// drivers, so no case reads it today; it is set by each driver's invocation and
// is kept for a future case that has to branch on a documented divergence.
const (
	BackendPostgres = "postgres"
	BackendSQLite   = "sqlite"
)

// Store is the whole seam the suite exercises. Every field is one of the
// consumer interfaces, so the suite never names a driver.
type Store struct {
	// Backend is the driver behind the repositories: BackendPostgres or
	// BackendSQLite.
	Backend       string
	Users         storage.UserStore
	Failures      storage.FailureStore
	Sessions      storage.SessionStore
	Settings      storage.SettingsStore
	CalendarPrefs storage.CalendarPrefStore
	Identities    storage.IdentityStore
	Index         cache.IndexStore
	Envelopes     cache.EnvelopeStore
	Render        storage.RenderStore
}

// Case is one named behavioural contract check. Check returns a non-nil error
// describing the first divergence, or nil when the driver conforms.
type Case struct {
	Name  string
	Check func(ctx context.Context, s Store) error
}

// flag bits mirroring internal/imap's FlagSeen and FlagFlagged, so the search
// and flag cases exercise the same bitmask the server stores.
const (
	flagSeen    int32 = 1 << 0
	flagFlagged int32 = 1 << 3
)

// Cases returns the contract, in a fixed order. The invocation tests run them
// all with Run.
func Cases() []Case {
	return []Case{
		{"user_upsert_and_lookup", caseUserUpsertAndLookup},
		{"session_create_and_get", caseSessionCreateAndGet},
		{"session_touch_and_cap", caseSessionTouchAndCap},
		{"session_expire_and_purge", caseSessionExpireAndPurge},
		{"session_delete_is_idempotent", caseSessionDeleteIsIdempotent},
		{"rate_limit_windows_and_concurrency", caseRateLimitWindowsAndConcurrency},
		{"rate_limit_release_is_atomic", caseRateLimitReleaseIsAtomic},
		{"settings_default_and_replace", caseSettingsDefaultAndReplace},
		{"calendar_pref_upsert_is_a_single_row", caseCalendarPrefUpsertIsASingleRow},
		{"identities_round_trip_and_unique_violation", caseIdentitiesRoundTripAndUniqueViolation},
		{"render_cache_round_trip_and_invalidation", caseRenderCacheRoundTripAndInvalidation},
		{"render_cache_follows_envelope_deletion", caseRenderCacheFollowsEnvelopeDeletion},
		{"render_cache_age_bound", caseRenderCacheAgeBound},
		{"mailbox_index_upsert_is_idempotent", caseMailboxIndexUpsertIsIdempotent},
		{"mailbox_index_invalidate_drops_the_row", caseMailboxIndexInvalidateDropsTheRow},
		{"envelope_upsert_is_idempotent", caseEnvelopeUpsertIsIdempotent},
		{"envelope_upsert_batch_is_idempotent", caseEnvelopeUpsertBatchIsIdempotent},
		{"envelope_list_order_and_null_internaldate", caseEnvelopeListOrderAndNullInternalDate},
		{"envelope_list_filtered_text_flags_and_count", caseEnvelopeListFilteredTextFlagsAndCount},
		{"envelope_list_filtered_page_one_pass", caseEnvelopeListFilteredPageOnePass},
		{"envelope_set_flag_delete_and_mailbox_wipe", caseEnvelopeSetFlagDeleteAndMailboxWipe},
		{"envelope_set_snippet_survives_upsert", caseEnvelopeSetSnippetSurvivesUpsert},
		{"envelope_set_snippet_writes_only_on_change", caseEnvelopeSetSnippetWritesOnlyOnChange},
		{"envelope_set_flags_batch", caseEnvelopeSetFlagsBatch},
		{"list_and_search_reject_invalid_paging", caseListAndSearchRejectInvalidPaging},
		{"search_matches_subject_from_to", caseSearchMatchesSubjectFromTo},
		{"search_date_range", caseSearchDateRange},
		{"search_flags", caseSearchFlags},
		{"search_scopes_to_mailbox_and_uidvalidity", caseSearchScopesToMailboxAndUIDValidity},
		{"search_all_spans_mailboxes_with_folder_attribution", caseSearchAllSpansMailboxesWithFolderAttribution},
		{"search_partial_word_matches", caseSearchPartialWordMatches},
		{"search_address_span_matches_single_address", caseSearchAddressSpanMatchesSingleAddress},
		{"mailbox_index_record_expunged_clamps_at_zero", caseMailboxIndexRecordExpungedClampsAtZero},
	}
}

// Run executes every case against s as a subtest. Cases are not parallel: the
// suite shares one store, and a maintenance-style call (PurgeExpired) is
// global, so a serial run is the honest contract.
func Run(t *testing.T, s Store) {
	t.Helper()
	cases := Cases()
	t.Logf("running %d conformance cases", len(cases))
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if err := c.Check(t.Context(), s); err != nil {
				t.Error(err)
			}
		})
	}
}

// ensureUser resolves the id of username, failing if the backend cannot.
func ensureUser(ctx context.Context, s Store, username string) (int64, error) {
	id, err := s.Users.EnsureUser(ctx, username)
	if err != nil {
		return 0, fmt.Errorf("ensure user %q: %w", username, err)
	}
	if id == 0 {
		return 0, fmt.Errorf("ensure user %q returned id 0", username)
	}
	return id, nil
}

func caseUserUpsertAndLookup(ctx context.Context, s Store) error {
	const username = "conformance-users@example.org"
	first, err := s.Users.EnsureUser(ctx, username)
	if err != nil {
		return fmt.Errorf("EnsureUser: %w", err)
	}
	second, err := s.Users.EnsureUser(ctx, username)
	if err != nil {
		return fmt.Errorf("second EnsureUser: %w", err)
	}
	if first != second {
		return fmt.Errorf("EnsureUser returned id %d then %d for the same account; the upsert must be idempotent", first, second)
	}
	u, err := s.Users.GetUser(ctx, first)
	if err != nil {
		return fmt.Errorf("GetUser(%d): %w", first, err)
	}
	if u.ID != first || u.Username != username {
		return fmt.Errorf("GetUser = %+v, want id %d, username %q", u, first, username)
	}
	// An unknown id must error. The suite deliberately does not assert which
	// sentinel (pgx.ErrNoRows vs sql.ErrNoRows): the seam does not define a
	// shared one, and pinning a dialect here would be a false divergence.
	if _, err := s.Users.GetUser(ctx, first+1_000_000); err == nil {
		return fmt.Errorf("GetUser(unknown id) returned no error")
	}
	return nil
}

// sessionFor builds an unexpired session for userID. ExpiresAt is a whole
// second so it round-trips exactly on both drivers (SQLite stores unix
// seconds).
func sessionFor(id string, userID int64, expires time.Time) session.Session {
	return session.Session{
		ID:                id,
		UserID:            userID,
		EncryptedPassword: []byte("sealed-secret"),
		KeyID:             "key-1",
		CSRFToken:         "csrf-" + id,
		IP:                netip.MustParseAddr("192.0.2.77"),
		UserAgent:         "conformance-agent",
		ExpiresAt:         expires,
	}
}

func caseSessionCreateAndGet(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-session@example.org")
	if err != nil {
		return err
	}
	expires := time.Now().Truncate(time.Second).Add(time.Hour)
	in := sessionFor("conformance-session-1", userID, expires)

	created, err := s.Sessions.Create(ctx, in)
	if err != nil {
		return fmt.Errorf("Create: %w", err)
	}
	if created.ID != in.ID {
		return fmt.Errorf("Create returned id %q, want %q", created.ID, in.ID)
	}
	if created.CreatedAt.IsZero() {
		return fmt.Errorf("Create returned a zero CreatedAt; the database must assign it")
	}
	if created.LastSeen.IsZero() {
		return fmt.Errorf("Create returned a zero LastSeen; the database must assign it")
	}
	now := time.Now()
	for name, ts := range map[string]time.Time{"CreatedAt": created.CreatedAt, "LastSeen": created.LastSeen} {
		if ts.Before(now.Add(-time.Minute)) || ts.After(now.Add(time.Minute)) {
			return fmt.Errorf("Create %s = %v, want roughly now", name, ts)
		}
	}

	got, err := s.Sessions.Get(ctx, in.ID)
	if err != nil {
		return fmt.Errorf("Get: %w", err)
	}
	if got.UserID != userID || got.KeyID != in.KeyID || got.CSRFToken != in.CSRFToken || got.UserAgent != in.UserAgent {
		return fmt.Errorf("session = %+v, want the stored identity fields", got)
	}
	if got.IP != in.IP {
		return fmt.Errorf("session IP = %v, want %v", got.IP, in.IP)
	}
	if !bytes.Equal(got.EncryptedPassword, in.EncryptedPassword) {
		return fmt.Errorf("session EncryptedPassword = %q, want %q", got.EncryptedPassword, in.EncryptedPassword)
	}
	if !got.ExpiresAt.Equal(in.ExpiresAt) {
		return fmt.Errorf("session ExpiresAt = %v, want %v", got.ExpiresAt, in.ExpiresAt)
	}
	if _, err := s.Sessions.Get(ctx, "conformance-missing-session"); !errors.Is(err, session.ErrNotFound) {
		return fmt.Errorf("Get(unknown) error = %v, want session.ErrNotFound", err)
	}
	return nil
}

func caseSessionTouchAndCap(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-cap@example.org")
	if err != nil {
		return err
	}
	expires := time.Now().Truncate(time.Second).Add(time.Hour)
	for _, id := range []string{"conformance-cap-old", "conformance-cap-new"} {
		if _, err := s.Sessions.Create(ctx, sessionFor(id, userID, expires)); err != nil {
			return fmt.Errorf("create session %s: %w", id, err)
		}
	}
	// Timestamps have one-second resolution on SQLite, so sleep past a second
	// before touching: the touch must move old's last_seen past new's creation
	// time for the cap's eviction order to prove Touch actually advanced it.
	time.Sleep(1100 * time.Millisecond)
	if err := s.Sessions.Touch(ctx, "conformance-cap-old"); err != nil {
		return fmt.Errorf("Touch: %w", err)
	}
	deleted, err := s.Sessions.CapSessionsPerUser(ctx, userID, 1, "")
	if err != nil {
		return fmt.Errorf("CapSessionsPerUser: %w", err)
	}
	if deleted != 1 {
		return fmt.Errorf("CapSessionsPerUser deleted %d sessions, want 1", deleted)
	}
	if _, err := s.Sessions.Get(ctx, "conformance-cap-old"); err != nil {
		return fmt.Errorf("the most recently seen session was evicted: %w", err)
	}
	if _, err := s.Sessions.Get(ctx, "conformance-cap-new"); !errors.Is(err, session.ErrNotFound) {
		return fmt.Errorf("Get(stale session) error = %v, want session.ErrNotFound", err)
	}

	// A named keepID survives the cap even when it is the least recently seen
	// session, which is what the server relies on: the cap runs right after a
	// login, so the newest row can tie with an older one and lose the
	// tie-break. Old was touched above, so it is now the most recently seen.
	if _, err := s.Sessions.Create(ctx, sessionFor("conformance-cap-keep", userID, expires)); err != nil {
		return fmt.Errorf("create session to keep: %w", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if err := s.Sessions.Touch(ctx, "conformance-cap-old"); err != nil {
		return fmt.Errorf("Touch old again: %w", err)
	}
	deleted, err = s.Sessions.CapSessionsPerUser(ctx, userID, 1, "conformance-cap-keep")
	if err != nil {
		return fmt.Errorf("CapSessionsPerUser(keep): %w", err)
	}
	if deleted != 1 {
		return fmt.Errorf("CapSessionsPerUser(keep) deleted %d sessions, want 1", deleted)
	}
	if _, err := s.Sessions.Get(ctx, "conformance-cap-keep"); err != nil {
		return fmt.Errorf("the named keep session was evicted: %w", err)
	}
	if _, err := s.Sessions.Get(ctx, "conformance-cap-old"); !errors.Is(err, session.ErrNotFound) {
		return fmt.Errorf("Get(most recently seen session) error = %v, want session.ErrNotFound above a named keepID", err)
	}

	if _, err := s.Sessions.CapSessionsPerUser(ctx, userID, 0, ""); err == nil {
		return fmt.Errorf("CapSessionsPerUser(max=0) returned no error; max must be at least 1")
	}
	return nil
}

func caseSessionExpireAndPurge(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-expiry@example.org")
	if err != nil {
		return err
	}
	// Expiry is asserted at whole-minute granularity on purpose: SQLite stores
	// timestamps as unix seconds, so its truncation can flip an expires_at
	// comparison inside the final second of a TTL. That known difference (the
	// ticket-03 review finding, documented in ADR-0015 by ticket 06) is not part
	// of the shared contract at real TTLs; a sub-second assertion here would be
	// a false divergence. The touch/cap case sleeps past a second for the same
	// reason.
	expired := sessionFor("conformance-expired", userID, time.Now().Truncate(time.Second).Add(-time.Minute))
	if _, err := s.Sessions.Create(ctx, expired); err != nil {
		return fmt.Errorf("create expired session: %w", err)
	}
	if _, err := s.Sessions.Get(ctx, expired.ID); !errors.Is(err, session.ErrNotFound) {
		return fmt.Errorf("Get(expired session) error = %v, want session.ErrNotFound", err)
	}
	live := sessionFor("conformance-live", userID, time.Now().Truncate(time.Second).Add(time.Hour))
	if _, err := s.Sessions.Create(ctx, live); err != nil {
		return fmt.Errorf("create live session: %w", err)
	}
	purged, err := s.Sessions.PurgeExpired(ctx)
	if err != nil {
		return fmt.Errorf("PurgeExpired: %w", err)
	}
	if purged < 1 {
		return fmt.Errorf("PurgeExpired removed %d sessions, want at least the expired one", purged)
	}
	if _, err := s.Sessions.Get(ctx, live.ID); err != nil {
		return fmt.Errorf("Get(live session) after purge: %w", err)
	}
	if _, err := s.Sessions.Get(ctx, expired.ID); !errors.Is(err, session.ErrNotFound) {
		return fmt.Errorf("Get(expired session) after purge = %v, want session.ErrNotFound", err)
	}
	return nil
}

func caseSessionDeleteIsIdempotent(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-logout@example.org")
	if err != nil {
		return err
	}
	in := sessionFor("conformance-logout", userID, time.Now().Truncate(time.Second).Add(time.Hour))
	if _, err := s.Sessions.Create(ctx, in); err != nil {
		return fmt.Errorf("Create: %w", err)
	}
	if err := s.Sessions.Delete(ctx, in.ID); err != nil {
		return fmt.Errorf("Delete: %w", err)
	}
	if _, err := s.Sessions.Get(ctx, in.ID); !errors.Is(err, session.ErrNotFound) {
		return fmt.Errorf("Get(deleted session) error = %v, want session.ErrNotFound", err)
	}
	if err := s.Sessions.Delete(ctx, in.ID); err != nil {
		return fmt.Errorf("second Delete must be a no-op, got %w", err)
	}
	if err := s.Sessions.Touch(ctx, in.ID); !errors.Is(err, session.ErrNotFound) {
		return fmt.Errorf("Touch(unknown) error = %v, want session.ErrNotFound", err)
	}
	return nil
}

func caseRateLimitWindowsAndConcurrency(ctx context.Context, s Store) error {
	key := "conformance:login:ip:192.0.2.1"
	window := time.Date(2026, time.July, 1, 12, 0, 0, 0, time.UTC)
	if n, err := s.Failures.FailureCount(ctx, key, window); err != nil || n != 0 {
		return fmt.Errorf("FailureCount(empty window) = (%d, %v), want (0, nil)", n, err)
	}
	for want := 1; want <= 3; want++ {
		got, err := s.Failures.IncrementFailure(ctx, key, window)
		if err != nil {
			return fmt.Errorf("IncrementFailure #%d: %w", want, err)
		}
		if got != want {
			return fmt.Errorf("IncrementFailure #%d returned %d, want %d", want, got, want)
		}
	}
	next := window.Add(time.Hour)
	got, err := s.Failures.IncrementFailure(ctx, key, next)
	if err != nil {
		return fmt.Errorf("IncrementFailure next window: %w", err)
	}
	if got != 1 {
		return fmt.Errorf("IncrementFailure in a new window returned %d, want 1", got)
	}
	if n, err := s.Failures.FailureCount(ctx, key, window); err != nil || n != 3 {
		return fmt.Errorf("FailureCount(first window) = (%d, %v), want (3, nil)", n, err)
	}
	if n, err := s.Failures.FailureCount(ctx, key, next); err != nil || n != 1 {
		return fmt.Errorf("FailureCount(next window) = (%d, %v), want (1, nil)", n, err)
	}

	// Concurrent increments must not lose an update: the single upsert is what
	// keeps a burst of failed logins counted correctly on either driver.
	const callers = 8
	concurrentKey := "conformance:login:ip:198.51.100.1"
	counts := make([]int, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() { counts[i], errs[i] = s.Failures.IncrementFailure(ctx, concurrentKey, window) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			return fmt.Errorf("concurrent IncrementFailure caller %d: %w", i, err)
		}
	}
	slices.Sort(counts)
	for i, got := range counts {
		if got != i+1 {
			return fmt.Errorf("concurrent IncrementFailure counts = %v, want each of 1..%d once", counts, callers)
		}
	}
	if n, err := s.Failures.FailureCount(ctx, concurrentKey, window); err != nil || n != callers {
		return fmt.Errorf("FailureCount after concurrent increments = (%d, %v), want (%d, nil)", n, err, callers)
	}

	// ReleaseFailure undoes one reservation without disturbing the rest, and
	// takes the counter to zero when it held the only one: an unreachable mail
	// server releases its reservation rather than counting a failure. A release
	// on an already-absent window is a no-op, not an error. (The zeroed row may
	// remain, which FailureCount reports as the contract's zero.)
	releaseKey := "conformance:login:ip:203.0.113.9"
	for range 3 {
		if _, err := s.Failures.IncrementFailure(ctx, releaseKey, window); err != nil {
			return fmt.Errorf("IncrementFailure for release: %w", err)
		}
	}
	if err := s.Failures.ReleaseFailure(ctx, releaseKey, window); err != nil {
		return fmt.Errorf("ReleaseFailure: %w", err)
	}
	if n, err := s.Failures.FailureCount(ctx, releaseKey, window); err != nil || n != 2 {
		return fmt.Errorf("FailureCount after ReleaseFailure = (%d, %v), want (2, nil)", n, err)
	}
	for range 3 {
		if err := s.Failures.ReleaseFailure(ctx, releaseKey, window); err != nil {
			return fmt.Errorf("ReleaseFailure to empty: %w", err)
		}
	}
	if n, err := s.Failures.FailureCount(ctx, releaseKey, window); err != nil || n != 0 {
		return fmt.Errorf("FailureCount after releasing all = (%d, %v), want (0, nil)", n, err)
	}

	if err := s.Failures.ClearFailures(ctx, key); err != nil {
		return fmt.Errorf("ClearFailures: %w", err)
	}
	for _, start := range []time.Time{window, next} {
		if n, err := s.Failures.FailureCount(ctx, key, start); err != nil || n != 0 {
			return fmt.Errorf("FailureCount after ClearFailures = (%d, %v), want (0, nil)", n, err)
		}
	}
	return nil
}

// caseRateLimitReleaseIsAtomic pins the release half of the login reservation
// path under concurrency: two releases racing on a two-slot window must
// decrement it twice, not once. The predecessor ran the release as a delete
// followed by a decrement, so both racers could read count = 2, both no-op the
// delete, and only one decrement land — a released reservation stayed behind and
// counted toward a lockout. The window is refilled each round and must read zero
// after every pair, which also pins that a release of the last slot is not an
// error and that the emptied window is reusable. A release against a window that
// was never incremented is checked first: it must be a no-op, not an error.
func caseRateLimitReleaseIsAtomic(ctx context.Context, s Store) error {
	key := "conformance:login:ip:203.0.113.11"
	window := time.Date(2026, time.July, 1, 12, 0, 0, 0, time.UTC)

	// The guarded decrement matches no row here, so the release simply does
	// nothing — including creating no row FailureCount would then report.
	untouched := window.Add(-time.Hour)
	if err := s.Failures.ReleaseFailure(ctx, key, untouched); err != nil {
		return fmt.Errorf("ReleaseFailure on an absent window: %w", err)
	}
	if n, err := s.Failures.FailureCount(ctx, key, untouched); err != nil || n != 0 {
		return fmt.Errorf("FailureCount after releasing an absent window = (%d, %v), want (0, nil)", n, err)
	}

	const rounds = 8
	for round := range rounds {
		for range 2 {
			if _, err := s.Failures.IncrementFailure(ctx, key, window); err != nil {
				return fmt.Errorf("round %d: IncrementFailure: %w", round, err)
			}
		}
		// Both releases are released from the same start signal so the race the
		// two-statement release lost is actually presented, not just possible. The
		// interleaving is presented, not forced: a single green run against a
		// reverted release is not proof of safety, which is why the assertion is
		// exact (the count must reach zero) and repeated across rounds.
		start := make(chan struct{})
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() {
				<-start
				errs[i] = s.Failures.ReleaseFailure(ctx, key, window)
			})
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				return fmt.Errorf("round %d: concurrent ReleaseFailure caller %d: %w", round, i, err)
			}
		}
		if n, err := s.Failures.FailureCount(ctx, key, window); err != nil || n != 0 {
			return fmt.Errorf("round %d: FailureCount after two concurrent releases = (%d, %v), want (0, nil)", round, n, err)
		}
	}
	return nil
}

func caseSettingsDefaultAndReplace(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-settings@example.org")
	if err != nil {
		return err
	}
	def, err := s.Settings.GetUserSettings(ctx, userID)
	if err != nil {
		return fmt.Errorf("GetUserSettings (no row): %w", err)
	}
	if want := store.DefaultUserSettings(userID); def != want {
		return fmt.Errorf("default settings = %+v, want %+v", def, want)
	}
	saved := store.UserSettings{
		UserID:         userID,
		PageSize:       25,
		BodyPreference: "html",
		RemotePolicy:   "never",
		Timezone:       "Europe/Lisbon",
		ListDensity:    store.ListDensityComfortable,
		Theme:          store.ThemeLight,
	}
	if err := s.Settings.SaveUserSettings(ctx, saved); err != nil {
		return fmt.Errorf("SaveUserSettings: %w", err)
	}
	got, err := s.Settings.GetUserSettings(ctx, userID)
	if err != nil {
		return fmt.Errorf("GetUserSettings: %w", err)
	}
	if got != saved {
		return fmt.Errorf("settings = %+v, want %+v", got, saved)
	}
	// A second save replaces the row rather than accumulating history.
	saved.PageSize = 100
	if err := s.Settings.SaveUserSettings(ctx, saved); err != nil {
		return fmt.Errorf("second SaveUserSettings: %w", err)
	}
	got, err = s.Settings.GetUserSettings(ctx, userID)
	if err != nil {
		return fmt.Errorf("GetUserSettings after replace: %w", err)
	}
	if got != saved {
		return fmt.Errorf("settings after replace = %+v, want %+v", got, saved)
	}
	return nil
}

// caseCalendarPrefUpsertIsASingleRow pins the upsert (ticket 15): a preference
// is written one row at a time, keyed by (user_id, calendar_path), so the write
// never touches another calendar's row. Two upserts for two calendars
// interleaved — each started from the same read, the shape two browser tabs
// toggling have — both survive, and a second upsert for one calendar replaces
// that row's colour and visibility instead of adding a duplicate.
func caseCalendarPrefUpsertIsASingleRow(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-calendar@example.org")
	if err != nil {
		return err
	}
	prefs, err := s.CalendarPrefs.GetCalendarPrefs(ctx, userID)
	if err != nil {
		return fmt.Errorf("GetCalendarPrefs (no rows): %w", err)
	}
	if len(prefs) != 0 {
		return fmt.Errorf("calendar prefs = %+v, want none for a fresh user", prefs)
	}
	// Written out of order to prove the read orders by calendar path.
	work := store.CalendarPref{CalendarPath: "/cal/z", Color: "#00ff00", Visible: true}
	home := store.CalendarPref{CalendarPath: "/cal/a", Color: "#ff0000", Visible: true}
	if err := s.CalendarPrefs.SaveCalendarPref(ctx, userID, work); err != nil {
		return fmt.Errorf("SaveCalendarPref (%s): %w", work.CalendarPath, err)
	}
	if err := s.CalendarPrefs.SaveCalendarPref(ctx, userID, home); err != nil {
		return fmt.Errorf("SaveCalendarPref (%s): %w", home.CalendarPath, err)
	}
	got, err := s.CalendarPrefs.GetCalendarPrefs(ctx, userID)
	if err != nil {
		return fmt.Errorf("GetCalendarPrefs: %w", err)
	}
	want := []store.CalendarPref{home, work}
	if !slices.Equal(got, want) {
		return fmt.Errorf("calendar prefs = %+v, want %+v (ordered by path)", got, want)
	}

	// A second write for one calendar replaces that row and leaves the other
	// one alone.
	work.Visible = false
	work.Color = "#0000ff"
	if err := s.CalendarPrefs.SaveCalendarPref(ctx, userID, work); err != nil {
		return fmt.Errorf("SaveCalendarPref (update): %w", err)
	}
	got, err = s.CalendarPrefs.GetCalendarPrefs(ctx, userID)
	if err != nil {
		return fmt.Errorf("GetCalendarPrefs after update: %w", err)
	}
	want = []store.CalendarPref{home, work}
	if !slices.Equal(got, want) {
		return fmt.Errorf("calendar prefs after update = %+v, want %+v (one row per calendar)", got, want)
	}

	// Two toggles that both started from the same read do not lose each other:
	// the extension of the interleaving above, where each write was decided
	// before the other landed.
	vis := false
	if err := s.CalendarPrefs.SaveCalendarPref(ctx, userID, store.CalendarPref{CalendarPath: home.CalendarPath, Color: home.Color, Visible: vis}); err != nil {
		return fmt.Errorf("SaveCalendarPref (hidden %s): %w", home.CalendarPath, err)
	}
	if err := s.CalendarPrefs.SaveCalendarPref(ctx, userID, store.CalendarPref{CalendarPath: work.CalendarPath, Color: work.Color, Visible: vis}); err != nil {
		return fmt.Errorf("SaveCalendarPref (hidden %s): %w", work.CalendarPath, err)
	}
	got, err = s.CalendarPrefs.GetCalendarPrefs(ctx, userID)
	if err != nil {
		return fmt.Errorf("GetCalendarPrefs after both toggles: %w", err)
	}
	if len(got) != 2 || got[0].Visible || got[1].Visible {
		return fmt.Errorf("calendar prefs after both toggles = %+v, want both hidden", got)
	}
	return nil
}

func caseIdentitiesRoundTripAndUniqueViolation(ctx context.Context, s Store) error {
	alice, err := ensureUser(ctx, s, "conformance-identities@example.org")
	if err != nil {
		return err
	}
	bob, err := ensureUser(ctx, s, "conformance-identities-other@example.org")
	if err != nil {
		return err
	}
	created, err := s.Identities.SaveIdentity(ctx, store.Identity{
		UserID:      alice,
		DisplayName: "Alice Alias",
		Address:     "alias@example.org",
		ReplyTo:     "replies@example.org",
	})
	if err != nil {
		return fmt.Errorf("SaveIdentity insert: %w", err)
	}
	if created.ID == 0 {
		return fmt.Errorf("SaveIdentity insert returned id 0")
	}
	list, err := s.Identities.ListIdentities(ctx, alice)
	if err != nil {
		return fmt.Errorf("ListIdentities: %w", err)
	}
	if len(list) != 1 || list[0] != created {
		return fmt.Errorf("identities = %+v, want [%+v]", list, created)
	}

	updated := created
	updated.DisplayName = "Alice Renamed"
	updated.ReplyTo = ""
	stored, err := s.Identities.SaveIdentity(ctx, updated)
	if err != nil {
		return fmt.Errorf("SaveIdentity update: %w", err)
	}
	if stored != updated {
		return fmt.Errorf("updated identity = %+v, want %+v", stored, updated)
	}
	if list, err = s.Identities.ListIdentities(ctx, alice); err != nil || len(list) != 1 || list[0] != updated {
		return fmt.Errorf("identities after update = (%+v, %v), want one updated row", list, err)
	}

	// A duplicate (user_id, address) must surface an error both drivers map
	// through storage.IsUniqueViolation, without the suite naming a driver.
	_, err = s.Identities.SaveIdentity(ctx, store.Identity{UserID: alice, Address: "alias@example.org"})
	if err == nil {
		return fmt.Errorf("SaveIdentity with a duplicate address returned no error")
	}
	if !storage.IsUniqueViolation(err) {
		return fmt.Errorf("duplicate identity address error = %v, want storage.IsUniqueViolation to report true", err)
	}
	// An update is scoped to the owning user, so a guessed id cannot rewrite
	// another user's identity. Only "it errors" is asserted: the two drivers
	// wrap different not-found sentinels.
	if _, err := s.Identities.SaveIdentity(ctx, store.Identity{ID: created.ID, UserID: bob, Address: "bob@example.org"}); err == nil {
		return fmt.Errorf("SaveIdentity for another user's id returned no error")
	}

	if err := s.Identities.DeleteIdentity(ctx, alice, created.ID); err != nil {
		return fmt.Errorf("DeleteIdentity: %w", err)
	}
	if list, err = s.Identities.ListIdentities(ctx, alice); err != nil || len(list) != 0 {
		return fmt.Errorf("identities after delete = (%+v, %v), want none", list, err)
	}
	if err := s.Identities.DeleteIdentity(ctx, alice, created.ID); err != nil {
		return fmt.Errorf("second DeleteIdentity must be a no-op, got %w", err)
	}
	return nil
}

func caseRenderCacheRoundTripAndInvalidation(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-render@example.org")
	if err != nil {
		return err
	}
	key := cache.RenderKey{UserID: userID, Mailbox: "INBOX", UID: 10, SanitizeVersion: 1}

	// Without a mailbox index row there is no UIDVALIDITY to key on, so Put is
	// a no-op and Get misses rather than serving a guessed key.
	if err := s.Render.Put(ctx, key, cache.RenderEntry{Body: "<p>hi</p>", Blocked: true}); err != nil {
		return fmt.Errorf("Put without a mailbox index row: %w", err)
	}
	if _, ok, err := s.Render.Get(ctx, key); err != nil || ok {
		return fmt.Errorf("Get without a mailbox index row = (ok=%v, err=%v), want a miss", ok, err)
	}

	if err := s.Index.Update(ctx, cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 11, Exists: 1,
	}); err != nil {
		return fmt.Errorf("mailbox index Update: %w", err)
	}
	want := cache.RenderEntry{Body: "<p>hi</p>", Blocked: true}
	if err := s.Render.Put(ctx, key, want); err != nil {
		return fmt.Errorf("Put: %w", err)
	}
	got, ok, err := s.Render.Get(ctx, key)
	if err != nil || !ok {
		return fmt.Errorf("Get = (ok=%v, err=%v), want a hit", ok, err)
	}
	if got != want {
		return fmt.Errorf("render entry = %+v, want %+v", got, want)
	}
	// A repeat Put replaces the row.
	if err := s.Render.Put(ctx, key, cache.RenderEntry{Body: "<p>updated</p>"}); err != nil {
		return fmt.Errorf("second Put: %w", err)
	}
	if got, ok, err = s.Render.Get(ctx, key); err != nil || !ok || got.Body != "<p>updated</p>" || got.Blocked {
		return fmt.Errorf("render entry after replace = (%+v, ok=%v, err=%v), want the updated body", got, ok, err)
	}
	// images_allowed and sanitize_version are part of the key.
	otherImages := key
	otherImages.ImagesAllowed = true
	if _, ok, err := s.Render.Get(ctx, otherImages); err != nil || ok {
		return fmt.Errorf("Get(other images_allowed) = (ok=%v, err=%v), want a miss", ok, err)
	}
	otherVersion := key
	otherVersion.SanitizeVersion = 2
	if _, ok, err := s.Render.Get(ctx, otherVersion); err != nil || ok {
		return fmt.Errorf("Get(other sanitize_version) = (ok=%v, err=%v), want a miss", ok, err)
	}
	// A UIDVALIDITY bump under the same mailbox makes every older render
	// unreachable.
	if err := s.Index.Update(ctx, cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 2000, UIDNext: 11, Exists: 1,
	}); err != nil {
		return fmt.Errorf("mailbox index Update (UIDVALIDITY bump): %w", err)
	}
	if _, ok, err := s.Render.Get(ctx, key); err != nil || ok {
		return fmt.Errorf("Get after UIDVALIDITY bump = (ok=%v, err=%v), want a miss", ok, err)
	}
	return nil
}

func caseMailboxIndexUpsertIsIdempotent(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-index@example.org")
	if err != nil {
		return err
	}
	if _, err := s.Index.Get(ctx, userID, "INBOX"); !errors.Is(err, cache.ErrNotFound) {
		return fmt.Errorf("Get(unsynced mailbox) error = %v, want cache.ErrNotFound", err)
	}
	first := cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 10,
		HighestModSeq: 5, Exists: 9, Syncing: true,
	}
	if err := s.Index.Update(ctx, first); err != nil {
		return fmt.Errorf("first Update: %w", err)
	}
	if got, err := s.Index.Get(ctx, userID, "INBOX"); err != nil || got != first {
		return fmt.Errorf("index = (%+v, %v), want %+v", got, err, first)
	}
	// A second update replaces the sync values rather than inserting a second
	// row: the primary key makes a duplicate an error, and the read-back proves
	// the newest values won.
	second := first
	second.UIDNext = 20
	second.HighestModSeq = 6
	second.Exists = 19
	second.Syncing = false
	if err := s.Index.Update(ctx, second); err != nil {
		return fmt.Errorf("second Update: %w", err)
	}
	if got, err := s.Index.Get(ctx, userID, "INBOX"); err != nil || got != second {
		return fmt.Errorf("index after update = (%+v, %v), want %+v", got, err, second)
	}
	return nil
}

// caseMailboxIndexInvalidateDropsTheRow pins the move path's cache contract:
// invalidating a mailbox deletes its index row so the next open cold-syncs,
// invalidating twice is not an error, and another mailbox's row is untouched.
func caseMailboxIndexInvalidateDropsTheRow(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-index-invalidate@example.org")
	if err != nil {
		return err
	}
	destination := cache.MailboxState{
		UserID: userID, Mailbox: "Archive", UIDValidity: 3000, UIDNext: 7, Exists: 6,
	}
	other := cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 10, Exists: 9,
	}
	for _, state := range []cache.MailboxState{destination, other} {
		if err := s.Index.Update(ctx, state); err != nil {
			return fmt.Errorf("Update(%q): %w", state.Mailbox, err)
		}
	}
	if err := s.Index.Invalidate(ctx, userID, destination.Mailbox); err != nil {
		return fmt.Errorf("Invalidate(%q): %w", destination.Mailbox, err)
	}
	if _, err := s.Index.Get(ctx, userID, destination.Mailbox); !errors.Is(err, cache.ErrNotFound) {
		return fmt.Errorf("Get(%q) after Invalidate error = %v, want cache.ErrNotFound", destination.Mailbox, err)
	}
	if got, err := s.Index.Get(ctx, userID, other.Mailbox); err != nil || got != other {
		return fmt.Errorf("Get(%q) after invalidating %q = (%+v, %v), want %+v",
			other.Mailbox, destination.Mailbox, got, err, other)
	}
	// A second invalidation finds no row and must not report that as a failure:
	// two moves into the same destination both invalidate it.
	if err := s.Index.Invalidate(ctx, userID, destination.Mailbox); err != nil {
		return fmt.Errorf("second Invalidate(%q): %w", destination.Mailbox, err)
	}
	return nil
}

// caseMailboxIndexRecordExpungedClampsAtZero pins the delete and move paths'
// cache contract: the cached count drops with the messages the app expunged, so
// the next sync's append-only rung still reconciles the server's smaller EXISTS
// with the index instead of rebuilding the whole folder. The count floors at
// zero, and a mailbox with no row is not an error.
func caseMailboxIndexRecordExpungedClampsAtZero(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-index-expunge@example.org")
	if err != nil {
		return err
	}
	state := cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 10, HighestModSeq: 4, Exists: 3,
	}
	if err := s.Index.Update(ctx, state); err != nil {
		return fmt.Errorf("Update: %w", err)
	}
	if err := s.Index.RecordExpunged(ctx, userID, "INBOX", 2); err != nil {
		return fmt.Errorf("RecordExpunged(2): %w", err)
	}
	state.Exists = 1
	if got, err := s.Index.Get(ctx, userID, "INBOX"); err != nil || got != state {
		return fmt.Errorf("index after expunging 2 of 3 = (%+v, %v), want %+v", got, err, state)
	}
	// A batch that overlaps messages the cache already stopped counting must
	// floor at zero rather than wrap: the column is unsigned in the seam.
	if err := s.Index.RecordExpunged(ctx, userID, "INBOX", 5); err != nil {
		return fmt.Errorf("RecordExpunged(5) past zero: %w", err)
	}
	state.Exists = 0
	if got, err := s.Index.Get(ctx, userID, "INBOX"); err != nil || got != state {
		return fmt.Errorf("index after expunging past zero = (%+v, %v), want %+v", got, err, state)
	}
	// A delete can land before the first sync has recorded a row; that is not a
	// failure, it is a folder the next sync rebuilds from nothing.
	if err := s.Index.RecordExpunged(ctx, userID, "NeverSynced", 1); err != nil {
		return fmt.Errorf("RecordExpunged on a mailbox with no row: %w", err)
	}
	return nil
}

// envelope builds a fully-populated cache envelope so a round-trip proves every
// column survives.
func envelope(userID int64, mailbox string, uidValidity, uid uint32, internalDate time.Time) cache.Envelope {
	return cache.Envelope{
		UserID:       userID,
		Mailbox:      mailbox,
		UIDValidity:  uidValidity,
		UID:          uid,
		Flags:        9,
		Envelope:     []byte(`{"subject":"hello"}`),
		ModSeq:       123456789,
		Size:         4096,
		InternalDate: internalDate,
	}
}

// sameEnvelope compares every field. Envelope metadata is compared as decoded
// JSON, not as bytes: Postgres stores it in a jsonb column, which canonicalises
// whitespace and key order, while SQLite keeps the TEXT verbatim. The seam
// contract is the metadata a consumer decodes, so the two encodings are
// equivalent and the raw bytes are not part of it. InternalDate is compared as
// an instant, since Postgres returns it in the session time zone.
func sameEnvelope(a, b cache.Envelope) bool {
	return a.UserID == b.UserID &&
		a.Mailbox == b.Mailbox &&
		a.UIDValidity == b.UIDValidity &&
		a.UID == b.UID &&
		a.Flags == b.Flags &&
		sameJSON(a.Envelope, b.Envelope) &&
		a.ModSeq == b.ModSeq &&
		a.Size == b.Size &&
		a.Snippet == b.Snippet &&
		a.InternalDate.Equal(b.InternalDate)
}

// sameJSON reports whether two JSON documents decode to the same value. It
// falls back to a byte comparison for a document that does not decode.
func sameJSON(a, b []byte) bool {
	var av, bv any
	if err := json.Unmarshal(a, &av); err != nil {
		return bytes.Equal(a, b)
	}
	if err := json.Unmarshal(b, &bv); err != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(av, bv)
}

func uidsOf(envelopes []cache.Envelope) []uint32 {
	uids := make([]uint32, 0, len(envelopes))
	for _, e := range envelopes {
		uids = append(uids, e.UID)
	}
	return uids
}

// mailboxesOf returns the mailbox of every row, in order.
func mailboxesOf(envelopes []cache.Envelope) []string {
	mailboxes := make([]string, 0, len(envelopes))
	for _, e := range envelopes {
		mailboxes = append(mailboxes, e.Mailbox)
	}
	return mailboxes
}

func caseEnvelopeUpsertIsIdempotent(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-envelope@example.org")
	if err != nil {
		return err
	}
	when := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	first := envelope(userID, "INBOX", 1000, 10, when)
	if err := s.Envelopes.Upsert(ctx, first); err != nil {
		return fmt.Errorf("first Upsert: %w", err)
	}
	if n, err := s.Envelopes.Count(ctx, userID, "INBOX", 1000); err != nil || n != 1 {
		return fmt.Errorf("Count = (%d, %v), want (1, nil)", n, err)
	}
	second := first
	second.Envelope = []byte(`{"subject":"updated"}`)
	second.Flags = 1
	second.ModSeq = 2
	second.Size = 99
	if err := s.Envelopes.Upsert(ctx, second); err != nil {
		return fmt.Errorf("second Upsert: %w", err)
	}
	if n, err := s.Envelopes.Count(ctx, userID, "INBOX", 1000); err != nil || n != 1 {
		return fmt.Errorf("Count after re-upsert = (%d, %v), want (1, nil)", n, err)
	}
	got, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		return fmt.Errorf("List: %w", err)
	}
	if len(got) != 1 || !sameEnvelope(got[0], second) {
		return fmt.Errorf("row = %+v, want the second upsert's values %+v", got, second)
	}
	return nil
}

// caseEnvelopeSetSnippetSurvivesUpsert pins the preview write-back (v1.9 ticket
// 03): a fresh row has no snippet, the write lands on the row it names, and a
// later sync's upsert — which carries no body and therefore no snippet — keeps
// the stored preview instead of blanking it back to NULL. It also pins that the
// search projection carries the snippet, since search rows share the list's row
// template.
func caseEnvelopeSetSnippetSurvivesUpsert(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-envelope-snippet@example.org")
	if err != nil {
		return err
	}
	when := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	row := envelope(userID, "INBOX", 1000, 10, when)
	if err := s.Envelopes.Upsert(ctx, row); err != nil {
		return fmt.Errorf("Upsert: %w", err)
	}
	got, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		return fmt.Errorf("List before the snippet write: %w", err)
	}
	if len(got) != 1 || got[0].Snippet != "" {
		return fmt.Errorf("a row written by the sync has snippet %q, want none", got[0].Snippet)
	}

	const preview = "a preview line"
	if _, err := s.Envelopes.SetSnippet(ctx, userID, "INBOX", 1000, 10, preview); err != nil {
		return fmt.Errorf("SetSnippet: %w", err)
	}
	got, err = s.Envelopes.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		return fmt.Errorf("List after the snippet write: %w", err)
	}
	if len(got) != 1 || got[0].Snippet != preview {
		return fmt.Errorf("List snippet = %+v, want the written %q", got, preview)
	}
	found, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{Subject: "hello"}, 10, 0)
	if err != nil {
		return fmt.Errorf("Search: %w", err)
	}
	if len(found) != 1 || found[0].Snippet != preview {
		return fmt.Errorf("Search snippet = %+v, want the written %q", found, preview)
	}

	// A resync re-upserts the same metadata with no body, so the snippet must
	// survive: it is the one column only the message-open path fills.
	if err := s.Envelopes.Upsert(ctx, row); err != nil {
		return fmt.Errorf("re-Upsert: %w", err)
	}
	got, err = s.Envelopes.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		return fmt.Errorf("List after re-upsert: %w", err)
	}
	if len(got) != 1 || got[0].Snippet != preview {
		return fmt.Errorf("a resync blanked the snippet: %+v, want %q", got, preview)
	}

	// Writing a preview for a row that is not cached is not an error: the
	// message may have been expunged between the fetch and the write.
	if _, err := s.Envelopes.SetSnippet(ctx, userID, "INBOX", 1000, 999, preview); err != nil {
		return fmt.Errorf("SetSnippet for a missing row: %w", err)
	}
	return nil
}

func caseEnvelopeUpsertBatchIsIdempotent(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-envelope-batch@example.org")
	if err != nil {
		return err
	}
	when := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	batch := []cache.Envelope{
		envelope(userID, "INBOX", 1000, 10, when),
		envelope(userID, "INBOX", 1000, 11, when),
	}
	if err := s.Envelopes.UpsertBatch(ctx, batch); err != nil {
		return fmt.Errorf("first UpsertBatch: %w", err)
	}
	if err := s.Envelopes.UpsertBatch(ctx, batch); err != nil {
		return fmt.Errorf("second UpsertBatch: %w", err)
	}
	if n, err := s.Envelopes.Count(ctx, userID, "INBOX", 1000); err != nil || n != len(batch) {
		return fmt.Errorf("Count after re-batch = (%d, %v), want (%d, nil)", n, err, len(batch))
	}
	// Idempotence means the re-batch re-applies the same values, not merely
	// that the row count stayed put: a driver that skipped the second write
	// and left stale rows behind must be caught.
	got, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, len(batch)+1, 0)
	if err != nil {
		return fmt.Errorf("List after re-batch: %w", err)
	}
	if len(got) != len(batch) {
		return fmt.Errorf("listed %d rows after re-batch, want %d", len(got), len(batch))
	}
	byUID := make(map[uint32]cache.Envelope, len(got))
	for _, e := range got {
		byUID[e.UID] = e
	}
	for _, want := range batch {
		stored, ok := byUID[want.UID]
		if !ok || !sameEnvelope(stored, want) {
			return fmt.Errorf("row uid %d after re-batch = (%+v, present=%v), want %+v", want.UID, stored, ok, want)
		}
	}
	if err := s.Envelopes.UpsertBatch(ctx, nil); err != nil {
		return fmt.Errorf("empty UpsertBatch: %w", err)
	}
	return nil
}

func caseEnvelopeListOrderAndNullInternalDate(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-list@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	// uid 11 and 13 share an internal date (so the UID tie-break is exercised),
	// and uid 12 has none (so NULLS LAST is exercised).
	rows := []cache.Envelope{
		envelope(userID, "INBOX", 1000, 10, base),
		envelope(userID, "INBOX", 1000, 11, base.Add(time.Hour)),
		envelope(userID, "INBOX", 1000, 13, base.Add(time.Hour)),
		envelope(userID, "INBOX", 1000, 12, time.Time{}),
	}
	for _, e := range rows {
		if err := s.Envelopes.Upsert(ctx, e); err != nil {
			return fmt.Errorf("upsert uid %d: %w", e.UID, err)
		}
	}
	got, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, 50, 0)
	if err != nil {
		return fmt.Errorf("List: %w", err)
	}
	want := []uint32{13, 11, 10, 12}
	if !slices.Equal(uidsOf(got), want) {
		return fmt.Errorf("List uids = %v, want %v (newest first, UID tie-break, NULL last)", uidsOf(got), want)
	}
	if !got[3].InternalDate.IsZero() {
		return fmt.Errorf("undated row InternalDate = %v, want the zero time", got[3].InternalDate)
	}
	if n, err := s.Envelopes.Count(ctx, userID, "INBOX", 1000); err != nil || n != len(rows) {
		return fmt.Errorf("Count = (%d, %v), want (%d, nil)", n, err, len(rows))
	}
	paged, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, 2, 1)
	if err != nil {
		return fmt.Errorf("List with offset: %w", err)
	}
	if want := []uint32{11, 10}; !slices.Equal(uidsOf(paged), want) {
		return fmt.Errorf("paged List uids = %v, want %v", uidsOf(paged), want)
	}
	return nil
}

func caseEnvelopeListFilteredTextFlagsAndCount(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-list-filter@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	if err := seedSearchRows(ctx, s, userID, 1000, base); err != nil {
		return err
	}

	cases := []struct {
		name   string
		filter cache.ListFilter
		want   []uint32
	}{
		{"subject substring", cache.ListFilter{Text: "report"}, []uint32{10}},
		{"from display name", cache.ListFilter{Text: "alice"}, []uint32{10}},
		{"from address host", cache.ListFilter{Text: "example.test"}, []uint32{12, 11, 10}},
		{"subject or from", cache.ListFilter{Text: "invoice"}, []uint32{12}},
		{"case-insensitive", cache.ListFilter{Text: "REPORT"}, []uint32{10}},
		{"no match", cache.ListFilter{Text: "absent"}, nil},
		{"unread", cache.ListFilter{NotFlags: flagSeen}, []uint32{12}},
		{"flagged", cache.ListFilter{HasFlags: flagFlagged}, []uint32{11}},
		{"text and flag", cache.ListFilter{Text: "example", HasFlags: flagSeen | flagFlagged}, []uint32{11}},
	}
	for _, tc := range cases {
		got, err := s.Envelopes.ListFiltered(ctx, userID, "INBOX", 1000, tc.filter, 50, 0)
		if err != nil {
			return fmt.Errorf("%s: ListFiltered: %w", tc.name, err)
		}
		if !slices.Equal(uidsOf(got), tc.want) {
			return fmt.Errorf("%s: uids = %v, want %v", tc.name, uidsOf(got), tc.want)
		}
	}

	counts := []struct {
		name   string
		filter cache.ListFilter
		want   int
	}{
		{"all matching text", cache.ListFilter{Text: "example"}, 3},
		{"single matching text", cache.ListFilter{Text: "alice"}, 1},
		{"unread", cache.ListFilter{NotFlags: flagSeen}, 1},
		{"text and flag", cache.ListFilter{Text: "example", HasFlags: flagSeen | flagFlagged}, 1},
		{"no match", cache.ListFilter{Text: "absent"}, 0},
	}
	for _, tc := range counts {
		n, err := s.Envelopes.CountFiltered(ctx, userID, "INBOX", 1000, tc.filter)
		if err != nil {
			return fmt.Errorf("%s: CountFiltered: %w", tc.name, err)
		}
		if n != tc.want {
			return fmt.Errorf("%s: count = %d, want %d", tc.name, n, tc.want)
		}
	}

	paged, err := s.Envelopes.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{Text: "example"}, 1, 1)
	if err != nil {
		return fmt.Errorf("paged ListFiltered: %w", err)
	}
	if want := []uint32{11}; !slices.Equal(uidsOf(paged), want) {
		return fmt.Errorf("paged uids = %v, want %v", uidsOf(paged), want)
	}

	scoped, err := s.Envelopes.ListFiltered(ctx, userID, "INBOX", 2000, cache.ListFilter{Text: "example"}, 50, 0)
	if err != nil {
		return fmt.Errorf("scoped ListFiltered: %w", err)
	}
	if len(scoped) != 0 {
		return fmt.Errorf("uidvalidity 2000 returned %d rows, want 0", len(scoped))
	}

	if _, err := s.Envelopes.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{}, 0, 0); err == nil {
		return fmt.Errorf("ListFiltered(limit=0) returned no error")
	}
	if _, err := s.Envelopes.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{}, 10, -1); err == nil {
		return fmt.Errorf("ListFiltered(offset=-1) returned no error")
	}
	return nil
}

// caseEnvelopeListFilteredPageOnePass proves the paged filtered read returns a
// page and its match total from one pass, and that the two numbers hold on both
// backends where a windowed count's semantics are easiest to get wrong: a
// partial last page, an offset past the end (no rows, so no window value) and a
// filter that matches nothing.
func caseEnvelopeListFilteredPageOnePass(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-list-page@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	const total = 25
	for i := range total {
		e := cache.Envelope{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: uint32(100 + i),
			Envelope:     envelopeJSON(fmt.Sprintf("Invoice %d", i), "Alice Example", "alice", "Bob Example", "bob"),
			InternalDate: base.Add(time.Duration(i) * time.Minute), Size: int64(100 + i),
		}
		if err := s.Envelopes.Upsert(ctx, e); err != nil {
			return fmt.Errorf("upsert page seed uid %d: %w", e.UID, err)
		}
	}
	filter := cache.ListFilter{Text: "invoice"}

	full, err := s.Envelopes.ListFiltered(ctx, userID, "INBOX", 1000, filter, total, 0)
	if err != nil {
		return fmt.Errorf("ListFiltered: %w", err)
	}
	if len(full) != total {
		return fmt.Errorf("ListFiltered returned %d rows, want %d", len(full), total)
	}

	for _, tc := range []struct {
		name         string
		limit        int
		offset       int
		wantRows     int
		wantMatching int
	}{
		{"first page", 10, 0, 10, total},
		{"last partial page", 10, 20, 5, total},
		{"past the end", 10, 25, 0, total},
		{"well past the end", 10, 40, 0, total},
	} {
		page, err := s.Envelopes.ListFilteredPage(ctx, userID, "INBOX", 1000, filter, tc.limit, tc.offset)
		if err != nil {
			return fmt.Errorf("%s: ListFilteredPage: %w", tc.name, err)
		}
		if len(page.Envelopes) != tc.wantRows {
			return fmt.Errorf("%s: rows = %d, want %d", tc.name, len(page.Envelopes), tc.wantRows)
		}
		if page.Matching != tc.wantMatching {
			return fmt.Errorf("%s: matching = %d, want %d", tc.name, page.Matching, tc.wantMatching)
		}
		start := min(tc.offset, total)
		if want := uidsOf(full[start : start+tc.wantRows]); !slices.Equal(uidsOf(page.Envelopes), want) {
			return fmt.Errorf("%s: uids = %v, want %v (order must match ListFiltered)", tc.name, uidsOf(page.Envelopes), want)
		}
	}

	empty, err := s.Envelopes.ListFilteredPage(ctx, userID, "INBOX", 1000, cache.ListFilter{Text: "absent"}, 10, 0)
	if err != nil {
		return fmt.Errorf("ListFilteredPage(no match): %w", err)
	}
	if len(empty.Envelopes) != 0 || empty.Matching != 0 {
		return fmt.Errorf("no match: rows = %d, matching = %d, want 0 and 0", len(empty.Envelopes), empty.Matching)
	}

	if _, err := s.Envelopes.ListFilteredPage(ctx, userID, "INBOX", 1000, cache.ListFilter{}, 0, 0); err == nil {
		return fmt.Errorf("ListFilteredPage(limit=0) returned no error")
	}
	if _, err := s.Envelopes.ListFilteredPage(ctx, userID, "INBOX", 1000, cache.ListFilter{}, 10, -1); err == nil {
		return fmt.Errorf("ListFilteredPage(offset=-1) returned no error")
	}
	return nil
}

func caseEnvelopeSetFlagDeleteAndMailboxWipe(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-flags@example.org")
	if err != nil {
		return err
	}
	when := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	e := envelope(userID, "INBOX", 1000, 10, when)
	e.Flags = flagSeen
	if err := s.Envelopes.Upsert(ctx, e); err != nil {
		return fmt.Errorf("Upsert: %w", err)
	}
	if err := s.Envelopes.SetFlag(ctx, userID, "INBOX", 1000, 10, flagFlagged, true); err != nil {
		return fmt.Errorf("SetFlag on: %w", err)
	}
	got, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, 1, 0)
	if err != nil {
		return fmt.Errorf("List: %w", err)
	}
	if len(got) != 1 || got[0].Flags != flagSeen|flagFlagged {
		return fmt.Errorf("flags = %+v, want seen|flagged", got)
	}
	if err := s.Envelopes.SetFlag(ctx, userID, "INBOX", 1000, 10, flagSeen, false); err != nil {
		return fmt.Errorf("SetFlag off: %w", err)
	}
	if got, err = s.Envelopes.List(ctx, userID, "INBOX", 1000, 1, 0); err != nil || got[0].Flags != flagFlagged {
		return fmt.Errorf("flags after clearing seen = (%+v, %v), want only flagged", got, err)
	}
	// A flag change for a row that is gone is not an error: the authoritative
	// IMAP STORE has already happened.
	if err := s.Envelopes.SetFlag(ctx, userID, "INBOX", 1000, 999, flagSeen, true); err != nil {
		return fmt.Errorf("SetFlag on a missing row: %w", err)
	}

	if err := s.Envelopes.Delete(ctx, userID, "INBOX", 1000, 10); err != nil {
		return fmt.Errorf("Delete: %w", err)
	}
	if err := s.Envelopes.Delete(ctx, userID, "INBOX", 1000, 10); err != nil {
		return fmt.Errorf("second Delete must be a no-op, got %w", err)
	}
	if n, err := s.Envelopes.Count(ctx, userID, "INBOX", 1000); err != nil || n != 0 {
		return fmt.Errorf("Count after delete = (%d, %v), want (0, nil)", n, err)
	}

	// DeleteMailbox ignores UIDVALIDITY, wiping rows cached under both values.
	for _, uidValidity := range []uint32{1000, 2000} {
		if err := s.Envelopes.Upsert(ctx, envelope(userID, "INBOX", uidValidity, 20, when)); err != nil {
			return fmt.Errorf("upsert for uidvalidity %d: %w", uidValidity, err)
		}
	}
	deleted, err := s.Envelopes.DeleteMailbox(ctx, userID, "INBOX")
	if err != nil {
		return fmt.Errorf("DeleteMailbox: %w", err)
	}
	if deleted != 2 {
		return fmt.Errorf("DeleteMailbox deleted %d rows, want 2 (both UIDVALIDITYs)", deleted)
	}
	for _, uidValidity := range []uint32{1000, 2000} {
		if n, err := s.Envelopes.Count(ctx, userID, "INBOX", uidValidity); err != nil || n != 0 {
			return fmt.Errorf("Count for uidvalidity %d after wipe = (%d, %v), want (0, nil)", uidValidity, n, err)
		}
	}
	return nil
}

// caseEnvelopeSetFlagsBatch proves the batch flag write is one statement over a
// whole UID set: every listed row takes the bit, a UID with no row is not an
// error, a UID outside the set is untouched, and the returned count is the rows
// the statement matched rather than the size of the set asked for.
func caseEnvelopeSetFlagsBatch(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-flags-batch@example.org")
	if err != nil {
		return err
	}
	when := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	for _, uid := range []uint32{30, 31, 32} {
		e := envelope(userID, "INBOX", 1000, uid, when)
		e.Flags = flagSeen
		if err := s.Envelopes.Upsert(ctx, e); err != nil {
			return fmt.Errorf("Upsert uid %d: %w", uid, err)
		}
	}
	// 999 is in the set but has no cached row, so two rows are affected.
	if n, err := s.Envelopes.SetFlags(ctx, userID, "INBOX", 1000, []uint32{30, 31, 999}, flagFlagged, true); err != nil {
		return fmt.Errorf("SetFlags on: %w", err)
	} else if n != 2 {
		return fmt.Errorf("SetFlags on affected %d rows, want 2 (uid 999 has no row)", n)
	}
	rows, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		return fmt.Errorf("List after SetFlags: %w", err)
	}
	got := make(map[uint32]int32, len(rows))
	for _, row := range rows {
		got[row.UID] = row.Flags
	}
	for _, uid := range []uint32{30, 31} {
		if got[uid]&flagFlagged == 0 {
			return fmt.Errorf("uid %d flags = %d, want \\Flagged set", uid, got[uid])
		}
	}
	if got[32]&flagFlagged != 0 {
		return fmt.Errorf("uid 32 flags = %d, want \\Flagged clear (it was not in the set)", got[32])
	}
	if n, err := s.Envelopes.SetFlags(ctx, userID, "INBOX", 1000, []uint32{30, 31}, flagFlagged, false); err != nil {
		return fmt.Errorf("SetFlags off: %w", err)
	} else if n != 2 {
		return fmt.Errorf("SetFlags off affected %d rows, want 2", n)
	}
	if rows, err = s.Envelopes.List(ctx, userID, "INBOX", 1000, 10, 0); err != nil {
		return fmt.Errorf("List after clearing SetFlags: %w", err)
	}
	for _, row := range rows {
		if row.Flags&flagFlagged != 0 {
			return fmt.Errorf("uid %d flags = %d after clearing, want \\Flagged clear", row.UID, row.Flags)
		}
		if row.Flags&flagSeen == 0 {
			return fmt.Errorf("uid %d flags = %d, want the unrelated \\Seen bit preserved", row.UID, row.Flags)
		}
	}
	if n, err := s.Envelopes.SetFlags(ctx, userID, "INBOX", 1000, nil, flagFlagged, true); err != nil {
		return fmt.Errorf("SetFlags with no uids: %w", err)
	} else if n != 0 {
		return fmt.Errorf("SetFlags with no uids affected %d rows, want 0", n)
	}
	return nil
}

func caseListAndSearchRejectInvalidPaging(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-paging@example.org")
	if err != nil {
		return err
	}
	if _, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, 0, 0); err == nil {
		return fmt.Errorf("List(limit=0) returned no error")
	}
	if _, err := s.Envelopes.List(ctx, userID, "INBOX", 1000, 10, -1); err == nil {
		return fmt.Errorf("List(offset=-1) returned no error")
	}
	if _, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{}, 0, 0); err == nil {
		return fmt.Errorf("Search(limit=0) returned no error")
	}
	if _, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{}, 10, -1); err == nil {
		return fmt.Errorf("Search(offset=-1) returned no error")
	}
	if _, err := s.Envelopes.SearchAll(ctx, userID, cache.SearchFilter{}, 0, 0); err == nil {
		return fmt.Errorf("SearchAll(limit=0) returned no error")
	}
	if _, err := s.Envelopes.SearchAll(ctx, userID, cache.SearchFilter{}, 10, -1); err == nil {
		return fmt.Errorf("SearchAll(offset=-1) returned no error")
	}
	return nil
}

// envelopeJSON builds the address-array envelope document the search paths read
// from the cached JSON.
func envelopeJSON(subject, fromName, fromMailbox, toName, toMailbox string) []byte {
	return fmt.Appendf(nil,
		`{"subject":%q,"from":[{"name":%q,"mailbox":%q,"host":"example.test"}],"to":[{"name":%q,"mailbox":%q,"host":"example.test"}]}`,
		subject, fromName, fromMailbox, toName, toMailbox)
}

// seedSearchRows stores a small fixed set of envelopes for the search cases.
// They are returned newest internal date first: uid 12, 11, 10.
func seedSearchRows(ctx context.Context, s Store, userID int64, uidValidity uint32, base time.Time) error {
	rows := []cache.Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 10,
			Flags:        flagSeen,
			Envelope:     envelopeJSON("Quarterly report", "Alice Example", "alice", "Bob Example", "bob"),
			InternalDate: base.Add(time.Hour), Size: 100,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 11,
			Flags:        flagSeen | flagFlagged,
			Envelope:     envelopeJSON("Weekly sync notes", "Carol Example", "carol", "Bob Example", "bob"),
			InternalDate: base.Add(2 * time.Hour), Size: 200,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 12,
			Flags:        0,
			Envelope:     envelopeJSON("Unrelated invoice", "Dave Example", "dave", "Erin Example", "erin"),
			InternalDate: base.Add(3 * time.Hour), Size: 300,
		},
	}
	for _, e := range rows {
		if err := s.Envelopes.Upsert(ctx, e); err != nil {
			return fmt.Errorf("upsert search seed uid %d: %w", e.UID, err)
		}
	}
	return nil
}

func caseSearchMatchesSubjectFromTo(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-search@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	if err := seedSearchRows(ctx, s, userID, 1000, base); err != nil {
		return err
	}
	// Only ASCII case folding is asserted. Since v0.8 the SQLite FTS5 trigram
	// index folds case across Unicode for terms of three or more runes, so a
	// non-ASCII case-insensitive match at that length now hits on SQLite too;
	// only the sub-three-rune LIKE fallback uses lower(), which folds ASCII
	// only. That residual difference (documented in ADR-0015) stays outside the
	// shared contract.
	cases := []struct {
		name   string
		filter cache.SearchFilter
		want   []uint32
	}{
		{"subject substring", cache.SearchFilter{Subject: "report"}, []uint32{10}},
		{"subject case-insensitive", cache.SearchFilter{Subject: "REPORT"}, []uint32{10}},
		{"subject no match", cache.SearchFilter{Subject: "absent"}, nil},
		{"from display name", cache.SearchFilter{From: "carol"}, []uint32{11}},
		{"from address host", cache.SearchFilter{From: "example.test"}, []uint32{12, 11, 10}},
		{"to mailbox", cache.SearchFilter{To: "bob"}, []uint32{11, 10}},
	}
	for _, tc := range cases {
		got, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, tc.filter, 50, 0)
		if err != nil {
			return fmt.Errorf("%s: Search: %w", tc.name, err)
		}
		if !slices.Equal(uidsOf(got), tc.want) {
			return fmt.Errorf("%s: uids = %v, want %v", tc.name, uidsOf(got), tc.want)
		}
	}
	return nil
}

func caseSearchDateRange(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-search-date@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	if err := seedSearchRows(ctx, s, userID, 1000, base); err != nil {
		return err
	}
	// Since is inclusive and Before exclusive, so this window holds only uid 11.
	got, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000,
		cache.SearchFilter{Since: base.Add(2 * time.Hour), Before: base.Add(3 * time.Hour)}, 50, 0)
	if err != nil {
		return fmt.Errorf("Search: %w", err)
	}
	if want := []uint32{11}; !slices.Equal(uidsOf(got), want) {
		return fmt.Errorf("date-range uids = %v, want %v", uidsOf(got), want)
	}
	return nil
}

func caseSearchFlags(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-search-flags@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	if err := seedSearchRows(ctx, s, userID, 1000, base); err != nil {
		return err
	}
	unread, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{NotFlags: flagSeen}, 50, 0)
	if err != nil {
		return fmt.Errorf("search unread: %w", err)
	}
	if want := []uint32{12}; !slices.Equal(uidsOf(unread), want) {
		return fmt.Errorf("unread uids = %v, want %v", uidsOf(unread), want)
	}
	flagged, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{HasFlags: flagFlagged}, 50, 0)
	if err != nil {
		return fmt.Errorf("search flagged: %w", err)
	}
	if want := []uint32{11}; !slices.Equal(uidsOf(flagged), want) {
		return fmt.Errorf("flagged uids = %v, want %v", uidsOf(flagged), want)
	}
	return nil
}

func caseSearchScopesToMailboxAndUIDValidity(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-search-scope@example.org")
	if err != nil {
		return err
	}
	other, err := ensureUser(ctx, s, "conformance-search-scope-other@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	if err := seedSearchRows(ctx, s, userID, 1000, base); err != nil {
		return err
	}
	for _, tc := range []struct {
		name        string
		userID      int64
		mailbox     string
		uidValidity uint32
	}{
		{"another mailbox", userID, "Archive", 1000},
		{"another UIDVALIDITY", userID, "INBOX", 2000},
		{"another user", other, "INBOX", 1000},
	} {
		got, err := s.Envelopes.Search(ctx, tc.userID, tc.mailbox, tc.uidValidity, cache.SearchFilter{}, 50, 0)
		if err != nil {
			return fmt.Errorf("%s: Search: %w", tc.name, err)
		}
		if len(got) != 0 {
			return fmt.Errorf("%s: Search returned %d rows, want 0", tc.name, len(got))
		}
	}
	// Paging follows the same newest-first order as List.
	paged, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{}, 1, 1)
	if err != nil {
		return fmt.Errorf("paged Search: %w", err)
	}
	if want := []uint32{11}; !slices.Equal(uidsOf(paged), want) {
		return fmt.Errorf("paged Search uids = %v, want %v", uidsOf(paged), want)
	}
	return nil
}

// caseSearchAllSpansMailboxesWithFolderAttribution pins the cross-mailbox
// search: one user's rows come back from every mailbox, newest first, each row
// carrying the mailbox it came from, and another user's rows never appear.
// Paging follows the same order as the folder search, and the flag criteria
// narrow it the same way.
func caseSearchAllSpansMailboxesWithFolderAttribution(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-search-all@example.org")
	if err != nil {
		return err
	}
	other, err := ensureUser(ctx, s, "conformance-search-all-other@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	rows := []cache.Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 10,
			Flags:        flagSeen,
			Envelope:     envelopeJSON("Quarterly report", "Alice Example", "alice", "Bob Example", "bob"),
			InternalDate: base.Add(time.Hour),
		},
		{
			UserID: userID, Mailbox: "Archive", UIDValidity: 2000, UID: 20,
			Flags:        flagSeen | flagFlagged,
			Envelope:     envelopeJSON("Quarterly report archived", "Dave Example", "dave", "Bob Example", "bob"),
			InternalDate: base.Add(2 * time.Hour),
		},
		{
			UserID: userID, Mailbox: "Sent", UIDValidity: 3000, UID: 30,
			Flags:        flagSeen,
			Envelope:     envelopeJSON("Quarterly report sent", "Erin Example", "erin", "Bob Example", "bob"),
			InternalDate: base.Add(3 * time.Hour),
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 11,
			Flags:        flagSeen,
			Envelope:     envelopeJSON("Unrelated invoice", "Frank Example", "frank", "Bob Example", "bob"),
			InternalDate: base.Add(4 * time.Hour),
		},
		// Same INTERNALDATE and UID in two mailboxes: only the total order's
		// final mailbox ASC tiebreaker can order these.
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 40,
			Flags:        flagSeen,
			Envelope:     envelopeJSON("Tie subject", "Gina Example", "gina", "Bob Example", "bob"),
			InternalDate: base.Add(6 * time.Hour),
		},
		{
			UserID: userID, Mailbox: "Archive", UIDValidity: 2000, UID: 40,
			Flags:        flagSeen,
			Envelope:     envelopeJSON("Tie subject", "Gina Example", "gina", "Bob Example", "bob"),
			InternalDate: base.Add(6 * time.Hour),
		},
		{
			UserID: other, Mailbox: "INBOX", UIDValidity: 1000, UID: 10,
			Flags:        flagSeen,
			Envelope:     envelopeJSON("Quarterly report", "Alice Example", "alice", "Bob Example", "bob"),
			InternalDate: base.Add(5 * time.Hour),
		},
	}
	for _, e := range rows {
		if err := s.Envelopes.Upsert(ctx, e); err != nil {
			return fmt.Errorf("upsert cross-mailbox seed %d/%q/%d: %w", e.UserID, e.Mailbox, e.UID, err)
		}
	}

	// Newest first across folders: Sent 30, Archive 20, INBOX 10. The other
	// user's newer row must not appear at all.
	got, err := s.Envelopes.SearchAll(ctx, userID, cache.SearchFilter{Subject: "quarterly"}, 50, 0)
	if err != nil {
		return fmt.Errorf("SearchAll: %w", err)
	}
	if want := []uint32{30, 20, 10}; !slices.Equal(uidsOf(got), want) {
		return fmt.Errorf("SearchAll uids = %v, want %v", uidsOf(got), want)
	}
	if want := []string{"Sent", "Archive", "INBOX"}; !slices.Equal(mailboxesOf(got), want) {
		return fmt.Errorf("SearchAll mailboxes = %v, want %v", mailboxesOf(got), want)
	}

	// Paging windows the same order, so a page cannot repeat or skip a row.
	first, err := s.Envelopes.SearchAll(ctx, userID, cache.SearchFilter{Subject: "quarterly"}, 2, 0)
	if err != nil {
		return fmt.Errorf("paged SearchAll: %w", err)
	}
	if want := []uint32{30, 20}; !slices.Equal(uidsOf(first), want) {
		return fmt.Errorf("SearchAll(limit 2, offset 0) uids = %v, want %v", uidsOf(first), want)
	}
	second, err := s.Envelopes.SearchAll(ctx, userID, cache.SearchFilter{Subject: "quarterly"}, 2, 2)
	if err != nil {
		return fmt.Errorf("paged SearchAll: %w", err)
	}
	if want := []uint32{10}; !slices.Equal(uidsOf(second), want) {
		return fmt.Errorf("SearchAll(limit 2, offset 2) uids = %v, want %v", uidsOf(second), want)
	}

	// The two tied rows differ only by mailbox, so mailbox ASC must put Archive
	// before INBOX; a driver that ordered by something else would differ.
	tied, err := s.Envelopes.SearchAll(ctx, userID, cache.SearchFilter{Subject: "Tie subject"}, 50, 0)
	if err != nil {
		return fmt.Errorf("SearchAll tied: %w", err)
	}
	if want := []string{"Archive", "INBOX"}; !slices.Equal(mailboxesOf(tied), want) {
		return fmt.Errorf("tied SearchAll mailboxes = %v, want %v", mailboxesOf(tied), want)
	}

	// A flag criterion narrows across folders too, and keeps the attribution.
	flagged, err := s.Envelopes.SearchAll(ctx, userID, cache.SearchFilter{HasFlags: flagFlagged}, 50, 0)
	if err != nil {
		return fmt.Errorf("SearchAll flagged: %w", err)
	}
	if want := []string{"Archive"}; !slices.Equal(mailboxesOf(flagged), want) {
		return fmt.Errorf("SearchAll flagged mailboxes = %v, want %v", mailboxesOf(flagged), want)
	}

	// A user with no cached rows gets nothing, not everyone else's mail.
	none, err := s.Envelopes.SearchAll(ctx, other, cache.SearchFilter{Subject: "invoice"}, 50, 0)
	if err != nil {
		return fmt.Errorf("SearchAll(other user): %w", err)
	}
	if len(none) != 0 {
		return fmt.Errorf("SearchAll(other user) returned %d rows, want 0", len(none))
	}
	return nil
}

// caseSearchPartialWordMatches pins substring semantics for a partial word: a
// term that occurs inside a word but is not a whole token ("exam" in
// "example.test", "eport" in "report"). Both drivers must match it — an FTS
// index over this field must tokenize into substrings (FTS5's trigram
// tokenizer), not whole words, or a search would silently narrow.
func caseSearchPartialWordMatches(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-search-partial@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	if err := seedSearchRows(ctx, s, userID, 1000, base); err != nil {
		return err
	}
	for _, tc := range []struct {
		name   string
		filter cache.SearchFilter
		want   []uint32
	}{
		{"from partial word", cache.SearchFilter{From: "exam"}, []uint32{12, 11, 10}},
		{"subject partial word", cache.SearchFilter{Subject: "eport"}, []uint32{10}},
	} {
		got, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, tc.filter, 50, 0)
		if err != nil {
			return fmt.Errorf("%s: Search: %w", tc.name, err)
		}
		if !slices.Equal(uidsOf(got), tc.want) {
			return fmt.Errorf("%s: uids = %v, want %v", tc.name, uidsOf(got), tc.want)
		}
	}
	return nil
}

// caseSearchAddressSpanMatchesSingleAddress pins that an address criterion
// matches a substring of one address, never of two joined together. The row's
// From is {"Alice"},{"Bravo"} and its To is {"Carol"},{"Delta"}: each single
// name matches, but "Alice Bravo" and "Carol Delta" must not, on either
// backend. The scan and Postgres match each address separately; the SQLite
// trigram index joins an address list with char(31), the ASCII unit separator,
// so a space-containing term cannot reach across the join either. One answer
// for both drivers is the contract.
func caseSearchAddressSpanMatchesSingleAddress(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-search-span@example.org")
	if err != nil {
		return err
	}
	base := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)
	row := cache.Envelope{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 20, Size: 10,
		Envelope: []byte(`{"subject":"Span probe",` +
			`"from":[{"name":"Alice","mailbox":"alice","host":"example.test"},` +
			`{"name":"Bravo","mailbox":"bravo","host":"example.test"}],` +
			`"to":[{"name":"Carol","mailbox":"carol","host":"example.test"},` +
			`{"name":"Delta","mailbox":"delta","host":"example.test"}]}`),
		InternalDate: base,
	}
	if err := s.Envelopes.Upsert(ctx, row); err != nil {
		return fmt.Errorf("upsert span row: %w", err)
	}
	for _, tc := range []struct {
		name   string
		filter cache.SearchFilter
		want   int
	}{
		{"from single address matches", cache.SearchFilter{From: "Alice"}, 1},
		{"from names do not span", cache.SearchFilter{From: "Alice Bravo"}, 0},
		{"from term across the join does not span", cache.SearchFilter{From: "ice Br"}, 0},
		{"to single address matches", cache.SearchFilter{To: "Carol"}, 1},
		{"to names do not span", cache.SearchFilter{To: "Carol Delta"}, 0},
	} {
		got, err := s.Envelopes.Search(ctx, userID, "INBOX", 1000, tc.filter, 50, 0)
		if err != nil {
			return fmt.Errorf("%s: Search: %w", tc.name, err)
		}
		if len(got) != tc.want {
			return fmt.Errorf("%s: Search(%+v) returned %d rows, want %d", tc.name, tc.filter, len(got), tc.want)
		}
	}
	return nil
}

// caseRenderCacheFollowsEnvelopeDeletion pins the lifecycle rule the persisted
// render cache shares with the envelope cache: a render may never outlive the
// message it describes. Both envelope deletion seams — the per-message Delete an
// expunge and a move use, and the DeleteMailbox a UIDVALIDITY wipe uses — carry
// the render row with them, so a folder cannot accumulate the up-to-1 MiB body
// of every message it ever served.
func caseRenderCacheFollowsEnvelopeDeletion(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-render-lifecycle@example.org")
	if err != nil {
		return err
	}
	when := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	if err := s.Index.Update(ctx, cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 11, Exists: 1,
	}); err != nil {
		return fmt.Errorf("mailbox index Update: %w", err)
	}
	key := cache.RenderKey{UserID: userID, Mailbox: "INBOX", UID: 10, SanitizeVersion: 1}
	if err := s.Envelopes.Upsert(ctx, envelope(userID, "INBOX", 1000, 10, when)); err != nil {
		return fmt.Errorf("Upsert envelope: %w", err)
	}
	if err := s.Render.Put(ctx, key, cache.RenderEntry{Body: "<p>expunged</p>", Blocked: true}); err != nil {
		return fmt.Errorf("Put render: %w", err)
	}
	// The render row is only served under the mailbox's current UIDVALIDITY, so
	// this is the same key a later open would look up.
	if _, ok, err := s.Render.Get(ctx, key); err != nil || !ok {
		return fmt.Errorf("Get render before the expunge = (ok=%v, err=%v), want a hit", ok, err)
	}
	if err := s.Envelopes.Delete(ctx, userID, "INBOX", 1000, 10); err != nil {
		return fmt.Errorf("Delete envelope: %w", err)
	}
	if _, ok, err := s.Render.Get(ctx, key); err != nil || ok {
		return fmt.Errorf("a render survived the expunge that deleted its envelope: Get = (ok=%v, err=%v), want a miss", ok, err)
	}

	// The mailbox wipe (a UIDVALIDITY reset) drops every render in the folder,
	// under every UIDVALIDITY: rows cached under the old value describe UIDs the
	// server may have reassigned.
	for _, uidValidity := range []uint32{1000, 2000} {
		if err := s.Index.Update(ctx, cache.MailboxState{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UIDNext: 21, Exists: 2,
		}); err != nil {
			return fmt.Errorf("mailbox index Update (uidvalidity %d): %w", uidValidity, err)
		}
		for _, uid := range []uint32{20, 21} {
			k := key
			k.UID = uid
			if err := s.Render.Put(ctx, k, cache.RenderEntry{Body: "<p>wiped</p>"}); err != nil {
				return fmt.Errorf("Put render %d/%d: %w", uidValidity, uid, err)
			}
		}
	}
	if _, err := s.Envelopes.DeleteMailbox(ctx, userID, "INBOX"); err != nil {
		return fmt.Errorf("DeleteMailbox: %w", err)
	}
	for _, uidValidity := range []uint32{1000, 2000} {
		if err := s.Index.Update(ctx, cache.MailboxState{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UIDNext: 21, Exists: 0,
		}); err != nil {
			return fmt.Errorf("mailbox index Update after wipe (uidvalidity %d): %w", uidValidity, err)
		}
		for _, uid := range []uint32{20, 21} {
			k := key
			k.UID = uid
			if _, ok, err := s.Render.Get(ctx, k); err != nil || ok {
				return fmt.Errorf("render %d/%d survived the mailbox wipe: Get = (ok=%v, err=%v), want a miss", uidValidity, uid, ok, err)
			}
		}
	}
	return nil
}

// caseRenderCacheAgeBound pins the sweep's backstop: PurgeOlderThan removes the
// rows last written before its cutoff, in the batches it is asked for, and
// leaves a row written after the cutoff alone. It is the bound that catches a
// render whose envelope vanished by a path the delete seams do not see.
func caseRenderCacheAgeBound(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-render-age@example.org")
	if err != nil {
		return err
	}
	if err := s.Index.Update(ctx, cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 13, Exists: 3,
	}); err != nil {
		return fmt.Errorf("mailbox index Update: %w", err)
	}
	for _, uid := range []uint32{10, 11} {
		key := cache.RenderKey{UserID: userID, Mailbox: "INBOX", UID: uid, SanitizeVersion: 1}
		if err := s.Render.Put(ctx, key, cache.RenderEntry{Body: "<p>stale</p>"}); err != nil {
			return fmt.Errorf("Put render %d: %w", uid, err)
		}
	}
	// One batch of one, so the loop the sweep runs has to be driven twice to
	// drain two rows.
	n, err := s.Render.PurgeOlderThan(ctx, time.Now().Add(time.Hour), 1)
	if err != nil {
		return fmt.Errorf("PurgeOlderThan: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("first PurgeOlderThan removed %d rows, want the 1 the batch allowed", n)
	}
	if n, err = s.Render.PurgeOlderThan(ctx, time.Now().Add(time.Hour), 1); err != nil || n != 1 {
		return fmt.Errorf("second PurgeOlderThan = (%d, %v), want (1, nil)", n, err)
	}
	// The sweep is global — every row older than the cutoff goes, whichever
	// account it belongs to — so this drains to zero rather than asserting a
	// per-user total. It also pins that the loop terminates.
	for range 100 {
		if n, err = s.Render.PurgeOlderThan(ctx, time.Now().Add(time.Hour), 1); err != nil {
			return fmt.Errorf("draining PurgeOlderThan: %w", err)
		}
		if n == 0 {
			break
		}
	}
	if n != 0 {
		return fmt.Errorf("PurgeOlderThan still removed rows after 100 batches: the drain does not terminate")
	}
	for _, uid := range []uint32{10, 11} {
		key := cache.RenderKey{UserID: userID, Mailbox: "INBOX", UID: uid, SanitizeVersion: 1}
		if _, ok, err := s.Render.Get(ctx, key); err != nil || ok {
			return fmt.Errorf("render %d survived the age bound: Get = (ok=%v, err=%v), want a miss", uid, ok, err)
		}
	}

	// A row written inside the retention window is not touched by a cutoff in
	// the past.
	fresh := cache.RenderKey{UserID: userID, Mailbox: "INBOX", UID: 12, SanitizeVersion: 1}
	if err := s.Render.Put(ctx, fresh, cache.RenderEntry{Body: "<p>fresh</p>"}); err != nil {
		return fmt.Errorf("Put fresh render: %w", err)
	}
	if n, err = s.Render.PurgeOlderThan(ctx, time.Now().Add(-time.Hour), 10); err != nil {
		return fmt.Errorf("PurgeOlderThan with a past cutoff: %w", err)
	} else if n != 0 {
		return fmt.Errorf("PurgeOlderThan with a past cutoff removed %d rows, want 0", n)
	}
	if _, ok, err := s.Render.Get(ctx, fresh); err != nil || !ok {
		return fmt.Errorf("Get fresh render after the sweep = (ok=%v, err=%v), want a hit", ok, err)
	}
	return nil
}

// caseEnvelopeSetSnippetWritesOnlyOnChange pins the guard on the snippet
// write-back. Every message open carries a decoded body, so a catalogue that
// wrote unconditionally took the SQLite write lock once per open for a value
// that was already on the row. SetSnippet reports the rows it changed, so this
// case can assert the second identical write touched none of them.
func caseEnvelopeSetSnippetWritesOnlyOnChange(ctx context.Context, s Store) error {
	userID, err := ensureUser(ctx, s, "conformance-snippet-guard@example.org")
	if err != nil {
		return err
	}
	when := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	if err := s.Envelopes.Upsert(ctx, envelope(userID, "INBOX", 1000, 10, when)); err != nil {
		return fmt.Errorf("Upsert: %w", err)
	}
	const preview = "a preview line"
	n, err := s.Envelopes.SetSnippet(ctx, userID, "INBOX", 1000, 10, preview)
	if err != nil {
		return fmt.Errorf("SetSnippet: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("first SetSnippet changed %d rows, want 1: the row had no snippet", n)
	}
	n, err = s.Envelopes.SetSnippet(ctx, userID, "INBOX", 1000, 10, preview)
	if err != nil {
		return fmt.Errorf("second SetSnippet: %w", err)
	}
	if n != 0 {
		return fmt.Errorf("a repeat SetSnippet of the same preview changed %d rows, want 0: the write must be skipped", n)
	}
	n, err = s.Envelopes.SetSnippet(ctx, userID, "INBOX", 1000, 10, "a different preview")
	if err != nil {
		return fmt.Errorf("SetSnippet with a new value: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("SetSnippet with a new value changed %d rows, want 1", n)
	}
	// A row that is not there is still not an error, and nothing was written.
	if n, err = s.Envelopes.SetSnippet(ctx, userID, "INBOX", 1000, 999, preview); err != nil {
		return fmt.Errorf("SetSnippet for a missing row: %w", err)
	} else if n != 0 {
		return fmt.Errorf("SetSnippet for a missing row changed %d rows, want 0", n)
	}
	return nil
}
